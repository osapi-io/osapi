// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

package controller_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"runtime/debug"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/controller/mocks"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/provider/node/host"
	"github.com/osapi-io/osapi/internal/validation"
)

type LookupsPublicTestSuite struct {
	suite.Suite

	log  *bytes.Buffer
	jobs *jobmocks.MockJobClient
	nc   *mocks.MockFileBuckets
}

func TestLookupsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LookupsPublicTestSuite))
}

// SetupSubTest registers the lookups of a controller with an object store.
func (s *LookupsPublicTestSuite) SetupSubTest() {
	ctrl := gomock.NewController(s.T())
	s.log = &bytes.Buffer{}
	s.jobs = jobmocks.NewMockJobClient(ctrl)
	s.nc = mocks.NewMockFileBuckets(ctrl)
	controller.ExportRegisterTargetValidator(s.jobs)
	controller.ExportRegisterLookups(
		slog.New(slog.NewTextHandler(s.log, nil)), s.jobs, s.nc, "objects")
}

func (s *LookupsPublicTestSuite) TearDownSubTest() {
	validation.RegisterLookup(validation.RuleInstallObject, nil)
	controller.ResetReadBuildInfo()
}

// digestOf is the digest of the object content, as the Object Store gives it.
func digestOf(
	content string,
) string {
	sum := sha256.New()
	_, _ = sum.Write([]byte(content))

	return jetstream.GetObjectDigestValue(sum)
}

// lookupAgents are the hosts of the rows: one of each CPU, one whose CPU is
// not known, and a Mac, which install skips.
func lookupAgents() []job.AgentInfo {
	return []job.AgentInfo{
		{
			MachineID:    "m-1",
			Hostname:     "web-01",
			State:        "Ready",
			Verified:     true,
			Architecture: "x86_64",
			Labels:       map[string]string{"group": "lab"},
		},
		{
			MachineID:    "m-2",
			Hostname:     "web-02",
			State:        "Cordoned",
			Verified:     true,
			Architecture: "aarch64",
		},
		{MachineID: "m-3", Hostname: "web-03", State: "Ready", Verified: true},
		{
			MachineID:    "m-4",
			Hostname:     "mac-01",
			State:        "Ready",
			Verified:     true,
			Architecture: "arm64",
			Labels:       map[string]string{"group": "lab"},
			OSInfo:       &host.Result{Family: "darwin"},
		},
	}
}

// TestInstallObject checks the input of an install, as the Cluster reconciler
// sends it, with the object osapi-1.1.0.
func (s *LookupsPublicTestSuite) TestInstallObject() {
	const osapi = "github.com/osapi-io/osapi"
	info := &jetstream.ObjectInfo{Digest: digestOf("amd64")}
	const unread = "object: the controller could not read the object, or the agents of the " +
		"target: try again (rule install_object)"
	tests := []struct {
		name   string
		target string
		// main is the main package of the object, for linux/amd64.
		main    string
		infoErr error
		readErr error
		listErr error
		want    string
		// wantLog is a part of the log.
		wantLog string
	}{
		{
			name:   "when the object is osapi for the CPU of the host, the input is valid",
			target: "m-1", main: osapi,
		},
		{
			name:   "when the CPU of the host is not known, the host checks the binary",
			target: "m-3", main: osapi,
		},
		{
			name:   "when the object is for another CPU, it is refused",
			target: "m-2", main: osapi,
			want: "object: the object osapi-1.1.0 is osapi for linux/amd64, not for linux/arm64, " +
				"the platform of web-02 (rule install_object)",
		},
		{
			name:   "when one host of the target has another CPU, it is refused",
			target: "_all", main: osapi,
			want: "object: the object osapi-1.1.0 is osapi for linux/amd64, not for linux/arm64, " +
				"the platform of web-02 (rule install_object)",
		},
		{
			name:   "when the host with another CPU is a Mac, install skips it",
			target: "group:lab", main: osapi,
		},
		{
			name:   "when the object is not osapi, it is refused for each target",
			target: "m-9",
			want:   "object: the object osapi-1.1.0 is not an osapi binary (rule install_object)",
		},
		{
			name:    "when the object does not exist, it is refused",
			target:  "m-1",
			infoErr: jetstream.ErrObjectNotFound,
			want: "object: the object osapi-1.1.0 does not exist: osapi client file upload stores " +
				"one (rule install_object)",
		},
		{
			name:   "when the info of the object does not read, it is refused and logged",
			target: "m-1", infoErr: errors.New("nats: timeout"),
			want: unread, wantLog: "nats: timeout",
		},
		{
			name:   "when the object does not read, it is refused and logged",
			target: "m-1", readErr: errors.New("nats: timeout"),
			want: unread, wantLog: "nats: timeout",
		},
		{
			name:   "when the agents do not read, it is refused and logged",
			target: "m-1", main: osapi, listErr: errors.New("nats: no servers"),
			want: unread, wantLog: "nats: no servers",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			controller.SetReadBuildInfo(func(r io.ReaderAt) (*debug.BuildInfo, error) {
				content, err := io.ReadAll(io.NewSectionReader(r, 0, 64))
				s.Require().NoError(err)
				s.Equal("amd64", string(content))

				return &debug.BuildInfo{Path: tc.main, Settings: []debug.BuildSetting{
					{Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "amd64"},
				}}, nil
			})
			s.jobs.EXPECT().ListAgents(gomock.Any()).AnyTimes().
				DoAndReturn(func(context.Context) ([]job.AgentInfo, error) {
					return lookupAgents(), tc.listErr
				})
			s.nc.EXPECT().ObjectInfo(gomock.Any(), "objects", "osapi-1.1.0").
				Return(info, tc.infoErr).AnyTimes()
			// The controller reads the content one time for the two checks.
			reads := 1
			if tc.infoErr != nil {
				reads = 0
			}
			if tc.readErr != nil {
				reads = 2
			}
			s.nc.EXPECT().ObjectGetBytes(gomock.Any(), "objects", "osapi-1.1.0").
				Return([]byte("amd64"), tc.readErr).Times(reads)

			for range 2 {
				got, _ := validation.Struct(
					validation.WithTarget(context.Background(), tc.target),
					install.UpdateInput{
						Components: []install.Part{install.Agent}, Binary: install.Binary,
						Object: "osapi-1.1.0",
						SHA256: "9e6548b7728b1edb222d88dc4ecc189749e6fa73752949ccc9c0846f365245dc",
					})

				s.Equal(tc.want, got)
			}
			s.Contains(s.log.String(), tc.wantLog)
		})
	}
}

func (s *LookupsPublicTestSuite) TestRegisterLookups() {
	tests := []struct {
		name   string
		bucket string
		want   bool
	}{
		{name: "when the controller has no object store, the host checks the object", want: true},
		{name: "when the controller has an object store, it checks the object", bucket: "objects"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			validation.RegisterLookup(validation.RuleInstallObject, nil)
			s.nc.EXPECT().ObjectInfo(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, jetstream.ErrObjectNotFound).AnyTimes()

			controller.ExportRegisterLookups(
				slog.New(slog.DiscardHandler), s.jobs, s.nc, tc.bucket)

			_, ok := validation.Struct(context.Background(), install.UpdateInput{
				Components: []install.Part{install.Agent}, Binary: install.Binary,
				Object: "osapi-1.1.0",
				SHA256: "9e6548b7728b1edb222d88dc4ecc189749e6fa73752949ccc9c0846f365245dc",
			})
			s.Equal(tc.want, ok)
		})
	}
}

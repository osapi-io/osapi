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
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/avfs/avfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/validation"
)

type ClusterPublicTestSuite struct {
	suite.Suite
}

func TestClusterPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ClusterPublicTestSuite))
}

func (s *ClusterPublicTestSuite) TearDownSubTest() {
	controller.ResetExecutableFn()
	controller.ResetIdentityFn()
	validation.RegisterLookup(validation.RuleClusterServers, nil)
}

func (s *ClusterPublicTestSuite) TestClusterDeps() {
	store := clusterspec.New(nil, "cluster")
	tests := []struct {
		name     string
		store    *clusterspec.Store
		identity func(avfs.VFS, string) (*identity.Identity, error)
		want     string
		// wantLog is in the log; "" is no log.
		wantLog string
	}{
		{
			name:  "when the host has a machine ID, the group gets it",
			store: store,
			identity: func(avfs.VFS, string) (*identity.Identity, error) {
				return &identity.Identity{MachineID: "m-1"}, nil
			},
			want: "m-1",
		},
		{
			name:  "when the machine ID does not read, the group gets none, with a warning",
			store: store,
			identity: func(avfs.VFS, string) (*identity.Identity, error) {
				return nil, errors.New("no machine ID")
			},
			wantLog: "no machine ID",
		},
		{
			name: "when there is no bucket for the spec, the group gets no store",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var log bytes.Buffer
			controller.SetIdentityFn(tc.identity)

			got := controller.ExportClusterDeps(slog.New(slog.NewTextHandler(&log, nil)), tc.store)

			s.Equal(tc.want, got.MachineID)
			s.Equal(tc.store != nil, got.Store != nil)
			s.Contains(log.String(), tc.wantLog)
			s.Equal(tc.wantLog == "", log.Len() == 0)
		})
	}
}

func (s *ClusterPublicTestSuite) TestRunningBuild() {
	tests := []struct {
		name       string
		executable func() (string, error)
		// wantLog is in the log; "" is no log, and a build.
		wantLog string
	}{
		{
			name:       "when the binary can be read, it is the build",
			executable: os.Executable,
		},
		{
			name:       "when the path is not known, it logs the error and gives no build",
			executable: func() (string, error) { return "", errors.New("no path") },
			wantLog:    "no path",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var log bytes.Buffer
			controller.SetExecutableFn(tc.executable)

			got := controller.ExportRunningBuild(slog.New(slog.NewTextHandler(&log, nil)))

			if tc.wantLog != "" {
				s.Contains(log.String(), tc.wantLog)
				s.Zero(got)

				return
			}
			s.Empty(log.String())
			s.Len(got.SHA256, 64)
			s.False(got.Installed.IsZero())
		})
	}
}

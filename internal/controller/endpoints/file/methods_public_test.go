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
package file_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/file"
	"github.com/osapi-io/osapi/internal/controller/endpoints/file/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/file/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-file-group"}

var (
	content = []byte("server { listen 80; }")
	errBoom = errors.New("nats: timeout")
)

// digest is the Object Store digest of data.
func digest(
	data []byte,
) string {
	sum := sha256.Sum256(data)

	return "SHA-256=" + base64.URLEncoding.EncodeToString(sum[:])
}

func hexOf(
	data []byte,
) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// entry is a KV entry with a value.
type entry struct {
	jetstream.KeyValueEntry
	value []byte
}

func (e entry) Value() []byte { return e.value }

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl    *gomock.Controller
	objects *mocks.MockObjects
	states  *mocks.MockStates
	agents  *mocks.MockAgents
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.objects = mocks.NewMockObjects(s.ctrl)
	s.states = mocks.NewMockStates(s.ctrl)
	s.agents = mocks.NewMockAgents(s.ctrl)
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *MethodsPublicTestSuite) deps() file.Deps {
	return file.Deps{Objects: s.objects, States: s.states, Agents: s.agents}
}

// answered is the status an Answer error names, or 0.
func answered(
	err error,
) int {
	var a *endpoint.AnswerError
	if errors.As(err, &a) {
		return a.Code
	}

	return 0
}

// TestSpecContentType: the spec's ContentType has each content type, so a
// client checks a value when it compiles.
func (s *MethodsPublicTestSuite) TestSpecContentType() {
	doc, err := endpoint.OpenAPI(endpoint.Lookup(file.Group.Name()))
	s.Require().NoError(err)

	s.Equal(
		[]any{string(types.ContentRaw), string(types.ContentTemplate)},
		doc.Components.Schemas["ContentType"].Value.Enum,
	)
}

func (s *MethodsPublicTestSuite) TestNoStore() {
	ctx := context.Background()
	d := file.Deps{}
	for name, call := range map[string]func() error{
		"list":   func() error { _, err := file.List(ctx, d, file.ListInput{}); return err },
		"get":    func() error { _, err := file.Get(ctx, d, file.GetInput{Name: "a"}); return err },
		"upload": func() error { _, err := file.Upload(ctx, d, file.UploadInput{Name: "a"}); return err },
		"update": func() error { _, err := file.Update(ctx, d, file.UpdateInput{Name: "a"}); return err },
		"delete": func() error { _, err := file.Delete(ctx, d, file.DeleteInput{Name: "a"}); return err },
		"stale":  func() error { _, err := file.Stale(ctx, d, file.StaleInput{}); return err },
	} {
		s.Run("when there is no Object Store, "+name+" is ErrNoStore", func() {
			err := call()
			s.ErrorIs(err, file.ErrNoStore)
			s.ErrorContains(err, "nats.objects.bucket")
		})
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(file.ListResponse, error)
	}{
		{
			name: "when the store has files, each one but a deleted one is in the list",
			setup: func() {
				s.objects.EXPECT().List(gomock.Any()).Return([]*jetstream.ObjectInfo{
					{
						ObjectMeta: jetstream.ObjectMeta{
							Name:    "nginx.conf",
							Headers: nats.Header{"Osapi-Content-Type": []string{"template"}},
						},
						Size: 21, Digest: digest(content),
					},
					{
						ObjectMeta: jetstream.ObjectMeta{Name: "osapi/cron.tmpl"},
						Digest:     "SHA-256=!!",
					},
					{ObjectMeta: jetstream.ObjectMeta{Name: "gone"}, Deleted: true},
				}, nil)
			},
			validateFunc: func(got file.ListResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Equal(file.Info{
					Name: "nginx.conf", Sha256: hexOf(content), Size: 21,
					ContentType: "template", Source: "user",
				}, got.Items[0])
				s.Equal("osapi", got.Items[1].Source)
				s.Equal("!!", got.Items[1].Sha256)
				s.Empty(got.Items[1].ContentType)
			},
		},
		{
			name:  "when the store fails, the caller gets a message without its error",
			setup: func() { s.objects.EXPECT().List(gomock.Any()).Return(nil, errBoom) },
			validateFunc: func(_ file.ListResponse, err error) {
				s.EqualError(err, "failed to list files")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(file.List(context.Background(), s.deps(), file.ListInput{}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(file.InfoResponse, error)
	}{
		{
			name: "when the file is there, it answers its metadata",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(&jetstream.ObjectInfo{
					ObjectMeta: jetstream.ObjectMeta{
						Name: "nginx.conf",
					}, Size: 21, Digest: digest(content),
				}, nil)
			},
			validateFunc: func(got file.InfoResponse, err error) {
				s.Require().NoError(err)
				s.Equal(
					file.InfoResponse{Name: "nginx.conf", Sha256: hexOf(content), Size: 21},
					got,
				)
			},
		},
		{
			name: "when the file is not there, it is ErrNotFound",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
			},
			validateFunc: func(_ file.InfoResponse, err error) { s.ErrorIs(err, file.ErrNotFound) },
		},
		{
			name: "when the store fails, it is a 500",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, errBoom)
			},
			validateFunc: func(_ file.InfoResponse, err error) {
				s.EqualError(err, "failed to get file info")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(
				file.Get(context.Background(), s.deps(), file.GetInput{Name: "nginx.conf"}),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestUpload() {
	exists := &jetstream.ObjectInfo{Digest: digest(content)}
	other := &jetstream.ObjectInfo{Digest: "SHA-256=old"}
	// stored checks an upload that answered with the file, with the status
	// code and whether it changed.
	stored := func(code int, changed bool) func(file.UploadResponse, error) {
		return func(got file.UploadResponse, err error) {
			s.Equal(code, answered(err))
			s.Equal(changed, got.Changed)
			s.Equal(types.ContentRaw, got.ContentType)
			s.Equal(hexOf(content), got.Sha256)
		}
	}

	tests := []struct {
		name         string
		fileName     string
		setup        func()
		validateFunc func(got file.UploadResponse, err error)
	}{
		{
			name: "when an upload names a new file, it is stored: 201", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(&jetstream.ObjectInfo{}, nil)
			},
			validateFunc: stored(0, true),
		},
		{
			name:     "when an upload has the same content, nothing is written: 200",
			fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(exists, nil)
			},
			validateFunc: stored(http.StatusOK, false),
		},
		{
			name: "when an upload has other content, it is ErrExists", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(other, nil)
			},
			validateFunc: func(_ file.UploadResponse, err error) { s.ErrorIs(err, file.ErrExists) },
		},
		{
			name: "when an upload names an osapi file, it is ErrProtected", fileName: "osapi/x",
			setup: func() {},
			validateFunc: func(_ file.UploadResponse, err error) {
				s.ErrorIs(err, file.ErrProtected)
			},
		},
		{
			name: "when the store fails, the upload is a 500", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errBoom)
			},
			validateFunc: func(_ file.UploadResponse, err error) {
				s.ErrorIs(err, errBoom)
				s.NotErrorIs(err, file.ErrStoreFull)
			},
		},
		{
			name: "when the Object Store is at its max_bytes, the upload is ErrStoreFull, " +
				"and says how to free room",
			fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, &jetstream.APIError{
						Code: 503, ErrorCode: 10077, Description: "maximum bytes exceeded",
					})
			},
			validateFunc: func(_ file.UploadResponse, err error) {
				s.ErrorIs(err, file.ErrStoreFull)
				s.EqualError(err, "the Object Store is full: list its files with osapi "+
					"client file list, and delete each that no deploy needs with osapi client "+
					"file delete --name <name>. osapi cluster apply removes each binary of osapi "+
					"that no host uses")
			},
		},
		{
			name:     "when the store cannot be read, the upload is a 500 and writes nothing",
			fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, errBoom)
			},
			validateFunc: func(_ file.UploadResponse, err error) { s.ErrorIs(err, errBoom) },
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			got, err := file.Upload(context.Background(), s.deps(),
				file.UploadInput{Name: tc.fileName, File: content, ContentType: "raw"})

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestUpdate() {
	exists := &jetstream.ObjectInfo{Digest: digest(content)}
	other := &jetstream.ObjectInfo{Digest: "SHA-256=old"}

	tests := []struct {
		name     string
		fileName string
		setup    func()
		wantErr  error
		wantCode int
		changed  bool
	}{
		{
			name:     "when the store cannot be read, the update is a 500 and writes nothing",
			fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name:     "when an update names a file that is not there, it is ErrNotFound and writes nothing",
			fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
			},
			wantErr: file.ErrNotFound,
		},
		{
			name:     "when the store has no info and no error, the update is ErrNotFound",
			fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, nil)
			},
			wantErr: file.ErrNotFound,
		},
		{
			name:     "when an update has other content, it is replaced",
			fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(other, nil)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(&jetstream.ObjectInfo{}, nil)
			},
			changed: true,
		},
		{
			name:     "when an update has the same content, nothing is written",
			fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(exists, nil)
			},
		},
		{
			name:     "when an update names an osapi file, it is ErrProtected",
			fileName: "osapi/x",
			setup:    func() {},
			wantErr:  file.ErrProtected,
		},
		{
			name: "when the store fails, the update is a 500", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(other, nil)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			got, err := file.Update(context.Background(), s.deps(),
				file.UpdateInput{Name: tc.fileName, File: content})

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Equal(tc.wantCode, answered(err))
			s.Equal(tc.changed, got.Changed)
			s.Equal(types.ContentRaw, got.ContentType)
			s.Equal(hexOf(content), got.Sha256)
		})
	}
}

func (s *MethodsPublicTestSuite) TestDelete() {
	tests := []struct {
		name     string
		fileName string
		setup    func()
		wantErr  error
	}{
		{
			name: "when the file is there, it goes", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{}, nil)
				s.objects.EXPECT().Delete(gomock.Any(), "nginx.conf").Return(nil)
			},
		},
		{
			name: "when the file is an osapi file, it is ErrProtected", fileName: "osapi/x",
			setup: func() {}, wantErr: file.ErrProtected,
		},
		{
			name: "when the file is not there, it is ErrNotFound", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
			},
			wantErr: file.ErrNotFound,
		},
		{
			name: "when the info fails, it is a 500", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when the delete fails, it is a 500", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{}, nil)
				s.objects.EXPECT().Delete(gomock.Any(), "nginx.conf").Return(errBoom)
			},
			wantErr: errBoom,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			_, err := file.Delete(
				context.Background(),
				s.deps(),
				file.DeleteInput{Name: tc.fileName},
			)
			if tc.wantErr == nil {
				s.NoError(err)

				return
			}
			s.ErrorIs(err, tc.wantErr)
		})
	}
}

func (s *MethodsPublicTestSuite) TestStale() {
	// id is the machine ID of host n, which keys its records.
	id := func(n string) string { return strings.Repeat(n, 32) }
	key := func(machineID string) string { return machineID + "." + hexOf([]byte(machineID)) }
	// registry expects the agents of the registry to be listed once.
	registry := func(agents ...job.AgentInfo) {
		s.agents.EXPECT().ListAgents(gomock.Any()).Return(agents, nil)
	}
	// state is a record of a deploy of object, from an object whose checksum
	// was objectSHA. The file's checksum is never the object's, as for a
	// template.
	state := func(object, path, objectSHA string, undeployed bool) []byte {
		u := ""
		if undeployed {
			u = `,"undeployed_at":"2026-11-17T00:00:00Z"`
		}

		return []byte(`{"object_name":"` + object + `","path":"` + path +
			`","sha256":"rendered","object_sha256":"` + objectSHA +
			`","deployed_at":"2026-11-17T00:00:00Z"` + u + `}`)
	}

	tests := []struct {
		name         string
		noStates     bool
		scope        []string
		setup        func()
		validateFunc func(file.StaleDeploymentsResponse, error)
	}{
		{
			name: "when deploys changed, went, or match, only the changed and the gone are stale",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{
					key(id("1")), key(id("2")), key(id("3")), key(id("4")), "bad", "short",
				}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("1"))).
					Return(entry{value: state("svc", "/etc/systemd/system/a.service", "old", false)}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("2"))).
					Return(entry{value: state("ca", "/usr/local/share/ca-certificates/a.crt", "x", false)}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("3"))).
					Return(entry{value: state("cron", "/etc/cron.d/a", hexOf(content), false)}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("4"))).
					Return(entry{value: state("f", "/etc/a", "y", true)}, nil)
				s.states.EXPECT().Get(gomock.Any(), "bad").Return(entry{value: []byte("{")}, nil)
				s.states.EXPECT().Get(gomock.Any(), "short").Return(nil, errBoom)
				s.objects.EXPECT().
					Info(gomock.Any(), "svc").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "ca").
					Return(nil, jetstream.ErrObjectNotFound)
				s.objects.EXPECT().
					Info(gomock.Any(), "cron").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry(
					job.AgentInfo{MachineID: id("1"), Hostname: "web-01"},
					job.AgentInfo{MachineID: id("2"), Hostname: "web-02"},
				)
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Equal(2, got.TotalItems)
				s.Equal(file.StaleDeployment{
					ObjectName: "svc", Hostname: "web-01", Provider: "service",
					Path: "/etc/systemd/system/a.service", DeployedSha: "old",
					CurrentSha: hexOf(content), DeployedAt: "2026-11-17T00:00:00Z",
				}, got.Items[0])
				s.Equal("certificate", got.Items[1].Provider)
				s.Equal("web-02", got.Items[1].Hostname)
				s.Empty(got.Items[1].CurrentSha)
			},
		},
		{
			name: "when a template deploy's object did not change, it is not stale",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").
					Return(entry{value: state("t", "/etc/app.conf", hexOf(content), false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "t").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Empty(got.Items)
			},
		},
		{
			name: "when a template deploy's object changed, it is stale with the deployed object's checksum",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").
					Return(entry{value: state("t", "/etc/app.conf", "old", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "t").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry()
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal("old", got.Items[0].DeployedSha)
				s.Equal(hexOf(content), got.Items[0].CurrentSha)
			},
		},
		{
			name: "when a record has no object checksum, it is stale until the next deploy",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").Return(entry{value: []byte(
					`{"object_name":"t","path":"/etc/app.conf","sha256":"` + hexOf(content) + `"}`,
				)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "t").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry()
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Empty(got.Items[0].DeployedSha)
			},
		},
		{
			name: "when a record names no object, it is not stale",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").
					Return(entry{value: state("", "/etc/sysctl.d/osapi-a.conf", "", false)}, nil)
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Empty(got.Items)
			},
		},
		{
			name: "when the store cannot be read, it is a 500, not each deploy stale",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").
					Return(entry{value: state("t", "/etc/app.conf", hexOf(content), false)}, nil)
				s.objects.EXPECT().Info(gomock.Any(), "t").Return(nil, errBoom)
			},
			validateFunc: func(_ file.StaleDeploymentsResponse, err error) {
				s.EqualError(err, "failed to get file info")
			},
		},
		{
			name: "when the host of a deploy is renamed, the deploy names it as the registry does now",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{key(id("1"))}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("1"))).
					Return(entry{value: state("f", "/etc/app.conf", "old", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "f").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry(job.AgentInfo{MachineID: id("1"), Hostname: "web-03"})
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal("web-03", got.Items[0].Hostname)
			},
		},
		{
			name: "when no agent in the registry has the machine, the deploy names its machine ID",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{key(id("1"))}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("1"))).
					Return(entry{value: state("f", "/etc/app.conf", "old", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "f").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry(job.AgentInfo{MachineID: id("2"), Hostname: "web-02"})
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal(id("1"), got.Items[0].Hostname)
			},
		},
		{
			name: "when the registry cannot be read, it is a 500",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{key(id("1"))}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("1"))).
					Return(entry{value: state("f", "/etc/app.conf", "old", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "f").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ file.StaleDeploymentsResponse, err error) {
				s.EqualError(err, "failed to list agents")
			},
		},
		{
			name:     "when there is no state KV, it is ErrNoState",
			noStates: true,
			setup:    func() {},
			validateFunc: func(_ file.StaleDeploymentsResponse, err error) {
				s.ErrorIs(err, file.ErrNoState)
			},
		},
		{
			name:  "when the token has a scope, only the deploys on its hosts are listed and counted",
			scope: []string{"web-01"},
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).
					Return([]string{key(id("1")), key(id("2")), key(id("3"))}, nil)
				s.states.EXPECT().Get(gomock.Any(), gomock.Any()).
					Return(entry{value: state("f", "/etc/a", "old", false)}, nil).Times(3)
				s.objects.EXPECT().Info(gomock.Any(), "f").
					Return(nil, jetstream.ErrObjectNotFound).Times(3)
				// The registry has no agent of the third machine.
				registry(
					job.AgentInfo{MachineID: id("1"), Hostname: "web-01"},
					job.AgentInfo{MachineID: id("2"), Hostname: "web-02"},
				)
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal(1, got.TotalItems)
				s.Equal("web-01", got.Items[0].Hostname)
			},
		},
		{
			name:  "when the keys cannot be read, it is a 500",
			setup: func() { s.states.EXPECT().Keys(gomock.Any()).Return(nil, errBoom) },
			validateFunc: func(_ file.StaleDeploymentsResponse, err error) {
				s.EqualError(err, "failed to list file state keys")
			},
		},
		{
			name: "when a deploy is a plain file or a cron job, its provider says so",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-05", "web-06"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-05").
					Return(entry{value: state("f", "/etc/app.conf", "z", false)}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-06").
					Return(entry{value: state("c", "/etc/cron.daily/backup", "z", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "f").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "c").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry()
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Equal("file", got.Items[0].Provider)
				s.Equal("web-05", got.Items[0].Hostname)
				s.Equal("cron", got.Items[1].Provider)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			d := s.deps()
			if tc.noStates {
				d.States = nil
			}
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			tc.validateFunc(file.Stale(ctx, d, file.StaleInput{}))
		})
	}
}

func token(
	perms ...string,
) string {
	//nolint:errcheck // the signing key of the tests is valid
	t, _ := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, nil)

	return t
}

// form is a multipart body with the fields and a file.
func form(
	fields map[string]string,
	data []byte,
) (*bytes.Buffer, string) {
	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)
	for k, v := range fields {
		//nolint:errcheck // a write to a bytes.Buffer does not fail
		_ = w.WriteField(k, v)
	}
	if data != nil {
		//nolint:errcheck // a write to a bytes.Buffer does not fail
		part, _ := w.CreateFormFile("file", "upload")
		//nolint:errcheck // a write to a bytes.Buffer does not fail
		_, _ = part.Write(data)
	}
	_ = w.Close()

	return body, w.FormDataContentType()
}

// TestRoutes runs requests through the generated routes, with the auth, the
// multipart decoding, the validation and the status mapping of the runtime.
func (s *MethodsPublicTestSuite) TestRoutes() {
	tests := []struct {
		name     string
		method   string
		path     string
		fields   map[string]string
		data     []byte
		token    string
		noStore  bool
		setup    func()
		wantCode int
		wantLoc  string
	}{
		{
			name:   "when an upload is new, it is a 201 with Location",
			method: http.MethodPost,
			path:   "/api/file",
			fields: map[string]string{
				"name": "nginx.conf",
			},
			data:  content,
			token: token("file:write"),
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(&jetstream.ObjectInfo{}, nil)
			},
			wantCode: http.StatusCreated,
			wantLoc:  "/api/file/nginx.conf",
		},
		{
			name:     "when an upload has no file, it is a 400",
			method:   http.MethodPost,
			path:     "/api/file",
			fields:   map[string]string{"name": "nginx.conf"},
			token:    token("file:write"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when an upload is not a form, it is a 400",
			method:   http.MethodPost,
			path:     "/api/file",
			token:    token("file:write"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when an upload has a content type that is not raw or template, it is a 400",
			method: http.MethodPost, path: "/api/file",
			fields: map[string]string{"name": "nginx.conf", "content_type": "zip"}, data: content,
			token: token("file:write"), setup: func() {}, wantCode: http.StatusBadRequest,
		},
		{
			name:   "when an upload is a template that reads the facts as a whole, it is a 400",
			method: http.MethodPost, path: "/api/file",
			fields: map[string]string{"name": "app.conf.tmpl", "content_type": "template"},
			data:   []byte("{{ .Facts.architecture }}"),
			token:  token("file:write"), setup: func() {}, wantCode: http.StatusBadRequest,
		},
		{
			name:     "when an upload is a template that reads a key that is not a fact key, it is a 400",
			method:   http.MethodPost,
			path:     "/api/file",
			fields:   map[string]string{"name": "app.conf.tmpl", "content_type": "template"},
			data:     []byte(`{{ .Fact "custom.gateway" }}`),
			token:    token("file:write"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when an upload is a template that reads a fact and a var, it is a 201",
			method: http.MethodPost, path: "/api/file",
			fields: map[string]string{"name": "app.conf.tmpl", "content_type": "template"},
			data:   []byte(`{{ range .Fact "interfaces" }}{{ .Name }}{{ end }} {{ .Vars.port }}`),
			token:  token("file:write"),
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "app.conf.tmpl").
					Return(nil, jetstream.ErrObjectNotFound)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(&jetstream.ObjectInfo{}, nil)
			},
			wantCode: http.StatusCreated,
			wantLoc:  "/api/file/app.conf.tmpl",
		},
		{
			name:   "when a raw upload has the text of a template, it is not checked",
			method: http.MethodPost, path: "/api/file",
			fields: map[string]string{"name": "app.conf", "content_type": "raw"},
			data:   []byte("{{ .Facts.architecture }}"),
			token:  token("file:write"),
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "app.conf").
					Return(nil, jetstream.ErrObjectNotFound)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(&jetstream.ObjectInfo{}, nil)
			},
			wantCode: http.StatusCreated,
			wantLoc:  "/api/file/app.conf",
		},
		{
			name:   "when an update is a template that reads the facts as a whole, it is a 400",
			method: http.MethodPut, path: "/api/file/app.conf.tmpl",
			fields: map[string]string{"content_type": "template"},
			data:   []byte("{{ .Facts.architecture }}"),
			token:  token("file:write"), setup: func() {}, wantCode: http.StatusBadRequest,
		},
		{
			name:   "when an upload has other content, it is a 409",
			method: http.MethodPost,
			path:   "/api/file",
			fields: map[string]string{
				"name": "nginx.conf",
			},
			data:  content,
			token: token("file:write"),
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{Digest: "SHA-256=old"}, nil)
			},
			wantCode: http.StatusConflict,
		},
		{
			name:     "when an upload names an osapi file, it is a 403",
			method:   http.MethodPost,
			path:     "/api/file",
			fields:   map[string]string{"name": "osapi/x"},
			data:     content,
			token:    token("file:write"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when an update replaces a file, it is a 200",
			method: http.MethodPut,
			path:   "/api/file/nginx.conf",
			data:   content,
			token:  token("file:write"),
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{Digest: "SHA-256=old"}, nil)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(&jetstream.ObjectInfo{}, nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:   "when an update names a file that is not there, it is a 404",
			method: http.MethodPut,
			path:   "/api/file/nginx.conf",
			data:   content,
			token:  token("file:write"),
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
			},
			wantCode: http.StatusNotFound,
		},
		{
			name: "when the token has only file:read, an update is a 403", method: http.MethodPut,
			path: "/api/file/nginx.conf", data: content, token: token("file:read"),
			setup: func() {}, wantCode: http.StatusForbidden,
		},
		{
			name:   "when there is no Object Store, a list is a 503",
			method: http.MethodGet,
			path:   "/api/file",
			token: token(
				"file:read",
			),
			noStore:  true,
			setup:    func() {},
			wantCode: http.StatusServiceUnavailable,
		},
		{
			name:   "when a delete succeeds, it is a 204",
			method: http.MethodDelete,
			path:   "/api/file/nginx.conf",
			token:  token("file:write"),
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{}, nil)
				s.objects.EXPECT().Delete(gomock.Any(), "nginx.conf").Return(nil)
			},
			wantCode: http.StatusNoContent,
		},
		{
			name:     "when there is no token, it is a 401",
			method:   http.MethodGet,
			path:     "/api/file/stale",
			setup:    func() {},
			wantCode: http.StatusUnauthorized,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			d := s.deps()
			if tc.noStore {
				d = file.Deps{}
			}
			srv := server.New(slog.Default(), authtoken.Keys{signingKey}, nil, d)
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))

			var req *http.Request
			if tc.fields != nil || tc.data != nil {
				body, ct := form(tc.fields, tc.data)
				req = httptest.NewRequest(tc.method, tc.path, body)
				req.Header.Set("Content-Type", ct)
			} else {
				req = httptest.NewRequest(tc.method, tc.path, nil)
			}
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			s.Equal(tc.wantCode, rec.Code, rec.Body.String())
			s.Equal(tc.wantLoc, rec.Header().Get("Location"))
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

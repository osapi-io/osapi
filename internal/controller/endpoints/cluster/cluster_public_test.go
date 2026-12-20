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

package cluster_test

import (
	"bytes"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-cluster-group"}

// ClusterPublicTestSuite runs requests through the group's generated
// routes, with the auth, the decoding and the status mapping of the
// endpoint runtime, as the controller serves them.
type ClusterPublicTestSuite struct {
	suite.Suite

	ctrl       *gomock.Controller
	store      *mocks.MockStore
	components *mocks.MockComponents
}

func (s *ClusterPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.store = mocks.NewMockStore(s.ctrl)
	s.components = mocks.NewMockComponents(s.ctrl)
}

// nats makes the registry answer with the NATS servers rs.
func (s *ClusterPublicTestSuite) nats(
	rs ...job.ComponentRegistration,
) {
	s.components.EXPECT().ListComponents(gomock.Any()).Return(rs, nil)
}

func token(
	role types.Role,
) string {
	//nolint:errcheck // a token with no role is a 401, which fails its row
	t, _ := authtoken.New().Generate(signingKey, []types.Role{role}, "test", nil, nil)

	return t
}

// form is a multipart form with the spec as the file, and the revision
// that the writer read when it is not "".
func (s *ClusterPublicTestSuite) form(
	spec string,
	revision string,
) (*bytes.Buffer, string) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if revision != "" {
		s.Require().NoError(w.WriteField("revision", revision))
	}
	part, err := w.CreateFormFile("file", "cluster.yaml")
	s.Require().NoError(err)
	_, err = part.Write([]byte(spec))
	s.Require().NoError(err)
	s.Require().NoError(w.Close())

	return &body, w.FormDataContentType()
}

func (s *ClusterPublicTestSuite) serve(
	method string,
	path string,
	spec string,
	revision string,
	tok string,
) *httptest.ResponseRecorder {
	srv := server.New(slog.New(slog.DiscardHandler), authtoken.Keys{signingKey}, nil,
		cluster.Deps{Store: s.store, Components: s.components})
	e := echo.New()
	srv.Mount(e, gen.Routes(srv))
	body, contentType := s.form(spec, revision)
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	return rec
}

func (s *ClusterPublicTestSuite) TestRoutes() {
	tests := []struct {
		name     string
		method   string
		path     string
		spec     string
		revision string
		token    string
		setup    func()
		wantCode int
		wantBody string
	}{
		{
			name:   "when a reader gets the spec, it is a 200",
			method: http.MethodGet, path: "/api/cluster", token: token(types.RoleRead),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(1), nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:   "when the controller has no spec, it is a 200 at revision 0",
			method: http.MethodGet, path: "/api/cluster", token: token(types.RoleRead),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).Return(clusterspec.Spec{}, uint64(0), nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{"revision":0}`,
		},
		{
			name:   "when an operator writes the spec, it is a 403",
			method: http.MethodPut, path: "/api/cluster", spec: specYAML,
			token: token(types.RoleOperator), setup: func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:     "when automation, which writes the config of hosts, writes the spec, it is a 403",
			method:   http.MethodPut,
			path:     "/api/cluster",
			spec:     specYAML,
			revision: "3",
			token:    token(types.RoleAutomation),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when an admin writes the spec on the revision that it read, it is a 200",
			method: http.MethodPut, path: "/api/cluster", spec: specYAML, revision: "3",
			token: token(types.RoleAdmin),
			setup: func() {
				s.nats(natsHost)
				s.store.EXPECT().Put(gomock.Any(), gomock.Any(), uint64(3)).Return(uint64(4), nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:   "when the spec breaks a rule, it is a 400",
			method: http.MethodPut, path: "/api/cluster", spec: "url: x\nhosts: []\n",
			token: token(types.RoleAdmin), setup: func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when the spec changed after the read, it is a 409",
			method: http.MethodPut, path: "/api/cluster", spec: specYAML, revision: "3",
			token: token(types.RoleAdmin),
			setup: func() {
				s.nats(natsHost)
				s.store.EXPECT().Put(gomock.Any(), gomock.Any(), uint64(3)).
					Return(uint64(0), clusterspec.ErrConflict)
			},
			wantCode: http.StatusConflict,
		},
		{
			name:   "when the registry has no NATS server, it is a 503",
			method: http.MethodPut, path: "/api/cluster", spec: specYAML, revision: "3",
			token: token(types.RoleAdmin), setup: func() { s.nats() },
			wantCode: http.StatusServiceUnavailable,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			rec := s.serve(tc.method, tc.path, tc.spec, tc.revision, tc.token)

			s.Equal(tc.wantCode, rec.Code)
			if tc.wantBody != "" {
				s.JSONEq(tc.wantBody, rec.Body.String())
			}
		})
	}
}

func (s *ClusterPublicTestSuite) TestOff() {
	tests := []struct {
		name     string
		method   string
		wantCode int
	}{
		{
			name:     "when there is no bucket, a read is a 503",
			method:   http.MethodGet,
			wantCode: http.StatusServiceUnavailable,
		},
		{
			name:     "when there is no bucket, a write is a 503",
			method:   http.MethodPut,
			wantCode: http.StatusServiceUnavailable,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv := server.New(slog.New(slog.DiscardHandler), authtoken.Keys{signingKey}, nil,
				cluster.Deps{})
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))
			body, contentType := s.form(specYAML, "")
			req := httptest.NewRequest(tc.method, "/api/cluster", body)
			req.Header.Set("Content-Type", contentType)
			req.Header.Set("Authorization", "Bearer "+token(types.RoleAdmin))
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			s.Equal(tc.wantCode, rec.Code)
		})
	}
}

func TestClusterPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ClusterPublicTestSuite))
}

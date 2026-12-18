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
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-cluster-group"}

// ClusterPublicTestSuite runs requests through the group's generated
// routes, with the auth, the decoding and the status mapping of the
// endpoint runtime, as the controller serves them.
type ClusterPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	store *mocks.MockStore
}

func (s *ClusterPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.store = mocks.NewMockStore(s.ctrl)
}

func token(
	role types.Role,
) string {
	//nolint:errcheck // the signing key of the tests is valid
	t, _ := authtoken.New().Generate(signingKey, []types.Role{role}, "test", nil, nil)

	return t
}

// form is a multipart form with the spec as the file, and the revision
// that the writer read when it is not "".
func form(
	spec string,
	revision string,
) (*bytes.Buffer, string) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if revision != "" {
		//nolint:errcheck // a write to a bytes.Buffer does not fail
		_ = w.WriteField("revision", revision)
	}
	//nolint:errcheck // a write to a bytes.Buffer does not fail
	part, _ := w.CreateFormFile("file", "cluster.yaml")
	//nolint:errcheck // a write to a bytes.Buffer does not fail
	_, _ = part.Write([]byte(spec))
	_ = w.Close()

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
		cluster.Deps{Store: s.store})
	e := echo.New()
	srv.Mount(e, gen.Routes(srv))
	body, contentType := form(spec, revision)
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
			name:   "when the controller has no spec, it is a 404",
			method: http.MethodGet, path: "/api/cluster", token: token(types.RoleRead),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any()).
					Return(clusterspec.Spec{}, uint64(0), clusterspec.ErrNotFound)
			},
			wantCode: http.StatusNotFound,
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
				s.store.EXPECT().Put(gomock.Any(), gomock.Any(), uint64(3)).
					Return(uint64(0), clusterspec.ErrConflict)
			},
			wantCode: http.StatusConflict,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			rec := s.serve(tc.method, tc.path, tc.spec, tc.revision, tc.token)

			s.Equal(tc.wantCode, rec.Code)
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
			body, contentType := form(specYAML, "")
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

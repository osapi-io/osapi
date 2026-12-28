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

package extension_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/extension"
	"github.com/osapi-io/osapi/internal/controller/endpoints/extension/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/extension/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-extension-group"}

// token is a token with perms. The test binary registers only this group,
// so a role does not resolve to the permissions of the other groups.
func token(
	perms ...string,
) string {
	//nolint:errcheck // the signing key of the tests is valid
	t, _ := authtoken.New().Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, nil)

	return t
}

// ExtensionPublicTestSuite runs requests through the group's generated
// routes, with the auth, the decoding and the status mapping of the
// endpoint runtime, as the controller serves them.
type ExtensionPublicTestSuite struct {
	suite.Suite

	ctrl       *gomock.Controller
	jobs       *mocks.MockJobs
	extensions *mocks.MockExtensions
}

func (s *ExtensionPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.jobs = mocks.NewMockJobs(s.ctrl)
	s.extensions = mocks.NewMockExtensions(s.ctrl)
}

func (s *ExtensionPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *ExtensionPublicTestSuite) TestRoutes() {
	tests := []struct {
		name         string
		method       string
		path         string
		token        string
		setup        func()
		validateFunc func(rec *httptest.ResponseRecorder)
	}{
		{
			name:   "when a token with extension:read lists the extensions, it is a 200",
			method: http.MethodGet,
			path:   "/api/extension",
			token:  token("extension:read"),
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{{
					Hostname: "web-01", Extensions: []types.Extension{{Name: "acme.backup"}},
				}}, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
				s.extensions.EXPECT().Verify(gomock.Any(), gomock.Any()).
					Return([]types.Extension{{Name: "acme.backup", SumStatus: types.SumDevel}})
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusOK, rec.Code)
				s.Contains(rec.Body.String(), `"name":"acme.backup"`)
				s.Contains(rec.Body.String(), `"hosts":["web-01"]`)
				s.Contains(rec.Body.String(), `"total_items":1`)
			},
		},
		{
			name:   "when a token with no extension:read lists the extensions, it is a 403",
			method: http.MethodGet,
			path:   "/api/extension",
			token:  token("agent:read"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusForbidden, rec.Code)
				s.Contains(rec.Body.String(), "extension:read")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			srv := server.New(slog.New(slog.DiscardHandler), authtoken.Keys{signingKey}, nil,
				extension.Deps{Jobs: s.jobs, Extensions: s.extensions})
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			tc.validateFunc(rec)
		})
	}
}

func TestExtensionPublicTestSuite(t *testing.T) { suite.Run(t, new(ExtensionPublicTestSuite)) }

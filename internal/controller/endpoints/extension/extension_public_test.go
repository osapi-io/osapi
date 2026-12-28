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
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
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
		body         string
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
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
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
			name:   "when an admin disables an extension at a version, it is a 204",
			method: http.MethodPost,
			path:   "/api/extension/acme.backup/disable",
			body:   `{"version":"v0.4.0","reason":"a bug"}`,
			token:  token("extension:write"),
			setup: func() {
				s.jobs.EXPECT().DisableExtension(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, d types.ExtensionDenial) error {
						s.Equal("acme.backup", d.Name)
						s.Equal("v0.4.0", d.Version)
						s.Equal("a bug", d.Reason)
						s.Equal("test", d.By)

						return nil
					})
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNoContent, rec.Code)
			},
		},
		{
			name:   "when an admin disables a reconciler with a hyphen in its name, it is a 204",
			method: http.MethodPost,
			path:   "/api/extension/acme.backup-sweep/disable",
			body:   `{"reason":"a bug"}`,
			token:  token("extension:write"),
			setup: func() {
				s.jobs.EXPECT().DisableExtension(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, d types.ExtensionDenial) error {
						s.Equal("acme.backup-sweep", d.Name)

						return nil
					})
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNoContent, rec.Code)
			},
		},
		{
			name:   "when a disable has no reason, it is a 400",
			method: http.MethodPost,
			path:   "/api/extension/acme.backup/disable",
			body:   `{}`,
			token:  token("extension:write"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusBadRequest, rec.Code)
				s.Contains(rec.Body.String(), "reason")
			},
		},
		{
			name:   "when a disable names a built-in, it is a 400",
			method: http.MethodPost,
			path:   "/api/extension/sysctl/disable",
			body:   `{"reason":"a bug"}`,
			token:  token("extension:write"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusBadRequest, rec.Code)
				s.Contains(rec.Body.String(), "not the name of an extension")
			},
		},
		{
			name:   "when a token with no extension:write disables an extension, it is a 403",
			method: http.MethodPost,
			path:   "/api/extension/acme.backup/disable",
			body:   `{"reason":"a bug"}`,
			token:  token("extension:read"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusForbidden, rec.Code)
			},
		},
		{
			name:   "when an admin enables an extension, it is a 204",
			method: http.MethodPost,
			path:   "/api/extension/acme.backup/enable",
			body:   `{}`,
			token:  token("extension:write"),
			setup: func() {
				s.jobs.EXPECT().EnableExtension(gomock.Any(), "acme.backup", "").Return(nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNoContent, rec.Code)
			},
		},
		{
			name:   "when an admin enables a gohai collector with a hyphen in its vendor, it is a 204",
			method: http.MethodPost,
			path:   "/api/extension/acme-corp.raid_health/enable",
			body:   `{}`,
			token:  token("extension:write"),
			setup: func() {
				s.jobs.EXPECT().
					EnableExtension(gomock.Any(), "acme-corp.raid_health", "").
					Return(nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNoContent, rec.Code)
			},
		},
		{
			name:   "when the deny list has no entry to enable, it is a 404",
			method: http.MethodPost,
			path:   "/api/extension/acme.backup/enable",
			body:   `{"version":"v0.4.0"}`,
			token:  token("extension:write"),
			setup: func() {
				s.jobs.EXPECT().EnableExtension(gomock.Any(), "acme.backup", "v0.4.0").
					Return(fmt.Errorf("%w: the deny list has no entry of acme.backup@v0.4.0",
						job.ErrNotFound))
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNotFound, rec.Code)
				s.Contains(rec.Body.String(), "no entry of acme.backup@v0.4.0")
			},
		},
		{
			name:   "when a token with extension:read lists the approval list, it is a 200",
			method: http.MethodGet,
			path:   "/api/extension/approval?state=pending",
			token:  token("extension:read"),
			setup: func() {
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
					{ID: "cb9d237c8a48b7f7", State: types.ExtensionPending},
					{ID: "33cc", State: types.ExtensionDenied},
				}, nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusOK, rec.Code)
				s.Contains(rec.Body.String(), `"total_items":1`)
				s.Contains(rec.Body.String(), `"state_counts":{"denied":1,"pending":1}`)
			},
		},
		{
			name:   "when a list names a state that is not one, it is a 400",
			method: http.MethodGet,
			path:   "/api/extension/approval?state=admitted",
			token:  token("extension:read"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusBadRequest, rec.Code)
			},
		},
		{
			name:   "when a token with extension:read gets an entry, it is a 200 with its powers",
			method: http.MethodGet,
			path:   "/api/extension/approval/cb9d237c8a48b7f7",
			token:  token("extension:read"),
			setup: func() {
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{{
					ID: "cb9d237c8a48b7f7", State: types.ExtensionPending,
					Parts: []types.ExtensionPart{{
						Name: "acme.backup", Powers: types.ExtensionPowers{Runs: []string{"tar"}},
					}},
				}}, nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusOK, rec.Code)
				s.Contains(rec.Body.String(), `"powers":{"runs":["tar"]}`)
			},
		},
		{
			name:   "when the approval list has no entry of the ID, it is a 404",
			method: http.MethodGet,
			path:   "/api/extension/approval/0000",
			token:  token("extension:read"),
			setup: func() {
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNotFound, rec.Code)
			},
		},
		{
			name:   "when a token with extension:approve approves an entry, it is a 204",
			method: http.MethodPost,
			path:   "/api/extension/approval/cb9d237c8a48b7f7/approve",
			token:  token("extension:approve"),
			setup: func() {
				s.jobs.EXPECT().DecideExtensionApproval(gomock.Any(), gomock.Any()).
					Return(types.ExtensionApproval{}, nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNoContent, rec.Code)
			},
		},
		{
			name: "when a token with extension:write and no extension:approve approves an " +
				"entry, it is a 403",
			method: http.MethodPost,
			path:   "/api/extension/approval/cb9d237c8a48b7f7/approve",
			token:  token("extension:write"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusForbidden, rec.Code)
				s.Contains(rec.Body.String(), "extension:approve")
			},
		},
		{
			name:   "when the entry of an approval is not pending, it is a 404",
			method: http.MethodPost,
			path:   "/api/extension/approval/22bb/approve",
			token:  token("extension:approve"),
			setup: func() {
				s.jobs.EXPECT().DecideExtensionApproval(gomock.Any(), gomock.Any()).
					Return(types.ExtensionApproval{}, fmt.Errorf("%w: no pending entry 22bb",
						job.ErrNotFound))
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNotFound, rec.Code)
				s.Contains(rec.Body.String(), "no pending entry 22bb")
			},
		},
		{
			name:   "when a token with extension:approve denies an entry with a reason, it is a 204",
			method: http.MethodPost,
			path:   "/api/extension/approval/cb9d237c8a48b7f7/deny",
			body:   `{"reason":"it reads the keys of the agent"}`,
			token:  token("extension:approve"),
			setup: func() {
				s.jobs.EXPECT().DecideExtensionApproval(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, d types.ExtensionApproval) (types.ExtensionApproval, error) {
						s.Equal("it reads the keys of the agent", d.Reason)

						return d, nil
					})
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNoContent, rec.Code)
			},
		},
		{
			name:   "when a deny has no reason, it is a 400",
			method: http.MethodPost,
			path:   "/api/extension/approval/cb9d237c8a48b7f7/deny",
			body:   `{}`,
			token:  token("extension:approve"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusBadRequest, rec.Code)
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
			var body io.Reader
			if tc.body != "" {
				body = strings.NewReader(tc.body)
			}
			srv := server.New(slog.New(slog.DiscardHandler), authtoken.Keys{signingKey}, nil,
				extension.Deps{Jobs: s.jobs, Extensions: s.extensions})
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))
			req := httptest.NewRequest(tc.method, tc.path, body)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			tc.validateFunc(rec)
		})
	}
}

func TestExtensionPublicTestSuite(t *testing.T) { suite.Run(t, new(ExtensionPublicTestSuite)) }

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

package build_test

import (
	"context"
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
	"github.com/osapi-io/osapi/internal/controller/endpoints/build"
	"github.com/osapi-io/osapi/internal/controller/endpoints/build/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/build/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-build-group"}

// token is a token with perms. The test binary registers only this group,
// so a role does not resolve to the permissions of the other groups.
func token(
	perms ...string,
) string {
	//nolint:errcheck // the signing key of the tests is valid
	t, _ := authtoken.New().Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, nil)

	return t
}

// sum is a SHA-256 of the tests.
const sum = "9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809"

// BuildPublicTestSuite runs requests through the group's generated routes,
// with the auth, the decoding and the status mapping of the endpoint
// runtime, as the controller serves them.
type BuildPublicTestSuite struct {
	suite.Suite

	ctrl       *gomock.Controller
	key        *mocks.MockKey
	jobs       *mocks.MockJobs
	controller *mocks.MockSigner
}

func (s *BuildPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.key = mocks.NewMockKey(s.ctrl)
	s.jobs = mocks.NewMockJobs(s.ctrl)
	s.controller = mocks.NewMockSigner(s.ctrl)
}

func (s *BuildPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *BuildPublicTestSuite) TestRoutes() {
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
			name:   "when a token with build:read lists the keys, it is a 200",
			method: http.MethodGet,
			path:   "/api/build/key",
			token:  token("build:read"),
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusOK, rec.Code)
				s.Contains(rec.Body.String(), `"number":2`)
				s.Contains(rec.Body.String(), `"total_items":1`)
			},
		},
		{
			name:   "when a token with build:sign signs a build, it is a 200 with the signature",
			method: http.MethodPost,
			path:   "/api/build/signature",
			body:   `{"sha256":"` + sum + `","extensions":[{"module":"github.com/acme/osapi-backup","module_version":"v0.4.0","sum":"h1:backup="}]}`,
			token:  token("build:sign"),
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
					approval(module, types.ExtensionApproved),
				}, nil)
				s.key.EXPECT().Sign(gomock.Any(), gomock.Any()).Return([]byte{1}, nil)
				s.jobs.EXPECT().PutBuildSignature(gomock.Any(), gomock.Any()).Return(nil)
				s.controller.EXPECT().SignContext(gomock.Any(), gomock.Any()).Return([]byte{2}, nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusOK, rec.Code)
				s.Contains(rec.Body.String(), `"sha256":"`+sum+`"`)
				s.Contains(rec.Body.String(), `"module":"github.com/acme/osapi-backup"`)
			},
		},
		{
			name:   "when a token with build:write and no build:sign signs a build, it is a 403",
			method: http.MethodPost,
			path:   "/api/build/signature",
			body:   `{"sha256":"` + sum + `"}`,
			token:  token("build:write"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusForbidden, rec.Code)
				s.Contains(rec.Body.String(), "build:sign")
			},
		},
		{
			name:   "when a signature names a SHA-256 in capitals, it is a 400",
			method: http.MethodPost,
			path:   "/api/build/signature",
			body:   `{"sha256":"` + strings.ToUpper(sum) + `"}`,
			token:  token("build:sign"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusBadRequest, rec.Code)
				s.Contains(rec.Body.String(), "is not a SHA-256")
			},
		},
		{
			name:   "when the controller has no key that signs, it is a 409",
			method: http.MethodPost,
			path:   "/api/build/signature",
			body:   `{"sha256":"` + sum + `"}`,
			token:  token("build:sign"),
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return(nil, nil)
				s.key.EXPECT().PublicKey().Return(pub)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusConflict, rec.Code)
				s.Contains(rec.Body.String(), "osapi client build key create makes one")
			},
		},
		{
			name: "when a build has the module of an extension that the fleet disabled, it is a " +
				"409 that names the module and the reason",
			method: http.MethodPost,
			path:   "/api/build/signature",
			body:   `{"sha256":"` + sum + `","extensions":[{"module":"github.com/acme/osapi-backup","module_version":"v0.4.0"}]}`,
			token:  token("build:sign"),
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).
					Return([]types.ExtensionDenial{denial("")}, nil)
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "web-01", Extensions: []types.Extension{reported("v0.4.0")}},
				}, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusConflict, rec.Code)
				s.Contains(
					rec.Body.String(),
					"the build has the module github.com/acme/osapi-backup@v0.4.0",
				)
				s.Contains(rec.Body.String(), "it deletes the wrong backups")
			},
		},
		{
			name: "when a module of a build waits for an approval, it is a 409 that names the " +
				"request and the command that approves it",
			method: http.MethodPost,
			path:   "/api/build/signature",
			body:   `{"sha256":"` + sum + `","extensions":[{"module":"github.com/acme/osapi-backup","module_version":"v0.4.0","sum":"h1:backup="}],"parts":[{"name":"acme.backup","module":"github.com/acme/osapi-backup","powers":{"runs":["tar"]}}]}`,
			token:  token("build:sign"),
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().RequestExtensionApprovals(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, r []types.ExtensionApproval) ([]types.ExtensionApproval, error) {
						s.Equal([]string{"tar"}, r[0].Parts[0].Powers.Runs)

						return []types.ExtensionApproval{
							approval(module, types.ExtensionPending),
						}, nil
					})
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusConflict, rec.Code)
				s.Contains(rec.Body.String(), "(request 3f2a9c1d0b7e4a56)")
				s.Contains(rec.Body.String(), "osapi client extension approval approve --id")
			},
		},
		{
			name:   "when the deny list does not read, it is a 500 that says so",
			method: http.MethodPost,
			path:   "/api/build/signature",
			body:   `{"sha256":"` + sum + `"}`,
			token:  token("build:sign"),
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusInternalServerError, rec.Code)
				s.Contains(rec.Body.String(), "the deny list of the extensions does not read")
			},
		},
		{
			name:   "when a token with build:read gets a signature of a revoked key, it is a 409",
			method: http.MethodGet,
			path:   "/api/build/signature/" + sum,
			token:  token("build:read"),
			setup: func() {
				s.jobs.EXPECT().BuildSignature(gomock.Any(), sum).
					Return(types.BuildSignature{Key: 2, SHA256: sum}, nil)
				revoked := key2
				revoked.RevokedAt = at
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{revoked}, nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusConflict, rec.Code)
				s.Contains(rec.Body.String(), "build key 2, which signed the build, is revoked")
			},
		},
		{
			name:   "when an admin revokes a key that the fleet does not have, it is a 404",
			method: http.MethodPost,
			path:   "/api/build/key/9/revoke",
			token:  token("build:write"),
			setup: func() {
				s.changedOnce(nil)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusNotFound, rec.Code)
				s.Contains(rec.Body.String(), "the fleet has no build key 9")
			},
		},
		{
			name:   "when a token with build:read rotates a key, it is a 403",
			method: http.MethodPost,
			path:   "/api/build/key/2/rotate",
			token:  token("build:read"),
			setup:  func() {},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusForbidden, rec.Code)
				s.Contains(rec.Body.String(), "build:write")
			},
		},
		{
			name:   "when the controller has a key that signs, a create is a 409",
			method: http.MethodPost,
			path:   "/api/build/key",
			token:  token("build:write"),
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
			},
			validateFunc: func(rec *httptest.ResponseRecorder) {
				s.Equal(http.StatusConflict, rec.Code)
				s.Contains(rec.Body.String(), "this controller signs with build key 2")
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
				build.Deps{Key: s.key, Jobs: s.jobs, Controller: s.controller, Hostname: "ops-01"})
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

// changedOnce runs the change of the keys on list one time.
func (s *BuildPublicTestSuite) changedOnce(
	list []types.BuildKey,
) {
	s.jobs.EXPECT().ChangeBuildKeys(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ any, change func([]types.BuildKey) ([]types.BuildKey, error)) error {
			_, err := change(list)

			return err
		})
}

func TestBuildPublicTestSuite(t *testing.T) { suite.Run(t, new(BuildPublicTestSuite)) }

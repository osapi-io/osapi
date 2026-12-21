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

package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var testSigningKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-middleware"}

type MiddlewarePublicTestSuite struct {
	suite.Suite

	tokenManager *authtoken.Token
}

func (s *MiddlewarePublicTestSuite) SetupSuite() {
	s.tokenManager = authtoken.New()
}

func (s *MiddlewarePublicTestSuite) generateToken(
	roles []types.Role,
) string {
	token, err := s.tokenManager.Generate(testSigningKey, roles, "test-subject", nil, nil)
	s.Require().NoError(err)

	return token
}

func (s *MiddlewarePublicTestSuite) generateTokenWithPerms(
	roles []types.Role,
	permissions []string,
) string {
	token, err := s.tokenManager.Generate(testSigningKey, roles, "test-subject", permissions, nil)
	s.Require().NoError(err)

	return token
}

func (s *MiddlewarePublicTestSuite) TestAuthenticate() {
	tests := []struct {
		name         string
		header       string
		roles        authtoken.CustomRoles
		validateFunc func(claims *authtoken.CustomClaims, perms map[authtoken.Permission]bool, refusal *endpoint.ErrorResponse)
		// wantSpan is the text of each attribute of the request span.
		wantSpan map[string]string
	}{
		{
			name:   "when a token of a custom role gives its subject and the permissions of the role",
			header: "Bearer " + s.generateToken([]types.Role{"web"}),
			roles:  authtoken.CustomRoles{"web": {"agent:read"}},
			validateFunc: func(claims *authtoken.CustomClaims, perms map[authtoken.Permission]bool, refusal *endpoint.ErrorResponse) {
				s.Require().Nil(refusal)
				s.Equal("test-subject", claims.Subject)
				s.True(authtoken.HasPermission(perms, authtoken.Permission("agent:read")))
				s.False(authtoken.HasPermission(perms, authtoken.Permission("audit:read")))
			},
			wantSpan: map[string]string{
				"enduser.id":       "test-subject",
				"osapi.auth.roles": `["web"]`,
			},
		},
		{
			name: "when the permissions of the token replace those of its roles",
			header: "Bearer " + s.generateTokenWithPerms(
				[]types.Role{types.RoleAdmin}, []string{"agent:read"}),
			validateFunc: func(_ *authtoken.CustomClaims, perms map[authtoken.Permission]bool, refusal *endpoint.ErrorResponse) {
				s.Require().Nil(refusal)
				s.True(authtoken.HasPermission(perms, authtoken.Permission("agent:read")))
				s.False(authtoken.HasPermission(perms, authtoken.Permission("audit:read")))
			},
		},
		{
			name:   "when there is no header",
			header: "",
			validateFunc: func(_ *authtoken.CustomClaims, _ map[authtoken.Permission]bool, refusal *endpoint.ErrorResponse) {
				s.Equal(&endpoint.ErrorResponse{
					Error: "Bearer token required", Reason: types.ReasonUnauthorized,
				}, refusal)
			},
		},
		{
			name:   "when the header is not a bearer token",
			header: "Basic YWxpY2U6c2VjcmV0",
			validateFunc: func(_ *authtoken.CustomClaims, _ map[authtoken.Permission]bool, refusal *endpoint.ErrorResponse) {
				s.Equal("Bearer token required", refusal.Error)
			},
		},
		{
			name:   "when the token is not valid",
			header: "Bearer not-a-token",
			validateFunc: func(_ *authtoken.CustomClaims, _ map[authtoken.Permission]bool, refusal *endpoint.ErrorResponse) {
				s.Require().NotNil(refusal)
				s.Contains(refusal.Error, "Invalid token: ")
				s.Equal(types.ReasonUnauthorized, refusal.Reason)
			},
			wantSpan: map[string]string{},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
			ctx, span := tp.Tracer("test").Start(context.Background(), "GET /api/agent")

			claims, perms, refusal := api.Authenticate(
				ctx,
				tc.header,
				s.tokenManager,
				authtoken.Keys{testSigningKey},
				tc.roles,
			)
			tc.validateFunc(claims, perms, refusal)

			span.End()
			s.Require().Len(recorder.Ended(), 1)
			got := map[string]string{}
			for _, kv := range recorder.Ended()[0].Attributes() {
				got[string(kv.Key)] = kv.Value.String()
				// The span names the caller, never the token.
				s.NotContains(kv.Value.String(), strings.TrimPrefix(tc.header, "Bearer "))
			}
			if tc.wantSpan != nil {
				s.Equal(tc.wantSpan, got)
			}
		})
	}
}

func (s *MiddlewarePublicTestSuite) TestScopeMiddleware() {
	contextKey := "BearerAuthScopes"

	validation.RegisterTargetValidator(
		func(_ context.Context) ([]validation.AgentTarget, error) {
			return []validation.AgentTarget{
				{
					MachineID: "m-web1", Hostname: "web-01", Verified: true,
					Labels: map[string]string{"group": "web"},
				},
				{MachineID: "m-db1", Hostname: "db-01", Verified: true},
			}, nil
		},
	)

	// bearer is the Authorization header of a token with roles.
	bearer := func(roles ...types.Role) func() string {
		return func() string { return "Bearer " + s.generateToken(roles) }
	}
	// header is a fixed Authorization header.
	header := func(h string) func() string {
		return func() string { return h }
	}
	// scoped is the Authorization header of an admin token with targets.
	scoped := func(targets ...string) func() string {
		return func() string {
			token, err := s.tokenManager.Generate(
				testSigningKey, []types.Role{types.RoleAdmin}, "test-subject", nil, targets,
			)
			s.Require().NoError(err)

			return "Bearer " + token
		}
	}
	// refused checks that the handler did not run, and the status code.
	refused := func(code int) func(scopeResult) {
		return func(got scopeResult) {
			s.False(got.called)
			s.Equal(code, got.rec.Code)
		}
	}
	ran := func(got scopeResult) {
		s.True(got.called)
	}

	tests := []struct {
		name string
		// header is the Authorization header of the request, or none.
		header func() string
		// scopes are the scopes that the route declares. With nil, the
		// route sets none.
		scopes       []string
		customRoles  authtoken.CustomRoles
		hostname     string
		validateFunc func(got scopeResult)
	}{
		{
			name:         "when there is no auth header it is a 401",
			header:       header(""),
			scopes:       []string{"trace:read"},
			validateFunc: refused(http.StatusUnauthorized),
		},
		{
			name:         "when the auth header is not bearer it is a 401",
			header:       header("Basic dXNlcjpwYXNz"),
			scopes:       []string{"trace:read"},
			validateFunc: refused(http.StatusUnauthorized),
		},
		{
			name:         "when the token is not valid it is a 401",
			header:       header("Bearer invalid-token-string"),
			scopes:       []string{"trace:read"},
			validateFunc: refused(http.StatusUnauthorized),
		},
		{
			name: "when the key of the token is not in the list it is a 401",
			header: func() string {
				t, err := s.tokenManager.Generate(
					authtoken.Key{ID: "removed", Secret: "a-key-that-the-controller-dropped"},
					[]types.Role{types.RoleAdmin}, "test-subject", nil, nil,
				)
				s.Require().NoError(err)

				return "Bearer " + t
			},
			scopes: []string{"trace:read"},
			validateFunc: func(got scopeResult) {
				refused(http.StatusUnauthorized)(got)
				s.Contains(got.rec.Body.String(), `unknown kid \"removed\"`)
			},
		},
		{
			name:   "when the token is admin it puts the subject and roles on the request",
			header: bearer(types.RoleAdmin),
			scopes: []string{"trace:read"},
			validateFunc: func(got scopeResult) {
				s.True(got.called)
				s.Equal("test-subject", got.subject)
				s.Equal([]types.Role{types.RoleAdmin}, got.roles)
			},
		},
		{
			name:   "when the token is read it puts the subject and the read role on the request",
			header: bearer(types.RoleRead),
			scopes: []string{"trace:read"},
			validateFunc: func(got scopeResult) {
				s.True(got.called)
				s.Equal("test-subject", got.subject)
				s.Equal([]types.Role{types.RoleRead}, got.roles)
			},
		},
		{
			name:         "when the read role lacks dns:write it is a 403",
			header:       bearer(types.RoleRead),
			scopes:       []string{"dns:write"},
			validateFunc: refused(http.StatusForbidden),
		},
		{
			name:   "when the route declares no scope an admin token is refused",
			header: bearer(types.RoleAdmin),
			validateFunc: func(got scopeResult) {
				refused(http.StatusForbidden)(got)
				s.Contains(got.rec.Body.String(), "The route declares no permission")
			},
		},
		{
			name:         "when the route declares an empty list of scopes it is refused",
			header:       bearer(types.RoleAdmin),
			scopes:       []string{},
			validateFunc: refused(http.StatusForbidden),
		},
		{
			// The custom role shadows admin.
			name:         "when a custom role grants the scope the handler runs",
			header:       bearer(types.RoleAdmin),
			scopes:       []string{"trace:read"},
			customRoles:  customOf(map[string][]string{"admin": {"trace:read", "health:read"}}),
			validateFunc: ran,
		},
		{
			name:         "when a custom role lacks the scope it is a 403",
			header:       bearer(types.RoleAdmin),
			scopes:       []string{"trace:read"},
			customRoles:  customOf(map[string][]string{"admin": {"health:read"}}),
			validateFunc: refused(http.StatusForbidden),
		},
		{
			name: "when the token has a direct permission for the scope the handler runs",
			header: func() string {
				return "Bearer " + s.generateTokenWithPerms(
					[]types.Role{types.RoleAdmin}, []string{"trace:read"},
				)
			},
			scopes:       []string{"trace:read"},
			validateFunc: ran,
		},
		{
			name: "when the direct permissions of the token lack the scope it is a 403",
			header: func() string {
				return "Bearer " + s.generateTokenWithPerms(
					[]types.Role{types.RoleAdmin}, []string{"health:read"},
				)
			},
			scopes:       []string{"trace:read"},
			validateFunc: refused(http.StatusForbidden),
		},
		{
			name:     "when the token has no target scope each host runs",
			header:   scoped(),
			scopes:   []string{"trace:read"},
			hostname: "_all",
			validateFunc: func(got scopeResult) {
				s.True(got.called)
				s.Nil(authtoken.TargetsFrom(got.ctx))
			},
		},
		{
			// The handler has the permissions and the subject of the token.
			name:     "when the host is in the scope the handler runs with the scope",
			header:   scoped("group:web"),
			scopes:   []string{"trace:read"},
			hostname: "web-01",
			validateFunc: func(got scopeResult) {
				s.True(got.called)
				s.Equal([]string{"group:web"}, authtoken.TargetsFrom(got.ctx))
				s.True(authtoken.Granted(got.ctx, "trace:read"))
				s.Equal("test-subject", authtoken.SubjectFrom(got.ctx))
			},
		},
		{
			name:         "when the label target is in the scope the handler runs",
			header:       scoped("group:web"),
			scopes:       []string{"trace:read"},
			hostname:     "group:web",
			validateFunc: ran,
		},
		{
			name:         "when the route has no host a scoped token runs",
			header:       scoped("group:web"),
			scopes:       []string{"trace:read"},
			validateFunc: ran,
		},
		{
			name:     "when the host is outside the scope it is a 403",
			header:   scoped("group:web"),
			scopes:   []string{"trace:read"},
			hostname: "db-01",
			validateFunc: func(got scopeResult) {
				refused(http.StatusForbidden)(got)
				s.Contains(got.rec.Body.String(), `outside the token's target scope`)
			},
		},
		{
			name:         "when a scoped token targets _all it is a 403",
			header:       scoped("group:web"),
			scopes:       []string{"trace:read"},
			hostname:     "_all",
			validateFunc: refused(http.StatusForbidden),
		},
		{
			name:         "when a scoped token targets _any it is a 403",
			header:       scoped("web-01"),
			scopes:       []string{"trace:read"},
			hostname:     "_any",
			validateFunc: refused(http.StatusForbidden),
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var got scopeResult
			testHandler := api.StrictHandlerFunc(
				func(ctx *echo.Context, _ interface{}) (interface{}, error) {
					got.called = true
					got.ctx = ctx.Request().Context()
					got.subject, _ = ctx.Get(api.ContextKeySubject).(string)
					got.roles, _ = ctx.Get(api.ContextKeyRoles).([]types.Role)

					return "ok", nil
				},
			)

			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if h := tt.header(); h != "" {
				req.Header.Set("Authorization", h)
			}
			got.rec = httptest.NewRecorder()

			ctx := e.NewContext(req, got.rec)
			if tt.scopes != nil {
				ctx.Set(contextKey, tt.scopes)
			}
			if tt.hostname != "" {
				ctx.SetPathValues(echo.PathValues{{Name: "hostname", Value: tt.hostname}})
			}

			wrapped := api.ExportScopeMiddleware(
				testHandler,
				s.tokenManager,
				authtoken.Keys{testSigningKey},
				contextKey,
				tt.customRoles,
			)
			_, err := wrapped(ctx, nil)
			s.Require().NoError(err)

			tt.validateFunc(got)
		})
	}
}

// scopeResult is what a request through the scope middleware did: whether
// the handler ran, with the context and the identity that it got, and the
// response.
type scopeResult struct {
	called  bool
	ctx     context.Context
	subject string
	roles   []types.Role
	rec     *httptest.ResponseRecorder
}

func TestMiddlewarePublicTestSuite(t *testing.T) {
	suite.Run(t, new(MiddlewarePublicTestSuite))
}

// customOf is m as the custom roles of the config.
func customOf(
	m map[string][]string,
) authtoken.CustomRoles {
	if m == nil {
		return nil
	}
	out := make(authtoken.CustomRoles, len(m))
	for role, perms := range m {
		out[authtoken.Role(role)] = authtoken.PermissionsOf(perms)
	}

	return out
}

// Copyright (c) 2024 John Dewey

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

package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/telemetry/respspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Context key constants for injecting user identity into handlers, and the
// operationId of the route, which its audit entry records.
const (
	ContextKeySubject     = "auth.subject"
	ContextKeyRoles       = "auth.roles"
	ContextKeyTargets     = "auth.targets"
	ContextKeyOperationID = "api.operation_id"
)

// TokenValidator parses and validates JWT tokens.
type TokenValidator interface {
	Validate(
		tokenString string,
		keys authtoken.Keys,
	) (*authtoken.CustomClaims, error)
}

// Authenticate checks the bearer token of header, an Authorization header,
// and resolves the permissions of its roles and its own permissions.
// ScopeMiddleware and the MCP server of /mcp use it, so the two checks
// cannot become different. A refusal is the body of the 401. The span of
// the request in ctx gets who made it: the token's subject and roles,
// never the token.
func Authenticate(
	ctx context.Context,
	header string,
	tokenManager TokenValidator,
	signingKeys authtoken.Keys,
	customRoles authtoken.CustomRoles,
) (*authtoken.CustomClaims, map[authtoken.Permission]bool, *endpoint.ErrorResponse) {
	if header == "" || !strings.HasPrefix(header, "Bearer ") {
		return nil, nil, &endpoint.ErrorResponse{
			Error:  "Bearer token required",
			Reason: types.ReasonUnauthorized,
		}
	}

	claims, err := tokenManager.Validate(strings.TrimPrefix(header, "Bearer "), signingKeys)
	if err != nil {
		return nil, nil, &endpoint.ErrorResponse{
			Error:  "Invalid token: " + err.Error(),
			Reason: types.ReasonUnauthorized,
		}
	}

	roles := make([]string, 0, len(claims.Roles))
	for _, r := range claims.Roles {
		roles = append(roles, string(r))
	}
	trace.SpanFromContext(ctx).SetAttributes(
		semconv.EnduserIDKey.String(claims.Subject),
		attribute.StringSlice("osapi.auth.roles", roles),
	)

	return claims, authtoken.ResolvePermissions(
		claims.Roles,
		authtoken.PermissionsOf(claims.Permissions),
		customRoles,
	), nil
}

// ScopeMiddleware validates JWT tokens and checks for required permissions.
func ScopeMiddleware(
	handler StrictHandlerFunc,
	tokenManager TokenValidator,
	signingKeys authtoken.Keys,
	contextKey string,
	customRoles authtoken.CustomRoles,
) StrictHandlerFunc {
	return StrictHandlerFunc(
		func(ctx *echo.Context, request interface{}) (response interface{}, err error) {
			// handle runs the handler, then marks that it has its answer, so the
			// encode of the response after it is a span of its own. A route
			// with a host in its path runs only when the host is in the
			// token's target scope.
			handle := func() (interface{}, error) {
				target := ctx.Param("hostname")
				if target != "" && !inScope(ctx.Request(), target) {
					errMsg := fmt.Sprintf(
						"Target %q is outside the token's target scope: %v",
						target,
						targetsOf(ctx.Request()),
					)
					return nil, ctx.JSON(http.StatusForbidden, endpoint.ErrorResponse{
						Error:  errMsg,
						Reason: types.ReasonForbidden,
					})
				}

				response, err := handler(ctx, request)
				respspan.Handled(ctx, response)

				return response, err
			}

			claims, resolved, refusal := authenticate(
				ctx.Request(),
				tokenManager,
				signingKeys,
				customRoles,
			)
			if refusal != nil {
				return nil, ctx.JSON(http.StatusUnauthorized, refusal)
			}

			// Inject user identity into context for handlers and audit logging.
			ctx.Set(ContextKeySubject, claims.Subject)
			ctx.Set(ContextKeyRoles, claims.Roles)
			ctx.Set(ContextKeyTargets, claims.Targets)
			// The permissions go in the context too, for a check in the
			// handler, such as secret:use for a reference to a secret.
			ctx.SetRequest(withClaims(ctx.Request(), claims, resolved))

			// A bearer route that declares no permission is a mistake in its
			// definition. It fails closed: it allows no token, not each one.
			requiredScopes, _ := ctx.Get(contextKey).([]string)
			if len(requiredScopes) == 0 {
				return nil, ctx.JSON(http.StatusForbidden, endpoint.ErrorResponse{
					Error:  "The route declares no permission, so no token can call it",
					Reason: types.ReasonForbidden,
				})
			}

			for _, required := range requiredScopes {
				if authtoken.HasPermission(resolved, authtoken.Permission(required)) {
					return handle()
				}
			}

			errMsg := fmt.Sprintf(
				"Insufficient permissions. Required: %v, resolved: %v",
				requiredScopes,
				resolved,
			)
			return nil, ctx.JSON(http.StatusForbidden, endpoint.ErrorResponse{
				Error:  errMsg,
				Reason: types.ReasonForbidden,
			})
		},
	)
}

// The helpers below read the context of r itself, as net/http code does, so
// the context of each request is the one that a check and a handler get.

// inScope reports whether target is in the target scope of the token of r.
func inScope(
	r *http.Request,
	target string,
) bool {
	return authtoken.InScope(r.Context(), target)
}

// targetsOf is the target scope of the token of r.
func targetsOf(
	r *http.Request,
) []string {
	return authtoken.TargetsFrom(r.Context())
}

// authenticate checks the bearer token of r, as Authenticate does.
func authenticate(
	r *http.Request,
	tokenManager TokenValidator,
	signingKeys authtoken.Keys,
	customRoles authtoken.CustomRoles,
) (*authtoken.CustomClaims, map[authtoken.Permission]bool, *endpoint.ErrorResponse) {
	return Authenticate(
		r.Context(),
		r.Header.Get("Authorization"),
		tokenManager,
		signingKeys,
		customRoles,
	)
}

// withClaims is r with the subject, the permissions and the targets of claims
// in its context, for the handlers and the audit log.
func withClaims(
	r *http.Request,
	claims *authtoken.CustomClaims,
	resolved map[authtoken.Permission]bool,
) *http.Request {
	return r.WithContext(authtoken.WithSubject(
		authtoken.WithPermissions(authtoken.WithTargets(r.Context(), claims.Targets), resolved),
		claims.Subject,
	))
}

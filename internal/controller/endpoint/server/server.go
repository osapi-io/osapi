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

// Package server is the runtime the generated routes of an endpoint group
// call. Each group's gen/api.go lists its routes and registers them here;
// each gen/api_<method>.go decodes the method's typed input and hands it to
// Serve, which runs the method's handler and maps its error to a status.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/mcp"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/telemetry/respspan"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// scopesKey is the context key ScopeMiddleware reads the required
// permissions from. It matches the key oapi-codegen's wrappers set.
const scopesKey = "BearerAuth.Scopes"

// Route is one generated endpoint: its HTTP method, its echo path, its
// operationId, the permission a token needs ("" for a public one), and the
// handler.
type Route struct {
	Method      string
	Path        string
	OperationID string
	Permission  string
	Handler     echo.HandlerFunc
}

// Server is what every generated route shares: what it takes to check a
// token, and the dependencies of each group, by type.
type Server struct {
	logger      *slog.Logger
	tokens      api.TokenValidator
	signingKeys authtoken.Keys
	customRoles authtoken.CustomRoles
	deps        map[reflect.Type]any
}

// New returns the server the generated routes run on. deps are the values
// each group Uses, one of each type.
func New(
	logger *slog.Logger,
	signingKeys authtoken.Keys,
	customRoles authtoken.CustomRoles,
	deps ...any,
) *Server {
	s := &Server{
		logger:      logger.With(slog.String("subsystem", "controller.endpoint")),
		tokens:      authtoken.New(),
		signingKeys: signingKeys,
		customRoles: customRoles,
		deps:        make(map[reflect.Type]any, len(deps)),
	}
	for _, d := range deps {
		s.deps[reflect.TypeOf(d)] = d
	}

	return s
}

// Gate refuses the routes of an extension that a person disabled in the
// fleet. The controller gives it with the deps of the groups. Refusal says
// why the extension name does not run, or nothing when it runs.
type Gate struct {
	Refusal func(ctx context.Context, name string) (string, error)
}

// unreadGate is the error of a route of an extension when the deny list
// does not read: the route does not run an extension that was not checked.
const unreadGate = "the controller could not read the deny list of the extensions: try again"

// gate is the answer of a route of the group g when the gate of s refuses
// it, or false. Only the name of an extension has a dot.
func (s *Server) gate(
	c *echo.Context,
	g *endpoint.Group,
) (bool, error) {
	gate, ok := s.deps[reflect.TypeFor[Gate]()].(Gate)
	if !ok || gate.Refusal == nil || !strings.Contains(g.Name, ".") {
		return false, nil
	}
	why, err := gate.Refusal(c.Request().Context(), g.Name)
	switch {
	case err != nil:
		s.logger.Error("the deny list of the extensions does not read",
			slog.String("group", g.Name), slog.String("error", err.Error()))

		return true, c.JSON(http.StatusServiceUnavailable,
			endpoint.ErrorResponse{Error: unreadGate, Reason: types.ReasonUnavailable})
	case why != "":
		return true, c.JSON(http.StatusConflict,
			endpoint.ErrorResponse{Error: why, Reason: types.ReasonConflict})
	}

	return false, nil
}

// Deps is the value of type D that the server was given. A group whose
// dependencies the controller did not give is a mistake in the wiring:
// Deps reports it to wiring when the routes are made, and the controller
// stops with it before it serves. An empty struct needs no
// wiring: a new group starts with one, and its first field makes the
// controller give it.
func Deps[D any](
	s *Server,
) D {
	d, ok := s.deps[reflect.TypeFor[D]()].(D)
	if t := reflect.TypeFor[D](); !ok && t.Kind() == reflect.Struct && t.NumField() == 0 {
		return d
	}
	if !ok {
		wiring.Report(fmt.Errorf("endpoint: no %s given to the server", reflect.TypeFor[D]()))
	}

	return d
}

// routers are the generated route lists, one per group, in the order their
// gen packages registered.
var routers []func(s *Server) []Route

// Register adds one group's generated routes. Each gen/api.go calls it from
// init.
func Register(
	routes func(s *Server) []Route,
) {
	routers = append(routers, routes)
}

// Handler returns the route registrations for every registered group, and
// /mcp, the MCP server, whose tools are the operations of the groups of the
// served behaviors. A tool that /mcp cannot serve is logged and skipped.
func Handler(
	logger *slog.Logger,
	signingKeys authtoken.Keys,
	customRoles authtoken.CustomRoles,
	deps ...any,
) []func(e *echo.Echo) {
	s := New(logger, signingKeys, customRoles, deps...)

	return []func(e *echo.Echo){
		func(e *echo.Echo) {
			for _, routes := range routers {
				s.Mount(e, routes(s))
			}
			mcp.New(s.logger, e, behavior.All(), s.authenticate).Mount()
		},
	}
}

// authenticate checks the token of a request to /mcp with the check of
// each route: its subject and its permissions.
func (s *Server) authenticate(
	ctx context.Context,
	header string,
) (string, map[authtoken.Permission]bool, *endpoint.ErrorResponse) {
	claims, perms, refusal := api.Authenticate(ctx, header, s.tokens, s.signingKeys, s.customRoles)
	if refusal != nil {
		return "", nil, refusal
	}

	return claims.Subject, perms, nil
}

// Mount adds routes to e, each behind the check that the request's token
// grants its permission. A route with no permission is public.
func (s *Server) Mount(
	e *echo.Echo,
	routes []Route,
) {
	for _, r := range routes {
		if r.Permission == "" {
			e.Add(r.Method, r.Path, r.Handler)

			continue
		}
		e.Add(r.Method, r.Path, s.authorize(r))
	}
}

// authorize wraps a route's handler in the token check.
func (s *Server) authorize(
	r Route,
) echo.HandlerFunc {
	run := api.ScopeMiddleware(
		func(c *echo.Context, _ any) (any, error) {
			return nil, r.Handler(c)
		},
		s.tokens,
		s.signingKeys,
		scopesKey,
		s.customRoles,
	)

	return func(c *echo.Context) error {
		c.Set(scopesKey, []string{r.Permission})
		// Before the token check, so the entry of a refusal names it too.
		c.Set(api.ContextKeyOperationID, r.OperationID)
		_, err := run(c, nil)

		return err
	}
}

// Decoder reads a method's typed input from the request, and says what is
// wrong when it cannot.
type Decoder[In any] func(c *echo.Context) (In, string, bool)

// Serve is the handler of one method: it decodes the input, runs the
// method's handler with the group's dependencies, and writes the output
// with the method's success status, or the error with the status that
// Errors maps it to, or 500.
func Serve[D, In, Out any](
	s *Server,
	g *endpoint.Group,
	method string,
	run func(context.Context, D, In) (Out, error),
	decode Decoder[In],
) echo.HandlerFunc {
	// The generated routes find g by its name. A name that nothing registered
	// is a mistake in the build, which the controller reports before it
	// serves.
	if g == nil {
		err := fmt.Errorf("endpoint %s: the group of the route is not registered", method)
		wiring.Report(err)

		return func(*echo.Context) error { return endpoint.Internal(err.Error(), err) }
	}
	m := g.Method(method)
	deps := Deps[D](s)
	// A pattern that does not compile is a mistake in the definition, which
	// the controller reports before it serves, not a panic in a request.
	if t := reflect.TypeFor[In](); t.Kind() == reflect.Struct {
		if _, err := patternsOf(t); err != nil {
			wiring.Report(fmt.Errorf("endpoint %s %s: %w", g.Name, method, err))
		}
	}

	return func(c *echo.Context) error {
		if refused, err := s.gate(c, g); refused {
			return err
		}
		in, msg, ok := decode(c)
		if !ok {
			return c.JSON(http.StatusBadRequest,
				endpoint.ErrorResponse{Error: msg, Reason: types.ReasonInvalidRequest})
		}
		// Each reference becomes its value here, so the handler, and the
		// job that it queues, get the value. The job client seals it for
		// the target agents.
		if len(secret.References(in)) > 0 {
			if r := resolve(c, s, &in); r != nil {
				return c.JSON(r.code, r.resp)
			}
		}

		out, err := run(c.Request().Context(), deps, in)
		var answer *endpoint.AnswerError
		if errors.As(err, &answer) {
			respspan.Handled(c, out)
			// A 202 is a job that is not done yet: Location names it.
			if answer.Code == http.StatusAccepted {
				id, err := field(out, "job_id")
				if err != nil {
					return err
				}
				c.Response().Header().Set("Location", "/api/job/"+url.PathEscape(id))
			}

			return c.JSON(answer.Code, out)
		}
		if err != nil {
			code, reason := status(s, g, m, c, err)
			msg := err.Error()
			var internal *endpoint.InternalError
			if code == http.StatusInternalServerError && !errors.As(err, &internal) {
				// An error that no rule maps is a failure of the controller,
				// and its text can name a bucket or a URL of NATS. The log
				// has it; the caller gets the request ID to find it.
				msg = failed
			}

			return c.JSON(code, endpoint.ErrorResponse{Error: msg, Reason: reason})
		}

		respspan.Handled(c, out)
		if fs := m.LocationFields(); len(fs) > 0 {
			parts := make([]string, 0, len(fs)+1)
			parts = append(parts, "/api/"+g.Name)
			for _, f := range fs {
				v, err := field(out, f)
				if err != nil {
					return err
				}
				parts = append(parts, url.PathEscape(v))
			}
			c.Response().Header().Set("Location", strings.Join(parts, "/"))
		}
		if m.SuccessStatus() == http.StatusNoContent {
			return c.NoContent(http.StatusNoContent)
		}

		return c.JSON(m.SuccessStatus(), out)
	}
}

// failed is the error of a 500 that is not an endpoint.Internal.
const failed = "the controller failed: its log has the cause, under the X-Request-Id of the response"

// status is the code and the reason that an error maps to, by errors.Is,
// or 500, which is logged with the ID of the request: it is a failure of
// the controller.
func status(
	s *Server,
	g *endpoint.Group,
	m *endpoint.Method,
	c *echo.Context,
	err error,
) (int, types.Reason) {
	for _, e := range m.Mapped() {
		if errors.Is(err, e.Err) {
			return e.Code, e.Reason
		}
	}
	cause := err.Error()
	var internal *endpoint.InternalError
	if errors.As(err, &internal) && internal.Cause != nil {
		cause = internal.Cause.Error()
	}
	s.logger.Error("endpoint failed",
		slog.String("group", g.Name),
		slog.String("method", m.Name),
		slog.String("request_id", requestID(c)),
		slog.String("error", cause))

	return http.StatusInternalServerError, types.ReasonServerError
}

// Path is the echo path of a method: its route, with {param} written as
// :param.
func Path(
	g *endpoint.Group,
	m *endpoint.Method,
) string {
	p := strings.ReplaceAll(g.Path(m), "{", ":")

	return strings.ReplaceAll(p, "}", "")
}

// field is the value of the field of out whose json name is name, as text.
// An output that is not an object is the error.
func field(
	out any,
	name string,
) (string, error) {
	raw, _ := json.Marshal(out)
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return "", fmt.Errorf("the field %s of the output: %w", name, err)
	}

	return fmt.Sprint(fields[name]), nil
}

// requestID is the ID that the RequestID middleware gave the request, which
// the response carries in X-Request-Id, or empty.
func requestID(
	c *echo.Context,
) string {
	return c.Response().Header().Get(echo.HeaderXRequestID)
}

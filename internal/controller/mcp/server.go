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

package mcp

import (
	"context"
	"log/slog"
	"net/http"

	goversion "github.com/caarlos0/go-version"
	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
)

// New is the MCP server of /mcp on e, with the tools of the served
// behaviors of bs. It logs and skips a tool that it cannot serve. auth
// checks the token of each request, and e serves the API request of each
// call.
func New(
	logger *slog.Logger,
	e *echo.Echo,
	bs []*behavior.Behavior,
	auth Authenticator,
) *Server {
	s := &Server{
		logger: logger.With(slog.String("subsystem", "controller.mcp")),
		auth:   auth,
		e:      e,
	}
	tools, errs := Tools(bs)
	for _, err := range errs {
		s.logger.Warn("skipped a tool of /mcp", slog.String("error", err.Error()))
	}
	s.tools = tools
	// No session: each request carries its token, so a restart of the
	// controller does not stop a client, and no tool sends a notification.
	s.handler = mcp.NewStreamableHTTPHandler(s.serverFor, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		Logger:       s.logger,
	})

	return s
}

// Mount serves /mcp on e. A GET or a DELETE gets 405, because the server
// keeps no session to stream or to end.
func (s *Server) Mount() {
	s.e.POST("/mcp", s.serve)
}

// serve checks the token of a request to /mcp, as the routes do, and gives
// the request to the SDK. A request with no token, or with a token that is
// not valid, gets the 401 of the API.
func (s *Server) serve(
	c *echo.Context,
) error {
	req := c.Request()
	subject, perms, refusal := s.auth(req.Context(), req.Header.Get("Authorization"))
	if refusal != nil {
		return c.JSON(http.StatusUnauthorized, refusal)
	}
	ctx := context.WithValue(req.Context(), callerKey{}, caller{
		subject: subject,
		perms:   perms,
		req:     req,
	})
	s.handler.ServeHTTP(c.Response(), req.WithContext(ctx))

	return nil
}

// serverFor is the server of one request: the tools and the resources
// whose permission the token of the request has. The list does not protect a route: the API
// request of a call checks the token again, with its permission and its
// target scope.
func (s *Server) serverFor(
	r *http.Request,
) *mcp.Server {
	c := callerOf(r.Context())
	srv := mcp.NewServer(
		&mcp.Implementation{Name: "osapi", Version: goversion.GetVersionInfo().GitVersion},
		&mcp.ServerOptions{Logger: s.logger},
	)
	srv.AddReceivingMiddleware(s.refusals(c))
	s.addResources(srv, c)
	for _, t := range s.tools {
		if authtoken.HasPermission(c.perms, t.Permission) {
			srv.AddTool(t.Tool, s.call(t))
		}
	}

	return srv
}

// refusals logs each call that the server refuses before it makes the API
// request, with the tool, the subject of the token and the reason, and no
// argument: a tool that the token does not have, arguments that are not an
// object, or a value in a secret field. A refused call writes no audit
// entry, because it changes nothing.
func (s *Server) refusals(
	c caller,
) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			if call, ok := req.(*mcp.CallToolRequest); ok && err != nil {
				s.logger.Warn("refused a call of a tool",
					slog.String("tool", call.Params.Name),
					slog.String("subject", c.subject),
					slog.String("error", err.Error()))
			}

			return res, err
		}
	}
}

// callerOf is the caller in ctx, which serve put there.
func callerOf(
	ctx context.Context,
) caller {
	c, _ := ctx.Value(callerKey{}).(caller)

	return c
}

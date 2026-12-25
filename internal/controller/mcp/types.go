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

// Package mcp is the MCP server of the controller, at /mcp on the listener
// of the API. Each operation of a served behavior is one tool, and a call
// of a tool is one API request, which the echo instance of the controller
// serves in the process.
package mcp

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

// Authenticator checks the Authorization header of a request to /mcp, as
// ScopeMiddleware checks the header of a route: its subject and the
// permissions that it resolves to, or the body of a 401. ctx has the span
// of the request, which gets who made it.
type Authenticator func(
	ctx context.Context,
	header string,
) (string, map[authtoken.Permission]bool, *endpoint.ErrorResponse)

// Server serves /mcp: the tools that it made from the registry when the
// controller started, for each token.
type Server struct {
	logger *slog.Logger
	tools  []*Tool
	auth   Authenticator
	// e serves the API request of each call, in the process.
	e *echo.Echo
	// handler is the streamable HTTP handler of the SDK, with no session:
	// each request gets a server with the tools of its token.
	handler http.Handler
}

// Tool is one operation of a served behavior as a tool: the tool that
// tools/list gives, and the route that a call sends its API request to.
type Tool struct {
	// Tool is the name, the title, the description, the input schema and
	// the annotations of the tool.
	Tool *mcp.Tool
	// Permission is the permission of the route.
	Permission authtoken.Permission
	// Method is the HTTP method of the route.
	Method string
	// Path is the path of the route, such as /api/node/{hostname}/sysctl.
	Path string
	// pathParams and queryParams are the names of the arguments that go in
	// the path and in the query. Each other argument goes in the JSON body.
	pathParams  []string
	queryParams []string
	// body is true for a route that takes a JSON body.
	body bool
}

// caller is the request to /mcp of a call: the token that it gave, and the
// request, whose header and remote address the API request of the call
// takes.
type caller struct {
	subject string
	perms   map[authtoken.Permission]bool
	req     *http.Request
}

// callerKey is the key of the caller in the context of a request to /mcp.
type callerKey struct{}

// input is the input of a tool: its schema, and where each argument goes.
type input struct {
	schema map[string]any
	path   []string
	query  []string
	body   bool
}

// resource is one resource of the server: the list or one item of the
// agents, the jobs or the audit log. Its URI is the path of its GET route
// under /api, and the query of the route.
type resource struct {
	// uri is the URI, or the URI template, such as osapi://job/{id}.
	uri string
	// template is true for a URI template.
	template bool
	// name and title name the resource in the lists.
	name, title string
	// permission is the permission of the GET route.
	permission authtoken.Permission
}

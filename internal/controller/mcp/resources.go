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
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// resources are the resources of the server, so that an AI agent can
// follow a change: the agents, the jobs and the audit log, each as a list
// and as one item.
var resources = []resource{
	{uri: "osapi://agent", name: "agents", title: "The osapi agents", permission: "agent:read"},
	{
		uri: "osapi://agent/{hostname}", template: true,
		name: "agent", title: "One osapi agent", permission: "agent:read",
	},
	{
		uri: "osapi://job{?status,limit,offset}", template: true,
		name: "jobs", title: "The jobs", permission: "job:read",
	},
	{
		uri:        "osapi://job/{id}",
		template:   true,
		name:       "job",
		title:      "One job",
		permission: "job:read",
	},
	{
		uri: "osapi://audit{?limit,offset,writes,user,operation,status,target}", template: true,
		name: "audit", title: "The audit log", permission: "audit:read",
	},
	{
		uri: "osapi://audit/{id}", template: true,
		name: "audit entry", title: "One entry of the audit log", permission: "audit:read",
	},
}

// addResources adds to srv the resources whose permission c has.
func (s *Server) addResources(
	srv *mcp.Server,
	c caller,
) {
	for _, r := range resources {
		if !authtoken.HasPermission(c.perms, r.permission) {
			continue
		}
		if r.template {
			srv.AddResourceTemplate(&mcp.ResourceTemplate{
				URITemplate: r.uri, Name: r.name, Title: r.title, MIMEType: mimeJSON,
			}, s.read)

			continue
		}
		srv.AddResource(&mcp.Resource{
			URI: r.uri, Name: r.name, Title: r.title, MIMEType: mimeJSON,
		}, s.read)
	}
}

// read is one read of a resource: the GET of its route, as one API
// request, as a call of a tool is. Its result is the body of the response,
// as application/json. A 404 is a resource that is not found, and each
// other status of 400 or more is an error with the body of the response.
func (s *Server) read(
	ctx context.Context,
	req *mcp.ReadResourceRequest,
) (*mcp.ReadResourceResult, error) {
	uri := req.Params.URI
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "resources/read",
		trace.WithAttributes(
			attribute.String("mcp.method.name", "resources/read"),
			attribute.String("mcp.resource.uri", uri),
		),
	)
	defer span.End()
	u, err := url.Parse(uri)
	if err != nil {
		return nil, opspan.Status(span, &jsonrpc.Error{
			Code: jsonrpc.CodeInvalidParams, Message: err.Error(),
		})
	}
	rec := s.send(ctx, callerOf(ctx), http.MethodGet, &url.URL{
		Path:     "/api/" + u.Host + u.Path,
		RawPath:  "/api/" + u.Host + u.EscapedPath(),
		RawQuery: u.RawQuery,
	}, nil)
	switch {
	case rec.Code == http.StatusNotFound:
		return nil, opspan.Status(span, mcp.ResourceNotFoundError(uri))
	case rec.Code >= http.StatusBadRequest:
		return nil, opspan.Status(span, &jsonrpc.Error{
			Code: jsonrpc.CodeInvalidParams, Message: rec.Body.String(),
		})
	}

	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
		URI: uri, MIMEType: mimeJSON, Text: rec.Body.String(),
	}}}, nil
}

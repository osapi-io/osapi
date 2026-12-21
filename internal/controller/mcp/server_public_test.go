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

package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/mcp"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ServerPublicTestSuite struct {
	suite.Suite

	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func TestServerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ServerPublicTestSuite))
}

func (s *ServerPublicTestSuite) SetupTest() {
	s.previous = otel.GetTracerProvider()
	s.recorder = tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
}

func (s *ServerPublicTestSuite) TearDownTest() {
	otel.SetTracerProvider(s.previous)
}

// got is the API request that a route of the test received.
type got struct {
	method, path, query, body, auth, remote, forwardedFor string
	// raw is the path as the request sent it, with its escapes.
	raw string
}

// auth is the check of the tokens of the test: write has the permissions of
// sysctl and user:write, read only sysctl:read, and follow the permissions
// of the resources.
func auth(
	_ context.Context,
	header string,
) (string, map[authtoken.Permission]bool, *endpoint.ErrorResponse) {
	switch header {
	case "Bearer write":
		return "alice", map[authtoken.Permission]bool{
			"sysctl:read": true, "sysctl:write": true, "user:write": true,
		}, nil
	case "Bearer read":
		return "bob", map[authtoken.Permission]bool{"sysctl:read": true}, nil
	case "Bearer follow":
		return "carol", map[authtoken.Permission]bool{
			"agent:read": true, "job:read": true, "audit:read": true,
		}, nil
	}

	return "", nil, &endpoint.ErrorResponse{
		Error:  "Bearer token required",
		Reason: types.ReasonUnauthorized,
	}
}

// rpc is the body of a JSON-RPC request of method with params.
func rpc(
	method string,
	params string,
) string {
	return `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + params + `}`
}

func (s *ServerPublicTestSuite) TestMount() {
	tests := []struct {
		name         string
		method       string
		token        string
		body         string
		validateFunc func(code int, resp map[string]any, received []got, logs string, spans []sdktrace.ReadOnlySpan)
	}{
		{
			name:   "when a request with no token gets the 401 of the API",
			method: http.MethodPost,
			body:   rpc("tools/list", `{}`),
			validateFunc: func(code int, resp map[string]any, _ []got, _ string, _ []sdktrace.ReadOnlySpan) {
				s.Equal(http.StatusUnauthorized, code)
				s.Equal("Bearer token required", resp["error"])
				s.Equal("unauthorized", resp["reason"])
			},
		},
		{
			name:   "when tools/list gives only the tools of the permissions of the token",
			method: http.MethodPost,
			token:  "read",
			body:   rpc("tools/list", `{}`),
			validateFunc: func(code int, resp map[string]any, _ []got, _ string, _ []sdktrace.ReadOnlySpan) {
				s.Equal(http.StatusOK, code)
				result, _ := resp["result"].(map[string]any)
				list := result["tools"].([]any)
				names := make([]string, 0, len(list))
				for _, t := range list {
					names = append(names, t.(map[string]any)["name"].(string))
				}
				s.Equal([]string{"GetNodeSysctl", "GetNodeSysctlByKey"}, names)
			},
		},
		{
			name:   "when a call is one API request with the token and the address of the caller",
			method: http.MethodPost,
			token:  "write",
			body: rpc("tools/call", `{"name":"PostNodeSysctl","arguments":`+
				`{"hostname":"web-01","key":"net.ipv4.ip_forward","value":"1"}}`),
			validateFunc: func(code int, resp map[string]any, received []got, _ string, spans []sdktrace.ReadOnlySpan) {
				s.Equal(http.StatusOK, code)
				s.Require().Len(received, 1)
				s.Equal(got{
					method: http.MethodPost, path: "/api/node/web-01/sysctl",
					body: `{"key":"net.ipv4.ip_forward","value":"1"}`, auth: "Bearer write",
					remote: "192.0.2.1:4242", forwardedFor: "198.51.100.7",
					raw: "/api/node/web-01/sysctl",
				}, received[0])
				result, _ := resp["result"].(map[string]any)
				s.NotContains(result, "isError")
				content := result["content"].([]any)
				s.Require().Len(content, 2)
				s.Contains(content[0].(map[string]any)["text"], `"job_id"`)
				s.Equal("osapi://job/550e8400-e29b-41d4-a716-446655440000",
					content[1].(map[string]any)["uri"])
				s.Require().Len(spans, 1)
				s.Equal("tools/call PostNodeSysctl", spans[0].Name())
				s.True(spans[0].Parent().IsValid())
				s.ElementsMatch([]string{
					"mcp.method.name=tools/call", "gen_ai.tool.name=PostNodeSysctl",
					"osapi.target=web-01",
				}, attrs(spans[0]))
			},
		},
		{
			name:   "when a status of 400 is a result that is an error, with the body",
			method: http.MethodPost,
			token:  "read",
			body: rpc("tools/call", `{"name":"GetNodeSysctl","arguments":`+
				`{"hostname":"web-01","match":"bad"}}`),
			validateFunc: func(_ int, resp map[string]any, received []got, _ string, _ []sdktrace.ReadOnlySpan) {
				s.Require().Len(received, 1)
				s.Equal("match=bad", received[0].query)
				result, _ := resp["result"].(map[string]any)
				s.Equal(true, result["isError"])
				s.Len(result["content"], 1)
				s.Contains(result["content"].([]any)[0].(map[string]any)["text"], "invalid_request")
			},
		},
		{
			name:   "when a path argument has a /, it is one segment of the path of the route",
			method: http.MethodPost,
			token:  "read",
			body: rpc("tools/call", `{"name":"GetNodeSysctlByKey","arguments":`+
				`{"hostname":"web-01/x","key":"net.ipv4.ip_forward"}}`),
			validateFunc: func(_ int, _ map[string]any, received []got, _ string, _ []sdktrace.ReadOnlySpan) {
				// Not escaped, the / makes two segments, and no route matches.
				s.Require().Len(received, 1)
				s.Equal("/api/node/web-01/x/sysctl/net.ipv4.ip_forward", received[0].path)
			},
		},
		{
			name:   "when a value in a secret field is refused before the API request",
			method: http.MethodPost,
			token:  "write",
			body: rpc("tools/call", `{"name":"PutNodeUserPassword","arguments":`+
				`{"hostname":"web-01","name":"alice","password":"hunter2"}}`),
			validateFunc: func(_ int, resp map[string]any, received []got, logs string, spans []sdktrace.ReadOnlySpan) {
				s.Empty(received)
				e, _ := resp["error"].(map[string]any)
				s.Equal(float64(-32602), e["code"])
				s.Contains(e["message"], "password takes a reference, secret://<vault>/<key>")
				s.Contains(logs, "refused a call of a tool")
				s.Contains(logs, "tool=PutNodeUserPassword")
				s.Contains(logs, "subject=alice")
				s.NotContains(logs, "hunter2")
				s.Require().Len(spans, 1)
				s.Equal(codes.Error, spans[0].Status().Code)
				s.NotContains(strings.Join(attrs(spans[0]), " "), "hunter2")
			},
		},
		{
			name:   "when a reference in a secret field goes to the route and is no attribute",
			method: http.MethodPost,
			token:  "write",
			body: rpc("tools/call", `{"name":"PutNodeUserPassword","arguments":`+
				`{"hostname":"web-01","name":"alice","password":"secret://default/alice"}}`),
			validateFunc: func(_ int, _ map[string]any, received []got, _ string, spans []sdktrace.ReadOnlySpan) {
				s.Require().Len(received, 1)
				s.Equal("/api/node/web-01/user/alice/password", received[0].path)
				s.Equal(`{"password":"secret://default/alice"}`, received[0].body)
				s.Require().Len(spans, 1)
				s.NotContains(strings.Join(attrs(spans[0]), " "), "secret://")
			},
		},
		{
			name:   "when arguments that are not an object are refused",
			method: http.MethodPost,
			token:  "read",
			body:   rpc("tools/call", `{"name":"GetNodeSysctl","arguments":[1,2]}`),
			validateFunc: func(_ int, resp map[string]any, received []got, logs string, _ []sdktrace.ReadOnlySpan) {
				s.Empty(received)
				s.Contains(
					resp["error"].(map[string]any)["message"],
					"the arguments are not an object",
				)
				s.Contains(logs, "subject=bob")
			},
		},
		{
			name:   "when a tool that the token does not have is refused",
			method: http.MethodPost,
			token:  "read",
			body: rpc(
				"tools/call",
				`{"name":"PostNodeSysctl","arguments":{"hostname":"web-01"}}`,
			),
			validateFunc: func(_ int, resp map[string]any, received []got, logs string, _ []sdktrace.ReadOnlySpan) {
				s.Empty(received)
				s.Contains(
					resp["error"].(map[string]any)["message"],
					`unknown tool "PostNodeSysctl"`,
				)
				s.Contains(logs, "tool=PostNodeSysctl")
			},
		},
		{
			name:   "when the lists of the resources give only those of the permissions of the token",
			method: http.MethodPost,
			token:  "read",
			body:   rpc("resources/list", `{}`),
			validateFunc: func(_ int, resp map[string]any, _ []got, _ string, _ []sdktrace.ReadOnlySpan) {
				result, _ := resp["result"].(map[string]any)
				s.Empty(result["resources"])
			},
		},
		{
			name:   "when a token with the permissions of the resources lists the agents",
			method: http.MethodPost,
			token:  "follow",
			body:   rpc("resources/list", `{}`),
			validateFunc: func(_ int, resp map[string]any, _ []got, _ string, _ []sdktrace.ReadOnlySpan) {
				result, _ := resp["result"].(map[string]any)
				list := result["resources"].([]any)
				s.Require().Len(list, 1)
				s.Equal("osapi://agent", list[0].(map[string]any)["uri"])
			},
		},
		{
			name:   "when a token with the permissions of the resources lists the templates",
			method: http.MethodPost,
			token:  "follow",
			body:   rpc("resources/templates/list", `{}`),
			validateFunc: func(_ int, resp map[string]any, _ []got, _ string, _ []sdktrace.ReadOnlySpan) {
				result, _ := resp["result"].(map[string]any)
				templates := result["resourceTemplates"].([]any)
				uris := make([]string, 0, len(templates))
				for _, t := range templates {
					uris = append(uris, t.(map[string]any)["uriTemplate"].(string))
				}
				s.ElementsMatch([]string{
					"osapi://agent/{hostname}",
					"osapi://job{?status,limit,offset}",
					"osapi://job/{id}",
					"osapi://audit{?limit,offset,writes,user,operation,status,target}",
					"osapi://audit/{id}",
				}, uris)
			},
		},
		{
			name:   "when a read of a resource is the GET of its route",
			method: http.MethodPost,
			token:  "follow",
			body:   rpc("resources/read", `{"uri":"osapi://agent/web-01"}`),
			validateFunc: func(_ int, resp map[string]any, received []got, _ string, _ []sdktrace.ReadOnlySpan) {
				s.Require().Len(received, 1)
				s.Equal(got{
					method:       http.MethodGet,
					path:         "/api/agent/web-01",
					auth:         "Bearer follow",
					remote:       "192.0.2.1:4242",
					forwardedFor: "198.51.100.7",
					raw:          "/api/agent/web-01",
				}, received[0])
				result, _ := resp["result"].(map[string]any)
				contents := result["contents"].([]any)
				s.Require().Len(contents, 1)
				s.Equal("application/json", contents[0].(map[string]any)["mimeType"])
				s.Contains(contents[0].(map[string]any)["text"], "web-01")
				var reads []string
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "resources/read" {
						reads = append(reads, attrs(sp)...)
					}
				}
				s.ElementsMatch([]string{
					"mcp.method.name=resources/read", "mcp.resource.uri=osapi://agent/web-01",
				}, reads)
			},
		},
		{
			name:   "when a part of the URI of a resource has a /, it is one segment of the path",
			method: http.MethodPost,
			token:  "follow",
			body:   rpc("resources/read", `{"uri":"osapi://agent/web-01%2Fx"}`),
			validateFunc: func(_ int, _ map[string]any, received []got, _ string, _ []sdktrace.ReadOnlySpan) {
				// Not escaped, the / makes two segments of the path.
				s.Require().Len(received, 1)
				s.Equal("/api/agent/web-01%2Fx", received[0].raw)
			},
		},
		{
			name:   "when a read of a list takes the query of its template",
			method: http.MethodPost,
			token:  "follow",
			body:   rpc("resources/read", `{"uri":"osapi://audit?limit=5"}`),
			validateFunc: func(_ int, resp map[string]any, received []got, _ string, _ []sdktrace.ReadOnlySpan) {
				s.Require().Len(received, 1)
				s.Equal("/api/audit", received[0].path)
				s.Equal("limit=5", received[0].query)
				e, _ := resp["error"].(map[string]any)
				s.Contains(e["message"], "the audit log is admin only")
			},
		},
		{
			name:   "when a read of an item that the route does not find is a resource not found",
			method: http.MethodPost,
			token:  "follow",
			body:   rpc("resources/read", `{"uri":"osapi://job/nosuch"}`),
			validateFunc: func(_ int, resp map[string]any, received []got, _ string, _ []sdktrace.ReadOnlySpan) {
				s.Require().Len(received, 1)
				e, _ := resp["error"].(map[string]any)
				s.Equal("Resource not found", e["message"])
			},
		},
		{
			name:   "when a GET of /mcp gets 405, because no session streams",
			method: http.MethodGet,
			token:  "read",
			validateFunc: func(code int, _ map[string]any, received []got, _ string, _ []sdktrace.ReadOnlySpan) {
				s.Equal(http.StatusMethodNotAllowed, code)
				s.Empty(received)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.recorder.Reset()
			var received []got
			e := echo.New()
			record := func(c *echo.Context) error {
				body, err := io.ReadAll(c.Request().Body)
				s.NoError(err)
				r := c.Request()
				received = append(received, got{
					method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(body),
					auth: r.Header.Get("Authorization"), remote: r.RemoteAddr,
					forwardedFor: r.Header.Get("X-Forwarded-For"), raw: r.URL.EscapedPath(),
				})
				switch {
				case c.QueryParam("match") == "bad":
					return c.JSON(http.StatusBadRequest, map[string]string{
						"error": "the match is not valid", "reason": "invalid_request",
					})
				case r.URL.Path == "/api/agent/web-01":
					return c.JSON(http.StatusOK, map[string]string{"hostname": "web-01"})
				case r.URL.Path == "/api/audit":
					return c.JSON(http.StatusForbidden, map[string]string{
						"error": "the audit log is admin only", "reason": "forbidden",
					})
				case r.URL.Path == "/api/job/nosuch":
					return c.JSON(http.StatusNotFound, map[string]string{"error": "no such job"})
				}

				return c.JSON(http.StatusOK, map[string]any{
					"job_id": "550e8400-e29b-41d4-a716-446655440000", "results": []any{},
				})
			}
			e.POST("/api/node/:hostname/sysctl", record)
			e.GET("/api/node/:hostname/sysctl", record)
			e.GET("/api/node/:hostname/sysctl/:key", record)
			e.PUT("/api/node/:hostname/user/:name/password", record)
			e.GET("/api/agent/:hostname", record)
			e.GET("/api/audit", record)
			e.GET("/api/job/:id", record)
			var logs bytes.Buffer
			mcp.New(slog.New(slog.NewTextHandler(&logs, nil)), e, behavior.All(), auth).Mount()

			ctx, parent := otel.Tracer("test").Start(context.Background(), "POST /mcp")
			req := httptest.NewRequestWithContext(
				ctx,
				tc.method,
				"/mcp",
				strings.NewReader(tc.body),
			)
			req.RemoteAddr = "192.0.2.1:4242"
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("X-Forwarded-For", "198.51.100.7")
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			parent.End()

			var resp map[string]any
			s.Require().NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
			var calls []sdktrace.ReadOnlySpan
			for _, sp := range s.recorder.Ended() {
				if strings.HasPrefix(sp.Name(), "tools/call") {
					calls = append(calls, sp)
				}
			}
			tc.validateFunc(rec.Code, resp, received, logs.String(), calls)
		})
	}
}

// attrs are the attributes of sp as key=value.
func attrs(
	sp sdktrace.ReadOnlySpan,
) []string {
	out := make([]string, 0, len(sp.Attributes()))
	for _, a := range sp.Attributes() {
		out = append(out, string(a.Key)+"="+a.Value.String())
	}

	return out
}

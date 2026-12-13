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
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// mimeJSON is the media type of a JSON body.
const mimeJSON = "application/json"

// tracerName names the spans of the MCP server.
const tracerName = "osapi-mcp"

// forwarded are the headers that give the address of the client, which the
// API request of a call takes from the request to /mcp.
var forwarded = []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded"}

// call is the handler of t: one API request, with the arguments of the
// call, the token of the request to /mcp, and its address. The span of the
// call has the name of the tool and its target, and no other argument.
func (s *Server) call(
	t *Tool,
) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, err := arguments(req.Params.Arguments)
		if err != nil {
			return nil, err
		}
		target, _ := args["hostname"].(string)
		ctx, span := opspan.Start(ctx, tracerName, "tools/call "+t.Tool.Name,
			attribute.String("mcp.method.name", "tools/call"),
			attribute.String("gen_ai.tool.name", t.Tool.Name),
			attribute.String("osapi.target", target))
		if field := literal(t.Tool.InputSchema, args, ""); field != "" {
			return nil, opspan.End(span, refused(fmt.Sprintf(
				"%s takes a reference, %s<vault>/<key>, not a value: put the value in a vault "+
					"with osapi client secret create --value -", field, secret.Scheme)))
		}

		return s.request(ctx, callerOf(ctx), t, args), opspan.End(span, nil)
	}
}

// request sends the API request of a call of t to the echo instance of the
// controller, in the process, and gives its answer: the body, as JSON
// text, an error for a status of 400 or more, and a link to the job that
// the request made.
func (s *Server) request(
	ctx context.Context,
	c caller,
	t *Tool,
	args map[string]any,
) *mcp.CallToolResult {
	path, raw := t.Path, t.Path
	for _, name := range t.pathParams {
		v := text(args[name])
		path = strings.ReplaceAll(path, "{"+name+"}", v)
		raw = strings.ReplaceAll(raw, "{"+name+"}", url.PathEscape(v))
		delete(args, name)
	}
	query := url.Values{}
	for _, name := range t.queryParams {
		v, ok := args[name]
		if !ok {
			continue
		}
		delete(args, name)
		if list, ok := v.([]any); ok {
			for _, item := range list {
				query.Add(name, text(item))
			}

			continue
		}
		query.Set(name, text(v))
	}
	var body io.Reader
	if t.body {
		// The arguments are JSON values that json.Unmarshal made.
		//nolint:errcheck // the arguments are JSON values that json.Unmarshal made
		data, _ := json.Marshal(args)
		body = bytes.NewReader(data)
	}

	rec := s.send(
		ctx,
		c,
		t.Method,
		&url.URL{Path: path, RawPath: raw, RawQuery: query.Encode()},
		body,
	)
	res := &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: rec.Body.String()}},
		IsError: rec.Code >= http.StatusBadRequest,
	}
	var job struct {
		JobID string `json:"job_id"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &job) == nil && job.JobID != "" {
		res.Content = append(res.Content, &mcp.ResourceLink{
			URI:      "osapi://job/" + job.JobID,
			Name:     "job " + job.JobID,
			MIMEType: mimeJSON,
		})
	}

	return res
}

// send serves one API request of c, the request to /mcp, on the echo
// instance of the controller, in the process: with the Authorization
// header, the host and the address of c, and body as JSON when it is not
// nil. Thus it goes through each middleware of the API.
func (s *Server) send(
	ctx context.Context,
	c caller,
	method string,
	u *url.URL,
	body io.Reader,
) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(ctx, method, u.RequestURI(), body)
	req.Host = c.req.Host
	req.RemoteAddr = c.req.RemoteAddr
	req.Header.Set("Authorization", c.req.Header.Get("Authorization"))
	if body != nil {
		req.Header.Set("Content-Type", mimeJSON)
	}
	for _, h := range forwarded {
		for _, v := range c.req.Header.Values(h) {
			req.Header.Add(h, v)
		}
	}
	rec := httptest.NewRecorder()
	s.e.ServeHTTP(rec, req)

	return rec
}

// arguments are the arguments of a call, an object. No arguments are an
// empty object.
func arguments(
	raw json.RawMessage,
) (map[string]any, error) {
	args := map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return args, nil
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, refused("the arguments are not an object")
	}

	return args, nil
}

// literal is the name of the first field of v that its schema marks as a
// secret and that has a value, not a reference, or "": a tool takes a
// secret only as a reference, because the arguments of a call stay in the
// transcript of the client and in the context of the model. at is where v
// is in the arguments.
func literal(
	schema any,
	v any,
	at string,
) string {
	s, _ := schema.(map[string]any)
	if str, ok := v.(string); ok {
		if secret, _ := s["x-osapi-secret"].(bool); secret && !isReference(str) {
			return at
		}

		return ""
	}
	switch t := v.(type) {
	case map[string]any:
		props, _ := s["properties"].(map[string]any)
		for k, val := range t {
			sub, ok := props[k]
			if !ok {
				sub = s["additionalProperties"]
			}
			if f := literal(sub, val, join(at, k)); f != "" {
				return f
			}
		}
	case []any:
		for i, val := range t {
			if f := literal(s["items"], val, join(at, strconv.Itoa(i))); f != "" {
				return f
			}
		}
	}

	return ""
}

// isReference reports whether v is a reference to a secret.
func isReference(
	v string,
) bool {
	return secret.Value(v).IsReference()
}

// join is the name of k in at.
func join(
	at string,
	k string,
) string {
	if at == "" {
		return k
	}

	return at + "." + k
}

// text is v, a JSON value, as the text of a path or a query parameter.
func text(
	v any,
) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return ""
	}
	//nolint:errcheck // a value that json.Unmarshal made always marshals
	data, _ := json.Marshal(v)

	return string(data)
}

// refused is a call that the server refuses before it makes the API
// request, with its reason.
func refused(
	reason string,
) error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: reason}
}

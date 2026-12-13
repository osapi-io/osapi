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
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// openAPI and marshal make the spec of a group and its JSON. A test
// replaces them.
var (
	openAPI = endpoint.OpenAPI
	marshal = defaultMarshal
)

// defaultMarshal is the JSON of v.
func defaultMarshal(
	v any,
) ([]byte, error) {
	return json.Marshal(v)
}

// methods are the HTTP methods of an operation, the keys of a path of the
// spec beside its parameters and its summary.
var methods = map[string]string{
	"get": http.MethodGet, "post": http.MethodPost, "put": http.MethodPut,
	"patch": http.MethodPatch, "delete": http.MethodDelete,
}

// Tools are the tools of the served behaviors of bs: one for each
// operation of the endpoint group of each behavior, in the order of their
// names. An internal behavior has no group, and thus no tool. A tool that
// the server cannot serve is an error, and the others are still tools.
func Tools(
	bs []*behavior.Behavior,
) ([]*Tool, []error) {
	var tools []*Tool
	var errs []error
	for _, b := range bs {
		g := behavior.GroupOf(b)
		if g == nil {
			continue
		}
		ts, es := toolsOf(b, g)
		tools = append(tools, ts...)
		errs = append(errs, es...)
	}
	slices.SortFunc(
		tools,
		func(a, b *Tool) int { return strings.Compare(a.Tool.Name, b.Tool.Name) },
	)

	return tools, errs
}

// toolsOf are the tools of b: one for each operation of the spec of g, its
// endpoint group.
func toolsOf(
	b *behavior.Behavior,
	g *endpoint.Group,
) ([]*Tool, []error) {
	spec, err := openAPI(g)
	if err != nil {
		return nil, []error{fmt.Errorf("%s: %w", b.Name, err)}
	}
	data, err := marshal(spec)
	if err != nil {
		return nil, []error{fmt.Errorf("%s: %w", b.Name, err)}
	}
	var doc map[string]any
	// data is the JSON of a spec that Marshal wrote, an object.
	//nolint:errcheck // data is the JSON of a spec that Marshal wrote, an object
	_ = json.Unmarshal(data, &doc)

	var tools []*Tool
	var errs []error
	paths, _ := doc["paths"].(map[string]any)
	for path, item := range paths {
		ops, _ := item.(map[string]any)
		for key, v := range ops {
			verb, ok := methods[key]
			if !ok {
				continue
			}
			op, _ := v.(map[string]any)
			t, err := toolOf(b, g, doc, op)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s %s: %w", verb, path, err))

				continue
			}
			t.Method, t.Path = verb, path
			tools = append(tools, t)
		}
	}

	return tools, errs
}

// toolOf is the tool of op, an operation of doc, the spec of g.
func toolOf(
	b *behavior.Behavior,
	g *endpoint.Group,
	doc map[string]any,
	op map[string]any,
) (*Tool, error) {
	name, _ := op["operationId"].(string)
	in, err := inputSchema(doc, op)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	method, _ := op[endpoint.MethodExtension].(string)
	em := g.Method(method)
	if em == nil {
		return nil, fmt.Errorf("%s: the group %s has no method %q", name, g.Name, method)
	}
	perm := g.Permission(em)
	summary, _ := op["summary"].(string)
	desc, _ := op["description"].(string)
	if desc == "" {
		desc = summary
	}

	return &Tool{
		Tool: &mcp.Tool{
			Name:        name,
			Title:       summary,
			Description: strings.TrimSpace(desc + " Needs " + string(perm) + "."),
			InputSchema: in.schema,
			Annotations: annotations(b.Method(method)),
		},
		Permission:  perm,
		pathParams:  in.path,
		queryParams: in.query,
		body:        in.body,
	}, nil
}

// annotations are the hints of the tool of m: a read changes nothing, and
// a second run of a write gives changed: false. An action, and a write
// that changes the host at each run, get none: MCP then reads the tool as
// one that writes, can destroy, and is not idempotent.
func annotations(
	m *behavior.Method,
) *mcp.ToolAnnotations {
	switch {
	case m == nil:
		return nil
	case m.Verb == types.VerbRead:
		return &mcp.ToolAnnotations{ReadOnlyHint: true}
	case m.Verb == types.VerbWrite && !m.Action && !m.AlwaysChanges:
		return &mcp.ToolAnnotations{IdempotentHint: true}
	}

	return nil
}

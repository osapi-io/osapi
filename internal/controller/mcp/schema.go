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
	"errors"
	"fmt"
	"slices"
	"strings"
)

// maxRefs bounds the refs that one value of a schema follows. A schema that
// refers to itself has no end.
const maxRefs = 32

// inputSchema is the input of op, an operation of doc: an object with each
// path parameter, each query parameter and each property of its JSON body,
// and the inputs of its examples. A property of the body with the name of
// a parameter, and a body that is not an object, have no input schema.
func inputSchema(
	doc map[string]any,
	op map[string]any,
) (input, error) {
	props := map[string]any{}
	var required []string
	var in input
	params, _ := op["parameters"].([]any)
	for _, ref := range params {
		v, err := inline(doc, ref, 0)
		if err != nil {
			return input{}, err
		}
		p, _ := v.(map[string]any)
		name, _ := p["name"].(string)
		schema, _ := p["schema"].(map[string]any)
		if schema == nil {
			schema = map[string]any{}
		}
		if desc, ok := p["description"].(string); ok && desc != "" {
			schema["description"] = desc
		}
		props[name] = schema
		if req, _ := p["required"].(bool); req {
			required = append(required, name)
		}
		switch where := p["in"]; where {
		case "path":
			in.path = append(in.path, name)
		case "query":
			in.query = append(in.query, name)
		default:
			return input{}, fmt.Errorf(
				"the parameter %s is in the %v, which a tool cannot give",
				name,
				where,
			)
		}
	}

	if rb, ok := op["requestBody"].(map[string]any); ok {
		content, _ := rb["content"].(map[string]any)
		media, ok := content["application/json"].(map[string]any)
		if !ok {
			return input{}, errors.New("the body is not JSON")
		}
		v, err := inline(doc, media["schema"], 0)
		if err != nil {
			return input{}, err
		}
		body, _ := v.(map[string]any)
		if body["type"] != "object" {
			return input{}, errors.New("the body is not an object")
		}
		fields, _ := body["properties"].(map[string]any)
		for name, field := range fields {
			if _, clash := props[name]; clash {
				return input{}, fmt.Errorf("%s is a parameter and a property of the body", name)
			}
			props[name] = field
		}
		required = append(required, asStrings(body["required"])...)
		in.body = true
	}

	in.schema = map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		slices.Sort(required)
		in.schema["required"] = required
	}
	examples, _ := op["x-osapi-examples"].([]any)
	var inputs []any
	for _, e := range examples {
		ex, _ := e.(map[string]any)
		inputs = append(inputs, ex["input"])
	}
	if len(inputs) > 0 {
		in.schema["examples"] = inputs
	}

	return in, servable(in.schema)
}

// servable reports why the SDK would refuse schema, or nil: AddTool panics
// on an input schema that does not marshal, and on an x-mcp-header
// annotation that it does not accept, which no route of osapi has.
func servable(
	schema map[string]any,
) error {
	data, err := json.Marshal(schema)
	if err != nil {
		return fmt.Errorf("the input schema does not marshal: %w", err)
	}
	if strings.Contains(string(data), `"x-mcp-header"`) {
		return errors.New("the input schema has an x-mcp-header annotation")
	}

	return nil
}

// inline is v with each $ref replaced by the part of doc that it names,
// and with no x-oapi-codegen key, the validate tags of the Go code, which a
// client does not read. refs counts the refs that it followed.
func inline(
	doc map[string]any,
	v any,
	refs int,
) (any, error) {
	switch t := v.(type) {
	case map[string]any:
		if ref, ok := t["$ref"].(string); ok {
			if refs >= maxRefs {
				return nil, fmt.Errorf("%s refers to itself", ref)
			}
			target, err := lookup(doc, ref)
			if err != nil {
				return nil, err
			}

			return inline(doc, target, refs+1)
		}
		out := make(map[string]any, len(t))
		for k, val := range t {
			if strings.HasPrefix(k, "x-oapi-codegen") {
				continue
			}
			iv, err := inline(doc, val, refs)
			if err != nil {
				return nil, err
			}
			out[k] = iv
		}

		return out, nil
	case []any:
		out := make([]any, 0, len(t))
		for _, val := range t {
			iv, err := inline(doc, val, refs)
			if err != nil {
				return nil, err
			}
			out = append(out, iv)
		}

		return out, nil
	}

	return v, nil
}

// lookup is the part of doc that ref names, such as
// #/components/schemas/SysctlEntry.
func lookup(
	doc map[string]any,
	ref string,
) (any, error) {
	path, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return nil, fmt.Errorf("%s is not a ref in the spec", ref)
	}
	var v any = doc
	for part := range strings.SplitSeq(path, "/") {
		m, _ := v.(map[string]any)
		next, ok := m[part]
		if !ok {
			return nil, fmt.Errorf("%s is not in the spec", ref)
		}
		v = next
	}

	return v, nil
}

// asStrings is v, a list of JSON strings, as strings.
func asStrings(
	v any,
) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, s := range list {
		if str, ok := s.(string); ok {
			out = append(out, str)
		}
	}

	return out
}

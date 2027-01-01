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

// Package command is the endpoint layer's runner of the generated CLI
// commands of the endpoint groups. Each group's gen/cli.go makes one cobra
// command for each method and registers it with the command layer,
// internal/cli/command. Run builds the method's request from its typed
// input, sends it through the SDK client that Use set, and gives the answer
// to the command layer, which prints it.
package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"reflect"
	"strings"

	"github.com/spf13/cobra"

	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// Caller sends one request to the API. The SDK client satisfies it. Stream
// sends a body that is a stream, as the upload of a file.
type Caller interface {
	Send(
		ctx context.Context,
		method string,
		path string,
		contentType string,
		body []byte,
	) (*client.Response[json.RawMessage], error)
	Stream(
		ctx context.Context,
		method string,
		path string,
		body io.Reader,
	) (*client.Response[json.RawMessage], error)
}

// caller returns the SDK client, which Use sets.
var caller func() Caller

// Use sets what Run sends each request through: a function that returns
// the SDK client, so the client is made only when a command runs.
func Use(
	c func() Caller,
) {
	caller = c
}

// Run sends method m of g with in, and gives the answer to the command
// layer to print. The answer decodes into the type of the method's
// renderer, so the generated command does not name its output type. A
// method that Pages answers a page at a time: Run reads each page, and
// gives each to the command layer as it reads it.
func Run[In any](
	cmd *cobra.Command,
	g *endpoint.Group,
	method string,
	in In,
) {
	m := g.Method(method)
	after, next, paged := m.Paging()
	for {
		answer, ok := send(cmd, g, m, in)
		if !ok {
			return
		}
		clicommand.Output(g, method, in, answer)
		cursor := cursorOf(answer, next)
		if !paged || cursor == "" {
			return
		}
		in = withField(in, after, cursor)
	}
}

// send sends in to method m of g, and is the answer, or false after it
// reported the error.
func send(
	cmd *cobra.Command,
	g *endpoint.Group,
	m *endpoint.Method,
	in any,
) ([]byte, bool) {
	resp, err := request(cmd.Context(), caller(), g, m, in)
	data, ok := answered(m, err)
	if err != nil && !ok {
		clicommand.Report(err)

		return nil, false
	}
	if ok {
		resp = client.NewResponse(data, []byte(data))
	}
	clicommand.SetTraceID(resp.TraceID())

	return resp.RawJSON(), true
}

// Rows sends in to method of g through c, and decodes the answer: a row of
// Row for each host. The typed step of a method of an extension, which
// osapi extension generate writes, calls it with the client of its plan.
func Rows[Row any](
	ctx context.Context,
	c Caller,
	g *endpoint.Group,
	method string,
	in any,
) (*client.Response[client.Collection[Row]], error) {
	m := g.Method(method)
	if m == nil {
		return nil, fmt.Errorf("%s has no method %q", g.Name, method)
	}
	resp, err := request(ctx, c, g, m, in)
	if err != nil {
		return nil, err
	}
	var rows client.Collection[Row]
	if err := json.Unmarshal(resp.RawJSON(), &rows); err != nil {
		return nil, fmt.Errorf("%s %s: decode the rows: %w", g.Name, method, err)
	}

	return client.NewResponse(rows, resp.RawJSON()), nil
}

// request sends in to method m of g through c: its stream as the body, or
// the body that Build gives.
func request(
	ctx context.Context,
	c Caller,
	g *endpoint.Group,
	m *endpoint.Method,
	in any,
) (*client.Response[json.RawMessage], error) {
	path, body, contentType, err := Build(g, m, in)
	if err != nil {
		return nil, err
	}
	if stream := streamOf(in); stream != nil {
		return c.Stream(ctx, m.HTTPMethod(), path, stream)
	}

	return c.Send(ctx, m.HTTPMethod(), path, contentType, body)
}

// cursorOf is the string field next of the JSON object answer, or "" when
// it has none.
func cursorOf(
	answer []byte,
	next string,
) string {
	var page map[string]json.RawMessage
	var cursor string
	if json.Unmarshal(answer, &page) != nil || json.Unmarshal(page[next], &cursor) != nil {
		return ""
	}

	return cursor
}

// withField is a copy of in with its field of the json name set to value.
// Validate makes the field that Pages names a string field of the input.
func withField[In any](
	in In,
	name string,
	value string,
) In {
	v := reflect.ValueOf(&in).Elem()
	for i := range v.NumField() {
		if jsontag.Name(v.Type().Field(i)) == name {
			v.Field(i).SetString(value)
		}
	}

	return in
}

// streamOf is the body of in that is a stream, an io.Reader tagged
// in:"body", or nil when it has none.
func streamOf(
	in any,
) io.Reader {
	v := reflect.ValueOf(in)
	for _, f := range jsontag.Fields(v.Type()) {
		if endpoint.IsStream(f) {
			r, _ := v.FieldByIndex(f.Index).Interface().(io.Reader)

			return r
		}
	}

	return nil
}

// Build is the request that sends in to method m of g: the key in the path,
// the query fields in the query, and the other fields as the JSON body. A
// stream is not in the body that Build gives: send streams it.
func Build(
	g *endpoint.Group,
	m *endpoint.Method,
	in any,
) (string, []byte, string, error) {
	v := reflect.ValueOf(in)
	path := g.Path(m)
	query := url.Values{}
	body := map[string]any{}
	form := &bytes.Buffer{}
	parts := multipart.NewWriter(form)
	hasForm := false
	var whole any

	if v.Kind() == reflect.Struct {
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			name := jsontag.Name(f)
			if name == "" {
				continue
			}
			value := v.Field(i)
			if endpoint.IsStream(f) {
				continue
			}
			switch f.Tag.Get("in") {
			case "path":
				path = strings.Replace(path, "{"+name+"}",
					url.PathEscape(fmt.Sprint(value.Interface())), 1)
			case "query":
				// A list is the parameter once for each item.
				if value.Kind() == reflect.Slice {
					for j := range value.Len() {
						query.Add(name, fmt.Sprint(value.Index(j).Interface()))
					}

					continue
				}
				if !value.IsZero() {
					query.Set(name, fmt.Sprint(value.Interface()))
				}
			case "body":
				whole = value.Interface()
			case "form":
				hasForm = true
				formPart(parts, name, value)
			default:
				body[name] = secret.Plain(value.Interface())
			}
		}
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}

	switch {
	case hasForm:
		_ = parts.Close()

		return path, form.Bytes(), parts.FormDataContentType(), nil
	case whole != nil:
		// A secret is sent as the caller gave it: a reference, or the
		// value that standard input gave.
		data, err := json.Marshal(secret.Plain(whole))

		return path, data, jsonType, err
	case len(body) > 0:
		data, err := json.Marshal(body)

		return path, data, jsonType, err
	}

	return path, nil, jsonType, nil
}

// jsonType is the content type of a JSON body.
const jsonType = "application/json"

// formPart writes a field of a form: a []byte as the file of that name,
// and each other value as text. A zero value is not sent, so the server
// applies its default.
func formPart(
	parts *multipart.Writer,
	name string,
	value reflect.Value,
) {
	if value.IsZero() {
		return
	}
	if data, ok := value.Interface().([]byte); ok {
		file, _ := parts.CreateFormFile(name, name)
		_, _ = file.Write(data)

		return
	}
	_ = parts.WriteField(name, fmt.Sprint(value.Interface()))
}

// answered is the body of an error answer whose status the method
// .Answers with its output, such as a probe's 503: it prints as an answer.
func answered(
	m *endpoint.Method,
	err error,
) (json.RawMessage, bool) {
	var a interface{ Answer() (int, []byte) }
	if !errors.As(err, &a) {
		return nil, false
	}
	code, body := a.Answer()
	for _, ans := range m.Answering() {
		if ans.Code == code {
			return body, true
		}
	}

	return nil, false
}

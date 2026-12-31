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

package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"sync"

	"github.com/labstack/echo/v5"

	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/validation"
)

// Param sets *field from the path parameter name, the method's key. Echo
// matches the escaped path when the path has an escape that its plain form
// loses, such as %2F in a name that has a slash, and gives the parameter
// escaped then, so Param unescapes it.
func Param[T any](
	c *echo.Context,
	name string,
	field *T,
) (string, bool) {
	value := c.Param(name)
	if c.Request().URL.RawPath != "" {
		plain, err := url.PathUnescape(value)
		if err != nil {
			return "invalid path parameter " + name + ": " + err.Error(), false
		}
		value = plain
	}

	return text(value, "path parameter "+name, field)
}

// Query sets *field from the query parameter name, when the request has it.
// A list is the parameter once for each item, as ?components=nats&components=agent.
func Query[T any](
	c *echo.Context,
	name string,
	field *T,
) (string, bool) {
	v := reflect.ValueOf(field).Elem()
	if v.Kind() != reflect.Slice {
		return text(c.QueryParam(name), "query parameter "+name, field)
	}
	values := c.QueryParams()[name]
	if len(values) == 0 {
		return "", true
	}
	list := reflect.MakeSlice(v.Type(), len(values), len(values))
	for i, value := range values {
		item := list.Index(i)
		if item.Kind() == reflect.String {
			item.SetString(value)

			continue
		}
		if err := json.Unmarshal([]byte(value), item.Addr().Interface()); err != nil {
			return "invalid query parameter " + name + ": " + err.Error(), false
		}
	}
	v.Set(list)

	return "", true
}

// Defaults sets each zero field of *in that has a default tag, but a path
// parameter, to the value of its tag. A decoder runs it before the request
// sets the fields that it gives. The tag is the one default of the field:
// the spec, the flag of the CLI and the server read it. The DSL checks each
// tag when the group registers.
func Defaults(
	in any,
) (string, bool) {
	v := reflect.ValueOf(in).Elem()
	for i := range v.NumField() {
		f := v.Type().Field(i)
		d, ok := f.Tag.Lookup("default")
		if !ok || f.Tag.Get("in") == "path" || !v.Field(i).IsZero() {
			continue
		}
		if msg, ok := set(d, "default of "+f.Name, v.Field(i)); !ok {
			return msg, false
		}
	}

	return "", true
}

// maxBody is the most bytes of a JSON body that a route reads.
const maxBody = 4 << 20

// Body decodes the JSON body into in. An empty body leaves in as it is, for
// Valid to report what is missing. An *io.Reader is the body as a stream,
// which the handler reads: the server holds none of it. A request with no
// body, or a Content-Length of 0, leaves it nil, so its required rule
// refuses it.
func Body(
	c *echo.Context,
	in any,
) (string, bool) {
	if stream, ok := in.(*io.Reader); ok {
		if req := c.Request(); req.Body != http.NoBody && req.ContentLength != 0 {
			*stream = req.Body
		}

		return "", true
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Response(), c.Request().Body, maxBody))
	if err != nil {
		return unread("read body", err), false
	}
	if len(body) == 0 {
		return "", true
	}
	if err := json.Unmarshal(body, in); err != nil {
		return "invalid JSON body: " + err.Error(), false
	}

	return "", true
}

// unread is why a body was not read: the limit when the body is larger, and
// what with the error otherwise.
func unread(
	what string,
	err error,
) string {
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		return fmt.Sprintf("the body is larger than %d bytes", large.Limit)
	}

	return what + ": " + err.Error()
}

// text sets *field from value, as set does.
func text[T any](
	value string,
	what string,
	field *T,
) (string, bool) {
	return set(value, what, reflect.ValueOf(field).Elem())
}

// set sets v from value: a string as it is, any other type as JSON, so a
// number or a boolean in the path, the query or a form is read as its type.
func set(
	value string,
	what string,
	v reflect.Value,
) (string, bool) {
	if value == "" {
		return "", true
	}
	if v.Kind() == reflect.String {
		v.SetString(value)

		return "", true
	}
	if err := json.Unmarshal([]byte(value), v.Addr().Interface()); err != nil {
		return "invalid " + what + ": " + err.Error(), false
	}

	return "", true
}

// Valid checks in's validate tags, and each string field tagged
// pattern:"..." against its regular expression, with the request's context,
// so a rule that reads NATS, such as valid_target, is in its trace.
func Valid(
	c *echo.Context,
	in any,
) (string, bool) {
	if msg, ok := validation.Struct(c.Request().Context(), in); !ok {
		return msg, false
	}
	// A generated decoder calls Valid only for an input with fields, a
	// struct, as validation.Struct needs.
	v := reflect.ValueOf(in)
	fields, err := patternsOf(v.Type())
	if err != nil {
		return err.Error(), false
	}
	for _, f := range fields {
		if !f.re.MatchString(v.Field(f.index).String()) {
			return fmt.Sprintf("%s does not match %s", f.name, f.re), false
		}
	}

	return "", true
}

// pattern is a string field of an input that a pattern:"..." tag gives,
// with its expression compiled.
type pattern struct {
	index int
	name  string
	re    *regexp.Regexp
}

// patternSet is the patterns of an input type, or why one does not compile.
type patternSet struct {
	fields []pattern
	err    error
}

var (
	patternsMu sync.Mutex
	// patterns holds each input type's patterns, compiled one time: Serve
	// compiles them when it makes the route, and Valid reads them.
	patterns = map[reflect.Type]patternSet{}
)

// patternsOf is the patterns of the struct t, compiled one time for the
// type, or the error of a pattern that does not compile.
func patternsOf(
	t reflect.Type,
) ([]pattern, error) {
	patternsMu.Lock()
	defer patternsMu.Unlock()
	if ps, ok := patterns[t]; ok {
		return ps.fields, ps.err
	}
	var ps patternSet
	for i := range t.NumField() {
		f := t.Field(i)
		p := f.Tag.Get("pattern")
		if p == "" || f.Type.Kind() != reflect.String {
			continue
		}
		re, err := regexp.Compile(p)
		if err != nil {
			ps = patternSet{err: fmt.Errorf("the pattern of %s.%s: %w", t, f.Name, err)}

			break
		}
		ps.fields = append(ps.fields, pattern{index: i, name: jsontag.Name(f), re: re})
	}
	patterns[t] = ps

	return ps.fields, ps.err
}

// maxForm is the most of a multipart form that the server holds in memory;
// the rest goes to temporary files.
const maxForm = 32 << 20

// maxFormBody is the most bytes of a multipart form that a route reads. A
// test sets a smaller one.
var maxFormBody int64 = 1 << 30

// Form reads the fields of in that are tagged in:"form" from a
// multipart/form-data body: a []byte from the file of that name, and each
// other field from its value, as set reads it.
func Form(
	c *echo.Context,
	in any,
) (string, bool) {
	req := c.Request()
	req.Body = http.MaxBytesReader(c.Response(), req.Body, maxFormBody)
	if err := req.ParseMultipartForm(maxForm); err != nil {
		return unread("the body is not a multipart form", err), false
	}

	v := reflect.ValueOf(in).Elem()
	for i := range v.NumField() {
		f := v.Type().Field(i)
		if f.Tag.Get("in") != "form" {
			continue
		}
		name := jsontag.Tagged(f)
		if f.Type == reflect.TypeFor[[]byte]() {
			file, _, err := req.FormFile(name)
			if errors.Is(err, http.ErrMissingFile) {
				continue
			}
			if err != nil {
				return fmt.Sprintf("open the file %s: %s", name, err), false
			}
			// ParseMultipartForm stored the part whole, in memory or in a
			// temporary file, so it reads to its end, or the read failed.
			data, err := io.ReadAll(file)
			_ = file.Close()
			if err != nil {
				return fmt.Sprintf("read the file %s: %s", name, err), false
			}
			v.Field(i).SetBytes(data)

			continue
		}
		if msg, ok := set(req.FormValue(name), "form field "+name, v.Field(i)); !ok {
			return msg, false
		}
	}

	return "", true
}

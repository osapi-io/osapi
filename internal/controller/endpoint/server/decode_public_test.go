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

package server_test

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
)

type decodeInput struct {
	Name  string `json:"name"  validate:"required"`
	Limit int    `json:"limit"`
	Note  string `json:"note"`
}

func (s *ServerPublicTestSuite) TestDecode() {
	tests := []struct {
		name    string
		target  string
		body    string
		wantMsg string
		want    decodeInput
	}{
		{
			name:   "when the path, query and body are given, each sets its field",
			target: "/x/web?limit=3",
			body:   `{"note":"hi"}`,
			want:   decodeInput{Name: "web", Limit: 3, Note: "hi"},
		},
		{
			name:    "when a query parameter does not parse, it says so",
			target:  "/x/web?limit=many",
			wantMsg: "invalid query parameter limit",
		},
		{
			name:    "when the body is not JSON, it says so",
			target:  "/x/web",
			body:    "{",
			wantMsg: "invalid JSON body",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			e := echo.New()
			var got decodeInput
			var msg string
			e.POST("/x/:name", func(c *echo.Context) error {
				var ok bool
				if msg, ok = server.Body(c, &got); !ok {
					return nil
				}
				if msg, ok = server.Param(c, "name", &got.Name); !ok {
					return nil
				}
				if msg, ok = server.Query(c, "limit", &got.Limit); !ok {
					return nil
				}
				msg, _ = server.Valid(c, got)

				return nil
			})
			req := httptest.NewRequest(http.MethodPost, tc.target, strings.NewReader(tc.body))
			e.ServeHTTP(httptest.NewRecorder(), req)

			if tc.wantMsg != "" {
				s.Contains(msg, tc.wantMsg)

				return
			}
			s.Empty(msg)
			s.Equal(tc.want, got)
		})
	}

	msg, ok := server.Valid(s.request(), decodeInput{})
	s.False(ok)
	s.NotEmpty(msg)

	type traceInput struct {
		ID    string `json:"id" pattern:"^[0-9a-f]{4}$"`
		Other string
		Count int    `          pattern:"x"`
		Named string `          pattern:"^a$"`
	}
	msg, ok = server.Valid(s.request(), traceInput{ID: "beef", Named: "a"})
	s.True(ok, msg)
	msg, ok = server.Valid(s.request(), traceInput{ID: "BEEF", Named: "a"})
	s.False(ok)
	s.Equal("id does not match ^[0-9a-f]{4}$", msg)
	msg, ok = server.Valid(s.request(), traceInput{ID: "beef", Named: "b"})
	s.False(ok)
	s.Equal("Named does not match ^a$", msg)

	// A pattern that does not compile refuses the request; it is not a
	// panic in the handler.
	type badInput struct {
		ID string `pattern:"^[a-"`
	}
	msg, ok = server.Valid(s.request(), badInput{ID: "a"})
	s.False(ok)
	s.Contains(msg, "the pattern of server_test.badInput.ID")
}

type uploadForm struct {
	Name     string `json:"name"               in:"form"`
	Kind     string `json:"kind,omitempty"     in:"form"`
	Revision int    `json:"revision,omitempty" in:"form"`
	File     []byte `json:"file"               in:"form"`
	Note     string `json:"note"`
}

// TestForm reads a multipart form into the in:"form" fields of an input: a
// string from its value, a number as its type, a []byte from its file, and
// nothing into another field.
func (s *ServerPublicTestSuite) TestForm() {
	tests := []struct {
		name string
		body func() (*bytes.Buffer, string)
		// limit is the most bytes of the form, when it is not the limit of
		// a route.
		limit int64
		// stored changes the temporary file of the upload, which a parse
		// before Form wrote in dir, before Form reads it.
		stored       func(dir string)
		validateFunc func(uploadForm, string, bool)
	}{
		{
			name: "when the stored upload cannot be read, it is refused, not stored in part",
			body: s.upload,
			stored: func(dir string) {
				files, err := filepath.Glob(filepath.Join(dir, "multipart-*"))
				s.Require().NoError(err)
				s.Require().Len(files, 1)
				s.Require().NoError(os.Remove(files[0]))
				s.Require().NoError(os.Mkdir(files[0], 0o700))
			},
			validateFunc: func(in uploadForm, msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "read the file file:")
				s.Nil(in.File)
			},
		},
		{
			name: "when the stored upload is gone, it is refused, not read as no file",
			body: s.upload,
			stored: func(dir string) {
				files, err := filepath.Glob(filepath.Join(dir, "multipart-*"))
				s.Require().NoError(err)
				s.Require().Len(files, 1)
				s.Require().NoError(os.Remove(files[0]))
			},
			validateFunc: func(in uploadForm, msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "open the file file:")
				s.Nil(in.File)
			},
		},
		{
			name: "when the form has the fields and the file, each is read",
			body: func() (*bytes.Buffer, string) {
				b := &bytes.Buffer{}
				w := multipart.NewWriter(b)
				s.Require().NoError(w.WriteField("name", "a.conf"))
				s.Require().NoError(w.WriteField("note", "ignored"))
				part, err := w.CreateFormFile("file", "a.conf")
				s.Require().NoError(err)
				_, err = part.Write([]byte("data"))
				s.Require().NoError(err)
				_ = w.Close()

				return b, w.FormDataContentType()
			},
			validateFunc: func(in uploadForm, msg string, ok bool) {
				s.Require().True(ok, msg)
				s.Equal(uploadForm{Name: "a.conf", File: []byte("data")}, in)
			},
		},
		{
			name: "when a field of the form is a number, it is read as its type",
			body: func() (*bytes.Buffer, string) {
				b := &bytes.Buffer{}
				w := multipart.NewWriter(b)
				s.Require().NoError(w.WriteField("revision", "3"))
				_ = w.Close()

				return b, w.FormDataContentType()
			},
			validateFunc: func(in uploadForm, _ string, ok bool) {
				s.Require().True(ok)
				s.Equal(3, in.Revision)
			},
		},
		{
			name: "when a field of a number does not parse, it says so",
			body: func() (*bytes.Buffer, string) {
				b := &bytes.Buffer{}
				w := multipart.NewWriter(b)
				s.Require().NoError(w.WriteField("revision", "three"))
				_ = w.Close()

				return b, w.FormDataContentType()
			},
			validateFunc: func(_ uploadForm, msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "invalid form field revision")
			},
		},
		{
			name: "when the form has no file, the file is empty",
			body: func() (*bytes.Buffer, string) {
				b := &bytes.Buffer{}
				w := multipart.NewWriter(b)
				s.Require().NoError(w.WriteField("name", "a.conf"))
				_ = w.Close()

				return b, w.FormDataContentType()
			},
			validateFunc: func(in uploadForm, _ string, ok bool) {
				s.True(ok)
				s.Nil(in.File)
			},
		},
		{
			name:  "when the file makes the form larger than the limit, it names the limit",
			limit: 1 << 10,
			body: func() (*bytes.Buffer, string) {
				b := &bytes.Buffer{}
				w := multipart.NewWriter(b)
				part, err := w.CreateFormFile("file", "a.conf")
				s.Require().NoError(err)
				_, err = part.Write(bytes.Repeat([]byte("a"), 2<<10))
				s.Require().NoError(err)
				s.Require().NoError(w.Close())

				return b, w.FormDataContentType()
			},
			validateFunc: func(in uploadForm, msg string, ok bool) {
				s.False(ok)
				s.Equal("the body is larger than 1024 bytes", msg)
				s.Nil(in.File)
			},
		},
		{
			name: "when the body is not a form, it says so",
			body: func() (*bytes.Buffer, string) {
				return bytes.NewBufferString(`{"name":"a.conf"}`), "application/json"
			},
			validateFunc: func(_ uploadForm, msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "not a multipart form")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.limit != 0 {
				server.SetMaxFormBody(tc.limit)
			}
			body, ct := tc.body()
			req := httptest.NewRequest(http.MethodPost, "/", body)
			req.Header.Set("Content-Type", ct)
			if tc.stored != nil {
				// A parse with no memory stores each file in the
				// temporary directory, and Form does not parse again.
				dir := s.T().TempDir()
				s.T().Setenv("TMPDIR", dir)
				s.Require().NoError(req.ParseMultipartForm(0))
				tc.stored(dir)
			}
			c := echo.New().NewContext(req, httptest.NewRecorder())

			var in uploadForm
			msg, ok := server.Form(c, &in)
			tc.validateFunc(in, msg, ok)
		})
	}
}

// upload is a form with a name and a file.
func (s *ServerPublicTestSuite) upload() (*bytes.Buffer, string) {
	b := &bytes.Buffer{}
	w := multipart.NewWriter(b)
	s.Require().NoError(w.WriteField("name", "a.conf"))
	part, err := w.CreateFormFile("file", "a.conf")
	s.Require().NoError(err)
	_, err = part.Write([]byte("data"))
	s.Require().NoError(err)
	_ = w.Close()

	return b, w.FormDataContentType()
}

type failingBody struct{}

func (failingBody) Read([]byte) (int, error) { return 0, errors.New("broken body") }

// newReadContext is a request to target with body, whose path has key
// seven.
func newReadContext(
	target string,
	body io.Reader,
) *echo.Context {
	c := echo.New().
		NewContext(httptest.NewRequest(http.MethodGet, target, body), httptest.NewRecorder())
	c.SetPathValues(echo.PathValues{{Name: "key", Value: "seven"}})

	return c
}

func (s *ServerPublicTestSuite) TestBody() {
	tests := []struct {
		name         string
		body         io.Reader
		stream       bool
		validateFunc func(msg string, ok bool)
	}{
		{
			name:   "when the field is an io.Reader and the request has no body, it stays nil",
			body:   http.NoBody,
			stream: true,
			validateFunc: func(msg string, ok bool) {
				s.True(ok)
				s.Empty(msg)
			},
		},
		{
			name:   "when the field is an io.Reader, it is the body unread, as a stream",
			body:   failingBody{},
			stream: true,
			validateFunc: func(msg string, ok bool) {
				s.True(ok)
				s.Empty(msg)
			},
		},
		{
			name: "when the body cannot be read it says why",
			body: failingBody{},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Equal("read body: broken body", msg)
			},
		},
		{
			name: "when the body has the most bytes, it is read",
			body: strings.NewReader(
				`{"key":"` + strings.Repeat("a", 4<<20-len(`{"key":""}`)) + `"}`,
			),
			validateFunc: func(msg string, ok bool) {
				s.Empty(msg)
				s.True(ok)
			},
		},
		{
			name: "when the body is larger than the most bytes, it names the limit",
			body: strings.NewReader(`{"key":"` + strings.Repeat("a", 4<<20) + `"}`),
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Equal("the body is larger than 4194304 bytes", msg)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := newReadContext("/", tt.body)
			if tt.stream {
				var stream io.Reader
				msg, ok := server.Body(c, &stream)
				if tt.body == http.NoBody {
					s.Nil(stream)
				} else {
					s.Equal(c.Request().Body, stream)
				}
				tt.validateFunc(msg, ok)

				return
			}
			var in struct{ Key string }

			msg, ok := server.Body(c, &in)

			tt.validateFunc(msg, ok)
		})
	}
}

func (s *ServerPublicTestSuite) TestDefaults() {
	type page struct {
		Key    string `json:"key"    in:"path"  default:"k"`
		Limit  int    `json:"limit"  in:"query" default:"20"`
		Offset int    `json:"offset" in:"query" default:"5"`
		Kind   string `json:"kind"   in:"form"  default:"raw"`
		Note   string `json:"note"`
	}
	type bad struct {
		Limit int `json:"limit" in:"query" default:"many"`
	}
	tests := []struct {
		name    string
		in      any
		want    any
		wantMsg string
	}{
		{
			name: "when a field is zero, it gets its default; a path, a given value and no tag stay",
			in:   &page{Offset: 2},
			want: &page{Limit: 20, Offset: 2, Kind: "raw"},
		},
		{
			name:    "when a default is not the type of its field, it says why",
			in:      &bad{},
			want:    &bad{},
			wantMsg: "invalid default of Limit",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			msg, ok := server.Defaults(tt.in)

			s.Equal(tt.wantMsg == "", ok)
			s.Contains(msg, tt.wantMsg)
			s.Equal(tt.want, tt.in)
		})
	}
}

func (s *ServerPublicTestSuite) TestParam() {
	tests := []struct {
		name         string
		target       string
		value        string
		validateFunc func(msg string, ok bool, key int, name string)
	}{
		{
			name:   "when the value is not the type of the field it says why",
			target: "/",
			value:  "seven",
			validateFunc: func(msg string, ok bool, _ int, _ string) {
				s.False(ok)
				s.Contains(msg, "invalid path parameter key")
			},
		},
		{
			name:   "when the path has an escape that its plain form loses, the value is unescaped",
			target: "/api/file/osapi%2Fcron.tmpl",
			value:  "osapi%2Fcron.tmpl",
			validateFunc: func(msg string, ok bool, _ int, name string) {
				s.True(ok)
				s.Empty(msg)
				s.Equal("osapi/cron.tmpl", name)
			},
		},
		{
			name:   "when the path has no such escape, a percent sign stays",
			target: "/api/file/100%25",
			value:  "100%",
			validateFunc: func(msg string, ok bool, _ int, name string) {
				s.True(ok)
				s.Empty(msg)
				s.Equal("100%", name)
			},
		},
		{
			name:   "when an escaped value is not a valid escape, it says why",
			target: "/api/file/a%2Fb",
			value:  "a%zz",
			validateFunc: func(msg string, ok bool, _ int, _ string) {
				s.False(ok)
				s.Contains(msg, "invalid path parameter key")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := newReadContext(tt.target, http.NoBody)
			c.SetPathValues(echo.PathValues{{Name: "key", Value: tt.value}})
			var key int
			var name string

			msg, ok := server.Param(c, "key", &key)
			if strings.HasPrefix(tt.target, "/api/file/") {
				msg, ok = server.Param(c, "key", &name)
			}

			tt.validateFunc(msg, ok, key, name)
		})
	}
}

func (s *ServerPublicTestSuite) TestQuery() {
	tests := []struct {
		name         string
		target       string
		count        int
		validateFunc func(msg string, ok bool, count int, names []string, sizes []int)
	}{
		{
			name:   "when the value is not the type of the field it says why",
			target: "/?count=three",
			validateFunc: func(msg string, ok bool, _ int, _ []string, _ []int) {
				s.False(ok)
				s.Contains(msg, "invalid query parameter count")
			},
		},
		{
			name:   "when the value is the type of the field it is read",
			target: "/?count=3",
			validateFunc: func(msg string, ok bool, count int, _ []string, _ []int) {
				s.True(ok, msg)
				s.Equal(3, count)
			},
		},
		{
			name:   "when the request does not have the value it leaves the field as it is",
			target: "/",
			count:  9,
			validateFunc: func(_ string, ok bool, count int, names []string, sizes []int) {
				s.True(ok)
				s.Equal(9, count)
				s.Nil(names)
				s.Nil(sizes)
			},
		},
		{
			name:   "when a list is the parameter once for each item, each item is read",
			target: "/?name=nats&name=agent&size=1&size=2",
			validateFunc: func(_ string, ok bool, _ int, names []string, sizes []int) {
				s.True(ok)
				s.Equal([]string{"nats", "agent"}, names)
				s.Equal([]int{1, 2}, sizes)
			},
		},
		{
			name:   "when an item of a list is not its type it says why",
			target: "/?size=1&size=two",
			validateFunc: func(msg string, ok bool, _ int, _ []string, _ []int) {
				s.False(ok)
				s.Contains(msg, "invalid query parameter size")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			count := tt.count
			var names []string
			var sizes []int
			c := newReadContext(tt.target, http.NoBody)
			msg, ok := server.Query(c, "count", &count)
			if ok {
				msg, ok = server.Query(c, "name", &names)
			}
			if ok {
				msg, ok = server.Query(c, "size", &sizes)
			}

			tt.validateFunc(msg, ok, count, names, sizes)
		})
	}
}

// request is an echo context of a request, for a Valid outside a route.
func (s *ServerPublicTestSuite) request() *echo.Context {
	return echo.New().
		NewContext(httptest.NewRequest(http.MethodGet, "/", nil), httptest.NewRecorder())
}

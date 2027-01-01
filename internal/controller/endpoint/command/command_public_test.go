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

package command_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/cli"
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	endpointcommand "github.com/osapi-io/osapi/internal/controller/endpoint/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint/command/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

type getInput struct {
	Name  string   `json:"name"  in:"path"`
	Limit int      `json:"limit" in:"query"`
	Tags  []string `json:"tag"   in:"query"`
	Skip  string   `json:"-"`
	note  string
}

type setInput struct {
	Name  string `json:"name"  in:"path"`
	Value string `json:"value"`
	Count int
}

type Retry struct {
	Reason string `json:"reason"`
}

type retryInput struct {
	Body Retry `in:"body"`
}

type badBody struct {
	Body func() `in:"body"`
}

type formInput struct {
	Name string `json:"name" in:"form"`
	Note string `json:"note" in:"form"`
	File []byte `json:"file" in:"form"`
}

type streamInput struct {
	Name   string    `json:"name"   in:"path"`
	Sha256 string    `json:"sha256" in:"query"`
	File   io.Reader `json:"file"   in:"body"`
}

type pageInput struct {
	After string `json:"after" in:"query"`
}

// untaggedPageInput names its cursor by its Go name, with no json tag.
type untaggedPageInput struct {
	After string `in:"query"`
}

type page struct {
	Names []string `json:"names"`
	Next  string   `json:"next"`
}

type thing struct {
	Name string `json:"name"`
}

var group = endpoint.Define("thing", "Things",
	endpoint.Get[getInput, thing]("get"),
	endpoint.Put[setInput, thing]("set"),
	endpoint.Post[retryInput, thing]("retry").Sub("retry"),
	endpoint.Post[badBody, thing]("bad").Sub("bad"),
	endpoint.Get[string, thing]("raw").Sub("raw"),
	endpoint.Post[formInput, thing]("upload").Sub("upload"),
	endpoint.Post[streamInput, thing]("stream").Sub("stream"),
	endpoint.Get[pageInput, page]("pages").Sub("pages").Pages("after", "next"),
	endpoint.Get[untaggedPageInput, page]("untagged").Sub("untagged").Pages("After", "next"),
	endpoint.Get[getInput, thing]("probe").Sub("probe").
		Answers(http.StatusServiceUnavailable, "Not ready."),
)

// answers is what the caller of a row answers: with pages, the next of
// them for each call, then the last; with err, the error.
type answers struct {
	answer []byte
	pages  [][]byte
	err    error
}

// sent is what the caller of a row was sent: the last request, and the
// path of each one.
type sent struct {
	method, path, contentType string
	body                      []byte
	paths                     []string
}

// caller is a Caller that keeps what it is sent in got, and answers as a
// says.
func caller(
	ctrl *gomock.Controller,
	a answers,
	got *sent,
) *mocks.MockCaller {
	m := mocks.NewMockCaller(ctrl)
	m.EXPECT().Send(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context,
			method string,
			path string,
			contentType string,
			body []byte,
		) (*client.Response[json.RawMessage], error) {
			got.method, got.path, got.contentType, got.body = method, path, contentType, body
			got.paths = append(got.paths, path)
			if a.err != nil {
				return nil, a.err
			}
			if len(a.pages) > 0 {
				a.answer, a.pages = a.pages[0], a.pages[1:]
			}

			return client.NewResponse(json.RawMessage(a.answer), a.answer), nil
		}).
		AnyTimes()
	m.EXPECT().Stream(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context,
			method string,
			path string,
			body io.Reader,
		) (*client.Response[json.RawMessage], error) {
			data, err := io.ReadAll(body)
			if err != nil {
				return nil, err
			}
			got.method, got.path, got.contentType, got.body = method, path, "stream", data
			got.paths = append(got.paths, path)

			return client.NewResponse(json.RawMessage(a.answer), a.answer), a.err
		}).
		AnyTimes()

	return m
}

type CommandPublicTestSuite struct {
	suite.Suite
}

func (s *CommandPublicTestSuite) TestBuild() {
	tests := []struct {
		name     string
		method   string
		in       any
		wantPath string
		wantBody string
		wantForm map[string]string
		wantErr  bool
	}{
		{
			name:     "when the input has a key and a query, they go in the path",
			method:   "get",
			in:       getInput{Name: "web 01", Limit: 3},
			wantPath: "/api/thing/web%2001?limit=3",
		},
		{
			name:     "when a query field is a list, each item is the parameter once",
			method:   "get",
			in:       getInput{Name: "web", Tags: []string{"a", "b"}},
			wantPath: "/api/thing/web?tag=a&tag=b",
		},
		{
			name:     "when a field is not exported, it is left out",
			method:   "get",
			in:       getInput{Name: "web", note: "a note"},
			wantPath: "/api/thing/web",
		},
		{
			name:     "when a query field is zero, it is left out",
			method:   "get",
			in:       getInput{Name: "web"},
			wantPath: "/api/thing/web",
		},
		{
			name:     "when the input has other fields, they are the JSON body",
			method:   "set",
			in:       setInput{Name: "web", Value: "v", Count: 2},
			wantPath: "/api/thing/web",
			wantBody: `{"Count":2,"value":"v"}`,
		},
		{
			name:     "when a field is the whole body, it is the body",
			method:   "retry",
			in:       retryInput{Body: Retry{Reason: "again"}},
			wantPath: "/api/thing/retry",
			wantBody: `{"reason":"again"}`,
		},
		{
			name:     "when the input is not a struct, there is no body",
			method:   "raw",
			in:       "x",
			wantPath: "/api/thing/raw",
		},
		{
			name:     "when the input has form fields, the body is a form without its zero fields",
			method:   "upload",
			in:       formInput{Name: "a.conf", File: []byte("data")},
			wantPath: "/api/thing/upload",
			wantForm: map[string]string{"name": "a.conf", "file": "data"},
		},
		{
			name:    "when the body cannot be encoded, it is an error",
			method:  "bad",
			in:      badBody{Body: func() {}},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path, body, contentType, err := endpointcommand.Build(
				group,
				group.Method(tc.method),
				tc.in,
			)

			if tc.wantErr {
				s.Error(err)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantPath, path)
			if tc.wantForm != nil {
				_, params, err := mime.ParseMediaType(contentType)
				s.Require().NoError(err)
				form, err := multipart.NewReader(bytes.NewReader(body), params["boundary"]).
					ReadForm(1 << 20)
				s.Require().NoError(err)
				s.Equal([]string{tc.wantForm["name"]}, form.Value["name"])
				s.NotContains(form.Value, "note")
				f, err := form.File["file"][0].Open()
				s.Require().NoError(err)
				data, err := io.ReadAll(f)
				s.Require().NoError(err)
				s.Equal(tc.wantForm["file"], string(data))

				return
			}
			s.Equal("application/json", contentType)
			if tc.wantBody == "" {
				s.Nil(body)
			} else {
				s.JSONEq(tc.wantBody, string(body))
			}
		})
	}
}

// capture is what f prints to stdout.
func capture(
	f func(),
) (string, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	stdout := os.Stdout
	os.Stdout = w
	f()
	_ = w.Close()
	os.Stdout = stdout
	out, err := io.ReadAll(r)

	return string(out), err
}

func (s *CommandPublicTestSuite) TestRun() {
	tests := []struct {
		name         string
		method       string
		in           any
		json         bool
		answers      answers
		validateFunc func(c *sent, out string, err error)
	}{
		{
			name:    "when the call answers, it sends the method's verb",
			method:  "get",
			in:      getInput{Name: "web"},
			json:    true,
			answers: answers{answer: []byte(`{"name":"web-01"}`)},
			validateFunc: func(c *sent, out string, err error) {
				s.Require().NoError(err)
				s.Equal("GET", c.method)
				s.Contains(out, `"web-01"`)
			},
		},
		{
			name:    "when --json is given, the body prints as it came",
			method:  "get",
			in:      getInput{Name: "web"},
			json:    true,
			answers: answers{answer: []byte(`{"name":"web-01"}`)},
			validateFunc: func(_ *sent, out string, err error) {
				s.Require().NoError(err)
				s.Contains(out, `"web-01"`)
			},
		},
		{
			name:    "when the input has a stream, the request streams it, and builds no body",
			method:  "stream",
			in:      streamInput{Name: "app.conf", File: strings.NewReader("data")},
			json:    true,
			answers: answers{answer: []byte(`{"name":"app.conf"}`)},
			validateFunc: func(c *sent, out string, err error) {
				s.Require().NoError(err)
				s.Equal("POST", c.method)
				s.Equal("/api/thing/stream/app.conf", c.path)
				s.Equal("stream", c.contentType)
				s.Equal("data", string(c.body))
				s.Contains(out, `"app.conf"`)
			},
		},
		{
			name:    "when the input has a body, the request sends it",
			method:  "retry",
			in:      retryInput{Body: Retry{Reason: "flaky"}},
			json:    true,
			answers: answers{answer: []byte(`{"name":"web-03"}`)},
			validateFunc: func(c *sent, out string, err error) {
				s.Require().NoError(err)
				s.Contains(string(c.body), `"flaky"`)
				s.Contains(out, `"web-03"`)
			},
		},
		{
			name:   "when the method answers a status with its output, it prints that output",
			method: "probe",
			in:     getInput{Name: "web"},
			json:   true,
			answers: answers{err: &client.APIError{
				StatusCode: http.StatusServiceUnavailable,
				Body:       []byte(`{"name":"not ready"}`),
			}},
			validateFunc: func(_ *sent, out string, err error) {
				s.Require().NoError(err)
				s.Contains(out, `"not ready"`)
			},
		},
		{
			name:    "when a status is not one the method answers, it is the error",
			method:  "probe",
			in:      getInput{Name: "web"},
			answers: answers{err: &client.APIError{StatusCode: http.StatusNotFound}},
			validateFunc: func(_ *sent, _ string, err error) {
				s.Error(err)
			},
		},
		{
			name:    "when the method answers, a method with no output fields prints the body as JSON",
			method:  "set",
			in:      setInput{Name: "web"},
			answers: answers{answer: []byte(`{"name":"web-02"}`)},
			validateFunc: func(c *sent, out string, err error) {
				s.Require().NoError(err)
				s.Equal("PUT", c.method)
				s.Contains(out, `"web-02"`)
			},
		},
		{
			name:   "when the method pages, it reads each page to the last and prints each",
			method: "pages",
			in:     pageInput{},
			json:   true,
			answers: answers{pages: [][]byte{
				[]byte(`{"names":["a"],"next":"7"}`),
				[]byte(`{"names":["b"],"next":"3"}`),
				[]byte(`{"names":["c"]}`),
			}},
			validateFunc: func(c *sent, out string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					"/api/thing/pages",
					"/api/thing/pages?after=7",
					"/api/thing/pages?after=3",
				}, c.paths)
				s.Contains(out, `"a"`)
				s.Contains(out, `"b"`)
				s.Contains(out, `"c"`)
			},
		},
		{
			name:   "when the cursor field has no json tag, its Go name names it",
			method: "untagged",
			in:     untaggedPageInput{},
			json:   true,
			answers: answers{pages: [][]byte{
				[]byte(`{"names":["a"],"next":"7"}`),
				[]byte(`{"names":["b"]}`),
			}},
			validateFunc: func(c *sent, _ string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					"/api/thing/untagged",
					"/api/thing/untagged?After=7",
				}, c.paths)
			},
		},
		{
			name:    "when a page fails, the error is reported and no more pages are read",
			method:  "pages",
			in:      pageInput{},
			answers: answers{err: errors.New("api error (500): failed")},
			validateFunc: func(c *sent, _ string, err error) {
				s.EqualError(err, "api error (500): failed")
				s.Len(c.paths, 1)
			},
		},
		{
			name:    "when a method does not page, a next in its answer reads no more",
			method:  "get",
			in:      getInput{Name: "web"},
			json:    true,
			answers: answers{answer: []byte(`{"name":"web-01","next":"7"}`)},
			validateFunc: func(c *sent, _ string, err error) {
				s.Require().NoError(err)
				s.Len(c.paths, 1)
			},
		},
		{
			name:    "when the call fails, the error is reported",
			method:  "get",
			in:      getInput{Name: "web"},
			answers: answers{err: errors.New("api error (404): not found")},
			validateFunc: func(_ *sent, _ string, err error) {
				s.EqualError(err, "api error (404): not found")
			},
		},
		{
			name:    "when the request cannot be built, the error is reported",
			method:  "bad",
			in:      badBody{Body: func() {}},
			answers: answers{},
			validateFunc: func(_ *sent, _ string, err error) {
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var gotErr error
			parent := &cobra.Command{Use: "client"}
			got := &sent{}
			c := caller(gomock.NewController(s.T()), tc.answers, got)
			endpointcommand.Use(func() endpointcommand.Caller { return c })
			s.Require().NoError(clicommand.Attach(parent, clicommand.Deps{
				JSON:      func() bool { return tc.json },
				Error:     func(err error) { gotErr = err },
				PrintJSON: cli.PrintJSON,
			}))
			cmd := &cobra.Command{}
			cmd.SetContext(context.Background())

			out, err := capture(func() {
				switch in := tc.in.(type) {
				case getInput:
					endpointcommand.Run(cmd, group, tc.method, in)
				case setInput:
					endpointcommand.Run(cmd, group, tc.method, in)
				case retryInput:
					endpointcommand.Run(cmd, group, tc.method, in)
				case badBody:
					endpointcommand.Run(cmd, group, tc.method, in)
				case pageInput:
					endpointcommand.Run(cmd, group, tc.method, in)
				case untaggedPageInput:
					endpointcommand.Run(cmd, group, tc.method, in)
				case streamInput:
					endpointcommand.Run(cmd, group, tc.method, in)
				}
			})
			s.Require().NoError(err)

			tc.validateFunc(got, out, gotErr)
			// The caller answers with no traceresponse header, so the call
			// has no trace to print.
			s.Empty(clicommand.TraceID())
		})
	}
}

func (s *CommandPublicTestSuite) TestRows() {
	tests := []struct {
		name         string
		method       string
		in           any
		answers      answers
		validateFunc func(got sent, resp *client.Response[client.Collection[thing]], err error)
	}{
		{
			name:   "when a step sends a method, it gets the row of each host",
			method: "get",
			in:     getInput{Name: "web", Limit: 2},
			answers: answers{
				answer: []byte(`{"job_id":"j1","results":[{"name":"a"},{"name":"b"}]}`),
			},
			validateFunc: func(got sent, resp *client.Response[client.Collection[thing]], err error) {
				s.Require().NoError(err)
				s.Equal(http.MethodGet, got.method)
				s.Equal("/api/thing/web?limit=2", got.path)
				s.Equal("j1", resp.Data.JobID)
				s.Equal([]thing{{Name: "a"}, {Name: "b"}}, resp.Data.Results)
				s.JSONEq(`{"job_id":"j1","results":[{"name":"a"},{"name":"b"}]}`,
					string(resp.RawJSON()))
			},
		},
		{
			name:    "when the input has a stream, the stream is the body",
			method:  "stream",
			in:      streamInput{Name: "f", File: strings.NewReader("data")},
			answers: answers{answer: []byte(`{"results":[]}`)},
			validateFunc: func(got sent, resp *client.Response[client.Collection[thing]], err error) {
				s.Require().NoError(err)
				s.Equal("stream", got.contentType)
				s.Equal("data", string(got.body))
				s.Empty(resp.Data.Results)
			},
		},
		{
			name:   "when the group has no such method, the step fails",
			method: "missing",
			in:     getInput{},
			validateFunc: func(_ sent, resp *client.Response[client.Collection[thing]], err error) {
				s.EqualError(err, `thing has no method "missing"`)
				s.Nil(resp)
			},
		},
		{
			name:   "when the body does not encode, the step fails",
			method: "bad",
			in:     badBody{Body: func() {}},
			validateFunc: func(_ sent, resp *client.Response[client.Collection[thing]], err error) {
				s.ErrorContains(err, "unsupported type")
				s.Nil(resp)
			},
		},
		{
			name:    "when the API fails, the step fails with its error",
			method:  "get",
			in:      getInput{Name: "web"},
			answers: answers{err: errors.New("the API is down")},
			validateFunc: func(_ sent, resp *client.Response[client.Collection[thing]], err error) {
				s.EqualError(err, "the API is down")
				s.Nil(resp)
			},
		},
		{
			name:    "when the answer has no rows, the step fails",
			method:  "get",
			in:      getInput{Name: "web"},
			answers: answers{answer: []byte(`{"results":"none"}`)},
			validateFunc: func(_ sent, resp *client.Response[client.Collection[thing]], err error) {
				s.ErrorContains(err, "thing get: decode the rows")
				s.Nil(resp)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got sent
			c := caller(gomock.NewController(s.T()), tc.answers, &got)

			resp, err := endpointcommand.Rows[thing](
				context.Background(),
				c,
				group,
				tc.method,
				tc.in,
			)

			tc.validateFunc(got, resp, err)
		})
	}
}

func TestCommandPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CommandPublicTestSuite))
}

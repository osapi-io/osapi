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

package extensions_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// backup is the extension of the tests, with a hash.
var backup = types.Extension{
	Name: "acme.backup", Kind: types.ExtensionBehavior,
	Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0", Sum: "h1:backup=",
}

// record is the answer of the log for backup: its hash, and the hash of
// its go.mod.
const record = "1234\n" +
	"github.com/acme/osapi-backup v0.4.0 h1:backup=\n" +
	"github.com/acme/osapi-backup v0.4.0/go.mod h1:gomod=\n\n" +
	"go.sum database tree\n"

type SumPublicTestSuite struct {
	suite.Suite
}

func (s *SumPublicTestSuite) TearDownSubTest() {
	extensions.ResetSumDB()
	extensions.ResetNow()
}

func (s *SumPublicTestSuite) TestVerify() {
	with := func(change func(*types.Extension)) types.Extension {
		e := backup
		change(&e)

		return e
	}
	tests := []struct {
		name string
		env  map[string]string
		// answer is the status and the body of the log, or 0 to close the
		// connection.
		status int
		body   string
		item   types.Extension
		// url replaces the URL of the log when it is not "".
		url string
		// twice checks the hash a second time, after: the cache keeps an
		// answer of the log for an hour, and a failed lookup for five
		// minutes.
		twice        bool
		after        time.Duration
		validateFunc func(got types.SumStatus, lookups int, spans tracetest.SpanStubs)
	}{
		{
			name:   "when the log answered within the hour, it asks it one time",
			status: http.StatusOK,
			body:   record,
			item:   backup,
			twice:  true,
			after:  59 * time.Minute,
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumVerified, got)
				s.Equal(1, lookups)
			},
		},
		{
			name:   "when the answer of the log is an hour old, it asks it again",
			status: http.StatusOK,
			body:   record,
			item:   backup,
			twice:  true,
			after:  time.Hour,
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumVerified, got)
				s.Equal(2, lookups)
			},
		},
		{
			name:   "when a lookup failed within five minutes, it does not ask again",
			status: http.StatusBadGateway,
			item:   backup,
			twice:  true,
			after:  4 * time.Minute,
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Equal(1, lookups)
			},
		},
		{
			name:   "when a lookup failed five minutes ago, it asks again",
			status: http.StatusBadGateway,
			item:   backup,
			twice:  true,
			after:  5 * time.Minute,
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Equal(2, lookups)
			},
		},
		{
			name:   "when the log has the hash, it is verified, in a span of the lookup",
			status: http.StatusOK,
			body:   record,
			item:   backup,
			validateFunc: func(got types.SumStatus, lookups int, spans tracetest.SpanStubs) {
				s.Equal(types.SumVerified, got)
				s.Equal(1, lookups)
				s.Require().Len(spans, 1)
				s.Equal("extension.sum.lookup", spans[0].Name)
				s.Contains(spans[0].Attributes,
					attribute.String("osapi.extension.module", "github.com/acme/osapi-backup"))
				s.Contains(spans[0].Attributes,
					attribute.String("osapi.extension.module_version", "v0.4.0"))
				s.Equal(codes.Unset, spans[0].Status.Code)
			},
		},
		{
			name:   "when the log has another hash for the version, it is private",
			status: http.StatusOK,
			body:   record,
			item:   with(func(e *types.Extension) { e.Sum = "h1:changed=" }),
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Equal(1, lookups)
			},
		},
		{
			name:   "when the log does not have the module, it is private",
			status: http.StatusNotFound,
			item:   backup,
			validateFunc: func(got types.SumStatus, _ int, spans tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Equal(codes.Unset, spans[0].Status.Code)
			},
		},
		{
			name:   "when the log removed the module, it is private",
			status: http.StatusGone,
			item:   backup,
			validateFunc: func(got types.SumStatus, _ int, _ tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
			},
		},
		{
			name:   "when the log fails, it is private, and the span has the error",
			status: http.StatusInternalServerError,
			item:   backup,
			validateFunc: func(got types.SumStatus, _ int, spans tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Equal(codes.Error, spans[0].Status.Code)
				s.Contains(spans[0].Status.Description, "500")
			},
		},
		{
			name: "when the answer of the log ends before its length, it is private",
			item: backup,
			validateFunc: func(got types.SumStatus, _ int, spans tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Equal(codes.Error, spans[0].Status.Code)
			},
		},
		{
			name: "when the log cannot be reached, it is private",
			item: backup,
			url:  "http://127.0.0.1:0",
			validateFunc: func(got types.SumStatus, _ int, spans tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Equal(codes.Error, spans[0].Status.Code)
			},
		},
		{
			name: "when the URL of the log is not a URL, it is private",
			item: backup,
			url:  "http://bad host",
			validateFunc: func(got types.SumStatus, _ int, spans tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Equal(codes.Error, spans[0].Status.Code)
			},
		},
		{
			name: "when the module path is not valid, it is private with no lookup",
			item: with(func(e *types.Extension) { e.Module = "Bad Path" }),
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Zero(lookups)
			},
		},
		{
			name: "when the version is not valid, it is private with no lookup",
			item: with(func(e *types.Extension) { e.ModuleVersion = "v1!0" }),
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Zero(lookups)
			},
		},
		{
			name: "when the module has no hash, it is devel with no lookup",
			item: with(func(e *types.Extension) { e.Sum = "" }),
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumDevel, got)
				s.Zero(lookups)
			},
		},
		{
			name:   "when GOSUMDB is off, it is private with no lookup",
			env:    map[string]string{"GOSUMDB": "off"},
			status: http.StatusOK,
			body:   record,
			item:   backup,
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Zero(lookups)
			},
		},
		{
			name:   "when GONOSUMDB names the module, it is private with no lookup",
			env:    map[string]string{"GONOSUMDB": "github.com/acme/*", "GOPRIVATE": "example.com"},
			status: http.StatusOK,
			body:   record,
			item:   backup,
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Zero(lookups)
			},
		},
		{
			name:   "when GOPRIVATE names the module and GONOSUMDB is empty, it is private",
			env:    map[string]string{"GOPRIVATE": "github.com/acme"},
			status: http.StatusOK,
			body:   record,
			item:   backup,
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumPrivate, got)
				s.Zero(lookups)
			},
		},
		{
			name:   "the binary as a service verifies a hash as Verify does",
			status: http.StatusOK,
			body:   record,
			item:   backup,
			validateFunc: func(_ types.SumStatus, _ int, _ tracetest.SpanStubs) {
				got := extensions.Binary{}.Verify(context.Background(), []types.Extension{backup})
				s.Equal(types.SumVerified, got[0].SumStatus)
			},
		},
		{
			name:   "when GONOSUMDB names another module, it asks the log",
			env:    map[string]string{"GONOSUMDB": "example.com", "GOPRIVATE": "github.com/acme"},
			status: http.StatusOK,
			body:   record,
			item:   backup,
			validateFunc: func(got types.SumStatus, lookups int, _ tracetest.SpanStubs) {
				s.Equal(types.SumVerified, got)
				s.Equal(1, lookups)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			for k, v := range map[string]string{"GOSUMDB": "", "GONOSUMDB": "", "GOPRIVATE": ""} {
				s.T().Setenv(k, v)
			}
			for k, v := range tc.env {
				s.T().Setenv(k, v)
			}
			lookups := 0
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					lookups++
					s.Equal("/lookup/github.com/acme/osapi-backup@v0.4.0", r.URL.Path)
					if tc.status == 0 {
						w.Header().Set("Content-Length", "100")
						_, _ = w.Write([]byte("short"))

						return
					}
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}),
			)
			defer srv.Close()
			url := srv.URL
			if tc.url != "" {
				url = tc.url
			}
			extensions.SetSumDB(url)
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			ctx, parent := otel.Tracer("test").Start(context.Background(), "request")
			start := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
			extensions.SetNow(start)
			if tc.twice {
				extensions.Verify(ctx, []types.Extension{tc.item})
				extensions.SetNow(start.Add(tc.after))
			}

			got := extensions.Verify(ctx, []types.Extension{tc.item})

			parent.End()
			var spans tracetest.SpanStubs
			for _, sp := range tracetest.SpanStubsFromReadOnlySpans(recorder.Ended()) {
				if strings.HasPrefix(sp.Name, "extension.") {
					spans = append(spans, sp)
				}
			}
			s.Require().Len(got, 1)
			s.Equal(tc.item.Name, got[0].Name)
			tc.validateFunc(got[0].SumStatus, lookups, spans)
		})
	}
}

func TestSumPublicTestSuite(t *testing.T) { suite.Run(t, new(SumPublicTestSuite)) }

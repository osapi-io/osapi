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

package validation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/validation"
)

type HostnamePublicTestSuite struct {
	suite.Suite

	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func (s *HostnamePublicTestSuite) SetupSubTest() {
	s.previous = otel.GetTracerProvider()
	s.recorder = tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
}

func (s *HostnamePublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
	validation.RegisterHostnameValidator(nil)
}

// renameBody and renameRequest have the shape of a generated request: the
// target in the path, and the name in the body.
type renameBody struct {
	Name string `json:"name" validate:"required,max=253,dns_name,free_hostname"`
}

type renameRequest struct {
	Hostname string     `json:"hostname" validate:"required"`
	Body     renameBody `                validate:"required" in:"body"`
}

func (s *HostnamePublicTestSuite) TestFreeHostname() {
	ctx := context.Background()
	// held is the lookup where m-2 has web-02.
	held := func(_ context.Context, target string, name string) (string, error) {
		if name == "web-02" && target != "m-2" {
			return "web-02 is a name of machine m-2, not of " + target, nil
		}

		return "", nil
	}
	request := func(target string, name string) renameRequest {
		return renameRequest{Hostname: target, Body: renameBody{Name: name}}
	}

	tests := []struct {
		name   string
		ctx    context.Context
		lookup validation.HostnameLookup
		in     any
		// tag is the rule of in when it is one value, not a struct.
		tag  string
		want string
	}{
		{
			name: "when no lookup is set, the rule passes",
			ctx:  ctx, in: request("m-1", "web-02"),
		},
		{
			name: "when the name is free, the rule passes",
			ctx:  ctx, lookup: held, in: request("m-1", "web-03"),
		},
		{
			name: "when the host has the name already, the rule passes",
			ctx:  ctx, lookup: held, in: request("m-2", "web-02"),
		},
		{
			name: "when a different machine has the name, the error is on the field and names it",
			ctx:  ctx, lookup: held, in: request("m-1", "web-02"),
			want: "Body.name: web-02 is a name of machine m-2, not of m-1 (rule free_hostname)",
		},
		{
			name:   "when the request is a pointer, its target is read too",
			ctx:    ctx,
			lookup: held,
			in:     &renameRequest{Hostname: "m-2", Body: renameBody{Name: "web-02"}},
		},
		{
			name: "when the input has no target, the target of the context is checked",
			ctx:  validation.WithTarget(ctx, "m-2"), lookup: held, in: renameBody{Name: "web-02"},
		},
		{
			name: "when nothing names the target, a held name is refused",
			ctx:  ctx, lookup: held, in: renameBody{Name: "web-02"},
			want: "name: web-02 is a name of machine m-2, not of  (rule free_hostname)",
		},
		{
			name: "when the value is in no struct, the refusal has no reason",
			ctx:  ctx, lookup: held, in: "web-02", tag: "free_hostname",
			want: "the value is not valid (rule free_hostname)",
		},
		{
			name: "when the names cannot be read, the name is refused without the cause",
			ctx:  ctx,
			lookup: func(context.Context, string, string) (string, error) {
				return "", errors.New("nats: timeout")
			},
			in: request("m-1", "web-03"),
			want: "Body.name: the controller could not read the names of the admitted machines: " +
				"try again (rule free_hostname)",
		},
		{
			name: "when the name is not a hostname, the lookup does not run",
			ctx:  ctx,
			lookup: func(context.Context, string, string) (string, error) {
				s.Fail("the lookup ran")

				return "", nil
			},
			in: request("m-1", "web 02"),
			want: `Body.name: "web 02" is not a valid hostname: labels of 1 to 63 letters, digits and ` +
				"dashes, not starting or ending with a dash (rule dns_name)",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			validation.RegisterHostnameValidator(tc.lookup)

			got, ok := validation.Struct(tc.ctx, tc.in)
			if tc.tag != "" {
				got, ok = validation.Var(tc.ctx, tc.in, tc.tag)
			}

			s.Equal(tc.want == "", ok)
			s.Equal(tc.want, got)
		})
	}
}

// TestHostnameLookupSpan checks that a lookup has a span under the request's,
// with the target and, when the names cannot be read, the cause.
func (s *HostnamePublicTestSuite) TestHostnameLookupSpan() {
	tests := []struct {
		name   string
		lookup validation.HostnameLookup
		want   []string
		status codes.Code
		detail string
	}{
		{
			name: "when no lookup is set opens no span",
		},
		{
			name: "when the name is refused opens a span with the target and no error",
			lookup: func(context.Context, string, string) (string, error) {
				return "held", nil
			},
			want: []string{"validate.hostname m-1"},
		},
		{
			name: "when the names cannot be read the span has the cause",
			lookup: func(context.Context, string, string) (string, error) {
				return "", errors.New("nats: timeout")
			},
			want:   []string{"validate.hostname m-1"},
			status: codes.Error,
			detail: "nats: timeout",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			validation.RegisterHostnameValidator(tc.lookup)

			ctx, request := otel.Tracer("test").Start(context.Background(), "request")
			_, _ = validation.Struct(ctx, renameRequest{
				Hostname: "m-1", Body: renameBody{Name: "web-02"},
			})

			var got []string
			for _, sp := range s.recorder.Ended() {
				s.Equal(request.SpanContext().SpanID(), sp.Parent().SpanID())
				s.Equal(tc.status, sp.Status().Code)
				s.Equal(tc.detail, sp.Status().Description)
				for _, a := range sp.Attributes() {
					got = append(got, sp.Name()+" "+a.Value.AsString())
				}
			}
			request.End()
			s.Equal(tc.want, got)
		})
	}
}

func TestHostnamePublicTestSuite(t *testing.T) {
	suite.Run(t, new(HostnamePublicTestSuite))
}

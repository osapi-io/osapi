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

	"github.com/osapi-io/osapi/internal/validation"
)

type OneHostPublicTestSuite struct {
	suite.Suite
}

func (s *OneHostPublicTestSuite) TearDownSubTest() {
	validation.RegisterOneHostValidator(nil)
}

// addressBody and addressRequest have the shape of a generated request: the
// target in the path, and the values that are for one host in the body.
type addressBody struct {
	Addresses []string `json:"addresses" validate:"omitempty,max=2,one_host,dive,cidr"`
	MAC       string   `json:"mac"       validate:"omitempty,one_host"`
	DHCP4     bool     `json:"dhcp4"`
}

type addressRequest struct {
	Hostname string      `json:"hostname" validate:"required"`
	Body     addressBody `                validate:"required" in:"body"`
}

// TestOneHost checks the rule, and the span of its lookup: one for each field
// that has the rule, with the target and, when the lookup fails, the cause.
func (s *OneHostPublicTestSuite) TestOneHost() {
	ctx := context.Background()
	many := func(_ context.Context, target string) (string, error) {
		if target == "_all" {
			return "_all is 2 hosts", nil
		}

		return "", nil
	}
	address := addressBody{Addresses: []string{"192.0.2.5/24"}}

	tests := []struct {
		name   string
		ctx    context.Context
		lookup validation.OneHostLookup
		in     any
		want   string
		spans  []string
		status codes.Code
	}{
		{
			name: "when no lookup is set, the rule passes with no span",
			ctx:  ctx, in: addressRequest{Hostname: "_all", Body: address},
		},
		{
			name: "when the target is one host, the rule passes",
			ctx:  ctx, lookup: many, in: addressRequest{Hostname: "m-1", Body: address},
			spans: []string{"validate.one_host m-1"},
		},
		{
			name: "when the target is more hosts, each field with the rule is refused",
			ctx:  ctx, lookup: many,
			in: addressRequest{Hostname: "_all", Body: addressBody{
				Addresses: []string{"192.0.2.5/24"}, MAC: "52:54:00:aa:bb:cc",
			}},
			want: "Body.addresses: _all is 2 hosts (rule one_host); " +
				"Body.mac: _all is 2 hosts (rule one_host)",
			spans: []string{"validate.one_host _all", "validate.one_host _all"},
		},
		{
			name: "when the fields are empty, more hosts are valid",
			ctx:  ctx, lookup: many,
			in: addressRequest{Hostname: "_all", Body: addressBody{DHCP4: true}},
		},
		{
			name: "when the input has no target, the target of the context is checked",
			ctx:  validation.WithTarget(ctx, "_all"), lookup: many, in: address,
			want:  "addresses: _all is 2 hosts (rule one_host)",
			spans: []string{"validate.one_host _all"},
		},
		{
			name: "when the hosts cannot be counted, the value is refused without the cause",
			ctx:  ctx,
			lookup: func(context.Context, string) (string, error) {
				return "", errors.New("nats: timeout")
			},
			in: addressRequest{Hostname: "_all", Body: address},
			want: "Body.addresses: the controller could not count the hosts of the target: " +
				"try again (rule one_host)",
			spans:  []string{"validate.one_host _all"},
			status: codes.Error,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			previous := otel.GetTracerProvider()
			defer otel.SetTracerProvider(previous)
			recorder := tracetest.NewSpanRecorder()
			otel.SetTracerProvider(
				sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			validation.RegisterOneHostValidator(tc.lookup)

			// A span is only under the span of a request.
			ctx, request := otel.Tracer("test").Start(tc.ctx, "request")
			defer request.End()
			got, ok := validation.Struct(ctx, tc.in)

			s.Equal(tc.want == "", ok)
			s.Equal(tc.want, got)
			var spans []string
			for _, sp := range recorder.Ended() {
				s.Equal(tc.status, sp.Status().Code)
				for _, a := range sp.Attributes() {
					spans = append(spans, sp.Name()+" "+a.Value.AsString())
				}
			}
			s.Equal(tc.spans, spans)
		})
	}
}

func TestOneHostPublicTestSuite(t *testing.T) {
	suite.Run(t, new(OneHostPublicTestSuite))
}

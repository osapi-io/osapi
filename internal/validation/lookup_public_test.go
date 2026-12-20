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

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/validation"
)

type LookupPublicTestSuite struct {
	suite.Suite
}

func TestLookupPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LookupPublicTestSuite))
}

func (s *LookupPublicTestSuite) TearDownSubTest() {
	validation.RegisterHostnameValidator(nil)
	validation.RegisterLookup(validation.RuleInstallObject, nil)
}

// lookupBody and lookupRequest have the shape of a generated request with two
// rules that the controller looks up.
type lookupBody struct {
	Name   string `json:"name"   validate:"omitempty,free_hostname"`
	Object string `json:"object" validate:"omitempty,install_object"`
}

type lookupRequest struct {
	Hostname string     `json:"hostname" validate:"required"`
	Body     lookupBody `                validate:"required" in:"body"`
}

func (s *LookupPublicTestSuite) TestRegisterLookup() {
	errBoom := errors.New("nats: timeout")
	// refuse is a lookup that refuses each object, and unread one that fails.
	refuse := func(_ context.Context, target string, fl validator.FieldLevel) (string, error) {
		return fl.Field().String() + " is not for " + target, nil
	}
	unread := func(context.Context, string, validator.FieldLevel) (string, error) {
		return "", errBoom
	}
	tests := []struct {
		name   string
		lookup validation.Lookup
		// held is whether the hostname of the request is refused too.
		held bool
		want string
		// unread is whether the request can pass later.
		unread bool
		spans  []string
		status codes.Code
	}{
		{name: "when no lookup is set, the rule passes and opens no span"},
		{
			name: "when the lookup refuses nothing, the rule passes in a span",
			lookup: func(context.Context, string, validator.FieldLevel) (string, error) {
				return "", nil
			},
			spans: []string{"validate.install_object m-1"},
		},
		{
			name:   "when the lookup refuses the value, the error is on the field with the reason",
			lookup: refuse,
			want:   "Body.object: osapi-1.1.0 is not for m-1 (rule install_object)",
			spans:  []string{"validate.install_object m-1"},
		},
		{
			name:   "when two lookups refuse the request, each field has its own reason",
			lookup: refuse,
			held:   true,
			want: "Body.name: web-01 is held (rule free_hostname); " +
				"Body.object: osapi-1.1.0 is not for m-1 (rule install_object)",
			spans: []string{"validate.hostname m-1", "validate.install_object m-1"},
		},
		{
			name:   "when the lookup fails, the value is refused without the cause",
			lookup: unread,
			want: "Body.object: the controller could not read the object, or the agents of the " +
				"target: try again (rule install_object)",
			unread: true,
			spans:  []string{"validate.install_object m-1"},
			status: codes.Error,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			previous := otel.GetTracerProvider()
			defer otel.SetTracerProvider(previous)
			recorder := tracetest.NewSpanRecorder()
			otel.SetTracerProvider(
				sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
			)
			validation.RegisterLookup(validation.RuleInstallObject, tc.lookup)
			if tc.held {
				validation.RegisterHostnameValidator(
					func(_ context.Context, _ string, name string) (string, error) {
						return name + " is held", nil
					})
			}
			in := lookupRequest{Hostname: "m-1", Body: lookupBody{
				Name: "web-01", Object: "osapi-1.1.0",
			}}

			ctx, request := otel.Tracer("test").Start(context.Background(), "request")
			got, ok := validation.Struct(ctx, in)
			ended := recorder.Ended()
			spans := make([]string, 0, len(ended))
			for _, sp := range ended {
				spans = append(spans, sp.Name()+" "+sp.Attributes()[0].Value.AsString())
				s.Equal(tc.status, sp.Status().Code)
			}
			request.End()

			s.Equal(tc.want, got)
			s.Equal(tc.want == "", ok)
			s.ElementsMatch(tc.spans, spans)

			err := validation.Check(context.Background(), in)
			s.Equal(tc.unread, errors.Is(err, validation.ErrUnread))
			if tc.want == "" {
				s.NoError(err)
			} else {
				s.ErrorContains(err, tc.want)
			}
		})
	}
}

func (s *LookupPublicTestSuite) TestWithRefusals() {
	refuse := func(_ context.Context, target string, fl validator.FieldLevel) (string, error) {
		return fl.Field().String() + " is not for " + target, nil
	}
	tests := []struct {
		name string
		// refusals is whether the check has a place for the reasons.
		refusals     bool
		validateFunc func(hint string)
	}{
		{
			name:     "with a place for the reasons, the hint of a rule is the reason of its lookup",
			refusals: true,
			validateFunc: func(hint string) {
				s.Equal("osapi-1.1.0 is not for m-1", hint)
			},
		},
		{
			name: "with no place, a rule of a lookup has no hint",
			validateFunc: func(hint string) {
				s.Empty(hint)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			validation.RegisterLookup(validation.RuleInstallObject, refuse)
			ctx := context.Background()
			if tc.refusals {
				ctx = validation.WithRefusals(ctx)
			}
			in := lookupRequest{Hostname: "m-1", Body: lookupBody{Object: "osapi-1.1.0"}}

			err := validation.Instance().StructCtx(ctx, in)

			var errs validator.ValidationErrors
			s.Require().ErrorAs(err, &errs)
			tc.validateFunc(validation.Hint(ctx, errs[0]))
		})
	}
}

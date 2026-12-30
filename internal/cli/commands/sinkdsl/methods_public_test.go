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

package sinkdsl_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/sinkdsl"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/guide"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

// relay is the config block of the types of the tests.
type relay struct {
	URL     string `mapstructure:"url"     validate:"required,http_url" doc:"The URL of the relay."`
	Token   string `mapstructure:"token"   validate:"required_with=URL" doc:"The reference of the token."`
	Verbose bool   `mapstructure:"verbose"                              doc:"Send each field."`
}

// open is the open of the types of the tests, which sends nothing.
func open(relay, sink.Env) (sink.Sender, error) {
	return sink.Sender{Send: func(context.Context, []sink.Entry) error { return nil }}, nil
}

// types are a built-in type and the type of an extension.
var types = []sink.Type{
	sink.Define("relay", "Posts each batch to the relay.", nil, open),
	sink.Define("acme.relay", "Posts each batch to the relay of Acme.", nil, open),
}

// deps are the deps of the commands, with problems for each type.
func deps(
	problems []sink.Problem,
) sinkdsl.Deps {
	return sinkdsl.Deps{
		Types: func() []sink.Type { return types },
		Keys:  config.SinkTypeKeys,
		Validate: func(t sink.Type) []sink.Problem {
			var out []sink.Problem
			for _, p := range problems {
				if p.Type == t.Name {
					out = append(out, p)
				}
			}

			return out
		},
		Spec: func() guide.Spec { return sink.Spec },
	}
}

// pkg is the package of the tests, which registers the type of an
// extension.
const pkg = "github.com/osapi-io/osapi/internal/cli/commands/sinkdsl_test"

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name string
		// extension registers the type of an extension, whose source the
		// list reads.
		extension    bool
		validateFunc func(sinkdsl.ListOutput, error)
	}{
		{
			name: "when the binary has types, each is an item with what it does",
			validateFunc: func(got sinkdsl.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]sinkdsl.Summary{
					{Name: "relay", Does: "Posts each batch to the relay."},
					{Name: "acme.relay", Does: "Posts each batch to the relay of Acme."},
				}, got.Items)
			},
		},
		{
			name:      "when a type is of an extension, its item has its vendor and module@version",
			extension: true,
			validateFunc: func(got sinkdsl.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]sinkdsl.Summary{
					{Name: "relay", Does: "Posts each batch to the relay."},
					{
						Name: "acme.relay", Does: "Posts each batch to the relay of Acme.",
						Source: "acme github.com/osapi-io/osapi@(devel)",
					},
				}, got.Items)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.extension {
				sink.RegisterBy(types[1], pkg)
				defer sink.Unregister(types[1].Name)
			}
			got, err := sinkdsl.List(context.Background(), deps(nil), sinkdsl.ListInput{})

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name string
		in   string
		// types replaces the types of the tests when it is set.
		types        []sink.Type
		validateFunc func(sinkdsl.GetOutput, error)
	}{
		{
			name: "when the type is there, it is each key of its config block",
			in:   "relay",
			validateFunc: func(got sinkdsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(sinkdsl.GetOutput{
					Name: "relay",
					Does: "Posts each batch to the relay.",
					Keys: []sinkdsl.Key{
						{
							Name: "url", Type: "string", Required: true,
							Validate: "required,http_url", Doc: "The URL of the relay.",
						},
						{
							Name: "token", Type: "string", Validate: "required_with=URL",
							Doc: "The reference of the token.",
						},
						{Name: "verbose", Type: "bool", Default: false, Doc: "Send each field."},
					},
				}, got)
			},
		},
		{
			name: "when the config of the type is not a struct, the type has no keys",
			in:   "acme.pointer",
			types: []sink.Type{{
				Name: "acme.pointer", Doc: "Posts each batch.", Config: reflect.TypeFor[*relay](),
			}},
			validateFunc: func(got sinkdsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(sinkdsl.GetOutput{
					Name: "acme.pointer", Does: "Posts each batch.", Keys: []sinkdsl.Key{},
				}, got)
			},
		},
		{
			name: "when no type has the name, it is not found",
			in:   "nosuch",
			validateFunc: func(_ sinkdsl.GetOutput, err error) {
				s.ErrorIs(err, sinkdsl.ErrNotFound)
				s.ErrorContains(err, "osapi dsl sink list")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := deps(nil)
			if tc.types != nil {
				d.Types = func() []sink.Type { return tc.types }
			}
			got, err := sinkdsl.Get(context.Background(), d, sinkdsl.GetInput{Name: tc.in})

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestSpec() {
	tests := []struct {
		name         string
		validateFunc func(sinkdsl.SpecOutput, error)
	}{
		{
			name: "when the spec is read, it is each section of the sink DSL, the last not yet",
			validateFunc: func(got sinkdsl.SpecOutput, err error) {
				s.Require().NoError(err)
				s.Equal(sink.Spec.Sections(), got.Kinds)
				s.Equal(guide.KindNotYet, got.Kinds[len(got.Kinds)-1].Kind)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := sinkdsl.Spec(context.Background(), deps(nil), sinkdsl.SpecInput{})

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestValidate() {
	tests := []struct {
		name         string
		deps         sinkdsl.Deps
		validateFunc func(sinkdsl.ValidateOutput, error)
	}{
		{
			name: "when each type keeps each rule, it is valid",
			deps: deps(nil),
			validateFunc: func(got sinkdsl.ValidateOutput, err error) {
				s.Require().NoError(err)
				s.Equal(
					sinkdsl.ValidateOutput{Types: 2, Valid: true, Problems: []sink.Problem{}},
					got,
				)
			},
		},
		{
			name: "when each built-in type of the binary is checked, it is valid",
			deps: sinkdsl.Deps{Types: sink.Types, Validate: sink.Validate},
			validateFunc: func(got sinkdsl.ValidateOutput, err error) {
				s.Require().NoError(err)
				s.Equal(
					sinkdsl.ValidateOutput{Types: 3, Valid: true, Problems: []sink.Problem{}},
					got,
				)
			},
		},
		{
			name: "when a type breaks a rule, it is each problem with the fix of its rule, and fails",
			deps: deps([]sink.Problem{{
				Type: "acme.relay", Rule: sink.RuleDoc, Message: "no doc", Fix: "Give it one.",
			}}),
			validateFunc: func(got sinkdsl.ValidateOutput, err error) {
				s.ErrorAs(err, &command.FailedError{})
				s.Equal(sinkdsl.ValidateOutput{
					Types: 2,
					Problems: []sink.Problem{
						{
							Type:    "acme.relay",
							Rule:    sink.RuleDoc,
							Message: "no doc",
							Fix:     "Give it one.",
						},
					},
					Fixes: map[string]any{sink.RuleDoc: "Give it one."},
				}, got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := sinkdsl.Validate(context.Background(), tc.deps, sinkdsl.ValidateInput{})

			tc.validateFunc(got, err)
		})
	}
}

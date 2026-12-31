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

package behavior_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/internal/validation/rule"
)

type RulePublicTestSuite struct {
	suite.Suite
}

type ruled struct {
	Code string `json:"code" validate:"rule_test_code"`
}

func (s *RulePublicTestSuite) TestValidator() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a rule declared before or after OnDeclare is passed on, and the spec carries its schema",
			validateFunc: func() {
				var seen []string
				behavior.Define("early", "x",
					behavior.Validator("rule_test_early", func(string) bool { return true },
						rule.Pattern("^a$"), "is wrong"),
				)

				rule.OnDeclare(func(c rule.Custom) { seen = append(seen, c.Tag) })
				s.Contains(seen, "rule_test_early")

				behavior.Define("late", "x",
					behavior.Validator("rule_test_code", func(v string) bool { return v == "ok" },
						rule.Pattern("^ok$"), "is not ok"),
				)
				s.Contains(seen, "rule_test_code")

				schema, err := behavior.SchemaFor(reflect.TypeFor[ruled]())
				s.Require().NoError(err)
				s.Equal(
					"^ok$",
					schema.Properties["code"].Pattern,
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// requested is an input with a rule that holds only a request.
type requested struct {
	Path string `json:"path" validate:"rule_test_request" doc:"test"`
}

func (s *RulePublicTestSuite) TestRequestValidator() {
	behavior.Define("request", "x",
		behavior.RequestValidator("rule_test_request", func(v string) bool { return v == "/ok" },
			rule.Pattern("^/"), "is not /ok"),
	)
	tests := []struct {
		name    string
		ctx     context.Context
		path    string
		wantMsg string
	}{
		{
			name: "when a request breaks the rule, it is refused", ctx: context.Background(),
			path: "/no", wantMsg: "is not /ok",
		},
		{
			name: "when a request holds the rule, it passes", ctx: context.Background(),
			path: "/ok",
		},
		{
			name: "when a call in the same process breaks the rule, it passes",
			ctx:  validation.InProcess(context.Background()), path: "/no",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			msg, ok := validation.Struct(tc.ctx, requested{Path: tc.path})
			if tc.wantMsg == "" {
				s.True(ok, msg)

				return
			}
			s.False(ok)
			s.Contains(msg, tc.wantMsg)
		})
	}
}

func TestRulePublicTestSuite(t *testing.T) {
	suite.Run(t, new(RulePublicTestSuite))
}

// RulePublicTestSuite drives the rules that the DSL audit added (osapi
// #973-#983) through ValidateBehavior, one input or output each.

type optionalKeyIn struct {
	Name string `json:"name" validate:"omitempty" doc:"test"`
}

type badInput struct {
	NoJSON   string `validate:"omitempty" doc:"test"`
	Hostname string `validate:"omitempty" doc:"test" json:"host"`
	Target   string `validate:"omitempty" doc:"test" json:"target"`
	Wait     bool   `validate:"omitempty" doc:"test" json:"no_wait"`
	NoWait   bool   `validate:"omitempty" doc:"test" json:"later"`
	NoDoc    string `validate:"omitempty"            json:"nodoc"`
	Def      string `validate:"omitempty" doc:"test" json:"def"     default:"x"`
	Arr      [2]int `validate:"omitempty" doc:"test" json:"arr"`
	Hidden   string `                                json:"-"`
	_        string
}

type badOutput struct {
	NoJSON string
	Arr    *[2]string        `json:"arr"`
	Seen   map[string][]bool `json:"seen"`
	Size   int               `json:"size" render:"furlongs"`
	_      string
}

type okOutput struct {
	Key string `json:"key" doc:"The key"`
}

func readOptionalKey(context.Context, testProvider, optionalKeyIn) (okOutput, error) {
	return okOutput{}, nil
}

func readBadInput(context.Context, testProvider, badInput) (okOutput, error) {
	return okOutput{}, nil
}

func readBadOutput(context.Context, testProvider, optionalKeyIn) (badOutput, error) {
	return badOutput{}, nil
}

// usageA and usageB are two types named Usage, as two behaviors could
// each declare: in one spec they would be one schema.
func usageA() any {
	type Usage struct {
		Total int `json:"total" doc:"test"`
	}
	type Out struct {
		Usage Usage                  `json:"usage" doc:"test"`
		Same  *[]map[string]okOutput `json:"same"  doc:"test"`
		Again okOutput               `json:"again" doc:"test"`
	}

	return Out{}
}

func usageB() any {
	type Usage struct {
		Free int `json:"free" doc:"test"`
	}
	type Out struct {
		Usage Usage `json:"usage" doc:"test"`
	}

	return Out{}
}

func (s *RulePublicTestSuite) TestSchemaNames() {
	define := func(name string, out any) *behavior.Behavior {
		b := behavior.Define(
			name,
			"x",
			behavior.Node,
			onLinux,
			behavior.Read("get", func(context.Context, testProvider, optionalKeyIn) (okOutput, error) {
				return okOutput{}, nil
			}).
				Describe("Get"),
		)
		b.Methods[0].Out = reflect.TypeOf(out)

		return b
	}
	tests := []struct {
		name string
		bs   []*behavior.Behavior
		want []behavior.Problem
	}{
		{
			name: "two types with one name in two behaviors are one schema",
			bs:   []*behavior.Behavior{define("memory", usageA()), define("swap", usageB())},
			want: []behavior.Problem{{
				Behavior: "swap",
				Method:   "get",
				Rule:     behavior.RuleSchema,
				Message:  "Usage is also a type of memory; in the spec the two are one schema",
			}},
		},
		{
			name: "the same type in two behaviors is one schema, which is right",
			bs:   []*behavior.Behavior{define("memory", usageA()), define("again", usageA())},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := behavior.ExportSchemaNameProblems(tc.bs)
			for i := range got {
				got[i].Fix = ""
			}
			s.Equal(tc.want, got)
		})
	}
}

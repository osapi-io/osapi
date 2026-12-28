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
package behaviorgen

import (
	"testing"

	"github.com/dave/jennifer/jen"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
)

type GroupTestSuite struct {
	suite.Suite
}

func (s *GroupTestSuite) TestRequestFields() {
	tests := []struct {
		name         string
		b            *behavior.Behavior
		validateFunc func(code string)
	}{
		{
			name: "when the behavior is of an extension, its target has the rule has_extension",
			b: behavior.Define("acme.size", "Of an extension", behavior.Node, behavior.API,
				behavior.Write("set", setSize).Describe("Set it")),
			validateFunc: func(code string) {
				s.Contains(code,
					`validate:"required,min=1,valid_target,has_extension=acme.size"`)
			},
		},
		{
			name: "when the behavior is a built-in, its target has no rule has_extension",
			b: behavior.Define("size", "A built-in", behavior.Node, behavior.API,
				behavior.Write("set", setSize).Describe("Set it")),
			validateFunc: func(code string) {
				s.Contains(code, `validate:"required,min=1,valid_target"`)
				s.NotContains(code, "has_extension")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fields := requestFields(tc.b, tc.b.Method("set"), jen.NewFile("gen"))

			tc.validateFunc(source(jen.Type().Id("Request").Struct(fields...)))
		})
	}
}

func TestGroupTestSuite(t *testing.T) {
	suite.Run(t, new(GroupTestSuite))
}

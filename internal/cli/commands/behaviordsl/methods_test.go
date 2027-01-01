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

package behaviordsl

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
)

type MethodsTestSuite struct {
	suite.Suite
}

func (s *MethodsTestSuite) TestConstraints() {
	one, two := 1, 2
	low, high := 0.5, 9.0
	zero, big := 0.0, 4294967295.0
	tests := []struct {
		name         string
		in           *behavior.Schema
		validateFunc func(string)
	}{
		{
			name: "when the schema has each rule, each is in the cell",
			in: &behavior.Schema{
				Pattern: "^a$", Format: "ipv4", Enum: []string{"a", "b"},
				MinLength: &one, MaxLength: &two, Minimum: &low, Maximum: &high,
			},
			validateFunc: func(got string) {
				s.Equal(
					"pattern ^a$, format ipv4, one of a b, min length 1, max length 2, min 0.5, max 9",
					got,
				)
			},
		},
		{
			name: "when a bound is large, it has no exponent",
			in:   &behavior.Schema{Minimum: &zero, Maximum: &big},
			validateFunc: func(got string) {
				s.Equal("min 0, max 4294967295", got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(constraints(tc.in))
		})
	}
}

func (s *MethodsTestSuite) TestPairs() {
	tests := []struct {
		name         string
		in           any
		validateFunc func(string, error)
	}{
		{
			name: "when the value is an object, it is its fields",
			in:   map[string]any{"key": "a", "value": 1},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("key=a, value=1", got)
			},
		},
		{
			name: "when the value is a list, each element is in brackets",
			in:   []map[string]string{{"key": "a"}, {"key": "b"}},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("[key=a] [key=b]", got)
			},
		},
		{
			name: "when the object has no field, it is none",
			in:   struct{}{},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("(none)", got)
			},
		},
		{
			name: "when the value is not an object, it is its JSON",
			in:   "text",
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal(`"text"`, got)
			},
		},
		{
			name: "when a number is large, it has no exponent",
			in:   map[string]any{"rss": 20971520},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("rss=20971520", got)
			},
		},
		{
			name: "when a large number is in a nested object, it has no exponent",
			in:   map[string]any{"memory": map[string]any{"free": 2147483648}},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("memory=map[free:2147483648]", got)
			},
		},
		{
			name: "when a large number is in a list, it has no exponent",
			in:   []map[string]int{{"rss": 20971520}},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("[rss=20971520]", got)
			},
		},
		{
			name: "when the value does not encode, it is the error",
			in:   func() {},
			validateFunc: func(_ string, err error) {
				s.ErrorContains(err, "unsupported type")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(pairs(tc.in))
		})
	}
}

func TestMethodsTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsTestSuite))
}

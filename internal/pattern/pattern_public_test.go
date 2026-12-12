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

package pattern_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pattern"
)

type PatternPublicTestSuite struct {
	suite.Suite
}

func TestPatternPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(PatternPublicTestSuite))
}

func (s *PatternPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		expr         string
		validateFunc func(*pattern.Pattern)
	}{
		{
			name: "when the expression is good it compiles and matches",
			expr: `^a+$`,
			validateFunc: func(p *pattern.Pattern) {
				s.True(p.MatchString("aaa"))
			},
		},
		{
			name: "when the expression is bad the pattern matches nothing",
			expr: `(`,
			validateFunc: func(p *pattern.Pattern) {
				s.False(p.MatchString("("))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(pattern.New(tt.expr))
		})
	}
}

func (s *PatternPublicTestSuite) TestErrors() {
	tests := []struct {
		name         string
		expr         string
		validateFunc func(error)
	}{
		{
			name: "when an expression is bad it is reported with its text",
			expr: `[z-a]`,
			validateFunc: func(err error) {
				s.ErrorContains(err, `pattern "[z-a]"`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			pattern.New(tt.expr)
			tt.validateFunc(pattern.Errors())
		})
	}
}

func (s *PatternPublicTestSuite) TestString() {
	tests := []struct {
		name string
		expr string
	}{
		{name: "when the expression is good it is the expression", expr: `^a+$`},
		{name: "when the expression is bad it is the expression", expr: `(`},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.expr, pattern.New(tt.expr).String())
		})
	}
}

func (s *PatternPublicTestSuite) TestMatchString() {
	tests := []struct {
		name string
		expr string
		in   string
		want bool
	}{
		{name: "when the text has a match", expr: `b`, in: "abc", want: true},
		{name: "when the text has no match", expr: `z`, in: "abc"},
		{name: "when the expression is bad it matches nothing", expr: `(`, in: "("},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, pattern.New(tt.expr).MatchString(tt.in))
		})
	}
}

func (s *PatternPublicTestSuite) TestFindStringSubmatch() {
	tests := []struct {
		name string
		expr string
		in   string
		want []string
	}{
		{name: "when the text has a match", expr: `a(\d)`, in: "xa7", want: []string{"a7", "7"}},
		{name: "when the text has no match", expr: `a(\d)`, in: "xyz"},
		{name: "when the expression is bad it matches nothing", expr: `(`, in: "("},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, pattern.New(tt.expr).FindStringSubmatch(tt.in))
		})
	}
}

func (s *PatternPublicTestSuite) TestFindStringSubmatchIndex() {
	tests := []struct {
		name string
		expr string
		in   string
		want []int
	}{
		{name: "when the text has a match", expr: `a(\d)`, in: "xa7", want: []int{1, 3, 2, 3}},
		{name: "when the text has no match", expr: `a(\d)`, in: "xyz"},
		{name: "when the expression is bad it matches nothing", expr: `(`, in: "("},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, pattern.New(tt.expr).FindStringSubmatchIndex(tt.in))
		})
	}
}

func (s *PatternPublicTestSuite) TestFindAllStringSubmatchIndex() {
	tests := []struct {
		name string
		expr string
		in   string
		want [][]int
	}{
		{
			name: "when the text has two matches",
			expr: `a(\d)`,
			in:   "a1a2",
			want: [][]int{{0, 2, 1, 2}, {2, 4, 3, 4}},
		},
		{name: "when the text has no match", expr: `a(\d)`, in: "xyz"},
		{name: "when the expression is bad it matches nothing", expr: `(`, in: "("},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, pattern.New(tt.expr).FindAllStringSubmatchIndex(tt.in, -1))
		})
	}
}

func (s *PatternPublicTestSuite) TestFindSubmatch() {
	tests := []struct {
		name string
		expr string
		in   string
		want [][]byte
	}{
		{
			name: "when the text has a match",
			expr: `a(\d)`,
			in:   "xa7",
			want: [][]byte{[]byte("a7"), []byte("7")},
		},
		{name: "when the text has no match", expr: `a(\d)`, in: "xyz"},
		{name: "when the expression is bad it matches nothing", expr: `(`, in: "("},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, pattern.New(tt.expr).FindSubmatch([]byte(tt.in)))
		})
	}
}

func (s *PatternPublicTestSuite) TestReplaceAllString() {
	tests := []struct {
		name string
		expr string
		in   string
		want string
	}{
		{
			name: "when the text has matches they are replaced",
			expr: `a(\d)`,
			in:   "a1-a2",
			want: "<1>-<2>",
		},
		{name: "when the text has no match it does not change", expr: `z`, in: "abc", want: "abc"},
		{
			name: "when the expression is bad the text does not change",
			expr: `(`,
			in:   "(",
			want: "(",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, pattern.New(tt.expr).ReplaceAllString(tt.in, "<$1>"))
		})
	}
}

func (s *PatternPublicTestSuite) TestReplaceAllStringFunc() {
	tests := []struct {
		name string
		expr string
		in   string
		want string
	}{
		{
			name: "when the text has matches they are replaced",
			expr: `[a-c]`,
			in:   "abx",
			want: "ABx",
		},
		{name: "when the text has no match it does not change", expr: `z`, in: "abc", want: "abc"},
		{
			name: "when the expression is bad the text does not change",
			expr: `(`,
			in:   "(",
			want: "(",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, pattern.New(tt.expr).ReplaceAllStringFunc(tt.in, strings.ToUpper))
		})
	}
}

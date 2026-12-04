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
package exec_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/exec"
)

type OutputPublicTestSuite struct {
	suite.Suite
}

func TestOutputPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(OutputPublicTestSuite))
}

func (s *OutputPublicTestSuite) TestWrite() {
	tests := []struct {
		name         string
		max          int
		writes       []string
		validateFunc func(ns []int, errs []error, got string)
	}{
		{
			name:   "when each write fits keeps all of the output",
			max:    10,
			writes: []string{"abc", "defg"},
			validateFunc: func(ns []int, errs []error, got string) {
				s.Equal([]int{3, 4}, ns)
				s.Equal([]error{nil, nil}, errs)
				s.Equal("abcdefg", got)
			},
		},
		{
			name:   "when a write fills the output exactly keeps all of it",
			max:    6,
			writes: []string{"abc", "def"},
			validateFunc: func(ns []int, errs []error, got string) {
				s.Equal([]int{3, 3}, ns)
				s.Equal([]error{nil, nil}, errs)
				s.Equal("abcdef", got)
			},
		},
		{
			name:   "when a write crosses the limit keeps the part that fits and counts the rest",
			max:    5,
			writes: []string{"abc", "defgh"},
			validateFunc: func(ns []int, errs []error, got string) {
				s.Equal([]int{3, 5}, ns)
				s.Equal([]error{nil, nil}, errs)
				s.Equal("abcde\n[3 more bytes of output not kept]\n", got)
			},
		},
		{
			name:   "when the output is full counts each later write",
			max:    3,
			writes: []string{"abc", "de", "fgh"},
			validateFunc: func(ns []int, errs []error, got string) {
				s.Equal([]int{3, 2, 3}, ns)
				s.Equal([]error{nil, nil, nil}, errs)
				s.Equal("abc\n[5 more bytes of output not kept]\n", got)
			},
		},
		{
			name:   "when the limit is zero keeps nothing and counts each byte",
			max:    0,
			writes: []string{"abcd"},
			validateFunc: func(ns []int, errs []error, got string) {
				s.Equal([]int{4}, ns)
				s.Equal([]error{nil}, errs)
				s.Equal("\n[4 more bytes of output not kept]\n", got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			o := exec.NewOutput(tc.max)

			ns := make([]int, 0, len(tc.writes))
			errs := make([]error, 0, len(tc.writes))
			for _, w := range tc.writes {
				n, err := o.Write([]byte(w))
				ns = append(ns, n)
				errs = append(errs, err)
			}

			tc.validateFunc(ns, errs, o.String())
		})
	}
}

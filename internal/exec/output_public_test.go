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
		validateFunc func(n []int, err []error, got string)
	}{
		{
			name:   "when the write fits keeps all of it",
			max:    8,
			writes: []string{"abcd"},
			validateFunc: func(n []int, err []error, got string) {
				s.Equal([]int{4}, n)
				s.Equal([]error{nil}, err)
				s.Equal("abcd", got)
			},
		},
		{
			name:   "when the write is exactly the room keeps all of it",
			max:    4,
			writes: []string{"abcd"},
			validateFunc: func(n []int, err []error, got string) {
				s.Equal([]int{4}, n)
				s.Equal("abcd", got)
			},
		},
		{
			name:   "when one write crosses the limit keeps what fits and counts the rest",
			max:    4,
			writes: []string{"abcdefg"},
			validateFunc: func(n []int, err []error, got string) {
				s.Equal([]int{7}, n)
				s.Equal([]error{nil}, err)
				s.Equal("abcd\n[3 more bytes of output not kept]\n", got)
			},
		},
		{
			name:   "when a later write crosses the limit keeps what fits and counts the rest",
			max:    6,
			writes: []string{"abcd", "efgh"},
			validateFunc: func(n []int, err []error, got string) {
				s.Equal([]int{4, 4}, n)
				s.Equal([]error{nil, nil}, err)
				s.Equal("abcdef\n[2 more bytes of output not kept]\n", got)
			},
		},
		{
			name:   "when the limit is reached counts the whole write",
			max:    4,
			writes: []string{"abcd", "efg", "hi"},
			validateFunc: func(n []int, err []error, got string) {
				s.Equal([]int{4, 3, 2}, n)
				s.Equal([]error{nil, nil, nil}, err)
				s.Equal("abcd\n[5 more bytes of output not kept]\n", got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			o := exec.NewOutput(tt.max)
			var ns []int
			var errs []error
			for _, w := range tt.writes {
				n, err := o.Write([]byte(w))
				ns = append(ns, n)
				errs = append(errs, err)
			}

			tt.validateFunc(ns, errs, o.String())
		})
	}
}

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

package main

import (
	"io"
	"testing"

	"github.com/stretchr/testify/suite"
)

type MainTestSuite struct {
	suite.Suite
}

func (s *MainTestSuite) TestMain() {
	tests := []struct {
		name         string
		validateFunc func(code int)
	}{
		{
			// The test runs in this directory, which has no hidden default.
			name: "when the tree has no hidden default, it exits 0",
			validateFunc: func(code int) {
				s.Equal(0, code)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := -1
			oldExit, oldOut := exit, out
			exit = func(code int) { got = code }
			out = io.Discard
			s.T().Cleanup(func() { exit, out = oldExit, oldOut })

			main()

			tc.validateFunc(got)
		})
	}
}

func TestMainTestSuite(t *testing.T) { suite.Run(t, new(MainTestSuite)) }

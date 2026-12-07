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

package memory_test

import (
	"errors"
	"testing"

	gohai "github.com/osapi-io/gohai/pkg/gohai/collectors/memory"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/memory"
)

type GohaiPublicTestSuite struct {
	suite.Suite
}

func (s *GohaiPublicTestSuite) TestUsage() {
	tests := []struct {
		name         string
		got          any
		err          error
		validateFunc func(got memory.Usage, err error)
	}{
		{
			name: "when the collector gives a memory fact",
			got:  &gohai.Info{Total: 8, Free: 3, Used: 5},
			validateFunc: func(got memory.Usage, err error) {
				s.Require().NoError(err)
				s.Equal(memory.Usage{Total: 8, Free: 3, Used: 5}, got)
			},
		},
		{
			name: "when the collector fails",
			err:  errors.New("denied"),
			validateFunc: func(got memory.Usage, err error) {
				s.EqualError(err, "read memory: denied")
				s.Zero(got)
			},
		},
		{
			name: "when the result is not a memory fact",
			got:  "memory",
			validateFunc: func(got memory.Usage, err error) {
				s.EqualError(err, "read memory: the result is string, not a memory fact")
				s.Zero(got)
			},
		},
		{
			name: "when the collector gives no fact and no error",
			validateFunc: func(got memory.Usage, err error) {
				s.EqualError(err, "read memory: the result is <nil>, not a memory fact")
				s.Zero(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(memory.ExportUsage(tc.got, tc.err))
		})
	}
}

func TestGohaiPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(GohaiPublicTestSuite))
}

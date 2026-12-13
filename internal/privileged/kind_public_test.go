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

package privileged_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/privileged"
)

type KindPublicTestSuite struct {
	suite.Suite
}

func TestKindPublicTestSuite(t *testing.T) {
	suite.Run(t, new(KindPublicTestSuite))
}

func (s *KindPublicTestSuite) TestStepFailed() {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{
			name: "when the step refuses its input, it exits 3",
			err:  fmt.Errorf("x: %w", behavior.ErrInvalid),
			want: 3,
		},
		{
			name: "when the step finds no item, it exits 4",
			err:  fmt.Errorf("x: %w", behavior.ErrNotFound),
			want: 4,
		},
		{
			name: "when the item is not osapi's, it exits 5",
			err:  fmt.Errorf("x: %w", behavior.ErrNotManaged),
			want: 5,
		},
		{
			name: "when a program is not there, it exits 6",
			err:  fmt.Errorf("x: %w", behavior.ErrNotInstalled),
			want: 6,
		},
		{
			name: "when the platform has no such step, it exits 7",
			err:  fmt.Errorf("x: %w", behavior.ErrUnsupported),
			want: 7,
		},
		{name: "when the error has no kind, it exits 1", err: errors.New("disk full"), want: 1},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := privileged.StepFailed(tc.err)
			var coded interface{ StepExitCode() int }
			s.Require().ErrorAs(err, &coded)
			s.Equal(tc.want, coded.StepExitCode())
			s.Equal("the step failed: its standard error says why", err.Error())
		})
	}
}

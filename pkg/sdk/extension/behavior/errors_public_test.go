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
	"errors"
	"fmt"
	"testing"

	"github.com/osapi-io/gohai/pkg/gohai/collector"
	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type ErrorsPublicTestSuite struct {
	suite.Suite
}

func (s *ErrorsPublicTestSuite) TestErrors() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a delete finds nothing, it changes nothing",
			validateFunc: func() {
				s.NoError(behavior.IgnoreNotFound(fmt.Errorf("user a: %w", behavior.ErrNotFound)))
				s.ErrorIs(behavior.IgnoreNotFound(behavior.ErrInvalid), behavior.ErrInvalid)
			},
		},
		{
			name: "when a read is in part, Split gives its warnings",
			validateFunc: func() {
				warnings, err := behavior.Split(behavior.Partial(
					errors.Join(errors.New("no swap"), errors.New("no zfs"))))
				s.NoError(err)
				s.Equal([]string{"no swap", "no zfs"}, warnings)
				s.Equal([]string{"no swap"}, behavior.Warnings(errors.New("no swap")))
			},
		},
		{
			name: "when a collector needs root, the warning is that of the agent",
			validateFunc: func() {
				p := collector.Privilege{Needs: "/etc/shadow", Without: "the locked state"}
				s.Equal(internalbehavior.PrivilegeWarning(p), behavior.PrivilegeWarning(p))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestErrorsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ErrorsPublicTestSuite))
}

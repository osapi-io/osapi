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

package cmd

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/sdk"
)

// CommandsTestSuite checks the deps that this binary gives its commands.
type CommandsTestSuite struct {
	suite.Suite
}

func TestCommandsTestSuite(t *testing.T) {
	suite.Run(t, new(CommandsTestSuite))
}

// TestSDKDeps runs osapi sdk validate on the SDK of this binary, so CI fails
// on each problem that a rule of the SDK finds.
func (s *CommandsTestSuite) TestSDKDeps() {
	tests := []struct {
		name         string
		validateFunc func(sdk.ValidateOutput, error)
	}{
		{
			name: "when it is the SDK of this binary, osapi sdk validate finds no problem",
			validateFunc: func(got sdk.ValidateOutput, err error) {
				s.Empty(got.Problems)
				s.True(got.Valid)
				s.NoError(err)
				s.NotZero(got.Packages)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(sdk.Validate(context.Background(), sdkDeps(), sdk.ValidateInput{}))
		})
	}
}

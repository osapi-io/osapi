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

package xbuildcmd_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/xbuildcmd"
	"github.com/osapi-io/osapi/internal/validation"
)

type RulesPublicTestSuite struct {
	suite.Suite
}

// TestRules runs inputs through the rule of --with, which the package
// declares.
func (s *RulesPublicTestSuite) TestRules() {
	tests := []struct {
		name         string
		with         string
		validateFunc func(msg string, ok bool)
	}{
		{
			name: "when the --with is a package at a version, it passes",
			with: "github.com/acme/gohai-raid@v1.2.0",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name: "when the --with is a package in a directory, it passes",
			with: "github.com/acme/gohai-raid=../gohai-raid",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name: "when the --with is a flag of the go command, it is refused",
			with: "-x",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"-x" is not <package>, <package>@<version> or <package>=<dir>`)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Struct(context.Background(), xbuildcmd.Input{
				With: []string{tt.with}, Output: "osapi",
			}))
		})
	}
}

func TestRulesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RulesPublicTestSuite))
}

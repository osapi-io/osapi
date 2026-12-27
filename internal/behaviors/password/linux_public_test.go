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
// Package password is the password behavior: the password of a user, under
package password_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/password"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type LinuxPublicTestSuite struct {
	suite.Suite
}

// TestNewLinux: the provider requires user, so on a host where user has no
// provider it declines, and the method reports skipped.
func (s *LinuxPublicTestSuite) TestNewLinux() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "with no store of the hash, the provider is unsupported",
			validateFunc: func() {
				_, err := internalbehavior.Lookup(password.Behavior.Name()).
					Provider(internalbehavior.PlatformLinux, behavior.Host{})

				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}

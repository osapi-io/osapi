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

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/password"
)

type LinuxPublicTestSuite struct {
	suite.Suite
}

// TestNewLinux: the provider requires user, so on a host where user has no
// provider it declines, and the method reports skipped.
func (s *LinuxPublicTestSuite) TestNewLinux() {
	_, err := password.Behavior.Provider(behavior.PlatformLinux, host.Host{})

	s.ErrorIs(err, behavior.ErrUnsupported)
}

func (s *LinuxPublicTestSuite) TestCheckHash() {
	tests := []struct {
		name    string
		hash    string
		wantErr bool
	}{
		{name: "when the hash is a crypt hash", hash: "$6$salt$hash"},
		{name: "when the hash is plain text", hash: "plain", wantErr: true},
		{name: "when the hash has a colon", hash: "$6$a:b", wantErr: true},
		{name: "when the hash has a line break", hash: "$6$a\nb", wantErr: true},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := password.CheckHash(tc.hash)

			if tc.wantErr {
				s.ErrorContains(err, "not a crypt hash")

				return
			}
			s.NoError(err)
		})
	}
}

func TestLinuxPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LinuxPublicTestSuite))
}

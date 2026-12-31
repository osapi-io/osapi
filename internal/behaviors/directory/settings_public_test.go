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

package directory_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/validation"
)

type SettingsPublicTestSuite struct {
	suite.Suite
}

func TestSettingsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SettingsPublicTestSuite))
}

func (s *SettingsPublicTestSuite) TearDownSubTest() {
	behavior.Lookup("directory").SetSettings(nil)
}

// TestAllowlist: a request writes only a path of the write allowlist of the
// config, and the install, in the same process, writes each path.
func (s *SettingsPublicTestSuite) TestAllowlist() {
	tests := []struct {
		name     string
		settings *directory.Settings
		ctx      context.Context
		path     string
		wantErr  bool
	}{
		{
			name: "when the path is in a tree of the default, it passes",
			ctx:  context.Background(), path: "/srv/app/conf.d",
		},
		{
			name: "when the path is outside the default, the error names the rule",
			ctx:  context.Background(), path: "/usr/bin/x", wantErr: true,
		},
		{
			name:     "when the config makes the list shorter, it refuses a path of the default",
			settings: &directory.Settings{Writes: []string{"/opt/**"}},
			ctx:      context.Background(), path: "/srv/app/conf.d", wantErr: true,
		},
		{
			name: "when the install writes in the same process, a path outside passes",
			ctx:  validation.InProcess(context.Background()), path: "/usr/bin/x",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Lookup("directory")
			s.Require().NotNil(b)
			if tc.settings != nil {
				b.SetSettings(*tc.settings)
			}
			msg, ok := validation.Struct(tc.ctx, directory.UpdateInput{Path: tc.path, Mode: "0755"})
			if !tc.wantErr {
				s.True(ok)

				return
			}
			s.False(ok)
			s.Contains(msg, "directory_writes")
			s.Contains(msg, "behaviors.directory.writes, the write allowlist of directory")
		})
	}
}

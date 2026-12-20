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

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
)

// LinuxPublicTestSuite tests the provider on a host with no root broker,
// such as one that osapi install sets up: it runs the steps in its own
// process.
type LinuxPublicTestSuite struct {
	suite.Suite
}

func (s *LinuxPublicTestSuite) TestInProcess() {
	tests := []struct {
		name      string
		made      bool
		run       func(ctx context.Context, p directory.Provider) (bool, error)
		wantEntry directory.Entry
		wantErr   error
	}{
		{
			name: "when the mode has a setuid bit, update refuses it before it makes the directory",
			run: func(ctx context.Context, p directory.Provider) (bool, error) {
				return p.Set(ctx, directory.Dir{Path: dir, Mode: 0o4755})
			},
			wantErr: directory.ErrSpecialMode,
		},
		{
			name: "when the path is in a tree of the system, delete refuses it",
			run: func(ctx context.Context, p directory.Provider) (bool, error) {
				return p.Remove(ctx, "/etc/netplan", true)
			},
			wantErr: directory.ErrSystem,
		},
		{
			name: "when the host has no broker, update makes the directory in this process",
			run: func(ctx context.Context, p directory.Provider) (bool, error) {
				return p.Set(ctx, directory.Dir{Path: dir, Mode: 0o2770, Group: "app"})
			},
			wantEntry: directory.Entry{
				Path: dir, Exists: true, Mode: "2770", Owner: "root", Group: "app",
			},
		},
		{
			name: "when the host has no broker, delete removes the directory in this process",
			made: true,
			run: func(ctx context.Context, p directory.Provider) (bool, error) {
				return p.Remove(ctx, dir, false)
			},
			wantEntry: directory.Entry{Path: dir},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctx := context.Background()
			vfs := memfs.New()
			s.Require().NoError(vfs.MkdirAll("/etc", 0o755))
			s.Require().NoError(vfs.WriteFile("/etc/passwd", []byte(passwd), 0o644))
			s.Require().NoError(vfs.WriteFile("/etc/group", []byte(group), 0o644))
			if tc.made {
				s.Require().NoError(vfs.MkdirAll(dir, 0o755))
			}
			p, err := host.Build(directory.Behavior, host.Host{
				Platform: behavior.PlatformDebian,
				Hostname: func() string { return "web-01" },
				FS:       vfs,
			})
			s.Require().NoError(err)
			prov := p.(directory.Provider)

			changed, err := tc.run(ctx, prov)

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)
				s.False(changed)

				return
			}
			s.Require().NoError(err)
			s.True(changed)
			got, err := prov.Get(ctx, dir)
			s.Require().NoError(err)
			s.Equal(tc.wantEntry, got)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}

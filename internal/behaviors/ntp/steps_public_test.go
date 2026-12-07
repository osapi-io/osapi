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

package ntp_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/ntp"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

// fsWith is a memory filesystem with the chrony config, when content is not
// empty.
func fsWith(
	content string,
) avfs.VFS {
	vfs := memfs.New()
	_ = vfs.MkdirAll("/etc", 0o755)
	if content != "" {
		_ = vfs.WriteFile(ntp.ChronyConf, []byte(content), 0o644)
	}

	return vfs
}

func (s *StepsPublicTestSuite) TestConfdirStep() {
	tests := []struct {
		name        string
		fs          func() avfs.VFS
		wantChanged bool
		wantContent string
		wantErr     string
	}{
		{
			name:        "when the config has no line break at its end, the line goes on a new line",
			fs:          func() avfs.VFS { return fsWith("pool x iburst") },
			wantChanged: true,
			wantContent: "pool x iburst\n" + ntp.ConfdirLines,
		},
		{
			name:        "when the config reads the directory already, it does not change",
			fs:          func() avfs.VFS { return fsWith("confdir /etc/chrony.d\n") },
			wantContent: "confdir /etc/chrony.d\n",
		},
		{
			name:    "when the host has no config",
			fs:      func() avfs.VFS { return fsWith("") },
			wantErr: "read /etc/chrony.conf",
		},
		{
			name: "when the config cannot be written",
			fs: func() avfs.VFS {
				vfs := failfs.New(fsWith("pool x\n"))
				_ = vfs.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
					if fn == avfs.FnFileChown {
						return fmt.Errorf("injected %v error", fn)
					}

					return nil
				})

				return vfs
			},
			wantErr: "write /etc/chrony.conf",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := tt.fs()
			out, err := ntp.ConfdirStep(context.Background(), host.Host{FS: vfs}, struct{}{})
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantChanged, out.Changed)
			data, err := vfs.ReadFile(ntp.ChronyConf)
			s.Require().NoError(err)
			s.Equal(tt.wantContent, string(data))
		})
	}
}

func (s *StepsPublicTestSuite) TestConfdir() {
	tests := []struct {
		name        string
		fs          func() avfs.VFS
		wantChanged bool
		wantContent string
	}{
		{
			// A host with no root broker, such as the host of osapi
			// install, which runs as root, adds the line in the process.
			name:        "when the host has no root broker, it adds the line in the process",
			fs:          func() avfs.VFS { return fsWith("pool x\n") },
			wantChanged: true,
			wantContent: "pool x\n" + ntp.ConfdirLines,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := tt.fs()
			changed, err := ntp.Confdir(context.Background(), host.Host{FS: vfs})
			s.Require().NoError(err)
			s.Equal(tt.wantChanged, changed)
			data, err := vfs.ReadFile(ntp.ChronyConf)
			s.Require().NoError(err)
			s.Equal(tt.wantContent, string(data))
		})
	}
}

func TestStepsPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(StepsPublicTestSuite))
}

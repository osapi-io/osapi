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
	"io/fs"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/ntp"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

// fsWith is a memory filesystem with the chrony config, when content is not
// empty, and with /etc/chrony.d when dir is true.
func fsWith(
	content string,
	dir bool,
) avfs.VFS {
	vfs := memfs.New()
	//nolint:errcheck // memfs makes a directory with no error
	_ = vfs.MkdirAll("/etc", 0o755)
	if content != "" {
		//nolint:errcheck // memfs writes a file with no error
		_ = vfs.WriteFile(ntp.ChronyConf, []byte(content), 0o644)
	}
	if dir {
		//nolint:errcheck // memfs makes a directory with no error
		_ = vfs.MkdirAll(ntp.ConfDir, 0o755)
	}

	return vfs
}

// failOn is fsWith, with fn failing.
func failOn(
	fn avfs.FnVFS,
	content string,
	dir bool,
) func() avfs.VFS {
	return func() avfs.VFS {
		vfs := failfs.New(fsWith(content, dir))
		//nolint:errcheck // a new failfs takes the func with no error
		_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
			if got == fn {
				return fmt.Errorf("injected %v error", got)
			}

			return nil
		})

		return vfs
	}
}

func (s *StepsPublicTestSuite) TestConfdirStep() {
	tests := []struct {
		name        string
		fs          func() avfs.VFS
		wantChanged bool
		// wantContent is the config after the step, or empty when the
		// host has no config.
		wantContent string
		wantErr     string
	}{
		{
			name:        "when the config has no line break at its end, the line goes on a new line",
			fs:          func() avfs.VFS { return fsWith("pool x iburst", true) },
			wantChanged: true,
			wantContent: "pool x iburst\n" + ntp.ConfdirLines,
		},
		{
			name:        "when the config reads the directory already, it does not change",
			fs:          func() avfs.VFS { return fsWith("confdir /etc/chrony.d\n", true) },
			wantContent: "confdir /etc/chrony.d\n",
		},
		{
			name:        "when the host has no directory, it makes it and adds the line",
			fs:          func() avfs.VFS { return fsWith("pool x\n", false) },
			wantChanged: true,
			wantContent: "pool x\n" + ntp.ConfdirLines,
		},
		{
			name:        "when the config reads the directory and the host has none, it makes it",
			fs:          func() avfs.VFS { return fsWith("confdir /etc/chrony.d\n", false) },
			wantChanged: true,
			wantContent: "confdir /etc/chrony.d\n",
		},
		{
			name:        "when the config is under /usr, it makes only the directory",
			fs:          func() avfs.VFS { return fsWith("", false) },
			wantChanged: true,
		},
		{
			name: "when the config is under /usr and the host has the directory, it does not change",
			fs:   func() avfs.VFS { return fsWith("", true) },
		},
		{
			name:    "when the directory cannot be made",
			fs:      failOn(avfs.FnMkdirAll, "pool x\n", false),
			wantErr: "make /etc/chrony.d",
		},
		{
			name:    "when the config cannot be read",
			fs:      failOn(avfs.FnReadFile, "pool x\n", true),
			wantErr: "read /etc/chrony.conf",
		},
		{
			name:    "when the config cannot be written",
			fs:      failOn(avfs.FnFileChown, "pool x\n", true),
			wantErr: "write /etc/chrony.conf",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := tt.fs()
			out, err := ntp.ConfdirStep(context.Background(), behavior.Host{FS: vfs}, struct{}{})
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantChanged, out.Changed)
			info, err := vfs.Stat(ntp.ConfDir)
			s.Require().NoError(err)
			s.True(info.IsDir())
			if tt.wantContent == "" {
				return
			}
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
			fs:          func() avfs.VFS { return fsWith("pool x\n", true) },
			wantChanged: true,
			wantContent: "pool x\n" + ntp.ConfdirLines,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := tt.fs()
			changed, err := ntp.Confdir(context.Background(), behavior.Host{FS: vfs})
			s.Require().NoError(err)
			s.Equal(tt.wantChanged, changed)
			data, err := vfs.ReadFile(ntp.ChronyConf)
			s.Require().NoError(err)
			s.Equal(tt.wantContent, string(data))
		})
	}
}

// TestWrite: root writes the file of the servers only when each line is a
// server line, as the write of the servers makes it.
func (s *StepsPublicTestSuite) TestWrite() {
	tests := []struct {
		name    string
		content string
		wantErr error
	}{
		{
			name:    "when the file has a server line",
			content: "server 0.pool.ntp.org iburst\n",
		},
		{
			name:    "when the file has a line for each server",
			content: "server 0.pool.ntp.org iburst\nserver 2001:db8::1 iburst\n",
		},
		{
			name:    "when a line is a cmdallow line",
			content: "server 0.pool.ntp.org iburst\ncmdallow all\n",
			wantErr: ntp.ErrNotSources,
		},
		{
			name:    "when a line is a pool line",
			content: "pool 0.pool.ntp.org iburst\n",
			wantErr: ntp.ErrNotSources,
		},
		{
			name:    "when a line is a cmdallow line with iburst",
			content: "cmdallow x iburst\n",
			wantErr: ntp.ErrNotSources,
		},
		{
			name:    "when a line ends with a server line",
			content: "cmdallow server 0.pool.ntp.org iburst\n",
			wantErr: ntp.ErrNotSources,
		},
		{
			name:    "when a server line has more options",
			content: "server 0.pool.ntp.org iburst minpoll 0\n",
			wantErr: ntp.ErrNotSources,
		},
		{
			name:    "when the last line has no line break",
			content: "server 0.pool.ntp.org iburst",
			wantErr: ntp.ErrNotSources,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			_, err := internalbehavior.Lookup(ntp.Behavior.Name()).
				PrivilegedStep("write").
				Run(context.Background(),
					behavior.Host{FS: vfs}, managedfile.WriteInput{
						Path:    "/etc/chrony/sources.d/osapi-ntp.sources",
						Content: []byte(tt.content),
						Mode:    0o644,
					})
			if tt.wantErr != nil {
				s.ErrorIs(err, tt.wantErr)
				_, statErr := vfs.Stat("/etc/chrony/sources.d/osapi-ntp.sources")
				s.ErrorIs(statErr, fs.ErrNotExist)

				return
			}
			s.Require().NoError(err)
			data, err := vfs.ReadFile("/etc/chrony/sources.d/osapi-ntp.sources")
			s.Require().NoError(err)
			s.Equal(tt.content, string(data))
		})
	}
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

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

package agentservice_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/commands/agentservice"
)

type MakedirPublicTestSuite struct {
	suite.Suite
}

func TestMakedirPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MakedirPublicTestSuite))
}

func (s *MakedirPublicTestSuite) TestMakeDir() {
	tests := []struct {
		name     string
		setup    func(parent string) string
		chown    func(fd int, uid int, gid int) error
		chmod    func(fd int, mode uint32) error
		wantMode os.FileMode
		wantErr  string
	}{
		{
			name:     "when the directory is not there it is made with the mode",
			setup:    func(parent string) string { return filepath.Join(parent, "pki") },
			wantMode: os.ModeDir | os.ModeSetgid | 0o750,
		},
		{
			name: "when the directory is there it gets the mode",
			setup: func(parent string) string {
				dir := filepath.Join(parent, "pki")
				s.Require().NoError(os.Mkdir(dir, 0o777))

				return dir
			},
			wantMode: os.ModeDir | os.ModeSetgid | 0o750,
		},
		{
			name: "when the parent is not there it is an error",
			setup: func(parent string) string {
				return filepath.Join(parent, "gone", "pki")
			},
			wantErr: "open ",
		},
		{
			name: "when the directory is a link it is refused",
			setup: func(parent string) string {
				target := filepath.Join(parent, "target")
				s.Require().NoError(os.Mkdir(target, 0o700))
				dir := filepath.Join(parent, "pki")
				s.Require().NoError(os.Symlink(target, dir))

				return dir
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when the path is a file it is refused",
			setup: func(parent string) string {
				dir := filepath.Join(parent, "pki")
				s.Require().NoError(os.WriteFile(dir, []byte("x"), 0o600))

				return dir
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when the directory cannot be made it is an error",
			setup: func(parent string) string {
				return filepath.Join(parent, strings.Repeat("x", 300))
			},
			wantErr: "make ",
		},
		{
			name:    "when the owner cannot be set it is an error",
			setup:   func(parent string) string { return filepath.Join(parent, "pki") },
			chown:   func(int, int, int) error { return errors.New("denied") },
			wantErr: "set the owner of ",
		},
		{
			name:    "when the mode cannot be set it is an error",
			setup:   func(parent string) string { return filepath.Join(parent, "pki") },
			chmod:   func(int, uint32) error { return errors.New("denied") },
			wantErr: "set the mode of ",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.chown != nil || tc.chmod != nil {
				chown, chmod := tc.chown, tc.chmod
				if chown == nil {
					chown = func(int, int, int) error { return nil }
				}
				if chmod == nil {
					chmod = func(int, uint32) error { return nil }
				}
				agentservice.SetDirCalls(chown, chmod)
				defer agentservice.ResetDirCalls()
			}
			dir := tc.setup(s.T().TempDir())

			err := agentservice.MakeDir(context.Background(), dir, 0o2750,
				os.Getuid(), os.Getgid())

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			info, err := os.Lstat(dir)
			s.Require().NoError(err)
			s.Equal(tc.wantMode, info.Mode())
		})
	}
}

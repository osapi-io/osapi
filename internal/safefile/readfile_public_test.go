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

package safefile_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/safefile"
)

type ReadFilePublicTestSuite struct {
	suite.Suite
}

func TestReadFilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReadFilePublicTestSuite))
}

func (s *ReadFilePublicTestSuite) TestReadFile() {
	tests := []struct {
		name    string
		setup   func(dir string) string
		read    func(f *os.File) ([]byte, error)
		want    string
		wantErr string
	}{
		{
			name: "when the file is there it is read",
			setup: func(dir string) string {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "controller.creds"),
					[]byte("creds"), 0o600))

				return dir
			},
			want: "creds",
		},
		{
			name: "when the file is a link it is refused",
			setup: func(dir string) string {
				target := filepath.Join(dir, "target")
				s.Require().NoError(os.WriteFile(target, []byte("secret"), 0o600))
				s.Require().NoError(os.Symlink(target, filepath.Join(dir, "controller.creds")))

				return dir
			},
			wantErr: "it must be a file, not a link",
		},
		{
			name: "when the file is a FIFO it is refused",
			setup: func(dir string) string {
				s.Require().NoError(unix.Mkfifo(filepath.Join(dir, "controller.creds"), 0o600))

				return dir
			},
			wantErr: "it must be a regular file",
		},
		{
			name: "when the directory is a link it is refused",
			setup: func(dir string) string {
				target := filepath.Join(dir, "target")
				s.Require().NoError(os.Mkdir(target, 0o700))
				link := filepath.Join(dir, "link")
				s.Require().NoError(os.Symlink(target, link))

				return link
			},
			wantErr: "it must be a directory, not a link",
		},
		{
			name: "when the file is larger than MaxRead it is refused",
			setup: func(dir string) string {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "controller.creds"),
					make([]byte, safefile.MaxRead+1), 0o600))

				return dir
			},
			wantErr: "it is larger than",
		},
		{
			name: "when the file is a directory it cannot be read",
			setup: func(dir string) string {
				s.Require().NoError(os.Mkdir(filepath.Join(dir, "controller.creds"), 0o700))

				return dir
			},
			wantErr: "it must be a regular file",
		},
		{
			name: "when the file cannot be read it is an error",
			setup: func(dir string) string {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "controller.creds"),
					[]byte("creds"), 0o600))

				return dir
			},
			read:    func(*os.File) ([]byte, error) { return nil, errors.New("io error") },
			wantErr: "read ",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.read != nil {
				defer safefile.SetReadAll(tc.read)()
			}
			dir := tc.setup(s.T().TempDir())

			got, err := safefile.ReadFile(context.Background(), dir, "controller.creds")

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, string(got))
		})
	}
}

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
package file_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/privileged"
)

type StepsPublicTestSuite struct {
	suite.Suite

	writes []string
}

// TestSumStepLarge: on the filesystem of a root step, which reads at most
// 1 MiB of content, the step streams a larger file through SHA-256.
func (s *StepsPublicTestSuite) TestSumStepLarge() {
	content := bytes.Repeat([]byte("x"), 1<<20+1)
	digest := sha256.Sum256(content)
	base := memfs.New()
	s.Require().NoError(base.MkdirAll("/etc/osapi", 0o755))
	s.Require().NoError(base.WriteFile("/etc/osapi/big.conf", content, 0o600))
	guarded := privileged.Guard(base, nil)
	_, err := guarded.ReadFile("/etc/osapi/big.conf")
	s.Require().Error(err)

	got, err := file.SumStep(
		context.Background(),
		host.Host{FS: guarded},
		file.SumInput{Path: "/etc/osapi/big.conf"},
	)

	s.Require().NoError(err)
	s.Equal(file.SumResult{Exists: true, SHA256: hex.EncodeToString(digest[:])}, got)
}

func TestStepsPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(StepsPublicTestSuite))
}

func (s *StepsPublicTestSuite) SetupSubTest() {
	s.writes = file.Writes
}

func (s *StepsPublicTestSuite) TearDownSubTest() {
	file.Writes = s.writes
}

// TestSumStep: the step reads only a path of Writes, and gives whether it is
// there, whether it is a directory, and the SHA-256 of a regular file.
func (s *StepsPublicTestSuite) TestSumStep() {
	content := []byte("x\n")
	digest := sha256.Sum256(content)

	tests := []struct {
		name    string
		writes  []string
		path    string
		want    file.SumResult
		wantErr string
	}{
		{
			name: "when a regular file is there, the result has its SHA-256",
			path: "/etc/osapi/a.conf",
			want: file.SumResult{Exists: true, SHA256: hex.EncodeToString(digest[:])},
		},
		{
			name: "when the path is a directory, the result says so",
			path: "/etc/osapi",
			want: file.SumResult{Exists: true, Dir: true},
		},
		{
			name: "when no file is there, the result is empty",
			path: "/etc/osapi/none.conf",
		},
		{
			name:    "when the path is a link, the step refuses it",
			path:    "/etc/osapi/link.conf",
			wantErr: "/etc/osapi/link.conf: not a regular file",
		},
		{
			name:    "when the path is not in Writes, the step refuses it",
			writes:  []string{"/etc/osapi/*.conf"},
			path:    "/etc/shadow",
			wantErr: "/etc/shadow: not a path that file writes",
		},
		{
			name:   "when the path matches a pattern of Writes, the step reads it",
			writes: []string{"/etc/osapi/*.conf"},
			path:   "/etc/osapi/a.conf",
			want:   file.SumResult{Exists: true, SHA256: hex.EncodeToString(digest[:])},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.writes != nil {
				file.Writes = tt.writes
			}
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc/osapi", 0o755))
			s.Require().NoError(fs.WriteFile("/etc/osapi/a.conf", content, 0o600))
			s.Require().NoError(fs.Symlink("/etc/osapi/a.conf", "/etc/osapi/link.conf"))

			got, err := file.SumStep(
				context.Background(),
				host.Host{FS: fs},
				file.SumInput{Path: tt.path},
			)

			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.want, got)
		})
	}
}

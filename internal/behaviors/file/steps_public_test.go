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
	"strings"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

// TestSumStep: the step reads only a path that file writes, and gives whether it is
// there, whether it is a directory, and the SHA-256 of a regular file.
func (s *StepsPublicTestSuite) TestSumStep() {
	content := []byte("x\n")
	digest := sha256.Sum256(content)
	big := bytes.Repeat([]byte("x"), 1<<20+1)
	bigDigest := sha256.Sum256(big)

	tests := []struct {
		name   string
		writes []string
		// guarded is the filesystem of a root step, which reads at most
		// 1 MiB of content.
		guarded bool
		path    string
		match   string
		want    file.SumResult
		wantErr string
	}{
		{
			name: "when a regular file is there, the result has its SHA-256",
			path: "/etc/osapi/a.conf",
			want: file.SumResult{
				Exists: true,
				SHA256: hex.EncodeToString(digest[:]),
				Mode:   "0600",
				UID:    1000,
				GID:    1001,
			},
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
			name:    "when the file is larger than a root step reads, the step streams it",
			guarded: true,
			path:    "/etc/osapi/big.conf",
			want: file.SumResult{
				Exists: true,
				SHA256: hex.EncodeToString(bigDigest[:]),
				Mode:   "0600",
			},
		},
		{
			name:    "when the path is a link, the step refuses it",
			path:    "/etc/osapi/link.conf",
			wantErr: "/etc/osapi/link.conf: not a regular file",
		},
		{
			name:    "when the path is not one that file writes, the step refuses it",
			writes:  []string{"/etc/osapi/*.conf"},
			path:    "/etc/hosts",
			wantErr: "/etc/hosts: not in the write allowlist of file",
		},
		{
			name:  "when a match is given, the result says whether the content has it",
			path:  "/etc/osapi/a.conf",
			match: hex.EncodeToString(digest[:]),
			want: file.SumResult{
				Exists:  true,
				SHA256:  hex.EncodeToString(digest[:]),
				Matches: true,
				Mode:    "0600",
				UID:     1000,
				GID:     1001,
			},
		},
		{
			name:    "when a directory of the path is a link, the step refuses it",
			path:    "/etc/osapi/keys/a.key",
			wantErr: "/etc/osapi/keys: a link: the step reads no path through a link",
		},
		{
			name:    "when only root can read the path and no match is given, the step refuses it",
			path:    "/etc/shadow",
			wantErr: "/etc/shadow: only root can read the path: the step gives only whether it matches a SHA-256",
		},
		{
			name:  "when only root can read the path and the content matches, the result has no SHA-256",
			path:  "/etc/shadow",
			match: hex.EncodeToString(digest[:]),
			want:  file.SumResult{Exists: true, Matches: true, Mode: "0640"},
		},
		{
			name:  "when only root can read the path and the content does not match, the result has no SHA-256",
			path:  "/etc/shadow",
			match: strings.Repeat("0", 64),
			want:  file.SumResult{Exists: true, Mode: "0640"},
		},
		{
			name:    "when the path is not clean, the step refuses it",
			path:    "/etc//shadow",
			wantErr: `"/etc//shadow" is not an absolute, clean path`,
		},
		{
			name:   "when the path matches a pattern that file writes, the step reads it",
			writes: []string{"/etc/osapi/*.conf"},
			path:   "/etc/osapi/a.conf",
			want: file.SumResult{
				Exists: true,
				SHA256: hex.EncodeToString(digest[:]),
				Mode:   "0600",
				UID:    1000,
				GID:    1001,
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.writes != nil {
				file.SetWrites(tt.writes)
			}
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/etc/osapi", 0o755))
			s.Require().NoError(fs.WriteFile("/etc/osapi/a.conf", content, 0o600))
			s.Require().NoError(fs.Lchown("/etc/osapi/a.conf", 1000, 1001))
			s.Require().NoError(fs.Symlink("/etc/osapi/a.conf", "/etc/osapi/link.conf"))
			s.Require().NoError(fs.WriteFile("/etc/osapi/big.conf", big, 0o600))
			s.Require().NoError(fs.WriteFile("/etc/shadow", content, 0o640))
			s.Require().NoError(fs.MkdirAll("/etc/ssl/private", 0o700))
			s.Require().NoError(fs.WriteFile("/etc/ssl/private/a.key", content, 0o600))
			s.Require().NoError(fs.Symlink("/etc/ssl/private", "/etc/osapi/keys"))
			h := behavior.Host{FS: fs}
			if tt.guarded {
				h.FS = privileged.Guard(fs, nil)
				_, err := h.FS.ReadFile("/etc/osapi/big.conf")
				s.Require().Error(err)
			}

			got, err := file.SumStep(
				context.Background(),
				h,
				file.SumInput{Path: tt.path, Match: tt.match},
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

func (s *StepsPublicTestSuite) TearDownSubTest() {
	file.ResetWrites()
}

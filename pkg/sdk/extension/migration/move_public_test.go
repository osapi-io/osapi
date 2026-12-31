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

package migration_test

import (
	"context"
	"io/fs"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// The paths of the move of the tests.
const (
	oldKey = "/var/lib/osapi/controller/pki/controller.skey"
	newKey = "/var/lib/osapi/signer/controller.skey"
)

type MovePublicTestSuite struct {
	suite.Suite
}

func TestMovePublicTestSuite(t *testing.T) {
	suite.Run(t, new(MovePublicTestSuite))
}

// host is a file system with the user osapi-signer, of the group
// osapi-admin, and the files of files.
func (s *MovePublicTestSuite) host(
	files map[string]string,
) avfs.VFS {
	vfs := memfs.New()
	_, err := vfs.Idm().GroupAdd("osapi-admin")
	s.Require().NoError(err)
	_, err = vfs.Idm().UserAdd("osapi-signer", "osapi-admin")
	s.Require().NoError(err)
	for path, body := range files {
		s.Require().NoError(vfs.MkdirAll(vfs.Dir(path), 0o755))
		s.Require().NoError(avfs.WriteFile(vfs, path, []byte(body), 0o600))
	}

	return vfs
}

func (s *MovePublicTestSuite) TestMove() {
	file := migration.File{
		From: oldKey, To: newKey, Owner: "osapi-signer", Group: "osapi-admin", Mode: 0o600,
	}
	tests := []struct {
		name      string
		files     map[string]string
		file      migration.File
		apply     bool
		want      []migration.Change
		wantErr   string
		wantFiles map[string]string
	}{
		{
			name:      "when the old file is not there the move is done and changes nothing",
			file:      file,
			apply:     true,
			wantFiles: map[string]string{oldKey: "", newKey: ""},
		},
		{
			name:  "when the plan moves a file it changes nothing",
			files: map[string]string{oldKey: "key"},
			file:  file,
			want:  []migration.Change{{Path: oldKey, Does: "move to " + newKey}},
			wantFiles: map[string]string{
				oldKey: "key", newKey: "",
			},
		},
		{
			name:      "when the apply moves a file it copies it, gives it its owner and removes the old",
			files:     map[string]string{oldKey: "key"},
			file:      file,
			apply:     true,
			want:      []migration.Change{{Path: oldKey, Does: "move to " + newKey}},
			wantFiles: map[string]string{oldKey: "", newKey: "key"},
		},
		{
			name:  "when the two files have the same content it removes the old",
			files: map[string]string{oldKey: "key", newKey: "key"},
			file:  file,
			apply: true,
			want: []migration.Change{
				{Path: oldKey, Does: "remove: " + newKey + " has the same content"},
			},
			wantFiles: map[string]string{oldKey: "", newKey: "key"},
		},
		{
			name:      "when the two files differ it is an error and changes neither",
			files:     map[string]string{oldKey: "key", newKey: "other"},
			file:      file,
			apply:     true,
			wantErr:   "move " + oldKey + " to " + newKey + ": both files are there",
			wantFiles: map[string]string{oldKey: "key", newKey: "other"},
		},
		{
			name:  "when the owner is not a user it is an error and changes nothing",
			files: map[string]string{oldKey: "key"},
			file: migration.File{
				From: oldKey, To: newKey, Owner: "nobody-here", Mode: 0o600,
			},
			apply:     true,
			wantErr:   "the user nobody-here",
			wantFiles: map[string]string{oldKey: "key", newKey: ""},
		},
		{
			name:  "when the group is not a group it is an error and changes nothing",
			files: map[string]string{oldKey: "key"},
			file: migration.File{
				From: oldKey, To: newKey, Group: "nobody-here", Mode: 0o600,
			},
			apply:     true,
			wantErr:   "the group nobody-here",
			wantFiles: map[string]string{oldKey: "key", newKey: ""},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := s.host(tt.files)
			plan, apply := migration.Move(tt.file)
			fn := plan
			if tt.apply {
				fn = apply
			}
			got, err := fn(context.Background(), migration.Host{FS: vfs})
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
			} else {
				s.NoError(err)
				s.Equal(tt.want, got)
			}
			for path, body := range tt.wantFiles {
				b, err := avfs.ReadFile(vfs, path)
				if body == "" {
					s.ErrorIs(err, fs.ErrNotExist, path)

					continue
				}
				s.Require().NoError(err)
				s.Equal(body, string(b))
			}
			if tt.apply && tt.wantErr == "" && len(tt.want) > 0 {
				info, err := vfs.Stat(newKey)
				s.Require().NoError(err)
				u, err := vfs.Idm().LookupUser("osapi-signer")
				s.Require().NoError(err)
				s.Equal(u.Uid(), vfs.ToSysStat(info).Uid())
				s.Equal(fs.FileMode(0o600), info.Mode().Perm())
			}
		})
	}
}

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
	"errors"
	"io/fs"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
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

// files checks that each path of want has its body on vfs, or is not there
// when its body is empty.
func (s *MovePublicTestSuite) files(
	vfs avfs.VFS,
	want map[string]string,
) {
	for path, body := range want {
		b, err := avfs.ReadFile(vfs, path)
		if body == "" {
			s.ErrorIs(err, fs.ErrNotExist)

			continue
		}
		s.Require().NoError(err)
		s.Equal(body, string(b))
	}
}

// owned checks that the new file belongs to osapi-signer, with the mode
// 0600.
func (s *MovePublicTestSuite) owned(
	vfs avfs.VFS,
) {
	info, err := vfs.Stat(newKey)
	s.Require().NoError(err)
	u, err := vfs.Idm().LookupUser("osapi-signer")
	s.Require().NoError(err)
	s.Equal(u.Uid(), vfs.ToSysStat(info).Uid())
	s.Equal(fs.FileMode(0o600), info.Mode().Perm())
}

func (s *MovePublicTestSuite) TestMove() {
	file := migration.File{
		From: oldKey, To: newKey, Owner: "osapi-signer", Group: "osapi-admin", Mode: 0o600,
	}
	tests := []struct {
		name  string
		files map[string]string
		file  migration.File
		apply bool
		// fail is the call of the file system that fails, on failPath or on
		// each path when failPath is empty.
		fail         avfs.FnVFS
		failPath     string
		validateFunc func(vfs avfs.VFS, got []migration.Change, err error)
	}{
		{
			name:  "when the old file is not there the move is done and changes nothing",
			file:  file,
			apply: true,
			validateFunc: func(vfs avfs.VFS, got []migration.Change, err error) {
				s.NoError(err)
				s.Empty(got)
				s.files(vfs, map[string]string{oldKey: "", newKey: ""})
			},
		},
		{
			name:  "when the plan moves a file it changes nothing",
			files: map[string]string{oldKey: "key"},
			file:  file,
			validateFunc: func(vfs avfs.VFS, got []migration.Change, err error) {
				s.NoError(err)
				s.Equal([]migration.Change{{Path: oldKey, Does: "move to " + newKey}}, got)
				s.files(vfs, map[string]string{oldKey: "key", newKey: ""})
			},
		},
		{
			name:  "when the apply moves a file it copies it, gives it its owner and removes the old",
			files: map[string]string{oldKey: "key"},
			file:  file,
			apply: true,
			validateFunc: func(vfs avfs.VFS, got []migration.Change, err error) {
				s.NoError(err)
				s.Equal([]migration.Change{{Path: oldKey, Does: "move to " + newKey}}, got)
				s.files(vfs, map[string]string{oldKey: "", newKey: "key"})
				s.owned(vfs)
			},
		},
		{
			name:  "when the two files have the same content it removes the old",
			files: map[string]string{oldKey: "key", newKey: "key"},
			file:  file,
			apply: true,
			validateFunc: func(vfs avfs.VFS, got []migration.Change, err error) {
				s.NoError(err)
				s.Equal([]migration.Change{
					{Path: oldKey, Does: "remove: " + newKey + " has the same content"},
				}, got)
				s.files(vfs, map[string]string{oldKey: "", newKey: "key"})
			},
		},
		{
			name:  "when the two files differ it is an error and changes neither",
			files: map[string]string{oldKey: "key", newKey: "other"},
			file:  file,
			apply: true,
			validateFunc: func(vfs avfs.VFS, _ []migration.Change, err error) {
				s.ErrorContains(err, "move "+oldKey+" to "+newKey+": both files are there")
				s.files(vfs, map[string]string{oldKey: "key", newKey: "other"})
			},
		},
		{
			name:  "when the owner is not a user it is an error and changes nothing",
			files: map[string]string{oldKey: "key"},
			file: migration.File{
				From: oldKey, To: newKey, Owner: "nobody-here", Mode: 0o600,
			},
			apply: true,
			validateFunc: func(vfs avfs.VFS, _ []migration.Change, err error) {
				s.ErrorContains(err, "the user nobody-here")
				s.files(vfs, map[string]string{oldKey: "key", newKey: ""})
			},
		},
		{
			name:  "when the group is not a group it is an error and changes nothing",
			files: map[string]string{oldKey: "key"},
			file: migration.File{
				From: oldKey, To: newKey, Group: "nobody-here", Mode: 0o600,
			},
			apply: true,
			validateFunc: func(vfs avfs.VFS, _ []migration.Change, err error) {
				s.ErrorContains(err, "the group nobody-here")
				s.files(vfs, map[string]string{oldKey: "key", newKey: ""})
			},
		},
		{
			name:     "when the old file does not read it is an error",
			files:    map[string]string{oldKey: "key"},
			file:     file,
			fail:     avfs.FnOpenFile,
			failPath: oldKey,
			validateFunc: func(_ avfs.VFS, _ []migration.Change, err error) {
				s.ErrorContains(err, "read "+oldKey+": injected")
			},
		},
		{
			name:     "when the new file does not read it is an error",
			files:    map[string]string{oldKey: "key"},
			file:     file,
			fail:     avfs.FnOpenFile,
			failPath: newKey,
			validateFunc: func(_ avfs.VFS, _ []migration.Change, err error) {
				s.ErrorContains(err, "read "+newKey+": injected")
			},
		},
		{
			name:  "when the directory of the new file cannot be made it is an error",
			files: map[string]string{oldKey: "key"},
			file:  file,
			apply: true,
			fail:  avfs.FnMkdirAll,
			validateFunc: func(vfs avfs.VFS, _ []migration.Change, err error) {
				s.ErrorContains(err, "make the directory of "+newKey+": injected")
				s.files(vfs, map[string]string{oldKey: "key", newKey: ""})
			},
		},
		{
			name:  "when the copy fails it is an error and keeps the old file",
			files: map[string]string{oldKey: "key"},
			file:  file,
			apply: true,
			fail:  avfs.FnRename,
			validateFunc: func(vfs avfs.VFS, _ []migration.Change, err error) {
				s.ErrorContains(err, "copy "+oldKey+" to "+newKey)
				s.files(vfs, map[string]string{oldKey: "key", newKey: ""})
			},
		},
		{
			name:  "when the new file cannot get its owner it is an error and keeps the old file",
			files: map[string]string{oldKey: "key"},
			file:  file,
			apply: true,
			fail:  avfs.FnLchown,
			validateFunc: func(vfs avfs.VFS, _ []migration.Change, err error) {
				s.ErrorContains(err, "give "+newKey+" to osapi-signer:osapi-admin: injected")
				s.files(vfs, map[string]string{oldKey: "key"})
			},
		},
		{
			name:     "when the old file cannot be removed it is an error",
			files:    map[string]string{oldKey: "key"},
			file:     file,
			apply:    true,
			fail:     avfs.FnRemove,
			failPath: oldKey,
			validateFunc: func(vfs avfs.VFS, _ []migration.Change, err error) {
				s.ErrorContains(err, "remove "+oldKey+": injected")
				s.files(vfs, map[string]string{oldKey: "key", newKey: "key"})
			},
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
			got, err := fn(
				context.Background(),
				migration.Host{FS: s.failing(vfs, tt.fail, tt.failPath)},
			)
			tt.validateFunc(vfs, got, err)
		})
	}
}

// failing is vfs, where the call fn fails on path, or on each path when
// path is empty. A zero fn fails nothing.
func (s *MovePublicTestSuite) failing(
	vfs avfs.VFS,
	fn avfs.FnVFS,
	path string,
) avfs.VFS {
	if fn == 0 {
		return vfs
	}
	f := failfs.New(vfs)
	s.Require().
		NoError(f.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, p *failfs.FailParam) error {
			if got == fn && (path == "" || p.Path == path) {
				return errors.New("injected")
			}

			return nil
		}))

	return f
}

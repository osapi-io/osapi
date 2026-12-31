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

package migration

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
)

// ErrDiffer is a move whose old file and new file are both there with a
// different content. The move changes neither, so it never removes the only
// copy of a key.
var ErrDiffer = errors.New("both files are there with a different content: " +
	"remove the one that is not current")

// File is one file that Move moves: from From to To, with the owner, the
// group and the mode that the new state needs. An empty owner or group is
// root.
type File struct {
	From  string
	To    string
	Owner string
	Group string
	Mode  fs.FileMode
}

// Move is the plan and the apply of the move of each file. A move copies
// the file to a temporary file in the directory of To, syncs it and renames
// it into place, sets the owner and the group, and removes From. A rename
// across directories can fail across a mount, so Move copies. When From and
// To are both there with the same content, it sets the owner and the group
// of To and removes From, so a run completes a move that stopped. When they
// differ, it is ErrDiffer, and it changes neither. A file that is not there
// at From is moved.
func Move(
	files ...File,
) (plan Func, apply Func) {
	return func(ctx context.Context, h Host) ([]Change, error) {
			return moves(ctx, h, files, false)
		}, func(ctx context.Context, h Host) ([]Change, error) {
			return moves(ctx, h, files, true)
		}
}

// moves is each change of the move of files, which it makes when apply.
func moves(
	ctx context.Context,
	h Host,
	files []File,
	apply bool,
) ([]Change, error) {
	var out []Change
	for _, f := range files {
		c, err := move(ctx, h.FS, f, apply)
		if err != nil {
			return out, err
		}
		out = append(out, c...)
	}

	return out, nil
}

// move is the change of the move of f, which it makes when apply.
func move(
	ctx context.Context,
	vfs avfs.VFS,
	f File,
	apply bool,
) ([]Change, error) {
	from, err := avfs.ReadFile(vfs, f.From)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", f.From, err)
	}
	to, err := avfs.ReadFile(vfs, f.To)
	there := err == nil
	switch {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("read %s: %w", f.To, err)
	case there && !bytes.Equal(from, to):
		return nil, fmt.Errorf("move %s to %s: %w", f.From, f.To, ErrDiffer)
	}
	does := "move to " + f.To
	if there {
		does = "remove: " + f.To + " has the same content"
	}
	changes := []Change{{Path: f.From, Does: does}}
	if !apply {
		return changes, nil
	}
	uid, gid, err := ids(vfs, f.Owner, f.Group)
	if err != nil {
		return nil, err
	}
	if !there {
		if err := vfs.MkdirAll(filepath.Dir(f.To), 0o750); err != nil {
			return nil, fmt.Errorf("make the directory of %s: %w", f.To, err)
		}
		if err := atomicfile.Write(ctx, vfs, f.To, from, f.Mode); err != nil {
			return nil, fmt.Errorf("copy %s to %s: %w", f.From, f.To, err)
		}
	}
	if err := vfs.Lchown(f.To, uid, gid); err != nil {
		return nil, fmt.Errorf("give %s to %s:%s: %w", f.To, f.Owner, f.Group, err)
	}
	if err := vfs.Remove(f.From); err != nil {
		return nil, fmt.Errorf("remove %s: %w", f.From, err)
	}

	return changes, nil
}

// ids are the user ID of owner and the group ID of group on vfs. An empty
// name is root.
func ids(
	vfs avfs.VFS,
	owner string,
	group string,
) (int, int, error) {
	uid, gid := 0, 0
	if owner != "" {
		u, err := vfs.Idm().LookupUser(owner)
		if err != nil {
			return 0, 0, fmt.Errorf("the user %s: %w", owner, err)
		}
		uid = u.Uid()
	}
	if group != "" {
		g, err := vfs.Idm().LookupGroup(group)
		if err != nil {
			return 0, 0, fmt.Errorf("the group %s: %w", group, err)
		}
		gid = g.Gid()
	}

	return uid, gid, nil
}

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

package signer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/avfs/avfs"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// Move is a key file that Adopt moves from the state of the controller to
// the key directory of the signer.
type Move struct {
	From string
	To   string
}

// The names of the key files of a pki.Manager: the private key, the public
// key, and the public key that a switch moved out.
const (
	privateSuffix  = ".skey"
	publicSuffix   = ".pub"
	replacedSuffix = ".replaced.pub"
)

// oldVaultKey is the file of the key of the default vault in the state of
// the controller, before the signer held it.
const oldVaultKey = "secrets.key"

// Moves are the key files that the controller kept in its state directory
// controllerDir and in its key directory keyDir before the signer held them,
// and where each goes in dir, the key directory of the signer.
func Moves(
	controllerDir string,
	keyDir string,
	dir string,
) []Move {
	var moves []Move
	for _, prefix := range []string{ControllerKey, ControllerNextKey, BuildKey, BuildNextKey} {
		for _, suffix := range []string{privateSuffix, publicSuffix} {
			moves = append(moves, Move{
				From: filepath.Join(keyDir, prefix+suffix), To: filepath.Join(dir, prefix+suffix),
			})
		}
	}

	return append(moves,
		Move{
			From: filepath.Join(keyDir, ControllerKey+replacedSuffix),
			To:   filepath.Join(dir, ControllerKey+replacedSuffix),
		},
		Move{
			From: filepath.Join(controllerDir, oldVaultKey), To: natsvault.KeyFile(dir, "default"),
		},
	)
}

// Adopt moves each file of moves that is there to its place in the key
// directory of the signer, gives each file of the signer that a move names
// the owner uid and the group gid, and gives the files that it moved. It
// runs as root, before the signer starts, so an upgrade keeps the keys of
// the controller. A stop between a move and its owner leaves the file to the
// next start, which gives it its owner. A file that is in both places stops
// it: the controller can read the copy in its own state.
//
// It has the span signer.adopt, and writes with record the audit entry
// signer.adopt, which names the files that moved: a move of none writes no
// entry, and a failure writes the entry of the failure with the files that
// moved before it.
func Adopt(
	ctx context.Context,
	vfs avfs.VFS,
	moves []Move,
	uid int,
	gid int,
	record audit.Recorder,
) (moved []string, err error) {
	ctx, span := opspan.Root(ctx, tracerName, "signer.adopt")
	defer func() {
		span.SetAttributes(attribute.Int(AttrMoved, len(moved)))
		//nolint:errcheck // End gives back err, which Adopt returns
		_ = opspan.End(span, err)
		summary := "files=" + strings.Join(moved, ",")
		switch {
		case err != nil:
			audit.RecordLocalFailure(ctx, record, "signer.adopt", "signer", summary, err)
		case len(moved) > 0:
			audit.RecordLocal(ctx, record, "signer.adopt", "signer", summary)
		}
	}()
	for _, m := range moves {
		from, err := there(vfs, m.From)
		if err != nil {
			return moved, err
		}
		to, err := there(vfs, m.To)
		if err != nil {
			return moved, err
		}
		switch {
		case from && to:
			return moved, fmt.Errorf(
				"%s and %s are both there: remove the one that is not the key, "+
					"which the controller must not read", m.From, m.To)
		case from:
			if err := vfs.Rename(m.From, m.To); err != nil {
				return moved, fmt.Errorf("move %s to %s: %w", m.From, m.To, err)
			}
			moved = append(moved, m.To)
		case !to:
			continue
		}
		if err := vfs.Lchown(m.To, uid, gid); err != nil {
			return moved, fmt.Errorf("give %s to the signer: %w", m.To, err)
		}
	}

	return moved, nil
}

// there is whether the file at path is there.
func there(
	vfs avfs.VFS,
	path string,
) (bool, error) {
	_, err := vfs.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}

	return true, nil
}

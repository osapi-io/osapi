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

// Package storekey is the key of the JetStream store of the embedded NATS
// server: its ID, the rotation that copies the store to a new key, and the
// record that a rotation leaves when it does not complete.
package storekey

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/avfs/avfs"
)

// ErrUnfinished is a store that a rotation moved to rotate/jetstream/ and did
// not complete: key_file does not have the key of jetstream/.
var ErrUnfinished = errors.New("a rotation of the JetStream key did not complete")

// ID is the ID of a JetStream key: the first 16 hex digits of the SHA-256 of
// the key, with no space around it. It tells which key a file has, and never
// the key.
func ID(
	key string,
) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(key)))

	return hex.EncodeToString(sum[:8])
}

// Check reads the record of a rotation in storeDir, for a server whose
// key_file has key. It reports whether a rotation left rotate/, which the
// server can start with and an admin removes. A store that a rotation moved to
// rotate/jetstream/ while key_file has a different key than rotate/key_id is
// ErrUnfinished, with what to do: jetstream/ is not the store of that key.
func Check(
	fsys avfs.VFS,
	storeDir string,
	key string,
) (bool, error) {
	rot := filepath.Join(storeDir, RotateDir)
	if _, err := fsys.Stat(rot); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	moved := filepath.Join(rot, StreamsDir)
	if _, err := fsys.Stat(moved); errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if b, err := fsys.ReadFile(filepath.Join(rot, KeyIDFile)); err == nil &&
		strings.TrimSpace(string(b)) == ID(key) {
		return true, nil
	}

	return false, fmt.Errorf("%w: %s has the old store, and key_file has its key: "+
		"remove %s, move %s back to %s, and remove %s",
		ErrUnfinished, moved, filepath.Join(storeDir, StreamsDir), moved,
		filepath.Join(storeDir, StreamsDir), rot)
}

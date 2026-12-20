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

package pkikey

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/go-playground/validator/v10"

	"github.com/osapi-io/osapi/internal/bus/storekey"
	"github.com/osapi-io/osapi/internal/validation"
)

// jetStreamKeyLen is the length of a JetStream key: 32 bytes as hex.
const jetStreamKeyLen = 64

// NewKeyRule is the lookup of the rule jetstream_new_key of the key_file of
// rotate, with the deps that deps gives at each check. The command sets it
// before it runs.
func NewKeyRule(
	deps func() Deps,
) validation.Lookup {
	return func(
		ctx context.Context,
		_ string,
		fl validator.FieldLevel,
	) (string, error) {
		return newKeyRefusal(
			ctx,
			deps(),
			fl.Parent().FieldByName("Name").String(),
			fl.Field().String(),
		)
	}
}

// newKeyRefusal is why the key file file cannot rotate the key name, or
// nothing. Only the jetstream key takes a file, and it needs one: a new key of
// 32 bytes as hex, for a store with a key, on a host where osapi-nats runs the
// server, with free space for a second copy of the store, and no rotation that
// did not complete.
func newKeyRefusal(
	ctx context.Context,
	d Deps,
	name string,
	file string,
) (string, error) {
	s, err := find(d, name)
	switch {
	case (err != nil || s.typ != typeJetStream) && file != "":
		return "only the jetstream key takes --key-file", nil
	case err != nil || s.typ != typeJetStream:
		return "", nil
	case file == "":
		return "the jetstream key needs the file of the new key: write one with " +
			"umask 077 && openssl rand -hex 32 > jetstream.new", nil
	case s.file == "":
		return "the store has no key: nats.server.jetstream.key_file is not set, " +
			"so the store is not encrypted", nil
	}
	data, err := d.FS.ReadFile(file)
	if err != nil {
		return fmt.Sprintf("read the new key: %v", err), nil
	}
	key := strings.TrimSpace(string(data))
	if _, err := hex.DecodeString(key); err != nil || len(key) != jetStreamKeyLen {
		return file + " has no key of 32 bytes as hex: write one with openssl rand -hex 32", nil
	}
	current, err := d.FS.ReadFile(s.file)
	if err != nil {
		return fmt.Sprintf("the store has no key in %s: %v", s.file, err), nil
	}
	if storekey.ID(string(current)) == storekey.ID(key) {
		return file + " has the key that the store has now: write a new one", nil
	}
	storeDir := d.Config.NATS.Server.StoreDir
	rot := filepath.Join(storeDir, storekey.RotateDir)
	if _, err := d.FS.Stat(filepath.Join(rot, storekey.StreamsDir)); err == nil {
		if _, err := storekey.Check(d.FS, storeDir, string(current)); err != nil {
			return err.Error(), nil
		}

		return fmt.Sprintf("a rotation left %s, and the store of the key in key_file is "+
			"complete: remove %s, then rotate again", rot, rot), nil
	}
	if err := d.Unit(ctx, storekey.ActionIsActive); err != nil {
		return "no osapi-nats unit runs the server on this host: osapi rotates the key " +
			"of the embedded server that osapi-nats runs", nil
	}

	return freeSpace(ctx, d, storeDir)
}

// freeSpace is the refusal of a file system of storeDir with less free
// space than its store, because a rotation makes a second copy of it.
func freeSpace(
	ctx context.Context,
	d Deps,
	storeDir string,
) (string, error) {
	var size uint64
	err := d.FS.WalkDir(filepath.Join(storeDir, storekey.StreamsDir),
		func(_ string, e fs.DirEntry, err error) error {
			var info fs.FileInfo
			if err == nil && !e.IsDir() {
				info, err = e.Info()
			}
			if info != nil {
				size += uint64(info.Size())
			}

			return err
		})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("read the size of the store: %w", err)
	}
	free, err := d.Free(ctx, storeDir)
	if err != nil {
		return "", fmt.Errorf("read the free space of %s: %w", storeDir, err)
	}
	if free < size {
		return fmt.Sprintf("the file system of %s has %d bytes free, and the store has %d: "+
			"the rotation makes a second copy of the store", storeDir, free, size), nil
	}

	return "", nil
}

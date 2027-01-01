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

package storekey

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/avfs/avfs"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// Rotate copies the store of r to the new key, in the span
// nats.jetstream_key.rotate. It stops NATS, writes the ID of the new key to
// rotate/key_id and moves jetstream/ to rotate/jetstream/, copies each
// stream with its consumers to a new jetstream/ with the new key, and
// compares their counts. Then it gives the new store the owner of the old
// one, syncs the two to the disk, writes the new key to key_file, which
// makes the new store the store, and starts NATS. It removes rotate/ last.
//
// When a step before that removal fails, it undoes only the steps that
// occurred. After NATS started on the new store, a failure of the removal
// does not undo: the error names rotate/.
func Rotate(
	ctx context.Context,
	r Rotation,
) (res Result, err error) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "nats.jetstream_key.rotate",
		trace.WithAttributes(
			attribute.String("osapi.path", r.KeyFile),
		),
	)
	defer span.End()
	defer func() { _ = opspan.Status(span, err) }()

	oldKey, err := r.FS.ReadFile(r.KeyFile)
	if err != nil {
		return Result{}, fmt.Errorf("read the key of the store: %w", err)
	}
	rot := filepath.Join(r.StoreDir, RotateDir)
	store := filepath.Join(r.StoreDir, StreamsDir)
	moved := filepath.Join(rot, StreamsDir)
	written := false
	fail := func(step error) (Result, error) {
		return Result{}, r.undo(ctx, oldKey, written, step)
	}

	if err := r.Unit(ctx, ActionStop); err != nil {
		return fail(fmt.Errorf("stop NATS: %w", err))
	}
	if err := r.moveAside(ctx, store, rot, moved); err != nil {
		return fail(err)
	}
	counts, err := Copy(ctx, r.FS,
		Store{Dir: rot, Key: strings.TrimSpace(string(oldKey))},
		Store{Dir: r.StoreDir, Key: r.NewKey})
	if err != nil {
		return fail(fmt.Errorf("copy the store: %w", err))
	}
	if err := r.own(store, moved); err != nil {
		return fail(err)
	}
	for _, dir := range []string{store, rot} {
		if err := r.sync(dir); err != nil {
			return fail(err)
		}
	}
	// From this write, the new store is the store.
	if err := atomicfile.Replace(ctx, r.FS, r.KeyFile, []byte(r.NewKey+"\n")); err != nil {
		return fail(fmt.Errorf("write the new key: %w", err))
	}
	written = true
	if err := r.Unit(ctx, ActionStart); err != nil {
		return fail(fmt.Errorf("start NATS: %w", err))
	}

	res = Result{KeyID: ID(r.NewKey), Streams: counts}
	// rotate/key_id goes last: it stays while a part of the old store stays.
	for _, path := range []string{moved, filepath.Join(rot, KeyIDFile), rot} {
		if err := r.FS.RemoveAll(path); err != nil {
			return res, fmt.Errorf("NATS runs with the new key, and %s stays: remove it: %w",
				rot, err)
		}
	}

	return res, nil
}

// moveAside writes the ID of the new key to rotate/key_id, then moves the
// store to rotate/jetstream/. rotate/ gets the owner of the store, so that
// the user of NATS reads the record at its start.
func (r Rotation) moveAside(
	ctx context.Context,
	store string,
	rot string,
	moved string,
) error {
	info, err := r.FS.Stat(store)
	if err != nil {
		return fmt.Errorf("read the store: %w", err)
	}
	sys := r.FS.ToSysStat(info)
	if err := r.FS.MkdirAll(rot, info.Mode().Perm()); err != nil {
		return fmt.Errorf("make %s: %w", rot, err)
	}
	keyID := filepath.Join(rot, KeyIDFile)
	if err := atomicfile.Write(ctx, r.FS, keyID, []byte(ID(r.NewKey)+"\n"), 0o640); err != nil {
		return fmt.Errorf("write the ID of the new key: %w", err)
	}
	for _, path := range []string{rot, keyID} {
		if err := r.FS.Lchown(path, sys.Uid(), sys.Gid()); err != nil {
			return fmt.Errorf("give %s the owner of the store: %w", path, err)
		}
	}
	if err := r.FS.Rename(store, moved); err != nil {
		return fmt.Errorf("move the store to %s: %w", moved, err)
	}

	return nil
}

// own gives each file and directory of the new store the owner of the old
// one, and the new store the mode of the old one. The copy made them as the
// user of the command.
func (r Rotation) own(
	store string,
	moved string,
) error {
	info, err := r.FS.Stat(moved)
	if err != nil {
		return fmt.Errorf("read the old store: %w", err)
	}
	sys := r.FS.ToSysStat(info)
	if err := r.FS.Chmod(store, info.Mode().Perm()); err != nil {
		return fmt.Errorf("give the new store the mode of the old one: %w", err)
	}
	err = r.FS.WalkDir(store, func(path string, _ fs.DirEntry, err error) error {
		if err == nil {
			err = r.FS.Lchown(path, sys.Uid(), sys.Gid())
		}

		return err
	})
	if err != nil {
		return fmt.Errorf("give the new store the owner of the old one: %w", err)
	}

	return nil
}

// sync writes each file and directory under dir to the disk. A clean stop
// of NATS does not sync the blocks of a store.
func (r Rotation) sync(
	dir string,
) error {
	err := r.FS.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		var f avfs.File
		if err == nil {
			f, err = r.FS.Open(path)
		}
		if err == nil {
			defer f.Close()
			err = f.Sync()
		}

		return err
	})
	if err != nil {
		return fmt.Errorf("sync %s to the disk: %w", dir, err)
	}

	return nil
}

// undo puts back the store that a rotation changed when step failed, in an
// order that keeps each state valid, and is step with each error of the
// undo. It writes the old key first when the new key was written: from
// then each start of NATS refuses the store, until the old store is back.
// It stops NATS, because systemd starts the unit again after a failure. It
// puts the old store back only when it was moved, then removes rotate/ and
// starts NATS. It runs also when ctx was canceled, as an interrupt of the
// command cancels it.
func (r Rotation) undo(
	ctx context.Context,
	oldKey []byte,
	written bool,
	step error,
) error {
	ctx = context.WithoutCancel(ctx)
	rot := filepath.Join(r.StoreDir, RotateDir)
	store := filepath.Join(r.StoreDir, StreamsDir)
	moved := filepath.Join(rot, StreamsDir)
	keep := func(err error) error {
		return errors.Join(step, fmt.Errorf("the rotation did not undo, and %s and %s stay "+
			"as they are: %w", store, rot, err))
	}
	if written {
		if err := atomicfile.Replace(ctx, r.FS, r.KeyFile, oldKey); err != nil {
			return keep(fmt.Errorf("write the old key: %w", err))
		}
	}
	if err := r.Unit(ctx, ActionStop); err != nil {
		return keep(fmt.Errorf("stop NATS: %w", err))
	}
	// Only a store that is not in rotate/ lets the undo remove rotate/.
	_, err := r.FS.Stat(moved)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return keep(fmt.Errorf("read %s: %w", moved, err))
	}
	if err == nil {
		if err := r.FS.RemoveAll(store); err != nil {
			return keep(fmt.Errorf("remove the new store: %w", err))
		}
		if err := r.FS.Rename(moved, store); err != nil {
			return keep(fmt.Errorf("move the old store back: %w", err))
		}
	}
	if err := r.FS.RemoveAll(rot); err != nil {
		return errors.Join(step, fmt.Errorf("remove %s: %w", rot, err))
	}
	if err := r.Unit(ctx, ActionStart); err != nil {
		return errors.Join(step, fmt.Errorf("start NATS with the old key: %w", err))
	}

	return step
}

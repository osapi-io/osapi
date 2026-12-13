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

// Package controllerkey follows the rotation of the controller's key, from
// its record in the state bucket. Each process that verifies what the
// controller signs follows it: each agent, and the embedded NATS server.
package controllerkey

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/pki"
)

// Keys are the controller keys that a process trusts. A *pki.Manager is one.
type Keys interface {
	ControllerPublicKey() ed25519.PublicKey
	SetControllerPublicKey(key ed25519.PublicKey)
	NextControllerPublicKey() ed25519.PublicKey
	SetNextControllerPublicKey(key ed25519.PublicKey)
	RotateControllerKey(next ed25519.PublicKey)
}

// Reader reads the record of the rotation of the controller's key. A
// *jobclient.Client is one.
type Reader interface {
	ControllerKey(ctx context.Context) (pki.ControllerKeyRecord, bool, error)
}

// Follower follows the record for one process, which keeps the current key
// in CurrentFile and the next key in NextFile.
type Follower struct {
	Log    *slog.Logger
	FS     avfs.VFS
	Keys   Keys
	Record Reader
	// CurrentFile and NextFile are the PEM files of the current and the next
	// key.
	CurrentFile string
	NextFile    string
	// Mode is the mode of each key file that the follower writes.
	Mode fs.FileMode
	// Pending makes the span of each write of a key file, and keeps its
	// audit entry when it has a Dir. An agent has no audit log, so its
	// Pending has no Dir.
	Pending audit.Pending
	// Audit writes the audit entries of Pending after each write, or is nil.
	Audit audit.Writer
}

// Load reads the current key from CurrentFile, when the follower has none,
// then the next key, as LoadNext does. A missing file is no key.
func (f Follower) Load() error {
	if len(f.Keys.ControllerPublicKey()) == 0 {
		key, ok, err := f.read(f.CurrentFile)
		if err != nil || !ok {
			return err
		}
		f.Keys.SetControllerPublicKey(key)
	}

	return f.LoadNext()
}

// LoadNext reads the next key from NextFile, which an earlier run kept
// during a rotation. A missing file is no key.
func (f Follower) LoadNext() error {
	key, ok, err := f.read(f.NextFile)
	if err != nil || !ok {
		return err
	}
	f.Keys.SetNextControllerPublicKey(key)

	return nil
}

// read is the key in path, or false when the file does not exist.
func (f Follower) read(
	path string,
) (ed25519.PublicKey, bool, error) {
	pubPEM, err := avfs.ReadFile(f.FS, path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	key, err := pki.ParsePublicKeyPEM(pubPEM)
	if err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", path, err)
	}

	return key, true, nil
}

// Follow follows the rotation of the controller's key, from its record:
//
//   - a record that the current key signed, with a next key, is a rotation
//     that started: the process keeps the next key, and trusts what it
//     signs
//   - a record that the next key signed, with it as the current key, is the
//     switch: the next key becomes the current one, and the old one stays
//     as the previous one, which verifies what it signed before
//
// A record that no key of the process signed changes nothing: a process
// that missed the whole rotation needs its key again, and the log says so.
func (f Follower) Follow(
	ctx context.Context,
) {
	current := f.Keys.ControllerPublicKey()
	if len(current) == 0 {
		return
	}
	rec, ok, err := f.Record.ControllerKey(ctx)
	if err != nil {
		f.Log.Warn(
			"failed to read the controller key record",
			slog.String("error", err.Error()),
		)

		return
	}
	if !ok {
		return
	}
	next := f.Keys.NextControllerPublicKey()
	switch {
	case bytes.Equal(rec.Current, current) && rec.SignedBy(current):
		f.takeNext(ctx, rec, next)
	case len(next) > 0 && bytes.Equal(rec.Current, next) && rec.SignedBy(next):
		f.switchTo(ctx, next)
	case !bytes.Equal(rec.Current, current):
		f.Log.Warn(
			"the controller signs with a key that this process does not have: it "+
				"rotated its key while the process was away; give it the key again",
			slog.String("controller_key", pki.FingerprintOf(rec.Current)),
			slog.String("has", pki.FingerprintOf(current)),
		)
	}
}

// takeNext keeps the next key of rec, or drops a next key that the record
// no longer has: a rotation that a later record replaced.
func (f Follower) takeNext(
	ctx context.Context,
	rec pki.ControllerKeyRecord,
	next ed25519.PublicKey,
) {
	if !rec.Rotating() {
		if len(next) == 0 {
			return
		}
		// The entry names the current key file, which stays: an entry of a
		// file that is gone is not sent.
		if err := f.change(ctx, "controller_key.next.drop", f.CurrentFile, "",
			func(context.Context) error {
				err := f.FS.Remove(f.NextFile)
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}

				return err
			},
		); err != nil {
			f.Log.Warn(
				"failed to remove the next controller key",
				slog.String("error", err.Error()),
			)

			return
		}
		f.Keys.SetNextControllerPublicKey(nil)

		return
	}
	if bytes.Equal(rec.Next, next) {
		return
	}
	if err := f.change(ctx, "controller_key.next.keep", f.NextFile,
		audit.Fingerprint(PEM(rec.Next)),
		func(ctx context.Context) error {
			return Write(ctx, f.FS, f.NextFile, rec.Next, f.Mode)
		},
	); err != nil {
		f.Log.Warn(
			"failed to keep the next controller key",
			slog.String("error", err.Error()),
		)

		return
	}
	f.Keys.SetNextControllerPublicKey(rec.Next)
	f.Log.Info(
		"the controller rotates its key: keeping its next key",
		slog.String("next", pki.FingerprintOf(rec.Next)),
	)
}

// switchTo makes next the controller key, after the controller switched to
// it.
func (f Follower) switchTo(
	ctx context.Context,
	next ed25519.PublicKey,
) {
	if err := f.change(ctx, "controller_key.switch", f.CurrentFile,
		audit.Fingerprint(PEM(next)),
		func(ctx context.Context) error {
			return Write(ctx, f.FS, f.CurrentFile, next, f.Mode)
		},
	); err != nil {
		f.Log.Warn(
			"failed to keep the controller's new key",
			slog.String("error", err.Error()),
		)

		return
	}
	f.Keys.RotateControllerKey(next)
	if err := f.FS.Remove(f.NextFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		f.Log.Warn(
			"failed to remove the next controller key",
			slog.String("error", err.Error()),
		)
	}
	f.Log.Info(
		"the controller switched to its new key",
		slog.String("controller_key", pki.FingerprintOf(next)),
	)
}

// change runs write in a span of action, with its audit entry of the system
// on the controller's key, and sends the entry when the follower has an
// audit log. The entry is keyed by path and fingerprint, the fingerprint of
// the file after the write, because a later rotation writes the file again.
// Neither the entry nor the span has the key.
func (f Follower) change(
	ctx context.Context,
	action string,
	path string,
	fingerprint string,
	write func(ctx context.Context) error,
) error {
	if err := f.Pending.Rewrite(ctx, action, path, fingerprint, action, "controller-key",
		"file="+path, write); err != nil {
		return err
	}
	f.Pending.Send(ctx, f.Audit)

	return nil
}

// ErrKeySize is a controller key that is not an Ed25519 public key.
var ErrKeySize = errors.New("the controller key is not an Ed25519 public key")

// Take keeps key as the only controller key, in CurrentFile: the key that
// a controller on a different host from NATS sends with its credential for
// one use, from the host with machineID. It removes the next key of an
// earlier controller, in NextFile. The follower then takes the records
// that key signed. The write has the span and the audit entry
// controller_key.take, with the fingerprint of the key and the machine,
// and never the key.
func (f Follower) Take(
	ctx context.Context,
	key ed25519.PublicKey,
	machineID string,
) error {
	if len(key) != ed25519.PublicKeySize {
		return ErrKeySize
	}
	if err := f.Pending.Rewrite(ctx, "controller_key.take", f.CurrentFile,
		audit.Fingerprint(PEM(key)), "controller_key.take", "controller-key",
		"file="+f.CurrentFile+" key="+pki.FingerprintOf(key)+" machine="+machineID,
		func(ctx context.Context) error {
			if err := Write(ctx, f.FS, f.CurrentFile, key, f.Mode); err != nil {
				return err
			}
			err := f.FS.Remove(f.NextFile)
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}

			return err
		}); err != nil {
		return err
	}
	f.Pending.Send(ctx, f.Audit)
	f.Keys.SetControllerPublicKey(key)
	f.Keys.SetNextControllerPublicKey(nil)

	return nil
}

// PEM is key as a PEM public key, the content of a key file.
func PEM(
	key ed25519.PublicKey,
) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "ED25519 PUBLIC KEY", Bytes: key})
}

// Write writes key to path as a PEM public key, with mode.
func Write(
	ctx context.Context,
	fsys avfs.VFS,
	path string,
	key ed25519.PublicKey,
	mode fs.FileMode,
) error {
	if err := atomicfile.Write(ctx, fsys, path, PEM(key), mode); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}

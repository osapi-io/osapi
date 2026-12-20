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
	"time"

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
	// TakeGrace is how long a next key that Take kept stays while no
	// signed record names a rotation, or 0 for a process that takes no
	// key, such as an agent.
	TakeGrace time.Duration
	// Now is the clock. Nil is time.Now.
	Now func() time.Time
}

// Load takes the key in CurrentFile when the process has another one or none,
// as osapi install and osapi cluster apply write the file, then the next key,
// as LoadNext does. A missing file is no key.
func (f Follower) Load(
	ctx context.Context,
) error {
	key, ok, err := f.read(f.CurrentFile)
	if err != nil || !ok {
		return err
	}
	if !bytes.Equal(key, f.Keys.ControllerPublicKey()) {
		if err := f.trust(ctx, key); err != nil {
			return fmt.Errorf("keep the trust of the controller key: %w", err)
		}
		f.Keys.SetControllerPublicKey(key)
	}

	return f.LoadNext()
}

// trust writes the audit entry controller_key.trust of key, with its
// fingerprint and never the key, one time for each key: a process that
// starts again has trustedFile, and writes none.
func (f Follower) trust(
	ctx context.Context,
	key ed25519.PublicKey,
) error {
	fingerprint := pki.FingerprintOf(key)
	if f.trusted() == fingerprint {
		return nil
	}
	if err := f.Pending.Rewrite(ctx, "controller_key.trust", f.trustedFile(),
		audit.Fingerprint([]byte(fingerprint)), "controller_key.trust", "controller-key",
		"file="+f.CurrentFile+" key="+fingerprint,
		func(ctx context.Context) error {
			return f.keepTrusted(ctx, key)
		},
	); err != nil {
		return err
	}
	f.Pending.Send(ctx, f.Audit)

	return nil
}

// trustedFile is the file of the fingerprint of the last key of CurrentFile
// that has an audit entry, beside CurrentFile.
func (f Follower) trustedFile() string {
	return f.CurrentFile + ".trusted"
}

// trusted is the fingerprint in trustedFile, or nothing.
func (f Follower) trusted() string {
	//nolint:errcheck // no file is no key with an entry: the trust writes one
	data, _ := avfs.ReadFile(f.FS, f.trustedFile())

	return string(data)
}

// keepTrusted keeps key as the last one of CurrentFile that has an entry.
func (f Follower) keepTrusted(
	ctx context.Context,
	key ed25519.PublicKey,
) error {
	return atomicfile.Write(ctx, f.FS, f.trustedFile(), []byte(pki.FingerprintOf(key)), f.Mode)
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
// that missed the whole rotation needs its key again, which is ErrKeyUnknown.
// An error is for the status of the loop that follows, which tries again.
func (f Follower) Follow(
	ctx context.Context,
) error {
	current := f.Keys.ControllerPublicKey()
	if len(current) == 0 {
		return nil
	}
	rec, ok, err := f.Record.ControllerKey(ctx)
	if err != nil {
		return fmt.Errorf("read the controller key record: %w", err)
	}
	if !ok {
		return nil
	}
	next := f.Keys.NextControllerPublicKey()
	switch {
	case bytes.Equal(rec.Current, current) && rec.SignedBy(current):
		return f.takeNext(ctx, rec, next)
	// A next key becomes current only after a rotation record that the
	// current key signs names it: a key that Take kept and no such record
	// named stays the next key.
	case len(next) > 0 && bytes.Equal(rec.Current, next) && rec.SignedBy(next) &&
		f.endorsed(next):
		return f.switchTo(ctx, next)
	case !bytes.Equal(rec.Current, current):
		return fmt.Errorf("%w: the controller has %s, the process has %s",
			ErrKeyUnknown, pki.FingerprintOf(rec.Current), pki.FingerprintOf(current))
	}

	return nil
}

// ErrKeyUnknown is a record of a controller key that the process does not
// have.
var ErrKeyUnknown = errors.New("the controller signs with a key that this process does not " +
	"have: it rotated its key while the process was away; give it the key again")

// takeNext keeps the next key of rec, or drops a next key that the record
// no longer has: a rotation that a later record replaced.
func (f Follower) takeNext(
	ctx context.Context,
	rec pki.ControllerKeyRecord,
	next ed25519.PublicKey,
) error {
	if !rec.Rotating() {
		if len(next) == 0 {
			return nil
		}
		// A key that a controller on another host sent can come before the
		// record of the rotation to it: it waits for the record, as long as
		// TakeGrace.
		if f.waits() {
			return nil
		}
		// The entry names the current key file, which stays: an entry of a
		// file that is gone is not sent.
		if err := f.change(ctx, "controller_key.next.drop", f.CurrentFile, "",
			func(context.Context) error {
				for _, file := range f.NextFiles() {
					if err := f.FS.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
						return err
					}
				}

				return nil
			},
		); err != nil {
			return fmt.Errorf("remove the next controller key: %w", err)
		}
		f.Keys.SetNextControllerPublicKey(nil)

		return nil
	}
	// A record that names a rotation ends the wait of a key that Take
	// kept: it names that key, or a different one, which replaces it. Each
	// way, the key that it names is endorsed.
	//nolint:errcheck // a time that stays only makes a later record with no rotation wait, at most TakeGrace
	_ = f.FS.Remove(f.takenFile())
	if bytes.Equal(rec.Next, next) {
		if f.endorsed(next) {
			return nil
		}
		// A key that Take kept, which the record names now: its
		// endorsement is a change of its own, with its entry.
		if err := f.change(ctx, "controller_key.next.endorse", f.endorsedFile(),
			audit.Fingerprint([]byte(pki.FingerprintOf(next))),
			func(ctx context.Context) error {
				return f.endorse(ctx, next)
			},
		); err != nil {
			return fmt.Errorf("keep the endorsement of the next controller key: %w", err)
		}

		return nil
	}
	if err := f.change(ctx, "controller_key.next.keep", f.NextFile,
		audit.Fingerprint(PEM(rec.Next)),
		func(ctx context.Context) error {
			if err := Write(ctx, f.FS, f.NextFile, rec.Next, f.Mode); err != nil {
				return err
			}

			return f.endorse(ctx, rec.Next)
		},
	); err != nil {
		return fmt.Errorf("keep the next controller key: %w", err)
	}
	f.Keys.SetNextControllerPublicKey(rec.Next)
	f.Log.Info(
		"the controller rotates its key: keeping its next key",
		slog.String("next", pki.FingerprintOf(rec.Next)),
	)

	return nil
}

// switchTo makes next the controller key, after the controller switched to
// it. A file of the next key that does not remove is an error after the switch.
func (f Follower) switchTo(
	ctx context.Context,
	next ed25519.PublicKey,
) error {
	if err := f.change(ctx, "controller_key.switch", f.CurrentFile,
		audit.Fingerprint(PEM(next)),
		func(ctx context.Context) error {
			// The switch has its own entry, so the next start writes none for
			// next. An agent, which does not read its file again, has no
			// trustedFile.
			if f.trusted() != "" {
				if err := f.keepTrusted(ctx, next); err != nil {
					return err
				}
			}

			return Write(ctx, f.FS, f.CurrentFile, next, f.Mode)
		},
	); err != nil {
		return fmt.Errorf("keep the controller's new key: %w", err)
	}
	f.Keys.RotateControllerKey(next)
	f.Log.Info(
		"the controller switched to its new key",
		slog.String("controller_key", pki.FingerprintOf(next)),
	)
	var errs []error
	for _, file := range []string{f.NextFile, f.endorsedFile()} {
		if err := f.FS.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove the next controller key: %w", err))
		}
	}

	return errors.Join(errs...)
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

// Take keeps key as the next controller key, in NextFile: the key that a
// controller on a different host from NATS sends with its credential for
// one use, from the host with machineID. It keeps the current key, and
// replaces a next key that NextFile had. The controller then moves to the
// key through the rotation of the controller's key, with a record that its
// current key signs. The write has the span and the audit entry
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
	if err := f.Pending.Rewrite(ctx, "controller_key.take", f.NextFile,
		audit.Fingerprint(PEM(key)), "controller_key.take", "controller-key",
		"file="+f.NextFile+" key="+pki.FingerprintOf(key)+" machine="+machineID,
		func(ctx context.Context) error {
			// The time goes first, so a key that did not write leaves no
			// time, and a key with no time is not on the disk.
			if err := atomicfile.Write(ctx, f.FS, f.takenFile(),
				[]byte(f.now().UTC().Format(time.RFC3339Nano)), f.Mode); err != nil {
				return err
			}
			if err := Write(ctx, f.FS, f.NextFile, key, f.Mode); err != nil {
				//nolint:errcheck // the take fails in any case; a time that stays keeps the stale next key at most TakeGrace
				_ = f.FS.Remove(f.takenFile())

				return err
			}

			return nil
		}); err != nil {
		return err
	}
	f.Pending.Send(ctx, f.Audit)
	f.Keys.SetNextControllerPublicKey(key)

	return nil
}

// NextFiles are the files of the next key: NextFile, and the two beside it.
func (f Follower) NextFiles() []string {
	return []string{f.NextFile, f.takenFile(), f.endorsedFile()}
}

// takenFile is the file of the time when Take kept the next key, beside
// NextFile.
func (f Follower) takenFile() string {
	return f.NextFile + ".taken"
}

// endorsedFile is the file of the fingerprint of the next key that a
// rotation record that the current key signs named, beside NextFile.
func (f Follower) endorsedFile() string {
	return f.NextFile + ".endorsed"
}

// endorse keeps next as the key that a rotation record that the current
// key signs named.
func (f Follower) endorse(
	ctx context.Context,
	next ed25519.PublicKey,
) error {
	return atomicfile.Write(ctx, f.FS, f.endorsedFile(), []byte(pki.FingerprintOf(next)), f.Mode)
}

// endorsed is whether a rotation record that the current key signs named
// next. No file, or the file of another key, is not.
func (f Follower) endorsed(
	next ed25519.PublicKey,
) bool {
	data, err := avfs.ReadFile(f.FS, f.endorsedFile())

	return err == nil && string(data) == pki.FingerprintOf(next)
}

// waits is whether the next key is one that Take kept less than TakeGrace
// ago, which waits for the record of the rotation to it.
func (f Follower) waits() bool {
	data, err := avfs.ReadFile(f.FS, f.takenFile())
	if err != nil {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, string(data))

	return err == nil && f.now().Before(at.Add(f.TakeGrace))
}

// now is the time of the clock of f.
func (f Follower) now() time.Time {
	if f.Now == nil {
		return time.Now()
	}

	return f.Now()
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

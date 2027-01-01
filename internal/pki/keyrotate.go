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

package pki

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"

	"github.com/osapi-io/osapi/internal/atomicfile"
)

// nextSuffix follows the prefix of the keys that a rotation makes before
// the controller takes them: agent.next.skey, agent.next.pub,
// agent.next.kkey and agent.next.epub.
const nextSuffix = ".next"

// replacedSuffix follows the prefix of the public key that KeepReplaced
// keeps: controller.replaced.pub.
const replacedSuffix = ".replaced.pub"

// ErrNoKeys is a Load of keys that are not on the host.
var ErrNoKeys = errors.New("the keys are not on this host")

// paths are the files of the manager's keys: the private and public signing
// key, and the encryption key.
func (m *Manager) paths() (string, string, string) {
	return m.pathsOf(m.keyPrefix)
}

// pathsOf are the files of the keys of prefix in the manager's directory.
func (m *Manager) pathsOf(
	prefix string,
) (string, string, string) {
	base := filepath.Join(m.keyDir, prefix)

	return base + signingKeySuffix, base + ".pub", base + encryptionKeySuffix
}

// moves are the renames of a Promote of the keys in from, in their order:
// the encryption key first and the public key last.
func (m *Manager) moves(
	fromPriv, fromPub, fromEkey string,
) [][2]string {
	toPriv, toPub, toEkey := m.paths()
	moves := [][2]string{{fromPriv, toPriv}, {fromPub, toPub}}
	if m.withEncryption {
		moves = append([][2]string{{fromEkey, toEkey}}, moves...)
	}

	return moves
}

// Load loads the manager's keys, which must be on the host: it makes none.
// A key that is missing is ErrNoKeys.
func (m *Manager) Load() error {
	pub, priv, ekey, epub, err := m.read()
	if err != nil {
		return err
	}
	m.set(pub, priv, ekey, epub)

	return nil
}

// read is the manager's keys on the host. The private key must be the pair
// of the public one: a rotation that is halfway through its renames is not
// a pair, and is an error.
func (m *Manager) read() (PublicKey, PrivateKey, EncryptionKey, string, error) {
	privPath, pubPath, ekeyPath := m.paths()
	want := []string{privPath, pubPath}
	if m.withEncryption {
		want = append(want, ekeyPath)
	}
	data := make([][]byte, 0, len(want))
	for _, p := range want {
		b, err := m.fs.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, nil, "", fmt.Errorf("%w: %s", ErrNoKeys, p)
		}
		if err != nil {
			return nil, nil, nil, "", fmt.Errorf("read key %s: %w", p, err)
		}
		data = append(data, b)
	}
	keys := &Manager{}
	if err := keys.loadKeys(privPath, data[0], pubPath, data[1]); err != nil {
		return nil, nil, nil, "", err
	}
	if pub, err := keys.privateKey.Public(); err != nil || !bytes.Equal(pub, keys.publicKey) {
		return nil, nil, nil, "", fmt.Errorf("%s is not the pair of %s", privPath, pubPath)
	}
	var ekey EncryptionKey
	var epub string
	if m.withEncryption {
		k, pub, err := ParseEncryptionKeyFile(data[2])
		if err != nil {
			return nil, nil, nil, "", fmt.Errorf("decode encryption key %s: %w", ekeyPath, err)
		}
		ekey, epub = k, pub
	}

	return keys.publicKey, keys.privateKey, ekey, epub, nil
}

// set makes pub, priv and ekey, whose public key is epub, the manager's
// keys.
func (m *Manager) set(
	pub PublicKey,
	priv PrivateKey,
	ekey EncryptionKey,
	epub string,
) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ekey != nil && m.encryptionKey != nil && !bytes.Equal(m.encryptionKey, ekey) {
		m.previousEncryptionKey = m.encryptionKey
	}
	m.publicKey, m.privateKey = pub, priv
	if ekey != nil {
		m.encryptionKey = ekey
		m.encryptionPublicKey = epub
	}
}

// Reload reads the manager's keys again, and reports whether they changed:
// a rotation replaced them while the process ran. The keys stay as they
// were when the files are not a whole set, such as during the renames of a
// rotation; a later Reload takes them.
func (m *Manager) Reload() (bool, error) {
	pub, priv, ekey, epub, err := m.read()
	if err != nil {
		return false, err
	}
	m.mu.RLock()
	same := bytes.Equal(pub, m.publicKey) &&
		(ekey == nil || bytes.Equal(m.encryptionKey, ekey))
	m.mu.RUnlock()
	if same {
		return false, nil
	}
	m.set(pub, priv, ekey, epub)

	return true, nil
}

// Next is the manager of the keys that a rotation makes, beside the
// manager's own: the ones that an earlier rotation made and the controller
// did not take, or new ones.
func (m *Manager) Next(
	ctx context.Context,
) (*Manager, error) {
	next := &Manager{
		mu:             &sync.RWMutex{},
		fs:             m.fs,
		keyDir:         m.keyDir,
		keyPrefix:      m.keyPrefix + nextSuffix,
		withEncryption: m.withEncryption,
		adminRead:      m.adminRead,
		holder:         m.holder,
	}
	if err := next.LoadOrGenerate(ctx); err != nil {
		return nil, err
	}

	return next, nil
}

// Promote moves the keys of next, from Next, in place of the manager's own,
// and loads them. The encryption key moves first and the public key last,
// so a Reload during the renames sees the old pair or the new one.
func (m *Manager) Promote(
	ctx context.Context,
	next *Manager,
) error {
	if m.holder != nil {
		if err := m.holder.Promote(ctx, m.keyPrefix, next.keyPrefix); err != nil {
			return err
		}
		m.set(next.PublicKey(), nil, nil, "")

		return nil
	}
	for _, mv := range m.moves(next.paths()) {
		if err := m.fs.Rename(mv[0], mv[1]); err != nil {
			return fmt.Errorf("move %s to %s: %w", mv[0], mv[1], err)
		}
	}
	m.set(next.PublicKey(), next.PrivateKey(), next.EncryptionKey(), next.EncryptionPublicKey())

	return m.promotePublicEncryptionKey(ctx)
}

// replacedPath is the file of the public key that KeepReplaced keeps.
func (m *Manager) replacedPath() string {
	return filepath.Join(m.keyDir, m.keyPrefix+replacedSuffix)
}

// KeepReplaced keeps the manager's public key on the host for Replaced,
// before a Promote replaces it. Only the controller keeps it: an agent
// compares no record with the key that it moved out.
func (m *Manager) KeepReplaced(
	ctx context.Context,
) error {
	if m.holder != nil {
		return m.holder.KeepReplaced(ctx, m.keyPrefix)
	}
	data := PublicKeyPEM(m.PublicKey())
	if err := atomicfile.Write(ctx, m.fs, m.replacedPath(), data, publicKeyMode); err != nil {
		return fmt.Errorf("keep the public key that the next one replaces: %w", err)
	}

	return nil
}

// Replaced is the public key that KeepReplaced kept, also after a restart,
// or nil when the host keeps none.
func (m *Manager) Replaced(
	ctx context.Context,
) (PublicKey, error) {
	if m.holder != nil {
		return m.holder.Replaced(ctx, m.keyPrefix)
	}
	path := m.replacedPath()
	data, err := m.fs.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read key %s: %w", path, err)
	}
	key, err := ParsePublicKeyPEM(data)
	if err != nil {
		return nil, fmt.Errorf("decode key %s: %w", path, err)
	}

	return key, nil
}

// ForgetReplaced removes the public key that Replaced gives.
func (m *Manager) ForgetReplaced(
	ctx context.Context,
) error {
	if m.holder != nil {
		return m.holder.ForgetReplaced(ctx, m.keyPrefix)
	}
	path := m.replacedPath()
	if err := m.fs.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", path, err)
	}

	return nil
}

// promotePublicEncryptionKey writes the public part of the manager's
// encryption key to {prefix}.epub, and removes the {prefix}.next.epub of
// the rotation. The renames of a Promote move only the private keys and the
// public signing key, and the fingerprint of the agent covers the public
// encryption key too: a stale epub gives a fingerprint that the controller
// does not have.
func (m *Manager) promotePublicEncryptionKey(
	ctx context.Context,
) error {
	if !m.withEncryption {
		return nil
	}
	if err := m.writeEncryptionPublicKey(ctx); err != nil {
		return err
	}
	next := filepath.Join(m.keyDir, m.keyPrefix+nextSuffix+EncryptionPublicKeySuffix)
	if err := m.fs.Remove(next); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", next, err)
	}

	return nil
}

// Resume finishes a Promote that stopped between its renames, as at a
// crash, and loads the keys: want is the public key of the next keys. It
// reports whether it moved a key. When no rename of a Promote is done, or
// each is, it does nothing.
//
// A Promote that stopped leaves the private key of one pair beside the
// public key of the other, and the manager signs with a key that its public
// key does not verify, so each signature fails until the renames finish.
func (m *Manager) Resume(
	ctx context.Context,
	want PublicKey,
) (bool, error) {
	if m.holder != nil {
		moved, err := m.holder.Resume(ctx, m.keyPrefix, want)
		if err != nil || !moved {
			return moved, err
		}

		return true, m.hold(ctx, false)
	}
	fromPriv, fromPub, fromEkey := m.pathsOf(m.keyPrefix + nextSuffix)
	moves := m.moves(fromPriv, fromPub, fromEkey)
	var left [][2]string
	for _, mv := range moves {
		_, err := m.fs.Stat(mv[0])
		if err == nil {
			left = append(left, mv)

			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("read key %s: %w", mv[0], err)
		}
		if len(left) > 0 {
			// A key that moved after one that did not: not a Promote.
			return false, nil
		}
	}
	if len(left) == 0 || len(left) == len(moves) {
		return false, nil
	}
	toPriv, toPub, _ := m.paths()
	privPath, pubPath := toPriv, toPub
	for _, mv := range left {
		switch mv[0] {
		case fromPriv:
			privPath = fromPriv
		case fromPub:
			pubPath = fromPub
		}
	}
	if !m.pairOf(privPath, pubPath, want) {
		return false, fmt.Errorf(
			"%s and %s are halfway through a rotation, and are not the pair of the next key",
			privPath, pubPath,
		)
	}
	for _, mv := range left {
		if err := m.fs.Rename(mv[0], mv[1]); err != nil {
			return false, fmt.Errorf("move %s to %s: %w", mv[0], mv[1], err)
		}
	}
	if err := m.Load(); err != nil {
		return true, err
	}

	return true, m.promotePublicEncryptionKey(ctx)
}

// ResumeNext is Resume for a host that keeps the next public key itself, as
// an agent does: the public key of the next keys is in its next public key
// file until the last rename of a Promote moves it. With no next public key
// file there is nothing to finish.
func (m *Manager) ResumeNext(
	ctx context.Context,
) (bool, error) {
	if m.holder != nil {
		moved, err := m.holder.ResumeNext(ctx, m.keyPrefix)
		if err != nil || !moved {
			return moved, err
		}

		return true, m.hold(ctx, false)
	}
	_, fromPub, _ := m.pathsOf(m.keyPrefix + nextSuffix)
	data, err := m.fs.ReadFile(fromPub)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read key %s: %w", fromPub, err)
	}
	want, err := ParsePublicKeyPEM(data)
	if err != nil {
		return false, fmt.Errorf("decode key %s: %w", fromPub, err)
	}

	return m.Resume(ctx, want)
}

// pairOf is whether the keys in privPath and pubPath are a pair, of want.
func (m *Manager) pairOf(
	privPath string,
	pubPath string,
	want PublicKey,
) bool {
	priv, err := m.fs.ReadFile(privPath)
	if err != nil {
		return false
	}
	pub, err := m.fs.ReadFile(pubPath)
	if err != nil {
		return false
	}
	keys := &Manager{}
	if err := keys.loadKeys(privPath, priv, pubPath, pub); err != nil {
		return false
	}

	derived, err := keys.privateKey.Public()

	return err == nil && bytes.Equal(keys.publicKey, want) && bytes.Equal(derived, want)
}

// Drop removes the manager's keys from the host: the keys of a rotation
// that the controller refused.
func (m *Manager) Drop(
	ctx context.Context,
) error {
	if m.holder != nil {
		return m.holder.Drop(ctx, m.keyPrefix)
	}
	privPath, pubPath, ekeyPath := m.paths()
	epubPath := filepath.Join(m.keyDir, m.keyPrefix+EncryptionPublicKeySuffix)
	for _, p := range []string{privPath, pubPath, ekeyPath, epubPath} {
		if err := m.fs.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}

	return nil
}

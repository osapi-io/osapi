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
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
)

const (
	// pemPublicKeyType is the PEM block of a public signing key: the suite
	// ID, then the public key of each part.
	pemPublicKeyType = "OSAPI PUBLIC KEY"

	// signingKeySuffix is the file of the private signing key, after the
	// prefix: the suite ID, then the seed of each part.
	signingKeySuffix = ".skey"

	// oldSigningKeySuffix is the file of the Ed25519 key that a process had
	// before the suite table.
	oldSigningKeySuffix = ".key"

	keyDirMode     = 0o700
	privateKeyMode = 0o600
	publicKeyMode  = 0o640
)

// generateKeyPairFn is the function used to generate signing keys.
// Overridable in tests via export_test.go.
var generateKeyPairFn = GenerateKey

// New creates a PKI Manager with the given filesystem, key directory path,
// and key prefix (e.g., "agent" or "controller"). The prefix determines
// the key filenames: {prefix}.skey and {prefix}.pub, and {prefix}.kkey when
// the manager has an encryption key (WithEncryptionKey).
func New(
	fs avfs.VFS,
	keyDir string,
	keyPrefix string,
	opts ...Option,
) *Manager {
	m := &Manager{
		mu:        &sync.RWMutex{},
		fs:        fs,
		keyDir:    keyDir,
		keyPrefix: keyPrefix,
	}
	for _, opt := range opts {
		opt(m)
	}

	return m
}

// LoadOrGenerate loads the signing key from disk, or generates and saves a
// new one in the suite of the process when neither file exists. A key file
// it cannot read, or one half of a pair, is an error rather than a reason to
// generate: a new key is not the one the controller accepted, so replacing it
// drops the host out of targeting until an operator enrolls it again. The
// Ed25519 key of a process from before the suite table, {prefix}.key, is
// replaced: the process makes a new key and removes it.
//
// A manager made WithEncryptionKey then loads or generates its encryption
// key by the same rules.
func (m *Manager) LoadOrGenerate(
	ctx context.Context,
) error {
	if m.holder != nil {
		return m.hold(ctx, true)
	}
	if err := m.loadOrGenerateSigningKey(ctx); err != nil {
		return err
	}

	if !m.withEncryption {
		return nil
	}

	return m.loadOrGenerateEncryptionKey(ctx)
}

// loadOrGenerateSigningKey loads or generates the signing key.
func (m *Manager) loadOrGenerateSigningKey(
	ctx context.Context,
) error {
	privPath, pubPath, _ := m.paths()
	oldPath := filepath.Join(m.keyDir, m.keyPrefix+oldSigningKeySuffix)

	privData, privErr := m.fs.ReadFile(privPath)
	pubData, pubErr := m.fs.ReadFile(pubPath)

	if privErr == nil && pubErr == nil {
		return m.loadKeys(privPath, privData, pubPath, pubData)
	}

	for _, f := range []struct {
		path string
		err  error
	}{{privPath, privErr}, {pubPath, pubErr}} {
		if f.err != nil && !errors.Is(f.err, fs.ErrNotExist) {
			return fmt.Errorf(
				"read key %s: %w; the agent does not replace a key it cannot read",
				f.path, f.err,
			)
		}
	}

	_, oldErr := m.fs.Stat(oldPath)
	if privErr == nil || (pubErr == nil && oldErr != nil) {
		return fmt.Errorf(
			"only one of %s and %s exists; the agent does not replace half a keypair",
			privPath, pubPath,
		)
	}

	pub, priv, err := generateKeyPairFn()
	if err != nil {
		return fmt.Errorf("generate keypair: %w", err)
	}

	m.publicKey = pub
	m.privateKey = priv

	if err := m.saveKeys(ctx, privPath, pubPath); err != nil {
		return err
	}
	if err := m.fs.Remove(oldPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the old signing key %s: %w", oldPath, err)
	}

	return nil
}

// PublicKey returns the public signing key.
func (m *Manager) PublicKey() PublicKey {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.publicKey
}

// PrivateKey returns the private signing key.
func (m *Manager) PrivateKey() PrivateKey {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.privateKey
}

// Fingerprint returns the SHA256 fingerprint of the manager's public keys
// in the format "SHA256:<hex>". A manager with an encryption key covers both
// keys (FingerprintOfKeys); one without covers the signing key alone.
// Returns an empty string if no public key is set.
func (m *Manager) Fingerprint() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.encryptionPublicKey != "" {
		return FingerprintOfKeys(m.publicKey, m.encryptionPublicKey)
	}

	return FingerprintOf(m.publicKey)
}

// FingerprintOf returns the SHA256 fingerprint of the given public key, with
// its suite ID, in the format "SHA256:<hex>". Returns an empty string when
// the key is empty, so a record without a key never reports a fingerprint.
//
// Callers that hold a bare public key rather than a Manager use this, which
// keeps one digest format across the codebase.
func FingerprintOf(
	pubKey PublicKey,
) string {
	if len(pubKey) == 0 {
		return ""
	}

	hash := sha256.Sum256(pubKey)

	return "SHA256:" + hex.EncodeToString(hash[:])
}

// Sign signs the given data with the manager's private key and returns
// the signature.
func (m *Manager) Sign(
	data []byte,
) []byte {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return Sign(m.privateKey, data)
}

// SetControllerPublicKey stores the controller's public key for
// verifying controller-signed messages.
func (m *Manager) SetControllerPublicKey(
	key PublicKey,
) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.controllerPubKey = key
}

// ControllerPublicKey returns the stored controller public key.
func (m *Manager) ControllerPublicKey() PublicKey {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.controllerPubKey
}

// ParsePublicKeyPEM parses a PEM-encoded public signing key. A key of a
// suite that the table does not have is an error that names its ID.
func ParsePublicKeyPEM(
	pemData []byte,
) (PublicKey, error) {
	block, _ := pem.Decode(pemData)
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}

	if block.Type != pemPublicKeyType {
		return nil, fmt.Errorf(
			"unexpected block type %q, expected %q",
			block.Type, pemPublicKeyType,
		)
	}

	if err := CheckPublicKey(block.Bytes); err != nil {
		return nil, err
	}

	return PublicKey(block.Bytes), nil
}

// PublicKeyPEM is pub as a PEM block, the form of a .pub file.
func PublicKeyPEM(
	pub PublicKey,
) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: pemPublicKeyType, Bytes: pub})
}

// loadKeys parses the private and public key data into the manager's key
// fields. A key of a suite that the table does not have, or of the wrong
// size, is an error that names the file.
func (m *Manager) loadKeys(
	privPath string,
	privData []byte,
	pubPath string,
	pubData []byte,
) error {
	priv := PrivateKey(privData)
	if _, err := priv.suiteOf(); err != nil {
		return fmt.Errorf("decode %s: %w", privPath, err)
	}

	pub, err := ParsePublicKeyPEM(pubData)
	if err != nil {
		return fmt.Errorf("decode %s: %w", pubPath, err)
	}

	// The two can be of different pairs: a rotation of the controller's key
	// that stopped between its renames leaves the next private key beside
	// the current public key, and keyrotation finishes the renames.
	m.privateKey = bytes.Clone(priv)
	m.publicKey = pub

	return nil
}

// saveKeys writes the private and public keys to disk, creating the key
// directory if needed. The write of the private key has the audit entry
// key.create.
func (m *Manager) saveKeys(
	ctx context.Context,
	privPath string,
	pubPath string,
) error {
	if err := m.fs.MkdirAll(m.keyDir, keyDirMode); err != nil {
		return fmt.Errorf("create key directory: %w", err)
	}

	alg := CurrentSuite().SignName()
	if s, err := m.privateKey.suiteOf(); err == nil {
		alg = s.SignName()
	}
	if err := m.makeKey(ctx, privPath, alg, func(ctx context.Context) error {
		return atomicfile.Write(ctx, m.fs, privPath, m.privateKey, m.privateMode())
	}); err != nil {
		return fmt.Errorf("write private key: %w", err)
	}

	if err := atomicfile.Write(
		ctx,
		m.fs,
		pubPath,
		PublicKeyPEM(m.publicKey),
		publicKeyMode,
	); err != nil {
		return fmt.Errorf("write public key: %w", err)
	}

	return nil
}

// makeKey runs write, which makes the key file path, through the Maker of
// the manager: the audit entry key.create, with the name of the key and its
// algorithm, and the span pki.key.create. Neither has the key.
func (m *Manager) makeKey(
	ctx context.Context,
	path string,
	algorithm string,
	write func(ctx context.Context) error,
) error {
	if m.maker == nil {
		return write(ctx)
	}

	return m.maker(ctx, "pki.key.create", path, "key.create", m.keyPrefix,
		"file="+path+" algorithm="+algorithm, write)
}

// privateMode is the mode of the private key: 0640 for a manager made
// WithAdminRead, and 0600 for any other.
func (m *Manager) privateMode() fs.FileMode {
	if m.adminRead {
		return publicKeyMode
	}

	return privateKeyMode
}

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
	"context"
	"crypto/ed25519"
	"crypto/rand"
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
	pemPrivateKeyType = "ED25519 PRIVATE KEY"
	pemPublicKeyType  = "ED25519 PUBLIC KEY"

	keyDirMode     = 0o700
	privateKeyMode = 0o600
	publicKeyMode  = 0o640
)

// generateKeyPairFn is the function used to generate Ed25519 keypairs.
// Overridable in tests via export_test.go.
var generateKeyPairFn = defaultGenerateKeyPair

// defaultGenerateKeyPair generates a new Ed25519 keypair using crypto/rand.
func defaultGenerateKeyPair() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	return ed25519.GenerateKey(rand.Reader)
}

// New creates a PKI Manager with the given filesystem, key directory path,
// and key prefix (e.g., "agent" or "controller"). The prefix determines
// the key filenames: {prefix}.key and {prefix}.pub, and {prefix}.ekey when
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

// LoadOrGenerate loads existing PEM-encoded Ed25519 keys from disk, or
// generates and saves a new keypair when neither file exists. A key file it
// cannot read, or one half of a pair, is an error rather than a reason to
// generate: a new key is not the one the controller accepted, so replacing it
// drops the host out of targeting until an operator enrolls it again.
//
// A manager made WithEncryptionKey then loads or generates its P-256 encryption key by
// the same rules.
func (m *Manager) LoadOrGenerate(
	ctx context.Context,
) error {
	if err := m.loadOrGenerateSigningKey(ctx); err != nil {
		return err
	}

	if !m.withEncryption {
		return nil
	}

	return m.loadOrGenerateEncryptionKey(ctx)
}

// loadOrGenerateSigningKey loads or generates the Ed25519 keypair.
func (m *Manager) loadOrGenerateSigningKey(
	ctx context.Context,
) error {
	privPath := filepath.Join(m.keyDir, m.keyPrefix+".key")
	pubPath := filepath.Join(m.keyDir, m.keyPrefix+".pub")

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

	if privErr == nil || pubErr == nil {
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

	return m.saveKeys(ctx, privPath, pubPath)
}

// PublicKey returns the Ed25519 public key.
func (m *Manager) PublicKey() ed25519.PublicKey {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.publicKey
}

// PrivateKey returns the Ed25519 private key.
func (m *Manager) PrivateKey() ed25519.PrivateKey {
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

// FingerprintOf returns the SHA256 fingerprint of the given public key in
// the format "SHA256:<hex>". Returns an empty string when the key is empty,
// so a record without a key never reports a fingerprint.
//
// Callers that hold a bare public key rather than a Manager use this, which
// keeps one digest format across the codebase.
func FingerprintOf(
	pubKey ed25519.PublicKey,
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

	return ed25519.Sign(m.privateKey, data)
}

// SetControllerPublicKey stores the controller's public key for
// verifying controller-signed messages.
func (m *Manager) SetControllerPublicKey(
	key ed25519.PublicKey,
) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.controllerPubKey = key
}

// ControllerPublicKey returns the stored controller public key.
func (m *Manager) ControllerPublicKey() ed25519.PublicKey {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.controllerPubKey
}

// ParsePublicKeyPEM parses a PEM-encoded Ed25519 public key.
func ParsePublicKeyPEM(
	pemData []byte,
) (ed25519.PublicKey, error) {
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

	if len(block.Bytes) != ed25519.PublicKeySize {
		return nil, fmt.Errorf(
			"public key is %d bytes, expected %d",
			len(block.Bytes), ed25519.PublicKeySize,
		)
	}

	return ed25519.PublicKey(block.Bytes), nil
}

// loadKeys parses PEM-encoded private and public key data into the
// manager's key fields. A key of the wrong size is an error that names the
// file: ed25519 panics on a wrong size.
func (m *Manager) loadKeys(
	privPath string,
	privData []byte,
	pubPath string,
	pubData []byte,
) error {
	privBlock, _ := pem.Decode(privData)
	if privBlock == nil {
		return fmt.Errorf("decode private key PEM: no valid block found")
	}

	if privBlock.Type != pemPrivateKeyType {
		return fmt.Errorf(
			"decode private key PEM: unexpected block type %q",
			privBlock.Type,
		)
	}

	pubBlock, _ := pem.Decode(pubData)
	if pubBlock == nil {
		return fmt.Errorf("decode public key PEM: no valid block found")
	}

	if pubBlock.Type != pemPublicKeyType {
		return fmt.Errorf(
			"decode public key PEM: unexpected block type %q",
			pubBlock.Type,
		)
	}

	if len(privBlock.Bytes) != ed25519.SeedSize {
		return fmt.Errorf(
			"private key %s is %d bytes, expected %d",
			privPath, len(privBlock.Bytes), ed25519.SeedSize,
		)
	}

	if len(pubBlock.Bytes) != ed25519.PublicKeySize {
		return fmt.Errorf(
			"public key %s is %d bytes, expected %d",
			pubPath, len(pubBlock.Bytes), ed25519.PublicKeySize,
		)
	}

	// The two can be of different pairs: a rotation of the controller's key
	// that stopped between its renames leaves the next private key beside
	// the current public key, and keyrotation finishes the renames.
	m.privateKey = ed25519.NewKeyFromSeed(privBlock.Bytes)
	m.publicKey = ed25519.PublicKey(pubBlock.Bytes)

	return nil
}

// saveKeys writes PEM-encoded private and public keys to disk,
// creating the key directory if needed.
func (m *Manager) saveKeys(
	ctx context.Context,
	privPath string,
	pubPath string,
) error {
	if err := m.fs.MkdirAll(m.keyDir, keyDirMode); err != nil {
		return fmt.Errorf("create key directory: %w", err)
	}

	privPEM := pem.EncodeToMemory(&pem.Block{
		Type:  pemPrivateKeyType,
		Bytes: m.privateKey.Seed(),
	})

	if err := atomicfile.Write(
		ctx,
		m.fs,
		privPath,
		privPEM,
		m.privateMode(),
	); err != nil {
		return fmt.Errorf("write private key: %w", err)
	}

	pubPEM := pem.EncodeToMemory(&pem.Block{
		Type:  pemPublicKeyType,
		Bytes: m.publicKey,
	})

	if err := atomicfile.Write(
		ctx,
		m.fs,
		pubPath,
		pubPEM,
		publicKeyMode,
	); err != nil {
		return fmt.Errorf("write public key: %w", err)
	}

	return nil
}

// privateMode is the mode of the private key: 0640 for a manager made
// WithAdminRead, and 0600 for any other.
func (m *Manager) privateMode() fs.FileMode {
	if m.adminRead {
		return publicKeyMode
	}

	return privateKeyMode
}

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
	"crypto/hpke"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/osapi-io/osapi/internal/atomicfile"
)

// The encryption key of an agent is a KEM key of its suite, which the seal
// of a job key uses with HPKE. Its private key is in {prefix}.kkey: the suite
// ID, then the seed of the key. Its public key, in the join request and the
// admission record, is EncryptionKeyEncoding of the suite ID and the public
// key.

// EncryptionKeyEncoding is the text form of a public encryption key.
var EncryptionKeyEncoding = base64.RawURLEncoding

// encryptionKeySuffix is the file of the encryption key, after the prefix.
const encryptionKeySuffix = ".kkey"

// EncryptionPublicKeySuffix is the file of the public part of the
// encryption key alone, after the prefix: EncryptionKeyEncoding of the
// key, which the agent writes with mode 0640. A person in the group of the
// key directory reads the fingerprint of the agent from it, without the
// private key.
const EncryptionPublicKeySuffix = ".epub"

// encryptionPublicKeyMode is the mode of the {prefix}.epub file.
const encryptionPublicKeyMode = 0o640

// oldEncryptionKeySuffixes are the files of the encryption keys that an
// agent had before: the P-256 key and the X25519 key. Its admission does not
// hold the new key, so the agent joins again.
var oldEncryptionKeySuffixes = []string{".ekey", ".xkey"}

// EncryptionKey is the private encryption key of an agent, as its file has
// it: the suite ID, then the seed of the KEM key of the suite.
type EncryptionKey []byte

// GenerateEncryptionKey makes an encryption key in the suite of the process.
func GenerateEncryptionKey() (EncryptionKey, error) {
	s := CurrentSuite()
	k, err := s.KEM.GenerateKey()
	if err != nil {
		return nil, err
	}
	seed, err := k.Bytes()
	if err != nil {
		return nil, err
	}

	return append(EncryptionKey{s.ID}, seed...), nil
}

// generateEncryptionKeyFn makes the encryption key. Overridable in tests via
// export_test.go.
var generateEncryptionKeyFn = GenerateEncryptionKey

// Open is the suite of k and its HPKE private key.
func (k EncryptionKey) Open() (*Suite, hpke.PrivateKey, error) {
	if len(k) == 0 {
		return nil, nil, errors.New("encryption key: empty")
	}
	s, err := SuiteByID(k[0])
	if err != nil {
		return nil, nil, fmt.Errorf("encryption key: %w", err)
	}
	if len(k) != 1+s.KEMSeedSize {
		return nil, nil, fmt.Errorf("encryption key: %d bytes, suite %s has %d",
			len(k), s.Name, 1+s.KEMSeedSize)
	}
	priv, err := s.KEM.NewPrivateKey(k[1:])
	if err != nil {
		return nil, nil, fmt.Errorf("encryption key: %w", err)
	}

	return s, priv, nil
}

// Public is the public key of k in EncryptionKeyEncoding.
func (k EncryptionKey) Public() (string, error) {
	s, priv, err := k.Open()
	if err != nil {
		return "", err
	}

	return publicOf(s, priv), nil
}

// publicOf is the public key of priv, of suite s, in EncryptionKeyEncoding.
func publicOf(
	s *Suite,
	priv hpke.PrivateKey,
) string {
	return EncryptionKeyEncoding.EncodeToString(append([]byte{s.ID}, priv.PublicKey().Bytes()...))
}

// EncryptionPublicKey returns the public encryption key in
// EncryptionKeyEncoding, or an empty string when the manager has none.
func (m *Manager) EncryptionPublicKey() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.encryptionPublicKey
}

// EncryptionKey returns the private encryption key, or nil when the manager
// has none.
func (m *Manager) EncryptionKey() EncryptionKey {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.encryptionKey
}

// PreviousEncryptionKey returns the encryption key that the last Reload
// replaced, or nil when no Reload replaced one.
func (m *Manager) PreviousEncryptionKey() EncryptionKey {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.previousEncryptionKey
}

// ParseEncryptionKey is the suite and the HPKE public key that key holds in
// EncryptionKeyEncoding. An ID that the suite table does not have is an
// error that names the ID.
func ParseEncryptionKey(
	key string,
) (*Suite, hpke.PublicKey, error) {
	raw, err := EncryptionKeyEncoding.DecodeString(key)
	if err != nil {
		return nil, nil, fmt.Errorf("encryption key: %w", err)
	}
	if len(raw) == 0 {
		return nil, nil, errors.New("encryption key: empty")
	}
	s, err := SuiteByID(raw[0])
	if err != nil {
		return nil, nil, fmt.Errorf("encryption key: %w", err)
	}
	pub, err := s.KEM.NewPublicKey(raw[1:])
	if err != nil {
		return nil, nil, fmt.Errorf("encryption key: %w", err)
	}

	return s, pub, nil
}

// ValidEncryptionKey reports whether key is a public encryption key of a
// suite of the table in EncryptionKeyEncoding.
func ValidEncryptionKey(
	key string,
) bool {
	_, _, err := ParseEncryptionKey(key)

	return err == nil
}

// FingerprintOfKeys returns the fingerprint that covers an agent's two public
// keys: the SHA-256 of the public signing key, then the public encryption
// key, each with its suite ID, as "SHA256:<hex>". An operator who admits it
// admits both keys and their suite. It is empty when the signing key is empty
// or the encryption key is not valid, so a record without both keys never
// reports a fingerprint that admits it.
func FingerprintOfKeys(
	signingKey PublicKey,
	encryptionKey string,
) string {
	raw, err := EncryptionKeyEncoding.DecodeString(encryptionKey)
	if len(signingKey) == 0 || err != nil || !ValidEncryptionKey(encryptionKey) {
		return ""
	}

	h := sha256.New()
	_, _ = h.Write(signingKey)
	_, _ = h.Write(raw)

	return "SHA256:" + hex.EncodeToString(h.Sum(nil))
}

// loadOrGenerateEncryptionKey loads the key from {prefix}.kkey, or makes and
// saves one when the file does not exist, and then removes the keys of an
// older agent, {prefix}.ekey and {prefix}.xkey. A file it cannot read or
// parse is an error, as for the signing key: a new key is not the admitted
// one.
func (m *Manager) loadOrGenerateEncryptionKey(
	ctx context.Context,
) error {
	path := filepath.Join(m.keyDir, m.keyPrefix+encryptionKeySuffix)

	data, err := m.fs.ReadFile(path)
	switch {
	case err == nil:
		if err := m.setEncryptionKey(path, data); err != nil {
			return err
		}

		return m.writeEncryptionPublicKey(ctx)
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf(
			"read key %s: %w; the agent does not replace a key it cannot read",
			path, err,
		)
	}

	key, err := generateEncryptionKeyFn()
	if err != nil {
		return fmt.Errorf("generate encryption key: %w", err)
	}
	s, priv, err := key.Open()
	if err != nil {
		return fmt.Errorf("generate encryption key: %w", err)
	}
	if err := m.fs.MkdirAll(m.keyDir, keyDirMode); err != nil {
		return fmt.Errorf("create key directory: %w", err)
	}
	if err := m.makeKey(ctx, path, s.SealName, func(ctx context.Context) error {
		return atomicfile.Write(ctx, m.fs, path, key, privateKeyMode)
	}); err != nil {
		return fmt.Errorf("write encryption key: %w", err)
	}
	for _, suffix := range oldEncryptionKeySuffixes {
		old := filepath.Join(m.keyDir, m.keyPrefix+suffix)
		if err := m.fs.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove the old encryption key %s: %w", old, err)
		}
	}
	m.encryptionKey, m.encryptionPublicKey = key, publicOf(s, priv)

	return m.writeEncryptionPublicKey(ctx)
}

// writeEncryptionPublicKey writes the public part of the encryption key to
// {prefix}.epub, with mode 0640. The agent writes it at each start, so an
// agent that made its key before the file existed writes it too.
func (m *Manager) writeEncryptionPublicKey(
	ctx context.Context,
) error {
	path := filepath.Join(m.keyDir, m.keyPrefix+EncryptionPublicKeySuffix)
	if err := atomicfile.Write(
		ctx,
		m.fs,
		path,
		[]byte(m.encryptionPublicKey+"\n"),
		encryptionPublicKeyMode,
	); err != nil {
		return fmt.Errorf("write the public encryption key %s: %w", path, err)
	}

	return nil
}

// ParseEncryptionPublicKeyFile is the public encryption key in data, the
// text of an {prefix}.epub file, in EncryptionKeyEncoding.
func ParseEncryptionPublicKeyFile(
	data []byte,
) (string, error) {
	key := strings.TrimSpace(string(data))
	if _, _, err := ParseEncryptionKey(key); err != nil {
		return "", err
	}

	return key, nil
}

// ParseEncryptionKeyFile is the encryption key in data, the content of an
// {prefix}.kkey file.
func ParseEncryptionKeyFile(
	data []byte,
) (EncryptionKey, string, error) {
	key := EncryptionKey(data)
	pub, err := key.Public()
	if err != nil {
		return nil, "", err
	}

	return key, pub, nil
}

// setEncryptionKey parses the content of a {prefix}.kkey file into the
// manager.
func (m *Manager) setEncryptionKey(
	path string,
	data []byte,
) error {
	key, pub, err := ParseEncryptionKeyFile(data)
	if err != nil {
		return fmt.Errorf("decode encryption key %s: %w", path, err)
	}
	m.encryptionKey = key
	m.encryptionPublicKey = pub

	return nil
}

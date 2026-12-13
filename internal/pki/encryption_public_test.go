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

package pki_test

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/fips140"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
)

type EncryptionPublicTestSuite struct {
	suite.Suite
}

func TestEncryptionPublicTestSuite(t *testing.T) {
	suite.Run(t, new(EncryptionPublicTestSuite))
}

func (s *EncryptionPublicTestSuite) TearDownSubTest() {
	pki.ResetEncryptionKeyFns()
}

// failOn makes a failfs over base that fails fn on a path, or the new path
// of a rename, with suffix, or,
// with no suffix, fails fn when it creates a file.
func failOn(
	base avfs.VFS,
	fn avfs.FnVFS,
	suffix string,
) avfs.VFS {
	vfs := failfs.New(base)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(
		_ avfs.VFSBase,
		got avfs.FnVFS,
		fp *failfs.FailParam,
	) error {
		switch {
		case got != fn:
			return nil
		case suffix == "" && fp.Flag&os.O_CREATE != 0:
			return errors.New("disk full")
		case suffix != "" &&
			(strings.HasSuffix(fp.Path, suffix) || strings.HasSuffix(fp.NewPath, suffix)):
			return errors.New("permission denied")
		}

		return nil
	})

	return vfs
}

// withSigningKey is a memfs that has an agent signing key and no
// encryption key.
func (s *EncryptionPublicTestSuite) withSigningKey() avfs.VFS {
	base := memfs.New()
	s.Require().NoError(pki.New(base, "/keys", "agent").LoadOrGenerate(context.Background()))

	return base
}

// pemOf is key as the PKCS #8 PEM block that the agent writes.
func (s *EncryptionPublicTestSuite) pemOf(
	key any,
) []byte {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	s.Require().NoError(err)

	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func (s *EncryptionPublicTestSuite) TestLoadOrGenerate() {
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	s.Require().NoError(err)
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	tests := []struct {
		name         string
		fs           func() avfs.VFS
		setupFn      func()
		wantContains string
		validateFunc func(m *pki.Manager, fs avfs.VFS)
	}{
		{
			name: "when no keys exist it makes both, and removes an old X25519 key",
			fs: func() avfs.VFS {
				base := s.withSigningKey()
				s.Require().NoError(base.WriteFile("/keys/agent.xkey", []byte("SXA..."), 0o600))

				return base
			},
			validateFunc: func(m *pki.Manager, fs avfs.VFS) {
				s.NotNil(m.EncryptionKey())
				s.True(pki.ValidEncryptionKey(m.EncryptionPublicKey()))
				data, err := fs.ReadFile("/keys/agent.ekey")
				s.Require().NoError(err)
				s.Contains(string(data), "BEGIN PRIVATE KEY")
				_, err = fs.Stat("/keys/agent.xkey")
				s.ErrorIs(err, os.ErrNotExist, "the X25519 key is gone")
				epub, err := fs.ReadFile("/keys/agent.epub")
				s.Require().NoError(err)
				s.Equal(m.EncryptionPublicKey()+"\n", string(epub))
				info, err := fs.Stat("/keys/agent.epub")
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o640), info.Mode().Perm())
			},
		},
		{
			name: "when the key exists with no public file it writes the public file",
			fs: func() avfs.VFS {
				base := s.withSigningKey()
				s.Require().NoError(pki.New(base, "/keys", "agent", pki.WithEncryptionKey()).
					LoadOrGenerate(context.Background()))
				s.Require().NoError(base.Remove("/keys/agent.epub"))

				return base
			},
			validateFunc: func(m *pki.Manager, fs avfs.VFS) {
				epub, err := fs.ReadFile("/keys/agent.epub")
				s.Require().NoError(err)
				got, err := pki.ParseEncryptionPublicKeyFile(epub)
				s.Require().NoError(err)
				s.Equal(m.EncryptionPublicKey(), got)
			},
		},
		{
			name:         "when the public key cannot be written",
			fs:           func() avfs.VFS { return failOn(s.withSigningKey(), avfs.FnRename, ".epub") },
			wantContains: "write the public encryption key /keys/agent.epub",
		},
		{
			name: "when the key exists and the public key cannot be written",
			fs: func() avfs.VFS {
				base := s.withSigningKey()
				s.Require().NoError(pki.New(base, "/keys", "agent", pki.WithEncryptionKey()).
					LoadOrGenerate(context.Background()))

				return failOn(base, avfs.FnRename, ".epub")
			},
			wantContains: "write the public encryption key /keys/agent.epub",
		},
		{
			name: "when the key exists it loads the same key",
			fs: func() avfs.VFS {
				base := s.withSigningKey()
				first := pki.New(base, "/keys", "agent", pki.WithEncryptionKey())
				s.Require().NoError(first.LoadOrGenerate(context.Background()))
				s.Require().NoError(base.WriteFile("/keys/first.pub",
					[]byte(first.EncryptionPublicKey()), 0o600))

				return base
			},
			validateFunc: func(m *pki.Manager, fs avfs.VFS) {
				want, err := fs.ReadFile("/keys/first.pub")
				s.Require().NoError(err)
				s.Equal(string(want), m.EncryptionPublicKey())
			},
		},
		{
			name:         "when the key file cannot be read it is not replaced",
			fs:           func() avfs.VFS { return failOn(s.withSigningKey(), avfs.FnReadFile, ".ekey") },
			wantContains: "does not replace a key it cannot read",
		},
		{
			name: "when the key file is not PEM",
			fs: func() avfs.VFS {
				base := s.withSigningKey()
				s.Require().NoError(base.WriteFile("/keys/agent.ekey", []byte("junk"), 0o600))

				return base
			},
			wantContains: "no PRIVATE KEY PEM block",
		},
		{
			name: "when the key file is not PKCS #8",
			fs: func() avfs.VFS {
				base := s.withSigningKey()
				s.Require().NoError(base.WriteFile("/keys/agent.ekey",
					pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("x")}), 0o600))

				return base
			},
			wantContains: "decode encryption key",
		},
		{
			name: "when the key file is a P-384 key",
			fs: func() avfs.VFS {
				base := s.withSigningKey()
				s.Require().NoError(base.WriteFile("/keys/agent.ekey", s.pemOf(p384), 0o600))

				return base
			},
			wantContains: "not a P-256 key",
		},
		{
			name: "when the key file is an Ed25519 key",
			fs: func() avfs.VFS {
				base := s.withSigningKey()
				s.Require().NoError(base.WriteFile("/keys/agent.ekey", s.pemOf(ed), 0o600))

				return base
			},
			wantContains: "not a P-256 key",
		},
		{
			name: "when making the key fails",
			fs:   s.withSigningKey,
			setupFn: func() {
				pki.SetGenerateEncryptionKeyFn(func() (*ecdh.PrivateKey, error) {
					return nil, errors.New("entropy exhausted")
				})
			},
			wantContains: "generate encryption key: entropy exhausted",
		},
		{
			name: "when encoding the key fails",
			fs:   s.withSigningKey,
			setupFn: func() {
				pki.SetMarshalEncryptionKeyFn(func(any) ([]byte, error) {
					return nil, errors.New("no encoding")
				})
			},
			wantContains: "encode encryption key: no encoding",
		},
		{
			name:         "when the key directory cannot be made",
			fs:           func() avfs.VFS { return failOn(s.withSigningKey(), avfs.FnMkdirAll, "/keys") },
			wantContains: "create key directory",
		},
		{
			name:         "when the key cannot be written",
			fs:           func() avfs.VFS { return failOn(s.withSigningKey(), avfs.FnOpenFile, "") },
			wantContains: "write encryption key",
		},
		{
			name:         "when the old X25519 key cannot be removed",
			fs:           func() avfs.VFS { return failOn(s.withSigningKey(), avfs.FnRemove, ".xkey") },
			wantContains: "remove the old encryption key",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setupFn != nil {
				tt.setupFn()
			}
			fs := tt.fs()
			m := pki.New(fs, "/keys", "agent", pki.WithEncryptionKey())
			err := m.LoadOrGenerate(context.Background())
			if tt.wantContains != "" {
				s.ErrorContains(err, tt.wantContains)

				return
			}
			s.Require().NoError(err)
			tt.validateFunc(m, fs)
		})
	}
}

func (s *EncryptionPublicTestSuite) TestFingerprintOfKeys() {
	sig, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	enc, err := ecdh.P256().GenerateKey(rand.Reader)
	s.Require().NoError(err)
	encPub := pki.EncodeEncryptionKey(enc.PublicKey())
	h := sha256.New()
	h.Write(sig)
	h.Write(enc.PublicKey().Bytes())

	tests := []struct {
		name         string
		sig          ed25519.PublicKey
		encPub       string
		validateFunc func(got string)
	}{
		{
			name:   "when both keys are set, it is the signing key, then the 65 bytes of the encryption key",
			sig:    sig,
			encPub: encPub,
			validateFunc: func(got string) {
				s.Equal("SHA256:"+hex.EncodeToString(h.Sum(nil)), got)
			},
		},
		{
			name:   "when there is no signing key, it is empty",
			encPub: encPub,
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name: "when there is no encryption key, it is empty",
			sig:  sig,
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name:   "when the encryption key is not one, it is empty",
			sig:    sig,
			encPub: "junk!",
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(pki.FingerprintOfKeys(tt.sig, tt.encPub))
		})
	}
}

func (s *EncryptionPublicTestSuite) TestParseEncryptionPublicKeyFile() {
	m := pki.New(s.withSigningKey(), "/keys", "agent", pki.WithEncryptionKey())
	s.Require().NoError(m.LoadOrGenerate(context.Background()))
	tests := []struct {
		name         string
		data         string
		validateFunc func(string, error)
	}{
		{
			name: "the key of the file, without its newline",
			data: m.EncryptionPublicKey() + "\n",
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal(m.EncryptionPublicKey(), got)
			},
		},
		{
			name: "a file that is not a key is an error",
			data: "junk",
			validateFunc: func(_ string, err error) {
				s.ErrorContains(err, "encryption key")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(pki.ParseEncryptionPublicKeyFile([]byte(tt.data)))
		})
	}
}

func (s *EncryptionPublicTestSuite) TestValidEncryptionKey() {
	enc, err := ecdh.P256().GenerateKey(rand.Reader)
	s.Require().NoError(err)
	var x *ecdh.PrivateKey
	fips140.WithoutEnforcement(func() { x, err = ecdh.X25519().GenerateKey(rand.Reader) })
	s.Require().NoError(err)

	isTrue := func(got bool) { s.True(got) }
	isFalse := func(got bool) { s.False(got) }

	tests := []struct {
		name         string
		key          string
		validateFunc func(got bool)
	}{
		{
			name:         "when it is a P-256 point, it is valid",
			key:          pki.EncodeEncryptionKey(enc.PublicKey()),
			validateFunc: isTrue,
		},
		{
			name:         "when it is empty, it is not valid",
			validateFunc: isFalse,
		},
		{
			name:         "when it is not base64, it is not valid",
			key:          "not base64!",
			validateFunc: isFalse,
		},
		{
			name:         "when it is an X25519 key, it is not a P-256 point",
			key:          pki.EncryptionKeyEncoding.EncodeToString(x.PublicKey().Bytes()),
			validateFunc: isFalse,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(pki.ValidEncryptionKey(tt.key))
		})
	}
}

func (s *EncryptionPublicTestSuite) TestFingerprint() {
	tests := []struct {
		name         string
		opts         []pki.Option
		validateFunc func(m *pki.Manager, fs avfs.VFS)
	}{
		{
			name: "when the manager has an encryption key, it covers both keys",
			opts: []pki.Option{pki.WithEncryptionKey()},
			validateFunc: func(m *pki.Manager, _ avfs.VFS) {
				s.Equal(
					pki.FingerprintOfKeys(m.PublicKey(), m.EncryptionPublicKey()),
					m.Fingerprint(),
				)
			},
		},
		{
			name: "when the manager has no encryption key, it covers the signing key",
			validateFunc: func(m *pki.Manager, fs avfs.VFS) {
				s.Empty(m.EncryptionPublicKey())
				s.Nil(m.EncryptionKey())
				s.Equal(pki.FingerprintOf(m.PublicKey()), m.Fingerprint())
				_, err := fs.Stat("/keys/agent.ekey")
				s.ErrorIs(err, os.ErrNotExist)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs := memfs.New()
			m := pki.New(fs, "/keys", "agent", tt.opts...)
			s.Require().NoError(m.LoadOrGenerate(context.Background()))
			tt.validateFunc(m, fs)
		})
	}
}

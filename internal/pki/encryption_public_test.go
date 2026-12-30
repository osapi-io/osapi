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
	"bytes"
	"context"
	"crypto/hpke"
	"crypto/sha256"
	"encoding/hex"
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
	s.Require().NoError(pki.UseSuite("hybrid"))
}

func (s *EncryptionPublicTestSuite) TearDownTest() {
	pki.ResetSuites()
}

// keyKEM is a KEM whose GenerateKey gives back key and err.
type keyKEM struct {
	hpke.KEM
	key hpke.PrivateKey
	err error
}

func (k keyKEM) GenerateKey() (hpke.PrivateKey, error) {
	return k.key, k.err
}

// seedless is a KEM key that does not give its seed.
type seedless struct {
	hpke.PrivateKey
}

func (seedless) Bytes() ([]byte, error) {
	return nil, errors.New("no seed")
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

// withKeyFile is withSigningKey with data in agent.kkey.
func (s *EncryptionPublicTestSuite) withKeyFile(
	data []byte,
) func() avfs.VFS {
	return func() avfs.VFS {
		base := s.withSigningKey()
		s.Require().NoError(base.WriteFile("/keys/agent.kkey", data, 0o600))

		return base
	}
}

func (s *EncryptionPublicTestSuite) TestLoadOrGenerate() {
	tests := []struct {
		name         string
		fs           func() avfs.VFS
		setupFn      func()
		wantContains string
		validateFunc func(m *pki.Manager, fs avfs.VFS)
	}{
		{
			name: "when no keys exist it makes both, and removes the old P-256 and X25519 keys",
			fs: func() avfs.VFS {
				base := s.withSigningKey()
				s.Require().NoError(base.WriteFile("/keys/agent.ekey", []byte("PEM"), 0o600))
				s.Require().NoError(base.WriteFile("/keys/agent.xkey", []byte("SXA..."), 0o600))

				return base
			},
			validateFunc: func(m *pki.Manager, fs avfs.VFS) {
				s.NotNil(m.EncryptionKey())
				s.True(pki.ValidEncryptionKey(m.EncryptionPublicKey()))
				data, err := fs.ReadFile("/keys/agent.kkey")
				s.Require().NoError(err)
				s.Len(data, 33)
				s.Equal(byte(1), data[0])
				for _, old := range []string{"/keys/agent.ekey", "/keys/agent.xkey"} {
					_, err = fs.Stat(old)
					s.ErrorIs(err, os.ErrNotExist)
				}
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
			fs:           func() avfs.VFS { return failOn(s.withSigningKey(), avfs.FnReadFile, ".kkey") },
			wantContains: "does not replace a key it cannot read",
		},
		{
			name:         "when the key file is empty",
			fs:           s.withKeyFile(nil),
			wantContains: "decode encryption key /keys/agent.kkey: encryption key: empty",
		},
		{
			name:         "when the key file has a suite ID that the table does not have",
			fs:           s.withKeyFile(append([]byte{7}, make([]byte, 32)...)),
			wantContains: "encryption key: unknown suite ID 7",
		},
		{
			name:         "when the key file is not the size of its suite",
			fs:           s.withKeyFile([]byte{1, 2, 3}),
			wantContains: "encryption key: 3 bytes, suite hybrid has 33",
		},
		{
			name: "when making the key fails",
			fs:   s.withSigningKey,
			setupFn: func() {
				pki.SetGenerateEncryptionKeyFn(func() (pki.EncryptionKey, error) {
					return nil, errors.New("entropy exhausted")
				})
			},
			wantContains: "generate encryption key: entropy exhausted",
		},
		{
			name: "when the key that it makes is not of a suite of the table",
			fs:   s.withSigningKey,
			setupFn: func() {
				pki.SetGenerateEncryptionKeyFn(func() (pki.EncryptionKey, error) {
					return pki.EncryptionKey{7}, nil
				})
			},
			wantContains: "generate encryption key: encryption key: unknown suite ID 7",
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
	sig, _, err := pki.GenerateKey()
	s.Require().NoError(err)
	enc, err := pki.GenerateEncryptionKey()
	s.Require().NoError(err)
	encPub, err := enc.Public()
	s.Require().NoError(err)
	raw, err := pki.EncryptionKeyEncoding.DecodeString(encPub)
	s.Require().NoError(err)
	h := sha256.New()
	h.Write(sig)
	h.Write(raw)

	tests := []struct {
		name         string
		sig          pki.PublicKey
		encPub       string
		validateFunc func(got string)
	}{
		{
			name:   "when both keys are set, it is the signing key, then the encryption key, each with its suite ID",
			sig:    sig,
			encPub: encPub,
			validateFunc: func(got string) {
				s.Len(sig, 1985)
				s.Len(raw, 1250)
				s.Equal(byte(1), raw[0])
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

func (s *EncryptionPublicTestSuite) TestParseEncryptionKey() {
	enc, err := pki.GenerateEncryptionKey()
	s.Require().NoError(err)
	pub, err := enc.Public()
	s.Require().NoError(err)
	raw, err := pki.EncryptionKeyEncoding.DecodeString(pub)
	s.Require().NoError(err)
	encode := pki.EncryptionKeyEncoding.EncodeToString

	tests := []struct {
		name         string
		key          string
		wantContains string
	}{
		{
			name: "when it is a key of a suite of the table, it is valid",
			key:  pub,
		},
		{
			name:         "when it is empty, it is not valid",
			wantContains: "encryption key: empty",
		},
		{
			name:         "when it is not base64, it is not valid",
			key:          "not base64!",
			wantContains: "encryption key: illegal base64",
		},
		{
			name:         "when its suite ID is not in the table, the error names the ID",
			key:          encode(append([]byte{7}, raw[1:]...)),
			wantContains: "encryption key: unknown suite ID 7",
		},
		{
			name:         "when it is not the size of its suite, it is not valid",
			key:          encode(raw[:65]),
			wantContains: "encryption key:",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			suite, got, err := pki.ParseEncryptionKey(tt.key)
			s.Equal(tt.wantContains == "", pki.ValidEncryptionKey(tt.key))
			if tt.wantContains != "" {
				s.ErrorContains(err, tt.wantContains)

				return
			}
			s.Require().NoError(err)
			s.Equal("hybrid", suite.Name)
			s.Equal(raw[1:], got.Bytes())
		})
	}
}

func (s *EncryptionPublicTestSuite) TestGenerateEncryptionKey() {
	kem := pki.Hybrid().KEM
	seeded, err := kem.GenerateKey()
	s.Require().NoError(err)
	pki.AddSuite(pki.Suite{ID: 3, Name: "no-key", KEM: keyKEM{KEM: kem, err: errors.New("no key")}})
	pki.AddSuite(pki.Suite{ID: 4, Name: "no-seed", KEM: keyKEM{KEM: kem, key: seedless{seeded}}})

	tests := []struct {
		name         string
		suite        string
		validateFunc func(key pki.EncryptionKey, err error)
	}{
		{
			name:  "it is a key of the suite of the process",
			suite: "hybrid",
			validateFunc: func(key pki.EncryptionKey, err error) {
				s.Require().NoError(err)
				suite, _, err := key.Open()
				s.Require().NoError(err)
				s.Equal(byte(1), suite.ID)
			},
		},
		{
			name:  "when the KEM makes no key, there is no key",
			suite: "no-key",
			validateFunc: func(key pki.EncryptionKey, err error) {
				s.EqualError(err, "no key")
				s.Nil(key)
			},
		},
		{
			name:  "when the key of the KEM gives no seed, there is no key",
			suite: "no-seed",
			validateFunc: func(key pki.EncryptionKey, err error) {
				s.EqualError(err, "no seed")
				s.Nil(key)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().NoError(pki.UseSuite(tt.suite))
			tt.validateFunc(pki.GenerateEncryptionKey())
		})
	}
}

func (s *EncryptionPublicTestSuite) TestEncryptionKeyOpen() {
	enc, err := pki.GenerateEncryptionKey()
	s.Require().NoError(err)
	pki.AddSuite(pki.Suite{ID: 3, Name: "short-seed", KEM: hpke.MLKEM768P256(), KEMSeedSize: 16})

	tests := []struct {
		name         string
		key          pki.EncryptionKey
		wantContains string
	}{
		{
			name: "when it is a key of a suite of the table, it opens",
			key:  enc,
		},
		{
			name:         "when its suite ID is not in the table, the error names the ID",
			key:          append(pki.EncryptionKey{9}, enc[1:]...),
			wantContains: "encryption key: unknown suite ID 9",
		},
		{
			name:         "when it is empty",
			wantContains: "encryption key: empty",
		},
		{
			name:         "when the KEM of its suite refuses its seed",
			key:          append(pki.EncryptionKey{3}, make([]byte, 16)...),
			wantContains: "encryption key: hpke: invalid hybrid KEM secret length",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			suite, priv, err := tt.key.Open()
			_, pubErr := tt.key.Public()
			if tt.wantContains != "" {
				s.ErrorContains(err, tt.wantContains)
				s.ErrorContains(pubErr, tt.wantContains)

				return
			}
			s.Require().NoError(err)
			s.Require().NoError(pubErr)
			s.Equal(byte(1), suite.ID)
			seed, err := priv.Bytes()
			s.Require().NoError(err)
			s.True(bytes.Equal(enc[1:], seed))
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
				_, err := fs.Stat("/keys/agent.kkey")
				s.ErrorIs(err, os.ErrNotExist)
				s.True(strings.HasPrefix(m.Fingerprint(), "SHA256:"))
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

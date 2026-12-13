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
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/pki"
)

type KeypairPublicTestSuite struct {
	suite.Suite
}

func (suite *KeypairPublicTestSuite) TearDownSubTest() {
	pki.ResetGenerateKeyPairFn()
}

func (suite *KeypairPublicTestSuite) TestLoadOrGenerate() {
	// written is the file system of the row that checks the modes of the
	// files that LoadOrGenerate writes.
	written := memfs.New()
	// Each row runs in a span of the caller, and recorder has the spans of
	// the key writes, so a row can check that they join the caller's trace.
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer otel.SetTracerProvider(previous)
	var caller trace.Span
	tests := []struct {
		name         string
		setup        func(m *pki.Manager)
		setupFn      func()
		wantErr      bool
		wantContains string
		validateFunc func(m *pki.Manager)
	}{
		{
			name:  "when no keys exist generates new keypair",
			setup: func(_ *pki.Manager) {},
			validateFunc: func(m *pki.Manager) {
				assert.Len(suite.T(), m.PublicKey(), ed25519.PublicKeySize)
				assert.Len(suite.T(), m.PrivateKey(), ed25519.PrivateKeySize)
			},
		},
		{
			name: "when it generates, the private key is 0600 and the public key 0640",
			setup: func(m *pki.Manager) {
				*m = *pki.New(written, "/keys", "agent")
			},
			validateFunc: func(_ *pki.Manager) {
				key, err := written.Stat("/keys/agent.key")
				require.NoError(suite.T(), err)
				assert.Equal(suite.T(), os.FileMode(0o600), key.Mode().Perm())
				pub, err := written.Stat("/keys/agent.pub")
				require.NoError(suite.T(), err)
				assert.Equal(suite.T(), os.FileMode(0o640), pub.Mode().Perm())
			},
		},
		{
			name: "when it generates with WithAdminRead, the private key is 0640 too",
			setup: func(m *pki.Manager) {
				*m = *pki.New(written, "/admin", "controller", pki.WithAdminRead())
			},
			validateFunc: func(_ *pki.Manager) {
				key, err := written.Stat("/admin/controller.key")
				require.NoError(suite.T(), err)
				assert.Equal(suite.T(), os.FileMode(0o640), key.Mode().Perm())
				pub, err := written.Stat("/admin/controller.pub")
				require.NoError(suite.T(), err)
				assert.Equal(suite.T(), os.FileMode(0o640), pub.Mode().Perm())
			},
		},
		{
			name: "when it generates, each key write is a span in the trace of the caller",
			setup: func(m *pki.Manager) {
				*m = *pki.New(memfs.New(), "/keys", "agent", pki.WithEncryptionKey())
			},
			validateFunc: func(_ *pki.Manager) {
				var writes []string
				for _, span := range recorder.Ended() {
					if span.Name() == "file.write" &&
						span.SpanContext().TraceID() == caller.SpanContext().TraceID() {
						for _, kv := range span.Attributes() {
							if kv.Key == "file.path" {
								writes = append(writes, kv.Value.AsString())
							}
						}
					}
				}
				assert.ElementsMatch(suite.T(), []string{
					"/keys/agent.key",
					"/keys/agent.pub",
					"/keys/agent.ekey",
					"/keys/agent.epub",
				}, writes)
			},
		},
		{
			name: "when valid keys exist loads from disk",
			setup: func(m *pki.Manager) {
				// Generate and save first.
				err := m.LoadOrGenerate(context.Background())
				require.NoError(suite.T(), err)
			},
			validateFunc: func(m *pki.Manager) {
				assert.Len(suite.T(), m.PublicKey(), ed25519.PublicKeySize)
				assert.Len(suite.T(), m.PrivateKey(), ed25519.PrivateKeySize)
			},
		},
		{
			name:  "when generate keypair fails",
			setup: func(_ *pki.Manager) {},
			setupFn: func() {
				pki.SetGenerateKeyPairFn(func() (ed25519.PublicKey, ed25519.PrivateKey, error) {
					return nil, nil, fmt.Errorf("entropy exhausted")
				})
			},
			wantErr:      true,
			wantContains: "generate keypair",
		},
		{
			name: "when private key PEM is invalid",
			setup: func(m *pki.Manager) {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))
				suite.Require().NoError(fs.WriteFile("/keys/agent.key", []byte("not a pem"), 0o600))
				pubKey, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				pubPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PUBLIC KEY",
					Bytes: pubKey,
				})
				suite.Require().NoError(fs.WriteFile("/keys/agent.pub", pubPEM, 0o644))
				*m = *pki.New(fs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "decode private key PEM",
		},
		{
			name: "when public key PEM is invalid",
			setup: func(m *pki.Manager) {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))
				_, privKey, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				privPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PRIVATE KEY",
					Bytes: privKey.Seed(),
				})
				suite.Require().NoError(fs.WriteFile("/keys/agent.key", privPEM, 0o600))
				suite.Require().NoError(fs.WriteFile("/keys/agent.pub", []byte("not a pem"), 0o644))
				*m = *pki.New(fs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "decode public key PEM",
		},
		{
			name: "when the private key is not a seed of 32 bytes",
			setup: func(m *pki.Manager) {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))
				pubKey, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				suite.Require().
					NoError(fs.WriteFile("/keys/agent.key", pem.EncodeToMemory(&pem.Block{
						Type:  "ED25519 PRIVATE KEY",
						Bytes: []byte("short"),
					}), 0o600))
				suite.Require().
					NoError(fs.WriteFile("/keys/agent.pub", pem.EncodeToMemory(&pem.Block{
						Type:  "ED25519 PUBLIC KEY",
						Bytes: pubKey,
					}), 0o644))
				*m = *pki.New(fs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "private key /keys/agent.key is 5 bytes, expected 32",
		},
		{
			name: "when the public key is not 32 bytes",
			setup: func(m *pki.Manager) {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))
				_, privKey, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				suite.Require().
					NoError(fs.WriteFile("/keys/agent.key", pem.EncodeToMemory(&pem.Block{
						Type:  "ED25519 PRIVATE KEY",
						Bytes: privKey.Seed(),
					}), 0o600))
				suite.Require().
					NoError(fs.WriteFile("/keys/agent.pub", pem.EncodeToMemory(&pem.Block{
						Type:  "ED25519 PUBLIC KEY",
						Bytes: []byte("short"),
					}), 0o644))
				*m = *pki.New(fs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "public key /keys/agent.pub is 5 bytes, expected 32",
		},
		{
			name: "when private key PEM has wrong block type",
			setup: func(m *pki.Manager) {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))
				_, privKey, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				privPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "RSA PRIVATE KEY",
					Bytes: privKey.Seed(),
				})
				pubKey := privKey.Public().(ed25519.PublicKey)
				pubPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PUBLIC KEY",
					Bytes: pubKey,
				})
				suite.Require().NoError(fs.WriteFile("/keys/agent.key", privPEM, 0o600))
				suite.Require().NoError(fs.WriteFile("/keys/agent.pub", pubPEM, 0o644))
				*m = *pki.New(fs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "unexpected block type",
		},
		{
			name: "when public key PEM has wrong block type",
			setup: func(m *pki.Manager) {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))
				_, privKey, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				privPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PRIVATE KEY",
					Bytes: privKey.Seed(),
				})
				pubKey := privKey.Public().(ed25519.PublicKey)
				pubPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "RSA PUBLIC KEY",
					Bytes: pubKey,
				})
				suite.Require().NoError(fs.WriteFile("/keys/agent.key", privPEM, 0o600))
				suite.Require().NoError(fs.WriteFile("/keys/agent.pub", pubPEM, 0o644))
				*m = *pki.New(fs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "unexpected block type",
		},
		{
			// The agent switched to a user that cannot read the key. A new key
			// would not be the one the controller accepted, so the host would
			// drop out of targeting with no error at the agent.
			name: "when the private key cannot be read it is not replaced",
			setup: func(m *pki.Manager) {
				base := memfs.New()
				seed := pki.New(base, "/keys", "agent")
				require.NoError(suite.T(), seed.LoadOrGenerate(context.Background()))
				vfs := failfs.New(base)
				suite.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					fp *failfs.FailParam,
				) error {
					if fn == avfs.FnReadFile && strings.HasSuffix(fp.Path, ".key") {
						return errors.New("permission denied")
					}
					return nil
				}))
				*m = *pki.New(vfs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "does not replace a key it cannot read",
		},
		{
			name: "when only the private key exists it is not replaced",
			setup: func(m *pki.Manager) {
				base := memfs.New()
				seed := pki.New(base, "/keys", "agent")
				require.NoError(suite.T(), seed.LoadOrGenerate(context.Background()))
				require.NoError(suite.T(), base.Remove("/keys/agent.pub"))
				*m = *pki.New(base, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "half a keypair",
		},
		{
			name: "when key directory creation fails",
			setup: func(m *pki.Manager) {
				vfs := failfs.New(memfs.New())
				suite.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					_ *failfs.FailParam,
				) error {
					if fn == avfs.FnMkdirAll {
						return errors.New("permission denied")
					}
					return nil
				}))
				*m = *pki.New(vfs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "create key directory",
		},
		{
			name: "when writing private key fails",
			setup: func(m *pki.Manager) {
				vfs := failfs.New(memfs.New())
				suite.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					fp *failfs.FailParam,
				) error {
					if fn == avfs.FnOpenFile && fp.Flag&os.O_CREATE != 0 {
						return errors.New("disk full")
					}
					return nil
				}))
				*m = *pki.New(vfs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "write private key",
		},
		{
			name: "when writing public key fails",
			setup: func(m *pki.Manager) {
				vfs := failfs.New(memfs.New())
				suite.Require().NoError(vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					fp *failfs.FailParam,
				) error {
					if fn == avfs.FnOpenFile && fp.Flag&os.O_CREATE != 0 {
						// Let the private key write succeed, then fail
						// for the public key.
						if strings.Contains(fp.Path, ".pub") {
							return errors.New("disk full")
						}
					}
					return nil
				}))
				*m = *pki.New(vfs, "/keys", "agent")
			},
			wantErr:      true,
			wantContains: "write public key",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			fs := memfs.New()
			m := pki.New(fs, "/keys", "agent")

			tc.setup(m)
			if tc.setupFn != nil {
				tc.setupFn()
			}

			ctx, span := tp.Tracer("test").Start(context.Background(), "caller")
			caller = span
			err := m.LoadOrGenerate(ctx)
			span.End()

			if tc.wantErr {
				require.Error(suite.T(), err)
				assert.Contains(suite.T(), err.Error(), tc.wantContains)
			} else {
				require.NoError(suite.T(), err)
				if tc.validateFunc != nil {
					tc.validateFunc(m)
				}
			}
		})
	}

	roundTripTests := []struct {
		name         string
		validateFunc func(original, loaded *pki.Manager)
	}{
		{
			name: "when keys are saved and reloaded they match",
			validateFunc: func(original, loaded *pki.Manager) {
				assert.Equal(suite.T(), original.PublicKey(), loaded.PublicKey())
				assert.Equal(suite.T(), original.PrivateKey(), loaded.PrivateKey())
			},
		},
	}

	for _, tc := range roundTripTests {
		suite.Run(tc.name, func() {
			fs := memfs.New()

			original := pki.New(fs, "/keys", "agent")
			err := original.LoadOrGenerate(context.Background())
			require.NoError(suite.T(), err)

			loaded := pki.New(fs, "/keys", "agent")
			err = loaded.LoadOrGenerate(context.Background())
			require.NoError(suite.T(), err)

			tc.validateFunc(original, loaded)
		})
	}
}

func (suite *KeypairPublicTestSuite) TestSign() {
	tests := []struct {
		name         string
		data         []byte
		tamper       bool
		validateFunc func(bool)
	}{
		{
			name: "when data is signed and verified",
			data: []byte("hello world"),
			validateFunc: func(got bool) {
				assert.Equal(suite.T(), true, got)
			},
		},
		{
			name:   "when data is tampered after signing",
			data:   []byte("hello world"),
			tamper: true,
			validateFunc: func(got bool) {
				assert.Equal(suite.T(), false, got)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			fs := memfs.New()
			m := pki.New(fs, "/keys", "agent")
			err := m.LoadOrGenerate(context.Background())
			require.NoError(suite.T(), err)

			sig := m.Sign(tc.data)

			verifyData := tc.data
			if tc.tamper {
				verifyData = []byte("tampered data")
			}

			got := ed25519.Verify(m.PublicKey(), verifyData, sig)
			tc.validateFunc(got)
		})
	}
}

func (suite *KeypairPublicTestSuite) TestFingerprint() {
	tests := []struct {
		name         string
		setup        func() *pki.Manager
		wantEmpty    bool
		wantPrefix   string
		validateFunc func(fp string)
	}{
		{
			name: "when public key is set returns SHA256 fingerprint",
			setup: func() *pki.Manager {
				fs := memfs.New()
				m := pki.New(fs, "/keys", "agent")
				suite.Require().NoError(m.LoadOrGenerate(context.Background()))
				return m
			},
			wantPrefix: "SHA256:",
			validateFunc: func(fp string) {
				// SHA256: prefix + 64 hex chars.
				assert.True(suite.T(), strings.HasPrefix(fp, "SHA256:"))
				hexPart := strings.TrimPrefix(fp, "SHA256:")
				assert.Len(suite.T(), hexPart, 64)
			},
		},
		{
			name: "when public key is empty returns empty string",
			setup: func() *pki.Manager {
				fs := memfs.New()
				return pki.New(fs, "/keys", "agent")
			},
			wantEmpty: true,
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			m := tc.setup()
			got := m.Fingerprint()

			if tc.wantEmpty {
				assert.Empty(suite.T(), got)
			} else if tc.validateFunc != nil {
				tc.validateFunc(got)
			}
		})
	}
}

func (suite *KeypairPublicTestSuite) TestControllerPublicKey() {
	tests := []struct {
		name         string
		setKey       ed25519.PublicKey
		validateFunc func(m *pki.Manager)
	}{
		{
			name: "when controller key is not set returns nil",
			validateFunc: func(m *pki.Manager) {
				assert.Nil(suite.T(), m.ControllerPublicKey())
			},
		},
		{
			name: "when controller key is set returns the key",
			setKey: func() ed25519.PublicKey {
				pub, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				return pub
			}(),
			validateFunc: func(m *pki.Manager) {
				assert.Len(suite.T(), m.ControllerPublicKey(), ed25519.PublicKeySize)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			fs := memfs.New()
			m := pki.New(fs, "/keys", "agent")

			if tc.setKey != nil {
				m.SetControllerPublicKey(tc.setKey)
			}

			tc.validateFunc(m)
		})
	}
}

func (suite *KeypairPublicTestSuite) TestParsePublicKeyPEM() {
	tests := []struct {
		name         string
		pemData      []byte
		wantErr      bool
		wantContains string
		validateFunc func(key ed25519.PublicKey)
	}{
		{
			name: "when valid PEM parses successfully",
			pemData: func() []byte {
				pub, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				return pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PUBLIC KEY",
					Bytes: pub,
				})
			}(),
			validateFunc: func(key ed25519.PublicKey) {
				assert.Len(suite.T(), key, ed25519.PublicKeySize)
			},
		},
		{
			name:         "when PEM data is not valid returns error",
			pemData:      []byte("not valid pem data"),
			wantErr:      true,
			wantContains: "failed to decode PEM block",
		},
		{
			name: "when PEM has wrong block type returns error",
			pemData: func() []byte {
				pub, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				return pem.EncodeToMemory(&pem.Block{
					Type:  "RSA PUBLIC KEY",
					Bytes: pub,
				})
			}(),
			wantErr:      true,
			wantContains: "unexpected block type",
		},
		{
			name: "when the key is not 32 bytes returns error",
			pemData: pem.EncodeToMemory(&pem.Block{
				Type:  "ED25519 PUBLIC KEY",
				Bytes: []byte("short"),
			}),
			wantErr:      true,
			wantContains: "public key is 5 bytes, expected 32",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			key, err := pki.ParsePublicKeyPEM(tc.pemData)

			if tc.wantErr {
				require.Error(suite.T(), err)
				assert.Contains(suite.T(), err.Error(), tc.wantContains)
			} else {
				require.NoError(suite.T(), err)
				if tc.validateFunc != nil {
					tc.validateFunc(key)
				}
			}
		})
	}
}

func TestKeypairPublicTestSuite(t *testing.T) {
	t.Parallel()
	suite.Run(t, new(KeypairPublicTestSuite))
}

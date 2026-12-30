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

package natsvault_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault/mocks"
)

type NATSVaultPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	ctx  context.Context
}

func (s *NATSVaultPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.ctx = vault.WithActor(context.Background(), "ops@example.com")
}

func (s *NATSVaultPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
}

// mockVault is a vault default on a mock KV, with a key in a file.
func (s *NATSVaultPublicTestSuite) mockVault() (*mocks.MockKV, *natsvault.Vault, avfs.VFS) {
	kv := mocks.NewMockKV(s.ctrl)
	kv.EXPECT().KVStatus(gomock.Any(), testBucket).Return(nil, nil)
	fs, keys := keyFile(s.T())
	v, err := natsvault.Open(s.ctx, kv, testBucket, "default", keys)
	s.Require().NoError(err)

	return kv, v, fs
}

// realVault is a vault default on a NATS server, with a key in a file.
func (s *NATSVaultPublicTestSuite) realVault() (*natsvault.Vault, avfs.VFS) {
	nc := startNATS(s.T())
	fs, keys := keyFile(s.T())
	v, err := natsvault.Open(s.ctx, nc, testBucket, "default", keys)
	s.Require().NoError(err)

	return v, fs
}

// entry is a KV entry with value at revision.
func (s *NATSVaultPublicTestSuite) entry(
	value []byte,
	revision uint64,
) *mocks.MockKeyValueEntry {
	e := mocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return(value).AnyTimes()
	e.EXPECT().Revision().Return(revision).AnyTimes()

	return e
}

// sealed is the record that v writes for value under key.
func (s *NATSVaultPublicTestSuite) sealed(
	kv *mocks.MockKV,
	v *natsvault.Vault,
	key string,
	value string,
) []byte {
	var data []byte
	kv.EXPECT().
		KVGet(gomock.Any(), testBucket, "default."+key).
		Return(nil, jetstream.ErrKeyNotFound)
	kv.EXPECT().KVCreate(gomock.Any(), testBucket, "default."+key, gomock.Any()).
		DoAndReturn(func(_ context.Context, _, _ string, b []byte) (uint64, error) {
			data = b

			return 1, nil
		})
	_, err := v.Put(s.ctx, key, []byte(value))
	s.Require().NoError(err)

	return data
}

func (s *NATSVaultPublicTestSuite) TestType() {
	tests := []struct {
		name     string
		spec     vault.Spec
		noSealer bool
		// noStore opens the type with an Env that has no store of osapi.
		noStore bool
		wantErr string
	}{
		{
			name: "when the vault is of type nats, it opens it with the sealer",
			spec: vault.Spec{Name: "default", Type: "nats"},
		},
		{
			name:     "when the controller gives no sealer, it refuses the vault",
			spec:     vault.Spec{Name: "default", Type: "nats"},
			noSealer: true,
			wantErr:  `vault "default": a nats vault needs the signer, which holds its key`,
		},
		{
			name:    "when the Env has no store of osapi, it refuses the vault",
			noStore: true,
			wantErr: "a nats vault needs the store of osapi",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.noStore {
				s.EqualError(natsvault.ExportOpenWithNoStore(s.ctx), tc.wantErr)

				return
			}
			env := vault.Env{NATS: startNATS(s.T()), Bucket: testBucket}
			if !tc.noSealer {
				_, env.Sealer = keyFile(s.T())
			}
			set, err := vault.Open(s.ctx, env, []vault.Spec{tc.spec})
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			_, ok := set.Get("default")
			s.True(ok)
			s.Equal(natsvault.TypeName, natsvault.Type.Name())
			t, ok := vault.Lookup(natsvault.TypeName)
			s.True(ok)
			s.Equal("Config", t.Config.Name())
		})
	}
}

func (s *NATSVaultPublicTestSuite) TestOpen() {
	tests := []struct {
		name     string
		bucket   string
		status   error
		noSealer bool
		wantErr  string
	}{
		{
			name:   "when the bucket and the key are there opens the vault",
			bucket: testBucket,
		},
		{
			name:    "when no bucket is named refuses",
			wantErr: "nats.secrets.bucket is empty: a nats vault needs its bucket",
		},
		{
			name:    "when the bucket is not there tells to set it up",
			bucket:  testBucket,
			status:  jetstream.ErrBucketNotFound,
			wantErr: "open the bucket test-secrets: nats: bucket not found: run osapi nats setup",
		},
		{
			name:     "when there is no sealer, it refuses the vault",
			bucket:   testBucket,
			noSealer: true,
			wantErr:  "a nats vault needs the signer, which holds its key",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			kv := mocks.NewMockKV(s.ctrl)
			if tc.bucket != "" {
				kv.EXPECT().KVStatus(gomock.Any(), tc.bucket).Return(nil, tc.status)
			}
			var sealer vault.Sealer
			if !tc.noSealer {
				_, sealer = keyFile(s.T())
			}

			v, err := natsvault.Open(s.ctx, kv, tc.bucket, "default", sealer)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Nil(v)

				return
			}
			s.Require().NoError(err)
			s.Equal("default", v.Name())
		})
	}
}

func (s *NATSVaultPublicTestSuite) TestPut() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the key is new and then changes, each Put is a new version",
			validateFunc: func() {
				v, _ := s.realVault()

				first, err := v.Put(s.ctx, "registry-token", []byte("one"))
				s.Require().NoError(err)
				s.Equal("registry-token", first.Key)
				s.Equal(uint64(1), first.Version)
				s.Equal("ops@example.com", first.By)
				s.False(first.Changed.IsZero())

				second, err := v.Put(context.Background(), "registry-token", []byte("two"))
				s.Require().NoError(err)
				s.Equal(uint64(2), second.Version)
				s.Empty(second.By, "a Put with no actor records nobody")

				value, meta, err := v.Get(s.ctx, "registry-token")
				s.Require().NoError(err)
				s.Equal("two", string(value))
				s.Equal(second, meta)
			},
		},
		{
			name: "when the same value is put two times, the stored values differ",
			validateFunc: func() {
				nc := startNATS(s.T())
				_, keys := keyFile(s.T())
				v, err := natsvault.Open(s.ctx, nc, testBucket, "default", keys)
				s.Require().NoError(err)

				_, err = v.Put(s.ctx, "a", []byte("same"))
				s.Require().NoError(err)
				_, err = v.Put(s.ctx, "b", []byte("same"))
				s.Require().NoError(err)
				a, err := nc.KVGet(s.ctx, testBucket, "default.a")
				s.Require().NoError(err)
				b, err := nc.KVGet(s.ctx, testBucket, "default.b")
				s.Require().NoError(err)
				s.NotEqual(a.Value(), b.Value(), "each value has its own nonce")
				s.NotContains(string(a.Value()), "same", "the bucket has no plain value")
			},
		},
		{
			name: "when the key is not a valid name refuses it",
			validateFunc: func() {
				_, v, _ := s.mockVault()

				_, err := v.Put(s.ctx, "a.b", []byte("x"))

				s.ErrorContains(err, `key "a.b": a key is 1 to 128 letters, digits, - or _`)
			},
		},
		{
			name: "when the key file is gone returns the error",
			validateFunc: func() {
				_, v, fs := s.mockVault()
				s.Require().NoError(fs.Remove(defaultKey))

				_, err := v.Put(s.ctx, "token", []byte("x"))

				s.ErrorContains(err, `read the key of vault "default": `)
			},
		},
		{
			name: "when the bucket does not answer returns the error",
			validateFunc: func() {
				kv, v, _ := s.mockVault()
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(nil, errors.New("timeout"))

				_, err := v.Put(s.ctx, "token", []byte("x"))

				s.EqualError(err, "get default/token: timeout")
			},
		},
		{
			name: "when the stored value is not a record returns the error",
			validateFunc: func() {
				kv, v, _ := s.mockVault()
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry([]byte("{"), 3), nil)

				_, err := v.Put(s.ctx, "token", []byte("x"))

				s.ErrorContains(err, "get default/token: ")
			},
		},
		{
			name: "when a different Put changed the key at the same time fails",
			validateFunc: func() {
				kv, v, _ := s.mockVault()
				data := s.sealed(kv, v, "token", "old")
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(data, 4), nil)
				kv.EXPECT().
					KVUpdate(gomock.Any(), testBucket, "default.token", gomock.Any(), uint64(4)).
					Return(uint64(0), jetstream.ErrKeyExists)

				_, err := v.Put(s.ctx, "token", []byte("new"))

				s.ErrorIs(err, jetstream.ErrKeyExists)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *NATSVaultPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the key is there is its value and metadata",
			validateFunc: func() {
				v, _ := s.realVault()
				_, err := v.Put(s.ctx, "token", []byte("s3cret"))
				s.Require().NoError(err)

				value, meta, err := v.Get(s.ctx, "token")

				s.Require().NoError(err)
				s.Equal("s3cret", string(value))
				s.Equal(uint64(1), meta.Version)
			},
		},
		{
			name: "when the key is not there is ErrNotFound",
			validateFunc: func() {
				v, _ := s.realVault()

				_, _, err := v.Get(s.ctx, "token")

				s.ErrorIs(err, vault.ErrNotFound)
				s.EqualError(err, "default/token: secret not found")
			},
		},
		{
			name: "when the key file is gone returns the error",
			validateFunc: func() {
				kv, v, fs := s.mockVault()
				data := s.sealed(kv, v, "token", "x")
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(data, 1), nil)
				s.Require().NoError(fs.Remove(defaultKey))

				_, _, err := v.Get(s.ctx, "token")

				s.ErrorContains(err, `read the key of vault "default": `)
			},
		},
		{
			name: "when the value is under a key that the file does not have fails",
			validateFunc: func() {
				kv, v, fs := s.mockVault()
				data := s.sealed(kv, v, "token", "x")
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(data, 1), nil)
				s.Require().NoError(fs.Remove(defaultKey))
				_, err := natsvault.CreateKey(s.ctx, fs, defaultKey)
				s.Require().NoError(err)

				_, _, err = v.Get(s.ctx, "token")

				s.ErrorContains(err, "which the vault key does not have")
			},
		},
		{
			name: "when the value was copied from a different key does not decrypt",
			validateFunc: func() {
				kv, v, _ := s.mockVault()
				data := s.sealed(kv, v, "token", "x")
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.other").
					Return(s.entry(data, 1), nil)

				_, _, err := v.Get(s.ctx, "other")

				s.ErrorContains(err, "get default/other: the value does not decrypt: ")
			},
		},
		{
			name: "when the data is shorter than its nonce does not decrypt",
			validateFunc: func() {
				kv, v, _ := s.mockVault()
				data := s.sealed(kv, v, "token", "x")
				var rec map[string]any
				s.Require().NoError(json.Unmarshal(data, &rec))
				rec["data"] = "AAAA"
				bad, err := json.Marshal(rec)
				s.Require().NoError(err)
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(bad, 1), nil)

				_, _, err = v.Get(s.ctx, "token")

				s.ErrorContains(err, "get default/token: the value does not decrypt: ")
			},
		},
		{
			name: "when the record keeps its nonce apart, the old form, does not decrypt",
			validateFunc: func() {
				kv, v, _ := s.mockVault()
				data := s.sealed(kv, v, "token", "x")
				var rec map[string]any
				s.Require().NoError(json.Unmarshal(data, &rec))
				raw, err := base64.StdEncoding.DecodeString(rec["data"].(string))
				s.Require().NoError(err)
				rec["nonce"] = base64.StdEncoding.EncodeToString(raw[:12])
				rec["data"] = base64.StdEncoding.EncodeToString(raw[12:])
				old, err := json.Marshal(rec)
				s.Require().NoError(err)
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(old, 1), nil)

				_, _, err = v.Get(s.ctx, "token")

				s.ErrorContains(err, "the value does not decrypt: ")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *NATSVaultPublicTestSuite) TestMeta() {
	changed := time.Date(2026, 1, 15, 9, 12, 0, 0, time.UTC)
	record := []byte(`{"version":3,"changed":"2026-01-15T09:12:00Z","by":"ops@example.com",` +
		`"key_id":"k1","data":"bm90IGEgc2VhbGVkIHZhbHVl"}`)
	tests := []struct {
		name         string
		key          string
		setup        func(kv *mocks.MockKV)
		validateFunc func(meta vault.Meta, err error)
	}{
		{
			name: "when the key is there, it is the metadata of its record, and no value is opened",
			key:  "token",
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(record, 7), nil)
			},
			validateFunc: func(meta vault.Meta, err error) {
				s.Require().NoError(err)
				s.Equal(vault.Meta{
					Key: "token", Version: 3, Changed: changed, By: "ops@example.com",
				}, meta)
			},
		},
		{
			name: "when the key is not there, it is ErrNotFound",
			key:  "token",
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(_ vault.Meta, err error) {
				s.ErrorIs(err, vault.ErrNotFound)
			},
		},
		{
			name: "when the bucket does not answer, it is the error",
			key:  "token",
			setup: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(nil, errors.New("timeout"))
			},
			validateFunc: func(_ vault.Meta, err error) {
				s.EqualError(err, "get default/token: timeout")
			},
		},
		{
			name:  "when the key is not a name that a vault takes, nothing is read",
			key:   "a.b",
			setup: func(*mocks.MockKV) {},
			validateFunc: func(_ vault.Meta, err error) {
				s.ErrorContains(err, `key "a.b"`)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			kv, v, fs := s.mockVault()
			// Meta opens no value, so it needs no vault key.
			s.Require().NoError(fs.Remove(defaultKey))
			tc.setup(kv)

			meta, err := v.Meta(s.ctx, tc.key)

			tc.validateFunc(meta, err)
		})
	}
}

func (s *NATSVaultPublicTestSuite) TestDelete() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the key is there deletes it, and a new Put starts again",
			validateFunc: func() {
				v, _ := s.realVault()
				_, err := v.Put(s.ctx, "token", []byte("x"))
				s.Require().NoError(err)

				s.Require().NoError(v.Delete(s.ctx, "token"))

				_, _, err = v.Get(s.ctx, "token")
				s.ErrorIs(err, vault.ErrNotFound)
				s.ErrorIs(v.Delete(s.ctx, "token"), vault.ErrNotFound)
				meta, err := v.Put(s.ctx, "token", []byte("y"))
				s.Require().NoError(err)
				s.Equal(uint64(1), meta.Version)
			},
		},
		{
			name: "when the bucket does not delete returns the error",
			validateFunc: func() {
				kv, v, _ := s.mockVault()
				data := s.sealed(kv, v, "token", "x")
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(data, 1), nil)
				kv.EXPECT().KVDelete(gomock.Any(), testBucket, "default.token").
					Return(errors.New("timeout"))

				s.EqualError(v.Delete(s.ctx, "token"), "delete default/token: timeout")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *NATSVaultPublicTestSuite) TestList() {
	s.Run("when the vault has keys is each one, sorted, and no key of a different vault", func() {
		nc := startNATS(s.T())
		fs, keys := keyFile(s.T())
		v, err := natsvault.Open(s.ctx, nc, testBucket, "default", keys)
		s.Require().NoError(err)
		_, err = natsvault.CreateKey(s.ctx, fs, natsvault.KeyFile(keyDir, "prod"))
		s.Require().NoError(err)
		other, err := natsvault.Open(s.ctx, nc, testBucket, "prod", natsvault.Keys{
			FS: fs, Dir: keyDir,
		})
		s.Require().NoError(err)

		empty, err := v.List(s.ctx)
		s.Require().NoError(err)
		s.Empty(empty)

		for _, k := range []string{"zeta", "alpha"} {
			_, err = v.Put(s.ctx, k, []byte("x"))
			s.Require().NoError(err)
		}
		_, err = other.Put(s.ctx, "beta", []byte("x"))
		s.Require().NoError(err)

		got, err := v.List(s.ctx)

		s.Require().NoError(err)
		s.Require().Len(got, 2)
		s.Equal("alpha", got[0].Key)
		s.Equal("zeta", got[1].Key)
	})

	s.Run("when the bucket does not list returns the error", func() {
		kv, v, _ := s.mockVault()
		kv.EXPECT().KVKeys(gomock.Any(), testBucket, "default.>").
			Return(nil, errors.New("timeout"))

		_, err := v.List(s.ctx)

		s.EqualError(err, "list default: timeout")
	})

	s.Run("when a key goes after the list leaves it out", func() {
		kv, v, _ := s.mockVault()
		kv.EXPECT().KVKeys(gomock.Any(), testBucket, "default.>").
			Return([]string{"default.token"}, nil)
		kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
			Return(nil, jetstream.ErrKeyNotFound)

		got, err := v.List(s.ctx)

		s.Require().NoError(err)
		s.Empty(got)
	})

	s.Run("when a key does not read returns the error", func() {
		kv, v, _ := s.mockVault()
		kv.EXPECT().KVKeys(gomock.Any(), testBucket, "default.>").
			Return([]string{"default.token"}, nil)
		kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
			Return(nil, errors.New("timeout"))

		_, err := v.List(s.ctx)

		s.EqualError(err, "get default/token: timeout")
	})
}

func (s *NATSVaultPublicTestSuite) TestRotate() {
	s.Run("when values are under the old key encrypts them again, one time", func() {
		v, fs := s.realVault()
		for _, k := range []string{"a", "b"} {
			_, err := v.Put(s.ctx, k, []byte("value-"+k))
			s.Require().NoError(err)
		}
		before, _, err := v.Get(s.ctx, "a")
		s.Require().NoError(err)
		data, err := fs.ReadFile(defaultKey)
		s.Require().NoError(err)
		old, err := natsvault.ParseKeyring(data)
		s.Require().NoError(err)
		ring := natsvault.NewKeyring(old)
		s.Require().NoError(fs.WriteFile(defaultKey, ring.Marshal(), 0o600))

		n, err := v.Rotate(s.ctx, ring)
		s.Require().NoError(err)
		s.Equal(2, n)
		again, err := v.Rotate(s.ctx, ring)
		s.Require().NoError(err)
		s.Equal(0, again)

		current := ring.Current()
		s.Require().NoError(fs.WriteFile(defaultKey, current.Marshal(), 0o600))
		after, meta, err := v.Get(s.ctx, "a")
		s.Require().NoError(err)
		s.Equal(before, after)
		s.Equal(uint64(1), meta.Version, "a rotation keeps the version")
	})

	s.Run("when the list fails returns the error", func() {
		kv, v, _ := s.mockVault()
		kv.EXPECT().KVKeys(gomock.Any(), testBucket, "default.>").
			Return(nil, errors.New("timeout"))

		_, err := v.Rotate(s.ctx, natsvault.NewKeyring(natsvault.Keyring{}))

		s.EqualError(err, "list default: timeout")
	})

	tests := []struct {
		name    string
		setup   func(kv *mocks.MockKV, data []byte)
		ring    func(fs avfs.VFS) natsvault.Keyring
		want    int
		wantErr string
	}{
		{
			name: "when a Put changes the key during the rotation reads it again",
			setup: func(kv *mocks.MockKV, data []byte) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(data, 1), nil).Times(2)
				gomock.InOrder(
					kv.EXPECT().
						KVUpdate(gomock.Any(), testBucket, "default.token", gomock.Any(), uint64(1)).
						Return(uint64(0), jetstream.ErrKeyExists),
					kv.EXPECT().
						KVUpdate(gomock.Any(), testBucket, "default.token", gomock.Any(), uint64(1)).
						Return(uint64(2), nil),
				)
			},
			want: 1,
		},
		{
			name: "when a Put changes the key during the rotation on a replicated bucket reads it again",
			setup: func(kv *mocks.MockKV, data []byte) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(data, 1), nil).Times(2)
				gomock.InOrder(
					kv.EXPECT().
						KVUpdate(gomock.Any(), testBucket, "default.token", gomock.Any(), uint64(1)).
						Return(uint64(0), fmt.Errorf("%w: %w",
							&jetstream.APIError{
								Code: 400, ErrorCode: 10164, Description: "wrong last sequence",
							},
							jetstream.ErrKeyRevisionMismatch)),
					kv.EXPECT().
						KVUpdate(gomock.Any(), testBucket, "default.token", gomock.Any(), uint64(1)).
						Return(uint64(2), nil),
				)
			},
			want: 1,
		},
		{
			name: "when the key changes three times stops",
			setup: func(kv *mocks.MockKV, data []byte) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(data, 1), nil).Times(3)
				kv.EXPECT().
					KVUpdate(gomock.Any(), testBucket, "default.token", gomock.Any(), uint64(1)).
					Return(uint64(0), jetstream.ErrKeyExists).
					Times(3)
			},
			wantErr: "rotate default/token: the key changed three times during the rotation",
		},
		{
			name: "when the write fails returns the error",
			setup: func(kv *mocks.MockKV, data []byte) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(data, 1), nil)
				kv.EXPECT().
					KVUpdate(gomock.Any(), testBucket, "default.token", gomock.Any(), uint64(1)).
					Return(uint64(0), errors.New("timeout"))
			},
			wantErr: "put default/token: timeout",
		},
		{
			name: "when the key goes during the rotation leaves it",
			setup: func(kv *mocks.MockKV, _ []byte) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(nil, jetstream.ErrKeyNotFound)
			},
		},
		{
			name: "when the key does not read returns the error",
			setup: func(kv *mocks.MockKV, _ []byte) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(nil, errors.New("timeout"))
			},
			wantErr: "get default/token: timeout",
		},
		{
			name: "when the value is under a key that the ring does not have fails",
			setup: func(kv *mocks.MockKV, data []byte) {
				kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
					Return(s.entry(data, 1), nil)
			},
			ring: func(avfs.VFS) natsvault.Keyring {
				return natsvault.NewKeyring(natsvault.Keyring{})
			},
			wantErr: "rotate default/token: the value is under key ",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			kv, v, fs := s.mockVault()
			data := s.sealed(kv, v, "token", "x")
			// The list, then each read of the key.
			kv.EXPECT().KVKeys(gomock.Any(), testBucket, "default.>").
				Return([]string{"default.token"}, nil)
			kv.EXPECT().KVGet(gomock.Any(), testBucket, "default.token").
				Return(s.entry(data, 1), nil)
			tc.setup(kv, data)
			ring := func() natsvault.Keyring {
				raw, err := fs.ReadFile(defaultKey)
				s.Require().NoError(err)
				old, err := natsvault.ParseKeyring(raw)
				s.Require().NoError(err)

				return natsvault.NewKeyring(old)
			}()
			if tc.ring != nil {
				ring = tc.ring(fs)
			}

			n, err := v.Rotate(s.ctx, ring)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, n)
		})
	}
}

func TestNATSVaultPublicTestSuite(t *testing.T) {
	suite.Run(t, new(NATSVaultPublicTestSuite))
}

// testBucket is the secrets bucket of the server that startNATS runs.
const testBucket = "test-secrets"

// startNATS runs a NATS server with JetStream and the secrets bucket, and
// is a client of it.
func startNATS(
	t *testing.T,
) *natsclient.Client {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())

	ns, err := natsserver.NewServer(&natsserver.Options{
		Host:      "127.0.0.1",
		Port:      port,
		JetStream: true,
		StoreDir:  t.TempDir(),
	})
	require.NoError(t, err)
	ns.Start()
	t.Cleanup(ns.Shutdown)
	require.True(t, ns.ReadyForConnections(5*time.Second))

	nc := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", port)},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
		Name: "test",
	})
	require.NoError(t, nc.Connect(context.Background()))
	t.Cleanup(nc.Close)
	require.NoError(t, nc.KVCreateOrUpdate(context.Background(), jetstream.KeyValueConfig{
		Bucket:  testBucket,
		History: 5,
		Storage: jetstream.MemoryStorage,
	}))

	return nc
}

// keyDir is the key directory of the signer in the tests, and defaultKey
// the file of the key of the vault default in it.
const keyDir = "/var/lib/osapi/signer"

var defaultKey = natsvault.KeyFile(keyDir, "default")

// keyFile is a file system with a new vault key in defaultKey, and the keys
// of the signer that read it.
func keyFile(
	t *testing.T,
) (avfs.VFS, natsvault.Keys) {
	fs := memfs.New()
	_, err := natsvault.CreateKey(context.Background(), fs, defaultKey)
	require.NoError(t, err)

	return fs, natsvault.Keys{FS: fs, Dir: keyDir}
}

// TestSpans: the rotation of the vault opens its span, which names the
// vault, and no span has the value (osapi-io/osapi#1426).
func (s *NATSVaultPublicTestSuite) TestSpans() {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	defer otel.SetTracerProvider(previous)

	// A span opens under the request's, as in the controller.
	ctx, root := otel.Tracer("test").Start(s.ctx, "request")
	defer root.End()
	nc := startNATS(s.T())
	_, keys := keyFile(s.T())
	v, err := natsvault.Open(s.ctx, nc, testBucket, "default", keys)
	s.Require().NoError(err)
	secret := "hunter2-do-not-trace"

	_, err = v.Put(ctx, "db-password", []byte(secret))
	s.Require().NoError(err)
	_, _, err = v.Get(ctx, "db-password")
	s.Require().NoError(err)
	_, err = v.Meta(ctx, "db-password")
	s.Require().NoError(err)
	ring, err := keys.Load("default")
	s.Require().NoError(err)
	_, err = v.Rotate(ctx, ring)
	s.Require().NoError(err)
	s.Require().NoError(v.Delete(ctx, "db-password"))

	seen := map[string]bool{}
	for _, sp := range recorder.Ended() {
		seen[sp.Name()] = true
		for _, a := range sp.Attributes() {
			s.False(
				strings.Contains(a.Value.String(), secret),
				"%s holds the value in %s",
				sp.Name(),
				a.Key,
			)
		}
	}
	// The set of the controller makes the span of each other call, for each
	// type alike: the type makes only vault.rotate, which only it has.
	s.True(seen["vault.rotate"])
	for _, name := range []string{"vault.put", "vault.get", "vault.meta", "vault.delete"} {
		s.False(seen[name], name)
	}
}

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

package buildkey_test

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/buildkey/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type BuildKeyPublicTestSuite struct {
	suite.Suite
}

// at is the time of the keys and the signatures of the tests.
var at = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

// errBoom is an error of a maker.
var errBoom = errors.New("boom")

// maker is a pki.Maker that writes the key, and records each name that it
// makes in made.
func maker(
	made *[]string,
) pki.Maker {
	return func(
		ctx context.Context,
		_ string,
		_ string,
		_ string,
		target string,
		_ string,
		write func(ctx context.Context) error,
	) error {
		*made = append(*made, target)

		return write(ctx)
	}
}

// stopping is fs, with each rename after the first n-1 failing: a process
// that stops at rename n.
func stopping(
	fs avfs.VFS,
	n int,
) avfs.VFS {
	renames := 0
	stop := failfs.New(fs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = stop.SetFailFunc(func(_ avfs.VFSBase, f avfs.FnVFS, _ *failfs.FailParam) error {
		if f != avfs.FnRename {
			return nil
		}
		if renames++; renames >= n {
			return errBoom
		}

		return nil
	})

	return stop
}

// errNoSign is the error of noSign.
var errNoSign = errors.New("the signer does not answer")

// noSign is a key that does not sign, such as one that the signer holds when
// it does not answer.
func noSign(
	context.Context,
	[]byte,
) ([]byte, error) {
	return nil, errNoSign
}

// restarted is the public key of the build key that the next start loads
// from fs: build.pub has it, it verifies what the key signs, no new key of
// a make is left, and a make works again.
func (s *BuildKeyPublicTestSuite) restarted(
	fs avfs.VFS,
) pki.PublicKey {
	k, err := buildkey.Load(context.Background(), fs, "/keys")
	s.Require().NoError(err)
	pub := k.PublicKey()
	data, err := fs.ReadFile("/keys/build.pub")
	s.Require().NoError(err)
	s.Equal(pki.PublicKeyPEM(pub), data)
	sig, err := k.Sign(context.Background(), []byte("data"))
	s.Require().NoError(err)
	s.True(pki.Verified(pub, []byte("data"), sig))
	for _, name := range []string{"/keys/build.next.skey", "/keys/build.next.pub"} {
		_, err := fs.Stat(name)
		s.ErrorIs(err, iofs.ErrNotExist)
	}
	s.Require().NoError(k.Make(context.Background()))
	s.NotEqual(pub, k.PublicKey())

	return pub
}

// loaded is a build key in /keys of a new memfs.
func (s *BuildKeyPublicTestSuite) loaded(
	opts ...pki.Option,
) (*buildkey.Key, avfs.VFS) {
	fs := memfs.New()
	k, err := buildkey.Load(context.Background(), fs, "/keys", opts...)
	s.Require().NoError(err)

	return k, fs
}

func (s *BuildKeyPublicTestSuite) TestLoad() {
	tests := []struct {
		name         string
		setup        func(fs avfs.VFS)
		validateFunc func(k *buildkey.Key, fs avfs.VFS, made []string, err error)
	}{
		{
			name:  "when the directory has no key, it makes build.skey and build.pub through the maker",
			setup: func(avfs.VFS) {},
			validateFunc: func(k *buildkey.Key, fs avfs.VFS, made []string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"build"}, made)
				pub, err := fs.ReadFile("/keys/build.pub")
				s.Require().NoError(err)
				got, err := pki.ParsePublicKeyPEM(pub)
				s.Require().NoError(err)
				s.Equal(k.PublicKey(), got)
				_, err = fs.Stat("/keys/build.skey")
				s.NoError(err)
			},
		},
		{
			name: "when the directory has the key, it loads it, and makes none",
			setup: func(fs avfs.VFS) {
				_, err := buildkey.Load(context.Background(), fs, "/keys")
				s.Require().NoError(err)
			},
			validateFunc: func(k *buildkey.Key, fs avfs.VFS, made []string, err error) {
				s.Require().NoError(err)
				s.Empty(made)
				pub, err := fs.ReadFile("/keys/build.pub")
				s.Require().NoError(err)
				s.Equal(pki.PublicKeyPEM(k.PublicKey()), pub)
			},
		},
		{
			name: "when a make stopped and build.next.pub is not a key, it is an error",
			setup: func(fs avfs.VFS) {
				_, err := buildkey.Load(context.Background(), fs, "/keys")
				s.Require().NoError(err)
				s.Require().NoError(fs.WriteFile("/keys/build.next.pub", []byte("x"), 0o640))
			},
			validateFunc: func(k *buildkey.Key, _ avfs.VFS, _ []string, err error) {
				s.ErrorContains(err, "decode key /keys/build.next.pub")
				s.Nil(k)
			},
		},
		{
			name: "when the directory has only the private key, it is an error",
			setup: func(fs avfs.VFS) {
				s.Require().NoError(fs.MkdirAll("/keys", 0o700))
				s.Require().NoError(fs.WriteFile("/keys/build.skey", []byte{1, 2}, 0o600))
			},
			validateFunc: func(k *buildkey.Key, _ avfs.VFS, _ []string, err error) {
				s.Error(err)
				s.Nil(k)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			tc.setup(fs)
			var made []string

			k, err := buildkey.Load(context.Background(), fs, "/keys", pki.WithMaker(maker(&made)))

			tc.validateFunc(k, fs, made, err)
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestPublicKey() {
	tests := []struct {
		name         string
		validateFunc func(k *buildkey.Key, fs avfs.VFS)
	}{
		{
			name: "when the key is loaded, it is the key of build.pub",
			validateFunc: func(k *buildkey.Key, fs avfs.VFS) {
				pub, err := fs.ReadFile("/keys/build.pub")
				s.Require().NoError(err)
				s.Equal(pki.PublicKeyPEM(k.PublicKey()), pub)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			k, fs := s.loaded()

			tc.validateFunc(k, fs)
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestKeySign() {
	tests := []struct {
		name         string
		data         []byte
		validateFunc func(k *buildkey.Key, sig []byte, err error)
	}{
		{
			name: "when it signs, the public key verifies the signature of the data",
			data: []byte("data"),
			validateFunc: func(k *buildkey.Key, sig []byte, err error) {
				s.Require().NoError(err)
				s.True(pki.Verified(k.PublicKey(), []byte("data"), sig))
				s.False(pki.Verified(k.PublicKey(), []byte("other"), sig))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			k, _ := s.loaded()

			sig, err := k.Sign(context.Background(), tc.data)

			tc.validateFunc(k, sig, err)
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestMake() {
	tests := []struct {
		name      string
		failMaker bool
		// stopAt stops the make at this rename of its four: build.next.skey,
		// build.next.pub, then the move of each in place of the key.
		stopAt       int
		setup        func(fs avfs.VFS)
		validateFunc func(k *buildkey.Key, old pki.PublicKey, fs avfs.VFS, made []string, err error)
	}{
		{
			name:  "when it makes a key, the files and the key that signs are the new key",
			setup: func(avfs.VFS) {},
			validateFunc: func(k *buildkey.Key, old pki.PublicKey, fs avfs.VFS, made []string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"build", "build.next"}, made)
				s.NotEqual(old, k.PublicKey())
				pub, err := fs.ReadFile("/keys/build.pub")
				s.Require().NoError(err)
				s.Equal(pki.PublicKeyPEM(k.PublicKey()), pub)
				sig, err := k.Sign(context.Background(), []byte("data"))
				s.Require().NoError(err)
				s.True(pki.Verified(k.PublicKey(), []byte("data"), sig))
				for _, name := range []string{"/keys/build.next.skey", "/keys/build.next.pub"} {
					_, err := fs.Stat(name)
					s.ErrorIs(err, iofs.ErrNotExist)
				}
			},
		},
		{
			name: "when the files are gone, it makes a key",
			setup: func(fs avfs.VFS) {
				s.Require().NoError(fs.Remove("/keys/build.skey"))
				s.Require().NoError(fs.Remove("/keys/build.pub"))
			},
			validateFunc: func(k *buildkey.Key, old pki.PublicKey, _ avfs.VFS, _ []string, err error) {
				s.Require().NoError(err)
				s.NotEqual(old, k.PublicKey())
			},
		},
		{
			name: "when the public key does not move, it keeps the key that signs, and it is the error",
			setup: func(fs avfs.VFS) {
				s.Require().NoError(fs.Remove("/keys/build.pub"))
				s.Require().NoError(fs.MkdirAll("/keys/build.pub/x", 0o700))
			},
			validateFunc: func(k *buildkey.Key, old pki.PublicKey, _ avfs.VFS, _ []string, err error) {
				s.Error(err)
				s.Equal(old, k.PublicKey())
			},
		},
		{
			name: "when build.next.pub of a make that stopped is not a key, it keeps the key that " +
				"signs, and it is the error",
			setup: func(fs avfs.VFS) {
				s.Require().NoError(fs.WriteFile("/keys/build.next.pub", []byte("x"), 0o640))
			},
			validateFunc: func(k *buildkey.Key, old pki.PublicKey, _ avfs.VFS, _ []string, err error) {
				s.ErrorContains(err, "decode key /keys/build.next.pub")
				s.Equal(old, k.PublicKey())
			},
		},
		{
			name:   "when a make stops at the write of build.next.skey, the next load has the old key",
			stopAt: 1,
			setup:  func(avfs.VFS) {},
			validateFunc: func(_ *buildkey.Key, old pki.PublicKey, fs avfs.VFS, _ []string, err error) {
				s.ErrorIs(err, errBoom)
				s.Equal(old, s.restarted(fs))
			},
		},
		{
			name:   "when a make stops after build.next.skey, the next load has the old key",
			stopAt: 2,
			setup:  func(avfs.VFS) {},
			validateFunc: func(_ *buildkey.Key, old pki.PublicKey, fs avfs.VFS, _ []string, err error) {
				s.ErrorIs(err, errBoom)
				s.Equal(old, s.restarted(fs))
			},
		},
		{
			name:   "when a make stops after the new key, before its moves, the next load has the old key",
			stopAt: 3,
			setup:  func(avfs.VFS) {},
			validateFunc: func(_ *buildkey.Key, old pki.PublicKey, fs avfs.VFS, _ []string, err error) {
				s.ErrorIs(err, errBoom)
				s.Equal(old, s.restarted(fs))
			},
		},
		{
			name: "when a make stops between its moves, the next load finishes them, and has the " +
				"new key",
			stopAt: 4,
			setup:  func(avfs.VFS) {},
			validateFunc: func(_ *buildkey.Key, old pki.PublicKey, fs avfs.VFS, _ []string, err error) {
				s.ErrorIs(err, errBoom)
				s.NotEqual(old, s.restarted(fs))
			},
		},
		{
			name:      "when the new key is not made, it keeps the key that signs, and it is the error",
			failMaker: true,
			setup:     func(avfs.VFS) {},
			validateFunc: func(k *buildkey.Key, old pki.PublicKey, _ avfs.VFS, _ []string, err error) {
				s.ErrorIs(err, errBoom)
				s.Equal(old, k.PublicKey())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var made []string
			write := maker(&made)
			// The maker of the row that fails writes the first key only.
			fail := func(
				ctx context.Context, name, path, action, target, summary string,
				w func(ctx context.Context) error,
			) error {
				if tc.failMaker && len(made) > 0 {
					return errBoom
				}

				return write(ctx, name, path, action, target, summary, w)
			}
			k, fs := s.loaded(pki.WithMaker(fail))
			old := k.PublicKey()
			tc.setup(fs)
			if tc.stopAt > 0 {
				var err error
				k, err = buildkey.Load(context.Background(), stopping(fs, tc.stopAt), "/keys")
				s.Require().NoError(err)
			}

			err := k.Make(context.Background())

			tc.validateFunc(k, old, fs, made, err)
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestEnter() {
	pub := pki.PublicKey{1, 9, 9}
	key1 := types.BuildKey{Number: 1, Controller: "ops-01", PublicKey: []byte{1, 1}}
	key3 := types.BuildKey{Number: 3, Controller: "ops-02", PublicKey: []byte{1, 3}}
	tests := []struct {
		name         string
		list         []types.BuildKey
		validateFunc func(list []types.BuildKey, k types.BuildKey)
	}{
		{
			name: "when the fleet has no key, the key is number 1",
			validateFunc: func(list []types.BuildKey, k types.BuildKey) {
				want := types.BuildKey{
					Number: 1, Fingerprint: pki.FingerprintOf(pub), Controller: "ops-09",
					CreatedAt: at, PublicKey: pub,
				}
				s.Equal(want, k)
				s.Equal([]types.BuildKey{want}, list)
			},
		},
		{
			name: "when the fleet has keys, the key has the number after the largest",
			list: []types.BuildKey{key3, key1},
			validateFunc: func(list []types.BuildKey, k types.BuildKey) {
				s.Equal(4, k.Number)
				s.Equal([]types.BuildKey{key3, key1, k}, list)
			},
		},
		{
			name: "when the list has the key, it is the same list and its entry",
			list: []types.BuildKey{key1, {Number: 2, PublicKey: pub}},
			validateFunc: func(list []types.BuildKey, k types.BuildKey) {
				s.Equal(types.BuildKey{Number: 2, PublicKey: pub}, k)
				s.Len(list, 2)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(
				buildkey.Enter(tc.list, pub, "ops-09", at.In(time.FixedZone("x", 3600))),
			)
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestSigning() {
	pub := pki.PublicKey{1, 9, 9}
	tests := []struct {
		name         string
		list         []types.BuildKey
		validateFunc func(k types.BuildKey, ok bool)
	}{
		{
			name: "when the list has the key, and it is not revoked, it signs",
			list: []types.BuildKey{{Number: 1, PublicKey: []byte{1}}, {Number: 2, PublicKey: pub}},
			validateFunc: func(k types.BuildKey, ok bool) {
				s.True(ok)
				s.Equal(2, k.Number)
			},
		},
		{
			name: "when the key is revoked, it does not sign",
			list: []types.BuildKey{{Number: 2, PublicKey: pub, RevokedAt: at}},
			validateFunc: func(_ types.BuildKey, ok bool) {
				s.False(ok)
			},
		},
		{
			name: "when the list does not have the key, it does not sign",
			list: []types.BuildKey{{Number: 1, PublicKey: []byte{1}}},
			validateFunc: func(_ types.BuildKey, ok bool) {
				s.False(ok)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(buildkey.Signing(tc.list, pub))
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestMarked() {
	tests := []struct {
		name         string
		list         []types.BuildKey
		validateFunc func(got []types.BuildKey)
	}{
		{
			name: "when each controller has keys, its newest key that is not revoked signs, " +
				"by number",
			list: []types.BuildKey{
				{Number: 3, Controller: "ops-01", RevokedAt: at},
				{Number: 2, Controller: "ops-01", Signs: true},
				{Number: 1, Controller: "ops-01"},
				{Number: 4, Controller: "ops-02"},
			},
			validateFunc: func(got []types.BuildKey) {
				s.Equal([]types.BuildKey{
					{Number: 1, Controller: "ops-01"},
					{Number: 2, Controller: "ops-01", Signs: true},
					{Number: 3, Controller: "ops-01", RevokedAt: at},
					{Number: 4, Controller: "ops-02", Signs: true},
				}, got)
			},
		},
		{
			name: "when each key of a controller is revoked, none of its keys signs",
			list: []types.BuildKey{{Number: 1, Controller: "ops-01", RevokedAt: at, Signs: true}},
			validateFunc: func(got []types.BuildKey) {
				s.False(got[0].Signs)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(buildkey.Marked(tc.list))
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestSign() {
	raid := types.BuildModule{Module: "github.com/acme/gohai-raid", ModuleVersion: "v1.2.0"}
	backup := types.BuildModule{
		Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0", Sum: "h1:abc=",
	}
	tests := []struct {
		name string
		in   types.BuildSignature
		// fail is a key that does not sign, such as a signer that does not
		// answer.
		fail         bool
		validateFunc func(
			in types.BuildSignature,
			got types.BuildSignature,
			err error,
			pub pki.PublicKey,
		)
	}{
		{
			name: "when it signs, the extensions are by module, and the key verifies the statement",
			in: types.BuildSignature{
				Key: 2, SHA256: "9b74", SignedBy: "alice", SignedAt: at,
				Extensions: []types.BuildModule{backup, raid},
			},
			validateFunc: func(
				in types.BuildSignature,
				got types.BuildSignature,
				err error,
				pub pki.PublicKey,
			) {
				s.Require().NoError(err)
				s.Equal([]types.BuildModule{raid, backup}, got.Extensions)
				s.Equal([]types.BuildModule{backup, raid}, in.Extensions)
				s.True(pki.Verified(pub, buildkey.Statement(got), got.Signature))
				other := got
				other.SHA256 = "0000"
				s.False(pki.Verified(pub, buildkey.Statement(other), got.Signature))
			},
		},
		{
			name: "when the key does not sign, the build has no signature and the error",
			in:   types.BuildSignature{Key: 2, SHA256: "9b74"},
			fail: true,
			validateFunc: func(
				_ types.BuildSignature,
				got types.BuildSignature,
				err error,
				_ pki.PublicKey,
			) {
				s.ErrorIs(err, errNoSign)
				s.Empty(got.Signature)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			k, _ := s.loaded()
			sign := buildkey.SignFunc(k.Sign)
			if tc.fail {
				sign = noSign
			}

			got, err := buildkey.Sign(context.Background(), tc.in, sign)

			tc.validateFunc(tc.in, got, err, k.PublicKey())
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestStatement() {
	base := types.BuildSignature{Key: 2, SHA256: "9b74", SignedBy: "alice", SignedAt: at}
	tests := []struct {
		name         string
		in           types.BuildSignature
		validateFunc func(got []byte)
	}{
		{
			name: "when the build has no extension, it is the key, the SHA-256, the signer and " +
				"the time",
			in: base,
			validateFunc: func(got []byte) {
				s.Equal("osapi-build-v1\nkey=2\nsha256=\"9b74\"\nrelease=\"\"\n"+
					"signed_by=\"alice\"\nsigned_at=2026-12-27T10:00:00Z", string(got))
			},
		},
		{
			name: "when the build has extensions, each is a line, and a text cannot end a line",
			in: types.BuildSignature{
				Key:      2,
				SHA256:   "9b74",
				Release:  "v1.4.0",
				SignedBy: "alice\nmodule=x",
				SignedAt: at.In(time.FixedZone("x", 3600)),
				Extensions: []types.BuildModule{{
					Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0", Sum: "h1:abc=",
				}},
			},
			validateFunc: func(got []byte) {
				s.Equal("osapi-build-v1\nkey=2\nsha256=\"9b74\"\nrelease=\"v1.4.0\"\n"+
					"signed_by=\"alice\\nmodule=x\"\n"+
					"signed_at=2026-12-27T10:00:00Z\n"+
					"module=\"github.com/acme/osapi-backup\" \"v0.4.0\" \"h1:abc=\"", string(got))
			},
		},
		{
			name: "when the signature has a public key and an endorsement, they are not in it",
			in: types.BuildSignature{
				Key: 2, SHA256: "9b74", SignedBy: "alice", SignedAt: at,
				PublicKey: []byte{1}, Endorsement: []byte{2}, Signature: []byte{3},
			},
			validateFunc: func(got []byte) {
				s.Equal(string(buildkey.Statement(base)), string(got))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(buildkey.Statement(tc.in))
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestEndorse() {
	tests := []struct {
		name         string
		fail         bool
		validateFunc func(
			got types.BuildSignature,
			err error,
			k types.BuildKey,
			controller *buildkey.Key,
		)
	}{
		{
			name: "when the controller key endorses the build key, it verifies the number and " +
				"the public key",
			validateFunc: func(
				got types.BuildSignature,
				err error,
				k types.BuildKey,
				controller *buildkey.Key,
			) {
				s.Require().NoError(err)
				s.Equal(k.PublicKey, got.PublicKey)
				s.Equal("9b74", got.SHA256)
				s.True(pki.Verified(controller.PublicKey(),
					buildkey.KeyStatement(2, k.PublicKey), got.Endorsement))
				s.False(pki.Verified(controller.PublicKey(),
					buildkey.KeyStatement(3, k.PublicKey), got.Endorsement))
			},
		},
		{
			name: "when the controller key does not sign, there is no endorsement and the error",
			fail: true,
			validateFunc: func(
				got types.BuildSignature,
				err error,
				_ types.BuildKey,
				_ *buildkey.Key,
			) {
				s.ErrorIs(err, errNoSign)
				s.Empty(got.Endorsement)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			controller, _ := s.loaded()
			build, _ := s.loaded()
			k := types.BuildKey{Number: 2, PublicKey: build.PublicKey()}

			sign := buildkey.SignFunc(controller.Sign)
			if tc.fail {
				sign = noSign
			}

			got, err := buildkey.Endorse(
				context.Background(),
				types.BuildSignature{Key: 2, SHA256: "9b74"},
				k,
				sign,
			)

			tc.validateFunc(got, err, k, controller)
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestKeyStatement() {
	pub := pki.PublicKey{1, 2, 3}
	tests := []struct {
		name         string
		number       int
		validateFunc func(got []byte)
	}{
		{
			name:   "when it is a key, it is the number and the fingerprint of the key",
			number: 2,
			validateFunc: func(got []byte) {
				s.Equal("osapi-build-key-v1\nnumber=2\nkey="+pki.FingerprintOf(pub), string(got))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(buildkey.KeyStatement(tc.number, pub))
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestCheck() {
	backup := types.BuildModule{
		Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0", Sum: "h1:abc=",
	}
	tests := []struct {
		name         string
		change       func(sig *types.BuildSignature, keys []types.BuildKey)
		sum          string
		modules      []types.BuildModule
		validateFunc func(err error)
	}{
		{
			name:    "when the key of the fleet signed the binary and its modules, it is valid",
			sum:     "9b74",
			modules: []types.BuildModule{backup},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the fleet does not have the key, it is not valid",
			change: func(sig *types.BuildSignature, _ []types.BuildKey) {
				sig.Key = 9
			},
			sum:     "9b74",
			modules: []types.BuildModule{backup},
			validateFunc: func(err error) {
				s.EqualError(err, "the fleet has no build key 9, which signed the build")
			},
		},
		{
			name: "when the key is revoked, it is not valid",
			change: func(_ *types.BuildSignature, keys []types.BuildKey) {
				keys[1].RevokedAt = at
			},
			sum:     "9b74",
			modules: []types.BuildModule{backup},
			validateFunc: func(err error) {
				s.EqualError(err, "build key 2, which signed the build, is revoked")
			},
		},
		{
			name:    "when the binary has another SHA-256, it is not valid",
			sum:     "0000",
			modules: []types.BuildModule{backup},
			validateFunc: func(err error) {
				s.EqualError(err, "the signature is of the SHA-256 9b74, not of 0000")
			},
		},
		{
			name: "when the binary has other extensions, it is not valid",
			sum:  "9b74",
			validateFunc: func(err error) {
				s.EqualError(err, "the signature names other extensions than the binary has")
			},
		},
		{
			name: "when the statement changed after the signature, it is not valid",
			change: func(sig *types.BuildSignature, _ []types.BuildKey) {
				sig.SignedBy = "mallory"
			},
			sum:     "9b74",
			modules: []types.BuildModule{backup},
			validateFunc: func(err error) {
				s.EqualError(err, "build key 2 did not sign the build")
			},
		},
		{
			name: "when a different key of the fleet has the number, it is not valid",
			change: func(_ *types.BuildSignature, keys []types.BuildKey) {
				keys[1].PublicKey = keys[0].PublicKey
			},
			sum:     "9b74",
			modules: []types.BuildModule{backup},
			validateFunc: func(err error) {
				s.EqualError(err, "build key 2 did not sign the build")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			one, _ := s.loaded()
			two, _ := s.loaded()
			keys := []types.BuildKey{
				{Number: 1, PublicKey: one.PublicKey()},
				{Number: 2, PublicKey: two.PublicKey()},
			}
			sig, err := buildkey.Sign(context.Background(), types.BuildSignature{
				Key: 2, SHA256: "9b74", SignedBy: "alice", SignedAt: at,
				Extensions: []types.BuildModule{backup},
			}, two.Sign)
			s.Require().NoError(err)
			if tc.change != nil {
				tc.change(&sig, keys)
			}

			tc.validateFunc(buildkey.Check(sig, keys, tc.sum, tc.modules))
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestEndorsed() {
	tests := []struct {
		name         string
		change       func(sig *types.BuildSignature)
		by           func(controller pki.PublicKey) []pki.PublicKey
		validateFunc func(ok bool)
	}{
		{
			name: "when the controller key endorsed the build key, it is endorsed",
			by: func(controller pki.PublicKey) []pki.PublicKey {
				return []pki.PublicKey{{1, 2}, controller}
			},
			validateFunc: func(ok bool) {
				s.True(ok)
			},
		},
		{
			name: "when no key of the host endorsed it, it is not endorsed",
			by:   func(pki.PublicKey) []pki.PublicKey { return []pki.PublicKey{{1, 2}} },
			validateFunc: func(ok bool) {
				s.False(ok)
			},
		},
		{
			name:   "when the number of the key changed, it is not endorsed",
			change: func(sig *types.BuildSignature) { sig.Key = 3 },
			by:     func(controller pki.PublicKey) []pki.PublicKey { return []pki.PublicKey{controller} },
			validateFunc: func(ok bool) {
				s.False(ok)
			},
		},
		{
			name: "when the host has no controller key, it is not endorsed",
			by:   func(pki.PublicKey) []pki.PublicKey { return nil },
			validateFunc: func(ok bool) {
				s.False(ok)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			controller, _ := s.loaded()
			build, _ := s.loaded()
			sig, err := buildkey.Endorse(context.Background(), types.BuildSignature{Key: 2},
				types.BuildKey{Number: 2, PublicKey: build.PublicKey()}, controller.Sign)
			s.Require().NoError(err)
			if tc.change != nil {
				tc.change(&sig)
			}

			tc.validateFunc(buildkey.Endorsed(sig, tc.by(controller.PublicKey())...))
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestOf() {
	const sum = "9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809"
	keys := []types.BuildKey{{Number: 2}}
	tests := []struct {
		name         string
		sha256       string
		setupMock    func(m *mocks.MockSignatures)
		validateFunc func(got string)
	}{
		{
			name:   "when a key of the fleet signed the binary, it is the words of the key",
			sha256: sum,
			setupMock: func(m *mocks.MockSignatures) {
				m.EXPECT().BuildSignature(gomock.Any(), sum).
					Return(types.BuildSignature{Key: 2}, nil)
				m.EXPECT().BuildKeys(gomock.Any()).Return(keys, nil)
			},
			validateFunc: func(got string) {
				s.Equal("built by this fleet, key 2", got)
			},
		},
		{
			name:   "when the fleet has no signature of the binary, it is not signed",
			sha256: sum,
			setupMock: func(m *mocks.MockSignatures) {
				m.EXPECT().BuildSignature(gomock.Any(), sum).
					Return(types.BuildSignature{}, fmt.Errorf("get: %w", job.ErrNotFound))
			},
			validateFunc: func(got string) {
				s.Equal("not signed", got)
			},
		},
		{
			name:   "when the signatures do not read, it is empty",
			sha256: sum,
			setupMock: func(m *mocks.MockSignatures) {
				m.EXPECT().BuildSignature(gomock.Any(), sum).
					Return(types.BuildSignature{}, errors.New("the bucket is down"))
			},
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name:   "when the keys do not read, it is empty",
			sha256: sum,
			setupMock: func(m *mocks.MockSignatures) {
				m.EXPECT().BuildSignature(gomock.Any(), sum).
					Return(types.BuildSignature{Key: 2}, nil)
				m.EXPECT().BuildKeys(gomock.Any()).Return(nil, errors.New("the bucket is down"))
			},
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name:      "when the binary reports no SHA-256, it is empty and reads nothing",
			setupMock: func(*mocks.MockSignatures) {},
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			m := mocks.NewMockSignatures(ctrl)
			tc.setupMock(m)

			tc.validateFunc(buildkey.Of(context.Background(), m, tc.sha256))
		})
	}
}

func (s *BuildKeyPublicTestSuite) TestWords() {
	keys := []types.BuildKey{{Number: 1, RevokedAt: at}, {Number: 2}}
	tests := []struct {
		name         string
		sig          types.BuildSignature
		validateFunc func(got string)
	}{
		{
			name: "when a key of the fleet signed a release, it is the release",
			sig:  types.BuildSignature{Key: 2, Release: "v1.4.0"},
			validateFunc: func(got string) {
				s.Equal("release v1.4.0", got)
			},
		},
		{
			name: "when a key of the fleet signed a build, it is the fleet and the key",
			sig:  types.BuildSignature{Key: 2},
			validateFunc: func(got string) {
				s.Equal("built by this fleet, key 2", got)
			},
		},
		{
			name: "when the key is revoked, it says so, also for a release",
			sig:  types.BuildSignature{Key: 1, Release: "v1.4.0"},
			validateFunc: func(got string) {
				s.Equal("signed by key 1, which is revoked", got)
			},
		},
		{
			name: "when the fleet does not have the key, it says so",
			sig:  types.BuildSignature{Key: 9},
			validateFunc: func(got string) {
				s.Equal("signed by key 9, which the fleet does not have", got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(buildkey.Words(tc.sig, keys))
		})
	}
}

func TestBuildKeyPublicTestSuite(t *testing.T) { suite.Run(t, new(BuildKeyPublicTestSuite)) }

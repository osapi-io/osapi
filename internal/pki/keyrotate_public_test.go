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

type KeyRotatePublicTestSuite struct {
	suite.Suite
}

func TestKeyRotatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(KeyRotatePublicTestSuite))
}

// failing is fs, failing fn on a path that ends with suffix.
func failing(
	fs avfs.VFS,
	fn avfs.FnVFS,
	suffix string,
) avfs.VFS {
	vfs := failfs.New(fs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, f avfs.FnVFS, fp *failfs.FailParam) error {
		if f == fn && strings.HasSuffix(fp.Path, suffix) {
			return errors.New("permission denied")
		}

		return nil
	})

	return vfs
}

// failingTo is fs, failing each rename to a path that ends with suffix.
func failingTo(
	fs avfs.VFS,
	suffix string,
) avfs.VFS {
	vfs := failfs.New(fs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, f avfs.FnVFS, fp *failfs.FailParam) error {
		if f == avfs.FnRename && strings.HasSuffix(fp.NewPath, suffix) {
			return errors.New("permission denied")
		}

		return nil
	})

	return vfs
}

// made is a file system with the agent's keys, and the manager that made
// them.
func made(
	s *KeyRotatePublicTestSuite,
	opts ...pki.Option,
) (avfs.VFS, *pki.Manager) {
	fs := memfs.New()
	m := pki.New(fs, "/keys", "agent", opts...)
	s.Require().NoError(m.LoadOrGenerate(context.Background()))

	return fs, m
}

func (s *KeyRotatePublicTestSuite) TestLoad() {
	tests := []struct {
		name    string
		fs      func() avfs.VFS
		opts    []pki.Option
		wantErr string
		isNone  bool
	}{
		{
			name: "loads the keys on the host",
			fs: func() avfs.VFS {
				fs, _ := made(s, pki.WithEncryptionKey())

				return fs
			},
			opts: []pki.Option{pki.WithEncryptionKey()},
		},
		{
			name: "loads the signing keys of a manager with no encryption key",
			fs: func() avfs.VFS {
				fs, _ := made(s)

				return fs
			},
		},
		{
			name:    "the keys are not there",
			fs:      func() avfs.VFS { return memfs.New() },
			wantErr: "the keys are not on this host",
			isNone:  true,
		},
		{
			name: "a key cannot be read",
			fs: func() avfs.VFS {
				fs, _ := made(s)

				return failing(fs, avfs.FnReadFile, ".pub")
			},
			wantErr: "read key /keys/agent.pub",
		},
		{
			name: "the private key is not a key",
			fs: func() avfs.VFS {
				fs, _ := made(s)
				s.Require().NoError(fs.WriteFile("/keys/agent.skey", []byte("no"), 0o600))

				return fs
			},
			wantErr: "decode /keys/agent.skey: private key: unknown suite ID 110",
		},
		{
			name: "the private key is not the pair of the public key",
			fs: func() avfs.VFS {
				fs, _ := made(s)
				other, _ := made(s)
				pub, err := other.ReadFile("/keys/agent.pub")
				s.Require().NoError(err)
				s.Require().NoError(fs.WriteFile("/keys/agent.pub", pub, 0o644))

				return fs
			},
			wantErr: "is not the pair of",
		},
		{
			name: "the encryption key is not a key",
			fs: func() avfs.VFS {
				fs, _ := made(s, pki.WithEncryptionKey())
				s.Require().NoError(fs.WriteFile("/keys/agent.kkey", []byte("no"), 0o600))

				return fs
			},
			opts:    []pki.Option{pki.WithEncryptionKey()},
			wantErr: "decode encryption key /keys/agent.kkey",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			m := pki.New(tt.fs(), "/keys", "agent", tt.opts...)
			err := m.Load()
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
				s.Equal(tt.isNone, errors.Is(err, pki.ErrNoKeys))

				return
			}
			s.Require().NoError(err)
			s.NotEmpty(m.Fingerprint())
		})
	}
}

func (s *KeyRotatePublicTestSuite) TestReload() {
	tests := []struct {
		name        string
		change      func(fs avfs.VFS)
		opts        []pki.Option
		wantChanged bool
		wantErr     string
		wantPrev    bool
	}{
		{
			name:   "keys that did not change",
			change: func(avfs.VFS) {},
			opts:   []pki.Option{pki.WithEncryptionKey()},
		},
		{
			name: "a rotation replaced both keys",
			change: func(fs avfs.VFS) {
				m := pki.New(fs, "/keys", "agent", pki.WithEncryptionKey())
				s.Require().NoError(m.Load())
				next, err := m.Next(context.Background())
				s.Require().NoError(err)
				s.Require().NoError(m.Promote(context.Background(), next))
			},
			opts:        []pki.Option{pki.WithEncryptionKey()},
			wantChanged: true,
			wantPrev:    true,
		},
		{
			name: "a rotation replaced the signing key of a manager with no encryption key",
			change: func(fs avfs.VFS) {
				m := pki.New(fs, "/keys", "agent")
				s.Require().NoError(m.Load())
				next, err := m.Next(context.Background())
				s.Require().NoError(err)
				s.Require().NoError(m.Promote(context.Background(), next))
			},
			wantChanged: true,
		},
		{
			name: "the keys are halfway through the renames of a rotation",
			change: func(fs avfs.VFS) {
				otherFS, _ := made(s)
				priv, err := otherFS.ReadFile("/keys/agent.skey")
				s.Require().NoError(err)
				s.Require().NoError(fs.WriteFile("/keys/agent.skey", priv, 0o600))
			},
			opts:    []pki.Option{pki.WithEncryptionKey()},
			wantErr: "is not the pair of",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs, m := made(s, tt.opts...)
			before := m.Fingerprint()
			tt.change(fs)
			changed, err := m.Reload()
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
				s.False(changed)
				s.Equal(before, m.Fingerprint())

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantChanged, changed)
			s.Equal(tt.wantChanged, before != m.Fingerprint())
			s.Equal(tt.wantPrev, m.PreviousEncryptionKey() != nil)
		})
	}
}

func (s *KeyRotatePublicTestSuite) TestNext() {
	tests := []struct {
		name    string
		fs      func(fs avfs.VFS) avfs.VFS
		opt     pki.Option
		wantErr string
		// wantMode is the mode of the new private key.
		wantMode os.FileMode
		// wantEncryption is whether a new encryption key is made.
		wantEncryption bool
	}{
		{
			name:     "makes new keys, then gives the same keys again",
			fs:       func(fs avfs.VFS) avfs.VFS { return fs },
			opt:      pki.WithEncryptionKey(),
			wantMode: 0o600,

			wantEncryption: true,
		},
		{
			name:     "a manager made WithAdminRead makes its new private key 0640",
			fs:       func(fs avfs.VFS) avfs.VFS { return fs },
			opt:      pki.WithAdminRead(),
			wantMode: 0o640,
		},
		{
			name:    "the new keys cannot be read or written",
			fs:      func(fs avfs.VFS) avfs.VFS { return failing(fs, avfs.FnOpenFile, ".next.skey") },
			opt:     pki.WithEncryptionKey(),
			wantErr: "/keys/agent.next.skey",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs, _ := made(s, tt.opt)
			m := pki.New(tt.fs(fs), "/keys", "agent", tt.opt)
			s.Require().NoError(m.Load())
			next, err := m.Next(context.Background())
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.NotEqual(m.Fingerprint(), next.Fingerprint())
			again, err := m.Next(context.Background())
			s.Require().NoError(err)
			s.Equal(next.Fingerprint(), again.Fingerprint())
			key, err := fs.Stat("/keys/agent.next.skey")
			s.Require().NoError(err)
			s.Equal(tt.wantMode, key.Mode().Perm())
			_, err = fs.Stat("/keys/agent.next.kkey")
			s.Equal(tt.wantEncryption, err == nil)
		})
	}
}

func (s *KeyRotatePublicTestSuite) TestPromote() {
	tests := []struct {
		name    string
		fn      avfs.FnVFS
		fail    string
		failTo  string
		wantErr string
	}{
		{name: "moves the new keys in place of the old ones"},
		{
			name:    "a key cannot be moved",
			fn:      avfs.FnRename,
			fail:    ".next.kkey",
			wantErr: "move /keys/agent.next.kkey to /keys/agent.kkey",
		},
		{
			name:    "the public encryption key cannot be written",
			failTo:  "/agent.epub",
			wantErr: "write the public encryption key /keys/agent.epub",
		},
		{
			name:    "the next public encryption key cannot be removed",
			fn:      avfs.FnRemove,
			fail:    ".next.epub",
			wantErr: "remove /keys/agent.next.epub",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			base, _ := made(s, pki.WithEncryptionKey())
			fs := base
			if tt.fail != "" {
				fs = failing(base, tt.fn, tt.fail)
			}
			if tt.failTo != "" {
				fs = failingTo(base, tt.failTo)
			}
			m := pki.New(fs, "/keys", "agent", pki.WithEncryptionKey())
			s.Require().NoError(m.Load())
			next, err := m.Next(context.Background())
			s.Require().NoError(err)
			err = m.Promote(context.Background(), next)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(next.Fingerprint(), m.Fingerprint())
			loaded := pki.New(base, "/keys", "agent", pki.WithEncryptionKey())
			s.Require().NoError(loaded.Load())
			s.Equal(next.Fingerprint(), loaded.Fingerprint())
			_, err = base.Stat("/keys/agent.next.skey")
			s.Error(err)
			// Only KeepReplaced keeps the old public key.
			_, err = base.Stat("/keys/agent.replaced.pub")
			s.Error(err)
			// The fingerprint covers the public encryption key: the
			// epub has the new one, and the next epub is gone.
			epub, err := base.ReadFile("/keys/agent.epub")
			s.Require().NoError(err)
			s.Equal(next.EncryptionPublicKey()+"\n", string(epub))
			_, err = base.Stat("/keys/agent.next.epub")
			s.Error(err)
		})
	}
}

func (s *KeyRotatePublicTestSuite) TestKeepReplaced() {
	tests := []struct {
		name    string
		failTo  string
		wantErr string
	}{
		{name: "keeps the public key that a Promote then replaces"},
		{
			name:    "a key that cannot be kept",
			failTo:  "/agent.replaced.pub",
			wantErr: "keep the public key that the next one replaces",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs, m := made(s)
			if tt.failTo != "" {
				m = pki.New(failingTo(fs, tt.failTo), "/keys", "agent")
				s.Require().NoError(m.Load())
			}
			old := m.PublicKey()
			err := m.KeepReplaced(context.Background())
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			next, err := m.Next(context.Background())
			s.Require().NoError(err)
			s.Require().NoError(m.Promote(context.Background(), next))
			got, err := pki.New(fs, "/keys", "agent").Replaced(context.Background())
			s.Require().NoError(err)
			s.Equal(old, got)
		})
	}
}

func (s *KeyRotatePublicTestSuite) TestReplaced() {
	tests := []struct {
		name    string
		file    string
		fail    bool
		wantErr string
	}{
		{name: "with no key that KeepReplaced kept, it is nil"},
		{
			name: "a file that does not read", fail: true,
			wantErr: "read key /keys/agent.replaced.pub",
		},
		{
			name: "a file that is not a key", file: "nope",
			wantErr: "decode key /keys/agent.replaced.pub",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs, _ := made(s)
			if tt.file != "" {
				s.Require().
					NoError(fs.WriteFile("/keys/agent.replaced.pub", []byte(tt.file), 0o640))
			}
			if tt.fail {
				fs = failing(fs, avfs.FnReadFile, ".replaced.pub")
			}
			got, err := pki.New(fs, "/keys", "agent").Replaced(context.Background())
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Nil(got)
		})
	}
}

func (s *KeyRotatePublicTestSuite) TestForgetReplaced() {
	tests := []struct {
		name    string
		keep    bool
		fail    bool
		wantErr string
	}{
		{name: "removes the key that KeepReplaced kept", keep: true},
		{name: "with no key, it does nothing"},
		{
			name: "a key that cannot be removed", keep: true, fail: true,
			wantErr: "remove /keys/agent.replaced.pub",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs, m := made(s)
			if tt.keep {
				s.Require().NoError(m.KeepReplaced(context.Background()))
			}
			if tt.fail {
				fs = failing(fs, avfs.FnRemove, ".replaced.pub")
			}
			err := pki.New(fs, "/keys", "agent").ForgetReplaced(context.Background())
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			got, err := m.Replaced(context.Background())
			s.Require().NoError(err)
			s.Nil(got)
		})
	}
}

func (s *KeyRotatePublicTestSuite) TestResume() {
	moves := [][2]string{
		{"/keys/agent.next.kkey", "/keys/agent.kkey"},
		{"/keys/agent.next.skey", "/keys/agent.skey"},
		{"/keys/agent.next.pub", "/keys/agent.pub"},
	}
	tests := []struct {
		name      string
		moved     []int
		removed   string
		noNext    bool
		other     bool
		fail      avfs.FnVFS
		suffix    string
		garbage   string
		wantMoved bool
		wantErr   string
	}{
		{name: "with no next keys, it does nothing", noNext: true},
		{name: "with each next key beside the keys, it does nothing"},
		{
			name:  "after the encryption key moved, it moves the others",
			moved: []int{0}, wantMoved: true,
		},
		{
			name:  "after the private key moved, it moves the public key",
			moved: []int{0, 1}, wantMoved: true,
		},
		{
			name:    "a next key that is gone after one that is not is not a Promote",
			removed: "/keys/agent.next.skey",
		},
		{
			name:  "keys that are not the pair of the next key",
			moved: []int{0, 1}, other: true,
			wantErr: "are halfway through a rotation, and are not the pair of the next key",
		},
		{
			name: "a key that does not read",
			fail: avfs.FnStat, wantErr: "read key /keys/agent.next.kkey",
		},
		{
			name:  "a private key whose file does not read",
			moved: []int{0}, fail: avfs.FnReadFile, suffix: "agent.next.skey",
			wantErr: "are not the pair of the next key",
		},
		{
			name:  "a public key whose file does not read",
			moved: []int{0}, fail: avfs.FnReadFile, suffix: "agent.next.pub",
			wantErr: "are not the pair of the next key",
		},
		{
			name:  "a public key that does not decode",
			moved: []int{0}, garbage: "/keys/agent.next.pub",
			wantErr: "are not the pair of the next key",
		},
		{
			name:  "a key that does not move",
			moved: []int{0}, fail: avfs.FnRename,
			wantErr: "move /keys/agent.next.skey to /keys/agent.skey",
		},
		{
			name:  "keys that do not load after the moves",
			moved: []int{0}, fail: avfs.FnReadFile, suffix: "/agent.kkey",
			wantErr: "read key /keys/agent.kkey",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			base, m := made(s, pki.WithEncryptionKey())
			want := m.PublicKey()
			if !tt.noNext {
				next, err := m.Next(context.Background())
				s.Require().NoError(err)
				want = next.PublicKey()
			}
			for _, i := range tt.moved {
				s.Require().NoError(base.Rename(moves[i][0], moves[i][1]))
			}
			if tt.removed != "" {
				s.Require().NoError(base.Remove(tt.removed))
			}
			if tt.garbage != "" {
				s.Require().NoError(base.WriteFile(tt.garbage, []byte("nope"), 0o600))
			}
			if tt.other {
				pub, _, err := pki.GenerateKey()
				s.Require().NoError(err)
				want = pub
			}
			fs := base
			if tt.fail != 0 {
				fs = failing(base, tt.fail, tt.suffix)
			}
			resumed := pki.New(fs, "/keys", "agent", pki.WithEncryptionKey())
			moved, err := resumed.Resume(context.Background(), want)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantMoved, moved)
			if !tt.wantMoved {
				return
			}
			s.Equal(want, resumed.PublicKey())
			loaded := pki.New(base, "/keys", "agent", pki.WithEncryptionKey())
			s.Require().NoError(loaded.Load())
			s.Equal(want, loaded.PublicKey())
			for _, mv := range moves {
				_, err := base.Stat(mv[0])
				s.Error(err)
			}
			epub, err := base.ReadFile("/keys/agent.epub")
			s.Require().NoError(err)
			s.Equal(loaded.EncryptionPublicKey()+"\n", string(epub))
		})
	}
}

func (s *KeyRotatePublicTestSuite) TestResumeNext() {
	moves := [][2]string{
		{"/keys/agent.next.kkey", "/keys/agent.kkey"},
		{"/keys/agent.next.skey", "/keys/agent.skey"},
		{"/keys/agent.next.pub", "/keys/agent.pub"},
	}
	tests := []struct {
		name      string
		moved     []int
		noNext    bool
		garbage   bool
		fail      bool
		wantMoved bool
		wantErr   string
	}{
		{name: "with no next keys, it does nothing", noNext: true},
		{name: "with each next key beside the keys, it does nothing"},
		{
			name:  "after the private key moved, it moves the public key",
			moved: []int{0, 1}, wantMoved: true,
		},
		{
			name:  "after the encryption key moved, it moves the others",
			moved: []int{0}, wantMoved: true,
		},
		{name: "with each key moved, it does nothing", moved: []int{0, 1, 2}},
		{
			name: "a next public key that does not decode", garbage: true,
			wantErr: "decode key /keys/agent.next.pub",
		},
		{
			name: "a next public key that does not read", fail: true,
			wantErr: "read key /keys/agent.next.pub",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			base, m := made(s, pki.WithEncryptionKey())
			want := m.PublicKey()
			if !tt.noNext {
				next, err := m.Next(context.Background())
				s.Require().NoError(err)
				want = next.PublicKey()
			}
			for _, i := range tt.moved {
				s.Require().NoError(base.Rename(moves[i][0], moves[i][1]))
			}
			if tt.garbage {
				s.Require().NoError(base.WriteFile("/keys/agent.next.pub", []byte("nope"), 0o600))
			}
			fs := base
			if tt.fail {
				fs = failing(base, avfs.FnReadFile, "agent.next.pub")
			}
			resumed := pki.New(fs, "/keys", "agent", pki.WithEncryptionKey())
			moved, err := resumed.ResumeNext(context.Background())
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantMoved, moved)
			loaded := pki.New(base, "/keys", "agent", pki.WithEncryptionKey())
			s.Require().NoError(loaded.Load(), "the keys are a pair")
			if tt.wantMoved {
				s.Equal(want, loaded.PublicKey())
			}
		})
	}
}

func (s *KeyRotatePublicTestSuite) TestDrop() {
	tests := []struct {
		name    string
		fail    bool
		wantErr string
	}{
		{name: "removes the keys"},
		{name: "a key cannot be removed", fail: true, wantErr: "remove /keys/agent.next.skey"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			base, _ := made(s, pki.WithEncryptionKey())
			fs := base
			if tt.fail {
				fs = failing(base, avfs.FnRemove, ".next.skey")
			}
			m := pki.New(fs, "/keys", "agent", pki.WithEncryptionKey())
			s.Require().NoError(m.Load())
			next, err := m.Next(context.Background())
			s.Require().NoError(err)
			err = next.Drop(context.Background())
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			for _, f := range []string{"key", "pub", "ekey", "epub"} {
				_, err := base.Stat("/keys/agent.next." + f)
				s.Error(err, f)
			}
			s.NoError(next.Drop(context.Background()), "a second drop finds nothing to remove")
		})
	}
}

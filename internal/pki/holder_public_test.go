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
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/signer"
	"github.com/osapi-io/osapi/internal/signer/signertest"
)

type HolderPublicTestSuite struct {
	suite.Suite

	dir string
}

func TestHolderPublicTestSuite(t *testing.T) { suite.Run(t, new(HolderPublicTestSuite)) }

func (s *HolderPublicTestSuite) SetupSubTest() {
	s.dir = s.T().TempDir()
}

// held is a manager of prefix whose keys a signer of s.dir holds, or a
// signer that does not answer when down is true. Its own file system is
// empty: it reads and writes no key file.
func (s *HolderPublicTestSuite) held(
	prefix string,
	down bool,
) *pki.Manager {
	socket := filepath.Join(s.T().TempDir(), "none.sock")
	if !down {
		socket = signertest.Start(s.T(), s.dir)
	}
	c := &signer.Client{Socket: socket, Timeout: 5 * time.Second}

	return pki.New(memfs.New(), "/none", prefix, pki.WithHolder(c))
}

// files is a manager of prefix that reads the key files of s.dir itself.
func (s *HolderPublicTestSuite) files(
	prefix string,
) *pki.Manager {
	return pki.New(osfs.NewWithNoIdm(), s.dir, prefix, pki.WithAdminRead())
}

func (s *HolderPublicTestSuite) TestWithHolder() {
	ctx := context.Background()
	tests := []struct {
		name         string
		down         bool
		validateFunc func(m *pki.Manager)
	}{
		{
			name: "when it loads, the signer makes the key, and the manager has the public key",
			validateFunc: func(m *pki.Manager) {
				s.Require().NoError(m.LoadOrGenerate(ctx))
				s.NoError(pki.CheckPublicKey(m.PublicKey()))
				s.Nil(m.PrivateKey())
				s.FileExists(filepath.Join(s.dir, "controller.skey"))
			},
		},
		{
			name: "when the signer does not answer, the load is the error",
			down: true,
			validateFunc: func(m *pki.Manager) {
				s.ErrorContains(m.LoadOrGenerate(ctx), "reach the signer")
				s.Nil(m.PublicKey())
			},
		},
		{
			name: "when it rotates, the next key moves in place, and the replaced key stays",
			validateFunc: func(m *pki.Manager) {
				s.Require().NoError(m.LoadOrGenerate(ctx))
				old := m.PublicKey()
				next, err := m.Next(ctx)
				s.Require().NoError(err)
				s.NotEqual(old, next.PublicKey())
				s.Require().NoError(m.KeepReplaced(ctx))
				s.Require().NoError(m.Promote(ctx, next))
				s.Equal(next.PublicKey(), m.PublicKey())
				replaced, err := m.Replaced(ctx)
				s.Require().NoError(err)
				s.Equal(old, replaced)
				s.Require().NoError(m.ForgetReplaced(ctx))
				replaced, err = m.Replaced(ctx)
				s.Require().NoError(err)
				s.Nil(replaced)
				s.NoFileExists(filepath.Join(s.dir, "controller.next.skey"))
			},
		},
		{
			name: "when the signer does not answer, a promote is the error and the key stays",
			down: true,
			validateFunc: func(m *pki.Manager) {
				next := pki.New(memfs.New(), "/none", "controller.next")
				s.ErrorContains(m.Promote(ctx, next), "reach the signer")
				s.Nil(m.PublicKey())
			},
		},
		{
			name: "when a switch stopped between its renames, a resume finishes it",
			validateFunc: func(m *pki.Manager) {
				s.Require().NoError(s.files("controller").LoadOrGenerate(ctx))
				next := s.files("controller.next")
				s.Require().NoError(next.LoadOrGenerate(ctx))
				s.Require().NoError(os.Rename(filepath.Join(s.dir, "controller.next.skey"),
					filepath.Join(s.dir, "controller.skey")))

				moved, err := m.Resume(ctx, next.PublicKey())

				s.Require().NoError(err)
				s.True(moved)
				s.Equal(next.PublicKey(), m.PublicKey())
			},
		},
		{
			name: "when no switch stopped, a resume moves nothing",
			validateFunc: func(m *pki.Manager) {
				moved, err := m.Resume(ctx, nil)
				s.Require().NoError(err)
				s.False(moved)
			},
		},
		{
			name: "when a make stopped between its renames, a resume of the next finishes it",
			validateFunc: func(m *pki.Manager) {
				s.Require().NoError(s.files("controller").LoadOrGenerate(ctx))
				next := s.files("controller.next")
				s.Require().NoError(next.LoadOrGenerate(ctx))
				s.Require().NoError(os.Rename(filepath.Join(s.dir, "controller.next.skey"),
					filepath.Join(s.dir, "controller.skey")))

				moved, err := m.ResumeNext(ctx)

				s.Require().NoError(err)
				s.True(moved)
				s.Equal(next.PublicKey(), m.PublicKey())
			},
		},
		{
			name: "when no make stopped, a resume of the next moves nothing",
			validateFunc: func(m *pki.Manager) {
				moved, err := m.ResumeNext(ctx)
				s.Require().NoError(err)
				s.False(moved)
			},
		},
		{
			name: "when the signer does not answer, a resume is the error",
			down: true,
			validateFunc: func(m *pki.Manager) {
				_, err := m.Resume(ctx, nil)
				s.ErrorContains(err, "reach the signer")
				_, err = m.ResumeNext(ctx)
				s.ErrorContains(err, "reach the signer")
			},
		},
		{
			name: "when it drops the keys, the signer removes their files",
			validateFunc: func(m *pki.Manager) {
				s.Require().NoError(m.LoadOrGenerate(ctx))
				s.Require().NoError(m.Drop(ctx))
				s.NoFileExists(filepath.Join(s.dir, "controller.skey"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(s.held("controller", tc.down))
		})
	}
}

func (s *HolderPublicTestSuite) TestSignContext() {
	tests := []struct {
		name string
		// held is a manager whose keys the signer holds.
		held         bool
		validateFunc func(m *pki.Manager, sig []byte, err error)
	}{
		{
			name: "when the signer holds the key, it signs, and the public key verifies it",
			held: true,
			validateFunc: func(m *pki.Manager, sig []byte, err error) {
				s.Require().NoError(err)
				s.True(pki.Verified(m.PublicKey(), []byte("data"), sig))
			},
		},
		{
			name: "when the manager has the key, it signs with it",
			validateFunc: func(m *pki.Manager, sig []byte, err error) {
				s.Require().NoError(err)
				s.True(pki.Verified(m.PublicKey(), []byte("data"), sig))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := s.files("controller")
			if tc.held {
				m = s.held("controller", false)
			}
			s.Require().NoError(m.LoadOrGenerate(context.Background()))

			sig, err := m.SignContext(context.Background(), []byte("data"))

			tc.validateFunc(m, sig, err)
		})
	}
}

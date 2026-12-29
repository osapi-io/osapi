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
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
)

type KeysPublicTestSuite struct {
	suite.Suite
}

// signerKeys are the keys of the signer in keyDir of a file system with the
// key of the vault default, which is key, or with no key when key is empty.
func (s *KeysPublicTestSuite) signerKeys(
	key string,
) natsvault.Keys {
	fs := avfs.VFS(memfs.New())
	if key != "" {
		s.Require().NoError(fs.MkdirAll(keyDir, 0o700))
		s.Require().NoError(fs.WriteFile(defaultKey, []byte(key), 0o600))
	}

	return natsvault.Keys{FS: fs, Dir: keyDir}
}

func (s *KeysPublicTestSuite) TestKeyFile() {
	tests := []struct {
		name string
		dir  string
		want string
	}{
		{
			name: "when the vault is default, it is vault-default.key in the directory",
			dir:  "/var/lib/osapi/signer",
			want: "/var/lib/osapi/signer/vault-default.key",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, natsvault.KeyFile(tc.dir, "default"))
		})
	}
}

func (s *KeysPublicTestSuite) TestLoad() {
	tests := []struct {
		name    string
		key     string
		wantErr string
	}{
		{
			name: "when the file has a key, it reads it",
			key:  strings.Repeat("ab", 32),
		},
		{
			name:    "when the file is not there, it tells who makes it",
			wantErr: `read the key of vault "default": open /var/lib/osapi/signer/vault-default.key: `,
		},
		{
			name: "when the file is not a key, it names it",
			key:  "x",
			wantErr: "the vault key /var/lib/osapi/signer/vault-default.key: line 1: " +
				"a vault key is 64 hex digits",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ring, err := s.signerKeys(tc.key).Load("default")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(1, ring.Len())
		})
	}
}

func (s *KeysPublicTestSuite) TestSeal() {
	tests := []struct {
		name         string
		key          string
		validateFunc func(keys natsvault.Keys, id string, data []byte, err error)
	}{
		{
			name: "when the vault has its key, the data opens with the key and the same aad",
			key:  strings.Repeat("ab", 32),
			validateFunc: func(keys natsvault.Keys, id string, data []byte, err error) {
				s.Require().NoError(err)
				s.NotContains(string(data), "hunter2")
				value, err := keys.Open(context.Background(), "default", id, data, []byte("a"))
				s.Require().NoError(err)
				s.Equal("hunter2", string(value))
				_, err = keys.Open(context.Background(), "default", id, data, []byte("b"))
				s.ErrorContains(err, "the value does not decrypt")
			},
		},
		{
			name: "when the vault has no key, it is the error",
			validateFunc: func(_ natsvault.Keys, id string, data []byte, err error) {
				s.ErrorContains(err, `read the key of vault "default": `)
				s.Empty(id)
				s.Nil(data)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			keys := s.signerKeys(tc.key)

			id, data, err := keys.Seal(context.Background(), "default", []byte("hunter2"),
				[]byte("a"))

			tc.validateFunc(keys, id, data, err)
		})
	}
}

func (s *KeysPublicTestSuite) TestOpen() {
	tests := []struct {
		name    string
		key     string
		wantErr string
	}{
		{
			name: "when the vault has the key of the data, it is the value",
			key:  strings.Repeat("ab", 32),
		},
		{
			name:    "when the vault has no key, it is the error",
			wantErr: `read the key of vault "default": `,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			sealed := s.signerKeys(strings.Repeat("ab", 32))
			id, data, err := sealed.Seal(context.Background(), "default", []byte("x"), nil)
			s.Require().NoError(err)

			value, err := s.signerKeys(tc.key).Open(context.Background(), "default", id, data, nil)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal("x", string(value))
		})
	}
}

func TestKeysPublicTestSuite(t *testing.T) {
	suite.Run(t, new(KeysPublicTestSuite))
}

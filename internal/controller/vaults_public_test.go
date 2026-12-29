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

package controller_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
	"github.com/osapi-io/osapi/internal/signer/signertest"
)

type VaultsPublicTestSuite struct {
	suite.Suite
}

func TestVaultsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(VaultsPublicTestSuite))
}

func (s *VaultsPublicTestSuite) TestMakeVaultKeys() {
	ctx := context.Background()
	tests := []struct {
		name         string
		specs        []vault.Spec
		setup        func(dir string)
		validateFunc func(dir string, log string, err error)
	}{
		{
			name:  "when the signer has no key of a vault, it makes it with mode 0640 and logs it",
			specs: []vault.Spec{{Name: "default", Type: "nats"}},
			validateFunc: func(dir string, log string, err error) {
				s.Require().NoError(err)
				info, err := os.Stat(natsvault.KeyFile(dir, "default"))
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o640), info.Mode().Perm())
				s.Contains(log, "vault key created")
				s.Contains(log, "name=default")
			},
		},
		{
			name:  "when the signer has the key of a vault, it never replaces it",
			specs: []vault.Spec{{Name: "default", Type: "nats"}},
			setup: func(dir string) {
				_, err := natsvault.CreateKey(
					ctx,
					osfs.NewWithNoIdm(),
					natsvault.KeyFile(dir, "default"),
				)
				s.Require().NoError(err)
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "before"),
					s.read(natsvault.KeyFile(dir, "default")), 0o600))
			},
			validateFunc: func(dir string, log string, err error) {
				s.Require().NoError(err)
				s.Equal(
					s.read(filepath.Join(dir, "before")),
					s.read(natsvault.KeyFile(dir, "default")),
				)
				s.Empty(log)
			},
		},
		{
			name:  "when a vault is of another type, the signer makes no key",
			specs: []vault.Spec{{Name: "other", Type: "vault"}},
			validateFunc: func(dir string, log string, err error) {
				s.Require().NoError(err)
				s.NoFileExists(natsvault.KeyFile(dir, "other"))
				s.Empty(log)
			},
		},
		{
			name:  "when the signer cannot read the key of a vault, it is the error",
			specs: []vault.Spec{{Name: "default", Type: "nats"}},
			setup: func(dir string) {
				s.Require().NoError(os.Mkdir(natsvault.KeyFile(dir, "default"), 0o700))
			},
			validateFunc: func(_ string, _ string, err error) {
				s.ErrorContains(err, `vault "default": make its key: `)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir := s.T().TempDir()
			socket := signertest.Start(s.T(), dir)
			if tc.setup != nil {
				tc.setup(dir)
			}
			var log bytes.Buffer

			err := controller.ExportMakeVaultKeys(ctx, slog.New(slog.NewTextHandler(&log, nil)),
				socket, tc.specs)

			tc.validateFunc(dir, log.String(), err)
		})
	}
}

// read is the content of the file at path.
func (s *VaultsPublicTestSuite) read(
	path string,
) []byte {
	data, err := os.ReadFile(path)
	s.Require().NoError(err)

	return data
}

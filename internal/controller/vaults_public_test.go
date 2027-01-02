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
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/natsrevoke"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/mocks"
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

// probed is a set of the vaults names, of a type of the tests whose read of
// the probe gives err of each vault, and the config with timeout.
func (s *VaultsPublicTestSuite) probed(
	errs map[string]error,
	names ...string,
) (*vault.Set, config.Config) {
	ctrl := gomock.NewController(s.T())
	vault.Register(vault.Define[struct{}]("probed", "A store of the tests of the health", nil,
		func(_ context.Context, _ vault.Env, spec vault.Spec, _ struct{}) (vault.Vault, error) {
			m := mocks.NewMockVault(ctrl)
			m.EXPECT().Meta(gomock.Any(), vault.ProbeKey).
				Return(vault.Meta{}, errs[spec.Name]).AnyTimes()

			return m, nil
		},
	))
	s.T().Cleanup(func() { vault.Unregister("probed") })
	specs := make([]vault.Spec, 0, len(names))
	for _, n := range names {
		specs = append(specs, vault.Spec{Name: n, Type: "probed"})
	}
	set, err := vault.Open(context.Background(), vault.Env{}, specs)
	s.Require().NoError(err)
	var cfg config.Config
	cfg.Controller.Secrets.Timeout = "1s"

	return set, cfg
}

func (s *VaultsPublicTestSuite) TestVaultConditions() {
	tests := []struct {
		name string
		errs map[string]error
		// names are the vaults; none gives the controller no condition.
		names        []string
		validateFunc func(conds func(ctx context.Context) []job.Condition)
	}{
		{
			name: "when the controller has no vault, it has no condition of the vaults",
			validateFunc: func(conds func(ctx context.Context) []job.Condition) {
				s.Nil(conds)
			},
		},
		{
			name:  "when each vault answers, VaultUnreachable is false",
			errs:  map[string]error{"dev": vault.ErrNotFound},
			names: []string{"default", "dev"},
			validateFunc: func(conds func(ctx context.Context) []job.Condition) {
				got := conds(context.Background())
				s.Require().Len(got, 1)
				s.Equal("VaultUnreachable", string(got[0].Type))
				s.False(got[0].Status)
				s.Empty(got[0].Reason)
			},
		},
		{
			name:  "when a vault does not answer, VaultUnreachable is true and names it, and keeps its time",
			errs:  map[string]error{"prod": errors.New("connection refused")},
			names: []string{"default", "prod"},
			validateFunc: func(conds func(ctx context.Context) []job.Condition) {
				first := conds(context.Background())
				s.Require().Len(first, 1)
				s.True(first[0].Status)
				s.Equal("prod does not answer in 1s", first[0].Reason)
				time.Sleep(time.Millisecond)
				again := conds(context.Background())
				s.Equal(first[0].LastTransitionTime, again[0].LastTransitionTime)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var set *vault.Set
			var cfg config.Config
			if len(tc.names) > 0 {
				set, cfg = s.probed(tc.errs, tc.names...)
			}

			conds, err := controller.ExportVaultConditions(set, cfg)
			s.Require().NoError(err)
			tc.validateFunc(conds)
		})
	}
}

func (s *VaultsPublicTestSuite) TestAllConditions() {
	tests := []struct {
		name string
		from []func(ctx context.Context) []job.Condition
		want []string
	}{
		{name: "when no part has conditions, there are none"},
		{
			name: "when parts have conditions, each is in their order, and a nil part adds none",
			from: []func(ctx context.Context) []job.Condition{
				func(context.Context) []job.Condition { return []job.Condition{{Type: "AuditSinkBehind"}} },
				nil,
				func(context.Context) []job.Condition { return []job.Condition{{Type: "VaultUnreachable"}} },
			},
			want: []string{"AuditSinkBehind", "VaultUnreachable"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, c := range controller.ExportAllConditions(tc.from...)(context.Background()) {
				got = append(got, string(c.Type))
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *VaultsPublicTestSuite) TestRevocationConditions() {
	tests := []struct {
		name    string
		revoker *natsrevoke.Revoker
		want    []string
	}{
		{name: "when the controller has no revoker, there are none"},
		{
			name:    "when the controller has a revoker, it has RevocationsNear",
			revoker: natsrevoke.New(natsrevoke.Config{Logger: slog.New(slog.DiscardHandler)}),
			want:    []string{"RevocationsNear"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, c := range controller.ExportAllConditions(
				controller.ExportRevocationConditions(tc.revoker),
			)(context.Background()) {
				got = append(got, string(c.Type))
			}
			s.Equal(tc.want, got)
		})
	}
}

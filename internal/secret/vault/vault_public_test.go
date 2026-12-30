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

package vault_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/mocks"
	"github.com/osapi-io/osapi/internal/wiring"
)

// testConfig is the config block of the type that the tests register.
type testConfig struct {
	Address string `mapstructure:"address" validate:"required" doc:"The address of the store."`
	Port    int    `mapstructure:"port"                        doc:"The port of the store."`
}

type VaultPublicTestSuite struct {
	suite.Suite
}

// registerTypes registers two types for a test, and removes them when
// the test ends: test, whose config block is a testConfig that it puts in
// built, plain, with no config and no check, and closed, with no open.
func registerTypes(
	t *testing.T,
	ctrl *gomock.Controller,
	built *testConfig,
) {
	vault.Register(vault.Define(
		"test", "A store for the tests",
		func(cfg testConfig) error {
			switch cfg.Address {
			case "bad":
				return errors.Join(errors.New("bad address"), errors.New("bad port"))
			case "odd":
				return errors.New("odd address")
			}

			return nil
		},
		func(_ context.Context, _ vault.Env, _ vault.Spec, cfg testConfig) (vault.Vault, error) {
			*built = cfg
			if cfg.Address == "fail" {
				return nil, errors.New("no answer")
			}
			v := mocks.NewMockVault(ctrl)

			return v, nil
		},
	))
	vault.Register(vault.Define[struct{}]("plain", "A store with no check", nil,
		func(context.Context, vault.Env, vault.Spec, struct{}) (vault.Vault, error) {
			return mocks.NewMockVault(ctrl), nil
		},
	))
	vault.Register(vault.Define[struct{}]("closed", "A store with no open", nil, nil))
	t.Cleanup(func() {
		vault.Unregister("test")
		vault.Unregister("plain")
		vault.Unregister("closed")
	})
}

func (s *VaultPublicTestSuite) SetupTest() {
	registerTypes(s.T(), gomock.NewController(s.T()), &testConfig{})
}

func (s *VaultPublicTestSuite) TestRegister() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a type is registered twice, it is a wiring error that names the two packages",
			validateFunc: func() {
				const pkg = "github.com/osapi-io/osapi/internal/secret/vault_test"
				//nolint:errcheck // it clears the errors of SetupTest
				_ = wiring.Take()
				first, ok := vault.Lookup("test")
				s.Require().True(ok)
				vault.Register(vault.Define[struct{}]("test", "Again", nil, nil))
				s.EqualError(
					wiring.Take(),
					`vault type "test" is registered by `+pkg+" and again by "+pkg+
						": rename one of them",
				)
				got, _ := vault.Lookup("test")
				s.Equal(first.Doc, got.Doc)
			},
		},
		{
			name: "when a type is registered by a package, RegisteredBy names it",
			validateFunc: func() {
				vault.RegisterBy(vault.Define[struct{}]("acme.store", "A store", nil, nil),
					"example.com/acme/store")
				defer vault.Unregister("acme.store")
				s.Equal("example.com/acme/store", vault.RegisteredBy("acme.store"))
				s.Equal("github.com/osapi-io/osapi/internal/secret/vault_test",
					vault.RegisteredBy("test"))
				s.Empty(vault.RegisteredBy("none"))
			},
		},
		{
			name: "when a package outside osapi registers a name with no dot, it is a wiring error",
			validateFunc: func() {
				//nolint:errcheck // it clears the errors of SetupTest
				_ = wiring.Take()
				vault.RegisterBy(vault.Define[struct{}]("onepassword", "A store", nil, nil),
					"example.com/acme/store")
				defer vault.Unregister("onepassword")
				s.EqualError(
					wiring.Take(),
					`vault type "onepassword" of example.com/acme/store has no dot: `+
						"name the type of an extension <vendor>.<name>",
				)
				_, ok := vault.Lookup("onepassword")
				s.False(ok)
				s.Empty(vault.RegisteredBy("onepassword"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *VaultPublicTestSuite) TestLookup() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the type is registered, it is the type",
			validateFunc: func() {
				t, ok := vault.Lookup("test")
				s.True(ok)
				s.Equal("A store for the tests", t.Doc)
				s.Equal("testConfig", t.Config.Name())
			},
		},
		{
			name: "when the type is not registered, it is not found",
			validateFunc: func() {
				_, ok := vault.Lookup("nope")
				s.False(ok)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *VaultPublicTestSuite) TestTypes() {
	types := vault.Types()
	names := make([]string, 0, len(types))
	for _, t := range types {
		names = append(names, t.Name)
	}

	s.Equal([]string{"closed", "plain", "test"}, names, "sorted by name")
}

func (s *VaultPublicTestSuite) TestTypeOf() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the type is registered, it is the type",
			validateFunc: func() {
				t, err := vault.TypeOf(vault.Spec{Name: "default", Type: "test"})
				s.Require().NoError(err)
				s.Equal("test", t.Name)
			},
		},
		{
			name: "when the type is not registered, it is an error that lists the types",
			validateFunc: func() {
				_, err := vault.TypeOf(vault.Spec{Name: "default", Type: "nope"})
				s.EqualError(
					err,
					`vault "default": type "nope" is not a type of vault: the types are closed, plain, test`,
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *VaultPublicTestSuite) TestDecode() {
	t, _ := vault.Lookup("test")
	tests := []struct {
		name    string
		config  map[string]any
		want    testConfig
		wantErr string
	}{
		{
			name:   "when the block has the keys of the struct decodes it",
			config: map[string]any{"address": "https://vault:8200", "port": "8200"},
			want:   testConfig{Address: "https://vault:8200", Port: 8200},
		},
		{
			name: "when there is no block is the zero struct",
		},
		{
			name:    "when the block has a key that the struct does not have refuses it",
			config:  map[string]any{"adress": "x", "zone": "y"},
			wantErr: `vault "default": config: the type test has no setting adress, zone`,
		},
		{
			name:    "when a value does not decode to its field refuses it",
			config:  map[string]any{"port": "high"},
			wantErr: `vault "default": config: `,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := t.Decode(vault.Spec{Name: "default", Type: "test", Config: tc.config})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *VaultPublicTestSuite) TestCheck() {
	tests := []struct {
		name string
		typ  string
		cfg  any
		want []string
	}{
		{name: "when the block is good, it passes", typ: "test", cfg: testConfig{Address: "x"}},
		{
			name: "when the block is bad, it is each error of the type",
			typ:  "test",
			cfg:  testConfig{Address: "bad"},
			want: []string{"bad address", "bad port"},
		},
		{
			name: "when the block has one problem, it is the one error of the type",
			typ:  "test",
			cfg:  testConfig{Address: "odd"},
			want: []string{"odd address"},
		},
		{
			name: "when the type has no check, it passes",
			typ:  "plain",
			cfg:  struct{}{},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			t, _ := vault.Lookup(tc.typ)
			var got []string
			for _, err := range t.Check(tc.cfg) {
				got = append(got, err.Error())
			}
			s.Equal(tc.want, got)
		})
	}
}

func TestVaultPublicTestSuite(t *testing.T) {
	suite.Run(t, new(VaultPublicTestSuite))
}

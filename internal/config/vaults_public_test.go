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

package config_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/secret/vault"
)

// storeConfig is the config block of the type store, which the tests
// register.
type storeConfig struct {
	Address string `mapstructure:"address" validate:"required" doc:"The address of the store."`
}

type VaultsPublicTestSuite struct {
	suite.Suite
}

func TestVaultsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(VaultsPublicTestSuite))
}

func (s *VaultsPublicTestSuite) SetupTest() {
	vault.Register(vault.Define("store", "A store for the tests",
		func(cfg storeConfig) error {
			if cfg.Address == "bad" {
				return errors.Join(errors.New("bad address"), errors.New("bad zone"))
			}

			return nil
		},
		func(context.Context, vault.Env, vault.Spec, storeConfig) (vault.Vault, error) {
			return nil, nil
		},
	))
}

func (s *VaultsPublicTestSuite) TearDownTest() {
	vault.Unregister("store")
}

// vaultProblems are the problems of the rule vault in a valid config with
// specs as its vaults.
func (s *VaultsPublicTestSuite) vaultProblems(
	specs []vault.Spec,
) []config.Problem {
	var c config.Config
	c.Controller.API.Port = 8080
	c.Controller.API.Security.SigningKeys = []config.SigningKey{
		{ID: "k1", Key: "0123456789abcdef0123456789abcdef"},
	}
	c.Controller.Client.Security.BearerToken = "token"
	c.Controller.NATS.URLs = []string{"nats://localhost:4222"}
	c.Agent.NATS.URLs = []string{"nats://localhost:4222"}
	c.Agent.MaxJobs = 1
	c.Agent.Consumer.MaxWaiting = 1
	c.Agent.Conditions = config.AgentConditions{
		MemoryPressureThreshold: 90, HighLoadMultiplier: 2, DiskPressureThreshold: 90,
	}
	c.NATS.Stream = config.NATSStream{Name: "JOBS", Subjects: "jobs.>"}
	c.NATS.KV.Bucket = "job-queue"
	c.NATS.Registry.Bucket = "agent-registry"
	c.Controller.Secrets.Vaults = specs
	c.Controller.Secrets.Timeout = "3s"
	c = withKeys(c)

	var out []config.Problem
	for _, p := range config.Validate(context.Background(), &c) {
		if p.Rule == config.RuleVault || strings.HasPrefix(p.Key, "controller.secrets") {
			p.Fix = ""
			out = append(out, p)
		}
	}

	return out
}

func (s *VaultsPublicTestSuite) TestVaultProblems() {
	tests := []struct {
		name  string
		specs []vault.Spec
		want  []config.Problem
	}{
		{
			name: "when each vault is valid there is no problem",
			specs: []vault.Spec{
				{Name: "default", Type: "nats"},
				{
					Name:    "prod",
					Type:    "store",
					Targets: []string{"group:prod"},
					Config:  map[string]any{"address": "a"},
				},
			},
		},
		{
			name: "when two vaults have one name names the second",
			specs: []vault.Spec{
				{Name: "default", Type: "nats"},
				{Name: "default", Type: "nats"},
			},
			want: []config.Problem{
				{
					Rule:    config.RuleVault,
					Key:     "controller.secrets.vaults[1].name",
					Message: `is "default", as vault 0 is: each vault needs its own name`,
				},
			},
		},
		{
			name:  "when a type is not registered names the types",
			specs: []vault.Spec{{Name: "default", Type: "nope"}},
			want: []config.Problem{
				{
					Rule:    config.RuleVault,
					Key:     "controller.secrets.vaults[0].type",
					Message: `vault "default": type "nope" is not a type of vault: the types are nats, store`,
				},
			},
		},
		{
			name: "when the config block has a key that the type does not take names it",
			specs: []vault.Spec{
				{Name: "prod", Type: "store", Config: map[string]any{"adress": "a"}},
			},
			want: []config.Problem{{
				Rule:    config.RuleVault,
				Key:     "controller.secrets.vaults[0].config",
				Message: `vault "prod": config: the type store has no setting adress`,
			}},
		},
		{
			name:  "when a value of the config block breaks its rule names its key",
			specs: []vault.Spec{{Name: "prod", Type: "store"}},
			want: []config.Problem{{
				Rule:    config.RuleVault,
				Key:     "controller.secrets.vaults[0].config.address",
				Message: `breaks its rule "required"`,
			}},
		},
		{
			name: "when the check of the type fails gives each of its problems on the block",
			specs: []vault.Spec{{
				Name: "prod", Type: "store", Config: map[string]any{"address": "bad"},
			}},
			want: []config.Problem{
				{
					Rule:    config.RuleVault,
					Key:     "controller.secrets.vaults[0].config",
					Message: "bad address",
				},
				{
					Rule:    config.RuleVault,
					Key:     "controller.secrets.vaults[0].config",
					Message: "bad zone",
				},
			},
		},
		{
			name:  "when a vault has no valid name it is a value problem",
			specs: []vault.Spec{{Name: "a/b", Type: "nats"}},
			want: []config.Problem{
				{
					Rule:    config.RuleValue,
					Key:     "controller.secrets.vaults[0].name",
					Message: `breaks its rule "resource_name": "a/b" is not a valid name (expected: ^[a-zA-Z0-9_-]+$)`,
				},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, s.vaultProblems(tc.specs))
		})
	}
}

func (s *VaultsPublicTestSuite) TestVaultKeys() {
	keys := config.VaultKeys()
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		names = append(names, k.Name)
		s.Empty(k.Env, k.Name)
	}

	s.Equal([]string{
		"controller.secrets.vaults[].name",
		"controller.secrets.vaults[].type",
		"controller.secrets.vaults[].targets",
		"controller.secrets.vaults[].config",
		"controller.secrets.vaults[].config.address",
	}, names, "a type with no settings, nats, adds none")
	s.Equal("Type store: The address of the store.", config.VaultKeys()[4].Doc)
}

func (s *VaultsPublicTestSuite) TestVaultTypeKeys() {
	tests := []struct {
		name string
		typ  vault.Type
		// validateFunc gets each key of the type by its name, without the
		// Go type that a Key keeps.
		validateFunc func(map[string]config.Key)
	}{
		{
			name: "when a key is required it has its rules and its doc, by its name in the block",
			typ:  vault.Define[storeConfig]("acme.store", "Each secret in the store.", nil, nil),
			validateFunc: func(keys map[string]config.Key) {
				s.Equal(config.Key{
					Name:     "address",
					Type:     "string",
					Validate: "required",
					Doc:      "The address of the store.",
				}, keys["address"])
			},
		},
		{
			name: "when the config is not a struct the type has no keys",
			typ:  vault.Define[*struct{}]("acme.pointer", "A pointer.", nil, nil),
			validateFunc: func(keys map[string]config.Key) {
				s.Empty(keys)
			},
		},
		{
			name: "when the type has no config it has no keys",
			typ:  vault.Type{Name: "acme.none"},
			validateFunc: func(keys map[string]config.Key) {
				s.Empty(keys)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			keys := map[string]config.Key{}
			for _, k := range config.VaultTypeKeys(tt.typ) {
				keys[k.Name] = config.Key{
					Name: k.Name, Type: k.Type, Default: k.Default,
					Validate: k.Validate, Doc: k.Doc, Env: k.Env,
				}
			}

			tt.validateFunc(keys)
		})
	}
}

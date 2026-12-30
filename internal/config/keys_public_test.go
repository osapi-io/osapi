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
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

// kvSettings is a behavior's declared settings, for these tests.
type kvSettings struct {
	Dir   string `mapstructure:"dir"   doc:"Where it writes."  validate:"required"`
	Level int    `mapstructure:"level" doc:"How much it says." validate:"max=5"`
	Limit struct {
		Max int `mapstructure:"max" doc:"The most it keeps."`
	} `mapstructure:"limit"`
}

// kvGroup is an endpoint group with settings. The endpoint registry has no
// reset, so it is registered one time for the package's tests.
var kvGroup = endpoint.Register(endpoint.Define("kvgroup", "Key values",
	endpoint.Config(kvSettings{Dir: "/var/kvgroup", Level: 2})))

// acmeKV is the behavior acme.kv of an extension, with the settings of kv.
var acmeKV *behavior.Behavior

// registerKV registers a behavior with settings, one without, and acmeKV,
// and returns the first.
func registerKV() *behavior.Behavior {
	behavior.Reset()
	defaults := kvSettings{Dir: "/var/kv", Level: 1}
	defaults.Limit.Max = 10
	b := behavior.Register(
		behavior.Define("kv", "Key values", behavior.Node, behavior.Config(defaults)),
	)
	behavior.Register(behavior.Define("plain", "No settings", behavior.Node))
	acmeKV = behavior.Register(
		behavior.Define("acme.kv", "Key values", behavior.Node, behavior.Config(defaults)),
	)

	return b
}

type KeysPublicTestSuite struct {
	suite.Suite
}

func (s *KeysPublicTestSuite) SetupTest() {
	registerKV()
}

func (s *KeysPublicTestSuite) TearDownTest() {
	behavior.Reset()
}

func (s *KeysPublicTestSuite) TestEnvName() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it is OSAPI and the key in capitals",
			validateFunc: func() {
				s.Equal("OSAPI_CONTROLLER_API_PORT", config.EnvName("controller.api.port"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestDocsHaveNoDash: osapi config default get prints each doc, so a doc
// keeps to the plain punctuation of the project's pages, with no em dash.
func (s *KeysPublicTestSuite) TestDocsHaveNoDash() {
	for _, k := range config.Keys() {
		s.NotContains(k.Doc, "\u2014", "the doc of %s", k.Name)
	}
}

func (s *KeysPublicTestSuite) TestKeys() {
	keys := config.Keys()
	byName := map[string]config.Key{}
	for _, k := range keys {
		byName[k.Name] = k
	}

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when an endpoint group declares settings, they are under controller.endpoints",
			validateFunc: func() {
				k := byName["controller.endpoints.kvgroup.dir"]
				s.Equal("kvgroup", k.Group)
				s.Equal("/var/kvgroup", k.Default)
				s.Equal("OSAPI_CONTROLLER_ENDPOINTS_KVGROUP_DIR", k.Env)
				s.Empty(k.Behavior)
			},
		},
		{
			name: "when every key has a description",
			validateFunc: func() {
				for _, k := range keys {
					s.NotEmpty(k.Doc, k.Name)
				}
			},
		},
		{
			name: "when every key has a default, or says why it is a choice",
			validateFunc: func() {
				for _, k := range keys {
					if k.Behavior != "" || k.Group != "" {
						continue
					}
					s.True(
						k.Default != nil || k.Choice != "",
						"%s has no default: declare one where its section is owned, or tag it choice:\"<why>\"",
						k.Name,
					)
				}
			},
		},
		{
			name: "when a key carries its type, default, env and constraints",
			validateFunc: func() {
				s.Equal(config.Key{
					Name:     "controller.api.port",
					Env:      "OSAPI_CONTROLLER_API_PORT",
					Type:     "int",
					Default:  8080,
					Validate: "min=1,max=65535",
					Doc:      byName["controller.api.port"].Doc,
				}, config.Untyped(byName["controller.api.port"]))
			},
		},
		{
			name: "when lists, maps, floats, bools and pointers have their types",
			validateFunc: func() {
				s.Equal("list", byName["controller.api.security.cors.allow_origins"].Type)
				s.Equal("map", byName["agent.labels"].Type)
				s.Equal("float", byName["agent.conditions.high_load_multiplier"].Type)
				s.Equal("bool", byName["controller.ui.enabled"].Type)
			},
		},
		{
			name: "when passwords, keys and tokens are secret",
			validateFunc: func() {
				s.True(byName["controller.api.security.signing_keys"].Secret)
				s.True(byName["controller.client.security.bearer_token"].Secret)
				s.True(byName["agent.nats.auth.password"].Secret)
				s.False(byName["controller.api.port"].Secret)
			},
		},
		{
			name: "when a field has no mapstructure name or is unexported, it is not a key",
			validateFunc: func() {
				type settings struct {
					Port     int `mapstructure:"port"`
					Internal string
					hidden   string `mapstructure:"hidden"`
				}
				_ = settings{}.hidden

				got := config.KeysOf(reflect.TypeFor[settings]())
				s.Len(got, 1)
				s.Equal("port", got[0].Name)
			},
		},
		{
			name: "when a behavior declares settings, they are keys under behaviors.<name>",
			validateFunc: func() {
				s.Equal(config.Key{
					Name:     "behaviors.kv.dir",
					Env:      "OSAPI_BEHAVIORS_KV_DIR",
					Type:     "string",
					Default:  "/var/kv",
					Validate: "required",
					Doc:      "Where it writes.",
					Behavior: "kv",
					Flag:     "kv-dir",
				}, config.Untyped(byName["behaviors.kv.dir"]))
				s.Equal("kv-limit-max", byName["behaviors.kv.limit.max"].Flag)
				s.Equal(10, byName["behaviors.kv.limit.max"].Default)
			},
		},
		{
			name: "when an extension's behavior declares settings, its key keeps the dot",
			validateFunc: func() {
				k := byName["behaviors.acme.kv.dir"]
				s.Equal("OSAPI_BEHAVIORS_ACME_KV_DIR", k.Env)
				s.Equal("acme.kv", k.Behavior)
				s.Equal("acme.kv-dir", k.Flag)
			},
		},
		{
			name: "when a behavior declares no settings, it adds no keys",
			validateFunc: func() {
				for name := range byName {
					s.False(strings.HasPrefix(name, "behaviors.plain"), name)
				}
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *KeysPublicTestSuite) TestDecode() {
	tests := []struct {
		name string
		key  string
		// made is a key that the test makes, not one of the config.
		made    bool
		value   any
		want    any
		wantErr string
	}{
		{name: "when the key is a bool, it is the bool", key: "debug", value: true, want: true},
		{name: "when the key is an int, it is the int", key: "agent.max_jobs", value: 8, want: 8},
		{
			name:  "when the key is an int and JSON gives a whole number, it is the int",
			key:   "agent.max_jobs",
			value: 8.0,
			want:  8,
		},
		{
			name:  "when the key is a float, it is the float",
			key:   "agent.conditions.high_load_multiplier",
			value: 2.5,
			want:  2.5,
		},
		{
			name:  "when the key is a text, it is the text",
			key:   "agent.facts.interval",
			value: "5m",
			want:  "5m",
		},
		{
			name:  "when the key is a list, each item is of the type of the list",
			key:   "agent.facts.disabled",
			value: []any{"docker"},
			want:  []string{"docker"},
		},
		{
			name:  "when the key is a map, each value is of the type of the map",
			key:   "agent.labels",
			value: map[string]any{"group": "web"},
			want:  map[string]string{"group": "web"},
		},
		{
			name:    "when the text is a number of an int key, it is an error",
			key:     "agent.max_jobs",
			value:   "8",
			wantErr: "expected type 'int'",
		},
		{
			name:    "when a number is not whole for an int key, it is an error",
			key:     "agent.max_jobs",
			value:   8.5,
			wantErr: "8.5 is not a whole number",
		},
		{
			name:    "when a text is a list key, it is an error",
			key:     "agent.facts.disabled",
			value:   "docker",
			wantErr: "source data must be an array or slice",
		},
		{
			name:    "when an item of a list of a struct has a field that it does not have, it is an error",
			key:     "controller.secrets.vaults",
			value:   []any{map[string]any{"name": "default", "nope": 1}},
			wantErr: "invalid keys: nope",
		},
		{
			name:    "when the key was not read from the config, it has no type",
			key:     "made.by.hand",
			made:    true,
			value:   1,
			wantErr: "made.by.hand has no type",
		},
	}

	keys := map[string]config.Key{}
	for _, k := range config.Keys() {
		keys[k.Name] = k
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			k := keys[tc.key]
			if tc.made {
				k = config.Key{Name: tc.key}
			}

			got, err := k.Decode(tc.value)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func TestKeysPublicTestSuite(t *testing.T) {
	suite.Run(t, new(KeysPublicTestSuite))
}

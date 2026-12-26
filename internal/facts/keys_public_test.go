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

package facts_test

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/jsontag"
)

type KeysPublicTestSuite struct {
	suite.Suite
}

func (s *KeysPublicTestSuite) TestBuiltInKeys() {
	tests := []struct {
		name         string
		validateFunc func([]facts.BuiltInKey)
	}{
		{
			name: "when called has the hostname and each fact of the agent but its facts, with its type",
			validateFunc: func(keys []facts.BuiltInKey) {
				want := map[string]string{"": "string"}
				t := reflect.TypeFor[job.FactsRegistration]()
				for i := range t.NumField() {
					if name := jsontag.Name(t.Field(i)); name != "facts" {
						want[name] = t.Field(i).Type.String()
					}
				}
				got := map[string]string{}
				for _, k := range keys {
					got[k.Field] = k.Type
					s.NotEmpty(k.Description)
					s.True(facts.IsKnownKey(k.Key))
				}
				s.Equal(want, got)
			},
		},
		{
			name: "when called twice returns independent slices",
			validateFunc: func(_ []facts.BuiltInKey) {
				a := facts.BuiltInKeys()
				b := facts.BuiltInKeys()
				a[0].Key = "mutated"
				s.NotEqual(a[0].Key, b[0].Key)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			keys := facts.BuiltInKeys()
			tt.validateFunc(keys)
		})
	}
}

func (s *KeysPublicTestSuite) TestIsKnownKey() {
	tests := []struct {
		name         string
		key          string
		validateFunc func(bool)
	}{
		{
			name: "when interface.primary",
			key:  facts.KeyInterfacePrimary,
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name: "when hostname",
			key:  facts.KeyHostname,
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name: "when arch",
			key:  facts.KeyArch,
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name: "when kernel",
			key:  facts.KeyKernel,
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name: "when fqdn",
			key:  facts.KeyFQDN,
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name: "when containerized",
			key:  facts.KeyContainerized,
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name: "when the whole fact of a gohai extension",
			key:  collectorstest.Name,
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name: "when a field of a gohai extension",
			key:  collectorstest.Name + ".disks",
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name: "when a field that the gohai extension does not have",
			key:  collectorstest.Name + ".level",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name: "when custom.gateway, a key that no extension has",
			key:  "custom.gateway",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(facts.IsKnownKey(tt.key))
		})
	}
}

func (s *KeysPublicTestSuite) TestExtensionKeys() {
	tests := []struct {
		name         string
		validateFunc func(keys []facts.ExtensionKey, err error)
	}{
		{
			name: "when the binary has a gohai extension, it has the whole fact and each field",
			validateFunc: func(keys []facts.ExtensionKey, err error) {
				s.Require().NoError(err)
				s.Equal([]facts.ExtensionKey{
					{
						Key:         "test.raid",
						Extension:   "test.raid",
						Type:        "collectorstest.Raid",
						Description: "The fact of the gohai extension test.raid, as compact JSON.",
					},
					{
						Key:         "test.raid.disks",
						Extension:   "test.raid",
						Field:       "disks",
						Type:        "[]string",
						Description: "The field disks of the fact of the gohai extension test.raid.",
					},
				}, keys)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(facts.ExtensionKeys())
		})
	}
}

func (s *KeysPublicTestSuite) TestKeysOf() {
	tests := []struct {
		name         string
		specs        []collectors.Spec
		err          error
		validateFunc func(keys []facts.ExtensionKey, err error)
	}{
		{
			name: "when gohai cannot describe the extensions",
			err:  errors.New("no catalog"),
			validateFunc: func(keys []facts.ExtensionKey, err error) {
				s.EqualError(err, "describe the gohai extensions: no catalog")
				s.Nil(keys)
			},
		},
		{
			name:  "when an extension has the name of a built-in key",
			specs: []collectors.Spec{{Name: facts.KeyInterfacePrimary}},
			validateFunc: func(keys []facts.ExtensionKey, err error) {
				s.EqualError(err, "the gohai extension interface.primary has the name of a "+
					"built-in fact key: give it another name")
				s.Nil(keys)
			},
		},
		{
			name: "when the fact of an extension has no fields, it has the whole fact",
			specs: []collectors.Spec{
				{Name: "acme.count", Constructor: "collector.Of[int].NewWith(src)"},
			},
			validateFunc: func(keys []facts.ExtensionKey, err error) {
				s.Require().NoError(err)
				s.Equal([]facts.ExtensionKey{{
					Key:         "acme.count",
					Extension:   "acme.count",
					Type:        "int",
					Description: "The fact of the gohai extension acme.count, as compact JSON.",
				}}, keys)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(facts.ExportKeysOf(tt.specs, tt.err))
		})
	}
}

func (s *KeysPublicTestSuite) TestValue() {
	tests := []struct {
		name         string
		key          string
		facts        map[string]any
		validateFunc func(got string, err error)
	}{
		{
			name:  "when a field is a list, it is compact JSON",
			key:   "test.raid.disks",
			facts: map[string]any{"test.raid": map[string]any{"disks": []any{"sda", "sdb"}}},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal(`["sda","sdb"]`, got)
			},
		},
		{
			name:  "when a field is a string, it is the string",
			key:   "test.raid.disks",
			facts: map[string]any{"test.raid": map[string]any{"disks": "sda"}},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("sda", got)
			},
		},
		{
			name:  "when a field is a number, it is its text",
			key:   "test.raid.disks",
			facts: map[string]any{"test.raid": map[string]any{"disks": float64(2)}},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("2", got)
			},
		},
		{
			name:  "when the key is the whole fact, it is compact JSON",
			key:   "test.raid",
			facts: map[string]any{"test.raid": map[string]any{"disks": []any{"sda"}}},
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal(`{"disks":["sda"]}`, got)
			},
		},
		{
			name:  "when the host has no fact of the extension",
			key:   "test.raid.disks",
			facts: nil,
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `the host has no fact "test.raid.disks"`)
			},
		},
		{
			name:  "when the fact has no such field",
			key:   "test.raid.disks",
			facts: map[string]any{"test.raid": map[string]any{}},
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `the host has no fact "test.raid.disks"`)
			},
		},
		{
			name:  "when no extension has the key",
			key:   "acme.raid.disks",
			facts: map[string]any{"acme.raid": map[string]any{"disks": 2}},
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `unknown fact key "acme.raid.disks"`)
			},
		},
		{
			name:  "when the value does not encode as JSON",
			key:   "test.raid.disks",
			facts: map[string]any{"test.raid": map[string]any{"disks": math.NaN()}},
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `fact "test.raid.disks": json: unsupported value: NaN`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(facts.Value(tt.key, tt.facts))
		})
	}
}

// agentFacts are the facts of an agent as the JSON names of
// job.FactsRegistration, as a template reads them.
func (s *KeysPublicTestSuite) agentFacts() map[string]any {
	data, err := json.Marshal(job.FactsRegistration{
		PrimaryInterface: "eth0",
		Architecture:     "x86_64",
		KernelVersion:    "6.8.0-51-generic",
		FQDN:             "web-01.example.com",
		Containerized:    true,
		CPUCount:         4,
		ServiceMgr:       "systemd",
		PackageMgr:       "apt",
		Interfaces:       []job.NetworkInterface{{Name: "eth0", IPv4: "10.0.0.5"}},
		Routes: []job.Route{
			{Destination: "0.0.0.0", Gateway: "10.0.0.1", Interface: "eth0"},
		},
		Facts: map[string]any{"test.raid": map[string]any{"disks": []any{"sda"}}},
	})
	s.Require().NoError(err)
	var reg map[string]any
	s.Require().NoError(json.Unmarshal(data, &reg))

	return reg
}

func (s *KeysPublicTestSuite) TestResolve() {
	tests := []struct {
		name         string
		key          string
		hostname     string
		empty        bool
		validateFunc func(got string, err error)
	}{
		{
			name:     "when the key is hostname, it is the name of the agent",
			key:      facts.KeyHostname,
			hostname: "web-01",
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("web-01", got)
			},
		},
		{
			name: "when the agent has no name, it has no hostname",
			key:  facts.KeyHostname,
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `the host has no fact "hostname"`)
			},
		},
		{
			name: "when each built-in key is a field of the facts of the agent",
			validateFunc: func(_ string, _ error) {
				want := map[string]string{
					facts.KeyInterfacePrimary: "eth0",
					facts.KeyArch:             "x86_64",
					facts.KeyKernel:           "6.8.0-51-generic",
					facts.KeyFQDN:             "web-01.example.com",
					facts.KeyContainerized:    "true",
					facts.KeyCPUCount:         "4",
					facts.KeyServiceManager:   "systemd",
					facts.KeyPackageManager:   "apt",
					facts.KeyInterfaces:       `[{"ipv4":"10.0.0.5","name":"eth0"}]`,
					facts.KeyRoutes:           `[{"destination":"0.0.0.0","gateway":"10.0.0.1","interface":"eth0"}]`,
				}
				got := map[string]string{}
				for key := range want {
					v, err := facts.Resolve(key, s.agentFacts(), "web-01")
					s.Require().NoError(err)
					got[key] = v
				}
				s.Equal(want, got)
			},
		},
		{
			name:  "when the facts do not have a built-in fact",
			key:   facts.KeyArch,
			empty: true,
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `the host has no fact "arch"`)
			},
		},
		{
			name: "when the key is a field of a gohai extension",
			key:  "test.raid.disks",
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal(`["sda"]`, got)
			},
		},
		{
			name: "when the key is not a fact key",
			key:  "custom.gateway",
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `unknown fact key "custom.gateway"`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			reg := s.agentFacts()
			if tt.empty {
				reg = map[string]any{}
			}
			tt.validateFunc(facts.Resolve(tt.key, reg, tt.hostname))
		})
	}
}

func TestKeysPublicTestSuite(t *testing.T) {
	suite.Run(t, new(KeysPublicTestSuite))
}

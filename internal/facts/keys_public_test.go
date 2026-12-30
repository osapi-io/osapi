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
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/osapi-io/gohai/pkg/gohai/collector"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type KeysPublicTestSuite struct {
	suite.Suite
}

func (s *KeysPublicTestSuite) TearDownSubTest() {
	facts.ResetMarshal()
}

// hidden is the fact of an extension with a field that JSON leaves out.
type hidden struct {
	Shown   string `json:"shown"`
	Skipped string `json:"-"`
}

// extension is a gohai extension name, whose fact is a T.
func extension[T any](
	name string,
) collector.Extension {
	return collector.New(name, collector.CategoryHardware,
		func(context.Context, source.Sources, collector.FactReader) (*T, error) {
			return nil, nil
		})
}

// hostFacts are the facts of an agent, with each built-in fact and the
// fact of test.raid.
func hostFacts() *types.Facts {
	return &types.Facts{
		PrimaryInterface: "eth0",
		Architecture:     "x86_64",
		KernelVersion:    "6.8.0-51-generic",
		FQDN:             "web-01.example.com",
		Containerized:    true,
		CPUCount:         4,
		ServiceMgr:       "systemd",
		PackageMgr:       "apt",
		CgroupVersion:    "v2",
		SystemdVersion:   255,
		Interfaces:       []types.NetworkInterface{{Name: "eth0", IPv4: "192.0.2.5"}},
		Routes: []types.Route{
			{Destination: "0.0.0.0", Gateway: "192.0.2.1", Interface: "eth0"},
		},
		Facts: map[string]any{"test.raid": map[string]any{"disks": []any{"sda"}}},
	}
}

func (s *KeysPublicTestSuite) TestBuiltInKeys() {
	tests := []struct {
		name         string
		validateFunc func([]facts.BuiltInKey)
	}{
		{
			name: "when called has the hostname and each fact of the agent but its facts, with its type",
			validateFunc: func(keys []facts.BuiltInKey) {
				want := map[string]reflect.Type{"": reflect.TypeFor[string]()}
				t := reflect.TypeFor[types.Facts]()
				for i := range t.NumField() {
					if name := jsontag.Name(t.Field(i)); name != "facts" {
						want[name] = t.Field(i).Type
					}
				}
				got := map[string]reflect.Type{}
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
						Type:        reflect.TypeFor[collectorstest.Raid](),
						Description: "The fact of the gohai extension test.raid.",
					},
					{
						Key:         "test.raid.disks",
						Extension:   "test.raid",
						Field:       "disks",
						Type:        reflect.TypeFor[[]string](),
						Description: "The field disks of the fact of the gohai extension test.raid.",
					},
				}, facts.ExportWithoutDecode(keys))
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
		exts         []collector.Extension
		validateFunc func(keys []facts.ExtensionKey, err error)
	}{
		{
			name: "when an extension has the name of a built-in key",
			exts: []collector.Extension{extension[int](facts.KeyInterfacePrimary)},
			validateFunc: func(keys []facts.ExtensionKey, err error) {
				s.EqualError(err, "the gohai extension interface.primary has the name of a "+
					"built-in fact key: give it another name")
				s.Nil(keys)
			},
		},
		{
			name: "when the fact of an extension is not a struct, it has the whole fact",
			exts: []collector.Extension{extension[int]("acme.count")},
			validateFunc: func(keys []facts.ExtensionKey, err error) {
				s.Require().NoError(err)
				s.Equal([]facts.ExtensionKey{{
					Key:         "acme.count",
					Extension:   "acme.count",
					Type:        reflect.TypeFor[int](),
					Description: "The fact of the gohai extension acme.count.",
				}}, facts.ExportWithoutDecode(keys))
			},
		},
		{
			name: "when a field of the fact has no JSON name, it has no key",
			exts: []collector.Extension{extension[hidden]("acme.hidden")},
			validateFunc: func(keys []facts.ExtensionKey, err error) {
				s.Require().NoError(err)
				s.Require().Len(keys, 2)
				s.Equal("acme.hidden.shown", keys[1].Key)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(facts.ExportKeysOf(tt.exts))
		})
	}
}

func (s *KeysPublicTestSuite) TestFields() {
	tests := []struct {
		name string
		t    reflect.Type
		want []facts.Field
	}{
		{
			name: "when a fact is a list of objects, it has the fields of each item",
			t:    reflect.TypeFor[[]types.Route](),
			want: []facts.Field{
				{Name: "destination", Template: "Destination", Type: reflect.TypeFor[string]()},
				{Name: "gateway", Template: "Gateway", Type: reflect.TypeFor[string]()},
				{Name: "interface", Template: "Interface", Type: reflect.TypeFor[string]()},
				{Name: "mask", Template: "Mask", Type: reflect.TypeFor[string]()},
				{Name: "metric", Template: "Metric", Type: reflect.TypeFor[int]()},
			},
		},
		{
			name: "when a fact is an object behind a pointer in a map, it has its fields",
			t:    reflect.TypeFor[map[string]*collectorstest.Raid](),
			want: []facts.Field{
				{Name: "disks", Template: "Disks", Type: reflect.TypeFor[[]string]()},
			},
		},
		{name: "when a fact is one value, it has none", t: reflect.TypeFor[int]()},
		{name: "when a fact is a list of values, it has none", t: reflect.TypeFor[[]string]()},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, facts.Fields(tt.t))
		})
	}
}

func (s *KeysPublicTestSuite) TestType() {
	tests := []struct {
		name     string
		key      string
		want     reflect.Type
		wantKnow bool
	}{
		{
			name:     "when a built-in key is a list",
			key:      facts.KeyInterfaces,
			want:     reflect.TypeFor[[]types.NetworkInterface](),
			wantKnow: true,
		},
		{
			name:     "when a key is a field of a gohai extension",
			key:      collectorstest.Name + ".disks",
			want:     reflect.TypeFor[[]string](),
			wantKnow: true,
		},
		{name: "when a key is not a fact key", key: "custom.gateway"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, ok := facts.Type(tt.key)
			s.Equal(tt.wantKnow, ok)
			s.Equal(tt.want, got)
		})
	}
}

func (s *KeysPublicTestSuite) TestTyped() {
	tests := []struct {
		name         string
		key          string
		facts        *types.Facts
		hostname     string
		setup        func()
		validateFunc func(got any, err error)
	}{
		{
			name:  "when a built-in fact is a number, it is an int",
			key:   facts.KeyCPUCount,
			facts: hostFacts(),
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal(4, got)
			},
		},
		{
			name:  "when a built-in fact is a list, it is the list of its type",
			key:   facts.KeyRoutes,
			facts: hostFacts(),
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal([]types.Route{
					{Destination: "0.0.0.0", Gateway: "192.0.2.1", Interface: "eth0"},
				}, got)
			},
		},
		{
			name:  "when a fact that JSON always has is false, the host has it",
			key:   facts.KeyContainerized,
			facts: &types.Facts{},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal(false, got)
			},
		},
		{
			name: "when the agent has not collected its facts, the host has no fact",
			key:  facts.KeyArch,
			validateFunc: func(_ any, err error) {
				s.EqualError(err, `the host has no fact "arch"`)
			},
		},
		{
			name:     "when the key is hostname, it is the name of the agent",
			key:      facts.KeyHostname,
			hostname: "web-01",
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal("web-01", got)
			},
		},
		{
			name: "when the agent has no name, it has no hostname",
			key:  facts.KeyHostname,
			validateFunc: func(_ any, err error) {
				s.EqualError(err, `the host has no fact "hostname"`)
			},
		},
		{
			name:  "when the key is the whole fact of a gohai extension, it is the type of the fact",
			key:   collectorstest.Name,
			facts: hostFacts(),
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal(collectorstest.Raid{Disks: []string{"sda"}}, got)
			},
		},
		{
			name:  "when the key is a field of a gohai extension, it is the type of the field",
			key:   collectorstest.Name + ".disks",
			facts: hostFacts(),
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"sda"}, got)
			},
		},
		{
			name:  "when the host has no fact of the extension",
			key:   collectorstest.Name + ".disks",
			facts: &types.Facts{},
			validateFunc: func(_ any, err error) {
				s.EqualError(err, `the host has no fact "test.raid.disks"`)
			},
		},
		{
			name: "when the fact of the extension does not decode into its type",
			key:  collectorstest.Name + ".disks",
			facts: &types.Facts{
				Facts: map[string]any{"test.raid": map[string]any{"disks": 5}},
			},
			validateFunc: func(_ any, err error) {
				s.ErrorContains(
					err,
					`fact "test.raid.disks": read the fact of test.raid: json: cannot unmarshal`,
				)
			},
		},
		{
			name:  "when the fact of the extension does not encode",
			key:   collectorstest.Name,
			facts: hostFacts(),
			setup: func() {
				facts.SetMarshal(func(any) ([]byte, error) { return nil, errors.New("no") })
			},
			validateFunc: func(_ any, err error) {
				s.EqualError(err, `fact "test.raid": no`)
			},
		},
		{
			name:  "when the key is not a fact key",
			key:   "custom.gateway",
			facts: hostFacts(),
			validateFunc: func(_ any, err error) {
				s.EqualError(err, `unknown fact key "custom.gateway"`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setup != nil {
				tt.setup()
			}
			tt.validateFunc(facts.Typed(tt.key, tt.facts, tt.hostname))
		})
	}
}

func (s *KeysPublicTestSuite) TestField() {
	tests := []struct {
		name         string
		field        string
		validateFunc func(got any, err error)
	}{
		{
			name:  "when the struct has the field, it is its value",
			field: "fqdn",
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal("web-01.example.com", got)
			},
		},
		{
			name:  "when the struct has no field of the name, the host has no fact",
			field: "nope",
			validateFunc: func(_ any, err error) {
				s.EqualError(err, `the host has no fact "x"`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(facts.ExportField("x", reflect.ValueOf(*hostFacts()), tt.field))
		})
	}
}

func (s *KeysPublicTestSuite) TestResolve() {
	tests := []struct {
		name         string
		key          string
		facts        *types.Facts
		validateFunc func(got string, err error)
	}{
		{
			name: "when each built-in key of one value is a fact of the agent, it is its text",
			validateFunc: func(_ string, _ error) {
				want := map[string]string{
					facts.KeyInterfacePrimary: "eth0",
					facts.KeyHostname:         "web-01",
					facts.KeyArch:             "x86_64",
					facts.KeyKernel:           "6.8.0-51-generic",
					facts.KeyFQDN:             "web-01.example.com",
					facts.KeyContainerized:    "true",
					facts.KeyCPUCount:         "4",
					facts.KeyServiceManager:   "systemd",
					facts.KeyPackageManager:   "apt",
					facts.KeyCgroupVersion:    "v2",
					facts.KeySystemdVersion:   "255",
				}
				got := map[string]string{}
				for key := range want {
					v, err := facts.Resolve(key, hostFacts(), "web-01")
					s.Require().NoError(err)
					got[key] = v
				}
				s.Equal(want, got)
			},
		},
		{
			name:  "when a macOS host has no cgroups, the cgroup version is no fact",
			key:   facts.KeyCgroupVersion,
			facts: &types.Facts{ServiceMgr: "launchd"},
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `the host has no fact "cgroup.version"`)
			},
		},
		{
			name:  "when a host has no systemd, the version of systemd is no fact",
			key:   facts.KeySystemdVersion,
			facts: &types.Facts{ServiceMgr: "launchd"},
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `the host has no fact "systemd.version"`)
			},
		},
		{
			name:  "when the key is a list, it is refused",
			key:   facts.KeyInterfaces,
			facts: hostFacts(),
			validateFunc: func(_ string, err error) {
				s.EqualError(err, "@fact.interfaces is []types.NetworkInterface, not one value: "+
					"use a key of one value, such as interface.primary")
			},
		},
		{
			name:  "when the key is a list field of a gohai extension, it is refused",
			key:   "test.raid.disks",
			facts: hostFacts(),
			validateFunc: func(_ string, err error) {
				s.EqualError(err, "@fact.test.raid.disks is []string, not one value: "+
					"use a key of one value, such as interface.primary")
			},
		},
		{
			name:  "when the facts do not have a built-in fact",
			key:   facts.KeyArch,
			facts: &types.Facts{},
			validateFunc: func(_ string, err error) {
				s.EqualError(err, `the host has no fact "arch"`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(facts.Resolve(tt.key, tt.facts, "web-01"))
		})
	}
}

func (s *KeysPublicTestSuite) TestReferenceProblem() {
	tests := []struct {
		name     string
		key      string
		template bool
		want     string
	}{
		{name: "when the key is a string, it has no problem", key: facts.KeyInterfacePrimary},
		{name: "when the key is a number, it has no problem", key: facts.KeyCPUCount},
		{name: "when the key is a bool, it has no problem", key: facts.KeyContainerized},
		{
			name: "when the key is not a fact key",
			key:  "custom.gateway",
			want: "@fact.custom.gateway is not a fact key: osapi client agent facts list shows the keys",
		},
		{
			name: "when the key is a list outside a template, the fix is a key of one value",
			key:  facts.KeyRoutes,
			want: "@fact.routes is []types.Route, not one value: use a key of one value, such as interface.primary",
		},
		{
			name:     "when the key is a list in a template, the fix is .Fact",
			key:      facts.KeyRoutes,
			template: true,
			want:     `@fact.routes is []types.Route, not one value: read it with {{ .Fact "routes" }} in the template`,
		},
		{
			name: "when the key is the whole fact of a gohai extension",
			key:  collectorstest.Name,
			want: "@fact.test.raid is collectorstest.Raid, not one value: use a key of one value, such as interface.primary",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, facts.ReferenceProblem(tt.key, tt.template))
		})
	}
}

func (s *KeysPublicTestSuite) TestReferencesProblem() {
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "when the text has no reference", text: "ip addr show"},
		{
			name: "when each reference ends at a space, a quote, a comma, a semicolon or the end",
			text: `@fact.hostname '@fact.arch',@fact.kernel;"@fact.fqdn" @fact.cpu.count`,
		},
		{
			name: "when a later reference is a list",
			text: "@fact.interface.primary on @fact.interfaces",
			want: "@fact.interfaces is []types.NetworkInterface, not one value: " +
				"use a key of one value, such as interface.primary",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, facts.ReferencesProblem(tt.text, false))
		})
	}
}

func TestKeysPublicTestSuite(t *testing.T) {
	suite.Run(t, new(KeysPublicTestSuite))
}

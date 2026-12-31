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

package extensions_test

import (
	"context"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// osapiModule is the module of the packages that register the parts of the
// tests, and of collectorstest.
const osapiModule = "github.com/osapi-io/osapi"

// registerParts registers a part of each kind of an extension, and a
// built-in behavior, and returns the function that removes them.
func registerParts() func() {
	behavior.Register(behavior.Define("acme.hello", "The greeting", behavior.Node))
	behavior.Register(behavior.Define("plain", "A built-in", behavior.Node))
	endpoint.Register(endpoint.Define("acme.greet", "The greetings"))
	reconciler.Register(reconciler.Define("acme.tick", "Does nothing.",
		func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
			return reconciler.Result{}, nil
		}))
	sink.RegisterBy(sink.Define("acme.relay", "Relays.", nil,
		func(struct{}, sink.Env) (sink.Sender, error) { return sink.Sender{}, nil }),
		osapiModule+"/internal/extensions_test")
	sink.RegisterBy(sink.Define("plainsink", "A built-in.", nil,
		func(struct{}, sink.Env) (sink.Sender, error) { return sink.Sender{}, nil }),
		osapiModule+"/internal/extensions_test")
	vault.RegisterBy(vault.Define[struct{}]("acme.store", "Each secret in the store.", nil, nil),
		osapiModule+"/internal/extensions_test")
	vault.RegisterBy(vault.Define[struct{}]("plainvault", "A built-in.", nil, nil),
		osapiModule+"/internal/extensions_test")
	migration.Register(migration.Define(1, "acme.move-store", "v1.2.0", "Move the store", nil,
		nil))
	migration.Register(migration.Define(1, "plain-move", "v1.2.0", "A built-in", nil, nil))

	return func() {
		migration.Unregister("acme.move-store")
		migration.Unregister("plain-move")
		sink.Unregister("acme.relay")
		sink.Unregister("plainsink")
		vault.Unregister("acme.store")
		vault.Unregister("plainvault")
		behavior.Unregister("acme.hello")
		behavior.Unregister("plain")
		endpoint.Unregister("acme.greet")
		reconciler.Unregister("acme.tick")
	}
}

type ExtensionsPublicTestSuite struct {
	suite.Suite
}

func (s *ExtensionsPublicTestSuite) TearDownSubTest() {
	extensions.ResetBuildInfo()
}

func (s *ExtensionsPublicTestSuite) TestList() {
	item := func(name string, kind types.ExtensionKind, module, version, sum string) types.Extension {
		return types.Extension{
			Name: name, Kind: kind, Module: module, ModuleVersion: version, Sum: sum,
		}
	}
	tests := []struct {
		name         string
		info         *debug.BuildInfo
		validateFunc func(items []types.Extension)
	}{
		{
			name: "when the binary has a collector and a part of each kind, each is an item " +
				"with the module that has its package, the longest, and its hash",
			info: &debug.BuildInfo{
				Main: debug.Module{Path: "example.com/main"},
				Deps: []*debug.Module{
					{Path: osapiModule, Version: "v1.4.0", Sum: "h1:osapi="},
					{Path: osapiModule + "/internal", Version: "v0.4.0", Sum: "h1:ext="},
					{Path: osapiModule + "/internal/extensions", Version: "v9.0.0"},
				},
			},
			validateFunc: func(items []types.Extension) {
				m := osapiModule + "/internal"
				s.Require().Len(items, 7)
				s.Equal(collectorstest.Name, items[0].Name)
				s.Equal(types.ExtensionCollector, items[0].Kind)
				s.Equal(osapiModule, items[0].Module)
				s.Equal("h1:osapi=", items[0].Sum)
				s.Equal([]types.Extension{
					item("acme.hello", types.ExtensionBehavior, m, "v0.4.0", "h1:ext="),
					item("acme.greet", types.ExtensionEndpoint, m, "v0.4.0", "h1:ext="),
					item("acme.tick", types.ExtensionReconciler, m, "v0.4.0", "h1:ext="),
					item("acme.relay", types.ExtensionSink, m, "v0.4.0", "h1:ext="),
					item("acme.store", types.ExtensionVault, m, "v0.4.0", "h1:ext="),
					item("acme.move-store", types.ExtensionMigration, m, "v0.4.0", "h1:ext="),
				}, items[1:])
			},
		},
		{
			name: "when a replace points the module to a directory, it is (devel) with no hash",
			info: &debug.BuildInfo{
				Main: debug.Module{Path: "example.com/main"},
				Deps: []*debug.Module{{
					Path: osapiModule, Version: "v1.4.0", Sum: "h1:osapi=",
					Replace: &debug.Module{Path: "../osapi"},
				}},
			},
			validateFunc: func(items []types.Extension) {
				s.Equal(
					item("acme.hello", types.ExtensionBehavior, osapiModule, "(devel)", ""),
					items[1],
				)
			},
		},
		{
			name: "when a replace points the module to a module, it is its version and its hash",
			info: &debug.BuildInfo{
				Main: debug.Module{Path: "example.com/main"},
				Deps: []*debug.Module{{
					Path: osapiModule, Version: "v1.4.0", Sum: "h1:osapi=",
					Replace: &debug.Module{
						Path: "example.com/fork", Version: "v1.4.1", Sum: "h1:fork=",
					},
				}},
			},
			validateFunc: func(items []types.Extension) {
				s.Equal(
					item("acme.greet", types.ExtensionEndpoint, osapiModule, "v1.4.1", "h1:fork="),
					items[2],
				)
			},
		},
		{
			name: "when the package is of the main module, it is its version",
			info: &debug.BuildInfo{
				Main: debug.Module{Path: osapiModule, Version: "v0.1.0"},
			},
			validateFunc: func(items []types.Extension) {
				s.Equal(
					item("acme.tick", types.ExtensionReconciler, osapiModule, "v0.1.0", ""),
					items[3],
				)
			},
		},
		{
			name: "when no module has the package, it has none",
			info: &debug.BuildInfo{Main: debug.Module{Path: "example.com/main"}},
			validateFunc: func(items []types.Extension) {
				s.Equal(item("acme.greet", types.ExtensionEndpoint, "", "", ""), items[2])
			},
		},
		{
			name: "when there is no build information, it has none",
			validateFunc: func(items []types.Extension) {
				s.Equal("", items[0].Sum)
				s.Equal(item("acme.greet", types.ExtensionEndpoint, "", "", ""), items[2])
			},
		},
		{
			name: "the binary as a service gives the same list",
			info: &debug.BuildInfo{Main: debug.Module{Path: osapiModule, Version: "v0.1.0"}},
			validateFunc: func(items []types.Extension) {
				s.Equal(items, extensions.Binary{}.List())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer registerParts()()
			extensions.SetBuildInfo(tc.info)
			tc.validateFunc(extensions.List())
		})
	}
}

func (s *ExtensionsPublicTestSuite) TestSources() {
	tests := []struct {
		name         string
		info         *debug.BuildInfo
		validateFunc func(got map[string]string)
	}{
		{
			name: "when the binary has a part of each kind, each has its vendor and module@version",
			info: &debug.BuildInfo{
				Main: debug.Module{Path: "example.com/main"},
				Deps: []*debug.Module{{Path: osapiModule, Version: "v0.4.0", Sum: "h1:ext="}},
			},
			validateFunc: func(got map[string]string) {
				src := "acme " + osapiModule + "@v0.4.0"
				s.Equal(src, got["acme.hello"])
				s.Equal(src, got["acme.greet"])
				s.Equal(src, got["acme.tick"])
			},
		},
		{
			name: "when a built-in is registered, it has no source",
			info: &debug.BuildInfo{Main: debug.Module{Path: osapiModule, Version: "v0.1.0"}},
			validateFunc: func(got map[string]string) {
				s.NotContains(got, "plain")
			},
		},
		{
			name: "when no module has the package, the source is the vendor",
			info: &debug.BuildInfo{Main: debug.Module{Path: "example.com/main"}},
			validateFunc: func(got map[string]string) {
				s.Equal("acme", got["acme.greet"])
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer registerParts()()
			extensions.SetBuildInfo(tc.info)
			tc.validateFunc(extensions.Sources())
		})
	}
}

func TestExtensionsPublicTestSuite(t *testing.T) { suite.Run(t, new(ExtensionsPublicTestSuite)) }

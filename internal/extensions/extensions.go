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

// Package extensions gives the extensions of this binary, each with the
// module of its package and the go.sum hash of the module, what the Go
// checksum database says of each hash, and how the list of an agent
// differs from the list of the controller.
package extensions

import (
	"context"
	"runtime/debug"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// readBuildInfo is debug.ReadBuildInfo, which a test replaces.
var readBuildInfo = debug.ReadBuildInfo

// List is each extension of this binary, as osapi extension list gives
// it: each gohai collector, from gohai.ExtensionModules, then each
// behavior, endpoint group, reconciler, sink type, vault type and migration
// whose name has a dot,
// <vendor>.<name>, which no built-in has. Each has the module of its
// package and the go.sum hash of the module, from the build information of
// the binary. The status of each hash is empty: Verify gives it.
func List() []types.Extension {
	info, _ := readBuildInfo()
	out := []types.Extension{}
	for _, m := range gohai.ExtensionModules(gohai.Extensions()) {
		_, _, sum := moduleOf(info, m.Module)
		out = append(out, types.Extension{
			Name: m.Name, Kind: types.ExtensionCollector,
			Module: m.Module, ModuleVersion: m.ModuleVersion, Sum: sum,
		})
	}
	add := func(name string, kind types.ExtensionKind, by func(string) string) {
		if !strings.Contains(name, ".") {
			return
		}
		module, version, sum := moduleOf(info, by(name))
		out = append(out, types.Extension{
			Name: name, Kind: kind, Module: module, ModuleVersion: version, Sum: sum,
		})
	}
	for _, b := range behavior.All() {
		add(b.Name, types.ExtensionBehavior, behavior.RegisteredBy)
	}
	for _, g := range endpoint.All() {
		add(g.Name, types.ExtensionEndpoint, endpoint.RegisteredBy)
	}
	for _, r := range reconciler.All() {
		add(r.Name, types.ExtensionReconciler, reconciler.RegisteredBy)
	}
	for _, t := range sink.Types() {
		add(t.Name, types.ExtensionSink, sink.RegisteredBy)
	}
	for _, t := range vault.Types() {
		add(t.Name, types.ExtensionVault, vault.RegisteredBy)
	}
	for _, m := range migration.All() {
		add(m.Name, types.ExtensionMigration, func(string) string { return m.By })
	}

	return out
}

// Sources is the source of each extension of the binary, by name, as
// Source gives it. A built-in is not in it.
func Sources() map[string]string {
	out := map[string]string{}
	for _, e := range List() {
		out[e.Name] = Source(e)
	}

	return out
}

// Source is where e comes from: its vendor, the name before the dot, and its
// module@version, such as acme github.com/acme/osapi-backup@v0.4.0. The
// module is what Go verified by its checksum, so an extension cannot claim
// another owner. A module that the build information does not name gives
// the vendor only.
func Source(
	e types.Extension,
) string {
	vendor, _, _ := strings.Cut(e.Name, ".")
	if e.Module == "" {
		return vendor
	}

	return vendor + " " + e.Module + "@" + e.ModuleVersion
}

// moduleOf is the module of info that has pkg, the one with the longest
// path, its version and its go.sum hash, as gohai extension list gives
// the first two. A module that a replace points to a directory has the
// version (devel), and no hash. Each is "" when no module has pkg, or there
// is no build information.
func moduleOf(
	info *debug.BuildInfo,
	pkg string,
) (string, string, string) {
	if info == nil || pkg == "" {
		return "", "", ""
	}
	var best *debug.Module
	for _, m := range append([]*debug.Module{&info.Main}, info.Deps...) {
		if m.Path != "" && (pkg == m.Path || strings.HasPrefix(pkg, m.Path+"/")) &&
			(best == nil || len(m.Path) > len(best.Path)) {
			best = m
		}
	}
	if best == nil {
		return "", "", ""
	}
	version, sum := best.Version, best.Sum
	if best.Replace != nil {
		version, sum = best.Replace.Version, best.Replace.Sum
	}
	if version == "" {
		version = "(devel)"
	}

	return best.Path, version, sum
}

// Binary is this binary, for a service that a test replaces: its
// extensions, and what the Go checksum database says of a hash.
type Binary struct{}

// List is List.
func (Binary) List() []types.Extension {
	return List()
}

// Verify is Verify.
func (Binary) Verify(
	ctx context.Context,
	items []types.Extension,
) []types.Extension {
	return Verify(ctx, items)
}

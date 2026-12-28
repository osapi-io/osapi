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

package extensioncmd

import (
	"runtime/debug"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/reconciler"
)

// The kinds of an extension, as an item of osapi extension list names them.
const (
	kindBehavior   = "behavior"
	kindEndpoint   = "endpoint"
	kindReconciler = "reconciler"
	kindCollector  = "collector"
)

// part is a part of osapi that an extension registers: its name, its kind
// and the package that registered it.
type part struct {
	name string
	kind string
	pkg  string
}

// parts are the behaviors, the endpoint groups and the reconcilers of the
// extensions of this binary, by kind and name. Each is a name with a dot,
// <vendor>.<name>, which no built-in has.
func parts() []part {
	var out []part
	add := func(name string, kind string, by func(string) string) {
		if strings.Contains(name, ".") {
			out = append(out, part{name: name, kind: kind, pkg: by(name)})
		}
	}
	for _, b := range behavior.All() {
		add(b.Name, kindBehavior, behavior.RegisteredBy)
	}
	for _, g := range endpoint.All() {
		add(g.Name, kindEndpoint, endpoint.RegisteredBy)
	}
	for _, r := range reconciler.All() {
		add(r.Name, kindReconciler, reconciler.RegisteredBy)
	}

	return out
}

// Items is each extension of this binary, as osapi extension list gives
// it: each gohai extension, then each part of osapi of an extension, with
// the module of its package. osapi version lists the same items.
func (d Deps) Items() ([]collectors.Item, error) {
	items, err := d.Collectors()
	if err != nil {
		return nil, err
	}
	info, _ := d.Build()
	for _, p := range parts() {
		module, version := buildModule(info, p.pkg)
		items = append(items, collectors.Item{
			Name: p.name, Kind: p.kind, Module: module, ModuleVersion: version,
		})
	}

	return items, nil
}

// buildModule is the module of info that has pkg, the one with the longest
// path, and its version, as gohai extension list gives them. A module that
// a replace points to a directory has the version (devel). It is "" and ""
// when no module has pkg, or there is no build information.
func buildModule(
	info *debug.BuildInfo,
	pkg string,
) (string, string) {
	if info == nil {
		return "", ""
	}
	var best *debug.Module
	for _, m := range append([]*debug.Module{&info.Main}, info.Deps...) {
		if m.Path != "" && (pkg == m.Path || strings.HasPrefix(pkg, m.Path+"/")) &&
			(best == nil || len(m.Path) > len(best.Path)) {
			best = m
		}
	}
	if best == nil {
		return "", ""
	}
	version := best.Version
	if best.Replace != nil {
		version = best.Replace.Version
	}
	if version == "" {
		version = "(devel)"
	}

	return best.Path, version
}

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

package validation

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/go-playground/validator/v10"

	"github.com/osapi-io/osapi/internal/initsys"
)

// The rules that hold only a request: each passes with InProcess.
const (
	// tagNotOsapiPath is the rule of a path that a request gives to a host.
	tagNotOsapiPath = "not_osapi_path"
	// tagHasInstall is the rule of the enabled list of the root broker that a
	// request gives to a host.
	tagHasInstall = "has_install"
	// tagNoOsapiSlice is the rule of a unit file that a request gives to a
	// host: it names no slice of osapi in Slice=.
	tagNoOsapiSlice = "no_osapi_slice"
)

// osapiPaths are the paths of osapi on a host, as path.Match patterns: the
// binary, the configs, the state, the runtime files, the AppArmor profile of the
// agent with the links that disable it, and the units of systemd with their
// drop-ins and links. Each path below one is a path of osapi too.
var osapiPaths = []string{
	"/usr/local/bin/osapi",
	"/etc/osapi",
	"/var/lib/osapi",
	"/run/osapi",
	"/etc/apparmor.d/osapi-agent",
	"/etc/apparmor.d/*/osapi-agent",
	"/etc/systemd/system/osapi-*",
	"/etc/systemd/system/*/osapi-*",
	"/run/systemd/system/osapi-*",
	"/usr/local/lib/systemd/system/osapi-*",
	"/usr/lib/systemd/system/osapi-*",
	"/lib/systemd/system/osapi-*",
}

// OsapiPath reports whether the absolute path p is a path of osapi, or is below
// one.
func OsapiPath(
	p string,
) bool {
	for p = path.Clean(p); p != "/" && p != "."; p = path.Dir(p) {
		for _, own := range osapiPaths {
			//nolint:errcheck // the patterns are constants, and a test matches each one
			if ok, _ := path.Match(own, p); ok {
				return true
			}
		}
	}

	return false
}

// AboveOsapiPath reports whether the absolute path p is a directory above a
// path of osapi, such as / or /usr/local/bin.
func AboveOsapiPath(
	p string,
) bool {
	dir := strings.TrimSuffix(path.Clean(p), "/") + "/"
	for _, own := range osapiPaths {
		literal, _, _ := strings.Cut(own, "*")
		if strings.HasPrefix(literal, dir) {
			return true
		}
	}

	return false
}

type inProcessKey struct{}

// InProcess is ctx for the check of an input that code of osapi made, not a
// request: behavior.Call gives it. osapi install changes the paths of osapi
// through the same methods that a request calls, so a rule that holds only a
// request passes with it.
func InProcess(
	ctx context.Context,
) context.Context {
	return context.WithValue(ctx, inProcessKey{}, true)
}

// inProcess reports whether ctx is one of InProcess.
func inProcess(
	ctx context.Context,
) bool {
	return ctx.Value(inProcessKey{}) != nil
}

// notOsapiPath checks that the path in the field is not one of osapi.
func notOsapiPath(
	ctx context.Context,
	fl validator.FieldLevel,
) bool {
	return inProcess(ctx) || !OsapiPath(fl.Field().String())
}

// hasInstall checks that the enabled list in the field has install. An empty
// list keeps the list that the host has.
func hasInstall(
	ctx context.Context,
	fl validator.FieldLevel,
) bool {
	names, ok := fl.Field().Interface().([]string)

	return inProcess(ctx) || ok && (len(names) == 0 || slices.Contains(names, "install"))
}

// noOsapiSlice checks that the unit file in the field names no slice of
// osapi in Slice=. osapi install writes its own units, in osapi.slice,
// through the same method, in process.
func noOsapiSlice(
	ctx context.Context,
	fl validator.FieldLevel,
) bool {
	return inProcess(ctx) || initsys.OsapiSlice(fl.Field().String()) == ""
}

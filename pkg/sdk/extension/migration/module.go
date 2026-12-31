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

package migration

import (
	"runtime/debug"
	"strings"
)

// Module is the Go module of osapi. Its migrations run first.
const Module = "github.com/osapi-io/osapi"

// readBuildInfo is debug.ReadBuildInfo, which a test replaces.
var readBuildInfo = debug.ReadBuildInfo

// Module is the Go module of the package that registered m.
func (m *Migration) Module() string {
	return ModuleOf(m.By)
}

// Module is the Go module of the package that retired r.
func (r Retirement) Module() string {
	return ModuleOf(r.By)
}

// ModuleOf is the Go module of the package pkg: the module of the build
// with the longest path that pkg is in, or pkg when the build has none.
func ModuleOf(
	pkg string,
) string {
	if pkg == Module || strings.HasPrefix(pkg, Module+"/") {
		return Module
	}
	info, ok := readBuildInfo()
	if !ok {
		return pkg
	}
	best := ""
	for _, m := range append([]*debug.Module{&info.Main}, info.Deps...) {
		if m == nil || len(m.Path) <= len(best) {
			continue
		}
		if pkg == m.Path || strings.HasPrefix(pkg, m.Path+"/") {
			best = m.Path
		}
	}
	if best == "" {
		return pkg
	}

	return best
}

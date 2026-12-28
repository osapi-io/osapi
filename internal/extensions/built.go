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

package extensions

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// WithVar is the variable of the main package of a binary that osapi xbuild
// builds. xbuild sets it with -ldflags -X to the package of each extension,
// and the build information of the binary keeps the flag.
const WithVar = "main.with"

// PartsVar is the variable of the main package of a binary that osapi xbuild
// sets with -ldflags -X to the extensions of the binary, each with the
// powers that its definition declares, as JSON in base64url. The build
// information keeps the flag, so a signer reads them from the bytes of a
// binary of each platform.
const PartsVar = "main.parts"

// PartsFlag is the -X flag of the linker that puts parts in PartsVar.
func PartsFlag(
	parts []types.ExtensionPart,
) string {
	//nolint:errcheck // a part has no type that does not marshal
	data, _ := json.Marshal(parts)

	return "-X " + PartsVar + "=" + base64.RawURLEncoding.EncodeToString(data)
}

// Parts are the extensions of the binary of info, each with its module and
// the powers that its definition declares, as -X main.parts of the -ldflags
// of the build information gives them. A binary that osapi xbuild did not
// build has none. A value that does not decode is an error.
func Parts(
	info *debug.BuildInfo,
) ([]types.ExtensionPart, error) {
	out := []types.ExtensionPart{}
	if info == nil {
		return out, nil
	}
	for _, s := range info.Settings {
		if s.Key != "-ldflags" {
			continue
		}
		for _, f := range strings.Fields(s.Value) {
			value, ok := strings.CutPrefix(f, PartsVar+"=")
			if !ok {
				continue
			}
			data, err := base64.RawURLEncoding.DecodeString(value)
			if err != nil {
				return nil, fmt.Errorf("the declared powers of the extensions: %w", err)
			}
			if err := json.Unmarshal(data, &out); err != nil {
				return nil, fmt.Errorf("the declared powers of the extensions: %w", err)
			}
		}
	}

	return out, nil
}

// Built is each module that osapi xbuild built into the binary of info, with
// its version and its go.sum hash, by module: the module of each package of
// -X main.with in the -ldflags of the build information. A signature of the
// build names them. A binary that osapi xbuild did not build has none.
func Built(
	info *debug.BuildInfo,
) []types.BuildModule {
	out := []types.BuildModule{}
	if info == nil {
		return out
	}
	for _, s := range info.Settings {
		if s.Key != "-ldflags" {
			continue
		}
		for _, f := range strings.Fields(s.Value) {
			packages, ok := strings.CutPrefix(f, WithVar+"=")
			if !ok {
				continue
			}
			for _, pkg := range strings.Split(packages, ",") {
				module, version, sum := moduleOf(info, pkg)
				if module == "" || slices.ContainsFunc(out, func(m types.BuildModule) bool {
					return m.Module == module
				}) {
					continue
				}
				out = append(
					out,
					types.BuildModule{Module: module, ModuleVersion: version, Sum: sum},
				)
			}
		}
	}
	slices.SortFunc(
		out,
		func(a, b types.BuildModule) int { return cmp.Compare(a.Module, b.Module) },
	)

	return out
}

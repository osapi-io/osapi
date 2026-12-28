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
	"fmt"
	"slices"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Denied is the entry of list that disables the extension name at the
// module version version, or nil: an entry with no version disables each
// version. The kill switch stops osapi from calling the extension. The code
// is still in the binary, and its init runs at the start, so it is not a
// defence against a malicious extension.
func Denied(
	list []types.ExtensionDenial,
	name string,
	version string,
) *types.ExtensionDenial {
	i := slices.IndexFunc(list, func(d types.ExtensionDenial) bool {
		return d.Name == name && (d.Version == "" || d.Version == version)
	})
	if i < 0 {
		return nil
	}

	return &list[i]
}

// Refusal is why the extension name at the module version version does not
// run in the fleet, in words, or "" when no entry of list disables it.
func Refusal(
	list []types.ExtensionDenial,
	name string,
	version string,
) string {
	d := Denied(list, name, version)
	if d == nil {
		return ""
	}
	disabled := name
	enable := "osapi client extension enable --name " + name
	if d.Version != "" {
		disabled += "@" + d.Version
		enable += " --version " + d.Version
	}

	return fmt.Sprintf("the extension %s is disabled in the fleet, by %s at %s: %s; %s turns it on",
		disabled, d.By, d.At.UTC().Format(time.RFC3339), d.Reason, enable)
}

// Mark is items, each with the entry of list that disables it at its
// module version.
func Mark(
	items []types.Extension,
	list []types.ExtensionDenial,
) []types.Extension {
	out := slices.Clone(items)
	for i := range out {
		out[i].Disabled = Denied(list, out[i].Name, out[i].ModuleVersion)
	}

	return out
}

// VersionOf is the module version of the extension name in this binary,
// or "" when the binary does not have it.
func VersionOf(
	name string,
) string {
	items := List()
	i := slices.IndexFunc(items, func(e types.Extension) bool { return e.Name == name })
	if i < 0 {
		return ""
	}

	return items[i].ModuleVersion
}

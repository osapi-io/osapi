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

package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/extensions"
)

// followDenied reads the deny list of the extensions, which the controller
// writes when a person disables an extension in the fleet. A read that fails
// keeps the last list.
func (a *Agent) followDenied(
	ctx context.Context,
) error {
	list, err := a.jobClient.ExtensionDenials(ctx)
	if err != nil {
		return fmt.Errorf("read the deny list of the extensions: %w", err)
	}
	a.denied.Store(&list)

	return nil
}

// refused is why the agent does not run the extension name, a behavior or
// a gohai collector, at the module version of its binary: the entry of the
// deny list that disables it, in words, or "". A built-in has no dot, and
// no entry. Until the agent reads the list, it runs no extension, because
// the list can disable one that makes the agent fail.
func (a *Agent) refused(
	name string,
) string {
	if !strings.Contains(name, ".") {
		return ""
	}
	list := a.denied.Load()
	if list == nil {
		return "the agent has not read the deny list of the extensions"
	}

	return extensions.Refusal(*list, name, extensions.VersionOf(name))
}

// enabledFacts are the collectors of the facts of the agent, less each gohai
// extension that a person disabled in the fleet.
func (a *Agent) enabledFacts() []string {
	return slices.DeleteFunc(slices.Clone(a.factNames), func(n string) bool {
		return a.refused(n) != ""
	})
}

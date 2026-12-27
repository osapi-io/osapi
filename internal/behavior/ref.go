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

package behavior

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/wiring"
)

// The start of each binary resolves each reference by name, after each
// package registered its behaviors.
func init() {
	wiring.Check(Resolve)
}

// Ref is the behavior with name: the registered one, or a reference to it
// when no package registered it yet. A package that cannot import the
// package of a behavior, such as an extension that requires a built-in,
// names it so in a package variable. Go initializes such packages in the
// order of their import paths, so the behavior can register later. Resolve
// puts the registered behavior in place of each reference.
func Ref(
	name string,
) *Behavior {
	if b := Lookup(name); b != nil {
		return b
	}

	return &Behavior{Name: name, ref: true}
}

// Resolved is b, or the registered behavior that b refers to when Ref made
// b before it was registered. It is b when no package registered it.
func (b *Behavior) Resolved() *Behavior {
	if !b.ref {
		return b
	}
	if r := Lookup(b.Name); r != nil {
		return r
	}

	return b
}

// Resolve puts the registered behavior in place of each reference that a
// registered behavior requires or is under, and is an error for each name
// that no package registered. Each start runs it, through wiring.Take, and
// stops with the error.
func Resolve() error {
	mu.Lock()
	defer mu.Unlock()

	var errs []error
	for _, b := range registry {
		for i, r := range b.Requires {
			if !r.ref {
				continue
			}
			if reg, ok := registry[r.Name]; ok {
				b.Requires[i] = reg
				continue
			}
			errs = append(errs, missing(b.Name, "requires", r.Name))
		}
		if b.Parent == nil || !b.Parent.ref {
			continue
		}
		if reg, ok := registry[b.Parent.Name]; ok {
			b.Parent = reg
			continue
		}
		errs = append(errs, missing(b.Name, "is under", b.Parent.Name))
	}
	slices.SortFunc(errs, func(a, b error) int {
		return strings.Compare(a.Error(), b.Error())
	})

	return errors.Join(errs...)
}

// missing is the error of behavior, which how names, when no package
// registered name.
func missing(
	behavior string,
	how string,
	name string,
) error {
	return fmt.Errorf("behavior %q %s %q, which no package of this binary registers: "+
		"build the binary with the extension of %q", behavior, how, name, name)
}

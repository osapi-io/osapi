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

package reconciler

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/osapi-io/osapi/internal/wiring"
)

var (
	mu       sync.RWMutex
	registry = map[string]*Definition{}
	// registeredBy is the package that registered each name.
	registeredBy = map[string]string{}
)

// The errors of the framework.
var (
	// ErrDeps is a reconciler with no deps, or deps of the wrong type.
	ErrDeps = errors.New("the deps of the reconciler are wrong")
	// ErrNoReconciler is a name that no reconciler has.
	ErrNoReconciler = errors.New("no such reconciler")
	// ErrEnded is a reconcile that cannot succeed until its desired state
	// changes. The key does not run again with a backoff.
	ErrEnded = errors.New("the reconcile cannot succeed")
	// ErrPending is a fix that an agent confirms later. The key runs again
	// until the pending confirm finishes.
	ErrPending = errors.New("the fix is pending")
	// ErrDisabled is a run of the reconciler of an extension that a person
	// disabled in the fleet: the handler does not run, and the key runs
	// again at the wait of a pending fix, so an enable resumes it.
	ErrDisabled = errors.New("the reconciler does not run")
	// ErrDeadline is a run of a handler that took longer than the Deadline
	// of its reconciler.
	ErrDeadline = errors.New("the run passed its deadline")
	// ErrOtherProcess is a control of a reconciler that an agent or the NATS
	// server runs: only a reconciler of the controller has one.
	ErrOtherProcess = errors.New("the reconciler does not run in the controller")
	// ErrNoPause is a pause of a reconciler that has NoPause.
	ErrNoPause = errors.New("the reconciler does not pause")
	// ErrNotAllowed is a fix whose permission the reconciler does not have.
	ErrNotAllowed = errors.New("the reconciler does not have the permission")
	// ErrNotDeclared is a fix whose audit action the reconciler does not
	// declare with Audits.
	ErrNotDeclared = errors.New("the reconciler does not declare the audit action")
)

// Ended is err as a reconcile that cannot succeed until its desired state
// changes.
func Ended(
	err error,
) error {
	return fmt.Errorf("%w: %w", ErrEnded, err)
}

// Register adds d to the registry. Each reconciler's package calls it in
// a var of its package, as behavior.Register does. A second definition with
// a name that is registered stays out of the registry, and the start stops
// with an error that names the two packages.
func Register(
	d *Definition,
) *Definition {
	return RegisterBy(d, wiring.Caller())
}

// RegisterBy is Register for a package that registers d for the package by,
// such as the extension kit of the SDK for the package that called it. The
// error of a second registration names by.
func RegisterBy(
	d *Definition,
	by string,
) *Definition {
	mu.Lock()
	defer mu.Unlock()

	if prev, ok := registry[d.Name]; ok {
		if prev != d {
			wiring.Duplicate("reconciler", d.Name, registeredBy[d.Name], by)
		}

		return d
	}
	registry[d.Name] = d
	registeredBy[d.Name] = by

	return d
}

// All are the registered reconcilers, by name.
func All() []*Definition {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]*Definition, 0, len(registry))
	for _, d := range registry {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}

// Lookup is the reconciler with name, or nil.
func Lookup(
	name string,
) *Definition {
	mu.RLock()
	defer mu.RUnlock()

	return registry[name]
}

// RegisteredBy is the package that registered the reconciler with name,
// or "" when no package registered it. osapi extension generate reads it to
// find the reconcilers of a module, as a Definition has no type of its
// package.
func RegisteredBy(
	name string,
) string {
	mu.RLock()
	defer mu.RUnlock()

	return registeredBy[name]
}

// Unregister removes the reconciler with name from the registry. A test that
// registers one of its own removes it when it ends, so that a second run
// of the test registers it again.
func Unregister(
	name string,
) {
	mu.Lock()
	defer mu.Unlock()

	delete(registry, name)
	delete(registeredBy, name)
}

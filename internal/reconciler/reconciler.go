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

// Package reconciler is the framework of the controller's reconcilers. A
// reconciler makes the observed state of osapi equal to a desired state: it
// gets a key from its queue, reads the two states again, and fixes the
// difference. The framework gives each reconciler a queue, retry with a
// backoff, a resync, a lease so that one controller runs it, a status, and
// a pause. specs: components/osapi/reconcilers.md.
package reconciler

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Tick is the key that an Every source puts in the queue.
const Tick = "tick"

// The defaults and the limits of a definition.
const (
	DefaultResync  = 10 * time.Minute
	DefaultWorkers = 1
	minEvery       = time.Second
	minResync      = time.Minute
)

// Handler reconciles one key with the deps of its reconciler.
type Handler[D any] func(ctx context.Context, d D, r Request) (Result, error)

// Definition is one reconciler.
type Definition struct {
	// Name is the reconciler, such as hostname.
	Name string
	// Does is what it does, in one sentence.
	Does string
	// Kind is the thing that it owns, such as AgentHostname.
	Kind string
	// Sources put keys in its queue.
	Sources []Source
	// Mode is where it runs: ModeLeader or ModeEach.
	Mode Mode
	// Workers is how many keys it reconciles at the same time.
	Workers int
	// Resync puts each key that it saw in the queue again at this interval.
	Resync time.Duration
	// Allows are the permissions of its principal, reconciler:<name>, for
	// reconciler.Fix.
	Allows []types.Permission

	depsType reflect.Type
	deps     func() any
	zero     func() any
	handle   func(ctx context.Context, deps any, r Request) (Result, error)
}

// Option is a part of a definition.
type Option func(d *Definition)

// Define makes a reconciler: its name, what it does, the handler that
// reconciles one key, and its options. Register adds it to the registry.
func Define[D any](
	name string,
	does string,
	handle Handler[D],
	opts ...Option,
) *Definition {
	d := &Definition{
		Name:     name,
		Does:     does,
		Mode:     ModeLeader,
		Workers:  DefaultWorkers,
		Resync:   DefaultResync,
		depsType: reflect.TypeFor[D](),
		zero:     func() any { var z D; return z },
	}
	if handle != nil {
		d.handle = func(ctx context.Context, deps any, r Request) (Result, error) {
			typed, _ := deps.(D)

			return handle(ctx, typed, r)
		}
	}
	for _, o := range opts {
		o(d)
	}

	return d
}

// Kind is the thing that the reconciler owns, such as AgentHostname.
func Kind(
	kind string,
) Option {
	return func(d *Definition) { d.Kind = kind }
}

// Watch puts each key of bucket that matches pattern in the queue, when it
// changes, and each one at the start.
func Watch(
	bucket Bucket,
	pattern string,
) Option {
	return func(d *Definition) {
		d.Sources = append(d.Sources, Source{Bucket: bucket, Pattern: pattern})
	}
}

// WatchKeys is Watch, with keys, which maps each key of bucket that changes,
// with its value, to the keys that go in the queue in its place: such as
// the key of a spec to the key of each host that the spec names.
func WatchKeys(
	bucket Bucket,
	pattern string,
	keys func(key string, value []byte) []string,
) Option {
	return func(d *Definition) {
		d.Sources = append(d.Sources,
			Source{Bucket: bucket, Pattern: pattern, Keys: keys, Mapped: true})
	}
}

// Every puts the key Tick in the queue at interval, for a reconciler of one
// state with no key of its own, such as a list.
func Every(
	interval time.Duration,
) Option {
	return func(d *Definition) {
		d.Sources = append(d.Sources, Source{Every: interval})
	}
}

// Resync puts each key that the reconciler saw in the queue again at
// interval, so that a missed event does not stay missed.
func Resync(
	interval time.Duration,
) Option {
	return func(d *Definition) { d.Resync = interval }
}

// Each runs the reconciler in each controller, not only in the one that
// holds its lease: for a cache that each process keeps in memory.
func Each() Option {
	return func(d *Definition) { d.Mode = ModeEach }
}

// Workers is how many keys the reconciler reconciles at the same time. A
// fix waits for an agent's answer, so a reconciler of many hosts needs
// more than one.
func Workers(
	n int,
) Option {
	return func(d *Definition) { d.Workers = n }
}

// Allows are the permissions of the reconciler's principal,
// reconciler:<name>. reconciler.Fix refuses a behavior method whose
// permission is not here.
func Allows(
	perms ...types.Permission,
) Option {
	return func(d *Definition) { d.Allows = append(d.Allows, perms...) }
}

// Principal is the identity of the reconciler in the audit log.
func (d *Definition) Principal() string {
	return "reconciler:" + d.Name
}

// Provide gives def the deps of its handler. The controller calls it
// before the manager starts. A deps of the wrong type is an error.
func Provide[D any](
	def *Definition,
	deps func() D,
) error {
	if def.depsType != reflect.TypeFor[D]() {
		return fmt.Errorf("%w: %s takes %s, not %s",
			ErrDeps, def.Name, def.depsType, reflect.TypeFor[D]())
	}
	def.deps = func() any { return deps() }

	return nil
}

// Provided is the deps that Provide gave def, or nil when it gave none.
// The controller's test reads it, so that each reconciler gets what the
// controller gives it.
func (d *Definition) Provided() any {
	if d.deps == nil {
		return nil
	}

	return d.deps()
}

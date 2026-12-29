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
	"context"
	"time"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/wiring"
)

// Reconciler is a defined reconciler. Define makes one, and Register adds
// it to osapi.
type Reconciler struct {
	d *reconciler.Definition
}

// Name is the name of the reconciler, such as agent-renew.
func (r *Reconciler) Name() string {
	return r.d.Name
}

// Handler reconciles one key with the deps D of its reconciler. It returns
// what the reconciler does with the key next.
type Handler[D any] func(ctx context.Context, d D, r Request) (Result, error)

// Request is one reconcile: the key, and the reconciler that runs it,
// which Fix reads.
type Request struct {
	// Key is the key that the reconcile fixes, such as the key of a host.
	Key string

	// in is the internal request, with the reconciler and its job client.
	in reconciler.Request
}

// Result is what a reconcile asks osapi to do with its key.
type Result struct {
	// RequeueAfter puts the key in the queue again after this time. Zero is
	// done. With an error, the key runs again after the backoff, or after
	// this time when it is shorter.
	RequeueAfter time.Duration
	// Forget drops the key: the desired state no longer names it.
	Forget bool
	// Note is what the handler tells a person about the key, such as
	// "pending removal". The status of the key shows it, also with an error.
	Note string
	// Revision is the revision of the desired state that the handler read,
	// or 0. The status of the key shows it, so a writer of the state can wait
	// for the key.
	Revision uint64
}

// Step is the deps of a reconciler whose work is one function of its
// process, such as the renewal of a credential. RunStep is its handler.
type Step = func(ctx context.Context) error

// RunStep is the Handler of a reconciler whose deps is a Step: it runs the
// step one time.
func RunStep(
	ctx context.Context,
	step Step,
	_ Request,
) (Result, error) {
	return Result{}, step(ctx)
}

// Define makes a reconciler with its name, a sentence that says what it
// does, the handler that reconciles one key, and its options. By default it
// runs in the controller that holds its lease, with one worker.
func Define[D any](
	name string,
	does string,
	handle Handler[D],
	opts ...Option,
) *Reconciler {
	in := make([]reconciler.Option, 0, len(opts))
	for _, o := range opts {
		in = append(in, o.o)
	}

	return &Reconciler{d: reconciler.Define(
		name,
		does,
		func(ctx context.Context, d D, r reconciler.Request) (reconciler.Result, error) {
			res, err := handle(ctx, d, Request{Key: r.Key, in: r})

			return reconciler.Result(res), err
		},
		in...,
	)}
}

// Register adds r to osapi and returns it, so that a package defines and
// registers its reconciler in one statement, in init:
//
//	var Reconciler = reconciler.Register(reconciler.Define(...))
//
// A second reconciler with the same name stops the start of osapi with an
// error that names the two packages.
func Register(
	r *Reconciler,
) *Reconciler {
	reconciler.RegisterBy(r.d, wiring.Caller())

	return r
}

// Option is a part of the definition of a reconciler.
type Option struct {
	o reconciler.Option
}

// Kind is the thing that the reconciler owns, such as AgentNATSUser.
func Kind(
	kind string,
) Option {
	return Option{reconciler.Kind(kind)}
}

// Every puts one key in the queue at interval, for a reconciler of one
// state with no key of its own.
func Every(
	interval time.Duration,
) Option {
	return Option{reconciler.Every(interval)}
}

// Once puts one key in the queue one time, at the start, for a reconciler
// whose handler asks for each later run with RequeueAfter.
func Once() Option {
	return Option{reconciler.Once()}
}

// Resync puts each key that the reconciler saw in the queue again at
// interval, so that a missed event does not stay missed. Zero is no resync.
// With no Resync, it is the reconcilers.resync key of the process, such as
// agent.reconcilers.resync.
func Resync(
	interval time.Duration,
) Option {
	return Option{reconciler.Resync(interval)}
}

// Each runs the reconciler in each controller, not only in the one that
// holds its lease, such as for a cache that each process keeps in memory.
func Each() Option {
	return Option{reconciler.Each()}
}

// InAgent runs the reconciler in each agent, not in the controller.
func InAgent() Option {
	return Option{reconciler.InAgent()}
}

// InNATS runs the reconciler in the NATS server, not in the controller.
func InNATS() Option {
	return Option{reconciler.InNATS()}
}

// Deadline is how long one run of the handler can take. The ctx of the
// handler ends then, and the run is an error.
func Deadline(
	limit time.Duration,
) Option {
	return Option{reconciler.Deadline(limit)}
}

// NoPause is a reconciler that a person cannot pause, such as a heartbeat:
// the process does not work without it.
func NoPause() Option {
	return Option{reconciler.NoPause()}
}

// Workers is how many keys the reconciler reconciles at the same time.
// With no Workers, it is the reconcilers.workers key of the process.
func Workers(
	n int,
) Option {
	return Option{reconciler.Workers(n)}
}

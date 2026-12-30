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

// Package agentfacts is the agent-facts reconciler. It collects the facts of
// the host, for the references of a job and for the facts bucket.
package agentfacts

import (
	"context"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the agent-facts reconciler's definition. osapi dsl reconciler
// spec get lists every option. The config can change the interval while the
// agent runs, and Every is fixed in the definition: thus the source is Once,
// and the handler asks for the next run.
var Reconciler = reconciler.Register(reconciler.Define(
	"agent-facts",
	"Collects the facts of the host, at the interval of the config.",
	Reconcile,
	reconciler.Kind("AgentFacts"),
	reconciler.NoAudit("runs in the agent, whose host keeps no audit log"),
	reconciler.InAgent(),
	reconciler.Once(),
	reconciler.Resync(0),
	reconciler.Each(),
	reconciler.Deadline(time.Minute),
))

// Deps is what the agent-facts reconciler uses.
type Deps struct {
	// Collect collects the facts one time, and gives the interval until the
	// next time, also with an error.
	Collect func(ctx context.Context) (time.Duration, error)
}

// Reconcile collects the facts, and runs again after the interval that the
// config has now. After an error it runs again sooner, with the backoff.
func Reconcile(
	ctx context.Context,
	d Deps,
	_ reconciler.Request,
) (reconciler.Result, error) {
	next, err := d.Collect(ctx)

	return reconciler.Result{RequeueAfter: next}, err
}

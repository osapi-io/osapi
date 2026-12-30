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

// Package stalemachine is the stale-machine reconciler. It deletes each
// admitted machine that has not reported for controller.pki.delete_after.
package stalemachine

import (
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the stale-machine reconciler's definition. osapi dsl
// reconciler spec get lists every option. It reconciles the record of each
// admitted machine, and runs again at the deadline of the machine.
var Reconciler = reconciler.Register(reconciler.Define(
	"stale-machine",
	"Deletes each admitted machine that has not reported for controller.pki.delete_after.",
	Reconcile,
	reconciler.Kind("StaleMachine"),
	reconciler.Audits("agent.delete"),
	reconciler.Watch(reconciler.BucketEnrollment, admission.AdmittedKeys),
))

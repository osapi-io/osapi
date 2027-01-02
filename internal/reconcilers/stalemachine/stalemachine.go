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
// admitted machine that has not reported for controller.pki.delete_after, and
// frees the record of each name that no admitted machine has.
package stalemachine

import (
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// name is the name of the reconciler. Its principal in the audit log is
// reconciler:<name>.
const name = "stale-machine"

// Reconciler is the stale-machine reconciler's definition. osapi dsl
// reconciler spec get lists every option. It reconciles the record of each
// admitted machine, and runs again at the deadline of the machine. It also
// reconciles the record of each name, and runs again when the record is older
// than controller.pki.name_grace_period.
var Reconciler = reconciler.Register(reconciler.Define(
	name,
	"Deletes each admitted machine that has not reported for controller.pki.delete_after, and frees the record of each name that no admitted machine has.",
	Reconcile,
	reconciler.Kind("StaleMachine"),
	reconciler.Audits("agent.delete", "agent.name.free"),
	reconciler.Watch(reconciler.BucketEnrollment, admission.AdmittedKeys),
	reconciler.Watch(reconciler.BucketEnrollment, admission.NameKeys),
))

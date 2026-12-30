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

// Package keycache is the reconciler of the key cache of each controller:
// the cached key of each admitted machine follows its record in the
// enrollment bucket, which any controller can change.
package keycache

import (
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// name is the name of the reconciler. Its principal in the audit log is
// reconciler:<name>.
const name = "keycache"

// Reconciler is the keycache reconciler's definition. osapi dsl reconciler
// spec get lists every option. It runs in each controller, because each
// controller keeps its own cache of the keys.
var Reconciler = reconciler.Register(reconciler.Define(
	name,
	"Drops the cached key of each admitted machine whose record in the enrollment bucket changes or goes, so the key cache of each controller equals the bucket.",
	Reconcile,
	reconciler.Kind("AgentKeyCache"),
	reconciler.Audits("agent.key.forget"),
	reconciler.Watch(reconciler.BucketEnrollment, admission.AcceptedKVPrefix+">"),
	reconciler.Each(),
))

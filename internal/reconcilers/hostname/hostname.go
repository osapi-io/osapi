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

// Package hostname is the reconciler of the hostname of each admitted
// machine: its record follows the hostname that its signed registration
// reports, after a rename of the host.
package hostname

import (
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the hostname reconciler's definition.
var Reconciler = reconciler.Register(reconciler.Define(
	"hostname",
	"Renames the record of each admitted machine to the hostname that its signed registration reports.",
	Reconcile,
	reconciler.Kind("AgentHostname"),
	reconciler.Audits("agent.rename"),
	reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
))

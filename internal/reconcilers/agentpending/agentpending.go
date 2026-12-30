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

// Package agentpending is the agent-pending reconciler. It reports each
// pending change that the controller does not have yet, and each rescue that
// ran.
package agentpending

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the agent-pending reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs each 5 seconds, because a
// person waits for the confirm of a change.
var Reconciler = reconciler.Register(reconciler.Define(
	"agent-pending",
	"Reports each pending change and each rescue of the agent.",
	reconciler.RunStep,
	reconciler.Kind("AgentPendingChanges"),
	reconciler.NoAudit("runs in the agent, whose host keeps no audit log"),
	reconciler.InAgent(),
	reconciler.Every(5*time.Second),
	reconciler.Each(),
	reconciler.Deadline(10*time.Second),
))

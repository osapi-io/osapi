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

// Package agentrenew is the agent-renew reconciler. It renews the JWT of the
// NATS user of the agent, in operator mode, when a third of its life is left.
package agentrenew

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the agent-renew reconciler's definition. osapi dsl reconciler
// spec get lists every option. It runs only in an agent that joined with a
// JWT. The controller writes the audit entry agent.nats.renew when it answers.
var Reconciler = reconciler.Register(reconciler.Define(
	"agent-renew",
	"Renews the JWT of the NATS user of the agent.",
	reconciler.RunStep,
	reconciler.Kind("AgentNATSUser"),
	reconciler.NoAudit("runs in the agent, whose host keeps no audit log"),
	reconciler.InAgent(),
	reconciler.Every(time.Minute),
	reconciler.Each(),
	reconciler.Deadline(time.Minute),
))

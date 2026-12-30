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

// Package reconciler is the DSL of an osapi reconciler: a loop that makes
// the observed state of osapi equal to a desired state. It gets a key from
// its queue, reads the two states again, and fixes the difference. osapi
// gives each reconciler its queue, a retry with a backoff, a deadline, a
// status, and a pause.
//
// The built-in reconcilers of osapi are written with this package:
//
//	var Reconciler = reconciler.Register(reconciler.Define(
//		"agent-renew", "Renews the JWT of the NATS user of the agent.",
//		reconciler.RunStep,
//		reconciler.Kind("AgentNATSUser"),
//		reconciler.NoAudit("runs in the agent, whose host keeps no audit log"),
//		reconciler.InAgent(),
//		reconciler.Every(time.Minute),
//	))
//
// The handler of a reconciler takes its deps: the process that runs it gives
// them when it starts. A reconciler whose work is one function of its
// process takes a Step, and RunStep is its handler.
package reconciler

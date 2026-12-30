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
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
// IN THE SOFTWARE.

// Package deadletters is the dead-letters reconciler. It keeps a record of
// the job of each dead letter, so a dead letter shows its job after the job
// store removed the job.
package deadletters

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the dead-letters reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs in each controller, so a
// dead letter gets its record while one controller runs. Its step is a
// create, so two controllers write one record.
var Reconciler = reconciler.Register(reconciler.Define(
	"dead-letters",
	"Records the job, the target, the operation and the error of each new dead letter while the job store has the job, and removes the record of a dead letter that the stream removed.",
	reconciler.RunStep,
	reconciler.Kind("DeadLetter"),
	reconciler.NoAudit(
		"records each dead letter of the job stream, a state of the job that the job has",
	),
	reconciler.Every(10*time.Second),
	reconciler.Each(),
	reconciler.Deadline(10*time.Second),
))

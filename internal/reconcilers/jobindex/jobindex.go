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

// Package jobindex is the job-index reconciler. It keeps the index of the
// jobs of each controller on the job store, so the job list, the counts and
// the timeline read no list of the keys of the store.
package jobindex

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the job-index reconciler's definition. osapi dsl reconciler
// spec get lists every option. It runs in each controller, because each one
// reads the jobs from its own index.
var Reconciler = reconciler.Register(reconciler.Define(
	"job-index",
	"Starts the watches of the job store that fill the index of the jobs, and starts them again after one ends.",
	reconciler.RunStep,
	reconciler.Kind("JobIndex"),
	reconciler.NoAudit("keeps the index of the jobs in memory, which is not a state of osapi"),
	reconciler.Every(10*time.Second),
	reconciler.Each(),
	reconciler.Deadline(10*time.Second),
))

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

package reconcilers

import (
	"context"

	"github.com/osapi-io/osapi/internal/reconciler"
)

// Deps is what the reconciler group's handlers use.
type Deps struct {
	// Reconcilers reads and changes the state of the reconcilers: the
	// controller's reconciler.Manager.
	Reconcilers Reconcilers
	// Hostnames is the hostname of each machine ID that the agents and the
	// admission records know. Nil names none.
	Hostnames func(ctx context.Context) map[string]string
}

// Reconcilers reads the status and the timeline of the reconcilers, and
// pauses, resumes and runs one.
type Reconcilers interface {
	List(ctx context.Context) ([]reconciler.Status, error)
	Get(ctx context.Context, name string) (reconciler.Details, error)
	Timeline(ctx context.Context, name string) ([]reconciler.KeyResult, error)
	Pause(ctx context.Context, name string, paused bool) error
	Run(ctx context.Context, name string, key string) error
}

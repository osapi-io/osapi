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

package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/osapi-io/osapi/internal/job"
)

// ProcessorFunc is a function that handles a job request and returns
// a JSON-encoded result.
type ProcessorFunc func(context.Context, job.Request) (json.RawMessage, error)

// TakesFunc is nil when the agent can run a job request, or else why it
// cannot.
type TakesFunc func(job.Request) error

// ProviderRegistry maps job categories to processor functions.
type ProviderRegistry struct {
	processors map[string]ProcessorFunc
	takes      map[string]TakesFunc
}

// NewProviderRegistry creates an empty ProviderRegistry.
func NewProviderRegistry() *ProviderRegistry {
	return &ProviderRegistry{
		processors: make(map[string]ProcessorFunc),
		takes:      make(map[string]TakesFunc),
	}
}

// Register associates a category with a processor function.
func (r *ProviderRegistry) Register(
	category string,
	processFn ProcessorFunc,
) {
	r.processors[category] = processFn
}

// RegisterTakes sets the TakesFunc of category. A category with none takes
// each job.
func (r *ProviderRegistry) RegisterTakes(
	category string,
	takesFn TakesFunc,
) {
	r.takes[category] = takesFn
}

// Takes is nil when the agent can run req, or else why it cannot: no
// processor has its category, or the TakesFunc of the category refuses it.
func (r *ProviderRegistry) Takes(
	req job.Request,
) error {
	if _, ok := r.processors[req.Category]; !ok {
		return fmt.Errorf("unsupported job category: %s", req.Category)
	}
	if fn := r.takes[req.Category]; fn != nil {
		return fn(req)
	}

	return nil
}

// Dispatch routes a job request to the registered processor for its category.
func (r *ProviderRegistry) Dispatch(
	ctx context.Context,
	req job.Request,
) (json.RawMessage, error) {
	fn, ok := r.processors[req.Category]
	if !ok {
		return nil, fmt.Errorf("unsupported job category: %s", req.Category)
	}

	return fn(ctx, req)
}

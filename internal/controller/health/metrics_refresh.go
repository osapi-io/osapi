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

package health

import (
	"context"
	"errors"
	"time"

	api "github.com/osapi-io/osapi/internal/controller/endpoints/health"
)

// errIncomplete is a refresh whose read of the registry failed, or left out a
// component.
var errIncomplete = errors.New("the registry did not read in full: the cache keeps its last " +
	"metrics; the log has each entry")

// RefreshMetrics reads the metrics one time and puts them in the cache, so the
// health endpoint answers from the cache and never waits for NATS. The
// health-metrics reconciler runs it. A read of the registry that is not
// complete is an error, and it is not cached: the cache keeps the last full
// read until the next one.
func (h *Health) RefreshMetrics(
	ctx context.Context,
) error {
	resp := api.StatusResponse{}

	reconcilers, complete := h.populateMetrics(ctx, &resp)
	if !complete {
		return errIncomplete
	}

	h.metricsCacheMu.Lock()
	h.metricsCache = &cachedMetrics{
		resp:        resp,
		reconcilers: reconcilers,
		fetchedAt:   time.Now(),
	}
	h.metricsCacheMu.Unlock()

	return nil
}

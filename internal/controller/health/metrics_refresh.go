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
	"log/slog"
	"time"

	api "github.com/osapi-io/osapi/internal/controller/endpoints/health"
)

// StartMetricsRefresh starts a background goroutine that refreshes the
// metrics cache on a fixed interval. This ensures the health endpoint
// always serves from cache and never blocks on NATS queries. It returns
// stop, which ends the refresh and waits until the goroutine returned: call
// it before the NATS connection that the metrics read closes.
func (h *Health) StartMetricsRefresh(
	ctx context.Context,
) (stop func()) {
	if h.Metrics == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	interval := h.MetricsRefreshInterval
	if interval == 0 {
		interval = metricsCacheTTL
	}

	h.logger.Info(
		"metrics cache refresh started",
		slog.String("interval", interval.String()),
	)

	go func() {
		defer close(done)
		h.refreshMetricsCache(ctx)
		h.logger.Info(
			"metrics cache initialized",
			slog.String("next_in", interval.String()),
		)

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				h.logger.Info("metrics cache refresh stopped")

				return
			case <-ticker.C:
				h.refreshMetricsCache(ctx)
				h.logger.Debug(
					"metrics cache refreshed",
					slog.String("next_in", interval.String()),
				)
			}
		}
	}()

	return func() {
		cancel()
		<-done
	}
}

// refreshMetricsCache fetches fresh metrics and updates the cache.
func (h *Health) refreshMetricsCache(
	ctx context.Context,
) {
	resp := api.StatusResponse{}

	// A registry read that failed is not cached: the request that comes
	// next reads the bucket again, and the cache keeps the last full read
	// until then.
	if !h.populateMetrics(ctx, &resp) {
		return
	}

	h.metricsCacheMu.Lock()
	h.metricsCache = &cachedMetrics{
		resp:      resp,
		fetchedAt: time.Now(),
	}
	h.metricsCacheMu.Unlock()
}

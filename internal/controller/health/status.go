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
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/osapi-io/osapi/internal/clusterspec"
	api "github.com/osapi-io/osapi/internal/controller/endpoints/health"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/healthmetrics"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// metricTimeout is the per-metric context deadline. Individual metric
// collectors that exceed this are logged and skipped so one slow NATS
// call doesn't stall the entire response.
const metricTimeout = 3 * time.Second

// The statuses of a check. Only the check of the reconcilers is paused, and
// only the check of the rollout is waiting.
const (
	checkOK      = "ok"
	checkPaused  = "paused"
	checkWaiting = "waiting"
	checkError   = "error"
)

// degraded is the overall status when a check is not ok.
const degraded = "degraded"

// Ready checks the controller's dependencies: nil when it can take
// traffic.
func (h *Health) Ready(
	ctx context.Context,
) error {
	err := h.Checker.CheckHealth(ctx)
	if err != nil {
		// The probe answers with no token, so it does not give the cause,
		// such as the URL of NATS. The log has it.
		h.logger.WarnContext(ctx, "the controller is not ready", slog.String("error", err.Error()))
	}

	return err
}

// Status is the health of each component, with the metrics of the system.
// Its status is degraded when a component is not healthy.
func (h *Health) Status(
	ctx context.Context,
) api.StatusResponse {
	return h.buildStatusResponse(
		ctx,
		h.Checker.CheckNATS(ctx),
		h.Checker.CheckKV(ctx),
		h.Checker.CheckStore(ctx),
	)
}

// buildStatusResponse constructs the status response from component checks and metrics.
func (h *Health) buildStatusResponse(
	ctx context.Context,
	natsErr error,
	kvErr error,
	storeErr error,
) api.StatusResponse {
	uptime := time.Since(h.StartTime).Round(time.Second).String()

	overall := "ok"
	if natsErr != nil || kvErr != nil || storeErr != nil {
		overall = degraded
	}

	resp := api.StatusResponse{
		Status:  overall,
		Version: h.Version,
		Uptime:  uptime,
		Checks: []api.Check{
			check("nats", natsErr),
			check("kv", kvErr),
			check("job_store", storeErr),
		},
	}

	if h.Metrics != nil {
		reconcilers := h.populateMetricsWithCache(ctx, &resp)
		resp.Checks = append(resp.Checks, reconcilers)
		// A pause is the choice of a person, so it does not degrade the status.
		if reconcilers.Status == checkError {
			resp.Status = degraded
		}
	}
	if h.Rollout != nil {
		rollout := rolloutCheck(ctx, h.Rollout)
		resp.Checks = append(resp.Checks, rollout)
		// A gate waits for a person, as a pause does.
		if rollout.Status == checkError {
			resp.Status = degraded
		}
	}

	return resp
}

// rolloutCheck is the check of the rollout of the Cluster spec: waiting while
// a gate waits for an admin, error when the rollout stopped or does not read,
// else ok. Its text has the revision, the gate and the failures, and no
// reason of a denial: the auditor and observer roles read the health.
func rolloutCheck(
	ctx context.Context,
	r Rollout,
) api.Check {
	c := api.Check{Name: "rollout", Status: checkOK}
	spec, revision, err := r.Get(ctx)
	var p clusterspec.Progress
	if err == nil {
		p, _, err = r.Progress(ctx)
	}
	if err != nil {
		c.Status, c.Error = checkError, "the rollout of the Cluster spec could not be read"

		return c
	}
	st := clusterspec.StatusOf(spec, revision, p, nil)
	switch st.State {
	case clusterspec.RolloutWaiting:
		c.Status = checkWaiting
		c.Error = fmt.Sprintf("revision %d waits for the approval of gate %s", st.Revision, st.Gate)
	case clusterspec.RolloutStopped:
		c.Status = checkError
		c.Error = fmt.Sprintf(
			"revision %d stopped: %d failed hosts of %d allowed, or a denied gate",
			st.Revision,
			st.Failures,
			st.MaxFailures,
		)
	}

	return c
}

// populateMetricsWithCache serves cached metrics if fresh enough,
// otherwise fetches new metrics and caches them. It returns the check of the
// reconcilers, which is as old as the metrics.
func (h *Health) populateMetricsWithCache(
	ctx context.Context,
	resp *api.StatusResponse,
) api.Check {
	h.metricsCacheMu.RLock()
	cached := h.metricsCache
	h.metricsCacheMu.RUnlock()

	if cached != nil && time.Since(cached.fetchedAt) < metricsCacheTTL {
		copyMetricsFromCache(cached, resp)

		return cached.reconcilers
	}

	// A registry read that failed is not cached, so the next request
	// reads the bucket again.
	reconcilers, complete := h.populateMetrics(ctx, resp)
	if !complete {
		return reconcilers
	}

	h.metricsCacheMu.Lock()
	h.metricsCache = &cachedMetrics{
		resp:        *resp,
		reconcilers: reconcilers,
		fetchedAt:   time.Now(),
	}
	h.metricsCacheMu.Unlock()

	return reconcilers
}

// copyMetricsFromCache copies metric fields from a cached response.
// Component-level fields (Status, Uptime, Version) are always fresh.
func copyMetricsFromCache(
	cached *cachedMetrics,
	resp *api.StatusResponse,
) {
	resp.NATS = cached.resp.NATS
	resp.Streams = cached.resp.Streams
	resp.KVBuckets = cached.resp.KVBuckets
	resp.ObjectStores = cached.resp.ObjectStores
	resp.Jobs = cached.resp.Jobs
	resp.Agents = cached.resp.Agents
	resp.Consumers = cached.resp.Consumers
	resp.Registry = cached.resp.Registry
}

// check is the result of one check of the controller: ok, or error with
// why.
func check(
	name string,
	err error,
) api.Check {
	if err != nil {
		return api.Check{Name: name, Status: checkError, Error: err.Error()}
	}

	return api.Check{Name: name, Status: checkOK}
}

// reconcilersCheck is the check of all the reconcilers, with the loops of the
// agents and of NATS: error when one has an error or when the list does not read,
// else paused when a person paused one. Its text has the names and not the errors:
// a role that reads the health can lack the permission to read the reconcilers.
func reconcilersCheck(
	list []reconciler.Status,
	err error,
) api.Check {
	c := api.Check{Name: "reconcilers", Status: checkOK}
	if err != nil {
		c.Status, c.Error = checkError, "the list of the reconcilers could not be read"

		return c
	}
	var failed, paused, text []string
	for _, st := range list {
		switch {
		case st.LastErr != "":
			failed = append(failed, st.Name)
		case st.Paused:
			paused = append(paused, st.Name)
		}
	}
	if len(paused) > 0 {
		c.Status = checkPaused
		text = []string{fmt.Sprintf("%d paused: %s", len(paused), strings.Join(paused, ", "))}
	}
	if len(failed) > 0 {
		have := "have"
		if len(failed) == 1 {
			have = "has"
		}
		c.Status = checkError
		text = append([]string{
			fmt.Sprintf("%d %s an error: %s", len(failed), have, strings.Join(failed, ", ")),
		}, text...)
	}
	c.Error = strings.Join(text, "; ")

	return c
}

// lost is each component that the last read of the registry had and
// entries do not, by type.hostname, and keeps entries as the last read. A
// list of keys can miss a key that exists, with no error
// (osapi-io/osapi#2147): a read that lost a component is not cached, and
// the next read without it, as after the component left, is. A read with a
// skip keeps the components of the last read, as its skip can be one.
func (h *Health) lost(
	entries []ComponentEntry,
	skip bool,
) []string {
	now := make(map[string]bool, len(entries))
	for _, e := range entries {
		now[e.Type+"."+e.Hostname] = true
	}
	h.metricsCacheMu.Lock()
	defer h.metricsCacheMu.Unlock()
	var out []string
	for key := range h.lastRegistry {
		switch {
		case now[key]:
		case skip:
			now[key] = true
		default:
			out = append(out, key)
		}
	}
	h.lastRegistry = now
	slices.Sort(out)

	return out
}

// populateMetrics enriches the response with system metrics. All calls
// run concurrently with per-metric timeouts. If one fails, log and skip.
// reconcilers is the check of the reconcilers. complete is false when the
// registry read failed, or left out an entry, so the caller does not cache the
// response.
func (h *Health) populateMetrics(
	ctx context.Context,
	resp *api.StatusResponse,
) (reconcilers api.Check, complete bool) {
	registryRead := false
	var (
		mu               sync.Mutex
		wg               sync.WaitGroup
		natsInfo         *natsconn.Connection
		streams          []StreamMetrics
		kvBuckets        []KVMetrics
		objectStores     []ObjectStoreMetrics
		jobStats         *JobMetrics
		agentStats       *AgentMetrics
		componentEntries []ComponentEntry
		loops            []reconciler.Status
		loopsErr         error
	)

	collect := func(
		fn func(ctx context.Context),
	) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			metricCtx, cancel := context.WithTimeout(ctx, metricTimeout)
			defer cancel()
			fn(metricCtx)
		}()
	}

	collect(func(fnCtx context.Context) {
		info, err := h.Metrics.GetNATSInfo(fnCtx)
		if err != nil {
			h.logger.Warn("failed to get NATS info for status", slog.Any("error", err))
			return
		}
		mu.Lock()
		natsInfo = info
		mu.Unlock()
	})

	collect(func(fnCtx context.Context) {
		s, err := h.Metrics.GetStreamInfo(fnCtx)
		if err != nil {
			h.logger.Warn("failed to get stream info for status", slog.Any("error", err))
			return
		}
		mu.Lock()
		streams = s
		mu.Unlock()
	})

	collect(func(fnCtx context.Context) {
		b, err := h.Metrics.GetKVInfo(fnCtx)
		if err != nil {
			h.logger.Warn("failed to get KV info for status", slog.Any("error", err))
			return
		}
		mu.Lock()
		kvBuckets = b
		mu.Unlock()
	})

	collect(func(fnCtx context.Context) {
		o, err := h.Metrics.GetObjectStoreInfo(fnCtx)
		if err != nil {
			h.logger.Warn("failed to get Object Store info for status", slog.Any("error", err))
			return
		}
		mu.Lock()
		objectStores = o
		mu.Unlock()
	})

	collect(func(fnCtx context.Context) {
		j, err := h.Metrics.GetJobStats(fnCtx)
		if err != nil {
			h.logger.Warn("failed to get job stats for status", slog.Any("error", err))
			return
		}
		mu.Lock()
		jobStats = j
		mu.Unlock()
	})

	collect(func(fnCtx context.Context) {
		a, err := h.Metrics.GetAgentStats(fnCtx)
		if err != nil {
			h.logger.Warn("failed to get agent stats for status", slog.Any("error", err))
			return
		}
		mu.Lock()
		agentStats = a
		mu.Unlock()
	})

	// Consumer count is derived from stream info (Consumers field)
	// instead of enumerating individual consumers via ListConsumers.
	// This avoids N sequential NATS API calls per consumer.

	collect(func(fnCtx context.Context) {
		entries, err := h.Metrics.GetComponentRegistry(fnCtx)
		var skipped *SkippedEntriesError
		switch {
		case errors.As(err, &skipped):
			for _, key := range slices.Sorted(maps.Keys(skipped.Keys)) {
				h.logger.Warn("left a registry entry out of status",
					slog.String("key", key), slog.Any("error", skipped.Keys[key]))
			}
		case err != nil:
			h.logger.Warn("failed to get component registry for status", slog.Any("error", err))
			return
		}
		lost := h.lost(entries, skipped != nil)
		for _, key := range lost {
			h.logger.Info(
				"a registry read lost a component that the last read had; it is not cached",
				slog.String("key", key),
			)
		}
		mu.Lock()
		componentEntries = entries
		registryRead = skipped == nil && len(lost) == 0
		mu.Unlock()
	})

	collect(func(fnCtx context.Context) {
		list, err := h.Metrics.GetReconcilers(fnCtx)
		if err != nil {
			h.logger.Warn("failed to list the reconcilers for status", slog.Any("error", err))
		}
		mu.Lock()
		loops, loopsErr = list, err
		mu.Unlock()
	})

	wg.Wait()

	if registryRead {
		// The list still has the error of the last run of health-metrics, which
		// this read ends. The first read after an agent left is such an error.
		loops = slices.DeleteFunc(loops, func(st reconciler.Status) bool {
			return st.Name == healthmetrics.Reconciler.Name() && st.LastErr != ""
		})
	}

	resp.NATS = natsInfo

	if streams != nil {
		resp.Streams = make([]api.StreamInfo, 0, len(streams))
		totalConsumers := 0
		for _, s := range streams {
			resp.Streams = append(resp.Streams, api.StreamInfo{
				Name:      s.Name,
				Messages:  int(s.Messages), //nolint:gosec // a stream's count fits an int
				Bytes:     int(s.Bytes),    //nolint:gosec // a stream's size fits an int
				Consumers: s.Consumers,
			})
			totalConsumers += s.Consumers
		}
		resp.Consumers = totalConsumers
	}

	if kvBuckets != nil {
		resp.KVBuckets = make([]api.KVBucketInfo, 0, len(kvBuckets))
		for _, b := range kvBuckets {
			resp.KVBuckets = append(resp.KVBuckets, api.KVBucketInfo{
				Name:     b.Name,
				Keys:     b.Keys,
				Bytes:    int(b.Bytes), //nolint:gosec // a bucket's size fits an int
				MaxBytes: int(b.MaxBytes),
			})
		}
	}

	if objectStores != nil {
		resp.ObjectStores = make([]api.ObjectStoreInfo, 0, len(objectStores))
		for _, o := range objectStores {
			resp.ObjectStores = append(resp.ObjectStores, api.ObjectStoreInfo{
				Name: o.Name,
				Size: int(o.Size), //nolint:gosec // a store's size fits an int
			})
		}
	}

	if jobStats != nil {
		resp.Jobs = &api.JobStats{
			Total:      jobStats.Total,
			Submitted:  jobStats.Submitted,
			Processing: jobStats.Processing,
			Completed:  jobStats.Completed,
			Failed:     jobStats.Failed,
			NotFound:   jobStats.NotFound,
			DLQ:        jobStats.DLQ,
		}
	}

	if agentStats != nil {
		stats := api.AgentStats{
			Total: agentStats.Total, Ready: agentStats.Ready, Admitted: agentStats.Admitted,
		}
		for _, a := range agentStats.Agents {
			stats.Agents = append(stats.Agents, api.AgentDetail{
				Hostname:   a.Hostname,
				Labels:     a.Labels,
				Registered: a.Registered,
			})
		}
		resp.Agents = &stats
	}

	if componentEntries != nil {
		resp.Registry = make([]api.ComponentEntry, 0, len(componentEntries))
		for _, e := range componentEntries {
			entry := api.ComponentEntry{
				Type:         e.Type,
				Hostname:     e.Hostname,
				Status:       e.Status,
				Age:          e.Age,
				CPUPercent:   float32(e.CPUPercent),
				MemBytes:     e.MemBytes,
				Version:      e.Version,
				Crypto:       e.Crypto,
				NATS:         e.NATS,
				Extensions:   e.Extensions,
				BinarySHA256: e.BinarySHA256,
			}
			if e.Crypto != nil {
				entry.FIPS = e.Crypto.Verdict()
				entry.FIPSMode = e.Crypto.Mode
				approved := e.Crypto.Approved()
				entry.FIPSApproved = &approved
			}
			if len(e.Conditions) > 0 {
				entry.Conditions = append([]types.ConditionType(nil), e.Conditions...)
				entry.Reasons = append([]string(nil), e.Reasons...)
			}
			// A sub-component is named for its component, such as
			// controller.api; under its component it is api.
			for _, name := range slices.Sorted(maps.Keys(e.SubComponents)) {
				sc := e.SubComponents[name]
				entry.Components = append(entry.Components, api.ComponentEntry{
					Type:    strings.TrimPrefix(name, e.Type+"."),
					Status:  sc.Status,
					Address: sc.Address,
					URL:     sc.URL,
					Error:   sc.Error,
				})
			}
			resp.Registry = append(resp.Registry, entry)
		}
	}

	return reconcilersCheck(loops, loopsErr), registryRead
}

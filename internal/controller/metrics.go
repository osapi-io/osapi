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

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/health"
	"github.com/osapi-io/osapi/internal/job"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// natsStatus is the part of a NATS client that the health metrics read.
type natsStatus interface {
	Connection() natsclient.Connection
	StreamInfo(ctx context.Context, name string) (*jetstream.StreamInfo, error)
	KVStatus(ctx context.Context, bucket string) (jetstream.KeyValueStatus, error)
	KVKeys(ctx context.Context, bucket string, filters ...string) ([]string, error)
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	ObjectStoreStatus(ctx context.Context, bucket string) (jetstream.ObjectStoreStatus, error)
}

// admissionLister lists the admission record of each machine, for the
// count of the admitted machines.
type admissionLister interface {
	List(ctx context.Context) ([]admission.Record, error)
}

// newHealthChecker checks that NATS is connected and that the jobs bucket
// answers.
func newHealthChecker(
	nc interface {
		Connection() natsclient.Connection
		KVStatus(ctx context.Context, bucket string) (jetstream.KeyValueStatus, error)
	},
	jobsBucket string,
) *health.NATSChecker {
	return &health.NATSChecker{
		NATSCheck: func(context.Context) error {
			if nc.Connection().URL == "" {
				return fmt.Errorf("nats not connected")
			}

			return nil
		},
		KVCheck: func(ctx context.Context) error {
			_, err := nc.KVStatus(ctx, jobsBucket)
			if err != nil {
				return fmt.Errorf("kv bucket not accessible: %w", err)
			}

			return nil
		},
		StoreCheck: func(ctx context.Context) error {
			status, err := nc.KVStatus(ctx, jobsBucket)
			if err != nil {
				return fmt.Errorf("kv bucket not accessible: %w", err)
			}

			return storeWarning(status.Bytes(), kvMaxBytes(status))
		},
	}
}

// storeWarnPercent is how full the jobs bucket is when health status says
// so. At max_bytes the controller removes the oldest finished jobs, so the
// warning comes before that.
const storeWarnPercent = 80

// storeWarning is an error when used is at least storeWarnPercent of max,
// or nil. A bucket with no limit has a max of zero or less.
func storeWarning(
	used uint64,
	maxBytes int64,
) error {
	if maxBytes <= 0 {
		return nil
	}
	percent := used * 100 / uint64(maxBytes)
	if percent < storeWarnPercent {
		return nil
	}

	return fmt.Errorf(
		"the job store is %d%% full: %d of %d bytes; at the limit the oldest finished jobs are removed",
		percent,
		used,
		maxBytes,
	)
}

// kvMaxBytes is the max_bytes of a bucket's stream, or zero when its
// status does not say.
func kvMaxBytes(
	status jetstream.KeyValueStatus,
) int64 {
	bs, ok := status.(*jetstream.KeyValueBucketStatus)
	if !ok || bs.StreamInfo() == nil {
		return 0
	}

	return bs.StreamInfo().Config.MaxBytes
}

// configuredKVBuckets returns the name of each KV bucket that cfg names.
func configuredKVBuckets(
	namespace string,
	cfg config.NATS,
) []string {
	var buckets []string
	for _, info := range cfg.AllKVBuckets() {
		if info.Bucket != "" {
			buckets = append(buckets, job.ApplyNamespaceToInfraName(namespace, info.Bucket))
		}
	}

	return buckets
}

// configuredObjectBuckets returns the name of each Object Store bucket that
// cfg names.
func configuredObjectBuckets(
	namespace string,
	cfg config.NATS,
) []string {
	var buckets []string
	for _, info := range cfg.AllObjectStoreBuckets() {
		if info.Bucket != "" {
			buckets = append(
				buckets,
				job.ApplyNamespaceToInfraName(namespace, info.Bucket),
			)
		}
	}

	return buckets
}

// newMetricsProvider reads the state of NATS, the jobs and the components for
// the health status endpoint. host is the host of this controller.
func newMetricsProvider(
	nc natsStatus,
	streamName string,
	kvBuckets []string,
	objBuckets []string,
	jc jobclient.JobClient,
	registryBucket string,
	host string,
	admissions admissionLister,
) *health.ClosureMetricsProvider {
	return &health.ClosureMetricsProvider{
		NATSInfoFn: func(_ context.Context) (*natsconn.Connection, error) {
			conn := nc.Connection()
			if conn.URL == "" {
				return nil, fmt.Errorf("NATS client unavailable")
			}

			return natsconn.From(conn), nil
		},
		StreamInfoFn: func(fnCtx context.Context) ([]health.StreamMetrics, error) {
			info, err := nc.StreamInfo(fnCtx, streamName)
			if err != nil {
				return nil, fmt.Errorf("stream info: %w", err)
			}

			return []health.StreamMetrics{
				{
					Name:      streamName,
					Messages:  info.State.Msgs,
					Bytes:     info.State.Bytes,
					Consumers: info.State.Consumers,
				},
			}, nil
		},
		KVInfoFn: func(fnCtx context.Context) ([]health.KVMetrics, error) {
			results := make([]health.KVMetrics, 0, len(kvBuckets))
			for _, name := range kvBuckets {
				status, err := nc.KVStatus(fnCtx, name)
				if err != nil {
					continue
				}
				results = append(results, health.KVMetrics{
					Name:     status.Bucket(),
					Keys:     int(status.Values()),
					Bytes:    status.Bytes(),
					MaxBytes: kvMaxBytes(status),
				})
			}

			return results, nil
		},
		ObjectStoreInfoFn: func(fnCtx context.Context) ([]health.ObjectStoreMetrics, error) {
			results := make([]health.ObjectStoreMetrics, 0, len(objBuckets))
			for _, name := range objBuckets {
				status, err := nc.ObjectStoreStatus(fnCtx, name)
				if err != nil {
					continue
				}
				results = append(results, health.ObjectStoreMetrics{
					Name: status.Bucket(),
					Size: status.Size(),
				})
			}

			return results, nil
		},
		JobStatsFn: func(fnCtx context.Context) (*health.JobMetrics, error) {
			stats, err := jc.GetQueueSummary(fnCtx)
			if err != nil {
				return nil, fmt.Errorf("job stats: %w", err)
			}

			return &health.JobMetrics{
				Total:      stats.TotalJobs,
				Submitted:  stats.StatusCounts[types.JobStatusSubmitted],
				Processing: stats.StatusCounts[types.JobStatusProcessing],
				Completed:  stats.StatusCounts[types.JobStatusCompleted],
				Failed:     stats.StatusCounts[types.JobStatusFailed],
				NotFound:   stats.StatusCounts[types.JobStatusNotFound],
				DLQ:        stats.DLQCount,
			}, nil
		},
		AgentStatsFn: func(fnCtx context.Context) (*health.AgentMetrics, error) {
			agents, err := jc.ListAgents(fnCtx)
			if err != nil {
				return nil, fmt.Errorf("agent stats: %w", err)
			}

			details := make([]health.AgentDetail, 0, len(agents))
			ready := 0
			for _, a := range agents {
				// A drained agent is registered but takes no jobs, so it is
				// not ready.
				if a.State == "" || a.State == types.AgentReady {
					ready++
				}
				labels := ""
				for k, v := range a.Labels {
					if labels != "" {
						labels += ", "
					}
					labels += k + "=" + v
				}
				registered := cli.FormatAge(time.Since(a.RegisteredAt)) + " ago"
				details = append(details, health.AgentDetail{
					Hostname:   a.Hostname,
					Labels:     labels,
					Registered: registered,
				})
			}

			// The admitted machines are the count that the fleet must have,
			// with a machine that stopped reporting.
			admitted := 0
			if admissions != nil {
				records, err := admissions.List(fnCtx)
				if err != nil {
					return nil, fmt.Errorf("agent stats: %w", err)
				}
				for _, r := range records {
					if r.State == types.AdmissionAdmitted {
						admitted++
					}
				}
			}

			return &health.AgentMetrics{
				Total:    len(agents),
				Ready:    ready,
				Admitted: admitted,
				Agents:   details,
			}, nil
		},
		ComponentRegistryFn: func(fnCtx context.Context) ([]health.ComponentEntry, error) {
			if registryBucket == "" {
				return nil, fmt.Errorf("registry KV not configured")
			}

			keys, err := nc.KVKeys(fnCtx, registryBucket)
			if err != nil {
				return nil, fmt.Errorf("list registry keys: %w", err)
			}
			// The controller reads its own key also when the list misses
			// it: a list can miss a key that exists, with no error
			// (osapi-io/osapi#2111). A key that is not there is left out,
			// so the status of the read is not cached.
			if own := "controller." + job.SanitizeHostname(host); !slices.Contains(keys, own) {
				keys = append(keys, own)
			}

			entries := make([]health.ComponentEntry, 0, len(keys))
			skipped := map[string]error{}
			for _, key := range keys {
				parts := strings.SplitN(key, ".", 2)
				if len(parts) != 2 {
					continue
				}
				prefix := parts[0]

				var entry health.ComponentEntry

				switch prefix {
				case "agents":
					// The job client reads the registration and checks its
					// record. A registration that it ignores is counted,
					// and health shows the count in place of the row.
					reg, _, err := jc.AgentRegistration(fnCtx, key)
					if errors.Is(err, jobclient.ErrRecordIgnored) {
						continue
					}
					if err != nil {
						skipped[key] = err

						continue
					}
					// The agent's scheduling state, by the same rule as agent
					// list: a drain the agent has not applied yet is Draining.
					// A drain flag that cannot be read leaves the state that
					// the agent reported, as agent list does.
					flag, err := jc.CheckDrainFlag(fnCtx, reg.MachineID)
					status := job.EffectiveState(reg.State, flag != "" && err == nil)
					entry = health.ComponentEntry{
						Type:     "agent",
						Hostname: reg.Hostname,
						Status:   string(status),
						Age:      cli.FormatAge(time.Since(reg.StartedAt)),
						Version:  reg.AgentVersion,
						Crypto:   reg.Crypto,
						NATS:     reg.NATS,
					}
					for _, c := range reg.Conditions {
						if c.Status {
							entry.Conditions = append(entry.Conditions, c.Type)
							entry.Reasons = append(entry.Reasons, c.Reason)
						}
					}
					if reg.Process != nil {
						entry.CPUPercent = reg.Process.CPUPercent
						entry.MemBytes = reg.Process.RSSBytes
					}
					entry.SubComponents = convertSubComponents(reg.SubComponents)
				case componentController, "nats":
					kvEntry, err := nc.KVGet(fnCtx, registryBucket, key)
					if err != nil {
						skipped[key] = err

						continue
					}
					var reg job.ComponentRegistration
					if err := json.Unmarshal(kvEntry.Value(), &reg); err != nil {
						skipped[key] = err

						continue
					}
					entry = health.ComponentEntry{
						Type:         reg.Type,
						Hostname:     reg.Hostname,
						Status:       string(types.AgentReady),
						Age:          cli.FormatAge(time.Since(reg.StartedAt)),
						Version:      reg.Version,
						Crypto:       reg.Crypto,
						NATS:         reg.NATS,
						Extensions:   reg.Extensions,
						BinarySHA256: reg.BinarySHA256,
					}
					for _, c := range reg.Conditions {
						if c.Status {
							entry.Conditions = append(entry.Conditions, c.Type)
							entry.Reasons = append(entry.Reasons, c.Reason)
						}
					}
					if reg.Process != nil {
						entry.CPUPercent = reg.Process.CPUPercent
						entry.MemBytes = reg.Process.RSSBytes
					}
					entry.SubComponents = convertSubComponents(reg.SubComponents)
				default:
					continue
				}

				entries = append(entries, entry)
			}

			sort.Slice(entries, func(i, j int) bool {
				if entries[i].Type != entries[j].Type {
					return entries[i].Type < entries[j].Type
				}
				return entries[i].Hostname < entries[j].Hostname
			})
			if len(skipped) > 0 {
				return entries, &health.SkippedEntriesError{Keys: skipped}
			}

			return entries, nil
		},
	}
}

// convertSubComponents converts job.SubComponentInfo map to health.SubComponentInfo map.
func convertSubComponents(
	src map[string]job.SubComponentInfo,
) map[string]health.SubComponentInfo {
	if len(src) == 0 {
		return nil
	}

	result := make(map[string]health.SubComponentInfo, len(src))
	for k, v := range src {
		result[k] = health.SubComponentInfo{
			Status:  v.Status,
			Address: v.Address,
			URL:     v.URL,
			Error:   v.Error,
		}
	}

	return result
}

// meterProviderFn is the meter provider of the instruments of the
// controller. Tests swap it.
var meterProviderFn = func(mp *sdkmetric.MeterProvider) metric.MeterProvider { return mp }

// registerJobStoreMetrics reports the size of the jobs bucket and its
// max_bytes on each scrape, so an alert can fire before it is full. A
// scrape that cannot read the bucket reports nothing.
func registerJobStoreMetrics(
	meter metric.Meter,
	nc interface {
		KVStatus(ctx context.Context, bucket string) (jetstream.KeyValueStatus, error)
	},
	jobsBucket string,
) error {
	observe := func(value func(jetstream.KeyValueStatus) int64) metric.Int64Callback {
		return func(ctx context.Context, o metric.Int64Observer) error {
			if status, err := nc.KVStatus(ctx, jobsBucket); err == nil {
				o.Observe(value(status))
			}

			return nil
		}
	}
	for _, g := range []struct {
		i     instruments.Instrument
		value func(jetstream.KeyValueStatus) int64
	}{
		{instruments.JobStoreBytes, func(s jetstream.KeyValueStatus) int64 { return int64(s.Bytes()) }},
		{instruments.JobStoreMaxBytes, kvMaxBytes},
	} {
		if _, err := meter.Int64ObservableGauge(
			g.i.Name,
			metric.WithDescription(g.i.Doc),
			metric.WithUnit(g.i.Unit),
			metric.WithInt64Callback(observe(g.value)),
		); err != nil {
			return fmt.Errorf("the instrument %s: %w", g.i.Name, err)
		}
	}

	return nil
}

// registerRolloutMetrics reports the rollout of the Cluster spec on each
// scrape, from the spec and the record of its rollout that r reads: the hosts
// in each state, the revision, the batch that runs or waits, and how long its
// pending gate has waited. A scrape that cannot read them reports nothing,
// and a spec with no plan reports no rollout. It returns the error of an
// instrument that meter does not make.
func registerRolloutMetrics(
	meter metric.Meter,
	r health.Rollout,
) error {
	hosts, herr := meter.Int64ObservableGauge(instruments.ClusterRolloutHosts.Name,
		metric.WithDescription(instruments.ClusterRolloutHosts.Doc))
	revision, verr := meter.Int64ObservableGauge(instruments.ClusterRolloutRevision.Name,
		metric.WithDescription(instruments.ClusterRolloutRevision.Doc))
	batch, berr := meter.Int64ObservableGauge(instruments.ClusterRolloutBatch.Name,
		metric.WithDescription(instruments.ClusterRolloutBatch.Doc))
	gate, gerr := meter.Float64ObservableGauge(instruments.ClusterRolloutGateWait.Name,
		metric.WithDescription(instruments.ClusterRolloutGateWait.Doc),
		metric.WithUnit(instruments.ClusterRolloutGateWait.Unit))
	if err := errors.Join(herr, verr, berr, gerr); err != nil {
		return fmt.Errorf("the instruments of the rollout: %w", err)
	}
	_, err := meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		status, ok := rolloutStatus(ctx, r)
		if !ok {
			return nil
		}
		for _, state := range clusterspec.HostState("").Values() {
			o.ObserveInt64(hosts, int64(status.StateCounts[state]), metric.WithAttributes(
				attribute.String("state", string(state))))
		}
		o.ObserveInt64(revision, int64(status.Revision))
		number, waited := status.Current(time.Now())
		o.ObserveInt64(batch, int64(number))
		o.ObserveFloat64(gate, waited.Seconds())

		return nil
	}, hosts, revision, batch, gate)

	return err
}

// rolloutStatus is the status of the rollout of the spec that r reads. It is
// false when r does not read the spec or its record, or the spec has no plan:
// a scrape reports only what it can read.
func rolloutStatus(
	ctx context.Context,
	r health.Rollout,
) (clusterspec.Status, bool) {
	spec, rev, err := r.Get(ctx)
	if err != nil {
		return clusterspec.Status{}, false
	}
	p, _, err := r.Progress(ctx)
	if err != nil || spec.Rollout == nil {
		return clusterspec.Status{}, false
	}

	return clusterspec.StatusOf(spec, rev, p, nil, nil), true
}

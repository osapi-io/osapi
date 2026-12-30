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
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/osapi-io/osapi/internal/clusterspec"
	api "github.com/osapi-io/osapi/internal/controller/endpoints/health"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Checker checks the dependencies of the controller.
type Checker interface {
	// CheckHealth runs each check and joins their errors.
	CheckHealth(ctx context.Context) error
	// CheckNATS tells whether NATS is connected.
	CheckNATS(ctx context.Context) error
	// CheckKV tells whether the jobs bucket answers.
	CheckKV(ctx context.Context) error
	// CheckStore tells whether the jobs bucket is near its max_bytes.
	CheckStore(ctx context.Context) error
}

// MetricsProvider retrieves system metrics for the status endpoint.
type MetricsProvider interface {
	GetNATSInfo(ctx context.Context) (*natsconn.Connection, error)
	GetStreamInfo(ctx context.Context) ([]StreamMetrics, error)
	GetKVInfo(ctx context.Context) ([]KVMetrics, error)
	GetObjectStoreInfo(ctx context.Context) ([]ObjectStoreMetrics, error)
	GetJobStats(ctx context.Context) (*JobMetrics, error)
	GetAgentStats(ctx context.Context) (*AgentMetrics, error)
	GetComponentRegistry(ctx context.Context) ([]ComponentEntry, error)
	GetReconcilers(ctx context.Context) ([]reconciler.Status, error)
}

// StreamMetrics holds JetStream stream statistics.
type StreamMetrics struct {
	Name      string
	Messages  uint64
	Bytes     uint64
	Consumers int
}

// KVMetrics holds KV bucket statistics.
type KVMetrics struct {
	Name  string
	Keys  int
	Bytes uint64
	// MaxBytes is the bucket's limit, or zero when it has none.
	MaxBytes int64
}

// ObjectStoreMetrics holds Object Store bucket statistics.
type ObjectStoreMetrics struct {
	Name string
	Size uint64
}

// ConsumerMetrics holds JetStream consumer statistics.
type ConsumerMetrics struct {
	Total     int
	Consumers []ConsumerDetail
}

// ConsumerDetail holds per-consumer information.
type ConsumerDetail struct {
	Name        string
	Pending     uint64
	AckPending  int
	Redelivered int
}

// JobMetrics holds job queue statistics.
type JobMetrics struct {
	Total      int
	Submitted  int
	Processing int
	Completed  int
	Failed     int
	// NotFound is the reads that found no item: an answer, not a failure.
	NotFound int
	DLQ      int
}

// AgentMetrics holds agent fleet statistics.
type AgentMetrics struct {
	Total int
	Ready int
	// Admitted is the machines whose admission record is admitted.
	Admitted int
	Agents   []AgentDetail
}

// AgentDetail holds per-agent registration info.
type AgentDetail struct {
	Hostname   string
	Labels     string
	Registered string
}

// ComponentEntry holds unified component registration details for the registry.
type ComponentEntry struct {
	Type       string
	Hostname   string
	Status     string
	Conditions []types.ConditionType
	// Reasons are the reason of each of Conditions, in its order.
	Reasons    []string
	Age        string
	CPUPercent float64
	MemBytes   int64
	// Version is the build version of the component's binary.
	Version       string
	SubComponents map[string]SubComponentInfo
	// Crypto is the crypto of the component's process.
	Crypto *cryptoreport.Report
	// NATS is the NATS server that the component's process is on.
	NATS *natsconn.Connection
	// Extensions are the extensions of the binary of a controller.
	Extensions []types.Extension
	// BinarySHA256 is the SHA-256 of the binary of a controller.
	BinarySHA256 string
}

// ClosureMetricsProvider implements MetricsProvider using function closures.
type ClosureMetricsProvider struct {
	NATSInfoFn          func(ctx context.Context) (*natsconn.Connection, error)
	StreamInfoFn        func(ctx context.Context) ([]StreamMetrics, error)
	KVInfoFn            func(ctx context.Context) ([]KVMetrics, error)
	ObjectStoreInfoFn   func(ctx context.Context) ([]ObjectStoreMetrics, error)
	JobStatsFn          func(ctx context.Context) (*JobMetrics, error)
	AgentStatsFn        func(ctx context.Context) (*AgentMetrics, error)
	ComponentRegistryFn func(ctx context.Context) ([]ComponentEntry, error)
	ReconcilersFn       func(ctx context.Context) ([]reconciler.Status, error)
}

// SkippedEntriesError is the error of a registry read that left out each entry
// that it could not read or decode. The entries that it read come with it.
// Keys maps the key of each entry that it left out to the error.
type SkippedEntriesError struct {
	Keys map[string]error
}

// Error tells how many entries the read left out.
func (e *SkippedEntriesError) Error() string {
	return fmt.Sprintf("left out %d registry entries that could not be read", len(e.Keys))
}

// SubComponentInfo holds the status, optional address and optional URL of a
// sub-component.
type SubComponentInfo struct {
	Status  string
	Address string // Empty means no network endpoint.
	URL     string // Where a person opens it; empty when not configured.
	Error   string // Why the status is error, such as the loop that failed.
}

// Health implementation of the Health APIs operations.
type Health struct {
	// Checker performs dependency health checks.
	Checker Checker
	// StartTime records when the server started.
	StartTime time.Time
	// Version is the application version string.
	Version string
	// Metrics provides system metrics (optional, can be nil).
	Metrics MetricsProvider
	// Rollout reads the rollout of the Cluster spec: the store of the spec.
	// With none, the answer has no check of the rollout.
	Rollout Rollout
	logger  *slog.Logger

	// metricsCache holds the last populateMetrics result to avoid
	// querying NATS on every poll cycle.
	metricsCache   *cachedMetrics
	metricsCacheMu sync.RWMutex
	// lastRegistry is each component of the last read of the registry, by
	// type.hostname. metricsCacheMu guards it.
	lastRegistry map[string]bool
}

// Rollout reads the Cluster spec and the record of its rollout.
type Rollout interface {
	Get(ctx context.Context) (clusterspec.Spec, uint64, error)
	Progress(ctx context.Context) (clusterspec.Progress, uint64, error)
}

// cachedMetrics holds a snapshot of metrics with a timestamp for TTL.
type cachedMetrics struct {
	resp api.StatusResponse
	// reconcilers is the check of the reconcilers.
	reconcilers api.Check
	fetchedAt   time.Time
}

// metricsCacheTTL is how long cached metrics are served before refreshing.
const metricsCacheTTL = 15 * time.Second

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

// Package heartbeat writes the registration of a component that is not an agent,
// for example the controller or the NATS server, to the registry KV bucket, and
// the events of its timeline to the state bucket.
package heartbeat

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/internal/telemetry/process"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// tracerName is the tracer of the heartbeat.
const tracerName = "osapi-heartbeat"

// heartbeatMarshalFn is the JSON marshal function (injectable for testing).
var heartbeatMarshalFn = json.Marshal

// Heartbeat writes the registration of one component. The heartbeat reconciler
// of its process calls Write at each interval.
type Heartbeat struct {
	logger          *slog.Logger
	kv              RegistryStore
	registryBucket  string
	hostname        string
	machineID       string
	version         string
	componentType   string
	processProvider process.Provider
	startedAt       time.Time
	thresholds      process.ConditionThresholds
	prevConditions  []job.Condition
	subComponents   func() map[string]job.SubComponentInfo
	loops           func() []job.Loop
	conditions      func(ctx context.Context) []job.Condition
	crypto          *cryptoreport.Report
	extensions      []types.Extension
	gohaiVersion    string
	binarySHA256    string
	limits          func() ([]job.Limit, error)
	unapplied       []string
	nearPercent     int
	prevLimits      []job.Condition
	// registered is true after the first registration that NATS took.
	registered bool
	// stateBucket gets the events of the timeline, or is "" for none.
	stateBucket string
	// health is each sub-component at the last write, or nil before it.
	health map[string]job.SubComponentInfo
}

// RegistryStore writes and removes a registration in a KV bucket, and gives
// the state of its connection, which the registration reports. A
// *natsclient.Client is one.
type RegistryStore interface {
	KVPut(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	KVDelete(ctx context.Context, bucket string, key string) error
	Connection() natsclient.Connection
}

// Options describe the component that a Heartbeat registers.
type Options struct {
	// KV writes the registration.
	KV RegistryStore
	// RegistryBucket is the KV bucket that gets the registration.
	RegistryBucket string
	// Hostname is the host that the component runs on.
	Hostname string
	// MachineID is the machine ID of that host, or "" when it does not read.
	MachineID string
	// Version is the version of the component.
	Version string
	// Component is the kind of component, for example controller or nats.
	Component string
	// Process reads the CPU and the memory of the process.
	Process process.Provider
	// Thresholds tell when the process reports a condition.
	Thresholds process.ConditionThresholds
	// SubComponents are the parts of the component that the registration
	// names, with their state at each write.
	SubComponents func() map[string]job.SubComponentInfo
	// Loops are the loops of the process, or nil for the controller, whose
	// loops have their status in the reconcile bucket.
	Loops func() []job.Loop
	// Conditions are the conditions that the component sets itself, after
	// the conditions of its process, such as AuditSinkBehind of the
	// controller. Nil sets none.
	Conditions func(ctx context.Context) []job.Condition
	// Crypto is the crypto of the component's process.
	Crypto *cryptoreport.Report
	// StateBucket is the state bucket, which gets the events of the timeline
	// of the component. Empty, the component writes no timeline.
	StateBucket string
	// Extensions are the extensions of the binary of a controller, each
	// kind, or nil for a component that runs none, such as NATS.
	Extensions []types.Extension
	// GohaiVersion is the version of gohai in the binary of a controller, or
	// "" for a component that collects no facts.
	GohaiVersion string
	// BinarySHA256 is the SHA-256 of the binary of a controller, which the
	// API looks up in the signatures of the fleet, or "" when it does not
	// read.
	BinarySHA256 string
	// Limits are the resource limits of the unit of the component, as the
	// install read them back, and the error of a file of limits that does
	// not read. Nil is none.
	Limits func() ([]job.Limit, error)
	// Unapplied are the keys of the maps of resources of the component that
	// set a directive on a host with no systemd, as limits.Unapplied gives
	// them.
	Unapplied []string
	// NearPercent is the percent of MemoryHigh or MemoryMax of the unit at
	// which the RSS of the process sets LimitsNear, or 0 for no check.
	NearPercent int
}

// deregisterTimeout is the longest wait for the delete of the registration
// at shutdown, when NATS may be gone.
const deregisterTimeout = 5 * time.Second

// New creates a heartbeat writer for a component that is not an agent.
func New(
	logger *slog.Logger,
	opts Options,
) *Heartbeat {
	return &Heartbeat{
		logger:          logger.With(slog.String("subsystem", opts.Component+".heartbeat")),
		kv:              opts.KV,
		registryBucket:  opts.RegistryBucket,
		hostname:        opts.Hostname,
		machineID:       opts.MachineID,
		version:         opts.Version,
		componentType:   opts.Component,
		processProvider: opts.Process,
		startedAt:       time.Now(),
		thresholds:      opts.Thresholds,
		subComponents:   opts.SubComponents,
		loops:           opts.Loops,
		conditions:      opts.Conditions,
		crypto:          opts.Crypto,
		stateBucket:     opts.StateBucket,
		extensions:      opts.Extensions,
		gohaiVersion:    opts.GohaiVersion,
		binarySHA256:    opts.BinarySHA256,
		limits:          opts.Limits,
		unapplied:       opts.Unapplied,
		nearPercent:     opts.NearPercent,
	}
}

// Write writes one registration. A read of the process that fails leaves its
// part out: the registration still shows that the component runs. The first
// registration that NATS takes is the event started, and a sub-component whose
// status changed since the last write is the event health_changed.
func (h *Heartbeat) Write(
	ctx context.Context,
) error {
	subs := h.subComponents()
	h.noteHealth(ctx, subs)
	reg := job.ComponentRegistration{
		Type:          h.componentType,
		Hostname:      h.hostname,
		MachineID:     h.machineID,
		RegisteredAt:  time.Now(),
		StartedAt:     h.startedAt,
		Version:       h.version,
		SubComponents: subs,
		Crypto:        h.crypto,
		NATS:          natsconn.From(h.kv.Connection()),
		Extensions:    h.extensions,
		GohaiVersion:  h.gohaiVersion,
		BinarySHA256:  h.binarySHA256,
	}
	if h.loops != nil {
		reg.Loops = h.loops()
	}

	if pm, err := h.processProvider.GetMetrics(); err == nil {
		reg.Process = &job.ProcessMetrics{
			CPUPercent: pm.CPUPercent,
			RSSBytes:   pm.RSSBytes,
			Goroutines: pm.Goroutines,
		}

		conditions := process.EvaluateProcessConditions(pm, h.thresholds, h.prevConditions)
		h.prevConditions = conditions
		reg.Conditions = conditions
	}
	if h.conditions != nil {
		reg.Conditions = append(reg.Conditions, h.conditions(ctx)...)
	}
	if h.limits != nil {
		var err error
		reg.Limits, err = h.limits()
		c := limits.Condition(reg.Limits, err, h.unapplied, h.prevLimits)
		var rss int64
		if reg.Process != nil {
			rss = reg.Process.RSSBytes
		}
		near := limits.Near(reg.Limits, rss, h.nearPercent, nil, 0, h.prevLimits)
		h.prevLimits = []job.Condition{c, near}
		reg.Conditions = append(reg.Conditions, c, near)
	}

	data, err := heartbeatMarshalFn(reg)
	if err != nil {
		return fmt.Errorf("marshal the registration of %s: %w", h.componentType, err)
	}

	key := h.registryKey()
	if _, err := h.kv.KVPut(ctx, h.registryBucket, key, data); err != nil {
		return fmt.Errorf("write the registration %s: %w", key, err)
	}
	msg := "component heartbeat refreshed"
	if !h.registered {
		h.registered = true
		msg = "registered in component registry"
		h.Event(ctx, "started", "Started version "+h.version)
	}
	h.logger.Info(
		msg,
		slog.String("hostname", h.hostname),
		slog.String("type", h.componentType),
		slog.String("key", key),
	)

	return nil
}

// Deregister deletes the registration when the process stops, after its
// heartbeat reconciler stopped. The delete has a deadline of its own: a NATS
// that is gone does not hold the shutdown.
func (h *Heartbeat) Deregister(
	ctx context.Context,
) {
	ctx, cancel := context.WithTimeout(ctx, deregisterTimeout)
	defer cancel()

	h.Event(ctx, "stopped", "Stopped")
	key := h.registryKey()
	if err := h.kv.KVDelete(ctx, h.registryBucket, key); err != nil {
		h.logger.Warn(
			"failed to deregister component",
			slog.String("hostname", h.hostname),
			slog.String("type", h.componentType),
			slog.String("key", key),
			slog.String("error", err.Error()),
		)
		return
	}

	h.logger.Info(
		"component deregistered",
		slog.String("hostname", h.hostname),
		slog.String("type", h.componentType),
		slog.String("key", key),
	)
}

// Event writes an event of the timeline of the component to the state bucket,
// in a component.event span, as an agent writes its own. The span is a root
// when ctx has none: a lease, a timer or a stop starts no trace. With no state
// bucket it writes nothing. A write that fails is logged: the component runs
// on, and the event is lost.
func (h *Heartbeat) Event(
	ctx context.Context,
	event string,
	message string,
) {
	if h.stateBucket == "" {
		return
	}
	ctx, span := otel.Tracer(tracerName).Start(ctx, "component.event",
		trace.WithAttributes(
			attribute.String("osapi.component.type", h.componentType),
			attribute.String("osapi.component.event", event),
		),
	)
	defer span.End()
	now := time.Now()
	data, _ := json.Marshal(job.ComponentEvent{
		Timestamp: now, Component: h.componentType, Hostname: h.hostname,
		Event: event, Message: message,
	})
	_, err := h.kv.KVPut(ctx, h.stateBucket,
		job.ComponentEventKey(h.componentType, h.hostname, event, now), data)
	if err = opspan.Status(span, err); err != nil {
		h.logger.Warn("failed to write an event of the timeline",
			slog.String("event", event), slog.String("error", err.Error()))
	}
}

// noteHealth writes the event health_changed for each sub-component of subs
// whose status is not the one of the last write, with the old and the new
// status and the error. The first write is the start, and has no change.
func (h *Heartbeat) noteHealth(
	ctx context.Context,
	subs map[string]job.SubComponentInfo,
) {
	if h.health != nil {
		for _, name := range slices.Sorted(maps.Keys(subs)) {
			was, now := h.health[name], subs[name]
			if was.Status == now.Status {
				continue
			}
			msg := name + ": " + cmp.Or(was.Status, "none") + " → " + now.Status
			if now.Error != "" {
				msg += ": " + now.Error
			}
			h.Event(ctx, "health_changed", msg)
		}
	}
	h.health = maps.Clone(subs)
	if h.health == nil {
		h.health = map[string]job.SubComponentInfo{}
	}
}

// registryKey returns the KV key for this component's registration entry.
func (h *Heartbeat) registryKey() string {
	return h.componentType + "." + job.SanitizeHostname(h.hostname)
}

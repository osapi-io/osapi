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
// for example the controller or the NATS server, to the registry KV bucket.
package heartbeat

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/telemetry/process"
)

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
	crypto          *cryptoreport.Report
	// registered is true after the first registration that NATS took.
	registered bool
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
	// Crypto is the crypto of the component's process.
	Crypto *cryptoreport.Report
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
		crypto:          opts.Crypto,
	}
}

// Write writes one registration. A read of the process that fails leaves its
// part out: the registration still shows that the component runs.
func (h *Heartbeat) Write(
	ctx context.Context,
) error {
	reg := job.ComponentRegistration{
		Type:          h.componentType,
		Hostname:      h.hostname,
		MachineID:     h.machineID,
		RegisteredAt:  time.Now(),
		StartedAt:     h.startedAt,
		Version:       h.version,
		SubComponents: h.subComponents(),
		Crypto:        h.crypto,
		NATS:          natsconn.From(h.kv.Connection()),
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

// registryKey returns the KV key for this component's registration entry.
func (h *Heartbeat) registryKey() string {
	return h.componentType + "." + job.SanitizeHostname(h.hostname)
}

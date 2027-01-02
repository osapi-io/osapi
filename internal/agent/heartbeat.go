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
	"log/slog"
	"runtime"
	"slices"
	"time"

	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/provider/node/disk"
	"github.com/osapi-io/osapi/internal/provider/node/load"
	"github.com/osapi-io/osapi/internal/provider/node/memory"
	"github.com/osapi-io/osapi/internal/telemetry/process"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// seenInterval is how often the heartbeat records when the agent last
// reported, for admission: often enough to say when an offline agent was
// last seen, and a sixth of the writes of the heartbeat itself.
var seenInterval = time.Minute

// getAgentHostnameFn is a package-level variable for testing hostname re-reads.
var getAgentHostnameFn = job.GetAgentHostname

// marshalJSON is a package-level variable for testing the marshal error path.
var marshalJSON = json.Marshal

// unmarshalJSON is a package-level variable for testing the unmarshal error path.
var unmarshalJSON = json.Unmarshal

// heartbeat is one run of agent-heartbeat: it writes the registration of the
// agent, then the time that the agent last reported. It does no other work, so
// a slow read of NATS in a different loop does not hold the registration.
func (a *Agent) heartbeat(
	ctx context.Context,
) error {
	a.refreshHostname()
	a.refreshPrograms()
	first := a.lastHeartbeatTime.Load() == nil
	if err := a.writeRegistration(ctx); err != nil {
		return err
	}
	msg := "heartbeat refreshed"
	if first {
		msg = "registered in agent registry"
	}
	a.heartbeatLogger.Info(
		msg,
		slog.String("machine_id", a.machineID),
		slog.String("hostname", a.currentHostname()),
		slog.String("key", registryKey(a.machineID)),
	)

	return a.writeSeen(ctx)
}

// currentHostname is the host's name as the agent last read it, or "" before
// Start reads it.
func (a *Agent) currentHostname() string {
	if h := a.hostname.Load(); h != nil {
		return *h
	}

	return ""
}

// setHostname keeps hostname as the host's name.
func (a *Agent) setHostname(
	hostname string,
) {
	a.hostname.Store(&hostname)
}

// refreshHostname reads the host's hostname, and logs and keeps it when it
// changed. Consumers use the machine ID, which does not change, so nothing
// resubscribes: only the registry and the logs take the new name. A failed
// read keeps the last one, so a host does not answer as "unknown" for a
// moment.
func (a *Agent) refreshHostname() {
	hostname := a.currentHostname()
	newHostname, err := getAgentHostnameFn(a.appConfig.Agent.Hostname)
	if err != nil {
		a.heartbeatLogger.Warn(
			"failed to read the hostname, keeping the last one",
			slog.String("hostname", hostname),
			slog.String("error", err.Error()),
		)

		return
	}
	if newHostname != hostname {
		a.heartbeatLogger.Info(
			"hostname changed",
			slog.String("old_hostname", hostname),
			slog.String("new_hostname", newHostname),
		)
		a.setHostname(newHostname)
	}
}

// writeRegistration writes the registration of the agent to the registry. A
// read of the host that fails leaves its part out: the registration still
// shows that the agent runs.
func (a *Agent) writeRegistration(
	ctx context.Context,
) error {
	cfg, version := a.settings()
	certs := a.certificates(cfg)
	report := cryptoreport.Agent(cfg, certs)
	lims, limitsErr := a.readLimits()
	reg := job.AgentRegistration{
		MachineID:       a.machineID,
		Hostname:        a.currentHostname(),
		Labels:          cfg.Agent.Labels,
		RegisteredAt:    time.Now(),
		StartedAt:       a.startedAt,
		State:           a.State(),
		SubComponents:   a.subComponents,
		Fingerprint:     a.pkiFingerprint(),
		AgentVersion:    a.version,
		BinarySHA256:    a.binarySum,
		GohaiVersion:    gohai.Version(),
		Extensions:      extensions.List(),
		ConfigVersion:   version,
		MissingPrograms: a.missingPrograms,
		Certificates:    certs,
		Crypto:          &report,
		NATS:            natsconn.From(a.natsClient.Connection()),
		Limits:          lims,
		Cgroup:          a.cachedCgroup.Load(),
	}
	reg.ControllerKey, reg.ControllerKeyNext = a.controllerKeys()
	if next := a.natsCertNext.Load(); next != nil {
		reg.NATSCertNext = *next
	}
	if a.loops != nil {
		reg.Loops = a.loops.Loops()
	}
	if a.appFs != nil {
		if l, err := migration.ReadLedger(a.appFs, migration.LedgerFile); err == nil {
			reg.Migrations = l.Rows
		}
	}
	a.runningMu.Lock()
	running := len(a.running)
	a.runningMu.Unlock()
	reg.RunningJobs = &running
	reg.Trace = job.TraceParent(ctx)
	// A store that the agent cannot read leaves the count absent, not 0.
	if a.pending != nil {
		if changes, err := a.pending.List(); err == nil {
			n := len(changes)
			reg.PendingChanges = &n
		}
	}

	if info, err := a.hostProvider.GetOSInfo(ctx); err == nil {
		info.Family = detectFn()
		reg.OSInfo = info
	}

	if uptime, err := a.hostProvider.GetUptime(ctx); err == nil {
		reg.Uptime = uptime
	}

	var loadAvg *load.Result
	if avg, err := a.loadProvider.GetAverageStats(ctx); err == nil {
		loadAvg = avg
		reg.LoadAverages = avg
	}

	var memStats *memory.Result
	if stats, err := a.memoryProvider.GetStats(ctx); err == nil {
		memStats = stats
		reg.MemoryStats = stats
	}

	var diskStats []disk.Result
	if stats, err := a.diskProvider.GetLocalUsageStats(ctx); err == nil {
		diskStats = stats
	}

	var processConditions []job.Condition
	if a.processProvider != nil {
		if pm, err := a.processProvider.GetMetrics(); err == nil {
			reg.Process = &job.ProcessMetrics{
				CPUPercent: pm.CPUPercent,
				RSSBytes:   pm.RSSBytes,
				Goroutines: pm.Goroutines,
			}

			processConditions = process.EvaluateProcessConditions(
				pm,
				process.ConditionThresholds{
					MemoryPressureBytes: cfg.Agent.ProcessConditions.MemoryPressureBytes,
					HighCPUPercent:      cfg.Agent.ProcessConditions.HighCPUPercent,
				},
				a.prevProcessConditions,
			)
			a.prevProcessConditions = processConditions
		}
	}

	conditions := []job.Condition{
		evaluateMemoryPressure(
			memStats,
			cfg.Agent.Conditions.MemoryPressureThreshold,
			a.prevConditions,
		),
		evaluateHighLoad(
			loadAvg,
			int(a.cpuCount.Load()),
			cfg.Agent.Conditions.HighLoadMultiplier,
			a.prevConditions,
		),
		evaluateDiskPressure(
			diskStats,
			cfg.Agent.Conditions.DiskPressureThreshold,
			a.prevConditions,
		),
		a.drainCondition(),
		a.consumersCondition(),
		a.factsCondition(),
		limits.Condition(reg.Limits, limitsErr, limits.Unapplied(runtime.GOOS, map[string]int{
			"agent.resources.systemd":        len(cfg.Agent.Resources.Systemd),
			"agent.broker.resources.systemd": len(cfg.Agent.Broker.Resources.Systemd),
		}), a.prevConditions),
		a.nearCondition(cfg, reg),
	}
	a.prevConditions = conditions
	reg.Conditions = append(slices.Clip(conditions), processConditions...)
	// A change of the OS, the labels or a condition is an event of the
	// agent's timeline.
	a.noteRegistration(ctx, reg)

	// Sign the routing fields and the loops. Without this the controller cannot tell this
	// registration from one written by anything else that can reach the
	// bucket, which is what lets a hostname be claimed by a machine that
	// never enrolled under it. Unsigned when PKI is disabled, which leaves
	// behaviour as it was.
	if a.pkiManager != nil {
		reg.Signature = a.pkiManager.Sign(job.RegistrationSigningBytes(&reg))
	}

	data, err := marshalJSON(reg)
	if err != nil {
		return fmt.Errorf("marshal the registration of the agent: %w", err)
	}

	key := registryKey(a.machineID)
	if _, err := a.natsClient.KVPut(ctx, a.registryBucket, key, data); err != nil {
		return fmt.Errorf("write the registration %s: %w", key, err)
	}
	now := time.Now()
	a.lastHeartbeatTime.Store(&now)

	return nil
}

// deregisterTimeout is the longest that the delete of the agent's
// registration takes when the agent stops.
const deregisterTimeout = 5 * time.Second

// deregister deletes the agent's registration key on clean shutdown, after its
// loops stopped, so that no late heartbeat writes it again. The deadline of the
// delete keeps a NATS that is gone from holding Stop to the whole shutdown
// timeout.
func (a *Agent) deregister(
	ctx context.Context,
) {
	ctx, cancel := context.WithTimeout(ctx, deregisterTimeout)
	defer cancel()
	key := registryKey(a.machineID)
	if err := a.natsClient.KVDelete(ctx, a.registryBucket, key); err != nil {
		a.heartbeatLogger.Warn(
			"failed to deregister agent",
			slog.String("machine_id", a.machineID),
			slog.String("key", key),
			slog.String("error", err.Error()),
		)
		return
	}

	a.heartbeatLogger.Info(
		"agent deregistered",
		slog.String("machine_id", a.machineID),
		slog.String("key", key),
	)
}

// pkiFingerprint returns the agent's PKI public key fingerprint,
// or empty string when PKI is disabled.
func (a *Agent) pkiFingerprint() string {
	if a.pkiManager != nil {
		return a.pkiManager.Fingerprint()
	}

	return ""
}

// registryKey returns the KV key for an agent's registration entry.
// Uses machineID as the key component for stable identity across hostname changes.
func registryKey(
	machineID string,
) string {
	// The agent role of NATS names the key with the machine ID as it is.
	return "agents." + machineID
}

// writeSeen records when the agent last reported, at most once each
// seenInterval. A write that fails is tried again at the next heartbeat. It
// comes after the registration, which keeps the agent in the fleet.
func (a *Agent) writeSeen(
	ctx context.Context,
) error {
	if time.Since(a.seenWrittenAt) < seenInterval {
		return nil
	}
	if err := a.jobClient.WriteAgentSeen(ctx, a.machineID); err != nil {
		return fmt.Errorf("write when the agent last reported: %w", err)
	}
	a.seenWrittenAt = time.Now()

	return nil
}

// readLimits are the limits of the unit of the agent and of
// osapi-work.slice, as the install read them back, and the error of their
// file, or none for an agent with no file system.
func (a *Agent) readLimits() ([]job.Limit, error) {
	if a.appFs == nil {
		return nil, nil
	}

	return limits.Read(a.appFs, initsys.AgentLimits)
}

// nearCondition is LimitsNear of the agent: the RSS of its process of reg
// against the caps of its unit, and the pressure of the host from its last
// cgroup facts, with the thresholds of cfg.
func (a *Agent) nearCondition(
	cfg config.Config,
	reg job.AgentRegistration,
) job.Condition {
	var rss int64
	if reg.Process != nil {
		rss = reg.Process.RSSBytes
	}
	var pressure *cgroup.Pressure
	if reg.Cgroup != nil {
		pressure = reg.Cgroup.Pressure
	}

	return limits.Near(reg.Limits, rss, cfg.Agent.Resources.NearPercent, pressure,
		cfg.Agent.Conditions.PressureThreshold, a.prevConditions)
}

// certificates are the certificates that the agent of cfg serves, as its
// registration reports them, or none for an agent with no file system.
func (a *Agent) certificates(
	cfg config.Config,
) []pki.Cert {
	if a.appFs == nil {
		return nil
	}

	return pki.ReadCerts(a.appFs, config.CertSourcesOf(cfg, "agent"), time.Now())
}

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

// Package instruments is each metric that osapi records: its name, kind,
// unit, labels, the component that records it, and its doc. The code that
// makes an instrument takes its name and doc from here, and the docs site's
// metrics reference is written from All. Thus the two cannot differ.
package instruments

import (
	"fmt"
	"strings"
)

// Namespace is what the Prometheus exporter puts before each name, with an
// underscore. A Name does not have it.
const Namespace = "osapi"

// The kinds of an instrument, as Prometheus shows them.
const (
	KindCounter   = "counter"
	KindGauge     = "gauge"
	KindHistogram = "histogram"
)

// Instrument is one metric.
type Instrument struct {
	// Name is the instrument's name, without the namespace, such as
	// jobs_created_total.
	Name string
	// Kind is counter, gauge or histogram.
	Kind string
	// Unit is the unit, such as s, or "".
	Unit string
	// Labels are the labels of each value, as Prometheus names them.
	Labels []string
	// Component is what records it: controller, agent, or all.
	Component string
	// Doc says what it counts or measures.
	Doc string
}

// Exported is the name that Prometheus shows: the namespace, then Name.
func (i Instrument) Exported() string {
	return Namespace + "_" + i.Name
}

// The components that an instrument belongs to.
const (
	componentAgent      = "agent"
	componentController = "controller"
	componentAll        = "all"
)

// labelSlice is the label of a systemd slice, such as osapi.slice.
const labelSlice = "slice"

// labelKind is the label of the kind of what an instrument counts.
const labelKind = "kind"

// The labels of an audit sink: its name and its type.
const (
	labelAuditSink     = "osapi_audit_sink"
	labelAuditSinkType = "osapi_audit_sink_type"
	labelAuditResult   = "osapi_audit_result"
)

// The labels of a call of a behavior.
const (
	labelBehaviorName   = "osapi_behavior_name"
	labelBehaviorMethod = "osapi_behavior_method"
	labelBehaviorVerb   = "osapi_behavior_verb"
)

// The instruments, in the order the reference lists them.
var (
	ComponentUp = Instrument{
		Name: "component_up", Kind: KindGauge, Component: componentAll,
		Doc: "Whether the component is ready (1) or not (0).",
	}
	SubsystemUp = Instrument{
		Name: "subsystem_up", Kind: KindGauge, Component: componentAll,
		Labels: []string{"subsystem"},
		Doc:    "Whether the config turns a subsystem on (1) or off (0).",
	}
	HeartbeatAge = Instrument{
		Name: "heartbeat_age_seconds", Kind: KindGauge, Unit: "s", Component: componentAgent,
		Doc: "Seconds since last successful heartbeat write.",
	}
	ResourceLimit = Instrument{
		Name: "resource_limit", Kind: KindGauge, Component: componentAll,
		Labels: []string{"unit", "directive"},
		Doc: "Each resource limit of a unit of osapi as the install read it back after the " +
			"restart: bytes, a weight, a count, or seconds for a time; +Inf is infinity.",
	}
	SliceMemory = Instrument{
		Name: "slice_memory_bytes", Kind: KindGauge, Unit: "By", Component: componentAgent,
		Labels: []string{labelSlice, labelKind},
		Doc: "The memory of each systemd slice under the root of the cgroups: kind current " +
			"now, and peak since the slice started.",
	}
	SliceTasks = Instrument{
		Name: "slice_tasks", Kind: KindGauge, Component: componentAgent,
		Labels: []string{labelSlice},
		Doc:    "The tasks of each systemd slice under the root of the cgroups now.",
	}
	SliceCPU = Instrument{
		Name:      "slice_cpu_seconds",
		Kind:      KindGauge,
		Unit:      "s",
		Component: componentAgent,
		Labels:    []string{"slice"},
		Doc:       "The CPU time of each systemd slice under the root of the cgroups since it started.",
	}
	SliceIO = Instrument{
		Name: "slice_io_bytes", Kind: KindGauge, Unit: "By", Component: componentAgent,
		Labels: []string{labelSlice, "direction"},
		Doc: "The bytes that each systemd slice under the root of the cgroups read or wrote, " +
			"on all disks.",
	}
	HostPressure = Instrument{
		Name: "host_pressure_ratio", Kind: KindGauge, Unit: "1", Component: componentAgent,
		Labels: []string{"resource", labelKind, "window"},
		Doc: "The pressure stall information (PSI) of the host: the part of the window in " +
			"which a task (some) or each task (full) stalled on the resource.",
	}
	JobStoreBytes = Instrument{
		Name: "job_store_bytes", Kind: KindGauge, Unit: "By", Component: componentController,
		Doc: "Bytes that the jobs bucket holds.",
	}
	JobStoreMaxBytes = Instrument{
		Name:      "job_store_max_bytes",
		Kind:      KindGauge,
		Unit:      "By",
		Component: componentController,
		Doc:       "The max_bytes of the jobs bucket: at this size the controller removes the oldest finished jobs.",
	}
	AuditWrites = Instrument{
		Name: "audit_writes_total", Kind: KindCounter, Component: componentController,
		Labels: []string{labelAuditResult},
		Doc:    "Writes of an entry to the audit log, by result: stored or failed.",
	}
	AuditWrite = Instrument{
		Name: "audit_write_seconds", Kind: KindHistogram, Unit: "s", Component: componentController,
		Doc: "The time of each write of an entry to the audit log, in seconds.",
	}
	AuditDropped = Instrument{
		Name:      "audit_dropped_total",
		Kind:      KindCounter,
		Component: componentController,
		Doc:       "Entries of requests that changed nothing, which a full queue of the audit log dropped.",
	}
	AuditRefused = Instrument{
		Name:      "audit_refused_total",
		Kind:      KindCounter,
		Component: componentController,
		Doc:       "Requests that change something, which the controller refused with 503 while an entry waited for the audit log.",
	}
	AuditWaiting = Instrument{
		Name: "audit_waiting", Kind: KindGauge, Component: componentController,
		Doc: "Entries of requests that changed something, which wait for the audit log.",
	}
	AuditSinkBacklog = Instrument{
		Name: "audit_sink_backlog", Kind: KindGauge, Component: componentController,
		Labels: []string{labelAuditSink, labelAuditSinkType},
		Doc:    "Audit entries that a sink did not get yet, by sink.",
	}
	AuditSinkFailures = Instrument{
		Name:      "audit_sink_failures_total",
		Kind:      KindCounter,
		Component: componentController,
		Labels:    []string{labelAuditSink, labelAuditSinkType},
		Doc:       "Deliveries to a sink that failed, by sink. The controller tries the batch again after a wait.",
	}
	AuditSinkEntries = Instrument{
		Name: "audit_sink_entries_total", Kind: KindCounter, Component: componentController,
		Labels: []string{labelAuditSink, labelAuditSinkType},
		Doc:    "Audit entries that a sink took, by sink.",
	}
	AuditSinkBytes = Instrument{
		Name:      "audit_sink_bytes_total",
		Kind:      KindCounter,
		Unit:      "By",
		Component: componentController,
		Labels:    []string{labelAuditSink, labelAuditSinkType},
		Doc:       "Bytes of the audit entries that a sink took, as JSON, by sink. The count is the same for each type of sink.",
	}
	AuditSinkBatches = Instrument{
		Name: "audit_sink_batches_total", Kind: KindCounter, Component: componentController,
		Labels: []string{labelAuditSink, labelAuditSinkType},
		Doc:    "Batches of audit entries that a sink took, by sink.",
	}
	AuditSinkRetries = Instrument{
		Name: "audit_sink_retries_total", Kind: KindCounter, Component: componentController,
		Labels: []string{labelAuditSink, labelAuditSinkType},
		Doc:    "Tries of a batch after its first try, by sink.",
	}
	AuditSinkDelivery = Instrument{
		Name:      "audit_sink_delivery_seconds",
		Kind:      KindHistogram,
		Unit:      "s",
		Component: componentController,
		Labels:    []string{labelAuditSink, labelAuditSinkType},
		Doc:       "The time of each try of a delivery to a sink, in seconds, by sink.",
	}
	AuditSinkLastDelivery = Instrument{
		Name:      "audit_sink_last_delivery_timestamp_seconds",
		Kind:      KindGauge,
		Unit:      "s",
		Component: componentController,
		Labels:    []string{labelAuditSink, labelAuditSinkType},
		Doc:       "The time of the last delivery that a sink took, in Unix seconds, by sink. Absent before its first.",
	}
	ClusterRolloutHosts = Instrument{
		Name: "cluster_rollout_hosts", Kind: KindGauge, Component: componentController,
		Labels: []string{"state"},
		Doc: "The hosts of the rollout of the Cluster spec, by state: waiting, running, done, " +
			"failed or held.",
	}
	ClusterRolloutRevision = Instrument{
		Name:      "cluster_rollout_revision",
		Kind:      KindGauge,
		Component: componentController,
		Doc:       "The revision of the Cluster spec whose rollout the record has. Absent with no rollout.",
	}
	ClusterRolloutBatch = Instrument{
		Name: "cluster_rollout_batch", Kind: KindGauge, Component: componentController,
		Doc: "The number of the batch of the rollout that runs or waits, from 1: the first that " +
			"is not done, or the last when each is done. Absent with no rollout.",
	}
	ClusterRolloutGateWait = Instrument{
		Name:      "cluster_rollout_gate_wait_seconds",
		Kind:      KindGauge,
		Unit:      "s",
		Component: componentController,
		Doc:       "How long the gate of the rollout that is pending has waited for an admin, in seconds. 0 when no gate waits.",
	}
	ClusterUpgrades = Instrument{
		Name:      "cluster_upgrades_total",
		Kind:      KindCounter,
		Component: componentController,
		Labels:    []string{"result", "from", "to", "reason"},
		Doc: "Upgrades of the binary of a host by the Cluster reconciler, by result: done, failed or " +
			"held. from and to are the versions of osapi; from is unknown for a held host. reason is " +
			"where a failed upgrade stopped: quiet, install, restart, uncordon, ready or version, " +
			"and agent for a held host.",
	}
	ClusterUpgradeHost = Instrument{
		Name:      "cluster_upgrade_host_seconds",
		Kind:      KindHistogram,
		Unit:      "s",
		Component: componentController,
		Labels:    []string{"result"},
		Doc: "The time of the upgrade of one host, in seconds: from the cordon, or the install update " +
			"with no cordon, to the new agent Ready, by result: done or failed.",
	}
	ClusterRolloutBatchTime = Instrument{
		Name:      "cluster_rollout_batch_seconds",
		Kind:      KindHistogram,
		Unit:      "s",
		Component: componentController,
		Doc:       "The time of a batch of the rollout, in seconds: from its start to the end of its last host.",
	}
	JobsCreated = Instrument{
		Name: "jobs_created_total", Kind: KindCounter, Component: componentController,
		Doc: "Total jobs submitted via API.",
	}
	JobsCut = Instrument{
		Name: "jobs_cut_total", Kind: KindCounter, Component: componentController,
		Labels: []string{"operation"},
		Doc: "Jobs that an agent cut at its stop, by operation: the job still ran at the end of " +
			"agent.shutdown_timeout. The controller counts each one when it writes its audit entry job.cut.",
	}
	RecordsIgnored = Instrument{
		Name: "records_ignored_total", Kind: KindCounter, Component: componentController,
		Labels: []string{labelKind, "reason"},
		Doc: "Records of the agents that the controller did not take, by kind and reason: a " +
			"registration, facts, a time last seen or an event of a timeline with no signature, " +
			"a bad signature, the wrong place, a replay, too old, of a machine that is not " +
			"admitted, or that the key store could not check. Each different record counts one time.",
	}
	JobsProcessed = Instrument{
		Name: "jobs_processed_total", Kind: KindCounter, Component: componentAgent,
		Labels: []string{"status"},
		Doc: "Total jobs processed, by the status of the response: completed, failed, " +
			"skipped, not_found or pending.",
	}
	JobsRedelivered = Instrument{
		Name: "jobs_redelivered_total", Kind: KindCounter, Component: componentAgent,
		Doc: "Job messages that NATS gave the agent again: a job that an earlier agent took and " +
			"did not ack, such as one that a stop cut. A job that has its answer does not run again.",
	}
	JobsActive = Instrument{
		Name: "jobs_active", Kind: KindGauge, Component: componentAgent,
		Doc: "Currently executing jobs.",
	}
	JobDuration = Instrument{
		Name: "job_duration_seconds", Kind: KindHistogram, Unit: "s", Component: componentAgent,
		Doc: "Job execution duration in seconds.",
	}
	BehaviorCalls = Instrument{
		Name: "behavior_calls_total", Kind: KindCounter, Component: componentAgent,
		Labels: []string{
			labelBehaviorName, labelBehaviorMethod, labelBehaviorVerb,
			"osapi_behavior_outcome",
		},
		Doc: "Behavior method calls, by behavior, method and outcome: ok, error, or " +
			"not_found for a read that finds no item.",
	}
	BehaviorDuration = Instrument{
		Name:      "behavior_duration_seconds",
		Kind:      KindHistogram,
		Unit:      "s",
		Component: componentAgent,
		Labels:    []string{labelBehaviorName, labelBehaviorMethod, labelBehaviorVerb},
		Doc:       "Behavior method duration in seconds.",
	}
	BehaviorChanges = Instrument{
		Name: "behavior_changes_total", Kind: KindCounter, Component: componentAgent,
		Labels: []string{labelBehaviorName, labelBehaviorMethod, labelBehaviorVerb},
		Doc:    "Behavior writes that changed the host.",
	}
)

// All are the instruments that osapi records.
func All() []Instrument {
	return []Instrument{
		ComponentUp,
		SubsystemUp,
		HeartbeatAge,
		ResourceLimit,
		SliceMemory,
		SliceTasks,
		SliceCPU,
		SliceIO,
		HostPressure,
		JobStoreBytes,
		JobStoreMaxBytes,
		AuditWrites,
		AuditWrite,
		AuditDropped,
		AuditRefused,
		AuditWaiting,
		AuditSinkBacklog,
		AuditSinkFailures,
		AuditSinkEntries,
		AuditSinkBytes,
		AuditSinkBatches,
		AuditSinkRetries,
		AuditSinkDelivery,
		AuditSinkLastDelivery,
		ClusterRolloutHosts,
		ClusterRolloutRevision,
		ClusterRolloutBatch,
		ClusterRolloutGateWait,
		ClusterUpgrades,
		ClusterUpgradeHost,
		ClusterRolloutBatchTime,
		JobsCreated,
		JobsCut,
		RecordsIgnored,
		JobsProcessed,
		JobsRedelivered,
		JobsActive,
		JobDuration,
		BehaviorCalls,
		BehaviorDuration,
		BehaviorChanges,
	}
}

// Table is each instrument as a row of a markdown table, for the metrics
// reference of the docs site: the name that Prometheus shows, the kind, the
// labels, the component and the doc.
func Table() string {
	var sb strings.Builder
	sb.WriteString("| Metric | Type | Labels | Component | Description |\n")
	sb.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, i := range All() {
		fmt.Fprintf(&sb, "| `%s` | %s | %s | %s | %s |\n",
			i.Exported(), i.Kind, strings.Join(i.Labels, ", "), i.Component, i.Doc)
	}

	return strings.TrimSuffix(sb.String(), "\n")
}

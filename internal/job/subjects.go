// Copyright (c) 2025 John Dewey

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

// Package job provides NATS subject hierarchy for distributed job routing.
//
// Subject Format: [namespace.]jobs.{type}.{routing_type}.{value...}
//
// Routing Patterns:
//   - Direct: jobs.query.host.<machineID> (specific host by machine ID)
//   - Any: jobs.query._any (one agent, the first that can run it)
//   - Broadcast: jobs.modify._all (all agents receive)
//   - Label: jobs.query.label.group.web (broadcast to label group)
//   - Hierarchical: jobs.query.label.group.web.dev.us-east (prefix matching)
//
// Agents subscribe to:
//   - Their machine ID: jobs.*.host.<machineID> (permanent, never changes)
//   - Work for one agent: jobs.*._any (one consumer that each agent shares)
//   - Broadcast messages: jobs.*._all
//   - Label prefixes: jobs.*.label.group.web, jobs.*.label.group.web.dev, etc.
//
// The controller resolves hostname targets to machine IDs before building
// subjects. This ensures direct routing uses the permanent machine ID,
// not the mutable hostname.
//
// When a namespace is configured via Init(), all subjects are prefixed:
//
//	Init("osapi") -> osapi.jobs.query._any, osapi.jobs.*.host.<machineID>, etc.
package job

import (
	"fmt"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The kinds of routing of a subject: to a host, or to a label.
const (
	routeHost  = "host"
	routeLabel = "label"
)

var (
	// JobsQueryPrefix is the subject hierarchy prefix for query operations.
	JobsQueryPrefix = "jobs.query"
	// JobsModifyPrefix is the subject hierarchy prefix for modify operations.
	JobsModifyPrefix = "jobs.modify"
	// jobsBase is the base subject token (e.g., "jobs" or "osapi.jobs").
	jobsBase = "jobs"
)

// Init configures the subject namespace. An empty namespace keeps the default
// "jobs.*" hierarchy. A non-empty namespace prepends it:
//
//	Init("")      -> jobs.query, jobs.modify
//	Init("osapi") -> osapi.jobs.query, osapi.jobs.modify
func Init(
	namespace string,
) {
	if namespace == "" {
		jobsBase = "jobs"
	} else {
		jobsBase = namespace + ".jobs"
	}
	JobsQueryPrefix = jobsBase + ".query"
	JobsModifyPrefix = jobsBase + ".modify"
}

const (
	// AllHosts is a wildcard for targeting all hosts.
	AllHosts = "*"
	// AnyHost is one host: the first agent that can run the job.
	AnyHost = types.TargetAny
	// LocalHost targets the API server's host.
	LocalHost = "_local"
	// BroadcastHost broadcasts to all hosts (no queue group).
	BroadcastHost = types.TargetAll
)

// Subject categories for different operations
const (
	SubjectCategoryNode    = "node"
	SubjectCategoryNetwork = "network"
	SubjectCategoryDocker  = "docker"
)

// Node operation types
const (
	NodeOperationHostname = "hostname"
	NodeOperationStatus   = "status"
)

// Network operation types
const (
	NetworkOperationDNS  = "dns"
	NetworkOperationPing = "ping"
)

// ParseSubject extracts the prefix and routing target from a job subject.
// Supported formats (with optional namespace prefix):
//   - [ns.]jobs.{type}._any
//   - [ns.]jobs.{type}._all
//   - [ns.]jobs.{type}.host.{hostname}
//   - [ns.]jobs.{type}.label.{key}.{value...}
func ParseSubject(
	subject string,
) (prefix, hostname string, err error) {
	parts := strings.Split(subject, ".")

	// Find the "jobs" token that a job type follows, to determine the
	// namespace offset. A namespace can hold a "jobs" token of its own, such
	// as team.jobs, so the first "jobs" is not always the one.
	jobsIdx := -1
	for i, p := range parts {
		if p == "jobs" && i+1 < len(parts) &&
			(parts[i+1] == string(types.JobTypeQuery) || parts[i+1] == string(types.JobTypeModify)) {
			jobsIdx = i
			break
		}
	}
	if jobsIdx < 0 || jobsIdx+2 >= len(parts) {
		return "", "", fmt.Errorf("invalid subject format: %s", subject)
	}

	// prefix = everything up to and including the type token (e.g., "osapi.jobs.query")
	prefix = strings.Join(parts[:jobsIdx+2], ".")

	// remaining parts after the prefix
	remaining := parts[jobsIdx+2:]

	switch {
	case len(remaining) == 1 && (remaining[0] == AnyHost || remaining[0] == BroadcastHost):
		// [ns.]jobs.{type}._any or _all
		hostname = remaining[0]
	case len(remaining) == 2 && remaining[0] == routeHost:
		// [ns.]jobs.{type}.host.{hostname}
		hostname = remaining[1]
	case len(remaining) >= 3 && remaining[0] == routeLabel:
		// [ns.]jobs.{type}.label.{key}.{value...}
		key := remaining[1]
		value := strings.Join(remaining[2:], ".")
		hostname = fmt.Sprintf("%s:%s", key, value)
	default:
		return "", "", fmt.Errorf("invalid subject format: %s", subject)
	}

	return prefix, hostname, nil
}

// SanitizeHostname converts a hostname to a valid NATS consumer/routing name.
// NATS consumer names and routing must be alphanumeric with underscores only.
func SanitizeHostname(
	hostname string,
) string {
	// Replace any non-alphanumeric characters (except underscores) with underscores
	return unsafeNameChars.ReplaceAllString(hostname, "_")
}

// unsafeNameChars are the characters that a NATS consumer or routing name
// cannot hold, compiled once: SanitizeHostname runs for each job.
var unsafeNameChars = pattern.New(`[^a-zA-Z0-9_]`)

// MachineKey is the form of a machine ID in a key or a subject, <M>: lower
// case, then each character that is not a letter, a digit or `_` as `_`.
// The agent reports its machine ID in this form, so the admitted record, the
// signed machine ID and the part of each key are the same string.
func MachineKey(
	machineID string,
) string {
	return SanitizeHostname(strings.ToLower(machineID))
}

// ParseTarget parses a --target value into routing components.
// Returns routingType ("host", "label", AnyHost, or BroadcastHost), key, and value.
// Label values may contain dots for hierarchical targeting (e.g., "group:web.dev.us-east").
func ParseTarget(
	target string,
) (routingType, key, value string) {
	switch {
	case target == AnyHost || target == BroadcastHost:
		return target, "", ""
	case strings.Contains(target, ":"):
		parts := strings.SplitN(target, ":", 2)
		return routeLabel, parts[0], parts[1]
	default:
		return routeHost, target, ""
	}
}

// BuildSubjectFromTarget builds the full NATS subject for any target value.
// For label targets with hierarchical values (e.g., "group:web.dev"), each dot-separated
// segment becomes a subject token: jobs.query.label.group.web.dev
func BuildSubjectFromTarget(
	prefix, target string,
) string {
	rt, key, value := ParseTarget(target)
	switch rt {
	case AnyHost, BroadcastHost:
		return fmt.Sprintf("%s.%s", prefix, rt)
	case routeLabel:
		return fmt.Sprintf("%s.label.%s.%s", prefix, key, value)
	default: // "host"
		return fmt.Sprintf("%s.host.%s", prefix, SanitizeHostname(key))
	}
}

// IsBroadcastTarget returns true if the target requires publishAndCollect
// (broadcast) semantics: _all or any key:value label target.
func IsBroadcastTarget(
	target string,
) bool {
	if target == BroadcastHost {
		return true
	}
	return strings.Contains(target, ":")
}

// agentCanReceiveJobs returns true if the agent is in a state where it has
// active NATS consumers and can process jobs. Agents that are cordoned,
// draining, or pending PKI enrollment are excluded from broadcast expectations.
func agentCanReceiveJobs(
	state types.AgentState,
) bool {
	switch state {
	case types.AgentCordoned, types.AgentDraining, types.AgentPending:
		return false
	default:
		return true
	}
}

// ExpectedAgentHostnames returns the hostnames of agents expected to respond
// to a broadcast target: each verified registration of an agent that can
// take jobs. An agent whose registration is not verified gets no work, so
// nothing expects its row.
func ExpectedAgentHostnames(
	agents []AgentInfo,
	target string,
) []string {
	routingType, key, value := ParseTarget(target)

	var hostnames []string

	for i := range agents {
		if !agents[i].Verified || !agentCanReceiveJobs(agents[i].State) {
			continue
		}

		switch routingType {
		case BroadcastHost:
			hostnames = append(hostnames, agents[i].Hostname)
		case routeLabel:
			if agentVal, ok := agents[i].Labels[key]; ok {
				if agentVal == value || strings.HasPrefix(agentVal, value+".") {
					hostnames = append(hostnames, agents[i].Hostname)
				}
			}
		}
	}

	return hostnames
}

// Recipients are the agents that a job to target can reach: each agent
// that takes jobs for _all or _any, for a label each agent that takes jobs
// and whose signed registration has it in Labels, and for one host the agent
// whose machine ID is resolved, or whose verified hostname is a target that
// did not resolve. The controller seals the secrets of the job to each of
// them.
func Recipients(
	agents []AgentInfo,
	target string,
	resolved string,
) []AgentInfo {
	routingType, key, value := ParseTarget(target)

	var out []AgentInfo
	for _, a := range agents {
		switch routingType {
		case AnyHost, BroadcastHost:
			if agentCanReceiveJobs(a.State) {
				out = append(out, a)
			}
		case routeLabel:
			if v, ok := a.Labels[key]; ok && a.Signed && agentCanReceiveJobs(a.State) &&
				(v == value || strings.HasPrefix(v, value+".")) {
				out = append(out, a)
			}
		default:
			if a.MachineID == resolved ||
				resolved == target && a.Verified && a.Hostname == target {
				out = append(out, a)
			}
		}
	}

	return out
}

// ApplyNamespaceToInfraName prefixes an infrastructure name (stream, KV bucket)
// with the namespace. Returns the name unchanged if namespace is empty.
//
//	ApplyNamespaceToInfraName("", "JOBS")      -> "JOBS"
//	ApplyNamespaceToInfraName("osapi", "JOBS")  -> "osapi-JOBS"
func ApplyNamespaceToInfraName(
	namespace, name string,
) string {
	if namespace == "" {
		return name
	}
	return namespace + "-" + name
}

// ApplyNamespaceToSubjects prefixes a subject filter with the namespace.
// Returns the subject unchanged if namespace is empty.
//
//	ApplyNamespaceToSubjects("", "jobs.>")      -> "jobs.>"
//	ApplyNamespaceToSubjects("osapi", "jobs.>")  -> "osapi.jobs.>"
func ApplyNamespaceToSubjects(
	namespace, subjects string,
) string {
	if namespace == "" {
		return subjects
	}
	return namespace + "." + subjects
}

// ComponentEventPrefix is the first token of the key of each event of the
// timeline of a component in the state bucket.
const ComponentEventPrefix = "component."

// ComponentEventKey is the key of an event of the timeline of a component:
// component.<component>.<host>.<event>.<unix nanoseconds>. The time in the key
// makes each key new, so nothing writes over an event.
func ComponentEventKey(
	component string,
	hostname string,
	event string,
	at time.Time,
) string {
	return fmt.Sprintf("%s%s.%s.%s.%d",
		ComponentEventPrefix, component, SanitizeHostname(hostname), event, at.UnixNano())
}

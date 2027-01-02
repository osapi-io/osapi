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
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai"

	"github.com/osapi-io/osapi/internal/behaviors/container/docker"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// seenState is what the agent last reported, which a change of it is a
// timeline event against. After a start, its first value is the agent's
// previous registration and facts, which the buckets still hold.
type seenState struct {
	regLoaded   bool
	os          string
	labels      map[string]string
	conditions  map[string]bool
	factsLoaded bool
	address     string
	// oomUnits and oomContainers are each unit and each container that the
	// last read of its runtime found stopped for memory, or nil before the
	// first read.
	oomUnits      map[string]bool
	oomContainers map[string]bool
	// configVersion is the version of the agent's config at the last note:
	// a change of the labels with a new version is config_applied's, not a
	// labels_changed of its own.
	configVersion int
}

// osName is the OS of reg as the timeline shows it, such as ubuntu 24.04.
func osName(
	reg job.AgentRegistration,
) string {
	if reg.OSInfo == nil {
		return ""
	}

	return strings.TrimSpace(reg.OSInfo.Distribution + " " + reg.OSInfo.Version)
}

// holding is the type of each condition that holds in conditions.
func holding(
	conditions []job.Condition,
) map[string]bool {
	out := map[string]bool{}
	for _, c := range conditions {
		if c.Status {
			out[string(c.Type)] = true
		}
	}

	return out
}

// noteRegistration writes a timeline event for each change of reg against
// what the agent last reported: its OS, its labels, and each condition that
// starts or clears. A change of the labels that the controller's config
// made is in the config_applied event, so it has no event of its own.
func (a *Agent) noteRegistration(
	ctx context.Context,
	reg job.AgentRegistration,
) {
	if !a.seen.regLoaded {
		a.seen.regLoaded = true
		a.loadSeenRegistration(ctx, reg.MachineID)
	}
	if now := osName(reg); now != "" && a.seen.os != "" && now != a.seen.os {
		a.lifecycle(ctx, "os_changed", a.seen.os+" → "+now)
	}
	if osName(reg) != "" {
		a.seen.os = osName(reg)
	}
	byConfig := reg.ConfigVersion != a.seen.configVersion
	a.seen.configVersion = reg.ConfigVersion
	if a.seen.labels != nil && !byConfig && !maps.Equal(a.seen.labels, reg.Labels) {
		a.lifecycle(ctx, "labels_changed", labelString(a.seen.labels)+" → "+labelString(reg.Labels))
	}
	a.seen.labels = maps.Clone(reg.Labels)
	if a.seen.labels == nil {
		a.seen.labels = map[string]string{}
	}

	now := holding(reg.Conditions)
	known := a.seen.conditions != nil
	for _, c := range reg.Conditions {
		if !known {
			break
		}
		t := string(c.Type)
		switch {
		case c.Status && !a.seen.conditions[t]:
			a.lifecycle(ctx, "condition_started", strings.TrimSpace(t+": "+c.Reason))
		case !c.Status && a.seen.conditions[t]:
			a.lifecycle(ctx, "condition_cleared", t)
		}
	}
	a.seen.conditions = now
}

// loadSeenRegistration takes the agent's previous registration as what it
// last reported. With none, or one that its own key did not sign, the first
// heartbeat is the baseline.
func (a *Agent) loadSeenRegistration(
	ctx context.Context,
	machineID string,
) {
	if a.registryBucket == "" {
		return
	}
	value, err := a.jobClient.OwnRecord(ctx, a.registryBucket, registryKey(machineID))
	if err != nil {
		return
	}
	var prev job.AgentRegistration
	if unmarshalJSON(value, &prev) != nil {
		return
	}
	a.seen.os = osName(prev)
	a.seen.labels = prev.Labels
	if a.seen.labels == nil {
		a.seen.labels = map[string]string{}
	}
	a.seen.conditions = holding(prev.Conditions)
}

// primaryAddress is the IPv4 address of the interface of the default route,
// as the timeline shows it, such as eth0 192.0.2.5.
func primaryAddress(
	f types.Facts,
) string {
	for _, i := range f.Interfaces {
		if i.Name == f.PrimaryInterface && i.IPv4 != "" {
			return fmt.Sprintf("%s %s", i.Name, i.IPv4)
		}
	}

	return ""
}

// noteFacts writes a timeline event when the primary address of f is not
// the one that the agent last reported.
func (a *Agent) noteFacts(
	ctx context.Context,
	machineID string,
	f types.Facts,
) {
	if !a.seen.factsLoaded {
		a.seen.factsLoaded = true
		if a.factsBucket != "" {
			if value, err := a.jobClient.OwnRecord(
				ctx,
				a.factsBucket,
				factsKey(machineID),
			); err == nil {
				var prev types.Facts
				if unmarshalJSON(value, &prev) == nil {
					a.seen.address = primaryAddress(prev)
				}
			}
		}
	}
	now := primaryAddress(f)
	if now == "" {
		return
	}
	if a.seen.address != "" && now != a.seen.address {
		a.lifecycle(ctx, "address_changed", a.seen.address+" → "+now)
	}
	a.seen.address = now
}

// collectUnitsFn reads the units of systemd through gohai, which has the
// services and the schedules that osapi deploys (injectable for testing).
var collectUnitsFn = func(
	ctx context.Context,
) (*gohai.Facts, error) {
	return gohaiFacts(ctx, gohai.WithCollectors("services"))
}

// unitsKilled is each unit of f whose last run ended with the result
// oom-kill, such as unit osapi-app.service, or nil when the read failed in
// full or in part.
func unitsKilled(
	f *gohai.Facts,
	err error,
) map[string]bool {
	if err != nil {
		return nil
	}
	if st := f.Status["services"]; st == gohai.StatusFailed || st == gohai.StatusPartial {
		return nil
	}
	out := map[string]bool{}
	if f.Services != nil {
		for _, u := range f.Services.Services {
			if u.Result == "oom-kill" {
				out["unit "+u.Name+"."+u.Kind] = true
			}
		}
	}

	return out
}

// containersKilled is each container of list that the kernel stopped for
// memory the last time that it stopped, such as container web, or nil when
// the read failed in full or in part: a host whose docker does not answer
// has no comparison, and a docker inspect that fails gives no OOM kill.
func containersKilled(
	list []docker.Entry,
	err error,
) map[string]bool {
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, c := range list {
		if c.OOMKilled {
			out["container "+c.Name] = true
		}
	}

	return out
}

// noteWorkloads writes a timeline event for each workload of the host that
// the kernel stopped because it used more memory than it can have (an OOM
// kill) since the last read. It compares each runtime on its own, so a read
// of the units that fails keeps the containers, and the reverse.
func (a *Agent) noteWorkloads(
	ctx context.Context,
) {
	a.seen.oomUnits = a.noteOOM(ctx, a.seen.oomUnits, unitsKilled(collectUnitsFn(ctx)))
	if a.containers != nil {
		a.seen.oomContainers = a.noteOOM(
			ctx,
			a.seen.oomContainers,
			containersKilled(a.containers.List(ctx, "")),
		)
	}
}

// noteOOM writes an oom_killed event for each workload of now that seen does
// not have, and gives what the next read compares with. A nil seen is the
// first read after a start, where the comparison starts. A nil now is a read
// that failed, in full or in part, and is no comparison: a workload that it
// left out would be a new kill at the next read.
func (a *Agent) noteOOM(
	ctx context.Context,
	seen map[string]bool,
	now map[string]bool,
) map[string]bool {
	if now == nil {
		return seen
	}
	if seen != nil {
		for _, w := range slices.Sorted(maps.Keys(now)) {
			if !seen[w] {
				a.lifecycle(ctx, "oom_killed", w)
			}
		}
	}

	return now
}

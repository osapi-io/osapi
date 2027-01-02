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
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/network"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// factCollectors are the gohai collectors whose facts the agent stores. The
// cgroup and block_device facts are for the limits of the host (ADR 0050).
var factCollectors = []string{
	"kernel", "hostname", "cpu", "init", "package_mgr", "network", "virtualization",
	"cgroup", "block_device",
}

// maxExtensionFact is the largest fact of a gohai extension, as JSON, that
// the agent keeps. writeFacts puts all the facts of a host in one entry of
// the facts bucket, and a larger fact could take the entry over the NATS
// payload limit of 1 MiB: then each write fails, and the facts of the host
// go away after the TTL of the bucket.
const maxExtensionFact = 64 << 10

// factNames are the collectors of the facts of the agent: factCollectors,
// and each gohai extension of the binary, less those of disabled. It names
// an extension that is opt-in too, because the build selected it.
func factNames(
	disabled []string,
) []string {
	names := slices.Clone(factCollectors)
	for _, e := range gohai.Extensions() {
		names = append(names, e.Name())
	}

	return slices.DeleteFunc(names, func(n string) bool { return slices.Contains(disabled, n) })
}

// checkDisabled is the error of a name of agent.facts.disabled that is not
// a collector of the facts of the agent, such as a typo, or nil.
func checkDisabled(
	disabled []string,
) error {
	all := factNames(nil)
	for _, n := range disabled {
		if !slices.Contains(all, n) {
			return fmt.Errorf(
				"agent.facts.disabled names %s, which is not a collector of the facts of the agent: %s",
				n,
				strings.Join(all, ", "),
			)
		}
	}

	return nil
}

// collectFactsFn collects the facts of the host (injectable for testing).
var collectFactsFn = collectFacts

// The address families of an interface, as gohai and the facts name them.
const (
	familyInet  = "inet"
	familyInet6 = "inet6"
	familyDual  = "dual"
)

// collectFacts collects the facts of the host with the collectors names,
// until ctx ends.
func collectFacts(
	ctx context.Context,
	names []string,
) (*gohai.Facts, error) {
	return gohaiFacts(ctx, gohai.WithCollectors(names...))
}

// configDuration is the Go duration s of the config key key, or zero when s
// is empty: the default of the key.
func configDuration(
	key string,
	s string,
) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}

	return d, nil
}

// currentFactsInterval is the facts interval that the controller's config
// set, or the file's. The caller holds lifecycleMu.
func (a *Agent) currentFactsInterval() (time.Duration, error) {
	if a.factsInterval > 0 {
		return a.factsInterval, nil
	}

	return configDuration("agent.facts.interval", a.fileFactsInterval)
}

// collectFacts is one run of agent-facts: it collects the facts of the host,
// and gives the interval until the next run, which the controller's config can
// change while the agent runs.
func (a *Agent) collectFacts(
	ctx context.Context,
) (time.Duration, error) {
	err := a.writeFacts(ctx)
	a.lifecycleMu.RLock()
	defer a.lifecycleMu.RUnlock()

	d, ierr := a.currentFactsInterval()

	return d, errors.Join(err, ierr)
}

// writeFacts collects the facts of the host, caches them and writes them to
// the facts KV bucket. With no facts bucket, the agent still has its facts, for
// @fact references and templates. A failed collection keeps the facts of the
// last one that worked, in the cache and in the bucket: an empty set would make
// each @fact reference resolve empty until the next collection.
func (a *Agent) writeFacts(
	ctx context.Context,
) error {
	f, err := collectFactsFn(ctx, a.enabledFacts())
	if err != nil {
		return fmt.Errorf("collect the facts, the last ones stay: %w", err)
	}

	// gohai returns no error when a collector fails: the failure is in the
	// collector's status, and its fact is nil. Facts with a failed collector
	// would put zero values over the last good ones.
	if name, why := failedCollector(f); name != "" {
		return fmt.Errorf("the fact collector %s failed, the last facts stay: %s", name, why)
	}

	reg := factsFromGohai(f)
	reg.Facts = a.extensionFacts(ctx, f)
	a.cpuCount.Store(int64(reg.CPUCount))
	a.cachedFacts.Store(&reg)
	a.cachedCgroup.Store(cgroupOf(f))
	// A change of the primary address is an event of the timeline, and so
	// is an OOM kill of a workload.
	a.noteFacts(ctx, a.machineID, reg)
	a.noteWorkloads(ctx)

	if a.factsBucket == "" {
		return nil
	}

	data, err := marshalJSON(reg)
	if err != nil {
		return fmt.Errorf("marshal the facts: %w", err)
	}

	key := factsKey(a.machineID)
	if _, err := a.natsClient.KVPut(ctx, a.factsBucket, key, data); err != nil {
		return fmt.Errorf("write the facts %s: %w", key, err)
	}

	return nil
}

// failedCollector is the first collector of factCollectors whose
// collection in f failed, with its error, or "" when none failed. A partial
// collection gives the fact that it has, and a collector with nothing to
// read on the host is not a failure.
func failedCollector(
	f *gohai.Facts,
) (string, string) {
	for _, name := range factCollectors {
		if f.Status[name] == gohai.StatusFailed {
			return name, f.Errors[name]
		}
	}

	return "", ""
}

// statusTooLarge is the status of a gohai extension whose fact is over
// maxExtensionFact, in the FactsIncomplete condition.
const statusTooLarge gohai.Status = "too large"

// extensionFacts is the fact of each gohai extension of the binary in f, by
// its name, or nil when there is none. A failed extension does not stop the
// built-in facts: extensionFacts leaves it out, and also a fact over
// maxExtensionFact, with a warning and an event on the span of the run. The
// FactsIncomplete condition names each of them, and each partial fact.
func (a *Agent) extensionFacts(
	ctx context.Context,
	f *gohai.Facts,
) map[string]any {
	// Facts.Fact needs a collector.Key, and an extension of gohai.Extensions
	// has only its name. The JSON of f has each fact under its name.
	var all map[string]json.RawMessage
	data, err := marshalJSON(f)
	if err == nil {
		err = unmarshalJSON(data, &all)
	}
	out := map[string]any{}
	var incomplete []string
	for _, e := range gohai.Extensions() {
		name := e.Name()
		raw, ok := all[name]
		switch {
		case err != nil:
			incomplete = append(incomplete,
				a.leaveOutFact(ctx, name, gohai.StatusFailed, "decode the facts: "+err.Error()))
		case f.Status[name] == gohai.StatusFailed:
			incomplete = append(incomplete,
				a.leaveOutFact(ctx, name, gohai.StatusFailed, f.Errors[name]))
		case len(raw) > maxExtensionFact:
			incomplete = append(incomplete, a.leaveOutFact(ctx, name, statusTooLarge, fmt.Sprintf(
				"the fact has %d bytes, over the limit of %d", len(raw), maxExtensionFact)))
		case ok:
			var v any
			if derr := unmarshalJSON(raw, &v); derr != nil {
				incomplete = append(incomplete,
					a.leaveOutFact(ctx, name, gohai.StatusFailed, "decode the fact: "+derr.Error()))

				continue
			}
			if f.Status[name] == gohai.StatusPartial {
				incomplete = append(
					incomplete,
					incompleteFact(name, gohai.StatusPartial, f.Errors[name]),
				)
			}
			out[name] = v
		}
	}
	reason := ""
	if len(incomplete) > 0 {
		reason = "gohai extensions with no full fact: " + strings.Join(incomplete, "; ")
	}
	a.incompleteFacts.Store(&reason)
	if len(out) == 0 {
		return nil
	}

	return out
}

// leaveOutFact logs that the agent leaves out the fact of the gohai
// extension name, with its status and why, and adds it as an event to the
// span of ctx. It is the part of name in the FactsIncomplete condition.
func (a *Agent) leaveOutFact(
	ctx context.Context,
	name string,
	status gohai.Status,
	why string,
) string {
	a.factsLogger.Warn("leave out the fact of a gohai extension",
		slog.String("extension", name), slog.String("status", string(status)),
		slog.String("error", why))
	trace.SpanFromContext(ctx).AddEvent("facts.extension_left_out", trace.WithAttributes(
		attribute.String("osapi.extension", name),
		attribute.String("osapi.status", string(status)),
		attribute.String("osapi.error", why),
	))

	return incompleteFact(name, status, why)
}

// incompleteFact is the gohai extension name, with its status and why, as
// the FactsIncomplete condition names it.
func incompleteFact(
	name string,
	status gohai.Status,
	why string,
) string {
	return fmt.Sprintf("%s (%s): %s", name, status, why)
}

// factsCondition is the FactsIncomplete condition of the agent, from the
// last facts that it collected.
func (a *Agent) factsCondition() job.Condition {
	var reason string
	if p := a.incompleteFacts.Load(); p != nil {
		reason = *p
	}
	on := reason != ""

	return job.Condition{
		Type:               types.ConditionFactsIncomplete,
		Status:             on,
		Reason:             reason,
		LastTransitionTime: transitionTime(types.ConditionFactsIncomplete, on, a.prevConditions),
	}
}

// GetFacts returns the facts that the agent collected last, typed, or nil
// before it collects them.
func (a *Agent) GetFacts() *types.Facts {
	return a.cachedFacts.Load()
}

// agentFacts gives a behavior's host the facts, the hostname and the machine
// ID of an agent that is made after the host. Each is empty until agent is
// set.
type agentFacts struct {
	agent *Agent
}

// refused is why the agent does not run the extension name, or "" when the
// agent is not set: a job comes only after the start.
func (f *agentFacts) refused(
	name string,
) string {
	if f.agent == nil {
		return ""
	}

	return f.agent.refused(name)
}

// get returns the facts of the agent, or nil when the agent is not set.
func (f *agentFacts) get() *types.Facts {
	if f.agent == nil {
		return nil
	}

	return f.agent.GetFacts()
}

// hostname returns the agent's hostname now, which the heartbeat changes on
// a rename, or "" when the agent is not set.
func (f *agentFacts) hostname() string {
	if f.agent == nil {
		return ""
	}

	return f.agent.currentHostname()
}

// machineID returns the agent's machine ID, which Start reads, or "" when the
// agent is not set.
func (f *agentFacts) machineID() string {
	if f.agent == nil {
		return ""
	}

	return f.agent.machineID
}

// factsKey returns the KV key for an agent's facts entry.
// Uses machineID as the key component for stable identity across hostname changes.
func factsKey(
	machineID string,
) string {
	// The agent role of NATS names the key with the machine ID as it is.
	return "facts." + machineID
}

// factsFromGohai is the facts entry of gohai's facts. A collector that
// failed leaves its fields empty.
func factsFromGohai(
	f *gohai.Facts,
) types.Facts {
	reg := types.Facts{Containerized: f.Virtualization.InContainer()}
	if f.Kernel != nil {
		reg.Architecture, reg.KernelVersion = f.Kernel.Machine, f.Kernel.Release
	}
	if f.Hostname != nil {
		reg.FQDN = f.Hostname.FQDN
	}
	if f.CPU != nil {
		reg.CPUCount = f.CPU.Count
	}
	if f.Init != nil {
		reg.ServiceMgr = f.Init.Name
	}
	if f.PackageMgr != nil {
		reg.PackageMgr = f.PackageMgr.Name
	}
	if f.Cgroup != nil {
		reg.CgroupVersion, reg.SystemdVersion = f.Cgroup.Version, f.Cgroup.SystemdVersion
	}
	if f.Network != nil {
		reg.Interfaces = interfacesFromGohai(f.Network.Interfaces)
		reg.Routes = routesFromGohai(f.Network.Routes)
		reg.PrimaryInterface = f.Network.DefaultInterface
	}

	return reg
}

// cgroupOf is the cgroup facts of f, with the IO scheduler of each disk and
// the disks with io.cost on, or nil when f has no cgroup fact, as on macOS.
func cgroupOf(
	f *gohai.Facts,
) *job.Cgroup {
	if f.Cgroup == nil {
		return nil
	}
	cg := &job.Cgroup{Info: *f.Cgroup}
	if f.BlockDevice != nil {
		cg.Schedulers = map[string]string{}
		for _, d := range f.BlockDevice.Devices {
			if d.Scheduler != "" {
				cg.Schedulers[d.Name] = d.Scheduler
			}
			if d.Dev != "" && slices.Contains(f.Cgroup.IOCost, d.Dev) {
				cg.IOCostDisks = append(cg.IOCostDisks, d.Name)
			}
		}
	}

	return cg
}

// interfacesFromGohai is each interface that is up and not loopback, with
// its first IPv4 and first IPv6 address.
func interfacesFromGohai(
	ifs []network.Interface,
) []types.NetworkInterface {
	var out []types.NetworkInterface
	for _, i := range ifs {
		if i.State != "up" || slices.Contains(i.Flags, "loopback") {
			continue
		}
		ni := types.NetworkInterface{Name: i.Name, MAC: i.MAC}
		for _, a := range i.Addresses {
			switch {
			case a.Family == familyInet && ni.IPv4 == "":
				ni.IPv4 = a.Addr
			case a.Family == familyInet6 && ni.IPv6 == "":
				ni.IPv6 = a.Addr
			}
		}
		switch {
		case ni.IPv4 != "" && ni.IPv6 != "":
			ni.Family = familyDual
		case ni.IPv6 != "":
			ni.Family = familyInet6
		case ni.IPv4 != "":
			ni.Family = familyInet
		}
		out = append(out, ni)
	}

	return out
}

// routesFromGohai is each IPv4 route, its destination split from its
// mask: "192.0.2.0/24" is "192.0.2.0" and "/24", and the default route is
// "0.0.0.0" and "/0".
func routesFromGohai(
	routes []network.Route,
) []types.Route {
	var out []types.Route
	for _, r := range routes {
		if r.Family != familyInet {
			continue
		}
		dest, mask := r.Destination, ""
		if dest == "default" {
			dest, mask = "0.0.0.0", "/0"
		} else if d, bits, ok := strings.Cut(dest, "/"); ok {
			dest, mask = d, "/"+bits
		}
		out = append(out, types.Route{
			Destination: dest, Gateway: r.Gateway, Interface: r.Interface,
			Mask: mask, Metric: r.Metric,
		})
	}

	return out
}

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
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/go-playground/validator/v10"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/api/apierr"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// List is the agents that report. A scoped token gets only the agents of its
// hosts.
func List(
	ctx context.Context,
	d Deps,
	in ListInput,
) (ListAgentsResponse, error) {
	agents, err := d.Jobs.ListAgents(ctx)
	if err != nil {
		return ListAgentsResponse{}, err
	}
	reached := reaches(agents, in.Target)
	components, err := d.Jobs.ListComponents(ctx)
	if err != nil {
		return ListAgentsResponse{}, fmt.Errorf("list the components of the hosts: %w", err)
	}

	spec, read := storedSpec(ctx, d)
	infos := make([]Info, 0, len(agents))
	for i := range agents {
		if !authtoken.Sees(ctx, agents[i].Hostname) ||
			reached != nil && !reached[agents[i].MachineID] {
			continue
		}
		info := withOwners(withMigrations(d,
			withController(ctx, d, buildAgentInfo(&agents[i]), agents[i].Extensions),
			agents[i].Migrations), spec, read)
		info.LimitConditions = limits.HostConditions(
			agents[i].Conditions, components, agents[i].MachineID)
		infos = append(infos, info)
	}

	return ListAgentsResponse{Items: infos, TotalItems: len(infos)}, nil
}

// reaches is the machine ID of each agent that a job to target reaches, by
// job.Recipients, also a drained or a cordoned one: its consumers stay, so
// it gets the job after its undrain. A host target is a machine ID or the
// hostname of a verified agent, as the routing finds a target that does not
// resolve. It is nil when target is empty.
func reaches(
	agents []job.AgentInfo,
	target string,
) map[string]bool {
	if target == "" {
		return nil
	}
	routed := slices.Clone(agents)
	for i := range routed {
		if s := routed[i].State; s == types.AgentDraining || s == types.AgentCordoned {
			routed[i].State = types.AgentReady
		}
	}
	out := map[string]bool{}
	for _, a := range job.Recipients(routed, target, target) {
		out[a.MachineID] = true
	}

	return out
}

// Get is one agent.
func Get(
	ctx context.Context,
	d Deps,
	in GetInput,
) (Info, error) {
	info, err := lookup(ctx, d, in.Hostname)
	if err != nil {
		return Info{}, err
	}

	spec, read := storedSpec(ctx, d)

	return withLimits(ctx, d, withOwners(
		withMigrations(d, withController(ctx, d, buildAgentInfo(info), info.Extensions),
			info.Migrations),
		spec,
		read,
	), info)
}

// withMigrations is info with the state of each migration of the build of
// the controller on the host, from rows, the ledger that the agent sends:
// each one that did not run, and each one that this build ran. The API
// gives them, so the CLI and the UI show the same.
func withMigrations(
	d Deps,
	info Info,
	rows []migration.Row,
) Info {
	if d.Migrations != nil {
		info.BuildMigrations = clusterspec.BuildMigrations(d.Migrations(), rows, d.Build)
	}

	return info
}

// withLimits is info with the limits of the host of a: each directive of
// the agent and of each controller and NATS server on the host, with why
// it has no effect there, and the use of osapi.slice. The API computes them,
// so the CLI and the UI show the same (ADR 0030). A registry of the
// components that cannot be read is an error, because the limits of a
// controller or a NATS server on the host would be missing.
func withLimits(
	ctx context.Context,
	d Deps,
	info Info,
	a *job.AgentInfo,
) (Info, error) {
	components, err := d.Jobs.ListComponents(ctx)
	if err != nil {
		return Info{}, fmt.Errorf("list the components of the host: %w", err)
	}
	info.Limits = limits.Show(a.Limits, components, a.MachineID, a.Cgroup, a.ServiceMgr)
	info.LimitConditions = limits.HostConditions(a.Conditions, components, a.MachineID)

	return info, nil
}

// storedSpec is the stored Cluster spec, and whether it read. A controller
// that keeps no spec has an empty one, so each label belongs to a person.
func storedSpec(
	ctx context.Context,
	d Deps,
) (clusterspec.Spec, bool) {
	if d.Spec == nil {
		return clusterspec.Spec{}, true
	}
	spec, _, err := d.Spec.Get(ctx)

	return spec, err == nil
}

// withOwners is info with the owner of each of its labels: file for a key
// that spec declares for the host of the agent, and hand for each other key.
// The API gives the owner, so the CLI and the UI show the same. A spec that
// did not read leaves the owners out: the agent itself is what was asked
// for.
func withOwners(
	info Info,
	spec clusterspec.Spec,
	read bool,
) Info {
	if !read || len(info.Labels) == 0 {
		return info
	}
	file, _ := spec.LabelsOf(info.MachineID)
	info.LabelOwners = make(map[string]types.LabelOwner, len(info.Labels))
	for k := range info.Labels {
		info.LabelOwners[k] = types.LabelOwnerHand
		if _, owned := file[k]; owned {
			info.LabelOwners[k] = types.LabelOwnerFile
		}
	}

	return info
}

// withController is info with what the controller knows of the agent: its
// config, whether its keys are the admitted keys, how its extensions differ
// from the extensions of the controller, and who built its binary.
func withController(
	ctx context.Context,
	d Deps,
	info Info,
	agent []types.Extension,
) Info {
	return withBuild(ctx, d,
		withExtensions(ctx, d, withKeys(ctx, d, withConfig(ctx, d, info)), agent))
}

// withBuild is info with who built the binary of the agent, from the
// signature of the fleet of its SHA-256: a release, a build of the fleet with
// its key, or not signed. The API gives the words, so the CLI and the UI show
// the same. A store that cannot be read leaves them out: the agent itself is
// what was asked for.
func withBuild(
	ctx context.Context,
	d Deps,
	info Info,
) Info {
	info.Build = buildkey.Of(ctx, d.Jobs, info.BinarySHA256)

	return info
}

// withExtensions is info with agent, the extensions of the agent, each with
// what the Go checksum database says of its hash, how it differs from the
// extensions of the controller and who disabled it, then each that only the
// controller has, and the count and the flag of the difference. The
// controller is the reference, because it serves the catalog and sends the
// jobs of an extension. A deny list that cannot be read leaves the mark
// out: the agent itself is what was asked for.
func withExtensions(
	ctx context.Context,
	d Deps,
	info Info,
	agent []types.Extension,
) Info {
	if d.Extensions == nil {
		return info
	}
	controller := d.Extensions.List()
	info.Extensions = extensions.Differences(d.Extensions.Verify(ctx, agent), controller)
	if len(info.Extensions) > 0 {
		if denials, err := d.Jobs.ExtensionDenials(ctx); err == nil {
			info.Extensions = extensions.Mark(info.Extensions, denials)
		}
	}
	info.ExtensionsDiffer = slices.ContainsFunc(info.Extensions, func(e types.Extension) bool {
		return e.Differs != ""
	})
	if len(info.Extensions) == 0 {
		info.Extensions = nil

		return info
	}
	info.ExtensionCount = strconv.Itoa(len(agent))
	if info.ExtensionsDiffer {
		info.ExtensionCount += " differs"
	}

	return info
}

// withKeys is info with the KeyMismatch condition and the Refused state when
// the fingerprint of the keys that the agent reports is not the fingerprint
// that the controller admitted for its machine. The controller refuses each
// result that the agent signs then, and before, the agent showed Ready
// (osapi-io/osapi#1484). A record that cannot be read, or that is not
// admitted, changes nothing.
func withKeys(
	ctx context.Context,
	d Deps,
	info Info,
) Info {
	if d.Admissions == nil || info.Fingerprint == "" {
		return info
	}
	rec, err := d.Admissions.Get(ctx, info.MachineID)
	if err != nil || rec.State != types.AdmissionAdmitted || rec.Fingerprint == "" ||
		rec.Fingerprint == info.Fingerprint {
		return info
	}
	info.State = types.AgentRefused
	info.Conditions = append(info.Conditions, NodeCondition{
		Type: types.ConditionKeyMismatch,
		Reason: fmt.Sprintf(
			"the agent's keys are %s, and the admitted keys are %s: the controller refuses each result",
			info.Fingerprint,
			rec.Fingerprint,
		),
		LastTransitionTime: rec.AdmittedAt,
	})

	return info
}

// withConfig is info with the version of the config that the controller
// holds for the agent, and whether the agent is behind it. A config that
// cannot be read leaves both out: the agent itself is what was asked for.
func withConfig(
	ctx context.Context,
	d Deps,
	info Info,
) Info {
	cfg, err := d.Jobs.GetAgentConfig(ctx, info.MachineID, info.Hostname)
	if err != nil || cfg.Version == 0 {
		return info
	}
	info.ConfigWanted = cfg.Version
	info.ConfigBehind = cfg.Version != info.ConfigVersion

	return info
}

// Drain stops an agent taking new jobs. A failure of the registry or of a
// write is a 500; only an agent already in the state is a 409.
func Drain(
	ctx context.Context,
	d Deps,
	in DrainInput,
) (struct{}, error) {
	info, err := lookup(ctx, d, in.Hostname)
	if err != nil {
		return struct{}{}, err
	}
	if info.State == types.AgentDraining || info.State == types.AgentCordoned {
		return struct{}{}, endpoint.Errorf(ErrState,
			"agent %s is already in %s state", in.Hostname, info.State)
	}
	if err := d.Jobs.SetDrainFlag(ctx, info.MachineID); err != nil {
		return struct{}{}, fmt.Errorf("failed to set drain flag: %w", err)
	}
	if err := d.Jobs.WriteAgentTimelineEvent(
		ctx, info.MachineID, in.Hostname, "drain", "drain requested", job.UserActor(ctx),
	); err != nil {
		return struct{}{}, err
	}

	return struct{}{}, nil
}

// Undrain lets a drained agent take jobs again.
func Undrain(
	ctx context.Context,
	d Deps,
	in UndrainInput,
) (struct{}, error) {
	info, err := lookup(ctx, d, in.Hostname)
	if err != nil {
		return struct{}{}, err
	}
	if info.State != types.AgentDraining && info.State != types.AgentCordoned {
		return struct{}{}, endpoint.Errorf(ErrState,
			"agent %s is not in draining or cordoned state (current: %s)",
			in.Hostname, info.State)
	}
	if err := d.Jobs.DeleteDrainFlag(ctx, info.MachineID); err != nil {
		return struct{}{}, fmt.Errorf("failed to delete drain flag: %w", err)
	}
	if err := d.Jobs.WriteAgentTimelineEvent(
		ctx, info.MachineID, in.Hostname, "undrain", "undrain requested", job.UserActor(ctx),
	); err != nil {
		return struct{}{}, err
	}

	return struct{}{}, nil
}

// lookup is the agent with the hostname: ErrNotFound when the registry has
// none, and the registry's own error, a 500, when it cannot be read.
func lookup(
	ctx context.Context,
	d Deps,
	hostname string,
) (*job.AgentInfo, error) {
	info, err := d.Jobs.GetAgent(ctx, hostname)
	if err != nil {
		if apierr.IsMissing(err) {
			return nil, endpoint.Errorf(ErrNotFound, "%s", err.Error())
		}

		return nil, err
	}

	return info, nil
}

// buildAgentInfo is the registry's record of an agent in the API's shape.
// An empty or zero value is left out, as the hand-written handler left it
// out; key_stored and verified are always there, and so is each pointer,
// null when it is not known.
func buildAgentInfo(
	a *job.AgentInfo,
) Info {
	info := Info{
		MachineID:         a.MachineID,
		Fingerprint:       a.Fingerprint,
		Version:           a.AgentVersion,
		BinarySHA256:      a.BinarySHA256,
		GohaiVersion:      a.GohaiVersion,
		ConfigVersion:     a.ConfigVersion,
		ControllerKey:     a.ControllerKey,
		ControllerKeyNext: a.ControllerKeyNext,
		NATSCertNext:      a.NATSCertNext,
		Crypto:            a.Crypto,
		NATS:              a.NATS,
		Hostname:          a.Hostname,
		RegisteredAt:      a.RegisteredAt,
		StartedAt:         a.StartedAt,
		Architecture:      a.Architecture,
		KernelVersion:     a.KernelVersion,
		CPUCount:          a.CPUCount,
		FQDN:              a.FQDN,
		ServiceMgr:        a.ServiceMgr,
		PackageMgr:        a.PackageMgr,
		PrimaryInterface:  a.PrimaryInterface,
		PendingChanges:    a.PendingChanges,
		State:             job.EffectiveState(a.State, false),
		KeyStored:         a.KeyStored,
		Verified:          a.Verified,
	}
	for _, r := range a.Migrations {
		info.Migrations = append(info.Migrations, MigrationRow{
			Name: r.Name, Number: r.Number, Module: r.Module, Time: r.Time,
			Build: r.Build, Result: r.Result,
		})
	}
	if len(a.Labels) > 0 {
		info.Labels = a.Labels
	}
	if len(a.ReportedLabels) > 0 {
		info.ReportedLabels = a.ReportedLabels
	}
	if len(a.Facts) > 0 {
		info.Facts = a.Facts
	}
	if len(a.MissingPrograms) > 0 {
		info.MissingPrograms = a.MissingPrograms
	}
	if a.Uptime > 0 {
		info.Uptime = formatDuration(a.Uptime)
	}
	if a.Crypto != nil {
		info.FIPS = a.Crypto.Verdict()
		info.FIPSMode = a.Crypto.Mode
		approved := a.Crypto.Approved()
		info.FIPSApproved = &approved
	}
	if a.OSInfo != nil {
		info.OSInfo = &OSInfoResponse{
			Distribution: a.OSInfo.Distribution,
			Version:      a.OSInfo.Version,
			Family:       a.OSInfo.Family,
		}
	}
	if a.LoadAverages != nil {
		info.LoadAverage = &LoadAverageResponse{
			OneMin:     a.LoadAverages.Load1,
			FiveMin:    a.LoadAverages.Load5,
			FifteenMin: a.LoadAverages.Load15,
		}
	}
	if a.MemoryStats != nil {
		info.Memory = &MemoryResponse{
			Total: uint64ToInt(a.MemoryStats.Total),
			Free:  uint64ToInt(a.MemoryStats.Free),
			Used:  uint64ToInt(a.MemoryStats.Used()),
		}
	}
	for _, ni := range a.Interfaces {
		info.Interfaces = append(info.Interfaces, NetworkInterfaceResponse{
			Name:   ni.Name,
			IPv4:   ni.IPv4,
			IPv6:   ni.IPv6,
			MAC:    ni.MAC,
			Family: types.AddressFamily(ni.Family),
		})
	}
	for _, r := range a.Routes {
		info.Routes = append(info.Routes, RouteResponse{
			Destination: r.Destination, Gateway: r.Gateway, Interface: r.Interface,
			Mask: r.Mask, Metric: r.Metric,
		})
	}
	// A condition that does not hold is not in the answer. The registry
	// keeps it, for the transition time and the notifier.
	for _, c := range a.Conditions {
		if !c.Status {
			continue
		}
		info.Conditions = append(info.Conditions, NodeCondition{
			Type: c.Type, Reason: c.Reason, LastTransitionTime: c.LastTransitionTime,
		})
	}
	for _, te := range a.Timeline {
		info.Timeline = append(info.Timeline, TimelineEvent{
			Timestamp: te.Timestamp, Event: te.Event, Actor: TimelineActor(te.Actor),
			Hostname: te.Hostname, Message: te.Message, Error: te.Error,
		})
	}

	return info
}

// formatDuration is an uptime as days, hours and minutes.
func formatDuration(
	d time.Duration,
) string {
	totalMinutes := int(d.Minutes())
	days := totalMinutes / (24 * 60)
	hours := (totalMinutes % (24 * 60)) / 60
	minutes := totalMinutes % 60

	return fmt.Sprintf("%d %s, %d %s, %d %s",
		days, plural(days, "day"), hours, plural(hours, "hour"), minutes, plural(minutes, "minute"))
}

func plural(
	n int,
	word string,
) string {
	if n == 1 {
		return word
	}

	return word + "s"
}

// uint64ToInt is value as an int, at most the largest int.
func uint64ToInt(
	value uint64,
) int {
	maxInt := int(^uint(0) >> 1)
	if value > uint64(maxInt) {
		return maxInt
	}

	return int(value)
}

// Join admits the agent of in at once, when its token admits, and answers the
// controller's public key.
func Join(
	ctx context.Context,
	d Deps,
	in JoinInput,
) (JoinResponse, error) {
	if d.Joiner == nil {
		return JoinResponse{}, admission.ErrNoJoinTokens
	}
	pub, err := base64.StdEncoding.DecodeString(in.Body.PublicKey)
	if err != nil {
		return JoinResponse{}, fmt.Errorf("decode the public key: %w", err)
	}
	sig, err := base64.StdEncoding.DecodeString(in.Body.Signature)
	if err != nil {
		return JoinResponse{}, fmt.Errorf("decode the signature: %w", err)
	}
	key, err := d.Joiner.Join(ctx, pki.JoinRequest{
		Token:         string(in.Body.Token),
		MachineID:     in.Body.MachineID,
		Hostname:      in.Body.Hostname,
		PublicKey:     pub,
		EncryptionKey: in.Body.EncryptionKey,
		Signature:     sig,
	})
	if err != nil {
		return JoinResponse{}, err
	}

	return JoinResponse{ControllerPublicKey: base64.StdEncoding.EncodeToString(key)}, nil
}

// GetConfig is the config that the controller holds for the agent.
func GetConfig(
	ctx context.Context,
	d Deps,
	in ConfigGetInput,
) (ConfigResponse, error) {
	info, err := lookup(ctx, d, in.Hostname)
	if err != nil {
		return ConfigResponse{}, err
	}
	cfg, err := d.Jobs.GetAgentConfig(ctx, info.MachineID, info.Hostname)
	if err != nil {
		return ConfigResponse{}, err
	}

	return toConfig(cfg), nil
}

// SetConfig sets the labels, the max jobs and the log level of the agent, as the next
// version of its config. The labels of the request are the labels of a
// person: the config also gets the labels that the stored Cluster spec has
// for the host of the agent, which the cluster file owns. For a host of the
// spec, the config removes each key of the join token that neither has, so
// a key that the spec no longer declares stops counting. The agent applies
// them at once, and writes it to its timeline. The write, with the version
// that it gave the config, is a step of the audit entry of the request.
func SetConfig(
	ctx context.Context,
	d Deps,
	in ConfigSetInput,
) (ConfigResponse, error) {
	info, err := lookup(ctx, d, in.Hostname)
	if err != nil {
		return ConfigResponse{}, err
	}
	file, inSpec, err := fileLabels(ctx, d, info.MachineID)
	if err != nil {
		return ConfigResponse{}, err
	}
	labels := in.Body.Labels
	if len(file) > 0 {
		labels = map[string]string{}
		maps.Copy(labels, in.Body.Labels)
		maps.Copy(labels, file)
	}
	var removed []string
	if inSpec {
		if removed, err = removedLabels(ctx, d, info.MachineID, labels); err != nil {
			return ConfigResponse{}, err
		}
	}
	start := time.Now()
	cfg, err := d.Jobs.SetAgentConfig(ctx, info.MachineID, job.AgentConfig{
		Labels: labels, RemovedLabels: removed, MaxJobs: in.Body.MaxJobs,
		LogLevel: in.Body.LogLevel, FactsInterval: in.Body.FactsInterval,
	})
	step := types.Step{
		Behavior: "agent", Method: "config.set", DurationMS: time.Since(start).Milliseconds(),
	}
	if err != nil {
		step.Error = err.Error()
		audit.RecordStep(ctx, info.Hostname, step)

		return ConfigResponse{}, err
	}
	changed := true
	step.Changed, step.Target = &changed, fmt.Sprintf("version %d", cfg.Version)
	audit.RecordStep(ctx, info.Hostname, step)

	return toConfig(cfg), nil
}

// fileLabels are the labels that the stored Cluster spec has for the host
// of the agent machineID, the keys that the cluster file owns, and whether
// the spec has the host. A controller that keeps no spec has none.
func fileLabels(
	ctx context.Context,
	d Deps,
	machineID string,
) (map[string]string, bool, error) {
	if d.Spec == nil {
		return nil, false, nil
	}
	spec, _, err := d.Spec.Get(ctx)
	if err != nil {
		return nil, false, err
	}
	labels, in := spec.LabelsOf(machineID)

	return labels, in, nil
}

// removedLabels are the keys of the join token of the agent machineID that
// labels, the labels of its next config, do not have, in order. A
// controller that reads no admission records, and a machine with no record,
// have none.
func removedLabels(
	ctx context.Context,
	d Deps,
	machineID string,
	labels map[string]string,
) ([]string, error) {
	if d.Admissions == nil {
		return nil, nil
	}
	rec, err := d.Admissions.Get(ctx, machineID)
	if errors.Is(err, admission.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the admission record of %s: %w", machineID, err)
	}
	var removed []string
	for _, k := range slices.Sorted(maps.Keys(rec.JoinLabels)) {
		if _, kept := labels[k]; !kept {
			removed = append(removed, k)
		}
	}

	return removed, nil
}

// RefuseFileLabels is the lookup of the rule hand_labels of the labels of a
// config: the first key, in order, that the stored Cluster spec declares for
// the host of the agent, which the cluster file owns. An agent that is not
// there passes, and the handler answers 404.
func RefuseFileLabels(
	d Deps,
) validation.Lookup {
	return func(ctx context.Context, _ string, fl validator.FieldLevel) (string, error) {
		// The rule is on the labels of ConfigRequest; omitempty skips an empty map.
		in, _ := reflect.Indirect(fl.Top()).Interface().(ConfigSetInput)
		labels, _ := fl.Field().Interface().(map[string]string)
		info, err := d.Jobs.GetAgent(ctx, in.Hostname)
		if apierr.IsMissing(err) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		file, _, err := fileLabels(ctx, d, info.MachineID)
		if err != nil {
			return "", err
		}
		for _, k := range slices.Sorted(maps.Keys(labels)) {
			if _, owned := file[k]; owned {
				return fmt.Sprintf("the cluster file sets the label %s of %s: change it in the "+
					"cluster file, then run osapi cluster apply", k, in.Hostname), nil
			}
		}

		return "", nil
	}
}

// toConfig is cfg in the response.
func toConfig(
	cfg job.AgentConfig,
) ConfigResponse {
	out := ConfigResponse{
		Version: cfg.Version, Labels: cfg.Labels, MaxJobs: cfg.MaxJobs,
		LogLevel:      cfg.LogLevel,
		FactsInterval: cfg.FactsInterval,
	}
	if !cfg.UpdatedAt.IsZero() {
		t := cfg.UpdatedAt
		out.UpdatedAt = &t
	}

	return out
}

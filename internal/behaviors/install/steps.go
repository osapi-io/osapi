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

package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// name is the name of the behavior, which the steps run under.
const name = "install"

// The privileged steps of install, one for each method.
const (
	stepInstall   = "install"
	stepPlan      = "plan"
	stepUninstall = "uninstall"
	// stepCompare reads the files of the trust for the plan.
	stepCompare = "compare"
)

// requires are the behaviors that the chain of the install calls.
var requires = []*behavior.Behavior{
	group.Behavior, user.Behavior, directory.Behavior, file.Behavior, service.Behavior,
	sysctl.Behavior,
}

// localHost is this host as osapi install has it, with the local state. A
// test replaces it.
var localHost = defaultLocalHost

// defaultLocalHost is this host, with the local state.
var defaultLocalHost = privileged.LocalHost

// steps are the privileged steps of install. Each runs the chain of the
// install as root: each step of the chain writes a unit, a config or a
// binary of a service that root starts, so no check makes a step safe.
// Each step runs each program that the chain does, writes the paths of the
// install, trustWrites, and has the capabilities that the behaviors of the
// chain need.
func steps() []behavior.Option {
	defs := make([]*internalbehavior.Behavior, 0, len(requires))
	for _, r := range requires {
		defs = append(defs, internalbehavior.Lookup(r.Name()))
	}
	caps := needs(defs)

	return []behavior.Option{
		behavior.Privileged(stepInstall, installStep).
			Describe("Install the components as root, with the chain of the install").
			Arg("components", "nats|controller|agent").
			Arg("binary", `/[A-Za-z0-9._/-]+`).
			Data("join", 8192).Secret().
			Arg("privileged", `[a-z][a-z0-9_-]{0,63}(\.[a-z][a-z0-9]{0,63})?`).
			Data("labels", 4096).
			Arg("restart", "true|false").
			Data("url", 2048).
			Data("tracing", 255).
			Arg("tracing_tls", "true|false").
			Data("tracing_server_name", 255).
			Data("tracing_ca_file", 4096).
			Arg("sha256", "([0-9a-f]{64})?").
			Data("signature", 32768).
			Arg("later", "true|false").
			Arg("managed", "true|false").
			Arg("keep_config", "true|false").
			Data("nats_keys", 32768).
			Data("controller_keys", 32768).
			Data("agent_keys", 32768).
			Writes(trustWrites...).
			Runs(behavior.AnyProgram).
			Needs(caps...).
			Relaxes(behavior.ProtectSystem, behavior.ProtectKernelTunables,
				behavior.NoNewPrivileges).
			MaxRuntime(10 * time.Minute).
			RootEquivalent(),
		behavior.Privileged(stepPlan, planStep).
			Describe("Read each step that the install would take, as root").
			Arg("components", "nats|controller|agent").
			Arg("privileged", `[a-z][a-z0-9_-]{0,63}(\.[a-z][a-z0-9]{0,63})?`).
			Arg("restart", "true|false").
			Data("url", 2048).
			Arg("trust", `/[A-Za-z0-9._/-]+=(same|differs|absent)`).
			Runs(behavior.AnyProgram).
			Needs(caps...).
			Read(),
		// compare is the only step but install and uninstall that reads the
		// files of the trust, so the plan, which runs each program, reads
		// none (ADR 0069). It runs no program and writes nothing.
		behavior.Privileged(stepCompare, compareStep).
			Describe("Compare each file of the trust with what the install would write, "+
				"as root, and give only whether it is the same").
			Arg("components", "nats|controller|agent").
			Needs("CAP_DAC_READ_SEARCH").
			Read(),
		behavior.Privileged(stepUninstall, uninstallStep).
			Describe("Remove the components as root, with the chain of the install").
			Arg("components", "nats|controller|agent").
			Arg("purge", "true|false").
			Arg("later", "true|false").
			Writes(trustWrites...).
			Runs(behavior.AnyProgram).
			Needs(caps...).
			Relaxes(behavior.ProtectSystem, behavior.ProtectKernelTunables,
				behavior.NoNewPrivileges).
			MaxRuntime(10 * time.Minute).
			RootEquivalent(),
	}
}

// needs are the capabilities of each step and each root call of bs, the
// behaviors that the chain calls, and of the ones that they require: the
// chain runs them all in one unit. apparmor_parser, which the chain runs to
// load the profile of the agent, needs CAP_MAC_ADMIN.
func needs(
	bs []*internalbehavior.Behavior,
) []string {
	set := map[string]bool{"CAP_MAC_ADMIN": true}
	var walk func(bs []*internalbehavior.Behavior)
	walk = func(bs []*internalbehavior.Behavior) {
		for _, b := range bs {
			for _, s := range b.Steps {
				for _, c := range s.Caps {
					set[c] = true
				}
			}
			for _, c := range b.EachRootCall() {
				for _, cp := range c.Caps {
					set[cp] = true
				}
			}
			walk(b.Requires)
		}
	}
	walk(bs)

	return slices.Sorted(maps.Keys(set))
}

// UpdateStepInput is UpdateInput as the step install takes it: each label
// as key=value, each key of a config as key=<the value as JSON>, and the
// SHA-256 of the binary at
// Staged with no object, which the agent wrote there. A field of a step is
// a string, a list of strings or a bool.
type UpdateStepInput struct {
	Components []string `json:"components"`
	Binary     string   `json:"binary"`
	Join       string   `json:"join,omitempty"`
	Privileged []string `json:"privileged,omitempty"`
	Labels     []string `json:"labels,omitempty"`
	Restart    bool     `json:"restart,omitempty"`
	URL        string   `json:"url,omitempty"`
	// The tracing of the config of the agent, as UpdateInput has it.
	Tracing           string `json:"tracing,omitempty"`
	TracingTLS        bool   `json:"tracing_tls,omitempty"`
	TracingServerName string `json:"tracing_server_name,omitempty"`
	TracingCAFile     string `json:"tracing_ca_file,omitempty"`
	SHA256            string `json:"sha256,omitempty"`
	// Signature is the signature of the fleet of the binary at Staged, as
	// UpdateInput has it.
	Signature string   `json:"signature,omitempty"`
	Managed   bool     `json:"managed,omitempty"`
	NATSKeys  []string `json:"nats_keys,omitempty"`
	// ControllerKeys and AgentKeys are the keys of the config of the
	// controller and of the agent, as NATSKeys has those of NATS.
	ControllerKeys []string `json:"controller_keys,omitempty"`
	AgentKeys      []string `json:"agent_keys,omitempty"`
	// Later restarts the agent after the step, when the agent of the host
	// runs the install, so that the agent writes the result of its job
	// first.
	Later bool `json:"later,omitempty"`
	// KeepConfig leaves the config of the agent as it is, as UpdateInput has
	// it.
	KeepConfig bool `json:"keep_config,omitempty"`
}

// PlanStepInput is GetInput as the step plan takes it, with the state of
// each file of the trust that the step compare gave, as path=state.
type PlanStepInput struct {
	Components []string `json:"components"`
	Privileged []string `json:"privileged,omitempty"`
	Restart    bool     `json:"restart,omitempty"`
	URL        string   `json:"url,omitempty"`
	Trust      []string `json:"trust,omitempty"`
}

// UninstallStepInput is DeleteInput as the step uninstall takes it.
type UninstallStepInput struct {
	Components []string `json:"components"`
	Purge      bool     `json:"purge,omitempty"`
	// Later removes the agent after the step, when the agent of the host
	// runs the uninstall, as UpdateStepInput has it.
	Later bool `json:"later,omitempty"`
}

// names are the components of cs as text.
func names(
	cs []Part,
) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, string(c))
	}

	return out
}

// components are the components that names name.
func components(
	names []string,
) []Part {
	out := make([]Part, 0, len(names))
	for _, n := range names {
		out = append(out, Part(n))
	}

	return out
}

// stepInputOf is in as the step install takes it.
func stepInputOf(
	in UpdateInput,
) UpdateStepInput {
	return UpdateStepInput{
		Components: names(in.Components), Binary: in.Binary, Join: in.Join.Reveal(),
		Privileged: in.Privileged, Restart: in.Restart, URL: in.URL, SHA256: in.SHA256,
		Tracing: in.Tracing, TracingTLS: in.TracingTLS,
		TracingServerName: in.TracingServerName, TracingCAFile: in.TracingCAFile,
		Labels: pairs(in.Labels, func(v string) string { return v }), Managed: in.Managed,
		NATSKeys: pairs(in.NATSKeys, asJSON), ControllerKeys: pairs(in.ControllerKeys, asJSON),
		AgentKeys:  pairs(in.AgentKeys, asJSON),
		KeepConfig: in.KeepConfig,
	}
}

// pairs is m as key=value, each value as text gives it, in the order of
// the keys.
func pairs[V any](
	m map[string]V,
	text func(V) string,
) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, k+"="+text(m[k]))
	}

	return out
}

// asJSON is v, a value of a key of a config, as JSON. A value of a config
// that YAML or JSON gave is a value that JSON has.
func asJSON(
	v any,
) string {
	data, _ := json.Marshal(v)

	return string(data)
}

// fromJSON is text, a value as asJSON gives it, or the text when it is not
// JSON, which the check of the key then refuses.
func fromJSON(
	text string,
) any {
	var v any
	if json.Unmarshal([]byte(text), &v) != nil {
		return text
	}

	return v
}

// unpairs is the map of pairs, each key=value, with each value as value
// gives it, or nil for none. A value can hold =: the key ends at the first
// one.
func unpairs[V any](
	pairs []string,
	value func(string) V,
) map[string]V {
	var out map[string]V
	for _, p := range pairs {
		k, v, _ := strings.Cut(p, "=")
		if out == nil {
			out = map[string]V{}
		}
		out[k] = value(v)
	}

	return out
}

// update is in as the chain takes it.
func (in UpdateStepInput) update() UpdateInput {
	return UpdateInput{
		Components:        components(in.Components),
		Binary:            in.Binary,
		Join:              secret.Value(in.Join),
		Privileged:        in.Privileged,
		Restart:           in.Restart,
		URL:               in.URL,
		SHA256:            in.SHA256,
		Signature:         in.Signature,
		Tracing:           in.Tracing,
		TracingTLS:        in.TracingTLS,
		TracingServerName: in.TracingServerName,
		TracingCAFile:     in.TracingCAFile,
		Labels:            unpairs(in.Labels, func(v string) string { return v }),
		Managed:           in.Managed,
		NATSKeys: unpairs(
			in.NATSKeys,
			fromJSON,
		),
		ControllerKeys: unpairs(in.ControllerKeys, fromJSON),
		AgentKeys:      unpairs(in.AgentKeys, fromJSON),
		KeepConfig:     in.KeepConfig,
	}
}

// installStep installs the components of in as root.
func installStep(
	ctx context.Context,
	h behavior.Host,
	in UpdateStepInput,
) (Result, error) {
	// Each unit of the install runs in.Binary as root: it is the binary of
	// osapi, or the binary that runs this step, which osapi install gives.
	if in.Binary != Binary {
		if bin, err := executable(); err != nil || bin != in.Binary {
			return Result{}, fmt.Errorf("%w: the step installs only %s or the binary that runs it",
				behavior.ErrInvalid, Binary)
		}
	}
	l, err := chain(h)
	if err != nil {
		return Result{}, err
	}
	l.later = in.Later

	return l.Install(ctx, in.update())
}

// planStep reads each step that installStep would take for in.
func planStep(
	ctx context.Context,
	h behavior.Host,
	in PlanStepInput,
) (Result, error) {
	l, err := chain(h)
	if err != nil {
		return Result{}, err
	}
	// The plan reads no file of the trust: a state that compare did not
	// give is an error of the plan, not a read.
	l.compared = map[string]State{}
	for p, v := range unpairs(in.Trust, func(v string) State { return State(v) }) {
		l.compared[p] = v
	}

	return l.Plan(ctx, GetInput{
		Components: components(in.Components), Privileged: in.Privileged,
		Restart: in.Restart, URL: in.URL,
	})
}

// uninstallStep removes the components of in as root.
func uninstallStep(
	ctx context.Context,
	h behavior.Host,
	in UninstallStepInput,
) (Result, error) {
	l, err := chain(h)
	if err != nil {
		return Result{}, err
	}
	l.later = in.Later

	return l.Uninstall(ctx, DeleteInput{Components: components(in.Components), Purge: in.Purge})
}

// chain is the install on h as the chain of the behaviors that it
// requires, each built for h, whose privileged steps run in this process,
// with nested: the step runs as root already. The broker runs a step on a host with no
// state, which gets the local state of this host, as osapi install keeps
// it, and the machine ID that keys its records.
func chain(
	h behavior.Host,
) (*linux, error) {
	if h.FileState == nil {
		// The chain keeps the exec of h: it takes only the state of the
		// local host, so the exec of lh has no timeout of its own.
		lh, err := localHost(h.Logger, 0)
		if err != nil {
			return nil, err
		}
		h.MachineID, h.FileState, h.FileStateBucket = lh.MachineID, lh.FileState,
			lh.FileStateBucket
	}
	h.Escalator = nested{h: &h}
	required := make(map[string]any, len(requires))
	for _, r := range requires {
		p, err := behavior.Build(r, h)
		if err != nil || p == nil {
			return nil, errors.Join(err, fmt.Errorf("%s on %s: %w", r.Name(), h.Platform,
				behavior.ErrUnsupported))
		}
		required[r.Name()] = p
	}
	h.Required = required

	return chainOf(h), nil
}

// nested runs each privileged step of the chain in this process, on the
// host of the step that runs the chain, after the checks of the step. Its
// filesystem is the one of that step, which writes each path, so a step of
// the chain gets no second guard: a guard of a guard refuses the sync of a
// directory that atomicfile makes.
type nested struct {
	h *behavior.Host
}

// Escalate runs the step of the behavior on the host of n, and gives the
// JSON of its output.
func (n nested) Escalate(
	ctx context.Context,
	behaviorName string,
	stepName string,
	in any,
) ([]byte, error) {
	b := internalbehavior.Lookup(behaviorName)
	if b == nil {
		return nil, fmt.Errorf("no behavior %s", behaviorName)
	}
	step := b.PrivilegedStep(stepName)
	if step == nil {
		return nil, fmt.Errorf("the behavior %s has no privileged step %s", behaviorName,
			stepName)
	}
	data, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	// Decode makes the checks of the step, as the broker does.
	decoded, err := step.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out, err := step.Run(ctx, *n.h, decoded)
	if err != nil {
		return nil, err
	}

	return json.Marshal(out)
}

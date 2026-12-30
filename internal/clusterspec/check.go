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

package clusterspec

import (
	"context"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/validation"
)

// The rules of the config of the Cluster spec that osapi cluster validate
// reports, beside the rules of config.Validate.
const (
	// RuleCluster is the rule of the cluster file itself.
	RuleCluster = "cluster"
	// RuleSpec is the rule of a key of config that the spec does not take.
	RuleSpec = "spec"
)

// Checks are the rules of osapi cluster validate, in the order that it
// applies them: the cluster file, each key of config, then each rule of
// config.Validate on the config of each component of each host. The rule
// file is of the file on a host, so only the install on the host checks it.
var Checks = append(guide.Checks{
	{
		Rule: RuleCluster,
		Requires: "The cluster file exists, is YAML with the fields of a cluster file, one host has NATS " +
			"and one has the controller, each host has an agent, and no address is in it two times.",
		Fix: "Correct the file at the line or the host that the message names. osapi cluster apply --help " +
			"describes the file.",
	},
	{
		Rule: RuleSpec,
		Requires: "Each key of config, of the file and of a host, is a key of the component, of the type of " +
			"its key, and passes its rule. A key that can cut a host from the cluster stays in the file " +
			"of the host, and a secret is a reference, secret://<vault>/<key>. The config of a host " +
			"has only the components that the host runs.",
		Fix: "Correct or remove the key that the message names. osapi config get --key <key> shows its " +
			"type and its rule.",
	},
}, slices.DeleteFunc(slices.Clone(config.Checks), func(c guide.Check) bool {
	return c.Rule == config.RuleFile
})...)

// Problem is one rule that the config of a component of a host of the spec
// breaks, with the fields of a problem of osapi config validate.
type Problem struct {
	// Host is the address of the host.
	Host string `json:"host"`
	// Component is the component whose config breaks the rule.
	Component HostRole `json:"component"`
	Rule      string   `json:"rule"`
	// Key is the config key that breaks the rule, when the rule is about
	// one key.
	Key     string `json:"key,omitempty"`
	Message string `json:"message"`
	// Fix is how to fix it, from the check of Rule.
	Fix string `json:"fix" table:"-"`
}

// String is the problem as one line: its host, its component, then its key
// and its message.
func (p Problem) String() string {
	return "hosts: " + p.Host + ": config." + string(p.Component) + ": " +
		config.Problem{Key: p.Key, Message: p.Message}.String()
}

// The forms of a machine ID and of a SHA-256, as the patterns of their
// fields say.
var (
	hex32 = pattern.New(`^[0-9a-f]{32}$`)
	hex64 = pattern.New(`^[0-9a-f]{64}$`)
)

// resolved are the keys with a secret that a component resolves at its
// start, from a reference: the spec takes a secret only there.
var resolved = []string{"controller.client.security.bearer_token"}

// joinWrote is why the spec takes no key of the NATS connection of a
// component: its join wrote it, and the reconciler does not change it
// (osapi-io/osapi#1524).
const joinWrote = "is a key of the NATS connection, which the join wrote"

// hostKeys are the keys, as patterns, that config of the spec does not take,
// each with the reason: another value cuts a host, or each host, from the
// cluster, and then no job of the reconciler corrects it. A host keeps the
// value of its own file.
var hostKeys = []struct{ pattern, why string }{
	{"agent.nats.*", joinWrote},
	{"controller.nats.*", joinWrote},
	{"nats.server.auth.*", joinWrote},
	{"controller.join.*_file", joinWrote},
	{"controller.join.scoped", joinWrote},
	{"agent.hostname", "is the name of one host: each agent would get the same one"},
	{"*.pki.key_dir", "is where the component has its key: with a new key, no host trusts it"},
	{"nats.server.key_dir", "is where NATS has its keys: with new ones, no host connects"},
	{"nats.server.store_dir", "is where NATS has its store: a new one has no state of the cluster"},
	{"nats.server.jetstream.key_file", "is the key of the store of NATS, which no other key reads"},
	{"nats.server.tls.*", "is the TLS of NATS, whose certificate each host trusts"},
	{"nats.server.host", natsAddress},
	{"nats.server.port", natsAddress},
	{NATSURL, natsAddress},
	{"controller.api.port", "is where a person reaches the controller: url of the spec has it"},
	{"nats.server.namespace", storeName},
	{"nats.*.bucket", storeName},
	{"nats.stream.name", storeName},
	{"nats.stream.subjects", storeName},
	{"nats.audit.stream", storeName},
	{"nats.audit.subject", storeName},
	{"nats.*.storage", "does not change after NATS made the store: NATS would not start"},
	{
		"nats.*replicas",
		"is for a cluster of NATS servers, and the spec has one: NATS would not start",
	},
}

// The reasons that more than one key of hostKeys has.
const (
	natsAddress = "is where each host reaches NATS, which its join wrote"
	storeName   = "is a name in the store of NATS, which each component must have the same"
)

// NATSURL is the key of where an agent reaches NATS.
const NATSURL = "nats.server.url"

// hostKey is why the spec does not take the key name, or "" when it does.
func hostKey(
	name string,
) string {
	for _, k := range hostKeys {
		//nolint:errcheck // each pattern is of this file, and the test runs each
		if ok, _ := path.Match(k.pattern, name); ok {
			return k.why
		}
	}

	return ""
}

// HostKeys are the keys of role that the spec does not take, and whose value
// the install keeps from the file of the host.
func HostKeys(
	role HostRole,
) []string {
	var out []string
	for _, k := range config.Keys() {
		first, _, _ := strings.Cut(k.Name, ".")
		if (first == string(role) || first == string(RoleNATS)) && hostKey(k.Name) != "" {
			out = append(out, k.Name)
		}
	}

	return out
}

// Check is each rule that s breaks and that a tag cannot say, as one error
// that wraps ErrInvalid, or nil: the rules of the hosts and the binaries,
// then Problems. The rule cluster_spec of a request runs it.
func Check(
	ctx context.Context,
	s Spec,
) error {
	var problems []string
	addresses := map[string]bool{}
	machines := map[string]bool{}
	platforms := map[Platform]bool{}
	for _, b := range s.Binaries {
		if !hex64.MatchString(b.SHA256) {
			problems = append(problems, fmt.Sprintf("binaries: the SHA-256 of %s is not 64 "+
				"hex digits", b.Platform))
		}
		if platforms[b.Platform] {
			problems = append(problems, fmt.Sprintf("binaries: %s two times", b.Platform))
		}
		platforms[b.Platform] = true
	}
	for _, h := range s.Hosts {
		if addresses[h.Address] {
			problems = append(problems, fmt.Sprintf("hosts: the address %s two times", h.Address))
		}
		addresses[h.Address] = true
		problems = append(problems, agentProblems(h, machines)...)
		for _, n := range h.Enabled {
			if behavior.Lookup(n) == nil {
				problems = append(problems, fmt.Sprintf(
					"hosts: %s enables %s, which is no behavior", h.Address, n))
			}
		}
	}
	// One host has the two roles, or two hosts have one each.
	for _, role := range []HostRole{RoleController, RoleNATS} {
		if n := len(holders(s.Hosts, role)); n != 1 {
			problems = append(problems,
				fmt.Sprintf("hosts: %d hosts have the role %s, not one", n, role))
		}
	}
	problems = append(problems, s.rolloutProblems()...)
	for _, p := range s.Problems(ctx) {
		problems = append(problems, p.String())
	}
	if len(problems) == 0 {
		return nil
	}

	return fmt.Errorf("%w: %s", ErrInvalid, strings.Join(problems, "; "))
}

// rolloutProblems are the rules of the plan of s that a tag cannot say: each
// host of a batch is a host of s that a rollout stages, in one batch only, and
// a batch has each kind of gate at most one time.
func (s Spec) rolloutProblems() []string {
	if s.Rollout == nil {
		return nil
	}
	staged := map[string]bool{}
	for _, h := range s.Hosts {
		staged[h.MachineID] = h.Staged()
	}
	var problems []string
	seen := map[string]bool{}
	for i, b := range s.Rollout.Batches {
		kinds := map[GateKind]bool{}
		for _, g := range b.Gates {
			if kinds[g.Kind] {
				problems = append(problems,
					fmt.Sprintf("rollout: batch %d has the gate %s two times", i+1, g.Kind))
			}
			kinds[g.Kind] = true
		}
		for _, id := range b.Hosts {
			switch {
			case seen[id]:
				problems = append(problems,
					fmt.Sprintf("rollout: the machine ID %s is in two batches", id))
			case !staged[id]:
				problems = append(problems, fmt.Sprintf("rollout: batch %d has %s, which is not "+
					"a host of the spec with only the role agent and no remove", i+1, id))
			}
			seen[id] = true
		}
	}

	return problems
}

// agentProblems are the rules of the agent of a host that h breaks: its
// machine ID, which machines has once, its role agent, and no other role
// with remove.
func agentProblems(
	h Host,
	machines map[string]bool,
) []string {
	var problems []string
	if !hex32.MatchString(h.MachineID) {
		problems = append(problems,
			fmt.Sprintf("hosts: the machine ID of %s is not 32 hex digits", h.Address))
	}
	if machines[h.MachineID] {
		problems = append(problems,
			fmt.Sprintf("hosts: the machine ID %s two times", h.MachineID))
	}
	machines[h.MachineID] = true
	if !slices.Contains(h.Roles, RoleAgent) {
		problems = append(problems, fmt.Sprintf(
			"hosts: %s has no role agent: the reconciler works only through an agent",
			h.Address))
	}
	if h.Remove && slices.ContainsFunc(h.Roles, func(r HostRole) bool { return r != RoleAgent }) {
		problems = append(problems, fmt.Sprintf(
			"hosts: %s has remove and a role that is not agent: "+
				"the controller and NATS do the removal, so their host cannot leave", h.Address))
	}

	return problems
}

// Problems are the HostProblems of each host of s that stays in the
// cluster, with the keys that KeysOf gives it.
func (s Spec) Problems(
	ctx context.Context,
) []Problem {
	var out []Problem
	for _, h := range s.Hosts {
		if h.Remove {
			continue
		}
		out = append(out, HostProblems(ctx, h.Address, h.Roles, h.Config,
			func(r HostRole) map[string]any { return s.KeysOf(h, r) })...)
	}

	return out
}

// HostProblems are the problems of the config of the host at address with
// roles, whose own config is own and whose keys of a role keys gives: the
// config of own for a component that the host does not run, which has no
// effect, then for each component, each key that the spec does not take,
// and, when it takes each key, each rule that config.Validate finds in the
// config of the component, from the defaults and the keys. Thus the spec
// and the config files have one set of rules.
func HostProblems(
	ctx context.Context,
	address string,
	roles []HostRole,
	own Config,
	keys func(HostRole) map[string]any,
) []Problem {
	var out []Problem
	for _, role := range HostRole("").Values() {
		if len(own.Of(role)) > 0 && !slices.Contains(roles, role) {
			out = append(out, Problem{
				Host: address, Component: role, Rule: RuleSpec,
				Message: "the host does not run " + string(role) + ", so these keys have no effect",
				Fix:     Checks.Fix(RuleSpec),
			})
		}
	}
	for _, role := range roles {
		values := keys(role)
		problems := keyIssues(role, values)
		if len(problems) == 0 {
			problems = config.CheckData(ctx, fileOf(values))
		}
		for _, p := range problems {
			out = append(out, Problem{
				Host:      address,
				Component: role,
				Rule:      p.Rule,
				Key:       p.Key,
				Message:   p.Message,
				Fix:       p.Fix,
			})
		}
	}

	return out
}

// fileOf is values, keys of a config by their names, as a config file of
// YAML.
func fileOf(
	values map[string]any,
) []byte {
	root := map[string]any{}
	for name, v := range values {
		at := root
		parts := strings.Split(name, ".")
		for _, p := range parts[:len(parts)-1] {
			next, ok := at[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				at[p] = next
			}
			at = next
		}
		at[parts[len(parts)-1]] = v
	}
	//nolint:errcheck // a map of values that YAML or JSON gave encodes
	data, _ := yaml.Marshal(root)

	return data
}

// KeyProblems are the rules that the config of role breaks, each as
// config.<role>: <key> <why>: the KeyProblem of each key, a secret that is
// not a reference, a value that is not of the type of its key, and a value
// that breaks the rule of its key.
func KeyProblems(
	role HostRole,
	values map[string]any,
) []string {
	issues := keyIssues(role, values)
	if len(issues) == 0 {
		return nil
	}
	out := make([]string, 0, len(issues))
	for _, p := range issues {
		out = append(out, fmt.Sprintf("config.%s: %s", role, p))
	}

	return out
}

// keyIssues are the problems of KeyProblems, each of the rule spec.
func keyIssues(
	role HostRole,
	values map[string]any,
) []config.Problem {
	keys := keysByName()
	names := make([]string, 0, len(values))
	for n := range values {
		names = append(names, n)
	}
	sort.Strings(names)
	var problems []config.Problem
	v := validation.Instance()
	add := func(name, why string) {
		problems = append(problems, config.Problem{
			Rule: RuleSpec, Key: name, Message: why, Fix: Checks.Fix(RuleSpec),
		})
	}
	for _, n := range names {
		if why := keyProblem(role, n, keys); why != "" {
			add(n, why)

			continue
		}
		k := keys[n]
		ref, _ := values[n].(string)
		switch value, err := k.Decode(values[n]); {
		case k.Secret && !strings.HasPrefix(ref, "secret://"):
			add(n, "is a secret: give a reference, secret://<vault>/<key>")
		case k.Secret:
		case err != nil:
			add(n, "is not of the type "+k.Type)
		case problemOf(value) != "":
			// A value whose type says what is wrong, such as a map of
			// resource directives, tells it.
			add(n, "breaks a rule: "+problemOf(value))
		case k.Validate != "" && v.Var(value, k.Validate) != nil:
			add(n, "breaks the rule "+k.Validate)
		}
	}

	return problems
}

// KeyProblem is why the config of role does not take the key name, or ""
// when it takes it. It reads only the name, so a rule of a request has it.
func KeyProblem(
	role HostRole,
	name string,
) string {
	return keyProblem(role, name, keysByName())
}

// keyProblem is KeyProblem with keys, the keys of osapi by their names: a
// key that is not of the component, a key of hostKeys, and a secret that no
// component resolves.
func keyProblem(
	role HostRole,
	name string,
	keys map[string]config.Key,
) string {
	k, ok := keys[name]
	first, _, _ := strings.Cut(name, ".")
	switch {
	case !ok:
		return "is no key of osapi: osapi config list has the keys"
	case !slices.Contains(sections[role], first):
		return "is not a key of the " + string(role)
	case hostKey(name) != "":
		return hostKey(name)
	case k.Secret && !slices.Contains(resolved, name):
		return "is a secret, which a component resolves only in " + strings.Join(resolved, ", ")
	}

	return ""
}

// sections are the sections of the config that the file of each component
// has: its own, NATS, the telemetry, the crypto and debug, and for the
// agent the settings of the behaviors.
var sections = map[HostRole][]string{
	RoleNATS:       shared,
	RoleController: append([]string{string(RoleController)}, shared...),
	RoleAgent:      append([]string{string(RoleAgent), "behaviors"}, shared...),
}

// shared are the sections of the config that the file of each component has.
var shared = []string{string(RoleNATS), "telemetry", "crypto", "debug"}

// keysByName are the keys of osapi by their names.
func keysByName() map[string]config.Key {
	keys := map[string]config.Key{}
	for _, k := range config.Keys() {
		keys[k.Name] = k
	}

	return keys
}

// problemOf is what the type of v says is wrong with v, or "" for a value
// whose type does not say, such as a text.
func problemOf(
	v any,
) string {
	if p, ok := v.(interface{ Problem() string }); ok {
		return p.Problem()
	}

	return ""
}

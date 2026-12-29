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
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/validation"
)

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
// that wraps ErrInvalid, or nil. The rule cluster_spec of a request runs it.
func Check(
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
		for _, p := range h.Config.Problems() {
			problems = append(problems, fmt.Sprintf("hosts: %s: %s", h.Address, p))
		}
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
	problems = append(problems, s.Config.Problems()...)
	if len(problems) == 0 {
		return nil
	}

	return fmt.Errorf("%w: %s", ErrInvalid, strings.Join(problems, "; "))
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

// Problems are the KeyProblems of the keys of each component of c.
func (c Config) Problems() []string {
	return slices.Concat(
		KeyProblems(RoleNATS, c.NATS),
		KeyProblems(RoleController, c.Controller),
		KeyProblems(RoleAgent, c.Agent),
	)
}

// KeyProblems are the rules that the config of role breaks: the KeyProblem
// of each key, a secret that is not a reference, a value that is not of the
// type of its key, and a value that breaks the rule of its key.
func KeyProblems(
	role HostRole,
	values map[string]any,
) []string {
	keys := keysByName()
	names := make([]string, 0, len(values))
	for n := range values {
		names = append(names, n)
	}
	sort.Strings(names)
	var problems []string
	v := validation.Instance()
	for _, n := range names {
		at := fmt.Sprintf("config.%s: %s", role, n)
		if why := keyProblem(role, n, keys); why != "" {
			problems = append(problems, at+" "+why)
			continue
		}
		k := keys[n]
		ref, _ := values[n].(string)
		switch value, err := k.Decode(values[n]); {
		case k.Secret && !strings.HasPrefix(ref, "secret://"):
			problems = append(problems,
				at+" is a secret: give a reference, secret://<vault>/<key>")
		case k.Secret:
		case err != nil:
			problems = append(problems, at+" is not of the type "+k.Type)
		case k.Validate != "" && v.Var(value, k.Validate) != nil:
			problems = append(problems, at+" breaks the rule "+k.Validate)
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

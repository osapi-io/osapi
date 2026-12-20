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

// natsConnection are the keys of the NATS connection of a component, which
// its join wrote. The reconciler does not change them (osapi-io/osapi#1524).
var natsConnection = []string{"agent.nats.", "controller.nats.", "nats.server.auth."}

// Check is each rule that s breaks and that a tag cannot say, as one error
// that wraps ErrInvalid, or nil.
func Check(
	s Spec,
) error {
	var problems []string
	addresses := map[string]bool{}
	machines := map[string]bool{}
	var controllers, servers []string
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
		if slices.Contains(h.Roles, RoleController) {
			controllers = append(controllers, h.Address)
		}
		if slices.Contains(h.Roles, RoleNATS) {
			servers = append(servers, h.Address)
		}
		for _, n := range h.Enabled {
			if behavior.Lookup(n) == nil {
				problems = append(problems, fmt.Sprintf(
					"hosts: %s enables %s, which is no behavior", h.Address, n))
			}
		}
	}
	if len(controllers) != 1 {
		problems = append(problems,
			fmt.Sprintf("hosts: %d hosts have the role controller, not one", len(controllers)))
	}
	if len(servers) != 1 {
		problems = append(problems,
			fmt.Sprintf("hosts: %d hosts have the role nats, not one", len(servers)))
	}
	// Nothing moves the controller to another host until osapi-io/osapi#1991
	// is built.
	if len(controllers) == 1 && len(servers) == 1 && controllers[0] != servers[0] {
		problems = append(problems, fmt.Sprintf(
			"hosts: %s has the role controller and %s has the role nats: give both to one host",
			controllers[0], servers[0]))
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

// KeyProblems are the rules that the config of role breaks: a key that is
// not of the component, a key of a list or a map, a key of its NATS
// connection, a secret that is not a reference, and a value that breaks
// the rule of its key.
func KeyProblems(
	role HostRole,
	values map[string]string,
) []string {
	keys := map[string]config.Key{}
	for _, k := range config.Keys() {
		keys[k.Name] = k
	}
	names := make([]string, 0, len(values))
	for n := range values {
		names = append(names, n)
	}
	sort.Strings(names)
	var problems []string
	v := validation.Instance()
	for _, n := range names {
		at := fmt.Sprintf("config.%s: %s", role, n)
		k, ok := keys[n]
		first, _, _ := strings.Cut(n, ".")
		switch {
		case !ok:
			problems = append(problems, at+" is no key of osapi: osapi config list has the keys")
		case first != string(role) && first != "nats" && first != "telemetry":
			problems = append(problems, at+" is not a key of the "+string(role))
		case k.Type == "list" || k.Type == "map":
			problems = append(problems, at+" holds a "+k.Type+", which the spec does not take")
		case slices.ContainsFunc(natsConnection, func(p string) bool {
			return strings.HasPrefix(n, p)
		}):
			problems = append(problems, at+" is a key of the NATS connection, which the join wrote")
		case k.Secret && !slices.Contains(resolved, n):
			problems = append(problems, at+" is a secret, which a component resolves only in "+
				strings.Join(resolved, ", "))
		case k.Secret:
			if !strings.HasPrefix(values[n], "secret://") {
				problems = append(problems,
					at+" is a secret: give a reference, secret://<vault>/<key>")
			}
		default:
			value, err := k.FromText(values[n])
			if err != nil {
				problems = append(problems, at+" is not of the type "+k.Type)
			} else if k.Validate != "" && v.Var(value, k.Validate) != nil {
				problems = append(problems, at+" breaks the rule "+k.Validate)
			}
		}
	}

	return problems
}

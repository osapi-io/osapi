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

package securitypolicy

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/family"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
)

// Access is what a rule of the model lets the agent do.
type Access string

const (
	// Read is a read of a path, and of each path below it.
	Read Access = "read"
	// Write is a write of a path, and of each path below it.
	Write Access = "write"
	// Run is a run of a program, by its name.
	Run Access = "run"
	// Connect is a connection to a Unix socket, by its path.
	Connect Access = "connect"
	// Network is a socket of a family: tcp, udp or netlink.
	Network Access = "network"
)

// AnyProgram is the target of Run for a behavior that runs a program that
// its caller names, such as command exec.
const AnyProgram = "*"

// Rule is one rule of the model: an access, its target, and the
// declaration that it comes from.
type Rule struct {
	Access Access
	Target string
	From   string
}

// Agent are the files of the agent that the install makes: its config, its
// state and the socket of the broker. The install gives them, so that this
// package does not hold a second copy of its paths.
type Agent struct {
	Config string
	State  string
	Socket string
}

// The platforms of each policy: SELinux enforces by default on the RHEL
// family, Fedora and SUSE, and AppArmor on the Debian family.
var (
	selinuxFamilies  = []behavior.PlatformName{family.RHEL, family.Fedora, family.SUSE}
	apparmorFamilies = []behavior.PlatformName{family.Debian}
)

// secretPaths are paths that a collector looks at but that the policy of
// the agent never lets it read. Only root can read them, and the agent
// does not run as root.
var secretPaths = []string{"/etc/shadow", "/etc/gshadow"}

// collectorPlatform is the platform of the Reads of a collector for a host
// of platform. gohai lists the reads of the Debian and the RHEL families
// only. A host of SUSE or Fedora reads as the RHEL family does.
func collectorPlatform(
	platform behavior.PlatformName,
) string {
	if platform == family.Debian {
		return family.Debian
	}

	return family.RHEL
}

// Model is what the agent does on a host of platform, from the declarations:
// the reads and commands of each collector, the programs that each behavior
// runs as the agent, and the files of the agent. Each rule is there once,
// sorted by access and target.
func Model(
	behaviors []*behavior.Behavior,
	specs []collectors.Spec,
	agent Agent,
	platform behavior.PlatformName,
) []Rule {
	var rules []Rule
	add := func(a Access, target, from string) {
		if slices.Contains(secretPaths, target) {
			return
		}
		if slices.ContainsFunc(
			rules,
			func(r Rule) bool { return r.Access == a && r.Target == target },
		) {
			return
		}
		rules = append(rules, Rule{Access: a, Target: target, From: from})
	}
	add(Read, agent.Config, "the config of the agent")
	add(Write, agent.State, "the state of the agent")
	add(Connect, agent.Socket, "the socket of the root broker")
	add(Network, "tcp", "the NATS server")
	add(Network, "udp", "the name of the NATS server")
	add(Network, "netlink", "the interfaces of the host")
	for _, s := range specs {
		for _, r := range s.Reads {
			if r.Platform != collectorPlatform(platform) {
				continue
			}
			for _, f := range r.Files {
				add(Read, f, "collector "+s.Name)
			}
			for _, c := range r.Commands {
				add(Run, strings.Fields(c)[0], "collector "+s.Name)
			}
		}
	}
	for _, b := range behaviors {
		_, runs := b.Programs(platform)
		for _, p := range runs {
			add(Run, path.Base(p), "behavior "+b.Name)
		}
	}
	slices.SortFunc(rules, func(a, b Rule) int {
		return cmp.Or(cmp.Compare(a.Access, b.Access), cmp.Compare(a.Target, b.Target))
	})

	return rules
}

// models is the union of the model of each platform of platforms.
func models(
	behaviors []*behavior.Behavior,
	specs []collectors.Spec,
	agent Agent,
	platforms []behavior.PlatformName,
) []Rule {
	var all []Rule
	for _, p := range platforms {
		for _, r := range Model(behaviors, specs, agent, p) {
			if !slices.ContainsFunc(
				all,
				func(o Rule) bool { return o.Access == r.Access && o.Target == r.Target },
			) {
				all = append(all, r)
			}
		}
	}
	slices.SortFunc(all, func(a, b Rule) int {
		return cmp.Or(cmp.Compare(a.Access, b.Access), cmp.Compare(a.Target, b.Target))
	})

	return all
}

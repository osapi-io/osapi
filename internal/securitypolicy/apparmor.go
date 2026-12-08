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
	"fmt"
	"slices"
	"strings"
)

// Profile is the name of the AppArmor profile of the agent. The unit of the
// agent names it with AppArmorProfile=.
const Profile = "osapi-agent"

// binDirs are the directories where a program that the agent runs by name
// can be, as an AppArmor alternation.
const binDirs = "/{,usr/,usr/local/}{,s}bin/"

// apparmorNetwork are the network rules of each family of Network.
var apparmorNetwork = map[string][]string{
	"tcp":     {"network inet stream,", "network inet6 stream,"},
	"udp":     {"network inet dgram,", "network inet6 dgram,"},
	"netlink": {"network netlink raw,"},
}

// apparmorPath is p in a profile: /proc is @{PROC}, and the /proc/self of
// the agent is its own pid.
func apparmorPath(
	p string,
) string {
	switch {
	case p == "/proc/self" || strings.HasPrefix(p, "/proc/self/"):
		return "@{PROC}/@{pid}" + strings.TrimPrefix(p, "/proc/self")
	case p == "/proc" || strings.HasPrefix(p, "/proc/"):
		return "@{PROC}" + strings.TrimPrefix(p, "/proc")
	}

	return p
}

// apparmorAgent are the rules of the profile of the agent for rules, and
// the rules that it wrote.
func apparmorAgent(
	rules []Rule,
) ([]string, []Rule, error) {
	var lines []string
	var wrote []Rule
	for _, r := range rules {
		if r.Access == Run && r.Target == AnyProgram {
			// A child of the agent stays in the profile, so the profile
			// still limits what it reads and writes.
			lines = appendNew(lines, "/** ix,")
			wrote = append(wrote, r)

			continue
		}
		if strings.ContainsAny(r.Target, " \"{}[]*?^,") {
			return nil, nil, fmt.Errorf(
				"%s %s cannot be a path of the AppArmor profile",
				r.Access,
				r.Target,
			)
		}
		var add []string
		switch r.Access {
		case Read:
			add = []string{apparmorPath(r.Target) + "{,/**} r,"}
		case Write:
			add = []string{apparmorPath(r.Target) + "{,/**} rwk,"}
		case Run:
			add = []string{binDirs + r.Target + " ix,"}
		case Connect:
			add = []string{r.Target + " rw,"}
		case Network:
			n, ok := apparmorNetwork[r.Target]
			if !ok {
				return nil, nil, fmt.Errorf(
					"network %s has no AppArmor rule in securitypolicy",
					r.Target,
				)
			}
			add = n
		default:
			return nil, nil, fmt.Errorf("%s has no AppArmor rule in securitypolicy", r.Access)
		}
		lines = appendNew(lines, add...)
		wrote = append(wrote, r)
	}
	slices.Sort(lines)

	return lines, wrote, nil
}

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

package behavior

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/pattern"
)

// Confinement is the SELinux domain and the AppArmor profile of the
// transient unit of a declared call or of a privileged step.
// internal/securitypolicy writes them from what the call or the step
// declares: the files that it writes, the programs that it runs and its
// capabilities. The calls of a behavior that run one program share them.
type Confinement struct {
	// Domain is the SELinux type of the unit, such as
	// osapi_call_ntp_systemctl_t, or the domain of a program that has its
	// own, such as rpm_t for dnf.
	Domain string
	// Profile is the AppArmor profile of the unit, such as
	// osapi-call-ntp-systemctl.
	Profile string
	// Own marks the domain of a program that has its own, OwnDomain: the
	// unit sets no SELinux context, and systemd runs the program through
	// the transition of the policy of the host.
	Own bool
}

// The characters that a name of a domain and of a profile cannot hold.
var (
	domainChars  = pattern.New(`[^a-z0-9]`)
	profileChars = pattern.New(`[^a-z0-9._-]`)
)

// ownDomains are the SELinux domains of the programs that have their own:
// the policy of the host changes the domain to it when the program runs.
// The deny list of osapi does not apply in such a domain.
var ownDomains = map[string]string{
	"chpasswd": passwdDomain,
	"dnf":      rpmDomain,
	docker:     "container_runtime_t",
	"passwd":   passwdDomain,
	"rpm":      rpmDomain,
	"zypper":   rpmDomain,
}

// The domains and the program of ownDomains that more than one entry has.
const (
	passwdDomain = "passwd_t"
	rpmDomain    = "rpm_t"
	docker       = "docker"
)

// OwnDomain is the SELinux domain that program, by its name or its path,
// has of its own, or "".
func OwnDomain(
	program string,
) string {
	return ownDomains[path.Base(program)]
}

// OwnPrograms are the programs that have their own SELinux domain, sorted.
func OwnPrograms() []string {
	return slices.Sorted(maps.Keys(ownDomains))
}

// confinement is the confinement osapi_<kind>_<owner>_<name>_t and
// osapi-<kind>-<owner>-<name>. Each character of a domain that is not a
// lowercase letter or a digit is _.
func confinement(
	kind string,
	owner string,
	name string,
) Confinement {
	domain := func(s string) string { return domainChars.ReplaceAllString(strings.ToLower(s), "_") }
	profile := func(s string) string {
		return profileChars.ReplaceAllString(strings.ToLower(s), "-")
	}

	return Confinement{
		Domain:  "osapi_" + kind + "_" + domain(owner) + "_" + domain(name) + "_t",
		Profile: "osapi-" + kind + "-" + profile(owner) + "-" + profile(name),
	}
}

// ConfinementOf is the confinement of a call of the behavior owner that runs
// program: osapi_call_<owner>_<program>_t and osapi-call-<owner>-<program>.
// A program that has its own SELinux domain, OwnDomain, keeps it.
func ConfinementOf(
	owner string,
	program string,
) Confinement {
	c := confinement("call", owner, program)
	if own := OwnDomain(program); own != "" {
		c.Domain, c.Own = own, true
	}

	return c
}

// StepConfinementOf is the confinement of the privileged step of the
// behavior owner: osapi_step_<owner>_<step>_t and
// osapi-step-<owner>-<step>.
func StepConfinementOf(
	owner string,
	step string,
) Confinement {
	return confinement("step", owner, step)
}

// Unit are the properties that run a unit in the confinement: its SELinux
// context and its AppArmor profile. systemd takes the context of a
// transient unit as a string, with no - to ignore a failure: a host with
// no SELinux does not use it, and the install loads the domain on a host
// with SELinux. A domain of a program of its own has no context: systemd
// runs the program, and the policy of the host changes its domain. The -
// of the profile lets the unit start on a host whose AppArmor does not
// have it, as the unit of the agent does.
func (c Confinement) Unit() []string {
	var lines []string
	if !c.Own {
		lines = append(lines, "SELinuxContext=system_u:system_r:"+c.Domain+":s0")
	}

	return append(lines, "AppArmorProfile=-"+c.Profile)
}

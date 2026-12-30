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
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/pattern"
)

// Confinement is the SELinux domain and the AppArmor profile of the
// transient unit of a declared call. internal/securitypolicy writes them
// from what the calls of the behavior that run the program declare: the
// files that they write, the program and its capabilities. The calls of a
// behavior that run one program share them.
type Confinement struct {
	// Domain is the SELinux type of the unit, such as
	// osapi_call_ntp_systemctl_t.
	Domain string
	// Profile is the AppArmor profile of the unit, such as
	// osapi-call-ntp-systemctl.
	Profile string
}

// The characters that a name of a domain and of a profile cannot hold.
var (
	domainChars  = pattern.New(`[^a-z0-9]`)
	profileChars = pattern.New(`[^a-z0-9._-]`)
)

// ConfinementOf is the confinement of a call of the behavior owner that runs
// program: osapi_call_<owner>_<program>_t and osapi-call-<owner>-<program>.
// Each character of a domain that is not a lowercase letter or a digit is _.
func ConfinementOf(
	owner string,
	program string,
) Confinement {
	domain := func(s string) string { return domainChars.ReplaceAllString(strings.ToLower(s), "_") }
	profile := func(s string) string {
		return profileChars.ReplaceAllString(strings.ToLower(s), "-")
	}

	return Confinement{
		Domain:  "osapi_call_" + domain(owner) + "_" + domain(program) + "_t",
		Profile: "osapi-call-" + profile(owner) + "-" + profile(program),
	}
}

// Confines reports whether the policy confines the unit of the call c of b
// in a domain and a profile of its own. A call that is RootEquivalent, or
// that writes each file with Writes("*") or Relaxes(ProtectSystem), gets
// none: it can do what root does by design, so a domain gives it no new
// limit. install and package are such.
func (b *Behavior) Confines(
	c *RootCall,
) bool {
	return !c.RootEq && !slices.Contains(c.WritePaths, "*") &&
		!slices.Contains(slices.Concat(b.Relaxed, c.Relaxed), ProtectSystem)
}

// Unit are the properties that run a unit in the confinement: its SELinux
// context and its AppArmor profile. systemd takes the context of a
// transient unit as a string, with no - to ignore a failure: a host with
// no SELinux does not use it, and the install loads the domain on a host
// with SELinux. The - of the profile lets the unit start on a host whose
// AppArmor does not have it, as the unit of the agent does.
func (c Confinement) Unit() []string {
	return []string{
		"SELinuxContext=system_u:system_r:" + c.Domain + ":s0",
		"AppArmorProfile=-" + c.Profile,
	}
}

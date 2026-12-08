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
	"strings"

	"github.com/avfs/avfs"
)

// The files that tell whether SELinux is enabled, whether it enforces, and
// whether the module of osapi is loaded. semodule -i keeps a module of
// priority 400 in the store of the policy that the config of SELinux names.
const (
	enforceFile = "/sys/fs/selinux/enforce"
	configFile  = "/etc/selinux/config"
	moduleStore = "/var/lib/selinux/%s/active/modules/400/" + Module
)

// The modes of SELinux on a host.
const (
	// Absent is a host with no SELinux enabled, such as a Debian host.
	Absent = "absent"
	// Enforcing is a host where SELinux refuses what its policy denies.
	Enforcing = "enforcing"
	// Permissive is a host where SELinux only logs what its policy denies.
	Permissive = "permissive"
)

// Mode is the mode of SELinux on the host of fs. The kernel mounts
// selinuxfs only when SELinux is enabled.
func Mode(
	fs avfs.VFS,
) string {
	data, err := fs.ReadFile(enforceFile)
	switch {
	case err != nil:
		return Absent
	case strings.TrimSpace(string(data)) == "1":
		return Enforcing
	default:
		return Permissive
	}
}

// Loaded is whether the store of the policy of the host of fs has the
// module of osapi. It reads the store as root.
func Loaded(
	fs avfs.VFS,
) (bool, error) {
	data, err := fs.ReadFile(configFile)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", configFile, err)
	}
	policy := "targeted"
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "SELINUXTYPE="); ok {
			policy = strings.TrimSpace(v)
		}
	}
	_, err = fs.Stat(fmt.Sprintf(moduleStore, policy))

	return err == nil, nil
}

// The files that tell whether AppArmor is enabled, and which profiles the
// kernel has. Each line of profilesFile is a profile and its mode, such as
// "osapi-agent (complain)".
const (
	apparmorEnabled = "/sys/module/apparmor/parameters/enabled"
	profilesFile    = "/sys/kernel/security/apparmor/profiles"
)

// AppArmorEnabled is whether AppArmor is enabled on the host of fs.
func AppArmorEnabled(
	fs avfs.VFS,
) bool {
	data, err := fs.ReadFile(apparmorEnabled)

	return err == nil && strings.TrimSpace(string(data)) == "Y"
}

// ProfileLoaded is whether the kernel of the host of fs has the AppArmor
// profile of the agent. It reads the profiles as root.
func ProfileLoaded(
	fs avfs.VFS,
) (bool, error) {
	data, err := fs.ReadFile(profilesFile)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", profilesFile, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, Profile+" (") {
			return true, nil
		}
	}

	return false, nil
}

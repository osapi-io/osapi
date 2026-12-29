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

package sysctl

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

// Name is the name of the behavior, which its privileged steps name.
const Name = "sysctl"

// coreDumpPattern is the key of the program that the kernel runs as root
// for a core dump.
const coreDumpPattern = "kernel.core_pattern"

// refused are the kernel parameters that the steps refuse to set, as
// path.Match patterns: each makes the kernel run a program as root, or
// weakens a defense that the host relies on. This is a second defense, not
// what makes the behavior safe: sysctl is root equivalent.
var refused = []string{
	coreDumpPattern, "kernel.modprobe", "kernel.usermodehelper.*",
	"kernel.poweroff_cmd", "kernel.hotplug", "fs.binfmt_misc.*",
	"kernel.yama.ptrace_scope", "kernel.randomize_va_space", "vm.mmap_min_addr",
	"fs.protected_*", "fs.suid_dumpable",
}

// stepKey is a kernel parameter name, as the steps check it as root.
const stepKey = `[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}`

// stepValue is a value of a kernel parameter, as the steps check it as
// root. It holds no slash, so a value cannot name a path.
const stepValue = `[A-Za-z0-9_][A-Za-z0-9_. \t]{0,63}`

// BeforePrefix starts the line of a conf file that keeps the value of the
// kernel from before osapi first set the key. sysctl reads the line as a
// comment.
const BeforePrefix = "# Before: "

// confKey and confValue are stepKey and stepValue, for the check of a conf
// file.
var (
	confKey   = pattern.New(`\A` + stepKey + `\z`)
	confValue = pattern.New(`\A` + stepValue + `\z`)
)

// ApplyInput is the input of the apply step.
type ApplyInput struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ReloadInput is the input of the reload step, which has none.
type ReloadInput struct{}

// steps are the privileged steps of sysctl: the managedfile steps for its
// conf files, with a check of the parameter in the file, apply, which sets
// one parameter, and reload, which sets each parameter from the files again.
func steps() []behavior.Option {
	return append(managedfile.StepsChecked(true, checkConf, DefaultDir+"/"+rescue.SysctlFiles),
		behavior.Privileged("apply", applyStep).
			Describe("Set one kernel parameter with sysctl -w").
			Arg("key", stepKey).
			Arg("value", stepValue).
			Refuses(refused...).
			Runs("sysctl").
			Needs(applyCaps...).
			WritesNothing().
			RootEquivalent(),
		behavior.Privileged("reload", reloadStep).
			Describe("Set each kernel parameter from the files again with sysctl --system").
			Runs("sysctl").
			Needs(sysctlCaps...).
			// sysctl --system sets vm.mmap_min_addr, which needs
			// CAP_SYS_RAWIO, and PrivateDevices=yes takes that capability
			// from the unit. The other steps keep the private /dev.
			Relaxes(behavior.PrivateDevices).
			WritesNothing().
			RootEquivalent(),
	)
}

// sysctlCaps are the capabilities that the kernel checks, past root's
// ownership of /proc/sys, before it sets some parameters: such as
// kernel.kptr_restrict, kernel.yama.ptrace_scope, vm.mmap_min_addr, the
// parameters of a network namespace, and those of AppArmor. sysctl --system
// sets each parameter of the files of the host, and fails when one fails.
var sysctlCaps = []string{
	"CAP_SYS_ADMIN", "CAP_SYS_PTRACE", "CAP_SYS_RAWIO", "CAP_NET_ADMIN", "CAP_MAC_ADMIN",
}

// applyCaps are the capabilities of the apply step. It refuses
// kernel.yama.ptrace_scope and vm.mmap_min_addr, so it does not need
// CAP_SYS_PTRACE or CAP_SYS_RAWIO, which only reload needs.
var applyCaps = []string{"CAP_SYS_ADMIN", "CAP_NET_ADMIN", "CAP_MAC_ADMIN"}

// errRefused is the error of a parameter that the steps refuse.
var errRefused = errors.New("the privileged step refuses this kernel parameter")

// checkRefused reports a key that a pattern of refused matches.
func checkRefused(
	key string,
) error {
	for _, r := range refused {
		// A pattern that does not parse refuses the key: refused is a deny
		// list, so an error must not let a key through.
		if ok, err := path.Match(r, key); ok || err != nil {
			return fmt.Errorf("%s: %w", key, errRefused)
		}
	}

	return nil
}

// parseBefore is the value of the "# Before:" line of a conf file of osapi,
// with its fields joined by one space. A file with no such line gives "".
func parseBefore(
	conf []byte,
) string {
	for _, line := range strings.Split(string(conf), "\n") {
		if v, ok := strings.CutPrefix(line, BeforePrefix); ok {
			return strings.Join(strings.Fields(v), " ")
		}
	}

	return ""
}

// checkConf checks, as root, the parameter of a conf file that the write
// step writes: one key = value line, with the key and the value that the
// apply step allows, and a key that the steps do not refuse. A "# Before:"
// line with a value that the apply step allows can come first.
func checkConf(
	in managedfile.WriteInput,
) error {
	line := strings.TrimSuffix(string(in.Content), "\n")
	if first, rest, ok := strings.Cut(line, "\n"); ok {
		before, isBefore := strings.CutPrefix(first, BeforePrefix)
		if !isBefore || !confValue.MatchString(before) {
			return errors.New("a conf file of sysctl is one key = value line, " +
				"after one # Before: line")
		}
		line = rest
	}
	key, value, ok := strings.Cut(line, " = ")
	if !ok || strings.Contains(line, "\n") {
		return errors.New("a conf file of sysctl is one key = value line")
	}
	if !confKey.MatchString(key) {
		return fmt.Errorf("the key %q is not a kernel parameter name", key)
	}
	if !confValue.MatchString(value) {
		return fmt.Errorf("the value of %s is not a value that the apply step allows", key)
	}

	return checkRefused(key)
}

// applyStep sets one kernel parameter, as root. A parameter that the kernel
// does not have right now is not an error: -e skips it. Its file sets it
// only when sysctl --system or systemd-sysctl runs with the module loaded,
// and systemd sets a key of a network interface when the interface appears.
func applyStep(
	ctx context.Context,
	h behavior.Host,
	in ApplyInput,
) (struct{}, error) {
	_, err := h.Exec.RunCmd(ctx, "sysctl", []string{"-e", "-w", in.Key + "=" + in.Value})

	return struct{}{}, err
}

// reloadStep sets each kernel parameter from the files again, as root.
func reloadStep(
	ctx context.Context,
	h behavior.Host,
	_ ReloadInput,
) (struct{}, error) {
	_, err := h.Exec.RunCmd(ctx, "sysctl", []string{"--system"})

	return struct{}{}, err
}

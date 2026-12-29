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

package privileged

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"syscall"
	"time"
)

// filePrefix is the prefix of a standard stream of a unit that is a file.
const filePrefix = "file:"

// UnitProperties is the name and the D-Bus properties of the transient
// unit that argv describes, in the syntax of UnitArgv: --unit=,
// --service-type=, a --property= for each setting, then -- and the
// command. It converts each setting as systemd-run does, and refuses a
// setting that it does not know, so a new setting of a unit fails in the
// tests, not on a host.
func UnitProperties(
	argv []string,
) (string, []Property, error) {
	end := slices.Index(argv, "--")
	if end < 0 || end == len(argv)-1 {
		return "", nil, fmt.Errorf("the unit has no command: %q", argv)
	}
	cmd := argv[end+1:]
	unit := ""
	// systemd removes a unit when it ends, also when it failed, so no unit
	// stays when the broker does not release it (CollectMode, systemd 236).
	// Each exit code is a success to systemd, so a unit that exits with a
	// code that is not 0 stays, by RemainAfterExit, until the broker read
	// its exit and released it (SuccessExitStatus, systemd 236). Only a
	// unit that a signal or its RuntimeMaxSec ended fails, and goes at once.
	props := []Property{
		{Name: "Description", Value: strings.Join(cmd, " ")},
		{Name: "RemainAfterExit", Value: true},
		{Name: "CollectMode", Value: "inactive-or-failed"},
		{Name: "SuccessExitStatus", Value: exitStatusSet{Status: exitCodes(), Signal: []int32{}}},
	}
	for _, a := range argv[:end] {
		switch {
		case strings.HasPrefix(a, "--unit="):
			unit = strings.TrimPrefix(a, "--unit=")
		case strings.HasPrefix(a, "--service-type="):
			props = append(props, Property{
				Name:  "Type",
				Value: strings.TrimPrefix(a, "--service-type="),
			})
		case strings.HasPrefix(a, "--property="):
			p, err := unitProperty(strings.TrimPrefix(a, "--property="))
			if err != nil {
				return "", nil, err
			}
			props = append(props, p)
		default:
			return "", nil, fmt.Errorf("the unit has an option that the broker does "+
				"not know: %q", a)
		}
	}
	if unit == "" {
		return "", nil, fmt.Errorf("the unit has no name: %q", argv)
	}
	// systemd expands $ in the argv of ExecStart, and $$ is a $ to it. Thus
	// the process gets the argv that the broker approved.
	args := make([]string, len(cmd))
	for i, arg := range cmd {
		args[i] = strings.ReplaceAll(arg, "$", "$$")
	}
	exec := []execCommand{{Path: cmd[0], Argv: args, IgnoreFailure: false}}

	return unit, append(props, Property{Name: "ExecStart", Value: exec}), nil
}

// exitStatusSet is SuccessExitStatus, the signature (aiai): the exit codes
// and the signals that systemd takes as a success.
type exitStatusSet struct {
	Status []int32
	Signal []int32
}

// exitCodes is each exit code but 0, which is a success already: 1 to 255.
func exitCodes() []int32 {
	codes := make([]int32, 0, 255)
	for c := int32(1); c <= 255; c++ {
		codes = append(codes, c)
	}

	return codes
}

// execCommand is one command of ExecStart, the signature (sasb).
type execCommand struct {
	Path          string
	Argv          []string
	IgnoreFailure bool
}

// pathMount is one mount of BindPaths or BindReadOnlyPaths, the signature
// (ssbt).
type pathMount struct {
	Source        string
	Destination   string
	IgnoreMissing bool
	Flags         uint64
}

// tmpfsMount is one mount of TemporaryFileSystem, the signature (ss).
type tmpfsMount struct {
	Path    string
	Options string
}

// families is RestrictAddressFamilies or SystemCallFilter, the signature
// (bas): an allow list, or a deny list when Allow is false.
type families struct {
	Allow    bool
	Families []string
}

// msRec is MS_REC, the flag of a bind mount that includes the mounts below
// its source.
const msRec = 16384

// The settings that UnitProperties converts, by the type of their value.
var (
	boolSettings = []string{
		"DynamicUser", "NoNewPrivileges", "PrivateDevices", "PrivateTmp",
		"ProtectControlGroups", "ProtectKernelModules", "ProtectKernelTunables",
	}
	stringSettings = []string{"ProtectHome", "ProtectSystem", "User"}
	listSettings   = []string{
		"Environment", "InaccessiblePaths", "ReadOnlyPaths", "ReadWritePaths",
	}
	fileSettings = map[string]struct{ prefix, name string }{
		"StandardInput":  {filePrefix, "StandardInputFile"},
		"StandardOutput": {filePrefix, "StandardOutputFile"},
		"StandardError":  {filePrefix, "StandardErrorFile"},
	}
)

// unitProperty is the D-Bus property of one setting, key=value.
func unitProperty(
	setting string,
) (Property, error) {
	key, value, ok := strings.Cut(setting, "=")
	if !ok {
		return Property{}, fmt.Errorf("the setting %q has no value", setting)
	}
	bad := func(err error) (Property, error) {
		return Property{}, fmt.Errorf("the setting %s: %w", key, err)
	}
	switch {
	case slices.Contains(boolSettings, key):
		b, err := parseBool(value)
		if err != nil {
			return bad(err)
		}

		return Property{Name: key, Value: b}, nil
	case slices.Contains(stringSettings, key):
		return Property{Name: key, Value: value}, nil
	case slices.Contains(listSettings, key):
		return Property{Name: key, Value: words(value)}, nil
	case key == "CapabilityBoundingSet" || key == "AmbientCapabilities":
		mask, err := capabilityMask(value)
		if err != nil {
			return bad(err)
		}

		return Property{Name: key, Value: mask}, nil
	case key == "RestrictAddressFamilies" || key == "SystemCallFilter":
		return Property{Name: key, Value: addressFamilies(value)}, nil
	case key == "SystemCallErrorNumber":
		// The units name only EPERM, which is 1 on each architecture of Linux.
		if value != "EPERM" {
			return bad(fmt.Errorf("%q is not EPERM", value))
		}

		return Property{Name: key, Value: int32(syscall.EPERM)}, nil
	case key == "TemporaryFileSystem":
		var mounts []tmpfsMount
		for _, w := range words(value) {
			path, opts, _ := strings.Cut(w, ":")
			mounts = append(mounts, tmpfsMount{Path: path, Options: opts})
		}

		return Property{Name: key, Value: mounts}, nil
	case key == "BindPaths" || key == "BindReadOnlyPaths":
		mounts, err := bindMounts(value)
		if err != nil {
			return bad(err)
		}

		return Property{Name: key, Value: mounts}, nil
	case key == "RuntimeMaxSec":
		d, err := time.ParseDuration(value)
		if err != nil {
			return bad(err)
		}

		return Property{Name: "RuntimeMaxUSec", Value: uint64(d.Microseconds())}, nil
	}
	if f, ok := fileSettings[key]; ok {
		path, ok := strings.CutPrefix(value, f.prefix)
		if !ok {
			return bad(fmt.Errorf("the broker sets only %s<path>", f.prefix))
		}

		return Property{Name: f.name, Value: path}, nil
	}

	return Property{}, fmt.Errorf("the setting %s is not one that the broker "+
		"converts", key)
}

// parseBool is a boolean of systemd: yes, true, on or 1, or no, false, off
// or 0.
func parseBool(
	s string,
) (bool, error) {
	switch strings.ToLower(s) {
	case "yes", "true", "on", "1":
		return true, nil
	case "no", "false", "off", "0":
		return false, nil
	}

	return false, fmt.Errorf("%q is not a boolean", s)
}

// words splits a value at white space, as systemd-run does for a list.
func words(
	s string,
) []string {
	return strings.Fields(s)
}

// capabilityMask is the mask of the capabilities in s, which an empty s
// makes 0, and a ~ before the names inverts.
func capabilityMask(
	s string,
) (uint64, error) {
	invert := false
	if rest, ok := strings.CutPrefix(s, "~"); ok {
		invert, s = true, rest
	}
	var mask uint64
	for _, name := range words(s) {
		n, ok := capabilities[strings.ToUpper(name)]
		if !ok {
			return 0, fmt.Errorf("%q is not a capability", name)
		}
		mask |= 1 << n
	}
	if invert {
		mask = ^mask
	}

	return mask, nil
}

// addressFamilies is RestrictAddressFamilies or SystemCallFilter of s: the
// names, a ~ before them for a deny list, or none for no family.
func addressFamilies(
	s string,
) families {
	allow := true
	if rest, ok := strings.CutPrefix(s, "~"); ok {
		allow, s = false, rest
	}
	if s == "none" {
		return families{Allow: true, Families: []string{}}
	}

	return families{Allow: allow, Families: words(s)}
}

// bindMounts is BindPaths or BindReadOnlyPaths of s: for each word,
// [-]source[:destination[:rbind|norbind]].
func bindMounts(
	s string,
) ([]pathMount, error) {
	var mounts []pathMount
	for _, w := range words(s) {
		m := pathMount{Flags: msRec}
		if rest, ok := strings.CutPrefix(w, "-"); ok {
			m.IgnoreMissing, w = true, rest
		}
		parts := strings.Split(w, ":")
		m.Source, m.Destination = parts[0], parts[0]
		if len(parts) > 1 {
			m.Destination = parts[1]
		}
		if len(parts) > 2 {
			switch parts[2] {
			case "", "rbind":
			case "norbind":
				m.Flags = 0
			default:
				return nil, fmt.Errorf("%q is not rbind or norbind", parts[2])
			}
		}
		if len(parts) > 3 {
			return nil, fmt.Errorf("%q has more than three parts", w)
		}
		mounts = append(mounts, m)
	}

	return mounts, nil
}

// Capabilities are the names of the capabilities of Linux that the broker
// knows, sorted, such as for a step that runs a program that a caller
// names and needs each of them.
func Capabilities() []string {
	return slices.Sorted(maps.Keys(capabilities))
}

// capabilities are the numbers of the capabilities of Linux, from
// linux/capability.h.
var capabilities = map[string]int{
	"CAP_CHOWN": 0, "CAP_DAC_OVERRIDE": 1, "CAP_DAC_READ_SEARCH": 2,
	"CAP_FOWNER": 3, "CAP_FSETID": 4, "CAP_KILL": 5, "CAP_SETGID": 6,
	"CAP_SETUID": 7, "CAP_SETPCAP": 8, "CAP_LINUX_IMMUTABLE": 9,
	"CAP_NET_BIND_SERVICE": 10, "CAP_NET_BROADCAST": 11, "CAP_NET_ADMIN": 12,
	"CAP_NET_RAW": 13, "CAP_IPC_LOCK": 14, "CAP_IPC_OWNER": 15,
	"CAP_SYS_MODULE": 16, "CAP_SYS_RAWIO": 17, "CAP_SYS_CHROOT": 18,
	"CAP_SYS_PTRACE": 19, "CAP_SYS_PACCT": 20, "CAP_SYS_ADMIN": 21,
	"CAP_SYS_BOOT": 22, "CAP_SYS_NICE": 23, "CAP_SYS_RESOURCE": 24,
	"CAP_SYS_TIME": 25, "CAP_SYS_TTY_CONFIG": 26, "CAP_MKNOD": 27,
	"CAP_LEASE": 28, "CAP_AUDIT_WRITE": 29, "CAP_AUDIT_CONTROL": 30,
	"CAP_SETFCAP": 31, "CAP_MAC_OVERRIDE": 32, "CAP_MAC_ADMIN": 33,
	"CAP_SYSLOG": 34, "CAP_WAKE_ALARM": 35, "CAP_BLOCK_SUSPEND": 36,
	"CAP_AUDIT_READ": 37, "CAP_PERFMON": 38, "CAP_BPF": 39,
	"CAP_CHECKPOINT_RESTORE": 40,
}

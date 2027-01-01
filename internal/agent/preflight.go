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

package agent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	osexec "os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/avfs/avfs"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

// PreflightResult holds the outcome of a single preflight check. A failed
// fatal check stops the agent; any other failed check is a warning.
type PreflightResult struct {
	Name   string
	Passed bool
	Error  string
	Fatal  bool
}

// Broker is what preflight asks of the root broker: whether it answers,
// with the declarations of the agent, and the staging directory that it
// names to each step.
type Broker interface {
	Ping(ctx context.Context) (string, error)
}

// procSelfStatus is the status of the agent's process on Linux.
const procSelfStatus = "/proc/self/status"

// The parts of the host that preflight reads. Overridable in tests via
// export_test.go.
var (
	// lookupGroupID finds the name of a group.
	lookupGroupID = user.LookupGroupId
	// currentUser is the user that the agent runs as.
	currentUser = user.Current
	// readEnabled reads the enabled list of the broker.
	readEnabled = func() ([]string, error) { return privileged.ReadEnabled(privileged.EnabledPath) }
	// fileLabel is the SELinux label of a file.
	fileLabel = selinuxLabel
)

// selinuxLabel is the SELinux label of path, from its attribute
// security.selinux. A host with no SELinux gives an error.
func selinuxLabel(
	path string,
) (string, error) {
	return xattr(path, "security.selinux")
}

// xattr is the extended attribute name of path, with no NUL at its end.
func xattr(
	path string,
	name string,
) (string, error) {
	buf := make([]byte, 256)
	n, err := unix.Lgetxattr(path, name, buf)
	if err != nil {
		return "", err
	}

	return strings.TrimRight(string(buf[:n]), "\x00"), nil
}

// RunPreflight checks that the agent has no path to root but the root
// broker. A group that gives root and a capability each fail the start.
// sudo is not checked: the unit of the agent has NoNewPrivileges=yes, so no
// sudo rule can raise its privilege. A broker that names another staging
// directory than the agent fails the start too. A broker that does
// not answer, and a group that no enabled behavior declares, are warnings.
// The checks are fatal only when the agent runs as its own user, as its
// unit runs it: osapi agent start in a test runs as the user that starts it,
// and gets the same findings as warnings.
func RunPreflight(
	ctx context.Context,
	appFs avfs.VFS,
	broker Broker,
	platform string,
) ([]PreflightResult, bool) {
	results := append(groupChecks(platform), capabilityChecks(appFs)...)
	results = append(results, brokerChecks(ctx, broker)...)
	results = append(results, zyppCheck(appFs))
	asAgent := false
	if u, err := currentUser(); err == nil {
		asAgent = u.Username == behavior.AgentUser
	}
	ok := true
	for i := range results {
		if !asAgent {
			results[i].Fatal = false
		}
		if results[i].Fatal && !results[i].Passed {
			ok = false
		}
	}

	return results, ok
}

// groupChecks fail for each group of the agent that gives root, and warn
// for each other group that no enabled behavior declares.
func groupChecks(
	platform string,
) []PreflightResult {
	declared := map[string]bool{}
	if names, err := readEnabled(); err == nil {
		for n := range behavior.Granted(names) {
			if b := behavior.Lookup(n); b != nil {
				for _, g := range b.GroupNames {
					declared[g] = true
				}
			}
		}
	}
	var out []PreflightResult
	for _, g := range agentGroups() {
		switch {
		case behavior.RootGroup(g):
			out = append(out, PreflightResult{Name: "group:" + g, Fatal: true, Error: fmt.Sprintf(
				"the agent is in the group %s, which gives root around the broker; remove "+
					"the agent from it", g)})
		case !declared[g]:
			out = append(out, PreflightResult{Name: "group:" + g, Error: fmt.Sprintf(
				"the agent is in the group %s, which no enabled behavior on %s declares",
				g, platform)})
		}
	}
	if len(out) == 0 {
		out = append(out, PreflightResult{Name: "groups", Passed: true, Fatal: true})
	}

	return out
}

// capabilityChecks fail when the agent has a capability, a bounding set
// that is not empty, or a process that can get new privileges, from the
// status of its process.
func capabilityChecks(
	appFs avfs.VFS,
) []PreflightResult {
	data, err := appFs.ReadFile(procSelfStatus)
	if err != nil {
		return []PreflightResult{{
			Name: "capabilities", Fatal: true,
			Error: fmt.Sprintf("read %s: %v", procSelfStatus, err),
		}}
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			fields[k] = strings.TrimSpace(v)
		}
	}
	var out []PreflightResult
	for _, c := range []struct{ field, want, what string }{
		{"CapPrm", "0000000000000000", "a permitted capability"},
		{"CapEff", "0000000000000000", "an effective capability"},
		{"CapAmb", "0000000000000000", "an ambient capability"},
		{"CapBnd", "0000000000000000", "a bounding set that is not empty"},
		{"NoNewPrivs", "1", "NoNewPrivs 0, so a set-user-ID program gives it root"},
	} {
		r := PreflightResult{Name: c.field, Fatal: true, Passed: fields[c.field] == c.want}
		if !r.Passed {
			r.Error = fmt.Sprintf("the agent has %s (%s is %q); run it in its unit", c.what,
				c.field, fields[c.field])
		}
		out = append(out, r)
	}

	return out
}

// brokerChecks warn when the root broker does not answer, or has other
// declarations than the agent: each call and step fails then. When the
// broker answers, they fail when it names another staging directory than
// the agent, as each copy of a file that is larger than 48 KiB fails then.
func brokerChecks(
	ctx context.Context,
	broker Broker,
) []PreflightResult {
	r := PreflightResult{Name: "broker", Passed: true}
	staging, err := broker.Ping(ctx)
	if err != nil {
		r.Passed = false
		r.Error = err.Error() + "; each write that needs root fails"

		return []PreflightResult{r}
	}
	own := managedfile.Staging()
	s := PreflightResult{Name: "staging", Passed: staging == own, Fatal: true}
	if !s.Passed {
		s.Error = fmt.Sprintf("%s is %q, and the root broker names %q; run osapi install "+
			"again, which writes the setting into the unit of the broker",
			managedfile.StagingKey, own, staging)
	}

	return []PreflightResult{r, s}
}

// zyppCache is the cache of libzypp, the package library of zypper.
const zyppCache = "/var/cache/zypp"

// zyppCheck warns when SELinux keeps the agent from a file of the cache of
// zypper: a file with the type unlabeled_t, which no rule of the policy of
// the agent may allow. The openSUSE image ships /var/tmp/zypp.tmp, the
// directory that libzypp downloads into, with no label. A move keeps the
// label, so each file that a zypper as root moves into the cache from it
// is unlabeled_t, and SELinux denies zypper as the agent each read of it.
// The agent sees its own /var/tmp, so it checks the cache.
func zyppCheck(
	appFs avfs.VFS,
) PreflightResult {
	r := PreflightResult{Name: "zypp", Passed: true}
	_ = appFs.WalkDir(zyppCache, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		label, err := fileLabel(p)
		switch {
		case err == nil && strings.Contains(label, ":unlabeled_t:"),
			errors.Is(err, fs.ErrPermission):
			r.Passed = false
			r.Error = fmt.Sprintf("SELinux keeps the agent from %s, a file of the cache of "+
				"zypper with no label; as root, remove /var/tmp/zypp.tmp and run "+
				"zypper clean --all, then zypper refresh", p)

			return filepath.SkipAll
		case err != nil:
			// No SELinux, or no attribute of it.
			return filepath.SkipAll
		}

		return nil
	})

	return r
}

// getgroups is os.Getgroups. Overridable in tests via export_test.go.
var getgroups = os.Getgroups

// processGroups are the groups of the agent: its group and its
// supplementary groups. Overridable in tests via export_test.go.
var processGroups = defaultProcessGroups

// defaultProcessGroups reads the groups of the agent from the process.
func defaultProcessGroups() ([]int, error) {
	groups, err := getgroups()
	if err != nil {
		return nil, err
	}

	return append(groups, os.Getgid()), nil
}

// agentGroups are the names of the supplementary groups of the agent,
// without its primary group. A group with no name is its number.
func agentGroups() []string {
	gids, err := processGroups()
	if err != nil {
		return nil
	}
	var out []string
	for _, gid := range gids {
		if gid == os.Getgid() {
			continue
		}
		name := strconv.Itoa(gid)
		if g, err := lookupGroupID(name); err == nil {
			name = g.Name
		}
		out = append(out, name)
	}

	return out
}

// lookPath finds a program on the agent's PATH. Overridable in tests via
// export_test.go.
var lookPath = osexec.LookPath

// sbinDirs are where a program that runs as root usually is. The broker
// runs it by its absolute path, but the PATH of the agent's user may not
// have these directories.
var sbinDirs = []string{"/usr/local/sbin", "/usr/sbin", "/sbin"}

// MissingPrograms is each program a registered behavior declares, with
// behavior.Runs or behavior.Root, that the agent cannot find, once. A
// missing one fails only the behavior that runs it, so the agent warns
// rather than refusing to start, and reports the list in its registration.
func MissingPrograms(
	platform string,
) []string {
	var missing []string
	check := func(p string, dirs []string) {
		// A behavior that runs the program its caller names needs none.
		if p == behavior.AnyProgram || slices.Contains(missing, p) {
			return
		}
		if _, err := lookPath(p); err == nil {
			return
		}
		for _, d := range dirs {
			if _, err := lookPath(filepath.Join(d, p)); err == nil {
				return
			}
		}
		missing = append(missing, p)
	}
	for _, b := range behavior.All() {
		root, runs := b.Programs(behavior.PlatformName(platform))
		for _, p := range runs {
			check(p, nil)
		}
		for _, p := range root {
			check(p, sbinDirs)
		}
	}

	return missing
}

// refreshPrograms finds the missing programs again, as the heartbeat does
// each time, so a program installed after the start leaves the list with no
// restart. It logs a warning for a program that goes missing, and an info
// line for one that it finds.
func (a *Agent) refreshPrograms() {
	now := MissingPrograms(detectFn())
	for _, p := range now {
		if !slices.Contains(a.missingPrograms, p) {
			a.logger.Warn(
				"a behavior's program is not installed; the behavior fails until it is",
				slog.String("program", p),
			)
		}
	}
	for _, p := range a.missingPrograms {
		if !slices.Contains(now, p) {
			a.logger.Info(
				"a behavior's program is installed now",
				slog.String("program", p),
			)
		}
	}
	a.missingPrograms = now
}

//go:build integration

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

package integration_test

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/securitypolicy"
)

// verifyBehavior is OSAPI_INTEGRATION_BEHAVIOR: the one behavior whose
// reads and write examples the suite runs, or "" for each.
var verifyBehavior = os.Getenv("OSAPI_INTEGRATION_BEHAVIOR")

// verifies reports whether the suite runs the reads and the examples of b.
func verifies(
	b *behavior.Behavior,
) bool {
	return verifyBehavior == "" || b.Name == verifyBehavior
}

// finding is the evidence of one subtest of a read or a write example for
// the report of verify: the failed rows and steps of its jobs, and the
// records of the agent's policy while it ran.
type finding struct {
	name     string
	failed   bool
	start    time.Time
	end      time.Time
	evidence []string
	records  []string
}

// track starts the finding of a subtest named name. Call it first in the
// subtest, and defer the func that it returns.
func (s *BehaviorSmokeSuite) track(
	name string,
) func() {
	f := &finding{name: name, start: time.Now()}
	s.current = f

	return func() {
		f.end = time.Now()
		f.failed = s.T().Failed()
		s.current = nil
		s.findings = append(s.findings, f)
	}
}

// note adds evidence to the finding of the subtest that runs.
func (s *BehaviorSmokeSuite) note(
	evidence ...string,
) {
	if s.current != nil {
		s.current.evidence = append(s.current.evidence, evidence...)
	}
}

// SetupSuite fails a run whose OSAPI_INTEGRATION_BEHAVIOR names no
// behavior: it would run nothing, and pass.
func (s *BehaviorSmokeSuite) SetupSuite() {
	s.started = time.Now()
	if verifyBehavior != "" && behavior.Lookup(verifyBehavior) == nil {
		s.FailNow("OSAPI_INTEGRATION_BEHAVIOR names no behavior: " + verifyBehavior)
	}
}

// TearDownSuite prints the report of verify: each example that failed or
// that the agent's policy recorded, with the declaration that its evidence
// points to.
func (s *BehaviorSmokeSuite) TearDownSuite() {
	records, read := policyRecords(s.started)
	var outside []string
	for _, r := range records {
		i := slices.IndexFunc(s.findings, func(f *finding) bool {
			return !r.at.Before(f.start) && !r.at.After(f.end)
		})
		if i < 0 {
			outside = append(outside, r.text)

			continue
		}
		s.findings[i].records = append(s.findings[i].records, r.text)
	}
	fmt.Fprint(os.Stderr, verifyReport(s.findings, outside, read))
}

// verifyReport is the report of verify on the target: each finding that
// failed or has a record, with what each piece of its evidence points to.
// read says whether the suite could read the records of the policy.
func verifyReport(
	findings []*finding,
	outside []string,
	read string,
) string {
	var b strings.Builder
	scope := "each behavior"
	if verifyBehavior != "" {
		scope = verifyBehavior
	}
	fmt.Fprintf(
		&b,
		"\nverify %s on %s: the records of the agent's policy: %s\n",
		scope,
		target,
		read,
	)
	n := 0
	for _, f := range findings {
		if !f.failed && len(f.records) == 0 {
			continue
		}
		n++
		state := "passed"
		if f.failed {
			state = "failed"
		}
		fmt.Fprintf(&b, "  %s: %s\n", f.name, state)
		for _, e := range f.evidence {
			fmt.Fprintf(&b, "    %s\n      declare: %s\n", e, declaration(e))
		}
		for _, r := range slices.Compact(slices.Sorted(slices.Values(f.records))) {
			fmt.Fprintf(&b, "    record: %s\n      declare: %s\n", r, recordDeclaration)
		}
		if f.failed && len(f.evidence) == 0 && len(f.records) == 0 {
			b.WriteString(
				"    no evidence of a missing declaration: see the failure of the subtest\n",
			)
		}
	}
	for _, r := range slices.Compact(slices.Sorted(slices.Values(outside))) {
		fmt.Fprintf(&b, "  record outside an example: %s\n    declare: %s\n", r, recordDeclaration)
		n++
	}
	if n == 0 {
		b.WriteString("  no example failed, and the policy recorded nothing\n")
	}

	return b.String()
}

// recordDeclaration is what a record of the agent's policy points to.
const recordDeclaration = "the collector read, the program or the label of the record"

// unitFailed is an exit of a unit that systemd ends before its program
// runs, such as 226 (NAMESPACE) for a path that the sandbox cannot mount.
var unitFailed = regexp.MustCompile(`exit status 2[0-4][0-9]\b|ended with the result`)

// declaration is what one piece of evidence, a failed row or step, points
// to.
func declaration(
	evidence string,
) string {
	switch {
	case strings.Contains(evidence, privileged.ErrNotDeclared.Error()):
		return "the path with Writes"
	case strings.Contains(evidence, privileged.ErrRefused.Error()):
		return "the call or the step that the reason of the broker names"
	case unitFailed.MatchString(evidence):
		return "a path for Reads or Writes, a capability for Needs, or a label of /etc"
	default:
		return "nothing that the error names: see the error"
	}
}

// policyRecord is one record of the agent's policy, at its time.
type policyRecord struct {
	at   time.Time
	text string
}

// auditTime is the time of a record of the kernel's audit, as
// audit(1765443000.123:456) gives it.
var auditTime = regexp.MustCompile(`audit\((\d+)\.(\d+):\d+\)`)

// policyRecords are the records of the agent's policy on the target since
// since: AppArmor's in the kernel log, and SELinux's in the audit log, read
// as root. read says from where, or why the suite could not read them.
func policyRecords(
	since time.Time,
) ([]policyRecord, string) {
	script := fmt.Sprintf("journalctl -k -o cat --no-pager --since @%d 2>/dev/null | "+
		"grep -F apparmor= | grep -F %s; ausearch -m AVC,USER_AVC 2>/dev/null | "+
		"grep -F osapi_agent_t; true", since.Unix(), securitypolicy.Profile)
	cmd, from := rootShell(script)
	if cmd == nil {
		return nil, from
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Sprintf("%s failed: %v", from, err)
	}
	var records []policyRecord
	for _, line := range strings.Split(string(out), "\n") {
		m := auditTime.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		// auditTime matches only digits.
		//nolint:errcheck // see above
		sec, _ := strconv.ParseInt(m[1], 10, 64)
		//nolint:errcheck // see above
		ms, _ := strconv.ParseInt(m[2], 10, 64)
		at := time.Unix(sec, ms*int64(time.Millisecond))
		if at.Before(since) {
			continue
		}
		// The time and the serial differ in each record: the rest says
		// what the policy saw.
		records = append(
			records,
			policyRecord{at: at, text: strings.TrimSpace(auditTime.ReplaceAllString(line, ""))},
		)
	}

	return records, from
}

// rootShell is the command that runs script as root on the target, and
// where: over OSAPI_INTEGRATION_HOST_SHELL, such as the lab's
// `ssh -F .lab/ssh/config ubuntu-1`, against a deployment; or on this host
// when the suite runs its own server. It is nil, with the reason, against a
// deployment with no OSAPI_INTEGRATION_HOST_SHELL.
func rootShell(
	script string,
) (*exec.Cmd, string) {
	if prefix := strings.Fields(os.Getenv("OSAPI_INTEGRATION_HOST_SHELL")); len(prefix) > 0 {
		// The remote shell parses the command again, so the script is one
		// quoted word.
		return exec.Command(prefix[0], append(prefix[1:], "sudo", "-n", "sh", "-c",
				"'"+strings.ReplaceAll(script, "'", `'\''`)+"'")...),
			"over " + strings.Join(prefix, " ")
	}
	if os.Getenv("OSAPI_INTEGRATION_OSAPIFILE") != "" {
		return nil, "not read: set OSAPI_INTEGRATION_HOST_SHELL to the command that reaches the target"
	}
	if os.Geteuid() == 0 {
		return exec.Command("sh", "-c", script), "on this host"
	}

	return exec.Command("sudo", "-n", "sh", "-c", script), "on this host with sudo"
}

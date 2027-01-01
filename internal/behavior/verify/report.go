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

package verify

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/securitypolicy"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// Finding is the evidence of one read or write example: why it failed, the
// failed rows and steps of its jobs, and the records of the agent's policy
// while it ran.
type Finding struct {
	// Name is the behavior, the method and the doc of the example, such as
	// sysctl update A managed parameter.
	Name string
	// Skipped is why the example did not run on the target, or "".
	Skipped string
	// Problems are why the example failed, or none.
	Problems []string
	// Evidence is each failed row and step of its jobs.
	Evidence []string
	// Records are the records of the agent's policy while it ran, which
	// Report gives it.
	Records []string
	// Rows are the rows of the first run of a write example.
	Rows []map[string]any
	// Made is what a write example can leave on the target.
	Made Made
	// Start and End are when the example ran, with its cleanup.
	Start time.Time
	End   time.Time
}

// start is the finding of the example name, which starts now.
func start(
	name string,
) *Finding {
	return &Finding{Name: name, Start: time.Now()}
}

// end ends f now.
func (f *Finding) end() {
	f.End = time.Now()
}

// fail adds a problem to f.
func (f *Finding) fail(
	format string,
	args ...any,
) {
	f.Problems = append(f.Problems, fmt.Sprintf(format, args...))
}

// The rules of a problem of the report: what its evidence points to.
const (
	// RuleRefused is a root step that the broker refused.
	RuleRefused = "refused"
	// RuleNotDeclared is a write of a path that the step does not declare.
	RuleNotDeclared = "not-declared"
	// RuleUnitFailed is a call or a step whose unit systemd ended before
	// its program ran, such as exit 226 (NAMESPACE).
	RuleUnitFailed = "unit-failed"
	// RuleRecorded is a denial of the agent's policy during the example.
	RuleRecorded = "recorded"
	// RuleFailed is a failure whose evidence names no declaration.
	RuleFailed = "failed"
	// RuleInterrupted is a run that an interrupt stopped: it started no read
	// or example after it.
	RuleInterrupted = "interrupted"
)

// fixes is the declaration that the evidence of each rule points to.
var fixes = map[string]string{
	RuleRefused:     "Declare the call or the step that the reason of the broker names.",
	RuleNotDeclared: "Declare the path with Writes.",
	RuleUnitFailed: "Declare a path for Reads or Writes, a capability for Needs, or a " +
		"label of /etc.",
	RuleRecorded: "Declare the collector read, the program or the label of the record.",
	RuleFailed:   "The error names no declaration: read the error.",
	RuleInterrupted: "Run verify again: the run did not start the reads and the examples " +
		"after the interrupt.",
}

// unitFailed is an exit of a unit that systemd ends before its program
// runs, such as 226 (NAMESPACE) for a path that the sandbox cannot mount.
var unitFailed = pattern.New(`exit status 2[0-4][0-9]\b|ended with the result`)

// rule is the rule of one piece of evidence, a failed row or step.
func rule(
	evidence string,
) string {
	switch {
	case strings.Contains(evidence, privileged.ErrNotDeclared.Error()):
		return RuleNotDeclared
	case strings.Contains(evidence, privileged.ErrRefused.Error()):
		return RuleRefused
	case unitFailed.MatchString(evidence):
		return RuleUnitFailed
	default:
		return RuleFailed
	}
}

// Problem is one failure of the report, with what its evidence points to.
type Problem struct {
	// Example is the finding, or "" for a record of the policy outside each
	// example.
	Example string `json:"example"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
	Fix     string `json:"fix"`
}

// Report is the report of verify: each example that failed or that the
// agent's policy recorded, with the declaration that its evidence points
// to. osapi dsl behavior verify prints it, and the integration suite
// prints it at its end.
type Report struct {
	_ struct{} `title:"Verification"`
	// Behavior is the behavior that the run verified, or "each behavior".
	Behavior string `json:"behavior"`
	// Target is the host that the examples ran on.
	Target string `json:"target"`
	// Records says from where the run read the records of the agent's
	// policy, or why it could not.
	Records string `json:"records"`
	// Examples is the count of the reads and the write examples that ran.
	Examples int            `json:"examples"`
	Valid    bool           `json:"valid"`
	Problems []Problem      `json:"problems,omitempty"`
	Fixes    map[string]any `json:"fixes,omitempty"`
}

// NewReport is the report of findings on target. Each record goes to the
// finding that ran when the policy wrote it. from is Records of the report.
func NewReport(
	behavior string,
	target string,
	from string,
	findings []*Finding,
	records []Record,
) Report {
	rep := Report{Behavior: behavior, Target: target, Records: from}
	var outside []string
	for _, r := range records {
		i := slices.IndexFunc(findings, func(f *Finding) bool {
			return !r.At.Before(f.Start) && !r.At.After(f.End)
		})
		if i < 0 {
			outside = append(outside, r.Text)

			continue
		}
		findings[i].Records = append(findings[i].Records, r.Text)
	}
	add := func(example string, rule string, message string) {
		rep.Problems = append(rep.Problems,
			Problem{Example: example, Rule: rule, Message: message, Fix: fixes[rule]})
	}
	for _, f := range findings {
		if f.Skipped != "" {
			continue
		}
		rep.Examples++
		for _, e := range f.Evidence {
			add(f.Name, rule(e), e)
		}
		for _, r := range slices.Compact(slices.Sorted(slices.Values(f.Records))) {
			add(f.Name, RuleRecorded, r)
		}
		if len(f.Evidence) == 0 && len(f.Records) == 0 {
			for _, p := range f.Problems {
				add(f.Name, RuleFailed, p)
			}
		}
	}
	for _, r := range slices.Compact(slices.Sorted(slices.Values(outside))) {
		add("", RuleRecorded, r)
	}
	rep.Valid = len(rep.Problems) == 0
	if !rep.Valid {
		rep.Fixes = map[string]any{}
		for _, p := range rep.Problems {
			rep.Fixes[p.Rule] = p.Fix
		}
	}

	return rep
}

// Interrupted is rep with the problem that err, the end of the context of
// the run, stopped it. The report is then not valid, because the run did
// not start each read and example.
func (rep Report) Interrupted(
	err error,
) Report {
	rep.Problems = append(rep.Problems, Problem{
		Rule: RuleInterrupted, Message: "the run was interrupted: " + err.Error(),
		Fix: fixes[RuleInterrupted],
	})
	rep.Valid = false
	if rep.Fixes == nil {
		rep.Fixes = map[string]any{}
	}
	rep.Fixes[RuleInterrupted] = fixes[RuleInterrupted]

	return rep
}

// Record is one record of the agent's policy, at its time.
type Record struct {
	At   time.Time
	Text string
}

// auditTime is the time of a record of the audit of the kernel, as
// audit(1765443000.123:456) gives it.
var auditTime = pattern.New(`audit\((\d+)\.(\d+):\d+\)`)

// RecordsScript is the shell script that prints the records of the agent's
// policy since since, as root: those of AppArmor in the log of the kernel,
// and those of SELinux in the audit log. The policy of each unit of a call
// and of a step of the root broker records too: its profile is
// osapi-call-<behavior>-<program> or osapi-step-<behavior>-<step>, and its
// domain osapi_call_<behavior>_<program>_t or osapi_step_<behavior>_<step>_t.
func RecordsScript(
	since time.Time,
) string {
	return fmt.Sprintf("journalctl -k -o cat --no-pager --since @%d 2>/dev/null | "+
		"grep -F apparmor= | grep -E '%s|osapi-(call|step)-'; ausearch -m AVC,USER_AVC "+
		"2>/dev/null | grep -E 'osapi_agent_t|osapi_(call|step)_[a-z0-9_]+_t'; true",
		since.Unix(), securitypolicy.Profile)
}

// ParseRecords are the records in out, the output of RecordsScript, since
// since.
func ParseRecords(
	out string,
	since time.Time,
) ([]Record, error) {
	var records []Record
	for _, line := range strings.Split(out, "\n") {
		m := auditTime.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		sec, secErr := strconv.ParseInt(m[1], 10, 64)
		ms, msErr := strconv.ParseInt(m[2], 10, 64)
		if err := errors.Join(secErr, msErr); err != nil {
			return nil, fmt.Errorf("the time of the record %q: %w", line, err)
		}
		at := time.Unix(sec, ms*int64(time.Millisecond))
		if at.Before(since) {
			continue
		}
		// The time and the serial differ in each record: the rest says what
		// the policy saw.
		records = append(records,
			Record{At: at, Text: strings.TrimSpace(auditTime.ReplaceAllString(line, ""))})
	}

	return records, nil
}

// RootCommand is the command line that runs script as root, and from where:
// over shell, the words of a command that reaches the target, such as the
// ssh of the lab to a VM; else on this host, with sudo when euid is not 0.
func RootCommand(
	shell []string,
	euid int,
	script string,
) ([]string, string) {
	if len(shell) > 0 {
		// The remote shell parses the command again, so the script is one
		// quoted word.
		return append(slices.Clone(shell), "sudo", "-n", "sh", "-c",
				"'"+strings.ReplaceAll(script, "'", `'\''`)+"'"),
			"over " + strings.Join(shell, " ")
	}
	if euid == 0 {
		return []string{"sh", "-c", script}, "on this host"
	}

	return []string{"sudo", "-n", "sh", "-c", script}, "on this host with sudo"
}

// Output runs argv and returns its standard output: the exec of Records.
func Output(
	ctx context.Context,
	argv []string,
) ([]byte, error) {
	return exec.CommandContext(ctx, argv[0], argv[1:]...).Output()
}

// Records reads the records of the agent's policy since since, as root,
// with RootCommand, and says from where. output runs a command line and
// returns its standard output, as Output does. The read has the span
// behavior.verify.records, with where it read and the count of the
// records.
func Records(
	ctx context.Context,
	output func(ctx context.Context, argv []string) ([]byte, error),
	shell []string,
	euid int,
	since time.Time,
) ([]Record, string) {
	argv, from := RootCommand(shell, euid, RecordsScript(since))
	ctx, span := opspan.Tracer(ctx, "osapi-cli").Start(ctx, "behavior.verify.records",
		trace.WithAttributes(
			attribute.String("osapi.records.from", from),
		),
	)
	defer span.End()
	out, err := output(ctx, argv)
	records, parseErr := ParseRecords(string(out), since)
	err = errors.Join(err, parseErr)
	span.SetAttributes(attribute.Int("osapi.records.count", len(records)))
	_ = opspan.Status(span, err)
	if err != nil {
		return nil, fmt.Sprintf("%s failed: %v", from, err)
	}

	return records, from
}

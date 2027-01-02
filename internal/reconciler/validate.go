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

package reconciler

import (
	"fmt"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Problem is one rule that a definition breaks.
type Problem struct {
	// Reconciler is the reconciler it is about.
	Reconciler string `json:"reconciler"`
	// Rule is the name of the rule, from Checks.
	Rule string `json:"rule"`
	// Message says what is wrong.
	Message string `json:"message"`
	// Fix is how to fix it, from the check of Rule.
	Fix string `json:"fix" table:"-"`
}

// The rules that Validate checks, by the name that a Problem reports.
const (
	RuleName     = "name"
	RuleDoes     = "does"
	RuleKind     = "kind"
	RuleHandler  = "handler"
	RuleSource   = "source"
	RuleBucket   = "bucket"
	RuleEvery    = "every"
	RuleProcess  = "process"
	RuleMode     = "mode"
	RuleWorkers  = "workers"
	RuleResync   = "resync"
	RuleDeadline = "deadline"
	RuleAllows   = "allows"
	RuleAudit    = "audit"
)

// Checks are the rules of a definition, with what each requires and its
// fix. osapi dsl reconciler validate prints them.
var Checks = guide.Checks{
	{
		Rule:     RuleName,
		Requires: "The name is lower case letters, digits and hyphens, and starts with a letter. The name of an extension's reconciler is <vendor>.<name>: a vendor of lower case letters and digits, a dot, and such a name. The vendor is not the name of a built-in reconciler.",
		Fix:      "Rename the reconciler, such as hostname or stale-machine.",
	},
	{
		Rule:     RuleDoes,
		Requires: "Define has what the reconciler does, in one sentence.",
		Fix:      "Give Define its second argument.",
	},
	{
		Rule:     RuleKind,
		Requires: "The reconciler names the thing that it owns with Kind.",
		Fix:      "Add Kind(\"<Thing>\"), such as Kind(\"AgentHostname\").",
	},
	{
		Rule:     RuleHandler,
		Requires: "Define has a handler that reconciles one key.",
		Fix:      "Give Define its third argument, a func(ctx, Deps, Request) (Result, error).",
	},
	{
		Rule:     RuleSource,
		Requires: "The reconciler has at least one source: a Watch, an Every or a Once.",
		Fix:      "Add Watch(bucket, pattern) for a state in a bucket, or Every(interval) for a state with no key.",
	},
	{
		Rule:     RuleBucket,
		Requires: "A Watch names a bucket of Buckets(), and a pattern.",
		Fix:      "Use a Bucket constant, such as BucketRegistry, and a pattern such as agents.>.",
	},
	{
		Rule:     RuleEvery,
		Requires: "An Every has an interval of one second or more.",
		Fix:      "Give Every a longer interval, such as time.Minute.",
	},
	{
		Rule:     RuleProcess,
		Requires: "The process is controller, agent or nats. A reconciler of an agent or of NATS has mode each and no Allows, because only the controller has the leases and runs a Fix.",
		Fix:      "Leave the default, controller, or use InAgent() or InNATS() with Each(), and remove Allows.",
	},
	{
		Rule:     RuleMode,
		Requires: "The mode is leader or each.",
		Fix:      "Leave the default, leader, or add Each().",
	},
	{
		Rule:     RuleWorkers,
		Requires: "Workers is one or more, or no Workers for the reconcilers.workers key of the process.",
		Fix:      "Remove Workers for the key, or give it a count above zero.",
	},
	{
		Rule:     RuleResync,
		Requires: "Resync is zero, which is no resync, or one minute or more.",
		Fix:      "Remove Resync for the reconcilers.resync key of the process, or give it one minute or more.",
	},
	{
		Rule:     RuleDeadline,
		Requires: "Deadline is zero, which is no deadline, or one second or more.",
		Fix:      "Remove Deadline for no deadline, or give it one second or more, such as 10*time.Second.",
	},
	{
		Rule:     RuleAllows,
		Requires: "Each permission of Allows is resource:verb, with a verb of osapi.",
		Fix:      "Use the permission of the behavior method that Fix runs, such as hostname:write.",
	},
	{
		Rule:     RuleAudit,
		Requires: "The reconciler declares the actions that its reconciles write to the audit log with Audits, or why they write none with NoAudit, and not both. An action is not empty. A reconciler with Allows runs Fix, which writes an entry of each fix, so it declares Audits.",
		Fix:      "Add Audits(\"<behavior>.<method>\", ...) with each action of a Fix and of the deps, such as Audits(\"install.update\"), or NoAudit(\"<why>\"), such as NoAudit(\"only reports a state\").",
	},
}

// Buckets are the buckets that a Watch can name.
func Buckets() []Bucket {
	return []Bucket{
		BucketRegistry, BucketEnrollment, BucketState, BucketJobs, BucketCluster, BucketReconcile,
	}
}

// Modes are the values of a definition's mode.
func Modes() []Mode {
	return []Mode{ModeLeader, ModeEach}
}

// Processes are the values of a definition's process.
func Processes() []Process {
	return []Process{ProcessController, ProcessAgent, ProcessNATS}
}

var (
	validName = pattern.New(`^(?:[a-z][a-z0-9]*\.)?[a-z][a-z0-9-]*$`)
	validPerm = pattern.New(`^(?:[a-z][a-z0-9]*\.)?[a-z][a-z0-9-]*:([a-z]+)$`)
)

// verbs are the verbs of a permission.
var verbs = []types.Verb{
	types.VerbRead, types.VerbWrite, types.VerbExecute, types.VerbShell, types.VerbExec,
}

// Validate is each rule that d breaks.
func Validate(
	d *Definition,
) []Problem {
	var out []Problem
	add := func(rule string, format string, args ...any) {
		out = append(out, Problem{
			Reconciler: d.Name,
			Rule:       rule,
			Message:    fmt.Sprintf(format, args...),
			Fix:        Checks.Fix(rule),
		})
	}
	if !validName.MatchString(d.Name) {
		add(RuleName, "%q is not a name", d.Name)
	}
	if vendor, _, ok := strings.Cut(d.Name, "."); ok && Lookup(vendor) != nil {
		add(RuleName, "the vendor %s of %s is the name of a built-in reconciler", vendor, d.Name)
	}
	if strings.TrimSpace(d.Does) == "" {
		add(RuleDoes, "%s does not say what it does", d.Name)
	}
	if strings.TrimSpace(d.Kind) == "" {
		add(RuleKind, "%s has no Kind", d.Name)
	}
	if d.handle == nil {
		add(RuleHandler, "%s has no handler", d.Name)
	}
	if len(d.Sources) == 0 {
		add(RuleSource, "%s has no source", d.Name)
	}
	for _, src := range d.Sources {
		switch {
		case src.Bucket == "" && !src.Once && src.Every < minEvery:
			add(RuleEvery, "%s has an Every of %s", d.Name, src.Every)
		case src.Bucket != "" && (!slices.Contains(Buckets(), src.Bucket) || src.Pattern == ""):
			add(RuleBucket, "%s watches %q with the pattern %q", d.Name, src.Bucket, src.Pattern)
		}
	}
	if !slices.Contains(Modes(), d.Mode) {
		add(RuleMode, "%s has the mode %q", d.Name, d.Mode)
	}
	switch {
	case !slices.Contains(Processes(), d.Process):
		add(RuleProcess, "%s has the process %q", d.Name, d.Process)
	case d.Process != ProcessController && d.Mode == ModeLeader:
		add(RuleProcess, "%s runs in %s in mode leader", d.Name, d.Process)
	case d.Process != ProcessController && len(d.Allows) > 0:
		add(RuleProcess, "%s runs in %s and allows %v", d.Name, d.Process, d.Allows)
	}
	if d.Workers < 0 {
		add(RuleWorkers, "%s has %d workers", d.Name, d.Workers)
	}
	if d.Resync != 0 && d.Resync < minResync {
		add(RuleResync, "%s has a resync of %s", d.Name, d.Resync)
	}
	if d.Deadline != 0 && d.Deadline < minDeadline {
		add(RuleDeadline, "%s has a deadline of %s", d.Name, d.Deadline)
	}
	for _, p := range d.Allows {
		m := validPerm.FindStringSubmatch(string(p))
		if m == nil || !slices.Contains(verbs, types.Verb(m[1])) {
			add(RuleAllows, "%s allows %q", d.Name, p)
		}
	}
	noAudit := strings.TrimSpace(d.NoAudit) != ""
	switch {
	case len(d.Audits) == 0 && !noAudit:
		add(RuleAudit, "%s declares neither Audits nor NoAudit", d.Name)
	case len(d.Audits) > 0 && noAudit:
		add(RuleAudit, "%s declares both Audits and NoAudit", d.Name)
	case len(d.Allows) > 0 && len(d.Audits) == 0:
		add(RuleAudit, "%s allows %v and runs Fix, which writes an entry, but declares no Audits",
			d.Name, d.Allows)
	}
	if slices.ContainsFunc(d.Audits, func(a string) bool { return strings.TrimSpace(a) == "" }) {
		add(RuleAudit, "%s names an empty action in Audits", d.Name)
	}

	return out
}

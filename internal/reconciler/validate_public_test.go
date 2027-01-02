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

package reconciler_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ValidatePublicTestSuite struct {
	suite.Suite
}

func (s *ValidatePublicTestSuite) TestBuckets() {
	tests := []struct {
		name string
		want []reconciler.Bucket
	}{
		{
			name: "when it is read, it is each bucket that a Watch can name",
			want: []reconciler.Bucket{
				reconciler.BucketRegistry,
				reconciler.BucketEnrollment,
				reconciler.BucketState,
				reconciler.BucketJobs,
				reconciler.BucketCluster,
				reconciler.BucketReconcile,
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.ElementsMatch(tc.want, reconciler.Buckets())
		})
	}
}

func (s *ValidatePublicTestSuite) TestModes() {
	tests := []struct {
		name string
		want []reconciler.Mode
	}{
		{
			name: "when it is read, it is leader and each",
			want: []reconciler.Mode{reconciler.ModeLeader, reconciler.ModeEach},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, reconciler.Modes())
		})
	}
}

func (s *ValidatePublicTestSuite) TestProcesses() {
	tests := []struct {
		name string
		want []reconciler.Process
	}{
		{
			name: "when it is read, it is each process that runs a reconciler",
			want: []reconciler.Process{
				reconciler.ProcessController, reconciler.ProcessAgent, reconciler.ProcessNATS,
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, reconciler.Processes())
		})
	}
}

func (s *ValidatePublicTestSuite) TestValidate() {
	valid := func(opts ...reconciler.Option) *reconciler.Definition {
		return reconciler.Define("web", "Does a thing.", handle,
			append([]reconciler.Option{
				reconciler.Kind("Web"),
				reconciler.Every(time.Minute),
			}, opts...)...)
	}
	// audited is a valid definition that names the actions that it writes,
	// with opts.
	audited := func(opts ...reconciler.Option) *reconciler.Definition {
		return valid(append([]reconciler.Option{reconciler.Audits("web.set")}, opts...)...)
	}
	named := func(name string) *reconciler.Definition {
		return reconciler.Define(name, "Does a thing.", handle,
			reconciler.Kind("Web"), reconciler.Every(time.Minute), reconciler.NoAudit("reads"))
	}
	tests := []struct {
		name      string
		builtIn   string
		def       *reconciler.Definition
		wantRules []string
	}{
		{name: "when the definition is complete, it has no problem", def: audited()},
		{
			name: "when it says why it writes no entry, it has no problem",
			def:  valid(reconciler.NoAudit("only reports a state")),
		},
		{
			name:      "when it declares neither Audits nor NoAudit, it is the audit rule",
			def:       valid(),
			wantRules: []string{reconciler.RuleAudit},
		},
		{
			name:      "when it declares both Audits and NoAudit, it is the audit rule",
			def:       audited(reconciler.NoAudit("only reports a state")),
			wantRules: []string{reconciler.RuleAudit},
		},
		{
			name:      "when an action of Audits is empty, it is the audit rule",
			def:       audited(reconciler.Audits(" ")),
			wantRules: []string{reconciler.RuleAudit},
		},
		{
			name: "when it allows a permission and says why it writes no entry, it is the " +
				"audit rule: Fix writes an entry",
			def: valid(
				reconciler.NoAudit("reads"),
				reconciler.Allows(types.Permission("hostname:write")),
			),
			wantRules: []string{reconciler.RuleAudit},
		},
		{
			name:      "when the name is not a name, it is the name rule",
			def:       named("Web_1"),
			wantRules: []string{reconciler.RuleName},
		},
		{
			name: "when the name is an extension's vendor.name, it has no problem",
			def:  named("acme.web-check"),
		},
		{
			name:      "when the name has two dots, it is the name rule",
			def:       named("acme.web.check"),
			wantRules: []string{reconciler.RuleName},
		},
		{
			name:      "when the vendor has a hyphen, it is the name rule",
			def:       named("ac-me.web"),
			wantRules: []string{reconciler.RuleName},
		},
		{
			name:      "when the vendor is the name of a built-in reconciler, it is the name rule",
			builtIn:   "validatebuiltin",
			def:       named("validatebuiltin.web"),
			wantRules: []string{reconciler.RuleName},
		},
		{
			name: "when it has no does, no kind, no handler and no source, it is each rule",
			def:  reconciler.Define[deps]("web", " ", nil),
			wantRules: []string{
				reconciler.RuleDoes,
				reconciler.RuleKind,
				reconciler.RuleHandler,
				reconciler.RuleSource,
				reconciler.RuleAudit,
			},
		},
		{
			name:      "when an Every is under one second, it is the every rule",
			def:       audited(reconciler.Every(time.Millisecond)),
			wantRules: []string{reconciler.RuleEvery},
		},
		{
			name: "when a Watch names no known bucket or no pattern, it is the bucket rule",
			def: audited(
				reconciler.Watch(reconciler.Bucket("nosuch"), "a.>"),
				reconciler.Watch(reconciler.BucketRegistry, ""),
			),
			wantRules: []string{reconciler.RuleBucket, reconciler.RuleBucket},
		},
		{
			name: "when the mode, the workers and the resync are wrong, it is each rule",
			def: audited(func(d *reconciler.Definition) {
				d.Mode = reconciler.Mode("all")
			}, reconciler.Workers(-1), reconciler.Resync(time.Second)),
			wantRules: []string{reconciler.RuleMode, reconciler.RuleWorkers, reconciler.RuleResync},
		},
		{
			name:      "when the resync is zero, it is no resync and no problem",
			def:       audited(reconciler.Resync(0)),
			wantRules: nil,
		},
		{
			name: "when the only source is a Once, it has no problem",
			def: reconciler.Define("web", "Does a thing.", handle,
				reconciler.Kind("Web"), reconciler.Once(), reconciler.Resync(0),
				reconciler.NoAudit("reads")),
		},
		{
			name: "when it runs in an agent or in NATS in mode each, it has no problem",
			def: audited(
				reconciler.InAgent(),
				reconciler.Each(),
				reconciler.Deadline(time.Second),
			),
		},
		{
			name:      "when a reconciler of an agent has mode leader, it is the process rule",
			def:       audited(reconciler.InAgent()),
			wantRules: []string{reconciler.RuleProcess},
		},
		{
			name: "when a reconciler of NATS has a permission, it is the process rule",
			def: audited(reconciler.InNATS(), reconciler.Each(),
				reconciler.Allows(types.Permission("hostname:write"))),
			wantRules: []string{reconciler.RuleProcess},
		},
		{
			name: "when no process has the name, it is the process rule",
			def: audited(func(d *reconciler.Definition) {
				d.Process = reconciler.Process("ui")
			}),
			wantRules: []string{reconciler.RuleProcess},
		},
		{
			name:      "when the deadline is under one second, it is the deadline rule",
			def:       audited(reconciler.Deadline(time.Millisecond)),
			wantRules: []string{reconciler.RuleDeadline},
		},
		{
			name: "when a permission is not resource:verb, it is the allows rule",
			def: audited(reconciler.Allows(
				types.Permission("hostname:write"),
				types.Permission("hostname"),
				types.Permission("hostname:fly"),
			)),
			wantRules: []string{reconciler.RuleAllows, reconciler.RuleAllows},
		},
		{
			name: "when a permission is of an extension's behavior, it has no problem",
			def:  audited(reconciler.Allows(types.Permission("acme.hello:write"))),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.builtIn != "" {
				reconciler.Register(reconciler.Define(tc.builtIn, "Does a thing.", handle))
				defer reconciler.Unregister(tc.builtIn)
			}
			got := reconciler.Validate(tc.def)

			var rules []string
			for _, p := range got {
				rules = append(rules, p.Rule)
				s.Equal(reconciler.Checks.Fix(p.Rule), p.Fix)
			}
			s.Equal(tc.wantRules, rules)
		})
	}
}

// TestChecks: each rule has a check, and each check has a rule that a row of
// TestValidate triggers.
func (s *ValidatePublicTestSuite) TestChecks() {
	tests := []struct {
		name  string
		rules []string
	}{
		{
			name: "when the checks are read, each rule has one",
			rules: []string{
				reconciler.RuleName,
				reconciler.RuleDoes,
				reconciler.RuleKind,
				reconciler.RuleHandler,
				reconciler.RuleSource,
				reconciler.RuleBucket,
				reconciler.RuleEvery,
				reconciler.RuleProcess,
				reconciler.RuleMode,
				reconciler.RuleWorkers,
				reconciler.RuleResync,
				reconciler.RuleDeadline,
				reconciler.RuleAllows,
				reconciler.RuleAudit,
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := make([]string, 0, len(reconciler.Checks))
			for _, c := range reconciler.Checks {
				got = append(got, c.Rule)
				s.NotEmpty(c.Fix)
			}
			s.ElementsMatch(tc.rules, got)
		})
	}
}

func TestValidatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ValidatePublicTestSuite))
}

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

package reconcilerdsl_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/reconcilerdsl"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

// handle is the handler of the reconcilers of the tests.
func handle(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
	return reconciler.Result{}, nil
}

// defs are a reconciler that watches, one with an Every and Allows, and one
// of an agent.
var defs = []*reconciler.Definition{
	reconciler.Define("hostname", "Renames each record.", handle,
		reconciler.Kind("AgentHostname"), reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
		reconciler.WatchKeys(reconciler.BucketCluster, "spec", nil)),
	reconciler.Define("stale", "Deletes each old machine.", handle,
		reconciler.Kind("Stale"), reconciler.Every(time.Minute), reconciler.Each(),
		reconciler.Workers(3), reconciler.Allows(types.Permission("agent:write")),
		reconciler.Audits("install.delete")),
	reconciler.Define("agent-facts", "Reports the facts.", handle,
		reconciler.Kind("Facts"), reconciler.Once(), reconciler.InAgent(), reconciler.Each(),
		reconciler.Resync(0), reconciler.Deadline(time.Minute), reconciler.NoPause(),
		reconciler.NoAudit("runs in the agent")),
}

// deps are the deps of the commands, with problems for each reconciler.
func deps(
	problems []reconciler.Problem,
	dir string,
) reconcilerdsl.Deps {
	return reconcilerdsl.Deps{
		Reconcilers: func() []*reconciler.Definition { return defs },
		Validate: func(d *reconciler.Definition) []reconciler.Problem {
			var out []reconciler.Problem
			for _, p := range problems {
				if p.Reconciler == d.Name {
					out = append(out, p)
				}
			}

			return out
		},
		Spec: func() guide.Spec { return reconciler.Spec },
		Dir:  dir,
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name string
		// extension is a reconciler of an extension that the registry has,
		// which the source reads, after the reconcilers of the binary.
		extension *reconciler.Definition
		want      []reconcilerdsl.Summary
	}{
		{
			name: "when a reconciler is of an extension, its item has its vendor and module@version",
			extension: reconciler.Define(
				"acme.tick",
				"Does nothing.",
				handle,
				reconciler.Kind("Tick"),
			),
			want: []reconcilerdsl.Summary{
				{
					Name:    "hostname",
					Kind:    "AgentHostname",
					Process: "controller",
					Mode:    "leader",
					Sources: []string{"watch registry agents.>", "watch cluster spec mapped"},
				},
				{
					Name: "stale", Kind: "Stale", Process: "controller", Mode: "each",
					Sources: []string{"every 1m0s"},
				},
				{
					Name: "agent-facts", Kind: "Facts", Process: "agent", Mode: "each",
					Sources: []string{"once at the start"},
				},
				{
					Name: "acme.tick", Kind: "Tick", Process: "controller", Mode: "leader",
					Sources: []string{},
					Source:  "acme github.com/osapi-io/osapi@(devel)",
				},
			},
		},
		{
			name: "when the binary has reconcilers, each is an item with its sources",
			want: []reconcilerdsl.Summary{
				{
					Name:    "hostname",
					Kind:    "AgentHostname",
					Process: "controller",
					Mode:    "leader",
					Sources: []string{"watch registry agents.>", "watch cluster spec mapped"},
				},
				{
					Name: "stale", Kind: "Stale", Process: "controller", Mode: "each",
					Sources: []string{"every 1m0s"},
				},
				{
					Name: "agent-facts", Kind: "Facts", Process: "agent", Mode: "each",
					Sources: []string{"once at the start"},
				},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := deps(nil, "")
			if tc.extension != nil {
				reconciler.Register(tc.extension)
				defer reconciler.Unregister(tc.extension.Name)
				d.Reconcilers = func() []*reconciler.Definition {
					return append(slices.Clone(defs), tc.extension)
				}
			}
			got, err := reconcilerdsl.List(context.Background(), d, reconcilerdsl.ListInput{})

			s.Require().NoError(err)
			s.Equal(tc.want, got.Items)
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name    string
		in      string
		want    reconcilerdsl.GetOutput
		wantErr error
	}{
		{
			name: "when the reconciler is there, it is its definition",
			in:   "stale",
			want: reconcilerdsl.GetOutput{
				Name:      "stale",
				Does:      "Deletes each old machine.",
				Kind:      "Stale",
				Process:   "controller",
				Mode:      "each",
				Workers:   "3",
				Resync:    "controller.reconcilers.resync",
				Sources:   []string{"every 1m0s"},
				Allows:    []string{"agent:write"},
				Audits:    []string{"install.delete"},
				Principal: "reconciler:stale",
			},
		},
		{
			name: "when the reconciler is of an agent, it has its process and its deadline",
			in:   "agent-facts",
			want: reconcilerdsl.GetOutput{
				Name: "agent-facts", Does: "Reports the facts.", Kind: "Facts",
				Process: "agent", Mode: "each", Workers: "agent.reconcilers.workers",
				Resync: "0s", Deadline: "1m0s",
				NoPause: true, Sources: []string{"once at the start"},
				Allows: []string{}, Audits: []string{}, NoAudit: "runs in the agent",
				Principal: "reconciler:agent-facts",
			},
		},
		{
			name:    "when no reconciler has the name, it is ErrNotFound",
			in:      "nosuch",
			wantErr: reconcilerdsl.ErrNotFound,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := reconcilerdsl.Get(
				context.Background(),
				deps(nil, ""),
				reconcilerdsl.GetInput{Name: tc.in},
			)

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *MethodsPublicTestSuite) TestCreate() {
	tests := []struct {
		name    string
		setup   func(dir string)
		wantErr bool
	}{
		{
			name: "when the directory is a checkout, it writes the reconciler and the next steps",
			setup: func(dir string) {
				s.Require().NoError(os.WriteFile(filepath.Join(dir, "go.mod"),
					[]byte("module github.com/osapi-io/osapi\n"), 0o644))
				all := filepath.Join(dir, "internal", "reconcilers", "all")
				s.Require().NoError(os.MkdirAll(all, 0o755))
				s.Require().NoError(os.WriteFile(filepath.Join(all, "all.go"),
					[]byte("package all\n\nimport (\n)\n"), 0o644))
			},
		},
		{
			name:    "when the directory is not a checkout, it is an error",
			setup:   func(string) {},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir := s.T().TempDir()
			tc.setup(dir)

			got, err := reconcilerdsl.Create(
				context.Background(),
				deps(nil, dir),
				reconcilerdsl.CreateInput{
					Name: "stale", Description: "Deletes each old machine.",
				},
			)

			if tc.wantErr {
				s.Error(err)

				return
			}
			s.Require().NoError(err)
			s.Equal("stale", got.Name)
			s.Len(got.Files, 5)
			s.Len(got.Next, 2)
		})
	}
}

func (s *MethodsPublicTestSuite) TestSpec() {
	tests := []struct {
		name string
	}{
		{name: "when it is read, it has each kind of the spec"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := reconcilerdsl.Spec(
				context.Background(),
				deps(nil, ""),
				reconcilerdsl.SpecInput{},
			)

			s.Require().NoError(err)
			s.Equal(reconciler.Spec.Sections(), got.Kinds)
		})
	}
}

func (s *MethodsPublicTestSuite) TestValidate() {
	tests := []struct {
		name      string
		problems  []reconciler.Problem
		wantValid bool
	}{
		{name: "when no reconciler breaks a rule, it is valid", wantValid: true},
		{
			name: "when a reconciler breaks a rule, it fails with the fix of the rule",
			problems: []reconciler.Problem{
				{
					Reconciler: "stale",
					Rule:       reconciler.RuleKind,
					Message:    "no kind",
					Fix:        "Add Kind.",
				},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := reconcilerdsl.Validate(context.Background(), deps(tc.problems, ""),
				reconcilerdsl.ValidateInput{})

			s.Equal(len(defs), got.Reconcilers)
			s.Equal(tc.wantValid, got.Valid)
			if tc.wantValid {
				s.NoError(err)

				return
			}
			s.ErrorAs(err, &command.FailedError{})
			s.Equal(map[string]any{reconciler.RuleKind: "Add Kind."}, got.Fixes)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

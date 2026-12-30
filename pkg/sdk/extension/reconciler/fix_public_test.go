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
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	internalreconciler "github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type FixPublicTestSuite struct {
	suite.Suite

	// entry is the audit entry of the fix that the manager ran.
	entry audit.Entry
}

type (
	noteIn struct {
		Text string `json:"text" validate:"required"`
	}
	noteOut struct {
		Changed bool `json:"changed"`
	}
	notes struct{}
)

func setNote(
	_ context.Context,
	_ *notes,
	_ noteIn,
) (noteOut, error) {
	return noteOut{}, nil
}

// registerNote registers acme.note, a behavior with one write.
func registerNote() *behavior.Behavior {
	return behavior.Register(behavior.Define("acme.note", "The note of the host",
		behavior.Node,
		behavior.Write("update", setNote),
	))
}

func (s *FixPublicTestSuite) TearDownTest() {
	unregisterAll()
}

func (s *FixPublicTestSuite) TestAllows() {
	tests := []struct {
		name         string
		validateFunc func(def *internalreconciler.Definition)
	}{
		{
			name: "when the reconciler fixes a behavior, its principal has the permission",
			validateFunc: func(def *internalreconciler.Definition) {
				s.Equal([]types.Permission{"acme.note:write"}, def.Allows)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := reconciler.Register(reconciler.Define(
				"acme-allows", "Fixes a thing.", reconciler.RunStep,
				reconciler.Allows(types.Permission("acme.note:write")),
				reconciler.Audits("acme.note.update"),
			))
			tc.validateFunc(internalreconciler.Lookup(r.Name()))
		})
	}
}

func (s *FixPublicTestSuite) TestAudits() {
	tests := []struct {
		name         string
		opt          reconciler.Option
		validateFunc func(def *internalreconciler.Definition)
	}{
		{
			name: "when the reconciler names its actions, the definition has them",
			opt:  reconciler.Audits("acme.note.update", "acme.note.delete"),
			validateFunc: func(def *internalreconciler.Definition) {
				s.Equal([]string{"acme.note.update", "acme.note.delete"}, def.Audits)
				s.Empty(internalreconciler.Validate(def))
			},
		},
		{
			name: "when the reconciler says why it writes no entry, the definition has the reason",
			opt:  reconciler.NoAudit("only reads"),
			validateFunc: func(def *internalreconciler.Definition) {
				s.Equal("only reads", def.NoAudit)
				s.Empty(internalreconciler.Validate(def))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := reconciler.Register(reconciler.Define(
				"acme-audits", "Fixes a thing.", reconciler.RunStep,
				reconciler.Kind("Note"), reconciler.Every(time.Minute), tc.opt,
			))
			defer internalreconciler.Unregister(r.Name())
			tc.validateFunc(internalreconciler.Lookup(r.Name()))
		})
	}
}

func (s *FixPublicTestSuite) TestFix() {
	tests := []struct {
		name         string
		fix          func() (reconciler.Fixed, error)
		validateFunc func(out reconciler.Fixed, err error)
	}{
		{
			name: "when the behavior is not registered, the key ends",
			fix: func() (reconciler.Fixed, error) {
				return s.direct(behavior.Lookup("acme.none"), "update")
			},
			validateFunc: func(_ reconciler.Fixed, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
				s.ErrorContains(err, "no behavior acme.none")
			},
		},
		{
			name:         "when the behavior has no such method, the key ends",
			fix:          func() (reconciler.Fixed, error) { return s.direct(registerNote(), "delete") },
			validateFunc: func(_ reconciler.Fixed, err error) { s.ErrorIs(err, reconciler.ErrEnded) },
		},
		{
			name: "when the request comes from no reconciler, the fix sends no job",
			fix:  func() (reconciler.Fixed, error) { return s.direct(registerNote(), "update") },
			validateFunc: func(out reconciler.Fixed, err error) {
				s.ErrorIs(err, internalreconciler.ErrDeps)
				s.Equal(reconciler.Fixed{}, out)
			},
		},
		{
			name: "when the manager runs the reconciler, the job and the audit entry are its own",
			fix:  s.throughTheManager,
			validateFunc: func(out reconciler.Fixed, err error) {
				s.Require().NoError(err)
				s.Equal("job-1", out.JobID)
				s.Equal(audit.ActorReconciler, s.entry.Actor)
				s.Equal("reconciler:acme-fixer", s.entry.User)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer internalbehavior.Unregister("acme.note")
			tc.validateFunc(tc.fix())
		})
	}
}

// direct is a fix of method of b with a request that no reconciler made.
func (s *FixPublicTestSuite) direct(
	b *behavior.Behavior,
	method string,
) (reconciler.Fixed, error) {
	return reconciler.Fix(context.Background(), reconciler.Request{Key: "web-01"}, b, method,
		"web-01", noteIn{Text: "hi"})
}

// throughTheManager runs a reconciler of the kit as the manager of a process
// runs it. Its Fix sends the job of the method to the target, with the
// input, which the mock of the jobs expects, and s.entry is the entry that
// the audit got.
func (s *FixPublicTestSuite) throughTheManager() (reconciler.Fixed, error) {
	ctrl := gomock.NewController(s.T())
	jobs := jobmocks.NewMockJobClient(ctrl)
	audits := auditmocks.NewMockWriter(ctrl)
	note := registerNote()
	jobs.EXPECT().Modify(gomock.Any(), "web-01", job.CategoryBehavior,
		job.OperationType("behavior.acme.note.update"), noteIn{Text: "hi"}).
		Return("job-1", &job.Response{
			Hostname: "web-01",
			Status:   types.AgentJobStatusCompleted,
			Data:     []byte(`{"changed":true}`),
		}, nil)
	audits.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, e audit.Entry) error {
			s.entry = e

			return nil
		})
	var fixed reconciler.Fixed
	var fixErr error
	// done closes after the one run of Once, so the test waits for it and
	// starts no second run, which the mock of the jobs would refuse.
	done := make(chan struct{})
	r := reconciler.Register(reconciler.Define(
		"acme-fixer", "Fixes the note.",
		func(ctx context.Context, _ struct{}, req reconciler.Request) (reconciler.Result, error) {
			fixed, fixErr = reconciler.Fix(ctx, req, note, "update", "web-01", noteIn{Text: "hi"})
			close(done)

			return reconciler.Result{}, nil
		},
		reconciler.InAgent(),
		reconciler.Once(),
		reconciler.Allows(note.Permission(types.VerbWrite)),
		reconciler.Audits("acme.note.update"),
	))
	m, err := internalreconciler.New(internalreconciler.Config{
		Process:     internalreconciler.ProcessAgent,
		Definitions: []*internalreconciler.Definition{internalreconciler.Lookup(r.Name())},
		Jobs:        jobs,
		Audit:       audits,
	})
	s.Require().NoError(err)
	ctx := context.Background()
	m.Start(ctx)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		s.Fail("the reconciler did not run")
	}
	m.Stop(ctx)

	return fixed, fixErr
}

func (s *FixPublicTestSuite) TestEnded() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a reconcile cannot succeed, it is ended",
			validateFunc: func() {
				s.ErrorIs(reconciler.Ended(context.Canceled), reconciler.ErrEnded)
				s.ErrorIs(reconciler.Ended(context.Canceled), context.Canceled)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestFixPublicTestSuite(t *testing.T) {
	suite.Run(t, new(FixPublicTestSuite))
}

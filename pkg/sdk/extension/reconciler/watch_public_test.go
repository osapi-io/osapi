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

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	internalreconciler "github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type WatchPublicTestSuite struct {
	suite.Suite
}

type (
	noteIn  struct{}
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

func (s *WatchPublicTestSuite) TestWatch() {
	tests := []struct {
		name         string
		opts         []reconciler.Option
		validateFunc func(def *internalreconciler.Definition)
	}{
		{
			name: "when the reconciler watches buckets of osapi, each is the bucket of the agent",
			opts: []reconciler.Option{
				reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
				reconciler.WatchKeys(reconciler.BucketCluster, "spec",
					func(string, []byte) []string { return []string{reconciler.Tick} }),
				reconciler.Watch(reconciler.BucketEnrollment, "*"),
				reconciler.Watch(reconciler.BucketState, "*"),
				reconciler.Watch(reconciler.BucketJobs, "*"),
			},
			validateFunc: func(def *internalreconciler.Definition) {
				s.Require().Len(def.Sources, 5)
				s.Equal(internalreconciler.BucketRegistry, def.Sources[0].Bucket)
				s.Equal("agents.>", def.Sources[0].Pattern)
				s.Equal(internalreconciler.BucketCluster, def.Sources[1].Bucket)
				s.Equal([]string{internalreconciler.Tick}, def.Sources[1].Keys("spec", nil))
				s.Equal(internalreconciler.BucketEnrollment, def.Sources[2].Bucket)
				s.Equal(internalreconciler.BucketState, def.Sources[3].Bucket)
				s.Equal(internalreconciler.BucketJobs, def.Sources[4].Bucket)
			},
		},
		{
			name: "when the reconciler fixes a behavior, its principal has the permission",
			opts: []reconciler.Option{reconciler.Allows(types.Permission("acme.note:write"))},
			validateFunc: func(def *internalreconciler.Definition) {
				s.Equal([]types.Permission{"acme.note:write"}, def.Allows)
			},
		},
	}

	for i, tc := range tests {
		s.Run(tc.name, func() {
			r := reconciler.Register(reconciler.Define(
				[]string{"acme-watch", "acme-allows"}[i], "Watches a thing.", reconciler.RunStep,
				tc.opts...,
			))
			tc.validateFunc(internalreconciler.Lookup(r.Name()))
		})
	}
}

func (s *WatchPublicTestSuite) TestFix() {
	tests := []struct {
		name         string
		b            func() *behavior.Behavior
		method       string
		validateFunc func(out reconciler.Fixed, err error)
	}{
		{
			name:   "when the behavior is not registered, the key ends",
			b:      func() *behavior.Behavior { return behavior.Lookup("acme.none") },
			method: "update",
			validateFunc: func(_ reconciler.Fixed, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
				s.ErrorContains(err, "no behavior acme.none")
			},
		},
		{
			name:   "when the behavior has no such method, the key ends",
			b:      registerNote,
			method: "delete",
			validateFunc: func(_ reconciler.Fixed, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
			},
		},
		{
			name:   "when the request comes from no reconciler, the fix sends no job",
			b:      registerNote,
			method: "update",
			validateFunc: func(out reconciler.Fixed, err error) {
				s.ErrorIs(err, internalreconciler.ErrDeps)
				s.Equal(reconciler.Fixed{}, out)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer internalbehavior.Unregister("acme.note")
			tc.validateFunc(reconciler.Fix(context.Background(), reconciler.Request{Key: "web-01"},
				tc.b(), tc.method, "web-01", nil))
		})
	}
}

func (s *WatchPublicTestSuite) TestEnded() {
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

// registerNote registers acme.note, a behavior with one write.
func registerNote() *behavior.Behavior {
	return behavior.Register(behavior.Define("acme.note", "The note of the host",
		behavior.Node,
		behavior.Write("update", setNote),
	))
}

func TestWatchPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WatchPublicTestSuite))
}

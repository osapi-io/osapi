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

	"github.com/stretchr/testify/suite"

	internalreconciler "github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

type WatchPublicTestSuite struct {
	suite.Suite
}

func (s *WatchPublicTestSuite) TearDownTest() {
	unregisterAll()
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
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := reconciler.Register(reconciler.Define(
				"acme-watch", "Watches a thing.", reconciler.RunStep,
				tc.opts...,
			))
			tc.validateFunc(internalreconciler.Lookup(r.Name()))
		})
	}
}

func TestWatchPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WatchPublicTestSuite))
}

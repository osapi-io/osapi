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
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	internalreconciler "github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

type ReconcilerPublicTestSuite struct {
	suite.Suite
}

func (s *ReconcilerPublicTestSuite) TearDownTest() {
	s.NoError(wiring.Take())
	unregisterAll()
}

// unregisterAll removes each reconciler that a test registered, so that a
// second run of the tests, such as go test -count=2, registers each one
// again. The binary of the tests has no other reconciler.
func unregisterAll() {
	for _, d := range internalreconciler.All() {
		internalreconciler.Unregister(d.Name)
	}
}

func (s *ReconcilerPublicTestSuite) TestDefine() {
	tests := []struct {
		name         string
		r            func() *reconciler.Reconciler
		validateFunc func(def *internalreconciler.Definition)
	}{
		{
			name: "when the reconciler runs in each agent at an interval",
			r: func() *reconciler.Reconciler {
				return reconciler.Register(reconciler.Define(
					"acme-renew", "Renews a thing.", reconciler.RunStep,
					reconciler.Kind("AcmeThing"),
					reconciler.InAgent(),
					reconciler.Every(time.Minute),
					reconciler.Each(),
					reconciler.Deadline(time.Second),
				))
			},
			validateFunc: func(def *internalreconciler.Definition) {
				s.Equal("Renews a thing.", def.Does)
				s.Equal("AcmeThing", def.Kind)
				s.Equal(internalreconciler.ProcessAgent, def.Process)
				s.Equal(internalreconciler.ModeEach, def.Mode)
				s.Equal(time.Second, def.Deadline)
				s.Equal([]internalreconciler.Source{{Every: time.Minute}}, def.Sources)
			},
		},
		{
			name: "when the reconciler runs once in the NATS server, with its workers",
			r: func() *reconciler.Reconciler {
				return reconciler.Register(reconciler.Define(
					"acme-once", "Does a thing once.", reconciler.RunStep,
					reconciler.InNATS(),
					reconciler.Once(),
					reconciler.Resync(time.Hour),
					reconciler.NoPause(),
					reconciler.Workers(3),
				))
			},
			validateFunc: func(def *internalreconciler.Definition) {
				s.Equal(internalreconciler.ProcessNATS, def.Process)
				s.Equal([]internalreconciler.Source{{Once: true}}, def.Sources)
				s.Equal(time.Hour, def.Resync)
				s.True(def.NoPause)
				s.Equal(3, def.Workers)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := tc.r()
			def := internalreconciler.Lookup(r.Name())
			s.Require().NotNil(def)
			tc.validateFunc(def)
		})
	}
}

func (s *ReconcilerPublicTestSuite) TestRegister() {
	tests := []struct {
		name         string
		validateFunc func(err error)
	}{
		{
			name: "when a second reconciler has the name, the error names the package of the test",
			validateFunc: func(err error) {
				s.ErrorContains(err,
					"registered by github.com/osapi-io/osapi/pkg/sdk/extension/reconciler_test")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			reconciler.Register(reconciler.Define("acme-twice", "x", reconciler.RunStep))
			reconciler.Register(reconciler.Define("acme-twice", "x", reconciler.RunStep))
			tc.validateFunc(wiring.Take())
		})
	}
}

func (s *ReconcilerPublicTestSuite) TestHandler() {
	tests := []struct {
		name         string
		reconciler   string
		err          error
		validateFunc func(got string, key string, loop string)
	}{
		{
			name:       "when the process runs the handler, it gets the deps and the key",
			reconciler: "acme-handle",
			validateFunc: func(got string, key string, loop string) {
				s.Equal("deps", got)
				s.Equal(internalreconciler.Tick, key)
				s.Empty(loop)
			},
		},
		{
			name:       "when the handler fails, the loop has its error",
			reconciler: "acme-fail",
			err:        errors.New("boom"),
			validateFunc: func(_ string, _ string, loop string) {
				s.Contains(loop, "boom")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got, key string
			r := reconciler.Define(
				tc.reconciler,
				"Handles a key.",
				func(_ context.Context, d string, req reconciler.Request) (reconciler.Result, error) {
					got, key = d, req.Key

					return reconciler.Result{Note: "noted"}, tc.err
				},
				reconciler.InAgent(),
				reconciler.Once(),
			)
			def := internalreconciler.Lookup(reconciler.Register(r).Name())
			s.Require().NoError(internalreconciler.Provide(def, func() string { return "deps" }))
			m, err := internalreconciler.New(internalreconciler.Config{
				Process:     internalreconciler.ProcessAgent,
				Definitions: []*internalreconciler.Definition{def},
			})
			s.Require().NoError(err)
			ctx := context.Background()
			m.Start(ctx)
			s.NoError(m.Wake(ctx, def.Name))
			m.Stop(ctx)
			tc.validateFunc(got, key, m.Loops()[0].LastErr)
		})
	}
}

func (s *ReconcilerPublicTestSuite) TestRunStep() {
	errBoom := errors.New("boom")
	tests := []struct {
		name         string
		err          error
		validateFunc func(res reconciler.Result, err error)
	}{
		{
			name: "when the step succeeds",
			validateFunc: func(res reconciler.Result, err error) {
				s.Equal(reconciler.Result{}, res)
				s.NoError(err)
			},
		},
		{
			name: "when the step fails",
			err:  errBoom,
			validateFunc: func(res reconciler.Result, err error) {
				s.Equal(reconciler.Result{}, res)
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(reconciler.RunStep(context.Background(),
				func(context.Context) error { return tc.err }, reconciler.Request{Key: "k"}))
		})
	}
}

func TestReconcilerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilerPublicTestSuite))
}

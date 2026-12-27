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

package agentfacts_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/reconcilers/agentfacts"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

type AgentFactsPublicTestSuite struct {
	suite.Suite
}

func (s *AgentFactsPublicTestSuite) TestReconcile() {
	errDown := errors.New("no bucket")
	tests := []struct {
		name string
		err  error
	}{
		{name: "when the facts are collected, the key runs again after the interval"},
		{name: "when the collection fails, it is the error, with the interval", err: errDown},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := agentfacts.Reconcile(
				context.Background(),
				agentfacts.Deps{Collect: func(context.Context) (time.Duration, error) {
					return time.Minute, tc.err
				}},
				reconciler.Request{Key: reconciler.Tick},
			)

			s.Equal(tc.err, err)
			s.Equal(reconciler.Result{RequeueAfter: time.Minute}, got)
		})
	}
}

func TestAgentFactsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AgentFactsPublicTestSuite))
}

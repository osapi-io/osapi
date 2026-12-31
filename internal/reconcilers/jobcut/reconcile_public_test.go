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

package jobcut_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/reconcilers/jobcut"
	"github.com/osapi-io/osapi/internal/reconcilers/jobcut/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

type ReconcilePublicTestSuite struct {
	suite.Suite
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name         string
		settleErr    error
		validateFunc func(reconciler.Result, error)
	}{
		{
			name: "when the cut is settled, the key is done",
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Zero(res)
			},
		},
		{
			name:      "when the settle fails, the key runs again after a backoff",
			settleErr: errors.New("nats down"),
			validateFunc: func(_ reconciler.Result, err error) {
				s.EqualError(err, "nats down")
				s.NotErrorIs(err, reconciler.ErrEnded)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			jobs := mocks.NewMockSettler(gomock.NewController(s.T()))
			jobs.EXPECT().SettleCut(gomock.Any(), "cut.job-2.m1").Return(tc.settleErr)

			res, err := jobcut.Reconcile(
				context.Background(),
				jobcut.Deps{Jobs: jobs},
				reconciler.Request{Key: "cut.job-2.m1"},
			)

			tc.validateFunc(res, err)
		})
	}
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}

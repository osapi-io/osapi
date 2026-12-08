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

package hostname_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/hostname"
	"github.com/osapi-io/osapi/internal/reconcilers/hostname/mocks"
)

type ReconcilePublicTestSuite struct {
	suite.Suite
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name         string
		followErr    error
		validateFunc func(reconciler.Result, error)
	}{
		{
			name: "when the record follows, or has nothing to follow, the key is done",
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Zero(res)
			},
		},
		{
			name:      "when another machine holds the name, the key ends",
			followErr: jobclient.ErrHostnameHeld,
			validateFunc: func(_ reconciler.Result, err error) {
				s.ErrorIs(err, reconciler.ErrEnded)
				s.ErrorIs(err, jobclient.ErrHostnameHeld)
			},
		},
		{
			name:      "when the store fails, the key runs again after a backoff",
			followErr: errors.New("kv: down"),
			validateFunc: func(_ reconciler.Result, err error) {
				s.EqualError(err, "kv: down")
				s.NotErrorIs(err, reconciler.ErrEnded)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			follower := mocks.NewMockFollower(ctrl)
			follower.EXPECT().FollowHostname(gomock.Any(), "agents.web-01").Return(tc.followErr)

			res, err := hostname.Reconcile(
				context.Background(),
				hostname.Deps{Jobs: follower},
				reconciler.Request{Key: "agents.web-01"},
			)

			tc.validateFunc(res, err)
		})
	}
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}

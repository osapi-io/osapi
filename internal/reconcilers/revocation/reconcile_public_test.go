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

package revocation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/revocation"
	"github.com/osapi-io/osapi/internal/reconcilers/revocation/mocks"
)

type ReconcilePublicTestSuite struct {
	suite.Suite
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name         string
		noRevoker    bool
		sendErr      error
		validateFunc func(reconciler.Result, error)
	}{
		{
			name: "when the send succeeds, the key is done",
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Zero(res)
			},
		},
		{
			name:    "when the send fails, the key runs again after a backoff",
			sendErr: errors.New("nats: no responders"),
			validateFunc: func(_ reconciler.Result, err error) {
				s.EqualError(err, "nats: no responders")
				s.NotErrorIs(err, reconciler.ErrEnded)
			},
		},
		{
			name:      "when the controller has no account JWT, it sends nothing",
			noRevoker: true,
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Zero(res)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			deps := revocation.Deps{}
			if !tc.noRevoker {
				sender := mocks.NewMockSender(ctrl)
				sender.EXPECT().Send(gomock.Any()).Return(tc.sendErr)
				deps.Revoker = sender
			}

			res, err := revocation.Reconcile(
				context.Background(),
				deps,
				reconciler.Request{Key: reconciler.Tick},
			)

			tc.validateFunc(res, err)
		})
	}
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}

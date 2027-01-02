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

package stalemachine_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	admissionmocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
	"github.com/osapi-io/osapi/internal/reconcilers/stalemachine"
	"github.com/osapi-io/osapi/internal/reconcilers/stalemachine/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

type ReconcilePublicTestSuite struct {
	suite.Suite
}

func (s *ReconcilePublicTestSuite) TestReconcile() {
	tests := []struct {
		name string
		// key is the key of the request: accepted.m-1 when it is empty.
		key          string
		noAdmission  bool
		wait         time.Duration
		deleteErr    error
		validateFunc func(reconciler.Result, error)
	}{
		{
			name: "when the machine has a deadline that is not past, it runs again at the deadline",
			wait: 59 * time.Minute,
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{RequeueAfter: 59 * time.Minute}, res)
			},
		},
		{
			name: "when the machine is deleted or has no deadline, the key is done",
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Zero(res)
			},
		},
		{
			name:      "when a read or the delete fails, the key runs again after a backoff",
			deleteErr: errors.New("kv down"),
			validateFunc: func(_ reconciler.Result, err error) {
				s.EqualError(err, "kv down")
				s.NotErrorIs(err, reconciler.ErrEnded)
			},
		},
		{
			name:        "when delete_after is not above zero, it deletes nothing",
			noAdmission: true,
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Zero(res)
			},
		},
		{
			name:        "when the record of a name is younger than the grace period, it runs again when it is older",
			key:         "name.d2ViLTA5",
			noAdmission: true,
			wait:        4 * time.Minute,
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Equal(reconciler.Result{RequeueAfter: 4 * time.Minute}, res)
			},
		},
		{
			name:        "when the record of a name is freed or stays, the key is done",
			key:         "name.d2ViLTA5",
			noAdmission: true,
			validateFunc: func(res reconciler.Result, err error) {
				s.NoError(err)
				s.Zero(res)
			},
		},
		{
			name:        "when the free of a name fails, the key runs again after a backoff",
			key:         "name.d2ViLTA5",
			noAdmission: true,
			deleteErr:   errors.New("kv down"),
			validateFunc: func(_ reconciler.Result, err error) {
				s.EqualError(err, "kv down")
				s.NotErrorIs(err, reconciler.ErrEnded)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			seen := admissionmocks.NewMockSeen(ctrl)
			names := mocks.NewMockFreer(ctrl)
			deps := stalemachine.Deps{
				Seen:  seen,
				After: time.Hour,
				Names: names,
				Grace: 5 * time.Minute,
			}
			key := tc.key
			if key == "" {
				key = "accepted.m-1"
			} else {
				names.EXPECT().
					FreeStaleName(gomock.Any(), "reconciler:stale-machine", key, 5*time.Minute).
					Return(tc.wait, tc.deleteErr)
			}
			if !tc.noAdmission {
				deleter := mocks.NewMockDeleter(ctrl)
				deleter.EXPECT().
					DeleteStale(gomock.Any(), seen, "m-1", time.Hour).
					Return(tc.wait, tc.deleteErr)
				deps.Admission = deleter
			}

			res, err := stalemachine.Reconcile(
				context.Background(),
				deps,
				reconciler.Request{Key: key},
			)

			tc.validateFunc(res, err)
		})
	}
}

func TestReconcilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilePublicTestSuite))
}

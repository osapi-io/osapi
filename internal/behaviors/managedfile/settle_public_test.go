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

package managedfile_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
)

type SettlePublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	state *providermocks.MockFileState
}

func (s *SettlePublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.state = providermocks.NewMockFileState(s.ctrl)
}

func (s *SettlePublicTestSuite) TestSettle() {
	pending := &managedfile.PendingState{
		SHA256:   "new",
		Metadata: map[string]string{"k": "v"},
		JobID:    "job-1",
	}
	tests := []struct {
		name         string
		state        *managedfile.State
		raw          string
		getErr       error
		putErr       error
		confirmed    bool
		validateFunc func(*managedfile.State, error)
	}{
		{
			name: "when the change is confirmed, it becomes the managed version",
			state: &managedfile.State{
				Path:         path,
				SHA256:       "old",
				UndeployedAt: "then",
				Pending:      pending,
			},
			confirmed: true,
			validateFunc: func(got *managedfile.State, err error) {
				s.Require().NoError(err)
				s.Equal("new", got.SHA256)
				s.Equal(map[string]string{"k": "v"}, got.Metadata)
				s.Empty(got.UndeployedAt)
				s.Equal("2026-01-02T03:04:05Z", got.DeployedAt)
				s.Nil(got.Pending)
			},
		},
		{
			name: "when a removal is confirmed, osapi stops managing the file",
			state: &managedfile.State{
				Path:    path,
				SHA256:  "old",
				Pending: &managedfile.PendingState{Removal: true, JobID: "job-1"},
			},
			confirmed: true,
			validateFunc: func(got *managedfile.State, err error) {
				s.Require().NoError(err)
				s.Equal("old", got.SHA256)
				s.Equal("2026-01-02T03:04:05Z", got.UndeployedAt)
			},
		},
		{
			name:  "when the change is rolled back, the managed version stays",
			state: &managedfile.State{Path: path, SHA256: "old", Pending: pending},
			validateFunc: func(got *managedfile.State, err error) {
				s.Require().NoError(err)
				s.Equal("old", got.SHA256)
				s.Nil(got.Pending)
			},
		},
		{
			name: "when the pending change is of another job, the record stays",
			state: &managedfile.State{
				Path:    path,
				SHA256:  "old",
				Pending: &managedfile.PendingState{JobID: "job-2"},
			},
			validateFunc: func(got *managedfile.State, err error) {
				s.NoError(err)
				s.Nil(got, "nothing is written")
			},
		},
		{
			name:   "when there is no record, nothing is written",
			getErr: jetstream.ErrKeyNotFound,
			validateFunc: func(got *managedfile.State, err error) {
				s.NoError(err)
				s.Nil(got)
			},
		},
		{
			name:   "when the store cannot be read, it is an error",
			getErr: errors.New("timeout"),
			validateFunc: func(_ *managedfile.State, err error) {
				s.ErrorContains(err, "read state: timeout")
			},
		},
		{
			name: "when the record is not JSON, it is an error",
			raw:  "{",
			validateFunc: func(_ *managedfile.State, err error) {
				s.ErrorIs(err, managedfile.ErrUnreadable)
			},
		},
		{
			name:   "when the record cannot be written, it is an error",
			state:  &managedfile.State{Path: path, Pending: pending},
			putErr: errors.New("full"),
			validateFunc: func(_ *managedfile.State, err error) {
				s.ErrorContains(err, "update state: full")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			raw := tc.raw
			if tc.state != nil {
				b, _ := json.Marshal(tc.state)
				raw = string(b)
			}
			if tc.getErr != nil {
				s.state.EXPECT().
					KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, tc.getErr)
			} else {
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return([]byte(raw))
				s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).Return(e, nil)
			}
			var written *managedfile.State
			s.state.EXPECT().
				KVPut(gomock.Any(), "file-state", gomock.Any(), gomock.Any()).
				AnyTimes().
				DoAndReturn(func(_ context.Context, _ string, _ string, v []byte) (uint64, error) {
					written = &managedfile.State{}
					_ = json.Unmarshal(v, written)

					return 1, tc.putErr
				})
			err := managedfile.Settle(context.Background(), s.state, "file-state", "web-01",
				path, "job-1", tc.confirmed, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
			tc.validateFunc(written, err)
		})
	}
}

func (s *SettlePublicTestSuite) TestSettleMarshal() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the record cannot be encoded, it is an error",
			validateFunc: func() {
				managedfile.SetMarshalJSON(failMarshal)
				defer managedfile.ResetMarshalJSON()
				b, _ := json.Marshal(
					managedfile.State{
						Path:    path,
						Pending: &managedfile.PendingState{JobID: "job-1"},
					},
				)
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return(b)
				s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).Return(e, nil)
				s.ErrorContains(
					managedfile.Settle(context.Background(), s.state, "file-state", "web-01",
						path, "job-1", true, time.Now()),
					"marshal state",
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestSettlePublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(SettlePublicTestSuite))
}

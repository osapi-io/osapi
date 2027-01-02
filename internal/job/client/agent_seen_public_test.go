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

package client_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/record"
)

type AgentSeenPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	nc   *jobmocks.MockNATSClient
}

func TestAgentSeenPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AgentSeenPublicTestSuite))
}

func (s *AgentSeenPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.ctrl)
}

func (s *AgentSeenPublicTestSuite) client(
	stateBucket string,
) *client.Client {
	c, err := newTrusted(s.nc, &client.Options{
		Timeout: time.Second, JobsBucket: "jobs", StateBucket: stateBucket,
	})
	s.Require().NoError(err)

	return c
}

func (s *AgentSeenPublicTestSuite) TestWriteAgentSeen() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the state bucket is set writes the time under the key form of the machine ID, signed",
			validateFunc: func() {
				var stored []byte
				s.nc.EXPECT().KVPut(gomock.Any(), "state", "seen.m_1", gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, v []byte) (uint64, error) {
						stored = v
						return 1, nil
					})

				s.Require().NoError(s.client("state").WriteAgentSeen(context.Background(), "M-1"))
				r, err := record.Open(stored, "state", "seen.m_1", "m_1")
				s.Require().NoError(err)
				s.Require().NoError(r.Verify([]pki.PublicKey{testControllerPub}))
				var t time.Time
				s.Require().NoError(t.UnmarshalText(r.Value))
				s.WithinDuration(time.Now(), t, 5*time.Second)
			},
		},
		{
			name: "when the write fails returns the error",
			validateFunc: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "state", "seen.m_1", gomock.Any()).
					Return(uint64(0), errors.New("kv down"))

				s.ErrorContains(
					s.client("state").WriteAgentSeen(context.Background(), "m-1"),
					"write last seen: kv down",
				)
			},
		},
		{
			name: "when there is no state bucket returns an error",
			validateFunc: func() {
				s.ErrorContains(
					s.client("").WriteAgentSeen(context.Background(), "m-1"),
					"not configured",
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *AgentSeenPublicTestSuite) TestAgentsLastSeen() {
	at := time.Date(2026, 11, 19, 1, 0, 0, 0, time.UTC)

	s.Run(
		"when the bucket has times returns them by machine ID, leaving out those that do not read",
		func() {
			s.nc.EXPECT().KVKeys(gomock.Any(), "state", "seen.>").
				Return([]string{"seen.m-1", "seen.bad", "seen.gone", "seen.forged"}, nil)
			good := jobmocks.NewMockKeyValueEntry(s.ctrl)
			text, err := at.MarshalText()
			s.Require().NoError(err)
			good.EXPECT().Value().Return(text)
			s.nc.EXPECT().KVGet(gomock.Any(), "state", "seen.m-1").Return(good, nil)
			bad := jobmocks.NewMockKeyValueEntry(s.ctrl)
			bad.EXPECT().Value().Return([]byte("yesterday"))
			s.nc.EXPECT().KVGet(gomock.Any(), "state", "seen.bad").Return(bad, nil)
			s.nc.EXPECT().
				KVGet(gomock.Any(), "state", "seen.gone").
				Return(nil, errors.New("not found"))
			forged := jobmocks.NewMockKeyValueEntry(s.ctrl)
			forged.EXPECT().
				Value().
				Return(sealed(testControllerPriv, "state", "seen.forged", "forged", text))
			s.nc.EXPECT().KVGet(gomock.Any(), "state", "seen.forged").Return(forged, nil)

			got, err := s.client("state").AgentsLastSeen(context.Background())

			s.Require().NoError(err)
			s.Equal(map[string]time.Time{"m-1": at}, got)
		},
	)

	s.Run("when the keys cannot be listed returns the error", func() {
		s.nc.EXPECT().KVKeys(gomock.Any(), "state", "seen.>").Return(nil, errors.New("kv down"))

		_, err := s.client("state").AgentsLastSeen(context.Background())

		s.ErrorContains(err, "list last seen: kv down")
	})

	s.Run("when there is no state bucket returns none", func() {
		got, err := s.client("").AgentsLastSeen(context.Background())

		s.Require().NoError(err)
		s.Empty(got)
	})
}

func (s *AgentSeenPublicTestSuite) TestAgentLastSeen() {
	at := time.Date(2026, 11, 19, 1, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		stateBucket  string
		setup        func()
		validateFunc func(time.Time, error)
	}{
		{
			name:        "when the machine reported returns the time",
			stateBucket: "state",
			setup: func() {
				entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
				text, err := at.MarshalText()
				s.Require().NoError(err)
				entry.EXPECT().Value().Return(text)
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "seen.m_1").Return(entry, nil)
			},
			validateFunc: func(got time.Time, err error) {
				s.Require().NoError(err)
				s.Equal(at, got)
			},
		},
		{
			name:        "when the machine never reported returns the zero time",
			stateBucket: "state",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "seen.m_1").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(got time.Time, err error) {
				s.Require().NoError(err)
				s.True(got.IsZero())
			},
		},
		{
			name:        "when the value does not read returns the zero time",
			stateBucket: "state",
			setup: func() {
				entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
				entry.EXPECT().Value().Return([]byte("yesterday"))
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "seen.m_1").Return(entry, nil)
			},
			validateFunc: func(got time.Time, err error) {
				s.Require().NoError(err)
				s.True(got.IsZero())
			},
		},
		{
			name:        "when the read fails returns the error",
			stateBucket: "state",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "seen.m_1").
					Return(nil, errors.New("kv down"))
			},
			validateFunc: func(_ time.Time, err error) {
				s.EqualError(err, "read last seen of m-1: kv down")
			},
		},
		{
			name:        "when the record is of a different machine, it is ignored and the error",
			stateBucket: "state",
			setup: func() {
				entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
				text, err := at.MarshalText()
				s.Require().NoError(err)
				entry.EXPECT().
					Value().
					Return(sealed(testAgentPriv, "state", "seen.m_2", "m_2", text))
				s.nc.EXPECT().KVGet(gomock.Any(), "state", "seen.m_1").Return(entry, nil)
			},
			validateFunc: func(_ time.Time, err error) {
				s.ErrorIs(err, client.ErrRecordIgnored)
				s.ErrorIs(err, record.ErrWrongPlace)
			},
		},
		{
			name: "when there is no state bucket returns the zero time",
			validateFunc: func(got time.Time, err error) {
				s.Require().NoError(err)
				s.True(got.IsZero())
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setup != nil {
				tt.setup()
			}

			got, err := s.client(tt.stateBucket).AgentLastSeen(context.Background(), "m-1")

			tt.validateFunc(got, err)
		})
	}
}

func (s *AgentSeenPublicTestSuite) TestAgentRegistered() {
	tests := []struct {
		name           string
		registryBucket string
		setup          func()
		validateFunc   func(bool, error)
	}{
		{
			name:           "when the agent is in the registry returns true",
			registryBucket: "registry",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "registry", "agents.m_1").
					Return(jobmocks.NewMockKeyValueEntry(s.ctrl), nil)
			},
			validateFunc: func(got bool, err error) {
				s.Require().NoError(err)
				s.True(got)
			},
		},
		{
			name:           "when the heartbeat expired returns false",
			registryBucket: "registry",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "registry", "agents.m_1").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(got bool, err error) {
				s.Require().NoError(err)
				s.False(got)
			},
		},
		{
			name:           "when the read fails returns the error",
			registryBucket: "registry",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "registry", "agents.m_1").
					Return(nil, errors.New("kv down"))
			},
			validateFunc: func(_ bool, err error) {
				s.EqualError(err, "read agent m-1: kv down")
			},
		},
		{
			name: "when there is no registry returns an error",
			validateFunc: func(_ bool, err error) {
				s.EqualError(err, "agent registry not configured")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setup != nil {
				tt.setup()
			}
			c, err := client.New(slog.Default(), s.nc, &client.Options{
				Timeout: time.Second, JobsBucket: "jobs", RegistryBucket: tt.registryBucket,
			})
			s.Require().NoError(err)

			got, err := c.AgentRegistered(context.Background(), "m-1")

			tt.validateFunc(got, err)
		})
	}
}

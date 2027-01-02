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
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type AgentDrainPublicTestSuite struct {
	suite.Suite

	mockCtrl       *gomock.Controller
	mockNATSClient *jobmocks.MockNATSClient
	ctx            context.Context
}

func (s *AgentDrainPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNATSClient = jobmocks.NewMockNATSClient(s.mockCtrl)
	s.ctx = context.Background()
}

func (s *AgentDrainPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *AgentDrainPublicTestSuite) newClientWithState() *client.Client {
	opts := &client.Options{
		Timeout:      30 * time.Second,
		JobsBucket:   "jobs",
		ConfigBucket: "reconcile",
	}
	c, err := newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)

	return c
}

func (s *AgentDrainPublicTestSuite) newClientWithoutState() *client.Client {
	opts := &client.Options{
		Timeout:    30 * time.Second,
		JobsBucket: "jobs",
	}
	c, err := newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)

	return c
}

func (s *AgentDrainPublicTestSuite) TestCheckDrainFlag() {
	tests := []struct {
		name         string
		hostname     string
		useState     bool
		setupMocks   func(*jobmocks.MockNATSClient)
		validateFunc func(string, error)
	}{
		{
			name:     "when drain flag exists returns its value",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte("upgrade"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.server1").
					Return(entry, nil)
			},
			validateFunc: func(got string, err error) {
				s.NoError(err)
				s.Equal("upgrade", got)
			},
		},
		{
			name:     "when drain flag missing returns false",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.server1").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(got string, err error) {
				s.NoError(err)
				s.Empty(got)
			},
		},
		{
			name:     "when the flag cannot be read returns the error",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.server1").
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(got string, err error) {
				s.ErrorContains(err, "read the drain flag of server1: nats: timeout")
				s.Empty(got)
			},
		},
		{
			name:     "when there is no reconcile bucket returns false",
			hostname: "server1",
			useState: false,
			validateFunc: func(got string, err error) {
				s.NoError(err)
				s.Empty(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var jobsClient *client.Client
			if tt.useState {
				if tt.setupMocks != nil {
					tt.setupMocks(s.mockNATSClient)
				}
				jobsClient = s.newClientWithState()
			} else {
				jobsClient = s.newClientWithoutState()
			}

			tt.validateFunc(jobsClient.CheckDrainFlag(s.ctx, tt.hostname))
		})
	}
}

func (s *AgentDrainPublicTestSuite) TestSetDrainFlag() {
	tests := []struct {
		name         string
		hostname     string
		useState     bool
		setupMocks   func(*jobmocks.MockNATSClient)
		validateFunc func(error)
	}{
		{
			name:     "when write succeeds sets drain flag",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "reconcile", "drain.server1", []byte("1")).
					Return(uint64(1), nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "when KV put fails returns error",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "reconcile", "drain.server1", []byte("1")).
					Return(uint64(0), errors.New("kv connection failed"))
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "set drain flag")
			},
		},
		{
			name:     "when there is no reconcile bucket returns error",
			hostname: "server1",
			useState: false,
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "reconcile bucket not configured")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var jobsClient *client.Client
			if tt.useState {
				if tt.setupMocks != nil {
					tt.setupMocks(s.mockNATSClient)
				}
				jobsClient = s.newClientWithState()
			} else {
				jobsClient = s.newClientWithoutState()
			}

			tt.validateFunc(jobsClient.SetDrainFlag(s.ctx, tt.hostname))
		})
	}
}

func (s *AgentDrainPublicTestSuite) TestDeleteDrainFlag() {
	tests := []struct {
		name         string
		hostname     string
		useState     bool
		setupMocks   func(*jobmocks.MockNATSClient)
		validateFunc func(error)
	}{
		{
			name:     "when delete succeeds removes drain flag",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVDelete(gomock.Any(), "reconcile", "drain.server1").
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "when KV delete fails returns error",
			hostname: "server1",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVDelete(gomock.Any(), "reconcile", "drain.server1").
					Return(errors.New("kv connection failed"))
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "delete drain flag")
			},
		},
		{
			name:     "when there is no reconcile bucket returns error",
			hostname: "server1",
			useState: false,
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "reconcile bucket not configured")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var jobsClient *client.Client
			if tt.useState {
				if tt.setupMocks != nil {
					tt.setupMocks(s.mockNATSClient)
				}
				jobsClient = s.newClientWithState()
			} else {
				jobsClient = s.newClientWithoutState()
			}

			tt.validateFunc(jobsClient.DeleteDrainFlag(s.ctx, tt.hostname))
		})
	}
}

func (s *AgentDrainPublicTestSuite) TestCordon() {
	entry := func(value string) jetstream.KeyValueEntry {
		e := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
		e.EXPECT().Value().Return([]byte(value))

		return e
	}
	// exists makes the create find a flag.
	exists := func() *gomock.Call {
		return s.mockNATSClient.EXPECT().
			KVCreate(gomock.Any(), "reconcile", "drain.m1", []byte("upgrade")).
			Return(uint64(0), jetstream.ErrKeyExists)
	}
	tests := []struct {
		name         string
		useState     bool
		setupMocks   func()
		validateFunc func(bool, error)
	}{
		{
			name:     "when the agent has no drain flag, it writes the flag of a cordon",
			useState: true,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVCreate(gomock.Any(), "reconcile", "drain.m1", []byte("upgrade")).
					Return(uint64(1), nil)
			},
			validateFunc: func(ours bool, err error) {
				s.NoError(err)
				s.True(ours)
			},
		},
		{
			name:     "when the agent has a drain flag already, the drain stays the one of a person",
			useState: true,
			setupMocks: func() {
				exists()
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.m1").Return(entry("1"), nil)
			},
			validateFunc: func(ours bool, err error) {
				s.NoError(err)
				s.False(ours)
			},
		},
		{
			name:     "when an earlier upgrade left its cordon, the cordon is its own",
			useState: true,
			setupMocks: func() {
				exists()
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.m1").Return(entry("upgrade"), nil)
			},
			validateFunc: func(ours bool, err error) {
				s.NoError(err)
				s.True(ours)
			},
		},
		{
			name:     "when the flag has an empty value, it is not a cordon and the write stops",
			useState: true,
			setupMocks: func() {
				gomock.InOrder(
					exists(),
					s.mockNATSClient.EXPECT().
						KVGet(gomock.Any(), "reconcile", "drain.m1").Return(entry(""), nil),
				)
			},
			validateFunc: func(ours bool, err error) {
				s.NoError(err)
				s.False(ours)
			},
		},
		{
			name:     "when the flag goes between the write and the read, it writes the flag again",
			useState: true,
			setupMocks: func() {
				gomock.InOrder(
					exists(),
					s.mockNATSClient.EXPECT().
						KVGet(gomock.Any(), "reconcile", "drain.m1").
						Return(nil, jetstream.ErrKeyNotFound),
					s.mockNATSClient.EXPECT().
						KVCreate(gomock.Any(), "reconcile", "drain.m1", []byte("upgrade")).
						Return(uint64(2), nil),
				)
			},
			validateFunc: func(ours bool, err error) {
				s.NoError(err)
				s.True(ours)
			},
		},
		{
			name:     "when the read of the flag fails, it is the error",
			useState: true,
			setupMocks: func() {
				exists()
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.m1").
					Return(nil, errors.New("nats down"))
			},
			validateFunc: func(ours bool, err error) {
				s.EqualError(err, "read the drain flag of m1: nats down")
				s.False(ours)
			},
		},
		{
			name:     "when the write fails, it is the error",
			useState: true,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVCreate(gomock.Any(), "reconcile", "drain.m1", []byte("upgrade")).
					Return(uint64(0), errors.New("kv connection failed"))
			},
			validateFunc: func(ours bool, err error) {
				s.EqualError(err, "cordon m1: kv connection failed")
				s.False(ours)
			},
		},
		{
			name: "when there is no reconcile bucket, it is the error",
			validateFunc: func(_ bool, err error) {
				s.EqualError(err, "reconcile bucket not configured")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			jobsClient := s.newClientWithoutState()
			if tt.useState {
				tt.setupMocks()
				jobsClient = s.newClientWithState()
			}

			tt.validateFunc(jobsClient.Cordon(s.ctx, "m1"))
		})
	}
}

func (s *AgentDrainPublicTestSuite) TestUncordon() {
	entry := func(value string) jetstream.KeyValueEntry {
		e := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
		e.EXPECT().Value().Return([]byte(value))

		return e
	}
	tests := []struct {
		name         string
		useState     bool
		setupMocks   func()
		validateFunc func(bool, error)
	}{
		{
			name:     "when the flag is of a cordon, it deletes it",
			useState: true,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.m1").Return(entry("upgrade"), nil)
				s.mockNATSClient.EXPECT().
					KVDelete(gomock.Any(), "reconcile", "drain.m1").
					Return(nil)
			},
			validateFunc: func(took bool, err error) {
				s.NoError(err)
				s.True(took)
			},
		},
		{
			name:     "when a person drained the agent, the flag stays",
			useState: true,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.m1").Return(entry("1"), nil)
			},
			validateFunc: func(took bool, err error) {
				s.NoError(err)
				s.False(took)
			},
		},
		{
			name:     "when there is no flag, there is nothing to take back",
			useState: true,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.m1").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(took bool, err error) {
				s.NoError(err)
				s.False(took)
			},
		},
		{
			name:     "when the read fails, it is the error",
			useState: true,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.m1").
					Return(nil, errors.New("nats down"))
			},
			validateFunc: func(took bool, err error) {
				s.EqualError(err, "uncordon m1: nats down")
				s.False(took)
			},
		},
		{
			name:     "when the delete fails, it is the error",
			useState: true,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.m1").Return(entry("upgrade"), nil)
				s.mockNATSClient.EXPECT().
					KVDelete(gomock.Any(), "reconcile", "drain.m1").Return(errors.New("nats down"))
			},
			validateFunc: func(took bool, err error) {
				s.EqualError(err, "uncordon m1: nats down")
				s.False(took)
			},
		},
		{
			name: "when there is no reconcile bucket, it is the error",
			validateFunc: func(_ bool, err error) {
				s.EqualError(err, "reconcile bucket not configured")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			jobsClient := s.newClientWithoutState()
			if tt.useState {
				tt.setupMocks()
				jobsClient = s.newClientWithState()
			}

			tt.validateFunc(jobsClient.Uncordon(s.ctx, "m1"))
		})
	}
}

func (s *AgentDrainPublicTestSuite) TestOverlayDrainState() {
	tests := []struct {
		name         string
		useState     bool
		setupMocks   func(*jobmocks.MockNATSClient)
		validateFunc func(types.AgentState)
	}{
		{
			name:     "when drain flag exists and the agent has not applied it is Draining",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte("1"))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(entry, nil)
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentDraining, got)
			},
		},
		{
			name:     "when drain flag missing the agent with no state is Ready",
			useState: true,
			setupMocks: func(_ *jobmocks.MockNATSClient) {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "reconcile", "drain.abc123").
					Return(nil, errors.New("key not found"))
			},
			validateFunc: func(got types.AgentState) {
				s.Equal(types.AgentReady, got)
			},
		},
		{
			name:     "when there is no reconcile bucket keeps original state",
			useState: false,
			validateFunc: func(got types.AgentState) {
				s.Empty(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// Set up the registry KV to return agent data with machine_id
			entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
			entry.EXPECT().Value().Return(agentRegistrationJSON("server1"))
			s.mockNATSClient.EXPECT().
				KVGet(gomock.Any(), "registry", "agents.abc123").
				Return(entry, nil)

			opts := &client.Options{
				Timeout:        30 * time.Second,
				JobsBucket:     "jobs",
				RegistryBucket: "registry",
			}

			if tt.useState {
				if tt.setupMocks != nil {
					tt.setupMocks(s.mockNATSClient)
				}
				opts.StateBucket = "state"
				opts.ConfigBucket = "reconcile"
				// GetAgent also calls GetAgentTimeline which uses stateKV
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "state", "timeline.abc123.>").
					Return([]string{}, nil)
			}

			jobsClient, err := client.New(
				slog.Default(),
				s.mockNATSClient,
				opts,
			)
			s.Require().NoError(err)

			info, err := jobsClient.GetAgent(s.ctx, "abc123")
			s.NoError(err)
			tt.validateFunc(info.State)
		})
	}
}

func TestAgentDrainPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AgentDrainPublicTestSuite))
}

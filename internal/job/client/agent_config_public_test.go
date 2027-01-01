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
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type AgentConfigPublicTestSuite struct {
	suite.Suite
	ctrl *gomock.Controller
	nc   *jobmocks.MockNATSClient
	// previous is the tracer provider before a row, which TearDownSubTest
	// puts back.
	previous trace.TracerProvider
}

// errReplicatedConflict is the error of an update at a revision that is not
// the last one on a replicated bucket while another write of the key is in
// progress: the server's error 10164 and jetstream.ErrKeyRevisionMismatch,
// with no ErrKeyExists.
var errReplicatedConflict = fmt.Errorf("%w: %w",
	&jetstream.APIError{Code: 400, ErrorCode: 10164, Description: "wrong last sequence"},
	jetstream.ErrKeyRevisionMismatch)

func TestAgentConfigPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AgentConfigPublicTestSuite))
}

func (s *AgentConfigPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.ctrl)
	s.previous = otel.GetTracerProvider()
}

func (s *AgentConfigPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

func (s *AgentConfigPublicTestSuite) client(
	bucket string,
) *client.Client {
	c, err := newTrusted(
		s.nc,
		&client.Options{
			Timeout: time.Second, JobsBucket: "jobs", StateBucket: bucket, ConfigBucket: bucket,
		},
	)
	s.Require().NoError(err)

	return c
}

// entry is a KV entry with value v.
func (s *AgentConfigPublicTestSuite) entry(
	v []byte,
) jetstream.KeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return(v).AnyTimes()
	e.EXPECT().Revision().Return(uint64(7)).AnyTimes()

	return e
}

// signedConfig is the value of the config of m-1 in the config bucket, as
// the controller writes it: cfg for machine, signed with priv.
func signedConfig(
	machine string,
	cfg job.AgentConfig,
	priv pki.PrivateKey,
) []byte {
	payload, _ := json.Marshal(struct {
		MachineID string          `json:"machine_id"`
		Config    job.AgentConfig `json:"config"`
	}{machine, cfg})
	data, _ := json.Marshal(struct {
		MachineID string          `json:"machine_id"`
		Config    job.AgentConfig `json:"config"`
		Signature []byte          `json:"signature"`
	}{machine, cfg, pki.Sign(priv, append([]byte("osapi-agent-config-v1\n"), payload...))})

	return data
}

func (s *AgentConfigPublicTestSuite) TestGetAgentConfig() {
	ctx := context.Background()
	web := job.AgentConfig{Version: 2, Labels: map[string]string{"group": "web"}}
	_, otherPriv, err := pki.GenerateKey()
	s.Require().NoError(err)
	tests := []struct {
		name     string
		bucket   string
		noSigner bool
		setup    func()
		want     job.AgentConfig
		wantErr  string
	}{
		{name: "when no config bucket is set", wantErr: "agent config bucket not configured"},
		{name: "when the agent has no config, it is version 0", bucket: "reconcile", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
				Return(nil, jetstream.ErrKeyNotFound)
		}},
		{
			name:   "when the controller signed the config for the agent, it is the config",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(s.entry(signedConfig("m-1", web, testControllerPriv)), nil)
			},
			want: web,
		},
		{
			name:   "when a key that is not the controller's signed the config, it is refused",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(s.entry(signedConfig("m-1", web, otherPriv)), nil)
			},
			wantErr: "the config of m-1 is not signed by a key of the controller",
		},
		{
			name:   "when the config has no signature, it is refused",
			bucket: "reconcile",
			setup: func() {
				unsigned, err := json.Marshal(struct {
					MachineID string          `json:"machine_id"`
					Config    job.AgentConfig `json:"config"`
				}{"m-1", web})
				s.Require().NoError(err)
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(s.entry(unsigned), nil)
			},
			wantErr: "is not signed by a key of the controller",
		},
		{
			name:   "when the config names a different machine, it is refused",
			bucket: "reconcile",
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(s.entry(signedConfig("m-2", web, testControllerPriv)), nil)
			},
			wantErr: `the config of m-1 names the machine "m-2"`,
		},
		{
			name:     "when the client has no signer, it trusts no config",
			bucket:   "reconcile",
			noSigner: true,
			setup: func() {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(s.entry(signedConfig("m-1", web, testControllerPriv)), nil)
			},
			wantErr: "is not signed by a key of the controller",
		},
		{name: "when the bucket cannot be read", bucket: "reconcile", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
				Return(nil, errors.New("nats down"))
		}, wantErr: "read the config of m-1: nats down"},
		{name: "when the config is not JSON", bucket: "reconcile", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
				Return(s.entry([]byte("{")), nil)
		}, wantErr: "the config of m-1"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setup != nil {
				tt.setup()
			}
			c := s.client(tt.bucket)
			if tt.noSigner {
				c.SetPKISigner(nil)
			}
			got, err := c.GetAgentConfig(ctx, "m-1", "web-01")
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tt.want, got)
		})
	}
}

func (s *AgentConfigPublicTestSuite) TestSetAgentConfig() {
	ctx := context.Background()
	labels := map[string]string{"group": "web"}
	// putConfig expects the write of the signed config of m-1 with version,
	// in a bucket with no config of m-1, which a client reads back.
	putConfig := func(version int) {
		s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
			Return(nil, jetstream.ErrKeyNotFound)
		s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", "agent-config.m-1", gomock.Any()).
			DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
				reader := jobmocks.NewMockNATSClient(s.ctrl)
				reader.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(s.entry(data), nil)
				c, err := newTrusted(reader, &client.Options{
					Timeout: time.Second, JobsBucket: "jobs", ConfigBucket: "reconcile",
				})
				s.Require().NoError(err)
				got, err := c.GetAgentConfig(ctx, "m-1", "web-01")
				s.Require().NoError(err)
				s.Equal(version, got.Version)
				s.Equal(labels, got.Labels)
				s.Equal([]string{"env"}, got.RemovedLabels)
				s.Equal(4, got.MaxJobs)
				s.Equal(types.LogDebug, got.LogLevel)
				s.Equal("5m", got.FactsInterval)
				s.False(got.UpdatedAt.IsZero())

				return 1, nil
			})
	}
	// stored is the config of m-1 in the bucket with version, signed by the
	// controller, at revision 7.
	stored := func(version int) jetstream.KeyValueEntry {
		return s.entry(signedConfig("m-1", job.AgentConfig{Version: version}, testControllerPriv))
	}
	// version6 expects the take of version 6 of m-1.
	version6 := func() {
		s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
			Return(s.entry([]byte("5")), nil)
		s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config-version.m-1",
			[]byte("6"), uint64(7)).Return(uint64(8), nil)
	}
	set := job.AgentConfig{
		Labels: labels, RemovedLabels: []string{"env"}, MaxJobs: 4, LogLevel: types.LogDebug,
		FactsInterval: "5m", Version: 9,
	}
	tests := []struct {
		name     string
		bucket   string
		noSigner bool
		setup    func(c *client.Client)
		want     int
		wantErr  string
	}{
		{
			name:   "when the signer does not sign the config, it is the error, and nothing is written",
			bucket: "reconcile",
			setup: func(c *client.Client) {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", "agent-config-version.m-1",
					[]byte("1")).Return(uint64(1), nil)
				signer := jobmocks.NewMockPKISigner(s.ctrl)
				signer.EXPECT().SignContext(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("the signer does not answer"))
				c.SetPKISigner(signer)
			},
			wantErr: "sign the config of m-1: the signer does not answer",
		},
		{
			name:   "when the agent has no version, the config is version 1, signed",
			bucket: "reconcile",
			setup: func(*client.Client) {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", "agent-config-version.m-1",
					[]byte("1")).Return(uint64(1), nil)
				putConfig(1)
			},
			want: 1,
		},
		{
			name:   "when the controller wrote version 5, the change is version 6, also when the bucket has an older config",
			bucket: "reconcile",
			setup: func(*client.Client) {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
					Return(s.entry([]byte("5")), nil)
				s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config-version.m-1",
					[]byte("6"), uint64(7)).Return(uint64(8), nil)
				putConfig(6)
			},
			want: 6,
		},
		{
			// A write that took version 7 after this one wrote first.
			name:   "when the bucket has a config of a higher version, it stays",
			bucket: "reconcile",
			setup: func(*client.Client) {
				version6()
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(stored(7), nil)
			},
			want: 6,
		},
		{
			name:   "when the bucket has a config of a lower version, the change replaces it at its revision",
			bucket: "reconcile",
			setup: func(*client.Client) {
				version6()
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(stored(5), nil)
				s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config.m-1",
					gomock.Any(), uint64(7)).Return(uint64(9), nil)
			},
			want: 6,
		},
		{
			name:   "when the config in the bucket does not open, the change replaces it",
			bucket: "reconcile",
			setup: func(*client.Client) {
				version6()
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(s.entry([]byte("{")), nil)
				s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config.m-1",
					gomock.Any(), uint64(7)).Return(uint64(9), nil)
			},
			want: 6,
		},
		{
			name:   "when a higher version is written during the write, it reads again and the higher one stays",
			bucket: "reconcile",
			setup: func(*client.Client) {
				version6()
				gomock.InOrder(
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
						Return(stored(5), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config.m-1",
						gomock.Any(), uint64(7)).Return(uint64(0), errReplicatedConflict),
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
						Return(stored(7), nil),
				)
			},
			want: 6,
		},
		{
			name:   "when the config changes on each attempt, it is an error",
			bucket: "reconcile",
			setup: func(*client.Client) {
				version6()
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(stored(5), nil).Times(3)
				s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config.m-1",
					gomock.Any(), uint64(7)).Return(uint64(0), jetstream.ErrKeyExists).Times(3)
			},
			wantErr: "write the config of m-1: it changed 3 times during the write",
		},
		{
			name:   "when the config cannot be read, it is an error",
			bucket: "reconcile",
			setup: func(*client.Client) {
				version6()
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(nil, errors.New("nats down"))
			},
			wantErr: "read the config of m-1: nats down",
		},
		{
			name:   "when a write of the version loses to another, it reads again and takes the version after it",
			bucket: "reconcile",
			setup: func(*client.Client) {
				gomock.InOrder(
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
						Return(s.entry([]byte("2")), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config-version.m-1",
						[]byte("3"), uint64(7)).Return(uint64(0), jetstream.ErrKeyExists),
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
						Return(s.entry([]byte("3")), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config-version.m-1",
						[]byte("4"), uint64(7)).Return(uint64(9), nil),
				)
				putConfig(4)
			},
			want: 4,
		},
		{
			name:   "when a write of the version loses to another on a replicated bucket, it reads again and takes the version after it",
			bucket: "reconcile",
			setup: func(*client.Client) {
				gomock.InOrder(
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
						Return(s.entry([]byte("2")), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config-version.m-1",
						[]byte("3"), uint64(7)).Return(uint64(0), errReplicatedConflict),
					s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
						Return(s.entry([]byte("3")), nil),
					s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config-version.m-1",
						[]byte("4"), uint64(7)).Return(uint64(9), nil),
				)
				putConfig(4)
			},
			want: 4,
		},
		{
			name:   "when the version changes on each attempt",
			bucket: "reconcile",
			setup: func(*client.Client) {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
					Return(s.entry([]byte("2")), nil).Times(3)
				s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", "agent-config-version.m-1",
					gomock.Any(), uint64(7)).Return(uint64(0), jetstream.ErrKeyExists).Times(3)
			},
			wantErr: "it changed 3 times during the write",
		},
		{
			name:   "when the version cannot be read",
			bucket: "reconcile",
			setup: func(*client.Client) {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
					Return(nil, errors.New("nats down"))
			},
			wantErr: "read the config version of m-1: nats down",
		},
		{
			name:   "when the version is not a number",
			bucket: "reconcile",
			setup: func(*client.Client) {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
					Return(s.entry([]byte("x")), nil)
			},
			wantErr: "the config version of m-1",
		},
		{
			name:   "when the version cannot be written",
			bucket: "reconcile",
			setup: func(*client.Client) {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", "agent-config-version.m-1",
					gomock.Any()).Return(uint64(0), errors.New("full"))
			},
			wantErr: "write the config version of m-1: full",
		},
		{
			name:   "when the config cannot be written",
			bucket: "reconcile",
			setup: func(*client.Client) {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", "agent-config-version.m-1",
					gomock.Any()).Return(uint64(1), nil)
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", "agent-config.m-1", gomock.Any()).
					Return(uint64(0), errors.New("full"))
			},
			wantErr: "write the config of m-1: full",
		},
		{
			name:   "when the config cannot be marshaled",
			bucket: "reconcile",
			setup: func(c *client.Client) {
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config-version.m-1").
					Return(nil, jetstream.ErrKeyNotFound)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", "agent-config-version.m-1",
					gomock.Any()).Return(uint64(1), nil)
				c.JSONMarshalFn = func(any) ([]byte, error) { return nil, errors.New("no json") }
			},
			wantErr: "marshal the config of m-1",
		},
		{name: "when no config bucket is set", wantErr: "agent config bucket not configured"},
		{
			name:     "when the client has no signer, it writes nothing",
			bucket:   "reconcile",
			noSigner: true,
			wantErr:  "sign the config of m-1: no signer",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := s.client(tt.bucket)
			if tt.noSigner {
				c.SetPKISigner(nil)
			}
			if tt.setup != nil {
				tt.setup(c)
			}
			got, err := c.SetAgentConfig(ctx, "m-1", set)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tt.want, got.Version)
		})
	}
}

func (s *AgentConfigPublicTestSuite) TestSignAgentConfigs() {
	ctx := context.Background()
	web := job.AgentConfig{
		Version: 3, Labels: map[string]string{"group": "web"}, MaxJobs: 4,
		LogLevel: types.LogDebug, FactsInterval: "5m",
		UpdatedAt: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC),
	}
	_, otherPriv, err := pki.GenerateKey()
	s.Require().NoError(err)
	// ctl has the keys of the controller, whose first key signed byFirst, the
	// config of m-1. written is the last config that the controller wrote.
	var ctl *pki.Manager
	var byFirst, written []byte
	rotate := func() {
		next, err := ctl.Next(ctx)
		s.Require().NoError(err)
		s.Require().NoError(ctl.Promote(ctx, next))
		ctl.RotateControllerKey(ctl.PublicKey())
	}
	list := func(keys ...string) {
		s.nc.EXPECT().KVKeys(gomock.Any(), "reconcile", "agent-config.>").Return(keys, nil)
	}
	get := func(key string, value []byte) {
		s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", key).Return(s.entry(value), nil)
	}
	update := func(key string, err error) {
		s.nc.EXPECT().KVUpdate(gomock.Any(), "reconcile", key, gomock.Any(), uint64(7)).
			DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
				written = data

				return 8, err
			})
	}
	// agentConfig is the config in value as the agent m-1 takes it: the agent
	// has only the current and the previous key of the controller.
	agentConfig := func(value []byte) (job.AgentConfig, error) {
		keys := pki.New(memfs.New(), "/agent", "agent")
		keys.SetControllerPublicKey(ctl.PublicKey())
		keys.SetPreviousControllerPublicKey(ctl.PreviousControllerPublicKey())
		c := s.client("reconcile")
		c.SetPKISigner(keys)
		get("agent-config.m-1", value)

		return c.GetAgentConfig(ctx, "m-1", "web-01")
	}
	tests := []struct {
		name         string
		bucket       string
		noSigner     bool
		setup        func(c *client.Client)
		want         []string
		wantErr      string
		validateFunc func()
	}{
		{
			name:   "after two rotations, the agent still takes its config, with the same version",
			bucket: "reconcile",
			setup: func(c *client.Client) {
				rotate()
				list("agent-config.m-1")
				get("agent-config.m-1", byFirst)
				update("agent-config.m-1", nil)
				_, err := c.SignAgentConfigs(ctx)
				s.Require().NoError(err)
				rotate()
				list("agent-config.m-1")
				get("agent-config.m-1", written)
				update("agent-config.m-1", nil)
			},
			want: []string{"m-1"},
			validateFunc: func() {
				_, err := agentConfig(byFirst)
				s.ErrorContains(err, "is not signed by a key of the controller")
				got, err := agentConfig(written)
				s.Require().NoError(err)
				s.Equal(web, got)
			},
		},
		{
			name:   "when the signer does not sign a config, it is the error, and nothing is written",
			bucket: "reconcile",
			setup: func(c *client.Client) {
				signer := jobmocks.NewMockPKISigner(s.ctrl)
				signer.EXPECT().StoredRecordKeys().Return(ctl.StoredRecordKeys()).AnyTimes()
				signer.EXPECT().SignContext(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("the signer does not answer"))
				c.SetPKISigner(signer)
				list("agent-config.m-1")
				get("agent-config.m-1", byFirst)
			},
			wantErr: "sign the config of m-1: the signer does not answer",
		},
		{
			name:   "a config that the current key signed is not written",
			bucket: "reconcile",
			setup: func(*client.Client) {
				list("agent-config.m-1")
				get("agent-config.m-1", byFirst)
			},
		},
		{
			name:   "a config that is not the controller's is not signed, and the next one is",
			bucket: "reconcile",
			setup: func(*client.Client) {
				first := ctl.PrivateKey()
				rotate()
				list("agent-config.m-1", "agent-config.m-2", "agent-config.m-3", "agent-config.m-4")
				get("agent-config.m-1", signedConfig("m-1", web, otherPriv))
				get("agent-config.m-2", byFirst)
				get("agent-config.m-3", []byte("{"))
				get("agent-config.m-4", signedConfig("m-4", web, first))
				update("agent-config.m-4", nil)
			},
			want: []string{"m-4"},
		},
		{
			name:   "a config that is gone after the list is not an error",
			bucket: "reconcile",
			setup: func(*client.Client) {
				list("agent-config.m-1")
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(nil, jetstream.ErrKeyNotFound)
			},
		},
		{
			name:   "a config that changes at the same time is an error, with the ones before it",
			bucket: "reconcile",
			setup: func(*client.Client) {
				first := ctl.PrivateKey()
				rotate()
				list("agent-config.m-1", "agent-config.m-2")
				get("agent-config.m-1", byFirst)
				update("agent-config.m-1", nil)
				get("agent-config.m-2", signedConfig("m-2", web, first))
				update("agent-config.m-2", errReplicatedConflict)
			},
			want:    []string{"m-1"},
			wantErr: "write the config of m-2: ",
		},
		{
			name:   "when the configs do not list",
			bucket: "reconcile",
			setup: func(*client.Client) {
				s.nc.EXPECT().KVKeys(gomock.Any(), "reconcile", "agent-config.>").
					Return(nil, errors.New("nats down"))
			},
			wantErr: "list the agent configs: nats down",
		},
		{
			name:   "when a config does not read",
			bucket: "reconcile",
			setup: func(*client.Client) {
				list("agent-config.m-1")
				s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", "agent-config.m-1").
					Return(nil, errors.New("nats down"))
			},
			wantErr: "read the config of m-1: nats down",
		},
		{
			name:   "when a config cannot be marshaled",
			bucket: "reconcile",
			setup: func(c *client.Client) {
				rotate()
				list("agent-config.m-1")
				get("agent-config.m-1", byFirst)
				c.JSONMarshalFn = func(any) ([]byte, error) { return nil, errors.New("no json") }
			},
			wantErr: "marshal the config of m-1: no json",
		},
		{name: "when no config bucket is set", wantErr: "agent config bucket not configured"},
		{
			name:     "when the client has no signer, it signs nothing",
			bucket:   "reconcile",
			noSigner: true,
			wantErr:  client.ErrNoSigner.Error(),
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctl = pki.New(memfs.New(), "/ctl", "controller")
			s.Require().NoError(ctl.LoadOrGenerate(ctx))
			ctl.SetControllerPublicKey(ctl.PublicKey())
			byFirst, written = signedConfig("m-1", web, ctl.PrivateKey()), nil
			c := s.client(tt.bucket)
			c.SetPKISigner(ctl)
			if tt.noSigner {
				c.SetPKISigner(nil)
			}
			if tt.setup != nil {
				tt.setup(c)
			}
			recorder := tracetest.NewSpanRecorder()
			otel.SetTracerProvider(
				sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
			)
			stepCtx, step := otel.Tracer("test").Start(ctx, "controller_key.step")

			got, err := c.SignAgentConfigs(stepCtx)
			step.End()

			s.Equal(tt.want, got)
			// The span has the number of the configs and nothing of one.
			span := recorder.Ended()[0]
			s.Equal("agent.config.sign", span.Name())
			s.Equal(
				[]string{fmt.Sprintf("osapi.agent.configs_signed=%d", len(tt.want))},
				attrMap(span),
			)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
				s.Equal(codes.Error, span.Status().Code)

				return
			}
			s.Require().NoError(err)
			if tt.validateFunc != nil {
				tt.validateFunc()
			}
		})
	}
}

func (s *AgentConfigPublicTestSuite) TestControllerKey() {
	ctx := context.Background()
	rec := pki.ControllerKeyRecord{Serial: 3, Current: []byte{1}, Next: []byte{2}}
	stored, err := json.Marshal(rec)
	s.Require().NoError(err)
	tests := []struct {
		name    string
		state   string
		setup   func()
		want    pki.ControllerKeyRecord
		wantOK  bool
		wantErr string
	}{
		{name: "no state bucket", state: "", wantErr: "agent state bucket not configured"},
		{name: "no record: the controller has not rotated its key", state: "state", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "state", pki.ControllerKeyStateKey).
				Return(nil, jetstream.ErrKeyNotFound)
		}},
		{name: "the record", state: "state", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "state", pki.ControllerKeyStateKey).
				Return(s.entry(stored), nil)
		}, want: rec, wantOK: true},
		{name: "a bucket that cannot be read", state: "state", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "state", pki.ControllerKeyStateKey).
				Return(nil, errors.New("nats down"))
		}, wantErr: "read the controller key record: nats down"},
		{name: "a record that is not JSON", state: "state", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "state", pki.ControllerKeyStateKey).
				Return(s.entry([]byte("{")), nil)
		}, wantErr: "the controller key record"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setup != nil {
				tt.setup()
			}
			got, ok, err := s.client(tt.state).ControllerKey(ctx)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantOK, ok)
			s.Equal(tt.want, got)
		})
	}
}

func (s *AgentConfigPublicTestSuite) TestNATSCert() {
	ctx := context.Background()
	rec := pki.CertRecord{Serial: 3, Name: "nats", Current: []byte("a"), Next: []byte("b")}
	stored, err := json.Marshal(rec)
	s.Require().NoError(err)
	tests := []struct {
		name    string
		state   string
		setup   func()
		want    pki.CertRecord
		wantOK  bool
		wantErr string
	}{
		{name: "no state bucket", state: "", wantErr: "agent state bucket not configured"},
		{name: "no record: the certificate has not rotated", state: "state", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "state", pki.NATSCertStateKey).
				Return(nil, jetstream.ErrKeyNotFound)
		}},
		{name: "the record", state: "state", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "state", pki.NATSCertStateKey).
				Return(s.entry(stored), nil)
		}, want: rec, wantOK: true},
		{name: "a bucket that cannot be read", state: "state", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "state", pki.NATSCertStateKey).
				Return(nil, errors.New("nats down"))
		}, wantErr: "read the certificate record: nats down"},
		{name: "a record that is not JSON", state: "state", setup: func() {
			s.nc.EXPECT().
				KVGet(gomock.Any(), "state", pki.NATSCertStateKey).
				Return(s.entry([]byte("{")), nil)
		}, wantErr: "the certificate record"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setup != nil {
				tt.setup()
			}
			got, ok, err := s.client(tt.state).NATSCert(ctx)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantOK, ok)
			s.Equal(tt.want, got)
		})
	}
}

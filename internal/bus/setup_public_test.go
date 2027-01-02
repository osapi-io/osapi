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

package bus_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/mocks"
	"github.com/osapi-io/osapi/internal/config"
)

type SetupPublicTestSuite struct {
	suite.Suite
}

func TestSetupPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SetupPublicTestSuite))
}

// fullNATS names every stream and bucket, so Setup makes each one.
func fullNATS() config.NATS {
	return config.NATS{
		Stream: config.NATSStream{
			Name:         "JOBS",
			Subjects:     "jobs.>",
			MaxConsumers: 25000,
			Storage:      "memory",
			Replicas:     1,
			Discard:      "new",
		},
		KV:        config.NATSKV{Bucket: "job-queue", TTL: "1h"},
		DLQ:       config.NATSDLQ{MaxAge: "24h", Storage: "memory", Replicas: 1},
		Audit:     config.NATSAudit{Stream: "AUDIT", Subject: "audit"},
		Registry:  config.NATSRegistry{Bucket: "agent-registry"},
		Facts:     config.NATSFacts{Bucket: "agent-facts"},
		State:     config.NATSState{Bucket: "agent-state"},
		Objects:   config.NATSObjects{Bucket: "file-objects"},
		FileState: config.NATSFileState{Bucket: "file-state"},
		Secrets:   config.NATSSecrets{Bucket: "secrets", History: 10},
	}
}

func (s *SetupPublicTestSuite) TestSetup() {
	fail := errors.New("boom")

	tests := []struct {
		name       string
		cfg        func() config.NATS
		failStream string
		failKV     string
		// failInfo is the stream whose read fails.
		failInfo    string
		failObjects bool
		wantStreams []string
		wantKVs     []string
		wantObjects int
		// wantMaxConsumers is the MaxConsumers of the jobs stream.
		wantMaxConsumers int
		// wantMaxAge is the MaxAge of the jobs stream: the TTL of the jobs.
		wantMaxAge time.Duration
		// wantDiscard is the discard policy of the jobs stream.
		wantDiscard jetstream.DiscardPolicy
		wantErr     string
	}{
		{
			name:        "when each bucket has a name makes each stream and bucket",
			cfg:         fullNATS,
			wantStreams: []string{"ns-JOBS", "ns-AUDIT", "ns-JOBS-DLQ"},
			wantKVs: []string{
				"ns-job-queue", "ns-agent-registry",
				"ns-agent-facts", "ns-agent-state", "ns-file-state", "ns-secrets",
			},
			wantObjects:      1,
			wantMaxConsumers: 25000,
			wantMaxAge:       time.Hour,
			wantDiscard:      jetstream.DiscardNew,
		},
		{
			name: "when the discard policy is empty it is new",
			cfg: func() config.NATS {
				c := fullNATS()
				c.Stream.Discard = ""
				return c
			},
			wantStreams: []string{"ns-JOBS", "ns-AUDIT", "ns-JOBS-DLQ"},
			wantKVs: []string{
				"ns-job-queue", "ns-agent-registry",
				"ns-agent-facts", "ns-agent-state", "ns-file-state", "ns-secrets",
			},
			wantObjects:      1,
			wantMaxConsumers: 25000,
			wantMaxAge:       time.Hour,
			wantDiscard:      jetstream.DiscardNew,
		},
		{
			name: "when the stream has no max of consumers it has the limit of the server",
			cfg: func() config.NATS {
				c := fullNATS()
				c.Stream.MaxConsumers = 0
				return c
			},
			wantStreams: []string{"ns-JOBS", "ns-AUDIT", "ns-JOBS-DLQ"},
			wantKVs: []string{
				"ns-job-queue", "ns-agent-registry",
				"ns-agent-facts", "ns-agent-state", "ns-file-state", "ns-secrets",
			},
			wantObjects: 1,
			wantMaxAge:  time.Hour,
			wantDiscard: jetstream.DiscardNew,
		},
		{
			name: "when only the required buckets have a name makes only those",
			cfg: func() config.NATS {
				c := fullNATS()
				c.Audit.Stream = ""
				c.Registry.Bucket = ""
				c.Facts.Bucket = ""
				c.State.Bucket = ""
				c.Objects.Bucket = ""
				c.FileState.Bucket = ""
				c.Secrets.Bucket = ""
				c.Stream.Discard = "old"
				return c
			},
			wantStreams:      []string{"ns-JOBS", "ns-JOBS-DLQ"},
			wantKVs:          []string{"ns-job-queue"},
			wantMaxConsumers: 25000,
			wantMaxAge:       time.Hour,
			wantDiscard:      jetstream.DiscardOld,
		},
		{
			name:       "when the JOBS stream fails returns the error",
			cfg:        fullNATS,
			failStream: "ns-JOBS",
			wantErr:    "create JOBS stream: boom",
		},
		{
			name:    "when a KV bucket fails returns the error",
			cfg:     fullNATS,
			failKV:  "ns-agent-facts",
			wantErr: "create KV bucket ns-agent-facts: boom",
		},
		{
			name:     "when a KV stream does not read returns the error",
			cfg:      fullNATS,
			failInfo: "KV_ns-agent-facts",
			wantErr:  "read stream KV_ns-agent-facts: boom",
		},
		{
			name:       "when the rollup of a KV stream is not turned off returns the error",
			cfg:        fullNATS,
			failStream: "KV_ns-agent-facts",
			wantErr:    "turn off the rollup of stream KV_ns-agent-facts: boom",
		},
		{
			name:       "when the audit stream fails returns the error",
			cfg:        fullNATS,
			failStream: "ns-AUDIT",
			wantErr:    "create audit stream ns-AUDIT: boom",
		},
		{
			name:        "when the Object Store fails returns the error",
			cfg:         fullNATS,
			failObjects: true,
			wantErr:     "create Object Store bucket ns-file-objects: boom",
		},
		{
			name:       "when the DLQ stream fails returns the error",
			cfg:        fullNATS,
			failStream: "ns-JOBS-DLQ",
			wantErr:    "create DLQ stream: boom",
		},
		{
			name: "when a duration is empty makes each stream and bucket with no limit",
			cfg: func() config.NATS {
				c := fullNATS()
				c.KV.TTL = ""
				c.DLQ.MaxAge = ""
				return c
			},
			wantStreams: []string{"ns-JOBS", "ns-AUDIT", "ns-JOBS-DLQ"},
			wantKVs: []string{
				"ns-job-queue", "ns-agent-registry",
				"ns-agent-facts", "ns-agent-state", "ns-file-state", "ns-secrets",
			},
			wantObjects:      1,
			wantMaxConsumers: 25000,
			wantDiscard:      jetstream.DiscardNew,
		},
		{
			name: "when the job TTL does not parse returns the error",
			cfg: func() config.NATS {
				c := fullNATS()
				c.KV.TTL = "7d"
				return c
			},
			wantErr: `nats.kv.ttl: time: unknown unit "d" in duration "7d"`,
		},
		{
			name: "when the facts TTL does not parse returns the error",
			cfg: func() config.NATS {
				c := fullNATS()
				c.Facts.TTL = "soon"
				return c
			},
			wantErr: `nats.facts.ttl: time: invalid duration "soon"`,
		},
		{
			name: "when the registry TTL does not parse returns the error",
			cfg: func() config.NATS {
				c := fullNATS()
				c.Registry.TTL = "soon"
				return c
			},
			wantErr: `nats.registry.ttl: time: invalid duration "soon"`,
		},
		{
			name: "when the audit max age does not parse returns the error",
			cfg: func() config.NATS {
				c := fullNATS()
				c.Audit.MaxAge = "soon"
				return c
			},
			wantErr: `nats.audit.max_age: time: invalid duration "soon"`,
		},
		{
			name: "when the dead letter max age does not parse returns the error",
			cfg: func() config.NATS {
				c := fullNATS()
				c.DLQ.MaxAge = "soon"
				return c
			},
			wantErr: `nats.dlq.max_age: time: invalid duration "soon"`,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			js := mocks.NewMockJetStream(ctrl)

			var streams, kvs, rollups []string
			objects, maxConsumers := 0, 0
			var maxAge time.Duration
			var discard jetstream.DiscardPolicy
			js.EXPECT().
				StreamCreateOrUpdate(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, c jetstream.StreamConfig) error {
					if c.Name == tc.failStream {
						return fail
					}
					if strings.HasPrefix(c.Name, "KV_") {
						s.False(c.AllowRollup)
						rollups = append(rollups, strings.TrimPrefix(c.Name, "KV_"))

						return nil
					}
					streams = append(streams, c.Name)
					if c.Name == "ns-JOBS" {
						maxConsumers, maxAge, discard = c.MaxConsumers, c.MaxAge, c.Discard
					}
					return nil
				}).
				AnyTimes()
			js.EXPECT().
				KVCreateOrUpdate(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, c jetstream.KeyValueConfig) error {
					if c.Bucket == tc.failKV {
						return fail
					}
					kvs = append(kvs, c.Bucket)
					return nil
				}).
				AnyTimes()
			// A KV stream takes a rollup until Setup turns it off.
			js.EXPECT().
				StreamInfo(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, name string) (*jetstream.StreamInfo, error) {
					if name == tc.failInfo {
						return nil, fail
					}
					return &jetstream.StreamInfo{
						Config: jetstream.StreamConfig{Name: name, AllowRollup: true},
					}, nil
				}).
				AnyTimes()
			js.EXPECT().
				ObjectStoreCreateOrUpdate(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, _ jetstream.ObjectStoreConfig) error {
					if tc.failObjects {
						return fail
					}
					objects++
					return nil
				}).
				AnyTimes()

			err := bus.Setup(context.Background(), js, "ns", tc.cfg())

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantStreams, streams)
			s.Equal(tc.wantKVs, kvs)
			s.Equal(tc.wantKVs, rollups)
			s.Equal(tc.wantObjects, objects)
			s.Equal(tc.wantMaxConsumers, maxConsumers)
			s.Equal(tc.wantMaxAge, maxAge)
			s.Equal(tc.wantDiscard, discard)
		})
	}
}

func (s *SetupPublicTestSuite) TestTelemetry() {
	mp := sdkmetric.NewMeterProvider()

	tests := []struct {
		name         string
		opts         *natsclient.Options
		mp           *sdkmetric.MeterProvider
		validateFunc func(opts *natsclient.Options)
	}{
		{
			name: "when the component has a meter provider, it turns on telemetry with it",
			opts: &natsclient.Options{Name: "osapi"},
			mp:   mp,
			validateFunc: func(opts *natsclient.Options) {
				s.True(opts.Telemetry)
				s.Same(mp, opts.MeterProvider)
				s.Equal("osapi", opts.Name)
			},
		},
		{
			name: "when there is no meter provider, it leaves the global one",
			opts: &natsclient.Options{},
			validateFunc: func(opts *natsclient.Options) {
				s.True(opts.Telemetry)
				s.Nil(opts.MeterProvider)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(bus.Telemetry(tt.opts, tt.mp))
		})
	}
}

func (s *SetupPublicTestSuite) TestPrepare() {
	agent, err := bus.RolePermissions(bus.RoleAgent, "test", fullNATS())
	s.Require().NoError(err)
	agent = agent.ForUser("agent").ForMachine("m1")

	tests := []struct {
		name  string
		serve bool
		// validateFunc gets the error of Prepare, and the URL of the server.
		validateFunc func(err error, url string)
	}{
		{
			name:  "when the server runs, it makes the streams and buckets",
			serve: true,
			validateFunc: func(err error, _ string) {
				s.NoError(err)
			},
		},
		{
			name:  "when an agent sends a rollup on its own keys, the keys of the other hosts stay",
			serve: true,
			validateFunc: func(err error, url string) {
				s.Require().NoError(err)
				ctx := context.Background()
				// The key of another host, and a key of m1, in each bucket
				// that the agent writes.
				keys := []struct{ bucket, other, own string }{
					{"test-job-queue", "jobs.j1", "pending.j9.m1"},
					{"test-agent-registry", "agents.m2", "agents.m1"},
					{"test-agent-facts", "facts.m2", "facts.m1"},
					{"test-agent-state", "seen.m2", "seen.m1"},
					{"test-file-state", "m2.f1", "m1.f1"},
				}
				admin, err := nats.Connect(url, nats.UserInfo("admin", "a"))
				s.Require().NoError(err)
				defer admin.Close()
				ajs, err := jetstream.New(admin)
				s.Require().NoError(err)
				for _, k := range keys {
					kv, err := ajs.KeyValue(ctx, k.bucket)
					s.Require().NoError(err)
					_, err = kv.Put(ctx, k.other, []byte("x"))
					s.Require().NoError(err)
				}

				nc, err := nats.Connect(url, nats.UserInfo("agent", "b"),
					nats.CustomInboxPrefix(bus.Inbox(bus.RoleAgent)+"agent"))
				s.Require().NoError(err)
				defer nc.Close()
				js, err := jetstream.New(nc)
				s.Require().NoError(err)
				for _, k := range keys {
					m := nats.NewMsg("$KV." + k.bucket + "." + k.own)
					m.Header.Set(jetstream.MsgRollup, jetstream.MsgRollupAll)
					_, err := js.PublishMsg(ctx, m)
					s.Error(err)
				}

				for _, k := range keys {
					kv, err := ajs.KeyValue(ctx, k.bucket)
					s.Require().NoError(err)
					_, err = kv.Get(ctx, k.other)
					s.NoError(err)
				}
			},
		},
		{
			name: "when nothing listens, it returns the error",
			validateFunc: func(err error, _ string) {
				s.ErrorContains(err, "connect to NATS: ")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			s.Require().NoError(err)
			port := l.Addr().(*net.TCPAddr).Port
			s.Require().NoError(l.Close())
			if tt.serve {
				ns, err := natsserver.NewServer(&natsserver.Options{
					Host:      "127.0.0.1",
					Port:      port,
					JetStream: true,
					StoreDir:  s.T().TempDir(),
					Users: []*natsserver.User{
						{Username: "admin", Password: "a"},
						{Username: "agent", Password: "b", Permissions: &natsserver.Permissions{
							Publish:   &natsserver.SubjectPermission{Allow: agent.Publish},
							Subscribe: &natsserver.SubjectPermission{Allow: agent.Subscribe},
						}},
					},
				})
				s.Require().NoError(err)
				ns.Start()
				s.T().Cleanup(ns.Shutdown)
				s.Require().True(ns.ReadyForConnections(5 * time.Second))
			}

			url := fmt.Sprintf("nats://127.0.0.1:%d", port)
			tt.validateFunc(bus.Prepare(context.Background(), slog.Default(), &natsclient.Options{
				URLs: []string{url},
				Auth: natsclient.AuthOptions{
					AuthType: natsclient.UserPassAuth,
					Username: "admin",
					Password: "a",
				},
				Name: "test",
			}, "test", fullNATS()), url)
		})
	}
}

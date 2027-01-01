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
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/secret/seal"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ConnectPublicTestSuite struct {
	suite.Suite

	previous trace.TracerProvider
}

func TestConnectPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ConnectPublicTestSuite))
}

func (s *ConnectPublicTestSuite) SetupSubTest() {
	s.previous = otel.GetTracerProvider()
}

func (s *ConnectPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
	client.ResetNowFn()
}

// freePort returns a port that nothing listens on now.
func (s *ConnectPublicTestSuite) freePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	defer func() { _ = l.Close() }()

	return l.Addr().(*net.TCPAddr).Port
}

// sealedTo is the admission store of a controller whose agents each have
// the encryption key key.
type sealedTo struct {
	testAgentKeys
	key string
}

func (k sealedTo) LookupAgentKey(
	ctx context.Context,
	machineID string,
) (*client.AgentKey, error) {
	a, err := k.testAgentKeys.LookupAgentKey(ctx, machineID)
	if err != nil {
		return nil, err
	}
	a.EncryptionKey = k.key

	return a, nil
}

// inClear reports whether data has text, as it is or in base64 at any of the
// three offsets that a base64 encoder can give it: the envelope of a job
// encodes its payload in base64.
func inClear(
	data []byte,
	text string,
) bool {
	if bytes.Contains(data, []byte(text)) {
		return true
	}
	for pad := range 3 {
		enc := base64.StdEncoding.EncodeToString(append(make([]byte, pad), text...))
		// Only the characters with no bit of the padding or of what follows.
		inner := enc[(8*pad+5)/6 : 8*(pad+len(text))/6]
		if bytes.Contains(data, []byte(inner)) {
			return true
		}
	}

	return false
}

// natsConfig names each bucket that Connect opens.
func natsConfig(
	sc config.NATSServer,
) config.NATS {
	return config.NATS{
		Server: sc,
		Stream: config.NATSStream{
			Name:     "JOBS",
			Subjects: "jobs.>",
			Storage:  "memory",
			Replicas: 1,
		},
		KV:       config.NATSKV{Bucket: "job-queue"},
		DLQ:      config.NATSDLQ{Storage: "memory", Replicas: 1},
		Registry: config.NATSRegistry{Bucket: "agent-registry"},
		Facts:    config.NATSFacts{Bucket: "agent-facts"},
		State:    config.NATSState{Bucket: "agent-state"},
	}
}

// startServer runs an embedded server and returns how to connect to it.
func (s *ConnectPublicTestSuite) startServer() (config.NATS, config.NATSConnection) {
	cfg := natsConfig(config.NATSServer{
		Host:      "127.0.0.1",
		Port:      s.freePort(),
		StoreDir:  s.T().TempDir(),
		Namespace: "test",
		Auth:      config.NATSServerAuth{Type: "none"},
	})
	srv, err := server.New(context.Background(), slog.Default(), cfg, nil)
	s.Require().NoError(err)
	s.T().Cleanup(func() { srv.Stop(context.Background()) })

	return cfg, config.NATSConnection{
		URLs:       []string{fmt.Sprintf("nats://127.0.0.1:%d", cfg.Server.Port)},
		Namespace:  "test",
		ClientName: "test",
		Auth:       config.NATSAuth{Type: "none"},
	}
}

// fullServer is a server whose job bucket holds at most 16 KiB.
func (s *ConnectPublicTestSuite) fullServer() (config.NATS, config.NATSConnection) {
	cfg := natsConfig(config.NATSServer{
		Host:     "127.0.0.1",
		Port:     s.freePort(),
		StoreDir: s.T().TempDir(),
		Auth:     config.NATSServerAuth{Type: "none"},
	})
	cfg.KV.MaxBytes = 16 * 1024
	srv, err := server.New(context.Background(), slog.Default(), cfg, nil)
	s.Require().NoError(err)
	s.T().Cleanup(func() { srv.Stop(context.Background()) })

	return cfg, config.NATSConnection{
		URLs:       []string{fmt.Sprintf("nats://127.0.0.1:%d", cfg.Server.Port)},
		ClientName: "test",
		Auth:       config.NATSAuth{Type: "none"},
	}
}

// fill creates 200 jobs with ctx on the bucket of fullServer, and marks
// each one finished, so the bucket fills and the client purges.
func (s *ConnectPublicTestSuite) fill(
	ctx context.Context,
	c *client.Connection,
) {
	trust(c.Jobs, nil)
	// A finished job stays for the timeout of the client: the clock is a
	// minute ahead, so each job is older than it.
	client.SetNowFn(func() time.Time { return time.Now().Add(time.Minute) })
	done := map[string]bool{}
	for i := range 200 {
		_, err := c.Jobs.CreateJob(ctx, types.JobTypeQuery, map[string]interface{}{
			"type": "node.hostname.get",
			"data": map[string]interface{}{"padding": strings.Repeat("x", 256)},
		}, "web-01")
		s.Require().NoError(err)
		// The agent finished each job.
		keys, err := c.NATS.KVKeys(ctx, c.JobsBucket, "jobs.>")
		s.Require().NoError(err)
		for _, key := range keys {
			id := strings.TrimPrefix(key, "jobs.")
			if done[id] {
				continue
			}
			done[id] = true
			_, err = c.NATS.KVPut(ctx, c.JobsBucket,
				fmt.Sprintf("status.%s.completed.web-01.%d", id, i), []byte("{}"))
			if err != nil {
				s.Require().ErrorContains(err, "maximum bytes exceeded")
			}
		}
	}
}

func (s *ConnectPublicTestSuite) TestConnect() {
	var recorder *tracetest.SpanRecorder
	// storeDir is the store of the row that reads it.
	var storeDir string
	tests := []struct {
		name  string
		setup func() (config.NATS, config.NATSConnection)
		// role is the role of the user of the connection, the controller
		// for "".
		role      bus.Role
		wantFacts bool
		wantErr   string
		validate  func(c *client.Connection)
	}{
		{
			name:      "when the server runs opens each bucket and makes a job client",
			setup:     s.startServer,
			wantFacts: true,
		},
		{
			name: "when the config names no facts or state bucket leaves them nil",
			setup: func() (config.NATS, config.NATSConnection) {
				cfg, conn := s.startServer()
				cfg.Facts.Bucket = ""
				cfg.State.Bucket = ""
				return cfg, conn
			},
		},
		{
			name: "when one of three servers runs connects to it",
			setup: func() (config.NATS, config.NATSConnection) {
				cfg, conn := s.startServer()
				conn.URLs = append([]string{
					fmt.Sprintf("nats://127.0.0.1:%d", s.freePort()),
					fmt.Sprintf("nats://127.0.0.1:%d", s.freePort()),
				}, conn.URLs...)

				return cfg, conn
			},
			wantFacts: true,
		},
		{
			name: "when nothing listens returns the error",
			setup: func() (config.NATS, config.NATSConnection) {
				return natsConfig(config.NATSServer{}), config.NATSConnection{
					URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", s.freePort())},
					Auth: config.NATSAuth{Type: "none"},
				}
			},
			wantErr: "connect to NATS: ",
		},
		{
			name: "when the job TTL does not parse returns the error",
			setup: func() (config.NATS, config.NATSConnection) {
				cfg := natsConfig(config.NATSServer{})
				cfg.KV.TTL = "soon"

				return cfg, config.NATSConnection{}
			},
			wantErr: `nats.kv.ttl: time: invalid duration "soon"`,
		},
		{
			name: "when the registry TTL does not parse returns the error",
			setup: func() (config.NATS, config.NATSConnection) {
				cfg := natsConfig(config.NATSServer{})
				cfg.Registry.TTL = "soon"

				return cfg, config.NATSConnection{}
			},
			wantErr: `nats.registry.ttl: time: invalid duration "soon"`,
		},
		{
			name: "when the facts TTL does not parse returns the error",
			setup: func() (config.NATS, config.NATSConnection) {
				cfg := natsConfig(config.NATSServer{})
				cfg.Facts.TTL = "soon"

				return cfg, config.NATSConnection{}
			},
			wantErr: `nats.facts.ttl: time: invalid duration "soon"`,
		},
		{
			name: "when the connection's TLS does not load returns the error",
			setup: func() (config.NATS, config.NATSConnection) {
				return natsConfig(config.NATSServer{}), config.NATSConnection{
					URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", s.freePort())},
					Auth: config.NATSAuth{Type: "none"},
					TLS:  config.ClientTLS{Enabled: true, CAFile: "/no/such/ca.crt"},
				}
			},
			wantErr: "nats tls: ",
		},
		{
			name: "when the nkey of an agent does not load returns the error",
			setup: func() (config.NATS, config.NATSConnection) {
				return natsConfig(config.NATSServer{}), config.NATSConnection{
					URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", s.freePort())},
					Auth: config.NATSAuth{Type: "nkey", NKeyFile: "/no/such/agent.nk"},
				}
			},
			role:    bus.RoleAgent,
			wantErr: "the ID of the NATS user",
		},
		{
			name: "when the job client fails returns the error",
			setup: func() (config.NATS, config.NATSConnection) {
				client.SetNewFn(
					func(*slog.Logger, client.NATSClient, *client.Options) (*client.Client, error) {
						return nil, errors.New("no client")
					},
				)
				s.T().Cleanup(client.ResetNewFn)
				return s.startServer()
			},
			wantErr: "create job client: no client",
		},
		{
			name: "when a job has a secret, a raw read of the store finds it sealed, and not in the clear",
			setup: func() (config.NATS, config.NATSConnection) {
				storeDir = s.T().TempDir()
				cfg := natsConfig(config.NATSServer{
					Host:      "127.0.0.1",
					Port:      s.freePort(),
					StoreDir:  storeDir,
					Namespace: "test",
					Auth:      config.NATSServerAuth{Type: "none"},
				})
				cfg.Stream.Storage = "file"
				cfg.KV.Storage = "file"
				srv, err := server.New(context.Background(), slog.Default(), cfg, nil)
				s.Require().NoError(err)
				s.T().Cleanup(func() { srv.Stop(context.Background()) })

				return cfg, config.NATSConnection{
					URLs:       []string{fmt.Sprintf("nats://127.0.0.1:%d", cfg.Server.Port)},
					Namespace:  "test",
					ClientName: "test",
					Auth:       config.NATSAuth{Type: "none"},
				}
			},
			wantFacts: true,
			validate: func(c *client.Connection) {
				ctx := context.Background()
				enc, err := pki.GenerateEncryptionKey()
				s.Require().NoError(err)
				epub, err := enc.Public()
				s.Require().NoError(err)
				reg, err := json.Marshal(
					job.AgentRegistration{MachineID: "m-web", Hostname: "web-01"},
				)
				s.Require().NoError(err)
				_, err = c.NATS.KVPut(ctx, c.RegistryBucket, "agents.m-web", reg)
				s.Require().NoError(err)
				c.Jobs.SetPKISigner(testSigner{})
				c.Jobs.SetAgentKeyStore(sealedTo{key: epub})

				// The job is stored before its notification, which no stream
				// of this config takes.
				_, _, err = c.Jobs.Modify(ctx, "web-01", "node", "node.file.deploy", createInput{
					Name: "app",
					Env:  map[string]secret.Value{"TOKEN": "example-secret-value"},
				})
				s.ErrorContains(err, "failed to publish and wait")

				files := 0
				sealed := false
				s.Require().
					NoError(filepath.WalkDir(storeDir, func(path string, d fs.DirEntry, err error) error {
						if err != nil || d.IsDir() {
							return err
						}
						data, err := os.ReadFile(path)
						if err != nil {
							return err
						}
						files++
						s.False(inClear(data, "example-secret-value"))
						sealed = sealed || inClear(data, seal.Prefix)

						return nil
					}))
				s.Positive(files)
				s.True(sealed)
			},
		},
		{
			name: "when a bucket fails returns the error",
			setup: func() (config.NATS, config.NATSConnection) {
				cfg, conn := s.startServer()
				cfg.Registry.Bucket = "bad name"
				return cfg, conn
			},
			wantErr: "KV bucket test-bad name: ",
		},
		{
			name: "when a missing bucket cannot be created returns the error",
			setup: func() (config.NATS, config.NATSConnection) {
				cfg, conn := s.startServer()
				cfg.Facts.Bucket = "unmade"
				cfg.Facts.Replicas = 5
				return cfg, conn
			},
			wantErr: "create KV bucket test-unmade: ",
		},
		{
			// A bucket at its max_bytes refuses each new write. The job
			// client purges the oldest finished jobs and writes again, so
			// it keeps taking jobs. Before, the job after the bucket
			// filled failed.
			name:      "when the job bucket is full removes the oldest finished jobs",
			setup:     s.fullServer,
			wantFacts: true,
			validate: func(c *client.Connection) {
				s.fill(context.Background(), c)

				status, err := c.NATS.KVStatus(context.Background(), c.JobsBucket)
				s.Require().NoError(err)
				s.LessOrEqual(status.Bytes(), uint64(16*1024))
			},
		},
		{
			name: "when the job bucket is full each purge is a stream.purge span and each " +
				"read of the newest entry a stream.last_msg span of nats-client",
			setup: func() (config.NATS, config.NATSConnection) {
				recorder = tracetest.NewSpanRecorder()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
				)

				return s.fullServer()
			},
			wantFacts: true,
			validate: func(c *client.Connection) {
				ctx, request := otel.Tracer("test").Start(context.Background(), "request")
				s.fill(ctx, c)
				request.End()

				// subjects holds the subject of each span of the request, by
				// the name of the span.
				subjects := map[string][]string{}
				for _, sp := range recorder.Ended() {
					if sp.SpanContext().TraceID() != request.SpanContext().TraceID() {
						continue
					}
					for _, a := range sp.Attributes() {
						if a.Key == "messaging.destination.name" {
							subjects[sp.Name()] = append(subjects[sp.Name()], a.Value.AsString())
						}
					}
				}
				s.NotEmpty(subjects["stream.purge"])
				for _, subject := range subjects["stream.purge"] {
					s.True(strings.HasPrefix(subject, "$KV."+c.JobsBucket+"."))
				}
				s.Contains(subjects["stream.last_msg"], "$KV."+c.JobsBucket+".jobs.>")
				s.Contains(subjects["stream.last_msg"], "$KV."+c.JobsBucket+".status.>")
			},
		},
		{
			name: "when a consumer's deliver policy changed nats-client reads and deletes it, with a span each",
			setup: func() (config.NATS, config.NATSConnection) {
				recorder = tracetest.NewSpanRecorder()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
				)

				return s.startServer()
			},
			wantFacts: true,
			validate: func(c *client.Connection) {
				ctx, request := otel.Tracer("test").Start(context.Background(), "request")
				s.Require().NoError(c.NATS.StreamCreateOrUpdate(ctx, jetstream.StreamConfig{
					Name:     "S",
					Subjects: []string{"s.>"},
					Storage:  jetstream.MemoryStorage,
				}))
				cfg := jetstream.ConsumerConfig{
					Durable:       "c1",
					DeliverPolicy: jetstream.DeliverAllPolicy,
				}
				s.Require().NoError(c.NATS.ConsumerCreateOrUpdate(ctx, "S", cfg))
				cfg.DeliverPolicy = jetstream.DeliverNewPolicy

				s.Require().NoError(c.Jobs.CreateOrUpdateConsumer(ctx, "S", cfg))
				request.End()

				info, err := c.NATS.ConsumerInfo(context.Background(), "S", "c1")
				s.Require().NoError(err)
				s.Equal(jetstream.DeliverNewPolicy, info.Config.DeliverPolicy)
				names := map[string]bool{}
				for _, sp := range recorder.Ended() {
					names[sp.Name()] = true
				}
				s.True(names["stream.consumer.info"])
				s.True(names["stream.consumer.delete"])
			},
		},
		{
			name: "when agents share a consumer with different max waiting it keeps the highest",
			setup: func() (config.NATS, config.NATSConnection) {
				return s.startServer()
			},
			wantFacts: true,
			validate: func(c *client.Connection) {
				ctx := context.Background()
				s.Require().NoError(c.NATS.StreamCreateOrUpdate(ctx, jetstream.StreamConfig{
					Name:     "S",
					Subjects: []string{"s.>"},
					Storage:  jetstream.MemoryStorage,
				}))
				cfg := jetstream.ConsumerConfig{
					Durable:       "c1",
					DeliverPolicy: jetstream.DeliverNewPolicy,
					MaxWaiting:    10000,
				}
				s.Require().NoError(c.Jobs.CreateOrUpdateConsumer(ctx, "S", cfg))
				first, err := c.NATS.ConsumerInfo(ctx, "S", "c1")
				s.Require().NoError(err)

				cfg.MaxWaiting = 5000
				s.Require().NoError(c.Jobs.CreateOrUpdateConsumer(ctx, "S", cfg))
				kept, err := c.NATS.ConsumerInfo(ctx, "S", "c1")
				s.Require().NoError(err)
				s.Equal(10000, kept.Config.MaxWaiting)
				s.Equal(first.Created, kept.Created)

				cfg.MaxWaiting = 20000
				s.Require().NoError(c.Jobs.CreateOrUpdateConsumer(ctx, "S", cfg))
				made, err := c.NATS.ConsumerInfo(ctx, "S", "c1")
				s.Require().NoError(err)
				s.Equal(20000, made.Config.MaxWaiting)
				s.NotEqual(first.Created, made.Created)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			cfg, conn := tc.setup()

			c, err := client.Connect(
				context.Background(),
				slog.Default(),
				conn,
				cmp.Or(tc.role, bus.RoleController),
				cfg,
				time.Second,
				nil,
				nil,
			)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Nil(c)
				return
			}
			s.Require().NoError(err)
			defer c.NATS.Close()
			s.NotNil(c.Jobs)
			s.NotEmpty(c.JobsBucket)
			s.NotEmpty(c.RegistryBucket)
			s.Equal(tc.wantFacts, c.FactsBucket != "")
			s.Equal(tc.wantFacts, c.StateBucket != "")
			if tc.validate != nil {
				tc.validate(c)
			}
		})
	}

	// A process that connects with its own
	// config does not change a bucket that exists. The agent connects with no
	// TTL and the controller with one, and an update from each flipped the job
	// queue's age, which removed every job older than the shorter one.
	// The server made the buckets from its config, with no TTL.
	cfg, conn := s.startServer()
	cfg.KV.TTL = "1h"
	cfg.Facts.Bucket = "new-facts"
	c, err := client.Connect(
		context.Background(),
		slog.Default(),
		conn,
		bus.RoleController,
		cfg,
		time.Second,
		nil,
		nil,
	)
	s.Require().NoError(err)
	defer c.NATS.Close()

	jobs, err := c.NATS.KVStatus(context.Background(), c.JobsBucket)
	s.Require().NoError(err)
	s.Equal(time.Duration(0), jobs.TTL(), "a connection with another TTL did not change the bucket")
	_, err = c.NATS.KVStatus(context.Background(), "test-new-facts")
	s.NoError(err, "a bucket that was missing is created")
}

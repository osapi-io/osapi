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

package sinks_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	"github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/sinks"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The audit stream, its subject and the state bucket of the tests.
const (
	stream  = "AUDIT"
	subject = "audit"
	state   = "state"
)

// SinksPublicTestSuite runs each row against a NATS server of its own, with
// the audit stream and the state bucket.
type SinksPublicTestSuite struct {
	suite.Suite

	url   string
	nc    *natsclient.Client
	store *audit.StreamStore
}

// The users of the NATS server of a row: osapi may do each thing, and each
// other user may do each thing but one.
var users = map[string][]string{
	"osapi":    nil,
	"nonames":  {"$JS.API.CONSUMER.NAMES." + stream},
	"nodelete": {"$JS.API.CONSUMER.DELETE." + stream + ".>"},
	"noinfo":   {"$JS.API.CONSUMER.INFO." + stream + ".>"},
}

func TestSinksPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SinksPublicTestSuite))
}

// entriesName is the name of the instrument of the entries, which a row
// replaces.
var entriesName = instruments.AuditSinkEntries.Name

// TearDownSubTest puts back the name of the instrument of the entries.
func (s *SinksPublicTestSuite) TearDownSubTest() {
	instruments.AuditSinkEntries.Name = entriesName
}

// SetupSubTest starts the NATS server of a row.
func (s *SinksPublicTestSuite) SetupSubTest() {
	opts := &natsserver.Options{
		Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: s.T().TempDir(),
	}
	for name, deny := range users {
		u := &natsserver.User{Username: name, Password: "pw"}
		if deny != nil {
			u.Permissions = &natsserver.Permissions{
				Publish: &natsserver.SubjectPermission{Allow: []string{">"}, Deny: deny},
			}
		}
		opts.Users = append(opts.Users, u)
	}
	ns, err := natsserver.NewServer(opts)
	s.Require().NoError(err)
	ns.Start()
	s.T().Cleanup(ns.Shutdown)
	s.Require().True(ns.ReadyForConnections(5 * time.Second))
	s.url = ns.ClientURL()

	s.nc = s.client("osapi")
	ctx := context.Background()
	s.Require().NoError(s.nc.StreamCreateOrUpdate(ctx, jetstream.StreamConfig{
		Name: stream, Subjects: []string{subject + ".>"}, Storage: jetstream.MemoryStorage,
	}))
	s.Require().NoError(s.nc.KVCreateOrUpdate(ctx, jetstream.KeyValueConfig{
		Bucket: state, Storage: jetstream.MemoryStorage,
	}))
	s.store = audit.NewStreamStore(slog.New(slog.DiscardHandler), s.nc, stream, subject)
}

// lockedBuffer is the log of a runner, which its deliveries write while
// the row reads it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends p to the log, under the lock.
func (b *lockedBuffer) Write(
	p []byte,
) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

// String is the log so far, under the lock.
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// client is a connected client of the server of the row, as user.
func (s *SinksPublicTestSuite) client(
	user string,
) *natsclient.Client {
	nc := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{s.url}, Name: "test",
		Auth: natsclient.AuthOptions{
			AuthType: natsclient.UserPassAuth, Username: user, Password: "pw",
		},
	})
	s.Require().NoError(nc.Connect(context.Background()))
	s.T().Cleanup(nc.Close)

	return nc
}

// settings is controller.audit of the tests, with sinks: short waits, so a
// retry comes soon.
func settings(
	sinks ...config.AuditSink,
) config.ControllerAudit {
	return config.ControllerAudit{
		Sinks: sinks, Batch: 10, Wait: "100ms", Timeout: "2s",
		RetryMin: "50ms", RetryMax: "200ms", Behind: 3,
	}
}

// pinSettings is settings with a pin that ends after 300ms with no pull,
// and waits after a failure that pass it.
func pinSettings(
	sinks ...config.AuditSink,
) config.ControllerAudit {
	c := settings(sinks...)
	c.Timeout, c.Wait, c.RetryMin, c.RetryMax = "100ms", "50ms", "300ms", "3s"

	return c
}

// runner is a runner of c on the server of the row, with w as its audit
// log, log as its log, and meter as its meter, each of which can be nil.
func (s *SinksPublicTestSuite) runner(
	c config.ControllerAudit,
	w audit.Writer,
	log *lockedBuffer,
	meter *sdkmetric.MeterProvider,
) *sinks.Runner {
	return s.runnerOn(s.nc, state, c, w, log, meter)
}

// controller is a runner of c on a client of its own, as each controller has
// one. nats-client keeps the pin of a consumer in its handle, so two runners
// on one client share the pin.
func (s *SinksPublicTestSuite) controller(
	c config.ControllerAudit,
) *sinks.Runner {
	return s.runnerOn(s.client("osapi"), state, c, nil, nil, nil)
}

// runnerOn is runner with nc as its client and bucket as its state bucket.
func (s *SinksPublicTestSuite) runnerOn(
	nc sinks.NATS,
	bucket string,
	c config.ControllerAudit,
	w audit.Writer,
	log *lockedBuffer,
	meter *sdkmetric.MeterProvider,
) *sinks.Runner {
	logger := slog.New(slog.DiscardHandler)
	if log != nil {
		logger = slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	opts := sinks.Options{
		Logger: logger, NATS: nc, Stream: stream, Subject: subject, StateBucket: bucket,
		Audit: w, Resolve: resolveHook, Hostname: "controller-01", Config: c,
	}
	if meter != nil {
		opts.Meter = meter.Meter("osapi")
	}
	r, err := sinks.New(opts)
	s.Require().NoError(err)

	return r
}

// publish writes n entries to the audit log, each with the target
// cert-<i>.
func (s *SinksPublicTestSuite) publish(
	n int,
) {
	for i := range n {
		e := audit.Change(context.Background(), audit.ActorSystem, "controller",
			"cert.create", fmt.Sprintf("cert-%d", i), http.StatusOK, "")
		s.Require().NoError(s.store.Write(context.Background(), e))
	}
}

// publishAction writes n entries to the audit log, each with action and
// the target <action>-<i>.
func (s *SinksPublicTestSuite) publishAction(
	action string,
	n int,
) {
	for i := range n {
		e := audit.Change(context.Background(), audit.ActorSystem, "controller",
			action, fmt.Sprintf("%s-%d", action, i), http.StatusOK, "")
		s.Require().NoError(s.store.Write(context.Background(), e))
	}
}

// consumer is the config of the consumer of the sink name, or nil.
func (s *SinksPublicTestSuite) consumer(
	name string,
) *jetstream.ConsumerConfig {
	info, err := s.nc.ConsumerInfo(context.Background(), stream, "sink-"+name)
	if err != nil {
		return nil
	}

	return &info.Config
}

// counting is 1 to n, the sequences of the first n entries of the stream.
func counting(
	n int,
) []uint64 {
	out := make([]uint64, 0, n)
	for i := range n {
		out = append(out, uint64(i+1))
	}

	return out
}

func (s *SinksPublicTestSuite) TestNew() {
	tests := []struct {
		name string
		c    config.ControllerAudit
		// badInstrument gives the instrument of the entries a name that a
		// meter does not make.
		badInstrument bool
		wantErr       string
	}{
		{
			name: "when each sink is valid the runner is made",
			c: settings(
				config.AuditSink{
					Name:   "logs",
					Type:   "syslog",
					Config: map[string]any{"address": "127.0.0.1:514"},
				},
			),
		},
		{
			name: "when a wait is not a duration it names the key",
			c: func() config.ControllerAudit {
				c := settings()
				c.RetryMax = "soon"
				return c
			}(),
			wantErr: "controller.audit.retry_max",
		},
		{
			name: "when the CA file of a webhook does not read it names the sink",
			c: settings(config.AuditSink{
				Name: "siem", Type: "webhook", Config: map[string]any{
					"url": "https://siem.example.com", "secret": hookRef,
					"tls": map[string]any{"ca_file": "/no/such/ca.pem"},
				},
			}),
			wantErr: "the audit sink siem: read ca_file",
		},
		{
			name: "when the CA file of a syslog sink does not read it names the sink",
			c: settings(config.AuditSink{
				Name: "logs", Type: "syslog", Config: map[string]any{
					"address": "127.0.0.1:514",
					"tls":     map[string]any{"enabled": true, "ca_file": "/no/such/ca.pem"},
				},
			}),
			wantErr: "the audit sink logs: read ca_file",
		},
		{
			name: "when the secret of a webhook is not a reference the runner is not made",
			c: settings(config.AuditSink{
				Name: "siem", Type: "webhook", Config: map[string]any{
					"url": "https://siem.example.com", "secret": "hunter2",
				},
			}),
			wantErr: "the audit sink siem:",
		},
		{
			name: "when the secret of a webhook is a reference that does not parse it says so",
			c: settings(config.AuditSink{
				Name: "siem", Type: "webhook", Config: map[string]any{
					"url": "https://siem.example.com", "secret": "secret://default",
				},
			}),
			wantErr: "the audit sink siem: secret://default",
		},
		{
			name: "when the URL of a webhook has a user the runner is not made",
			c: settings(config.AuditSink{
				Name: "siem", Type: "webhook", Config: map[string]any{
					"url": "https://ops:pw@siem.example.com", "secret": hookRef,
				},
			}),
			wantErr: "the audit sink siem: url has a user",
		},
		{
			name:    "when a sink has a type that osapi does not know it says so",
			c:       settings(config.AuditSink{Name: "x", Type: "kafka"}),
			wantErr: `"kafka" is not a sink type of this build: the types are`,
		},
		{
			name: "when a config block has a key that its type does not have it names the key",
			c: settings(config.AuditSink{
				Name:   "logs",
				Type:   "syslog",
				Config: map[string]any{"address": "127.0.0.1:514", "port": 514},
			}),
			wantErr: "the audit sink logs: the type syslog has no setting port",
		},
		{
			name: "when a config block does not decode it says so",
			c: settings(config.AuditSink{
				Name: "logs", Type: "syslog", Config: map[string]any{"tls": "yes"},
			}),
			wantErr: "the audit sink logs:",
		},
		{
			name:          "when the meter does not make an instrument the runner is not made",
			c:             settings(),
			badInstrument: true,
			wantErr:       "the metrics of the audit sinks:",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			opts := sinks.Options{
				Logger: slog.New(slog.DiscardHandler), NATS: s.nc, Config: tt.c,
			}
			if tt.badInstrument {
				instruments.AuditSinkEntries.Name = "a bad name"
				opts.Meter = sdkmetric.NewMeterProvider().Meter("osapi")
			}
			_, err := sinks.New(opts)
			if tt.wantErr == "" {
				s.NoError(err)

				return
			}
			s.Require().Error(err)
			s.Contains(err.Error(), tt.wantErr)
			s.NotContains(err.Error(), "hunter2")
		})
	}
}

func (s *SinksPublicTestSuite) TestSecret() {
	tests := []struct {
		name string
		// block is the config block of the sink that reads ref.
		block   map[string]any
		ref     string
		want    string
		wantErr string
	}{
		{
			name:  "when the reference names a key of a vault it is the value",
			block: map[string]any{"secret": hookRef},
			ref:   hookRef,
			want:  hookKey,
		},
		{
			name:  "when the config names the reference in a list, the sink can read it",
			block: map[string]any{"headers": []any{"plain", map[string]any{"x": hookRef}}},
			ref:   hookRef,
			want:  hookKey,
		},
		{
			name:    "when the config does not name the reference, the sink cannot read it",
			block:   map[string]any{"secret": hookRef},
			ref:     "secret://default/other",
			wantErr: "the audit sink hook reads only the secrets that its config names",
		},
		{
			name:    "when the value is not a reference the error does not show it",
			block:   map[string]any{"secret": "hunter2"},
			ref:     "hunter2",
			wantErr: "the secret is not a reference, secret://<vault>/<key>",
		},
		{
			name:    "when the reference does not parse it says so",
			block:   map[string]any{"secret": "secret://default"},
			ref:     "secret://default",
			wantErr: "secret://default: a reference is secret://<vault>/<key>",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, err := sinks.Secret(context.Background(), resolveHook, tt.block, tt.ref)
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)
				s.NotContains(err.Error(), "hunter2")

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.want, string(got))
		})
	}
}

func (s *SinksPublicTestSuite) TestStart() {
	tests := []struct {
		name string
		// run starts what the row needs, and checks it.
		run func(ctrl *gomock.Controller)
	}{
		{
			name: "when a sink is new Start makes its pinned consumer and writes audit_sink.create",
			run: func(ctrl *gomock.Controller) {
				w := mocks.NewMockWriter(ctrl)
				w.EXPECT().Write(gomock.Any(), audittest.Action("audit_sink.create")).
					Times(2).Return(nil)
				r := s.runner(settings(newSyslogServer(s.T(), false).spec("logs"),
					newHookServer(s.T(), ok).spec("siem")), w, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				r.Stop()

				c := s.consumer("siem")
				s.Require().NotNil(c)
				s.Equal(jetstream.PriorityPolicyPinned, c.PriorityPolicy)
				s.Equal([]string{"sink"}, c.PriorityGroups)
				s.Equal(jetstream.AckAllPolicy, c.AckPolicy)
				s.Equal(jetstream.DeliverAllPolicy, c.DeliverPolicy)
				s.Equal(10, c.MaxAckPending)
				s.Equal(4*time.Second, c.AckWait)
				s.Equal(6*time.Second, c.PinnedTTL)
				s.NotNil(s.consumer("logs"))
			},
		},
		{
			name: "when the consumer of a sink exists Start updates it and writes no entry",
			run: func(ctrl *gomock.Controller) {
				w := mocks.NewMockWriter(ctrl)
				w.EXPECT().Write(gomock.Any(), audittest.Action("audit_sink.create")).Return(nil)
				spec := newSyslogServer(s.T(), false).spec("logs")
				first := s.runner(settings(spec), w, nil, nil)
				s.Require().NoError(first.Start(context.Background()))
				first.Stop()

				c := settings(spec)
				c.Batch = 50
				second := s.runner(c, w, nil, nil)
				s.Require().NoError(second.Start(context.Background()))
				second.Stop()
				s.Equal(50, s.consumer("logs").MaxAckPending)
			},
		},
		{
			name: "when a sink starts at new it gets only the entries after its consumer is made",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				s.publish(5)
				spec := h.spec("siem")
				spec.Start = sinks.StartNew
				r := s.runner(settings(spec), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.Equal(jetstream.DeliverNewPolicy, s.consumer("siem").DeliverPolicy)
				s.publish(3)

				s.Eventually(
					func() bool { return len(h.seqs()) == 3 },
					10*time.Second,
					20*time.Millisecond,
				)
				s.Equal([]uint64{6, 7, 8}, h.seqs())
			},
		},
		{
			name: "when the start of a sink with a consumer changes the consumer keeps its start",
			run: func(*gomock.Controller) {
				spec := newSyslogServer(s.T(), false).spec("logs")
				spec.Start = sinks.StartAll
				first := s.runner(settings(spec), nil, nil, nil)
				s.Require().NoError(first.Start(context.Background()))
				first.Stop()

				spec.Start = sinks.StartNew
				second := s.runner(settings(spec), nil, nil, nil)
				s.Require().NoError(second.Start(context.Background()))
				second.Stop()
				s.Equal(jetstream.DeliverAllPolicy, s.consumer("logs").DeliverPolicy)
			},
		},
		{
			name: "when the consumer of a sink does not read Start fails",
			run: func(*gomock.Controller) {
				spec := newSyslogServer(s.T(), false).spec("logs")
				first := s.runner(settings(spec), nil, nil, nil)
				s.Require().NoError(first.Start(context.Background()))
				first.Stop()

				r := s.runnerOn(s.client("noinfo"), state, settings(spec), nil, nil, nil)
				err := r.Start(context.Background())
				s.Require().Error(err)
				s.Contains(err.Error(), "make the consumer of the audit sink logs")
			},
		},
		{
			name: "when a sink filters by action it gets only those entries, and its position passes the others",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				spec := h.spec("siem")
				spec.Actions = []string{"agent.", "jointoken.create"}
				r := s.runner(settings(spec), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.publish(2)
				s.Eventually(func() bool {
					status, err := r.Status(context.Background())
					return err == nil && status[0].Position == 2
				}, 10*time.Second, 20*time.Millisecond)
				s.Empty(h.taken())

				s.publishAction("agent.admit", 1)
				s.publish(1)
				s.publishAction("jointoken.create", 1)
				s.Eventually(
					func() bool { return len(h.seqs()) == 2 },
					10*time.Second,
					20*time.Millisecond,
				)
				s.Equal([]uint64{3, 5}, h.seqs())
			},
		},
		{
			name: "when a sink filters by an operation it gets the entries of the API with that operationId",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				spec := h.spec("siem")
				spec.Actions = []string{"PutNodeHostname"}
				r := s.runner(settings(spec), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				for i, id := range []string{"GetNodeHostname", "PutNodeHostname"} {
					s.Require().NoError(s.store.Write(context.Background(), audit.Entry{
						ID:           fmt.Sprintf("api-%d", i),
						Timestamp:    time.Now(),
						User:         "alice",
						Path:         "/api/node/web-01/hostname",
						OperationID:  id,
						ResponseCode: http.StatusOK,
					}))
				}
				s.Eventually(
					func() bool { return len(h.seqs()) == 1 },
					10*time.Second,
					20*time.Millisecond,
				)
				s.Equal([]uint64{2}, h.seqs())
			},
		},
		{
			name: "when the config no longer names a sink Start deletes its consumer and writes audit_sink.delete",
			run: func(ctrl *gomock.Controller) {
				w := mocks.NewMockWriter(ctrl)
				w.EXPECT().Write(gomock.Any(), audittest.Action("audit_sink.create")).Return(nil)
				w.EXPECT().Write(gomock.Any(), gomock.Cond(func(e audit.Entry) bool {
					return e.Action == "audit_sink.delete" && e.Target == "old" &&
						e.ResponseCode == http.StatusOK && e.Actor == audit.ActorSystem
				})).Return(nil)
				old := s.runner(settings(newSyslogServer(s.T(), false).spec("old")), w, nil, nil)
				s.Require().NoError(old.Start(context.Background()))
				old.Stop()

				r := s.runner(settings(), w, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				r.Stop()
				s.Nil(s.consumer("old"))
			},
		},
		{
			name: "when the consumer of a new sink cannot be made Start fails and writes the failure",
			run: func(ctrl *gomock.Controller) {
				w := mocks.NewMockWriter(ctrl)
				w.EXPECT().Write(gomock.Any(), gomock.Cond(func(e audit.Entry) bool {
					return e.Action == "audit_sink.create" &&
						e.ResponseCode == http.StatusInternalServerError
				})).Return(errors.New("no log"))
				r, err := sinks.New(sinks.Options{
					Logger: slog.New(slog.DiscardHandler), NATS: s.nc, Stream: stream,
					Subject: "", Audit: w,
					Config: settings(newSyslogServer(s.T(), false).spec("logs")),
				})
				s.Require().NoError(err)
				err = r.Start(context.Background())
				s.Require().Error(err)
				s.Contains(err.Error(), "make the consumer of the audit sink logs")
			},
		},
		{
			name: "when the client is not connected Start fails",
			run: func(*gomock.Controller) {
				nc := natsclient.New(
					slog.New(slog.DiscardHandler),
					&natsclient.Options{URLs: []string{s.url}},
				)
				err := s.runnerOn(nc, state, settings(), nil, nil, nil).Start(context.Background())
				s.ErrorIs(err, natsclient.ErrNotConnected)
				s.Contains(err.Error(), "list the consumers of the audit stream")
			},
		},
		{
			name: "when the consumers of the stream do not list Start fails",
			run: func(*gomock.Controller) {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				err := s.runnerOn(s.client("nonames"), state, settings(), nil, nil, nil).Start(ctx)
				s.Require().Error(err)
				s.Contains(err.Error(), "list the consumers of the audit stream")
			},
		},
		{
			name: "when the consumer of an old sink does not delete Start fails and writes the failure",
			run: func(ctrl *gomock.Controller) {
				w := mocks.NewMockWriter(ctrl)
				w.EXPECT().Write(gomock.Any(), audittest.Action("audit_sink.create")).Return(nil)
				w.EXPECT().Write(gomock.Any(), gomock.Cond(func(e audit.Entry) bool {
					return e.Action == "audit_sink.delete" &&
						e.ResponseCode == http.StatusInternalServerError &&
						strings.Contains(e.RequestSummary, `"error"`)
				})).Return(nil)
				old := s.runner(settings(newSyslogServer(s.T(), false).spec("old")), w, nil, nil)
				s.Require().NoError(old.Start(context.Background()))
				old.Stop()

				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				err := s.runnerOn(s.client("nodelete"), state, settings(), w, nil, nil).Start(ctx)
				s.Require().Error(err)
				s.Contains(err.Error(), "delete the consumer sink-old of the audit stream")
			},
		},
		{
			name: "when the audit stream does not exist Start fails",
			run: func(*gomock.Controller) {
				r, err := sinks.New(sinks.Options{
					Logger: slog.New(slog.DiscardHandler), NATS: s.nc, Stream: "NONE",
					Subject: subject, Config: settings(),
				})
				s.Require().NoError(err)
				err = r.Start(context.Background())
				s.Require().Error(err)
				s.Contains(err.Error(), "list the consumers of the audit stream")
			},
		},
		{
			name: "when entries are in the log a webhook gets each one once, in order, signed",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				s.publish(5)
				r := s.runner(settings(h.spec("siem")), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.publish(20)

				s.Eventually(
					func() bool { return len(h.seqs()) >= 25 },
					10*time.Second,
					20*time.Millisecond,
				)
				s.Equal(counting(25), h.seqs())
				for _, req := range h.taken() {
					s.Equal(sinks.Sign([]byte(hookKey), req.body), req.signature)
					s.Contains(string(req.body), `"action":"cert.create"`)
				}
			},
		},
		{
			name: "when entries are in the log a syslog server gets each one as an RFC 5424 message",
			run: func(*gomock.Controller) {
				srv := newSyslogServer(s.T(), false)
				r := s.runner(settings(srv.spec("logs")), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.publish(3)

				s.Eventually(
					func() bool { return len(srv.taken()) == 3 },
					10*time.Second,
					20*time.Millisecond,
				)
				for i, msg := range srv.taken() {
					s.Regexp(`^<110>1 \S+Z controller-01 osapi - audit - \{.*\}$`, msg)
					s.Contains(msg, fmt.Sprintf(`"target":"cert-%d"`, i))
					s.Contains(msg, fmt.Sprintf(`"seq":%d`, i+1))
				}
			},
		},
		{
			name: "when an entry of the log does not parse the sink gets the others",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				s.Require().NoError(s.nc.Publish(context.Background(), subject+".bad", []byte("{")))
				s.publish(1)
				r := s.runner(settings(h.spec("siem")), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()

				s.Eventually(
					func() bool { return len(h.seqs()) == 1 },
					10*time.Second,
					20*time.Millisecond,
				)
				s.Equal([]uint64{2}, h.seqs())
				s.Eventually(func() bool {
					status, err := r.Status(context.Background())
					return err == nil && status[0].Position == 2
				}, 10*time.Second, 20*time.Millisecond)
			},
		},
		{
			name: "when NATS goes away during a delivery the runner keeps trying until Stop",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				h.hold = make(chan struct{})
				nc := s.client("osapi")
				var log lockedBuffer
				r := s.runnerOn(nc, state, settings(h.spec("siem")), nil, &log, nil)
				s.publish(1)
				s.Require().NoError(r.Start(context.Background()))
				s.Eventually(
					func() bool { return len(h.taken()) == 0 && h.waiting() },
					10*time.Second,
					20*time.Millisecond,
				)
				nc.Close()
				close(h.hold)
				s.Eventually(func() bool {
					return strings.Contains(log.String(), "a pull of an audit sink failed")
				}, 10*time.Second, 20*time.Millisecond)
				r.Stop()
				s.Contains(log.String(), "the ack of a batch of an audit sink failed")
				s.Contains(log.String(), "the status of an audit sink is not read")
			},
		},
		{
			name: "when the consumer of a sink is deleted the runner says so until Stop",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				var log lockedBuffer
				r := s.runnerOn(s.nc, state, settings(h.spec("siem")), nil, &log, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.Require().NoError(s.nc.ConsumerDelete(context.Background(), stream, "sink-siem"))

				s.Eventually(func() bool {
					return strings.Contains(
						log.String(),
						"the consumer of an audit sink does not read",
					)
				}, 10*time.Second, 20*time.Millisecond)
			},
		},
		{
			name: "when two controllers deliver from one consumer the sink gets each entry once, in order",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				c := settings(h.spec("siem"))
				a, b := s.controller(c), s.controller(c)
				s.Require().NoError(a.Start(context.Background()))
				defer a.Stop()
				s.Require().NoError(b.Start(context.Background()))
				defer b.Stop()
				for range 5 {
					s.publish(10)
					time.Sleep(30 * time.Millisecond)
				}

				s.Eventually(
					func() bool { return len(h.seqs()) >= 50 },
					15*time.Second,
					20*time.Millisecond,
				)
				time.Sleep(300 * time.Millisecond)
				s.Equal(counting(50), h.seqs())
			},
		},
		{
			name: "when a sink is down for longer than the pin two controllers still send in order",
			run: func(*gomock.Controller) {
				var down atomic.Bool
				down.Store(true)
				h := newHookServer(s.T(), func(int) int {
					if down.Load() {
						return http.StatusServiceUnavailable
					}
					return http.StatusOK
				})
				// The pin ends after 300ms with no pull. The waits after a
				// failure are 300ms, 600ms and 1.2s.
				c := pinSettings(h.spec("siem"))
				a, b := s.controller(c), s.controller(c)
				s.Require().NoError(a.Start(context.Background()))
				defer a.Stop()
				s.Require().NoError(b.Start(context.Background()))
				defer b.Stop()
				s.publish(1)
				s.Eventually(
					func() bool { return len(h.taken()) >= 1 },
					10*time.Second,
					20*time.Millisecond,
				)
				time.Sleep(600 * time.Millisecond)
				s.publish(3)
				time.Sleep(600 * time.Millisecond)
				down.Store(false)

				s.Eventually(
					func() bool { return len(h.seqs()) >= 4 },
					15*time.Second,
					20*time.Millisecond,
				)
				time.Sleep(300 * time.Millisecond)
				s.Equal(counting(4), h.seqs())
			},
		},
		{
			name: "when the controller that holds a batch stops the next one sends that batch first",
			run: func(*gomock.Controller) {
				var down atomic.Bool
				down.Store(true)
				h := newHookServer(s.T(), func(int) int {
					if down.Load() {
						return http.StatusServiceUnavailable
					}
					return http.StatusOK
				})
				c := pinSettings(h.spec("siem"))
				a := s.controller(c)
				s.Require().NoError(a.Start(context.Background()))
				s.publish(1)
				s.Eventually(
					func() bool { return len(h.taken()) >= 1 },
					10*time.Second,
					20*time.Millisecond,
				)
				a.Stop()
				b := s.controller(c)
				s.Require().NoError(b.Start(context.Background()))
				defer b.Stop()
				down.Store(false)
				s.publish(3)

				s.Eventually(
					func() bool { return len(h.seqs()) >= 4 },
					15*time.Second,
					20*time.Millisecond,
				)
				time.Sleep(300 * time.Millisecond)
				s.Equal(counting(4), h.seqs())
			},
		},
		{
			name: "when NATS goes away during a retry the runner keeps the batch until Stop",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), func(int) int { return http.StatusServiceUnavailable })
				nc := s.client("osapi")
				var log lockedBuffer
				r := s.runnerOn(nc, "", settings(h.spec("siem")), nil, &log, nil)
				s.publish(1)
				s.Require().NoError(r.Start(context.Background()))
				s.Eventually(
					func() bool { return len(h.taken()) >= 1 },
					10*time.Second,
					20*time.Millisecond,
				)
				nc.Close()
				n := len(h.taken())

				s.Eventually(
					func() bool { return len(h.taken()) >= n+2 },
					10*time.Second,
					20*time.Millisecond,
				)
				r.Stop()
				s.Contains(log.String(), "a pull of an audit sink that holds a batch failed")
			},
		},
		{
			name: "when a webhook fails it gets the batch again after a wait that doubles",
			run: func(*gomock.Controller) {
				// The first three posts fail.
				h := newHookServer(s.T(), func(n int) int {
					if n < 3 {
						return http.StatusServiceUnavailable
					}
					return http.StatusOK
				})
				reader := sdkmetric.NewManualReader()
				mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
				r := s.runner(settings(h.spec("siem")), nil, nil, mp)
				s.publish(4)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()

				s.Eventually(
					func() bool { return len(h.seqs()) >= 4 },
					10*time.Second,
					20*time.Millisecond,
				)
				s.Equal(counting(4), h.seqs())
				reqs := h.taken()
				s.Require().GreaterOrEqual(len(reqs), 4)
				// The waits are 50ms, 100ms and 200ms.
				s.GreaterOrEqual(reqs[1].at.Sub(reqs[0].at), 50*time.Millisecond)
				s.GreaterOrEqual(reqs[2].at.Sub(reqs[1].at), 100*time.Millisecond)
				s.GreaterOrEqual(reqs[3].at.Sub(reqs[2].at), 200*time.Millisecond)
				s.Equal(int64(3), failures(s, reader))

				status, err := r.Status(context.Background())
				s.Require().NoError(err)
				s.Require().Len(status, 1)
				s.Contains(status[0].Error, "the sink answered 503 Service Unavailable")
				s.False(status[0].DeliveredAt.IsZero())
				s.True(status[0].DeliveredAt.After(status[0].ErrorAt))
			},
		},
		{
			name: "when a webhook refuses a batch for good it is a dead letter, and the next batch goes",
			run: func(ctrl *gomock.Controller) {
				w := mocks.NewMockWriter(ctrl)
				w.EXPECT().Write(gomock.Any(), audittest.Action("audit_sink.create")).Return(nil)
				w.EXPECT().Write(gomock.Any(), audittest.Action("audit_sink.dead_letter")).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						s.Equal("siem", e.Target)
						s.Equal(http.StatusInternalServerError, e.ResponseCode)
						s.Contains(e.RequestSummary, `"first_seq":"1"`)
						s.Contains(e.RequestSummary, "refuses the batch for good")

						return nil
					})
				h := newHookServer(s.T(), func(n int) int {
					if n == 0 {
						return http.StatusBadRequest
					}

					return http.StatusOK
				})
				log := &lockedBuffer{}
				r := s.runner(settings(h.spec("siem")), w, log, nil)
				s.publish(3)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.Eventually(func() bool { return len(h.taken()) >= 1 },
					10*time.Second, 20*time.Millisecond)
				s.publish(2)

				s.Eventually(func() bool { return slices.Contains(h.seqs(), 5) },
					10*time.Second, 20*time.Millisecond)
				s.NotContains(h.seqs(), uint64(1))
				s.Contains(log.String(), "an audit sink refused a batch for good")
			},
		},
		{
			name: "when a sink refuses a batch of only dead letters it writes no entry",
			run: func(ctrl *gomock.Controller) {
				w := mocks.NewMockWriter(ctrl)
				w.EXPECT().Write(gomock.Any(), audittest.Action("audit_sink.create")).Return(nil)
				h := newHookServer(s.T(), func(int) int { return http.StatusBadRequest })
				r := s.runner(settings(h.spec("siem")), w, nil, nil)
				s.publishAction("audit_sink.dead_letter", 2)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()

				s.Eventually(func() bool {
					status, err := r.Status(context.Background())
					return err == nil && status[0].Position == 2
				}, 10*time.Second, 20*time.Millisecond)
			},
		},
		{
			name: "when a sink is slow the log takes each entry at once, and the sink falls behind",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				h.hold = make(chan struct{})
				r := s.runner(settings(h.spec("siem")), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()

				start := time.Now()
				s.publish(100)
				s.Less(time.Since(start), 2*time.Second)
				s.Eventually(func() bool {
					status, err := r.Status(context.Background())
					return err == nil && status[0].Backlog == 100
				}, 5*time.Second, 20*time.Millisecond)
				close(h.hold)
				s.Eventually(
					func() bool { return len(h.seqs()) >= 100 },
					15*time.Second,
					20*time.Millisecond,
				)
				s.Equal(counting(100), h.seqs())
			},
		},
		{
			name: "when a webhook delivers and fails its secret is in no span, log or status",
			run: func(*gomock.Controller) {
				recorder := tracetest.NewSpanRecorder()
				previous := otel.GetTracerProvider()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
				)
				defer otel.SetTracerProvider(previous)
				h := newHookServer(s.T(), func(n int) int {
					if n == 0 {
						return http.StatusInternalServerError
					}
					return http.StatusOK
				})
				var log lockedBuffer
				r := s.runner(settings(h.spec("siem")), nil, &log, nil)
				s.publish(2)
				s.Require().NoError(r.Start(context.Background()))
				s.Eventually(
					func() bool { return len(h.seqs()) >= 2 },
					10*time.Second,
					20*time.Millisecond,
				)
				r.Stop()

				spans := recorder.Ended()
				s.True(slices.ContainsFunc(spans, func(sp sdktrace.ReadOnlySpan) bool {
					return sp.Name() == "audit.sink.deliver"
				}))
				s.Empty(audittest.Leaks(hookKey, nil, spans))
				status, err := r.Status(context.Background())
				s.Require().NoError(err)
				s.NotEmpty(status[0].Error)
				s.NotContains(status[0].Error, hookKey)
				s.NotContains(status[0].Error, "token=abc")
				s.NotContains(log.String(), hookKey)
				s.NotContains(log.String(), "token=abc")
			},
		},
		{
			name: "when a sink delivers its telemetry counts what it sent, with no secret and no entry",
			run: func(*gomock.Controller) {
				recorder := tracetest.NewSpanRecorder()
				previous := otel.GetTracerProvider()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
				)
				defer otel.SetTracerProvider(previous)
				reader := sdkmetric.NewManualReader()
				mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
				h := newHookServer(s.T(), func(n int) int {
					if n == 0 {
						return http.StatusInternalServerError
					}
					return http.StatusOK
				})
				r := s.runner(settings(h.spec("siem")), nil, nil, mp)
				s.publish(2)
				s.Require().NoError(r.Start(context.Background()))
				s.Eventually(
					func() bool { return len(h.seqs()) >= 2 },
					10*time.Second,
					20*time.Millisecond,
				)
				// The runner acks the batch and records the delivery after the
				// sink took it: wait for the two, not only for the sink.
				s.Eventually(
					func() bool {
						v := sinkMetrics(s, reader).values
						return v["audit_sink_backlog"] == 0 &&
							v["audit_sink_last_delivery_timestamp_seconds"] > 0
					},
					10*time.Second,
					20*time.Millisecond,
				)
				r.Stop()

				// The two entries as the sink got them, in its one batch.
				size := len(h.taken()[1].body) - len(`{"entries":[,]}`)
				got := sinkMetrics(s, reader)
				s.Equal(map[string]float64{
					"audit_sink_entries_total":    2,
					"audit_sink_bytes_total":      float64(size),
					"audit_sink_batches_total":    1,
					"audit_sink_failures_total":   1,
					"audit_sink_retries_total":    1,
					"audit_sink_delivery_seconds": 2,
					"audit_sink_backlog":          0,
				}, withoutTime(got.values))
				s.InDelta(
					float64(time.Now().Unix()),
					got.values["audit_sink_last_delivery_timestamp_seconds"],
					60,
				)
				s.Equal([]string{"siem", "webhook"}, got.labels)

				var results []string
				var values []string
				for _, sp := range recorder.Ended() {
					for _, kv := range sp.Attributes() {
						values = append(values, kv.Value.String())
						if string(kv.Key) == "osapi.audit.sink.result" {
							results = append(results, kv.Value.AsString())
						}
					}
				}
				s.Equal([]string{"failed", "delivered"}, results)
				for _, v := range append(values, got.labels...) {
					for _, banned := range []string{hookKey, "token=abc", "cert-", "cert.create"} {
						s.NotContains(v, banned)
					}
				}
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.run(gomock.NewController(s.T()))
		})
	}
}

// metricsOf are the metrics of the sinks: the sum of the values of each, or
// the count of a histogram, and each label value, sorted, once.
type metricsOf struct {
	values map[string]float64
	labels []string
}

// sinkMetrics are the metrics of the sinks that reader collects.
func sinkMetrics(
	s *SinksPublicTestSuite,
	reader *sdkmetric.ManualReader,
) metricsOf {
	var rm metricdata.ResourceMetrics
	s.Require().NoError(reader.Collect(context.Background(), &rm))
	out := metricsOf{values: map[string]float64{}}
	var attrs []attribute.Set
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, dp := range d.DataPoints {
					out.values[m.Name] += float64(dp.Value)
					attrs = append(attrs, dp.Attributes)
				}
			case metricdata.Gauge[int64]:
				for _, dp := range d.DataPoints {
					out.values[m.Name] += float64(dp.Value)
					attrs = append(attrs, dp.Attributes)
				}
			case metricdata.Gauge[float64]:
				for _, dp := range d.DataPoints {
					out.values[m.Name] += dp.Value
					attrs = append(attrs, dp.Attributes)
				}
			case metricdata.Histogram[float64]:
				for _, dp := range d.DataPoints {
					out.values[m.Name] += float64(dp.Count)
					attrs = append(attrs, dp.Attributes)
				}
			}
		}
	}
	for _, set := range attrs {
		for _, kv := range set.ToSlice() {
			out.labels = append(out.labels, kv.Value.AsString())
		}
	}
	slices.Sort(out.labels)
	out.labels = slices.Compact(out.labels)

	return out
}

// withoutTime is values with no time of a last delivery, which changes.
func withoutTime(
	values map[string]float64,
) map[string]float64 {
	out := maps.Clone(values)
	delete(out, "audit_sink_last_delivery_timestamp_seconds")

	return out
}

// failures is the sum of the counter of the failures of the sinks.
func failures(
	s *SinksPublicTestSuite,
	reader *sdkmetric.ManualReader,
) int64 {
	var rm metricdata.ResourceMetrics
	s.Require().NoError(reader.Collect(context.Background(), &rm))
	var sum int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if d, ok := m.Data.(metricdata.Sum[int64]); ok &&
				m.Name == "audit_sink_failures_total" {
				for _, dp := range d.DataPoints {
					sum += dp.Value
				}
			}
		}
	}

	return sum
}

func (s *SinksPublicTestSuite) TestSteps() {
	tests := []struct {
		name string
		// run starts what the row needs, and checks it.
		run func(ctrl *gomock.Controller)
	}{
		{
			name: "when the config has sinks each is a reconciler in each controller, with no pause",
			run: func(*gomock.Controller) {
				r := s.runner(settings(newSyslogServer(s.T(), false).spec("logs"),
					newHookServer(s.T(), ok).spec("siem")), nil, nil, nil)
				steps := r.Steps()
				names := make([]string, 0, len(steps))
				for d := range steps {
					names = append(names, d.Name)
					s.Equal(reconciler.ModeEach, d.Mode)
					s.Equal(reconciler.ProcessController, d.Process)
					s.True(d.NoPause)
					s.Equal("AuditSink", d.Kind)
					s.Equal(10*time.Second, d.Deadline)
				}
				slices.Sort(names)
				s.Equal([]string{"audit-sink-logs", "audit-sink-siem"}, names)
			},
		},
		{
			name: "when the consumer of a sink is gone its reconciler makes it again and writes audit_sink.create",
			run: func(ctrl *gomock.Controller) {
				w := mocks.NewMockWriter(ctrl)
				w.EXPECT().
					Write(gomock.Any(), audittest.Action("audit_sink.create")).
					Times(2).
					Return(nil)
				r := s.runner(settings(newSyslogServer(s.T(), false).spec("logs")), w, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.Require().NoError(s.nc.ConsumerDelete(context.Background(), stream, "sink-logs"))

				for _, step := range r.Steps() {
					s.NoError(step(context.Background()))
				}
				s.NotNil(s.consumer("logs"))
			},
		},
		{
			name: "when a delivery failed the reconciler reports the entries and the tries, until one succeeds",
			run: func(*gomock.Controller) {
				var fail atomic.Bool
				fail.Store(true)
				h := newHookServer(s.T(), func(int) int {
					if fail.Load() {
						return http.StatusServiceUnavailable
					}
					return http.StatusOK
				})
				r := s.runner(settings(h.spec("siem")), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.publish(1)
				var step reconciler.Step
				for _, st := range r.Steps() {
					step = st
				}
				s.Eventually(func() bool {
					err := step(context.Background())
					return err != nil && strings.Contains(err.Error(),
						"the delivery of entries 1 to 1 failed 2 times: post to")
				}, 10*time.Second, 20*time.Millisecond)
				s.ErrorContains(step(context.Background()), "503 Service Unavailable")

				fail.Store(false)
				s.Eventually(func() bool { return step(context.Background()) == nil },
					10*time.Second, 20*time.Millisecond)
			},
		},
		{
			name: "when the consumer of a sink does not read its reconciler says so",
			run: func(*gomock.Controller) {
				spec := newSyslogServer(s.T(), false).spec("logs")
				first := s.runner(settings(spec), nil, nil, nil)
				s.Require().NoError(first.Start(context.Background()))
				first.Stop()

				r := s.runnerOn(s.client("noinfo"), state, settings(spec), nil, nil, nil)
				for _, step := range r.Steps() {
					s.ErrorContains(
						step(context.Background()),
						"the consumer of the audit sink logs",
					)
				}
			},
		},
		{
			name: "when the runner did not start its reconciler starts no delivery",
			run: func(*gomock.Controller) {
				h := newHookServer(s.T(), ok)
				first := s.runner(settings(h.spec("siem")), nil, nil, nil)
				s.Require().NoError(first.Start(context.Background()))
				first.Stop()

				r := s.runner(settings(h.spec("siem")), nil, nil, nil)
				s.publish(1)
				for _, step := range r.Steps() {
					s.NoError(step(context.Background()))
				}
				time.Sleep(300 * time.Millisecond)
				s.Empty(h.taken())
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.run(gomock.NewController(s.T()))
		})
	}
}

func (s *SinksPublicTestSuite) TestStatus() {
	tests := []struct {
		name string
		run  func()
	}{
		{
			name: "when a sink is down its status has the backlog, the error and no delivery",
			run: func() {
				spec := config.AuditSink{
					Name:   "logs",
					Type:   "syslog",
					Config: map[string]any{"address": closedAddress(s.T())},
				}
				reader := sdkmetric.NewManualReader()
				mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
				r := s.runner(settings(spec), nil, nil, mp)
				s.publish(4)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()

				s.Eventually(func() bool {
					status, err := r.Status(context.Background())
					return err == nil && status[0].Error != ""
				}, 10*time.Second, 20*time.Millisecond)
				status, err := r.Status(context.Background())
				s.Require().NoError(err)
				s.Equal("logs", status[0].Name)
				s.Equal("syslog", status[0].Type)
				s.Equal("audit-sink-logs", status[0].Reconciler)
				s.Equal(spec.Config["address"], status[0].Destination)
				s.Equal(uint64(0), status[0].Position)
				s.Equal(uint64(4), status[0].Backlog)
				s.True(status[0].DeliveredAt.IsZero())
				s.Contains(status[0].Error, "connect to "+spec.Config["address"].(string))
				s.Equal(int64(4), backlogGauge(s, reader, "logs"))
			},
		},
		{
			name: "when a sink took each entry its position is the last one and it has no backlog",
			run: func() {
				h := newHookServer(s.T(), ok)
				r := s.runner(settings(h.spec("siem")), nil, nil, nil)
				s.publish(3)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()

				s.Eventually(func() bool {
					status, err := r.Status(context.Background())
					return err == nil && status[0].Position == 3
				}, 10*time.Second, 20*time.Millisecond)
				status, err := r.Status(context.Background())
				s.Require().NoError(err)
				s.Equal(uint64(0), status[0].Backlog)
				s.Equal(h.URL+"/osapi", status[0].Destination)
				s.Empty(status[0].Error)
			},
		},
		{
			name: "when the controller has no state bucket the status has no delivery and no error",
			run: func() {
				r := s.runnerOn(s.nc, "", settings(config.AuditSink{
					Name:   "logs",
					Type:   "syslog",
					Config: map[string]any{"address": closedAddress(s.T())},
				}), nil, nil, nil)
				s.publish(1)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				time.Sleep(300 * time.Millisecond)

				status, err := r.Status(context.Background())
				s.Require().NoError(err)
				s.Equal(uint64(1), status[0].Backlog)
				s.Empty(status[0].Error)
				s.True(status[0].ErrorAt.IsZero())
			},
		},
		{
			name: "when the state bucket does not read the status fails, and a delivery writes no status",
			run: func() {
				var log lockedBuffer
				r := s.runnerOn(s.nc, "none", settings(config.AuditSink{
					Name:   "logs",
					Type:   "syslog",
					Config: map[string]any{"address": closedAddress(s.T())},
				}), nil, &log, nil)
				s.publish(1)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.Eventually(func() bool {
					return strings.Contains(log.String(), "the status of an audit sink is not read")
				}, 10*time.Second, 20*time.Millisecond)

				_, err := r.Status(context.Background())
				s.Require().Error(err)
				s.Contains(err.Error(), "read the status of the audit sink logs")
				s.ErrorIs(err, jetstream.ErrBucketNotFound)
				s.NotContains(log.String(), "the status of an audit sink is not written")
			},
		},
		{
			name: "when the status of a sink does not decode it is empty and logged, and a delivery writes it again",
			run: func() {
				_, err := s.nc.KVPut(
					context.Background(),
					state,
					sinks.StateKey("logs"),
					[]byte("not json"),
				)
				s.Require().NoError(err)
				var log lockedBuffer
				r := s.runner(settings(config.AuditSink{
					Name:   "logs",
					Type:   "syslog",
					Config: map[string]any{"address": closedAddress(s.T())},
				}), nil, &log, nil)
				s.publish(1)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()

				s.Eventually(func() bool {
					status, err := r.Status(context.Background())
					return err == nil && status[0].Error != ""
				}, 10*time.Second, 20*time.Millisecond)
				s.Contains(log.String(), "the status of an audit sink does not decode")
			},
		},
		{
			name: "when the state bucket refuses a status the delivery logs it and the status is empty",
			run: func() {
				s.Require().
					NoError(s.nc.KVCreateOrUpdate(context.Background(), jetstream.KeyValueConfig{
						Bucket: "tiny", Storage: jetstream.MemoryStorage, MaxValueSize: 1,
					}))
				var log lockedBuffer
				h := newHookServer(s.T(), ok)
				r := s.runnerOn(s.nc, "tiny", settings(h.spec("siem")), nil, &log, nil)
				s.publish(1)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.Eventually(func() bool {
					return strings.Contains(
						log.String(),
						"the status of an audit sink is not written",
					)
				}, 10*time.Second, 20*time.Millisecond)

				status, err := r.Status(context.Background())
				s.Require().NoError(err)
				s.Equal(counting(1), h.seqs())
				s.True(status[0].DeliveredAt.IsZero())
				s.Empty(status[0].Error)
			},
		},
		{
			name: "when the consumer of a sink is gone the status fails with its name and the gauge has no value",
			run: func() {
				reader := sdkmetric.NewManualReader()
				mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
				r := s.runner(settings(newSyslogServer(s.T(), false).spec("logs")), nil, nil, mp)
				_, err := r.Status(context.Background())
				s.Require().Error(err)
				s.Contains(err.Error(), "read the consumer of the audit sink logs")
				s.Equal(int64(-1), backlogGauge(s, reader, "logs"))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, tt.run)
	}
}

// backlogGauge is the backlog of the sink name in the gauge.
func backlogGauge(
	s *SinksPublicTestSuite,
	reader *sdkmetric.ManualReader,
	name string,
) int64 {
	var rm metricdata.ResourceMetrics
	s.Require().NoError(reader.Collect(context.Background(), &rm))
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if g, ok := m.Data.(metricdata.Gauge[int64]); ok && m.Name == "audit_sink_backlog" {
				for _, dp := range g.DataPoints {
					if v, ok := dp.Attributes.Value(
						"osapi_audit_sink",
					); ok &&
						v.AsString() == name {
						return dp.Value
					}
				}
			}
		}
	}

	return -1
}

func (s *SinksPublicTestSuite) TestConditions() {
	down := func() config.AuditSink {
		return config.AuditSink{
			Name: "logs", Type: "syslog", Config: map[string]any{"address": closedAddress(s.T())},
		}
	}
	// NATS acks a publish before it counts the entry in a consumer, so a
	// row waits until the consumer of the sink counts its n entries.
	counted := func(r *sinks.Runner, n uint64) {
		s.Eventually(func() bool {
			status, err := r.Status(context.Background())
			return err == nil && status[0].Backlog == n
		}, 5*time.Second, 20*time.Millisecond)
	}
	tests := []struct {
		name string
		run  func()
	}{
		{
			name: "when the controller has no sink it has no condition",
			run: func() {
				r := s.runner(settings(), nil, nil, nil)
				s.Nil(r.Conditions(context.Background()))
			},
		},
		{
			name: "when a sink has fewer entries to send than behind the condition is false",
			run: func() {
				r := s.runner(settings(down()), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.publish(2)
				counted(r, 2)

				got := r.Conditions(context.Background())
				s.Require().Len(got, 1)
				s.Equal(types.ConditionAuditSinkBehind, got[0].Type)
				s.False(got[0].Status)
				s.Empty(got[0].Reason)
			},
		},
		{
			name: "when a sink has behind entries to send the condition is true and keeps its time",
			run: func() {
				r := s.runner(settings(down()), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				defer r.Stop()
				s.publish(3)
				counted(r, 3)

				first := r.Conditions(context.Background())
				s.Require().Len(first, 1)
				s.True(first[0].Status)
				s.Equal("logs has 3 entries to send, over 3", first[0].Reason)
				second := r.Conditions(context.Background())
				s.Equal(first[0].LastTransitionTime, second[0].LastTransitionTime)
			},
		},
		{
			name: "when the consumers do not read the condition stays as it was",
			run: func() {
				r := s.runner(settings(down()), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				s.publish(3)
				before := r.Conditions(context.Background())
				r.Stop()
				s.Require().NoError(s.nc.ConsumerDelete(context.Background(), stream, "sink-logs"))

				s.Equal(before, r.Conditions(context.Background()))
				s.Equal([]job.Condition(before), r.Conditions(context.Background()))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, tt.run)
	}
}

func (s *SinksPublicTestSuite) TestStop() {
	tests := []struct {
		name string
		run  func()
	}{
		{
			name: "when the runner did not start Stop returns",
			run: func() {
				s.runner(settings(), nil, nil, nil).Stop()
			},
		},
		{
			name: "when the runner stopped a later entry goes to no sink",
			run: func() {
				h := newHookServer(s.T(), ok)
				r := s.runner(settings(h.spec("siem")), nil, nil, nil)
				s.Require().NoError(r.Start(context.Background()))
				s.publish(1)
				s.Eventually(
					func() bool { return len(h.seqs()) == 1 },
					10*time.Second,
					20*time.Millisecond,
				)
				r.Stop()

				s.publish(1)
				time.Sleep(500 * time.Millisecond)
				s.Equal(counting(1), h.seqs())
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, tt.run)
	}
}

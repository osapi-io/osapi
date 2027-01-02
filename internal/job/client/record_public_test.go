// Copyright (c) 2027 John Dewey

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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoints/health"
	healthmocks "github.com/osapi-io/osapi/internal/controller/endpoints/health/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/record"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// testSequence is the sequence of the records that the tests seal, higher
// at each one.
var testSequence atomic.Uint64

// sealed is value as the record of machineID at key of bucket, signed with
// priv, as a writer writes it. A value that is a signed record already is
// the value as the test wrote it, and a nil priv is value with no
// signature.
func sealed(
	priv pki.PrivateKey,
	bucket string,
	key string,
	machineID string,
	value []byte,
) []byte {
	if _, err := record.Parse(value); err == nil || priv == nil {
		return value
	}

	return sealedAt(priv, bucket, key, machineID, value, testSequence.Add(1), time.Now())
}

// sealedAt is sealed with the sequence and the time of the record.
func sealedAt(
	priv pki.PrivateKey,
	bucket string,
	key string,
	machineID string,
	value []byte,
	sequence uint64,
	at time.Time,
) []byte {
	r := record.Record{
		Bucket:    bucket,
		Key:       key,
		MachineID: machineID,
		Sequence:  sequence,
		Time:      at.UTC(),
		Value:     value,
	}
	r.Signature = pki.Sign(priv, r.Signed())
	data, _ := json.Marshal(r)

	return data
}

type RecordPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	ctx  context.Context
}

func TestRecordPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RecordPublicTestSuite))
}

func (s *RecordPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.ctx = context.Background()
}

// manager is a key pair of the tests, as the agent and the controller keep
// it.
func (s *RecordPublicTestSuite) manager() *pki.Manager {
	m := pki.New(memfs.New(), "/keys", "agent")
	s.Require().NoError(m.LoadOrGenerate(s.ctx))

	return m
}

// nats is one NATS server in the test process, with the buckets of the
// registry, the facts and the state, and a client of it. Each agent of the
// tests uses the same user.
func (s *RecordPublicTestSuite) nats() *natsclient.Client {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	port := l.Addr().(*net.TCPAddr).Port
	s.Require().NoError(l.Close())
	ns, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: port, JetStream: true, StoreDir: s.T().TempDir(),
	})
	s.Require().NoError(err)
	ns.Start()
	s.T().Cleanup(ns.Shutdown)
	s.Require().True(ns.ReadyForConnections(5 * time.Second))
	nc := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", port)},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth}, Name: "test",
	})
	s.Require().NoError(nc.Connect(s.ctx))
	s.T().Cleanup(nc.Close)
	for _, b := range []string{"jobs", "registry", "facts", "state"} {
		s.Require().NoError(nc.KVCreateOrUpdate(s.ctx, jetstream.KeyValueConfig{
			Bucket: b, Storage: jetstream.MemoryStorage,
		}))
	}

	return nc
}

// jobClient is a job client on nc with the buckets of the tests, signed by
// signer as machineID: an agent, or the controller with store and no
// machine ID.
func (s *RecordPublicTestSuite) jobClient(
	nc client.NATSClient,
	signer client.PKISigner,
	machineID string,
	store client.AgentKeyStore,
) *client.Client {
	c, err := client.New(slog.New(slog.DiscardHandler), nc, &client.Options{
		Timeout: time.Second, JobsBucket: "jobs", RegistryBucket: "registry",
		FactsBucket: "facts", StateBucket: "state",
		RegistryTTL: 30 * time.Second, FactsTTL: 5 * time.Minute,
	})
	s.Require().NoError(err)
	c.SetPKISigner(signer)
	c.SetMachineID(machineID)
	if store != nil {
		c.SetAgentKeyStore(store)
	}

	return c
}

// TestIgnoredRecords is two agents, A and B, on one NATS user: B writes
// over the records of A with values that it signs, with a value that has no
// signature, with a value of its own machine, and with an older record of
// A. The controller takes none of them as A's, counts each one, and health
// shows A. At origin/main the reader took each of them as A's.
func (s *RecordPublicTestSuite) TestIgnoredRecords() {
	nc := s.nats()
	a, b, ctl := s.manager(), s.manager(), s.manager()
	ctl.SetControllerPublicKey(ctl.PublicKey())
	store := jobmocks.NewMockAgentKeyStore(s.ctrl)
	store.EXPECT().LookupAgentKey(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id string) (*client.AgentKey, error) {
			switch id {
			case "ma":
				return &client.AgentKey{
					MachineID: id,
					Hostname:  "web-a",
					PublicKey: a.PublicKey(),
				}, nil
			case "mb":
				return &client.AgentKey{
					MachineID: id,
					Hostname:  "web-b",
					PublicKey: b.PublicKey(),
				}, nil
			}

			return nil, client.ErrResponseKeyUnknown
		}).AnyTimes()
	store.EXPECT().RefuseHeldHostname(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil).AnyTimes()
	agentA := s.jobClient(nc, a, "ma", nil)
	// B claims the machine ID of A, and signs with its own key.
	claimsA := s.jobClient(nc, b, "ma", nil)
	agentB := s.jobClient(nc, b, "mb", nil)
	// pending is a machine that the controller did not admit.
	pending := s.jobClient(nc, b, "mx", nil)
	controller := s.jobClient(nc, ctl, "", store)
	reader := sdkmetric.NewManualReader()
	s.Require().NoError(controller.SetMeterProvider(
		sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))))

	// register writes the registration of A, as its heartbeat does.
	register := func(c *client.Client, hostname string) {
		data, err := json.Marshal(job.AgentRegistration{MachineID: "ma", Hostname: hostname})
		s.Require().NoError(err)
		s.Require().NoError(c.PutRecord(s.ctx, "registry", "agents.ma", data))
	}
	facts := func(c *client.Client, arch string) {
		data, err := json.Marshal(types.Facts{Architecture: arch})
		s.Require().NoError(err)
		s.Require().NoError(c.PutRecord(s.ctx, "facts", "facts.ma", data))
	}
	// agent is A as the controller lists it, or nil.
	agent := func() *job.AgentInfo {
		agents, err := controller.ListAgents(s.ctx)
		s.Require().NoError(err)
		for i := range agents {
			if agents[i].MachineID == "ma" {
				return &agents[i]
			}
		}

		return nil
	}
	register(agentA, "web-a")
	old, err := nc.KVGet(s.ctx, "registry", "agents.ma")
	s.Require().NoError(err)
	register(agentA, "web-a")
	facts(agentA, "x86_64")
	s.Require().NoError(agentA.WriteAgentSeen(s.ctx, "ma"))
	s.Require().NoError(agentA.WriteAgentTimelineEvent(
		s.ctx, "ma", "web-a", "started", "started", job.Actor{Kind: job.ActorAgent, Name: "ma"}))
	s.Require().NotNil(agent())
	s.Require().True(agent().Verified)
	s.Require().Equal("x86_64", agent().Architecture)
	seenA, err := controller.AgentsLastSeen(s.ctx)
	s.Require().NoError(err)
	s.Require().Contains(seenA, "ma")

	tests := []struct {
		name string
		// forge is what B writes over the records of A.
		forge func()
		// want is the count of the records of A that the controller
		// ignored, after the row, or nil for a row that counts none of A.
		want         *job.IgnoredRecord
		validateFunc func()
	}{
		{
			name: "a registration that B signs as A is not A's",
			forge: func() {
				register(claimsA, "web-a")
			},
			want: &job.IgnoredRecord{
				Kind:   "registration",
				Reason: "bad signature",
				Count:  1,
			},
			validateFunc: func() { s.Nil(agent()) },
		},
		{
			name: "a registration with no signature is not A's",
			forge: func() {
				_, err := nc.KVPut(s.ctx, "registry", "agents.ma",
					[]byte(`{"machine_id":"ma","hostname":"web-a","state":"Ready"}`))
				s.Require().NoError(err)
			},
			want: &job.IgnoredRecord{
				Kind:   "registration",
				Reason: "no signature",
				Count:  1,
			},
			validateFunc: func() { s.Nil(agent()) },
		},
		{
			name: "a registration of B at the key of A is not A's",
			forge: func() {
				data, err := json.Marshal(job.AgentRegistration{MachineID: "ma", Hostname: "web-a"})
				s.Require().NoError(err)
				s.Require().NoError(agentB.PutRecord(s.ctx, "registry", "agents.ma", data))
			},
			want:         &job.IgnoredRecord{Kind: "registration", Reason: "wrong place", Count: 1},
			validateFunc: func() { s.Nil(agent()) },
		},
		{
			name: "an older registration of A that B writes again is not taken",
			forge: func() {
				_, err := nc.KVPut(s.ctx, "registry", "agents.ma", old.Value())
				s.Require().NoError(err)
			},
			want:         &job.IgnoredRecord{Kind: "registration", Reason: "replay", Count: 1},
			validateFunc: func() { s.Nil(agent()) },
		},
		{
			name: "facts that B signs as A are not A's",
			forge: func() {
				facts(claimsA, "arm64")
			},
			want: &job.IgnoredRecord{Kind: "facts", Reason: "bad signature", Count: 1},
			validateFunc: func() {
				s.Require().NotNil(agent())
				s.Empty(agent().Architecture)
			},
		},
		{
			name: "a time last seen that B signs as A is not A's",
			forge: func() {
				s.Require().NoError(claimsA.WriteAgentSeen(s.ctx, "ma"))
			},
			want: &job.IgnoredRecord{Kind: "seen", Reason: "bad signature", Count: 1},
			validateFunc: func() {
				seen, err := controller.AgentsLastSeen(s.ctx)
				s.Require().NoError(err)
				s.NotContains(seen, "ma")
				_, err = controller.AgentLastSeen(s.ctx, "ma")
				s.ErrorIs(err, record.ErrBadSignature)
			},
		},
		{
			name: "a registration of a machine that is not admitted is not verified, and counts only in the metric",
			forge: func() {
				data, err := json.Marshal(job.AgentRegistration{MachineID: "mx", Hostname: "web-x"})
				s.Require().NoError(err)
				s.Require().NoError(pending.PutRecord(s.ctx, "registry", "agents.mx", data))
			},
			validateFunc: func() {
				agents, err := controller.ListAgents(s.ctx)
				s.Require().NoError(err)
				s.Len(agents, 2)
				for _, a := range agents {
					s.Equal(a.MachineID == "ma", a.Verified)
				}
				for _, r := range controller.IgnoredRecords() {
					s.NotEqual("mx", r.MachineID)
				}
			},
		},
		{
			name: "an event that B signs on the timeline of A is not A's",
			forge: func() {
				s.Require().NoError(claimsA.WriteAgentTimelineEvent(s.ctx, "ma", "web-a",
					"stopped", "stopped", job.Actor{Kind: job.ActorAgent, Name: "ma"}))
			},
			want: &job.IgnoredRecord{Kind: "timeline", Reason: "bad signature", Count: 1},
			validateFunc: func() {
				events, err := controller.GetAgentTimeline(s.ctx, "ma", "web-a")
				s.Require().NoError(err)
				s.Require().Len(events, 1)
				s.Equal("started", events[0].Event)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			// A writes its registration again, as at its next heartbeat.
			register(agentA, "web-a")
			s.Require().NotNil(agent())

			tc.forge()
			tc.validateFunc()
			// A second read of the same record does not count again.
			tc.validateFunc()
			if tc.want != nil {
				want := *tc.want
				want.MachineID, want.Hostname = "ma", "web-a"
				s.Contains(controller.IgnoredRecords(), want)
			}
		})
	}

	// The metric counts each record that the controller ignored, by kind
	// and reason, of A and of the machine that is not admitted.
	var rm metricdata.ResourceMetrics
	s.Require().NoError(reader.Collect(s.ctx, &rm))
	counts := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "records_ignored_total" {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				kind, _ := dp.Attributes.Value("kind")
				reason, _ := dp.Attributes.Value("reason")
				counts[kind.AsString()+"/"+reason.AsString()] = dp.Value
			}
		}
	}
	s.Equal(map[string]int64{
		"registration/bad signature": 1, "registration/no signature": 1,
		"registration/wrong place": 1, "registration/replay": 1,
		"registration/not admitted": 1, "facts/bad signature": 1,
		"seen/bad signature": 1, "timeline/bad signature": 1,
	}, counts)

	// Health shows A, with each kind and reason, and nothing of B.
	reporter := healthmocks.NewMockReporter(s.ctrl)
	reporter.EXPECT().Status(gomock.Any()).Return(health.StatusResponse{Status: "ok"})
	status, err := health.Status(authtoken.WithTargets(s.ctx, nil),
		health.Deps{Health: reporter, Records: controller}, health.StatusInput{})
	s.Require().NoError(err)
	s.Len(status.Attention, len(tests)-1)
	for _, line := range status.Attention {
		s.Equal("web-a", line.Hostname)
		s.Equal("agent", line.Kind)
	}
}

func (s *RecordPublicTestSuite) TestPutRecord() {
	own := s.manager()
	other := s.manager()
	// high is a sequence above the time now in unix nanoseconds.
	high := uint64(time.Now().Add(time.Hour).UnixNano())
	value := []byte(`{"hostname":"web-01"}`)

	tests := []struct {
		name string
		// machineID and signer are of the client; a nil signer is none.
		machineID string
		signer    client.PKISigner
		// registry is the value of agents.m1 before the write, or none.
		registry []byte
		getErr   error
		putErr   error
		marshal  func(any) ([]byte, error)
		// noFacts is a client with no facts bucket.
		noFacts bool
		writes  int
		// validateFunc gets the error and each record that the client
		// wrote.
		validateFunc func(err error, written []*record.Record)
	}{
		{
			name:      "the record of the machine, with a sequence above its own highest record",
			machineID: "m1",
			signer:    own,
			registry: sealedAt(
				own.PrivateKey(),
				"registry",
				"agents.m1",
				"m1",
				value,
				high,
				time.Now(),
			),
			writes: 2,
			validateFunc: func(err error, written []*record.Record) {
				s.Require().NoError(err)
				s.Require().Len(written, 2)
				s.Equal("m1", written[0].MachineID)
				s.Equal(high+1, written[0].Sequence)
				s.Equal(high+2, written[1].Sequence)
				s.NoError(written[0].Verify([]pki.PublicKey{own.PublicKey()}))
				s.JSONEq(string(value), string(written[0].Value))
			},
		},
		{
			name:      "a record of the machine that its own key did not sign does not move the sequence",
			machineID: "m1",
			signer:    own,
			registry: sealedAt(
				other.PrivateKey(),
				"registry",
				"agents.m1",
				"m1",
				value,
				high,
				time.Now(),
			),
			writes: 1,
			validateFunc: func(err error, written []*record.Record) {
				s.Require().NoError(err)
				s.Less(written[0].Sequence, high)
				s.Greater(written[0].Sequence, uint64(time.Now().Add(-time.Minute).UnixNano()))
			},
		},
		{
			name:      "a bucket that the client does not have is not in the floor",
			machineID: "m1",
			signer:    own,
			registry: sealedAt(
				own.PrivateKey(),
				"registry",
				"agents.m1",
				"m1",
				value,
				high,
				time.Now(),
			),
			noFacts: true,
			writes:  1,
			validateFunc: func(err error, written []*record.Record) {
				s.Require().NoError(err)
				s.Equal(high+1, written[0].Sequence)
			},
		},
		{
			name:      "when the floor does not read, no record is written",
			machineID: "m1",
			signer:    own,
			getErr:    errors.New("kv down"),
			writes:    1,
			validateFunc: func(err error, written []*record.Record) {
				s.EqualError(err, "read the sequence of seen.m1: kv down")
				s.Empty(written)
			},
		},
		{
			name:   "with no machine ID, it is an error",
			signer: own,
			writes: 1,
			validateFunc: func(err error, _ []*record.Record) {
				s.EqualError(err, "the job client has no machine ID")
			},
		},
		{
			name:      "with no signer, it is ErrNoSigner",
			machineID: "m1",
			writes:    1,
			validateFunc: func(err error, _ []*record.Record) {
				s.ErrorIs(err, client.ErrNoSigner)
			},
		},
		{
			name:      "when the record does not marshal, it is the error",
			machineID: "m1",
			signer:    own,
			marshal:   func(any) ([]byte, error) { return nil, errors.New("no json") },
			writes:    1,
			validateFunc: func(err error, written []*record.Record) {
				s.EqualError(err, "marshal the record agents.m1: no json")
				s.Empty(written)
			},
		},
		{
			name:      "when the write fails, it is the error",
			machineID: "m1",
			signer:    own,
			putErr:    errors.New("kv down"),
			writes:    1,
			validateFunc: func(err error, _ []*record.Record) {
				s.EqualError(err, "kv down")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			nc := jobmocks.NewMockNATSClient(s.ctrl)
			nc.EXPECT().KVGet(gomock.Any(), "state", "seen.m1").
				DoAndReturn(func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
					if tc.getErr != nil {
						return nil, tc.getErr
					}

					return nil, jetstream.ErrKeyNotFound
				}).AnyTimes()
			nc.EXPECT().KVGet(gomock.Any(), "registry", "agents.m1").
				DoAndReturn(func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
					if tc.registry == nil {
						return nil, jetstream.ErrKeyNotFound
					}
					e := jobmocks.NewMockKeyValueEntry(s.ctrl)
					e.EXPECT().Value().Return(tc.registry)

					return e, nil
				}).AnyTimes()
			nc.EXPECT().KVGet(gomock.Any(), "facts", "facts.m1").
				Return(nil, jetstream.ErrKeyNotFound).AnyTimes()
			var written []*record.Record
			nc.EXPECT().KVPut(gomock.Any(), "registry", "agents.m1", gomock.Any()).
				DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
					if tc.putErr != nil {
						return 0, tc.putErr
					}
					r, err := record.Open(data, "registry", "agents.m1", "m1")
					s.Require().NoError(err)
					written = append(written, r)

					return 1, nil
				}).AnyTimes()
			facts := "facts"
			if tc.noFacts {
				facts = ""
			}
			c, err := client.New(slog.New(slog.DiscardHandler), nc, &client.Options{
				JobsBucket: "jobs", RegistryBucket: "registry", FactsBucket: facts,
				StateBucket: "state",
			})
			s.Require().NoError(err)
			if tc.signer != nil {
				c.SetPKISigner(tc.signer)
			}
			c.SetMachineID(tc.machineID)
			if tc.marshal != nil {
				c.JSONMarshalFn = tc.marshal
			}

			for range tc.writes {
				if err = c.PutRecord(s.ctx, "registry", "agents.m1", value); err != nil {
					break
				}
			}

			tc.validateFunc(err, written)
		})
	}
}

func (s *RecordPublicTestSuite) TestOwnRecord() {
	own := s.manager()
	other := s.manager()
	value := []byte(`{"hostname":"web-01"}`)

	tests := []struct {
		name         string
		bucket       string
		key          string
		data         []byte
		getErr       error
		validateFunc func([]byte, error)
	}{
		{
			name:   "the record of its machine that its own key signed",
			bucket: "registry",
			key:    "agents.m1",
			data:   sealed(own.PrivateKey(), "registry", "agents.m1", "m1", value),
			validateFunc: func(got []byte, err error) {
				s.Require().NoError(err)
				s.JSONEq(string(value), string(got))
			},
		},
		{
			name:   "a record that its own key did not sign is ignored",
			bucket: "facts",
			key:    "facts.m1",
			data:   sealed(other.PrivateKey(), "facts", "facts.m1", "m1", value),
			validateFunc: func(_ []byte, err error) {
				s.ErrorIs(err, client.ErrRecordIgnored)
				s.ErrorIs(err, record.ErrBadSignature)
			},
		},
		{
			name:   "a record of a different machine cannot be checked",
			bucket: "registry",
			key:    "agents.m2",
			data:   sealed(own.PrivateKey(), "registry", "agents.m2", "m2", value),
			validateFunc: func(_ []byte, err error) {
				s.ErrorIs(err, record.ErrKeyStoreUnavailable)
			},
		},
		{
			name:   "a key that is gone is the error",
			bucket: "registry",
			key:    "agents.m1",
			getErr: jetstream.ErrKeyNotFound,
			validateFunc: func(_ []byte, err error) {
				s.ErrorIs(err, jetstream.ErrKeyNotFound)
			},
		},
		{
			name:   "a key that is not a record of a machine is the error",
			bucket: "state",
			key:    "drain.m1",
			data:   value,
			validateFunc: func(_ []byte, err error) {
				s.EqualError(err, "drain.m1 of state is not a record of a machine")
			},
		},
		{
			name:   "an event key with too few parts is not a record of a machine",
			bucket: "state",
			key:    "timeline.m1",
			data:   value,
			validateFunc: func(_ []byte, err error) {
				s.EqualError(err, "timeline.m1 of state is not a record of a machine")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			nc := jobmocks.NewMockNATSClient(s.ctrl)
			var entry jetstream.KeyValueEntry
			if tc.data != nil {
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return(tc.data)
				entry = e
			}
			nc.EXPECT().KVGet(gomock.Any(), tc.bucket, tc.key).Return(entry, tc.getErr)
			c, err := client.New(slog.New(slog.DiscardHandler), nc, &client.Options{
				JobsBucket: "jobs", RegistryBucket: "registry", FactsBucket: "facts",
				StateBucket: "state",
			})
			s.Require().NoError(err)
			c.SetPKISigner(own)
			c.SetMachineID("m1")

			tc.validateFunc(c.OwnRecord(s.ctx, tc.bucket, tc.key))
		})
	}
}

func (s *RecordPublicTestSuite) TestAgentRegistration() {
	admitted, other, ctl := s.manager(), s.manager(), s.manager()
	ctl.SetControllerPublicKey(ctl.PublicKey())
	value := []byte(`{"machine_id":"m1","hostname":"web-01"}`)
	const key = "agents.m1"
	// at is a registration signed with priv at sequence and time.
	at := func(priv pki.PrivateKey, sequence uint64, t time.Time) []byte {
		return sealedAt(priv, "registry", key, "m1", value, sequence, t)
	}
	now := time.Now()

	tests := []struct {
		name string
		// reads are the values of the key that the client reads, in order:
		// the last one is the one that validateFunc gets.
		reads    [][]byte
		registry string
		getErr   error
		storeErr error
		// noStore is a client with no key store.
		noStore      bool
		validateFunc func(reg *job.AgentRegistration, signed bool, err error, c *client.Client)
	}{
		{
			name:  "a registration that the admitted key signed",
			reads: [][]byte{at(admitted.PrivateKey(), 5, now)},
			validateFunc: func(reg *job.AgentRegistration, signed bool, err error, c *client.Client) {
				s.Require().NoError(err)
				s.True(signed)
				s.Equal("web-01", reg.Hostname)
				s.Empty(c.IgnoredRecords())
			},
		},
		{
			name:  "a second read of the same registration is not a replay",
			reads: [][]byte{at(admitted.PrivateKey(), 5, now), at(admitted.PrivateKey(), 5, now)},
			validateFunc: func(_ *job.AgentRegistration, signed bool, err error, _ *client.Client) {
				s.Require().NoError(err)
				s.True(signed)
			},
		},
		{
			name: "a registration with a lower sequence than the last one is a replay",
			reads: [][]byte{
				at(admitted.PrivateKey(), 6, now), at(admitted.PrivateKey(), 5, now),
			},
			validateFunc: func(_ *job.AgentRegistration, _ bool, err error, c *client.Client) {
				s.ErrorIs(err, client.ErrRecordIgnored)
				s.ErrorIs(err, record.ErrReplay)
				s.Equal([]job.IgnoredRecord{{
					MachineID: "m1", Hostname: "web-01", Kind: "registration",
					Reason: "replay", Count: 1,
				}}, c.IgnoredRecords())
			},
		},
		{
			name:  "a registration older than the TTL of the registry and the skew is too old",
			reads: [][]byte{at(admitted.PrivateKey(), 5, now.Add(-time.Hour))},
			validateFunc: func(_ *job.AgentRegistration, _ bool, err error, _ *client.Client) {
				s.ErrorIs(err, record.ErrTooOld)
			},
		},
		{
			name:  "a registration that a controller key signed is not the agent's",
			reads: [][]byte{at(ctl.PrivateKey(), 5, now)},
			validateFunc: func(_ *job.AgentRegistration, _ bool, err error, _ *client.Client) {
				s.ErrorIs(err, record.ErrBadSignature)
			},
		},
		{
			name: "each different record that the client ignores counts one time",
			reads: [][]byte{
				at(other.PrivateKey(), 5, now), at(other.PrivateKey(), 5, now),
				at(other.PrivateKey(), 6, now),
			},
			validateFunc: func(_ *job.AgentRegistration, _ bool, err error, c *client.Client) {
				s.ErrorIs(err, record.ErrBadSignature)
				s.Equal(2, c.IgnoredRecords()[0].Count)
			},
		},
		{
			name: "a record that the client takes clears the last one that it ignored",
			reads: [][]byte{
				at(other.PrivateKey(), 5, now), at(admitted.PrivateKey(), 6, now),
				at(other.PrivateKey(), 5, now),
			},
			validateFunc: func(_ *job.AgentRegistration, _ bool, _ error, c *client.Client) {
				s.Equal(2, c.IgnoredRecords()[0].Count)
			},
		},
		{
			name:     "a registration of a machine that is not admitted is not signed, and has no count of its own",
			reads:    [][]byte{at(other.PrivateKey(), 5, now)},
			storeErr: client.ErrResponseKeyUnknown,
			validateFunc: func(reg *job.AgentRegistration, signed bool, err error, c *client.Client) {
				s.Require().NoError(err)
				s.False(signed)
				s.Equal("web-01", reg.Hostname)
				s.Empty(c.IgnoredRecords())
			},
		},
		{
			name:     "when the key store cannot be read, the registration is not signed",
			reads:    [][]byte{at(admitted.PrivateKey(), 5, now)},
			storeErr: client.ErrResponseStoreUnavailable,
			validateFunc: func(_ *job.AgentRegistration, signed bool, err error, _ *client.Client) {
				s.Require().NoError(err)
				s.False(signed)
			},
		},
		{
			name:    "with no key store, the registration of a different machine is not signed",
			reads:   [][]byte{at(admitted.PrivateKey(), 5, now)},
			noStore: true,
			validateFunc: func(_ *job.AgentRegistration, signed bool, err error, _ *client.Client) {
				s.Require().NoError(err)
				s.False(signed)
			},
		},
		{
			name:  "a value that is not a record is ignored",
			reads: [][]byte{value},
			validateFunc: func(_ *job.AgentRegistration, _ bool, err error, _ *client.Client) {
				s.ErrorIs(err, record.ErrNoSignature)
			},
		},
		{
			name: "a signed value that is not a registration is the error",
			reads: [][]byte{
				sealedAt(admitted.PrivateKey(), "registry", key, "m1", []byte("{"), 5, now),
			},
			validateFunc: func(_ *job.AgentRegistration, _ bool, err error, _ *client.Client) {
				s.ErrorContains(err, "decode the registration agents.m1")
				s.NotErrorIs(err, client.ErrRecordIgnored)
			},
		},
		{
			name:   "when the registry cannot be read, it is the error",
			reads:  [][]byte{nil},
			getErr: errors.New("kv down"),
			validateFunc: func(_ *job.AgentRegistration, _ bool, err error, _ *client.Client) {
				s.EqualError(err, "kv down")
			},
		},
		{
			name:     "with no registry, it is an error",
			reads:    [][]byte{nil},
			registry: "-",
			validateFunc: func(_ *job.AgentRegistration, _ bool, err error, _ *client.Client) {
				s.EqualError(err, "agent registry not configured")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			nc := jobmocks.NewMockNATSClient(s.ctrl)
			for _, data := range tc.reads {
				if tc.registry == "-" {
					break
				}
				var entry jetstream.KeyValueEntry
				if data != nil {
					e := jobmocks.NewMockKeyValueEntry(s.ctrl)
					e.EXPECT().Value().Return(data)
					entry = e
				}
				nc.EXPECT().KVGet(gomock.Any(), "registry", key).Return(entry, tc.getErr)
			}
			registry := "registry"
			if tc.registry == "-" {
				registry = ""
			}
			c, err := client.New(slog.New(slog.DiscardHandler), nc, &client.Options{
				JobsBucket: "jobs", RegistryBucket: registry, RegistryTTL: 30 * time.Second,
			})
			s.Require().NoError(err)
			c.SetPKISigner(ctl)
			if !tc.noStore {
				store := jobmocks.NewMockAgentKeyStore(s.ctrl)
				store.EXPECT().LookupAgentKey(gomock.Any(), "m1").
					DoAndReturn(func(context.Context, string) (*client.AgentKey, error) {
						if tc.storeErr != nil {
							return nil, tc.storeErr
						}

						return &client.AgentKey{
							MachineID: "m1", Hostname: "web-01", PublicKey: admitted.PublicKey(),
						}, nil
					}).AnyTimes()
				c.SetAgentKeyStore(store)
			}
			recorder := tracetest.NewSpanRecorder()
			ctx, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)).
				Tracer("test").Start(s.ctx, "read")

			var reg *job.AgentRegistration
			var signed bool
			for range tc.reads {
				reg, signed, err = c.AgentRegistration(ctx, key)
			}
			span.End()

			tc.validateFunc(reg, signed, err, c)
			// The span of the read has the result and the reason, and never
			// the value, the signature or a key.
			for _, kv := range recorder.Ended()[0].Attributes() {
				s.Contains([]string{"osapi.record.verified", "osapi.record.reason"}, string(kv.Key))
			}
		})
	}
}

func (s *RecordPublicTestSuite) TestSweepRecords() {
	signed := sealed(testAgentPriv, "state", "seen.m1", "m1", []byte("2027-01-01T00:00:00Z"))

	tests := []struct {
		name string
		// state is the value of each key of the state bucket under
		// timeline. and seen., with nil for one that is gone.
		state    map[string][]byte
		keys     []string
		noState  bool
		listErr  error
		getErr   error
		delErr   error
		noAudit  bool
		auditErr error
		// validateFunc gets the error, the keys that the sweep deleted, the
		// audit entries and the span.
		validateFunc func(err error, deleted []string, entries []audit.Entry, span sdktrace.ReadOnlySpan)
	}{
		{
			name: "a record with no signature is deleted, a signed record stays, and the sweep is audited",
			state: map[string][]byte{
				"seen.m1":                  signed,
				"seen.old":                 []byte("2026-12-01T00:00:00Z"),
				"timeline.old.started.1":   []byte(`{"event":"started"}`),
				"timeline.gone.started.2":  nil,
				"timeline.ABC-1.stopped.3": []byte(`{"event":"stopped"}`),
				"timeline.m1.hostname_changed.4": sealed(
					testAgentPriv,
					"state",
					"timeline.m1.hostname_changed.4",
					"m1",
					[]byte(`{}`),
				),
			},
			keys: []string{
				"seen.m1", "seen.old", "timeline.old.started.1", "timeline.gone.started.2",
				"timeline.ABC-1.stopped.3", "timeline.m1.hostname_changed.4",
			},
			validateFunc: func(err error, deleted []string, entries []audit.Entry, span sdktrace.ReadOnlySpan) {
				s.Require().NoError(err)
				s.Equal(
					[]string{"seen.old", "timeline.old.started.1", "timeline.ABC-1.stopped.3"},
					deleted,
				)
				s.Require().Len(entries, 1)
				s.Equal(audit.ActorSystem, entries[0].Actor)
				s.Equal("controller", entries[0].User)
				s.Equal("record.sweep", entries[0].Action)
				s.Equal("deleted 3 records with no signature", entries[0].RequestSummary)
				s.Equal("record.sweep", span.Name())
				s.Equal([]string{"osapi.record.deleted=3"}, attrMap(span))
			},
		},
		{
			name:  "a second sweep deletes nothing, and writes no entry",
			state: map[string][]byte{"seen.m1": signed},
			keys:  []string{"seen.m1"},
			validateFunc: func(err error, deleted []string, entries []audit.Entry, _ sdktrace.ReadOnlySpan) {
				s.Require().NoError(err)
				s.Empty(deleted)
				s.Empty(entries)
			},
		},
		{
			name:    "a bucket with no record of an agent has nothing to delete",
			listErr: jetstream.ErrNoKeysFound,
			validateFunc: func(err error, deleted []string, _ []audit.Entry, _ sdktrace.ReadOnlySpan) {
				s.Require().NoError(err)
				s.Empty(deleted)
			},
		},
		{
			name:    "with no state bucket, there is nothing to sweep",
			noState: true,
			validateFunc: func(err error, _ []string, _ []audit.Entry, _ sdktrace.ReadOnlySpan) {
				s.NoError(err)
			},
		},
		{
			name:    "when the keys cannot be listed, it is the error",
			listErr: errors.New("kv down"),
			validateFunc: func(err error, _ []string, _ []audit.Entry, span sdktrace.ReadOnlySpan) {
				s.EqualError(err, "list the records of the agents: kv down")
				s.Equal("Error", span.Status().Code.String())
			},
		},
		{
			name:   "when a record cannot be read, it is the error",
			state:  map[string][]byte{"seen.old": []byte("x")},
			keys:   []string{"seen.old"},
			getErr: errors.New("kv down"),
			validateFunc: func(err error, _ []string, _ []audit.Entry, _ sdktrace.ReadOnlySpan) {
				s.EqualError(err, "read the record seen.old: kv down")
			},
		},
		{
			name: "when a delete fails after a delete, the entry has the count and the error",
			state: map[string][]byte{
				"seen.a": []byte("x"), "seen.b": []byte("y"),
			},
			keys:   []string{"seen.a", "seen.b"},
			delErr: errors.New("kv down"),
			validateFunc: func(err error, deleted []string, entries []audit.Entry, _ sdktrace.ReadOnlySpan) {
				s.EqualError(err, "delete the record seen.b: kv down")
				s.Equal([]string{"seen.a"}, deleted)
				s.Require().Len(entries, 1)
				s.Equal(500, entries[0].ResponseCode)
				s.Equal(
					"deleted 1 records with no signature, then stopped: delete the record seen.b: kv down",
					entries[0].RequestSummary,
				)
			},
		},
		{
			name:     "when the audit log fails, the sweep stands",
			state:    map[string][]byte{"seen.a": []byte("x")},
			keys:     []string{"seen.a"},
			auditErr: errors.New("stream down"),
			validateFunc: func(err error, deleted []string, _ []audit.Entry, _ sdktrace.ReadOnlySpan) {
				s.NoError(err)
				s.Equal([]string{"seen.a"}, deleted)
			},
		},
		{
			name:    "with no audit log, the sweep writes no entry",
			state:   map[string][]byte{"seen.a": []byte("x")},
			keys:    []string{"seen.a"},
			noAudit: true,
			validateFunc: func(err error, deleted []string, entries []audit.Entry, _ sdktrace.ReadOnlySpan) {
				s.NoError(err)
				s.Equal([]string{"seen.a"}, deleted)
				s.Empty(entries)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			nc := jobmocks.NewMockNATSClient(s.ctrl)
			nc.EXPECT().KVKeys(gomock.Any(), "state", "timeline.>", "seen.>").
				Return(tc.keys, tc.listErr).AnyTimes()
			for key, value := range tc.state {
				if value == nil {
					nc.EXPECT().
						KVGet(gomock.Any(), "state", key).
						Return(nil, jetstream.ErrKeyNotFound)

					continue
				}
				e := jobmocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return(value).AnyTimes()
				nc.EXPECT().KVGet(gomock.Any(), "state", key).Return(e, tc.getErr)
			}
			var deleted []string
			nc.EXPECT().KVDelete(gomock.Any(), "state", gomock.Any()).
				DoAndReturn(func(_ context.Context, _, key string) error {
					if tc.delErr != nil && len(deleted) > 0 {
						return tc.delErr
					}
					deleted = append(deleted, key)

					return nil
				}).AnyTimes()
			state := "state"
			if tc.noState {
				state = ""
			}
			var logs bytes.Buffer
			c, err := client.New(slog.New(slog.NewTextHandler(&logs, nil)), nc, &client.Options{
				JobsBucket: "jobs", StateBucket: state,
			})
			s.Require().NoError(err)
			var entries []audit.Entry
			if !tc.noAudit {
				c.SetAudit(auditLog(s.ctrl, &entries, tc.auditErr))
			}

			c.SweepRecords(s.ctx)

			s.Require().Len(recorder.Ended(), 1)
			span := recorder.Ended()[0]
			err = nil
			if span.Status().Description != "" {
				err = errors.New(span.Status().Description)
				s.Contains(logs.String(), "the records with no signature stay")
			}
			tc.validateFunc(err, deleted, entries, span)
		})
	}
}

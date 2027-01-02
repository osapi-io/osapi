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
package admission_test

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/controller/admission"
	admissionMocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
	"github.com/osapi-io/osapi/internal/pki"
)

// renew sends data to ServeRenew with mint, and returns the reply.
func (s *StorePublicTestSuite) renew(
	data []byte,
	mint admission.Mint,
) pki.JoinReply {
	var (
		handler natsclient.MsgHandler
		got     []byte
	)
	ready := make(chan struct{})
	s.nc.EXPECT().Respond(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ *nats.Msg, d []byte) error {
			// The reply continues the trace of the message.
			s.Equal(messageSpan.TraceID(), trace.SpanContextFromContext(ctx).TraceID())
			got = d

			return errors.New("no reply subject")
		})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- s.watcher.ServeRenew(ctx, func(_ context.Context, subject string, queue string, h natsclient.MsgHandler) (*nats.Subscription, error) {
			s.Equal("osapi.join.renew", subject)
			s.Equal("osapi-controllers", queue)
			handler = h
			close(ready)

			return &nats.Subscription{}, nil
		}, mint)
	}()
	<-ready
	handler(
		trace.ContextWithSpanContext(ctx, messageSpan),
		&nats.Msg{Reply: "_INBOX_agent_UA1.r1", Data: data},
	)
	cancel()
	s.Require().NoError(<-done)
	var reply pki.JoinReply
	s.Require().NoError(json.Unmarshal(got, &reply))

	return reply
}

// renewDuring runs remove, a removal of m-1, and returns its error. It renews
// the NATS user of m-1 while the removal cuts that user, and again after the
// removal. Neither renewal gets a JWT, which would be later than the cut.
// cutErr is the error of the cut.
func (s *StorePublicTestSuite) renewDuring(
	cutErr error,
	remove func() error,
) error {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	s.put(admission.AcceptedKVPrefix+"m-1", admission.AcceptedAgent{
		MachineID: "m-1", Hostname: "web-01", PublicKey: pub, Fingerprint: s.fp,
		AcceptedAt: s.at, NATSUserKey: testUserKey1,
	})
	r := pki.RenewRequest{MachineID: "m-1", NATSUserKey: testUserKey1, At: s.at.Unix()}
	r.Sign(priv)
	data, err := json.Marshal(r)
	s.Require().NoError(err)
	refused := func() {
		reply := s.renew(data, func(_ context.Context, userKey, _ string) (string, error) {
			return "jwt-for-" + userKey, nil
		})
		s.Equal("the machine is not admitted", reply.Error)
		s.Empty(reply.NATS.JWT)
	}
	revoker := admissionMocks.NewMockRevoker(s.ctrl)
	revoker.EXPECT().
		Revoke(gomock.Any(), testUserKey1).
		DoAndReturn(func(context.Context, string) error {
			refused()

			return cutErr
		})
	s.watcher.SetRevoker(revoker)

	err = remove()
	refused()

	return err
}

func (s *StorePublicTestSuite) TestRenew() {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	admission.SetNowFn(func() time.Time { return now })
	defer admission.ResetNowFn()
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	s.put(admission.AcceptedKVPrefix+"m-1", admission.AcceptedAgent{
		MachineID: "m-1", Hostname: "web-01", PublicKey: pub, Fingerprint: s.fp, AcceptedAt: now,
		NATSUserKey: testUserKey1,
	})
	s.put(admission.AcceptedKVPrefix+"m-2", admission.AcceptedAgent{
		MachineID: "m-2", Hostname: "web-02", PublicKey: pub, Fingerprint: s.fp, AcceptedAt: now,
		NATSUserKey: testUserKey1,
	})
	s.put(admission.RevokedKVPrefix()+"m-2", admission.Record{MachineID: "m-2"})
	// Another controller deleted m-3, and the cache still has its record.
	s.put(admission.AcceptedKVPrefix+"m-3", admission.AcceptedAgent{
		MachineID: "m-3", Hostname: "web-03", PublicKey: pub, Fingerprint: s.fp, AcceptedAt: now,
		NATSUserKey: testUserKey1,
	})
	_, err = s.watcher.LookupAgentKey(context.Background(), "m-3")
	s.Require().NoError(err)
	delete(s.kv.data, admission.AcceptedKVPrefix+"m-3")
	s.put(admission.AcceptedKVPrefix+"m-4", admission.AcceptedAgent{
		MachineID: "m-4", Hostname: "web-04", PublicKey: pub, Fingerprint: s.fp, AcceptedAt: now,
		NATSUserKey: testUserKey1,
	})
	// m-5 joined with another NATS user key, and m-6 with none.
	s.put(admission.AcceptedKVPrefix+"m-5", admission.AcceptedAgent{
		MachineID: "m-5", Hostname: "web-05", PublicKey: pub, Fingerprint: s.fp, AcceptedAt: now,
		NATSUserKey: testUserKey3,
	})
	s.put(admission.AcceptedKVPrefix+"m-6", admission.AcceptedAgent{
		MachineID: "m-6", Hostname: "web-06", PublicKey: pub, Fingerprint: s.fp, AcceptedAt: now,
	})
	request := func(machineID string, at time.Time, key pki.PrivateKey) []byte {
		r := pki.RenewRequest{MachineID: machineID, NATSUserKey: testUserKey1, At: at.Unix()}
		r.Sign(key)
		data, err := json.Marshal(r)
		s.Require().NoError(err)

		return data
	}
	mint := func(_ context.Context, userKey string, machineID string) (string, error) {
		return "jwt-for-" + userKey + "-" + machineID, nil
	}
	_, other, err := pki.GenerateKey()
	s.Require().NoError(err)

	tests := []struct {
		name    string
		data    []byte
		mint    admission.Mint
		failGet string
		wantJWT string
		wantErr string
	}{
		{
			name:    "an admitted machine gets a new JWT",
			data:    request("m-1", now, priv),
			mint:    mint,
			wantJWT: "jwt-for-" + testUserKey1 + "-m-1",
		},
		{
			name:    "a request that is not JSON",
			data:    []byte("{"),
			mint:    mint,
			wantErr: "the renewal is not JSON",
		},
		{
			name:    "a request from long ago",
			data:    request("m-1", now.Add(-time.Hour), priv),
			mint:    mint,
			wantErr: "the time of the renewal is not now",
		},
		{
			name:    "a request from the future",
			data:    request("m-1", now.Add(time.Hour), priv),
			mint:    mint,
			wantErr: "the time of the renewal is not now",
		},
		{
			name:    "a machine that is not admitted",
			data:    request("m-x", now, priv),
			mint:    mint,
			wantErr: "the machine is not admitted",
		},
		{
			name:    "an admitted machine with a revoked record",
			data:    request("m-2", now, priv),
			mint:    mint,
			wantErr: "the machine is not admitted",
		},
		{
			name:    "a machine that another controller deleted",
			data:    request("m-3", now, priv),
			mint:    mint,
			wantErr: "the machine is not admitted",
		},
		{
			name:    "a revoked record that cannot be read",
			data:    request("m-1", now, priv),
			mint:    mint,
			failGet: admission.RevokedKVPrefix(),
			wantErr: "the controller could not renew: read the revoked record of m-1: kv: down",
		},
		{
			name:    "an admitted record that cannot be read",
			data:    request("m-1", now, priv),
			mint:    mint,
			failGet: admission.AcceptedKVPrefix,
			wantErr: "the controller could not renew: ",
		},
		{
			name:    "a request that another key signed",
			data:    request("m-1", now, other),
			mint:    mint,
			wantErr: "not signed by the admitted key",
		},
		{
			name: "a request with no NATS user key",
			data: func() []byte {
				r := pki.RenewRequest{MachineID: "m-1", At: now.Unix()}
				r.Sign(priv)
				data, err := json.Marshal(r)
				s.Require().NoError(err)

				return data
			}(),
			mint:    mint,
			wantErr: "the request has no NATS user key",
		},
		{
			name:    "a JWT that cannot be minted",
			data:    request("m-1", now, priv),
			mint:    func(context.Context, string, string) (string, error) { return "", errors.New("no key") },
			wantErr: "the controller could not renew: no key",
		},
		{
			name: "a machine that is revoked before the mint",
			data: request("m-4", now, priv),
			mint: func(_ context.Context, userKey string, machineID string) (string, error) {
				s.Require().NoError(s.watcher.Revoke(context.Background(), machineID))

				return mint(context.Background(), userKey, machineID)
			},
			wantErr: "the machine is not admitted",
		},
		{
			name: "an admitted record that cannot be read after the mint",
			data: request("m-1", now, priv),
			mint: func(_ context.Context, userKey string, machineID string) (string, error) {
				s.kv.failGet = admission.AcceptedKVPrefix

				return mint(context.Background(), userKey, machineID)
			},
			wantErr: "the controller could not renew: ",
		},
		{
			name:    "a machine that joined with another NATS user key",
			data:    request("m-5", now, priv),
			mint:    mint,
			wantErr: "the NATS user key is not the one that the machine joined with; join again",
		},
		{
			name:    "a machine that joined with no NATS user key",
			data:    request("m-6", now, priv),
			mint:    mint,
			wantErr: "the NATS user key is not the one that the machine joined with; join again",
		},
	}
	log := &joinLog{}
	s.watcher.SetAudit(log.writer(gomock.NewController(s.T())))
	defer s.watcher.SetAudit(nil)
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	// The message span is not sampled, so the provider samples each span.
	otel.SetTracerProvider(sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSpanProcessor(recorder),
	))
	defer otel.SetTracerProvider(previous)
	for _, tt := range tests {
		s.kv.failGet = tt.failGet
		reply := s.renew(tt.data, tt.mint)
		s.kv.failGet = ""
		s.Equal(tt.wantJWT, reply.NATS.JWT, tt.name)
		s.Contains(reply.Error, tt.wantErr, tt.name)
	}

	// The reply of each renewal fails, as renew makes Respond fail, and the
	// span of each renewal has the error of the reply.
	var renewals []sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() == "join.renew" {
			renewals = append(renewals, span)
		}
	}
	s.Len(renewals, len(tests))
	for _, span := range renewals {
		s.Equal(codes.Error, span.Status().Code)
		s.Equal("no reply subject", span.Status().Description)
	}

	// Each renewal that names a machine is audited, as the machine, with its
	// outcome: a refusal too. A request that is not JSON names none.
	codes := make([]int, 0, len(log.entries))
	for _, e := range log.entries {
		s.Equal(audit.ActorAgent, e.Actor)
		s.Equal("agent.nats.renew", e.Action)
		codes = append(codes, e.ResponseCode)
	}
	s.Equal(
		[]int{200, 400, 400, 403, 403, 403, 500, 500, 403, 400, 500, 403, 500, 403, 403},
		codes,
	)
	s.Equal("m-1", log.entries[0].Target)
	// The renewal continues the trace of its message.
	s.Equal(messageSpan.TraceID().String(), log.entries[0].TraceID)
	s.Equal("renewed its NATS user", log.entries[0].RequestSummary)

	// A request whose reply subject is not an inbox gets no answer and no
	// audit entry: the mock of the connection fails on a Respond.
	log.entries = nil
	var handler natsclient.MsgHandler
	ctx, cancel := context.WithCancel(context.Background())
	s.Require().NoError(s.watcher.ServeRenew(
		ctx,
		func(_ context.Context, _ string, _ string, h natsclient.MsgHandler) (*nats.Subscription, error) {
			handler = h

			return &nats.Subscription{}, nil
		},
		mint,
	))
	handler(ctx, &nats.Msg{Reply: "outside.subject.a", Data: request("m-1", now, priv)})
	cancel()
	s.Empty(log.entries)

	err = s.watcher.ServeRenew(
		context.Background(),
		func(context.Context, string, string, natsclient.MsgHandler) (*nats.Subscription, error) {
			return nil, errors.New("no permission")
		},
		mint,
	)
	s.ErrorContains(err, "subscribe to renewals: no permission")
}

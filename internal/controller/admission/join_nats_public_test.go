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
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"errors"

	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditMocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/jointoken"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret/seal"
)

// joinLog keeps the audit entries of the joins.
type joinLog struct {
	entries []audit.Entry
	err     error
}

// writer is a generated audit Writer whose Write keeps each entry in l, and
// returns l.err.
func (l *joinLog) writer(
	ctrl *gomock.Controller,
) *auditMocks.MockWriter {
	m := auditMocks.NewMockWriter(ctrl)
	m.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, e audit.Entry) error {
			l.entries = append(l.entries, e)

			return l.err
		},
	).AnyTimes()

	return m
}

// messageSpan is the span of a message that a handler of a listener gets:
// the receive span that nats-client starts.
var messageSpan = trace.NewSpanContext(trace.SpanContextConfig{
	TraceID: trace.TraceID{2},
	SpanID:  trace.SpanID{2},
})

// serveJoin is serveJoinAs with one static agent user.
func (s *StorePublicTestSuite) serveJoin(
	data []byte,
	respondErr error,
) pki.JoinReply {
	return s.serveJoinAs(
		data,
		admission.StaticUser(pki.JoinNATS{Username: "agent", Password: "example-password"}),
		respondErr,
	)
}

// serveJoinAs runs ServeJoin with a listener that keeps the handler, sends
// data to it as a join request, and returns the reply. agent gives the NATS
// user.
func (s *StorePublicTestSuite) serveJoinAs(
	data []byte,
	agent admission.AgentUser,
	respondErr error,
) pki.JoinReply {
	var (
		handler natsclient.MsgHandler
		subject string
		queue   string
		got     []byte
	)
	ready := make(chan struct{})
	listen := func(_ context.Context, sub string, q string, h natsclient.MsgHandler) (*nats.Subscription, error) {
		subject, queue, handler = sub, q, h
		close(ready)

		return &nats.Subscription{}, nil
	}
	s.nc.EXPECT().Respond(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ *nats.Msg, d []byte) error {
			// The reply continues the trace of the message.
			s.Equal(messageSpan.TraceID(), trace.SpanContextFromContext(ctx).TraceID())
			got = d

			return respondErr
		})

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1},
		SpanID:  trace.SpanID{1},
	})
	ctx, cancel := context.WithCancel(trace.ContextWithSpanContext(context.Background(), sc))
	done := make(chan error, 1)
	go func() {
		done <- s.watcher.ServeJoin(ctx, listen, agent)
	}()
	<-ready
	handler(
		trace.ContextWithSpanContext(ctx, messageSpan),
		&nats.Msg{Subject: "osapi.join.request", Reply: "_INBOX_join_t1.r1", Data: data},
	)
	cancel()
	s.Require().NoError(<-done)
	s.Equal("osapi.join.request", subject)
	s.Equal("osapi-controllers", queue)

	var reply pki.JoinReply
	s.Require().NoError(json.Unmarshal(got, &reply))

	return reply
}

// revokedUser is an AgentUser whose machine is revoked before it has its user.
func (s *StorePublicTestSuite) revokedUser(
	req pki.JoinRequest,
) (pki.JoinNATS, error) {
	s.Require().NoError(s.watcher.Revoke(context.Background(), req.MachineID))

	return pki.JoinNATS{JWT: "jwt-for-" + req.NATSUserKey}, nil
}

func (s *StorePublicTestSuite) TestServeJoin() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a token that admits gets the controller's key and the agent user",
			validateFunc: func() {
				log := &joinLog{}
				s.watcher.SetAudit(log.writer(gomock.NewController(s.T())))
				defer s.watcher.SetAudit(nil)
				s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
				ekey, err := ecdh.P256().GenerateKey(rand.Reader)
				s.Require().NoError(err)
				data, err := json.Marshal(
					joinRequestWith(
						"osapi_jt_t1.secret",
						pki.EncodeEncryptionKey(ekey.PublicKey()),
					),
				)
				s.Require().NoError(err)

				reply := s.serveJoin(data, nil)

				s.Empty(reply.Error)
				s.Len(reply.ControllerPublicKey, 32)
				s.Equal("agent", reply.NATS.Username)
				// The password is sealed to the encryption key of the request.
				s.NotContains(reply.NATS.Password, "example-password")
				password, err := seal.OpenOne(pki.JoinPasswordID("m-1"), reply.NATS.Password,
					reply.NATS.PasswordFrom, reply.NATS.PasswordKey, ekey)
				s.Require().NoError(err)
				s.Equal("example-password", password.Reveal())
				s.Equal(
					map[string]string{"group": "web"},
					reply.Labels,
					"the agent gets the token's labels",
				)
				s.Require().Len(log.entries, 1)
				e := log.entries[0]
				s.Equal("t1", e.User, "the token's ID, never the token")
				s.Equal(audit.ActorJoinToken, e.Actor)
				s.Equal("agent.join", e.Action)
				s.Equal("m-1", e.Target)
				s.Equal("NATS", e.Method)
				s.Equal("osapi.join.request", e.Path)
				s.Equal("agent.join", e.OperationID)
				s.Equal(200, e.ResponseCode)
				s.Equal("machine_id=m-1 hostname=web-01", e.RequestSummary)
				s.NotContains(e.RequestSummary+e.User, "secret")
				// The join continues the trace of its message, not of ServeJoin.
				s.Equal(messageSpan.TraceID().String(), e.TraceID)
			},
		},
		{
			name: "a token that does not admit gets why, and no user",
			validateFunc: func() {
				log := &joinLog{err: errors.New("audit down")}
				s.watcher.SetAudit(log.writer(gomock.NewController(s.T())))
				defer s.watcher.SetAudit(nil)
				s.watcher.SetJoinTokens(
					tokensOf{err: jointoken.ErrExpired}.mock(gomock.NewController(s.T())),
				)
				data, err := json.Marshal(joinRequest("osapi_jt_t1.secret"))
				s.Require().NoError(err)

				reply := s.serveJoin(data, errors.New("no reply subject"))

				s.Equal(jointoken.ErrExpired.Error(), reply.Error)
				s.Require().Len(log.entries, 1)
				s.Equal(403, log.entries[0].ResponseCode)
				s.Empty(reply.NATS.Password)
				s.Empty(reply.ControllerPublicKey)
			},
		},
		{
			name: "a machine that is admitted but gets no user is told why",
			validateFunc: func() {
				s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
				data, err := json.Marshal(joinRequest("osapi_jt_t1.secret"))
				s.Require().NoError(err)
				var handler natsclient.MsgHandler
				ready := make(chan struct{})
				var got []byte
				s.nc.EXPECT().Respond(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, _ *nats.Msg, d []byte) error {
						got = d

						return nil
					})
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan error, 1)
				go func() {
					done <- s.watcher.ServeJoin(ctx,
						func(_ context.Context, _ string, _ string, h natsclient.MsgHandler) (*nats.Subscription, error) {
							handler = h
							close(ready)

							return &nats.Subscription{}, nil
						},
						func(pki.JoinRequest) (pki.JoinNATS, error) {
							return pki.JoinNATS{}, errors.New("no user key")
						})
				}()
				<-ready
				handler(ctx, &nats.Msg{Reply: "_INBOX_join_t1.r1", Data: data})
				cancel()
				s.Require().NoError(<-done)
				var reply pki.JoinReply
				s.Require().NoError(json.Unmarshal(got, &reply))
				s.Equal("the controller could not give a NATS user: no user key", reply.Error)
				s.Empty(reply.ControllerPublicKey)
			},
		},
		{
			name: "a machine that is revoked before it gets its user gets none",
			validateFunc: func() {
				s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
				data, err := json.Marshal(joinRequest("osapi_jt_t1.secret"))
				s.Require().NoError(err)

				reply := s.serveJoinAs(data, s.revokedUser, nil)

				s.Equal("the controller could not give a NATS user: the machine is revoked: m-1",
					reply.Error)
				s.Empty(reply.NATS.JWT)
			},
		},
		{
			name: "a machine that is revoked while its join is answered again gets no user",
			validateFunc: func() {
				calls := 0
				s.watcher.SetJoinTokens(tokensOf{calls: &calls}.mock(gomock.NewController(s.T())))
				data, err := json.Marshal(joinRequest("osapi_jt_t1.c2VjcmV0"))
				s.Require().NoError(err)
				s.Require().Empty(s.serveJoin(data, nil).Error)

				reply := s.serveJoinAs(data, s.revokedUser, nil)

				s.Equal(1, calls)
				s.Equal("the controller could not give a NATS user: the machine is revoked: m-1",
					reply.Error)
				s.Empty(reply.NATS.JWT)
			},
		},
		{
			name: "a machine that joins again before it gets its user gets none",
			validateFunc: func() {
				s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
				data, err := json.Marshal(joinRequest("osapi_jt_t1.secret"))
				s.Require().NoError(err)

				reply := s.serveJoinAs(data, func(pki.JoinRequest) (pki.JoinNATS, error) {
					r, err := s.watcher.LookupAgentKey(context.Background(), "m-1")
					s.Require().NoError(err)
					r.NATSUserKey = testUserKey2
					s.put(admission.AcceptedKVPrefix+"m-1", r)

					return pki.JoinNATS{JWT: "jwt-for-" + testUserKey1}, nil
				}, nil)

				s.Equal("the controller could not give a NATS user: the NATS user key is not "+
					"the one that the machine joined with; join again", reply.Error)
				s.Empty(reply.NATS.JWT)
			},
		},
		{
			name: "a request with no NATS user key admits nothing, and takes no use",
			validateFunc: func() {
				calls := 0
				s.watcher.SetJoinTokens(tokensOf{calls: &calls}.mock(gomock.NewController(s.T())))
				req := joinRequest("osapi_jt_t1.c2VjcmV0")
				req.NATSUserKey = ""
				data, err := json.Marshal(req)
				s.Require().NoError(err)

				reply := s.serveJoin(data, nil)

				s.Equal("the request has no NATS user key", reply.Error)
				s.Equal(0, calls)
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
			},
		},
		{
			name: "a request that is not JSON gets why",
			validateFunc: func() {
				log := &joinLog{}
				s.watcher.SetAudit(log.writer(gomock.NewController(s.T())))
				defer s.watcher.SetAudit(nil)
				reply := s.serveJoin([]byte("{"), nil)
				s.Require().Len(log.entries, 1)
				s.Equal(audit.ActorJoinToken, log.entries[0].Actor)
				s.Empty(log.entries[0].User, "a request that is not JSON names no token")

				s.Equal("the join request is not JSON", reply.Error)
			},
		},
		{
			name: "a reply that fails is logged",
			validateFunc: func() {
				var handler natsclient.MsgHandler
				ready := make(chan struct{})
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan error, 1)
				go func() {
					done <- s.watcher.ServeJoin(ctx, func(_ context.Context, _ string, _ string, h natsclient.MsgHandler) (*nats.Subscription, error) {
						handler = h
						close(ready)

						return &nats.Subscription{}, nil
					}, admission.StaticUser(pki.JoinNATS{}))
				}()
				<-ready
				s.nc.EXPECT().
					Respond(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nats.ErrMsgNoReply)
				s.NotPanics(
					func() { handler(ctx, &nats.Msg{Reply: "_INBOX_join_t1.r1", Data: []byte("{")}) },
				)
				cancel()
				s.NoError(<-done)
			},
		},
		{
			name: "a subscription that fails is the error",
			validateFunc: func() {
				err := s.watcher.ServeJoin(
					context.Background(),
					func(context.Context, string, string, natsclient.MsgHandler) (*nats.Subscription, error) {
						return nil, errors.New("no permission")
					},
					admission.StaticUser(pki.JoinNATS{}),
				)

				s.ErrorContains(err, "subscribe to join requests: no permission")
			},
		},
		{
			name: "a subscription that fails because ctx ended, as at a shutdown, is no error",
			validateFunc: func() {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				err := s.watcher.ServeJoin(
					ctx,
					func(ctx context.Context, _, _ string, _ natsclient.MsgHandler) (*nats.Subscription, error) {
						return nil, ctx.Err()
					},
					admission.StaticUser(pki.JoinNATS{}),
				)

				s.NoError(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}

	for _, reply := range []string{
		"", "outside.subject.a", "outside.subject.b", "_INBOX.r1", "_INBOX_agent_UA1.r1",
	} {
		s.Run(
			"a request whose reply subject is "+reply+" is dropped: no answer and no use",
			func() {
				calls := 0
				s.watcher.SetJoinTokens(tokensOf{calls: &calls}.mock(gomock.NewController(s.T())))
				log := &joinLog{}
				s.watcher.SetAudit(log.writer(gomock.NewController(s.T())))
				defer s.watcher.SetAudit(nil)
				var handler natsclient.MsgHandler
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				s.Require().NoError(s.watcher.ServeJoin(
					ctx,
					func(_ context.Context, _ string, _ string, h natsclient.MsgHandler) (*nats.Subscription, error) {
						handler = h

						return &nats.Subscription{}, nil
					},
					admission.StaticUser(
						pki.JoinNATS{Username: "agent", Password: "example-password"},
					),
				))
				data, err := json.Marshal(joinRequest("osapi_jt_t1.secret"))
				s.Require().NoError(err)
				// The mock of the connection fails on a Respond.
				handler(ctx, &nats.Msg{Subject: "osapi.join.request", Reply: reply, Data: data})
				s.Equal(0, calls)
				s.Empty(log.entries)
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
			},
		)
	}
}

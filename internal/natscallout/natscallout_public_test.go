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
package natscallout_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/natscallout"
	"github.com/osapi-io/osapi/internal/natscallout/mocks"
)

// lockedBuffer is the log of a Service that answers in its own goroutine,
// which the test reads while that goroutine may still write.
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

type CalloutPublicTestSuite struct {
	suite.Suite
	srv    *server.Server
	issuer nkeys.KeyPair
	agent  nkeys.KeyPair
	cancel context.CancelFunc
	// decided counts the decisions of the two controllers.
	decided atomic.Int32
}

func TestCalloutPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CalloutPublicTestSuite))
}

// SetupSuite runs a NATS server whose auth_callout sends each connection
// but the callout user's to the service, as a NATS administrator sets one. Two
// controllers serve the callout, each on a connection of its own.
func (s *CalloutPublicTestSuite) SetupSuite() {
	var err error
	s.issuer, err = nkeys.CreateAccount()
	s.Require().NoError(err)
	issuerPub, err := s.issuer.PublicKey()
	s.Require().NoError(err)
	s.agent, err = nkeys.CreateUser()
	s.Require().NoError(err)
	authAcc := server.NewAccount("AUTH")
	osapiAcc := server.NewAccount("OSAPI")
	opts := &server.Options{
		Host:   "127.0.0.1",
		Port:   -1,
		NoLog:  true,
		NoSigs: true,
		// The server offers a nonce, so an agent can sign it with its key.
		AlwaysEnableNonce: true,
		Accounts:          []*server.Account{authAcc, osapiAcc},
		Users:             []*server.User{{Username: "callout", Password: "pw", Account: authAcc}},
		AuthCallout: &server.AuthCallout{
			Issuer: issuerPub, Account: "AUTH", AuthUsers: []string{"callout"},
		},
	}
	srv, err := server.NewServer(opts)
	s.Require().NoError(err)
	go srv.Start()
	s.Require().True(srv.ReadyForConnections(5 * time.Second))
	s.srv = srv

	addr := srv.Addr().(*net.TCPAddr)
	agentPub, err := s.agent.PublicKey()
	s.Require().NoError(err)
	svc := natscallout.Service{
		Issuer:  s.issuer,
		Account: "OSAPI",
		Logger:  slog.New(slog.DiscardHandler),
		Decide: func(_ context.Context, req *jwt.AuthorizationRequest) (natscallout.Decision, error) {
			s.decided.Add(1)
			switch {
			case req.ConnectOptions.Token == "osapi_jt_good":
				return natscallout.Decision{
					Name:        "join:good",
					Permissions: bus.Permissions{Publish: []string{"osapi.join.request"}},
					Expires:     time.Now().Add(time.Minute),
				}, nil
			case req.ConnectOptions.Nkey == agentPub:
				if err := natscallout.VerifyNkey(req); err != nil {
					return natscallout.Decision{}, err
				}

				return natscallout.Decision{
					Name: "agent:m-1",
					Permissions: bus.Permissions{
						Publish:   []string{"osapi.ok"},
						Subscribe: []string{"osapi.ok"},
					},
				}, nil
			}

			return natscallout.Decision{}, fmt.Errorf(
				"%w: no join token or admitted key",
				natscallout.ErrRefused,
			)
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	// The server has the interest of the two before the first connection.
	before := srv.NumSubscriptions()
	for range 2 {
		nc := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
			URLs: []string{fmt.Sprintf("nats://%s:%d", addr.IP.String(), addr.Port)},
			Auth: natsclient.AuthOptions{
				AuthType: natsclient.UserPassAuth, Username: "callout", Password: "pw",
			},
		})
		s.Require().NoError(nc.Connect(context.Background()))
		s.T().Cleanup(nc.Close)
		_, err = svc.Serve(ctx, nc)
		s.Require().NoError(err)
	}
	s.Require().Eventually(
		func() bool { return srv.NumSubscriptions() >= before+2 },
		5*time.Second,
		10*time.Millisecond,
	)
}

func (s *CalloutPublicTestSuite) TearDownSuite() {
	s.cancel()
	s.srv.Shutdown()
}

func (s *CalloutPublicTestSuite) TestConnections() {
	agentPub, err := s.agent.PublicKey()
	s.Require().NoError(err)
	other, err := nkeys.CreateUser()
	s.Require().NoError(err)
	otherPub, err := other.PublicKey()
	s.Require().NoError(err)
	sign := func(k nkeys.KeyPair) nats.SignatureHandler {
		return func(nonce []byte) ([]byte, error) { return k.Sign(nonce) }
	}
	tests := []struct {
		name    string
		opts    []nats.Option
		wantErr bool
		allowed string
		denied  string
	}{
		{
			name:    "a join token gets the join role",
			opts:    []nats.Option{nats.Token("osapi_jt_good")},
			allowed: "osapi.join.request",
			denied:  "osapi.jobs.x",
		},
		{
			name:    "an admitted agent's key gets the agent role",
			opts:    []nats.Option{nats.Nkey(agentPub, sign(s.agent))},
			allowed: "osapi.ok",
			denied:  "osapi.join.request",
		},
		{
			name:    "a key that signs for another key is refused",
			opts:    []nats.Option{nats.Nkey(agentPub, sign(other))},
			wantErr: true,
		},
		{
			name:    "a key that is not admitted is refused",
			opts:    []nats.Option{nats.Nkey(otherPub, sign(other))},
			wantErr: true,
		},
		{
			name:    "a wrong token is refused",
			opts:    []nats.Option{nats.Token("osapi_jt_bad")},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			violations := make(chan error, 4)
			opts := append(tt.opts, nats.MaxReconnects(0), nats.ErrorHandler(
				func(_ *nats.Conn, _ *nats.Subscription, err error) { violations <- err },
			))
			s.decided.Store(0)
			nc, err := nats.Connect(s.srv.ClientURL(), opts...)
			// One of the two controllers decides each connection.
			s.Never(
				func() bool { return s.decided.Load() > 1 },
				200*time.Millisecond,
				5*time.Millisecond,
			)
			s.Equal(int32(1), s.decided.Load())
			if tt.wantErr {
				s.Error(err)

				return
			}
			s.Require().NoError(err)
			defer nc.Close()
			s.Require().NoError(nc.Publish(tt.allowed, nil))
			s.Require().NoError(nc.Flush())
			s.Require().NoError(nc.Publish(tt.denied, nil))
			s.Require().NoError(nc.Flush())
			select {
			case err := <-violations:
				s.True(errors.Is(err, nats.ErrPermissionViolation) ||
					err != nil, "the role does not have %s", tt.denied)
			case <-time.After(2 * time.Second):
				s.Fail("the server let the role publish to " + tt.denied)
			}
		})
	}
}

func (s *CalloutPublicTestSuite) TestVerifyNkey() {
	tests := []struct {
		name string
		opts jwt.ConnectOptions
		want string
	}{
		{name: "no nkey", want: "no nkey"},
		{
			name: "not a public key",
			opts: jwt.ConnectOptions{Nkey: "Ubad", SignedNonce: "x"},
			want: "not a public key",
		},
		{name: "a signature that does not decode", opts: jwt.ConnectOptions{Nkey: func() string {
			p, err := s.agent.PublicKey()
			s.Require().NoError(err)

			return p
		}(), SignedNonce: "!!!"}, want: "not signed"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			err := natscallout.VerifyNkey(&jwt.AuthorizationRequest{ConnectOptions: tt.opts})
			s.ErrorIs(err, natscallout.ErrRefused)
			s.ErrorContains(err, tt.want)
		})
	}
}

// request is an authorization request from a server, for a user.
func request(
	s *CalloutPublicTestSuite,
) []byte {
	srvKey, err := nkeys.CreateServer()
	s.Require().NoError(err)
	srvPub, err := srvKey.PublicKey()
	s.Require().NoError(err)
	userKey, err := nkeys.CreateUser()
	s.Require().NoError(err)
	userPub, err := userKey.PublicKey()
	s.Require().NoError(err)
	rc := jwt.NewAuthorizationRequestClaims(userPub)
	rc.UserNkey = userPub
	rc.Server = jwt.ServerID{ID: srvPub}
	token, err := rc.Encode(srvKey)
	s.Require().NoError(err)

	return []byte(token)
}

func (s *CalloutPublicTestSuite) TestReply() {
	issuerPub, err := s.issuer.PublicKey()
	s.Require().NoError(err)
	publicOnly, err := nkeys.FromPublicKey(issuerPub)
	s.Require().NoError(err)
	allow := func(context.Context, *jwt.AuthorizationRequest) (natscallout.Decision, error) {
		return natscallout.Decision{
			Name: "controller", Permissions: bus.Permissions{Responses: true},
		}, nil
	}
	refuse := func(context.Context, *jwt.AuthorizationRequest) (natscallout.Decision, error) {
		return natscallout.Decision{}, natscallout.ErrRefused
	}
	// answer is the authorization response of out.
	answer := func(out []byte, err error) *jwt.AuthorizationResponseClaims {
		s.Require().NoError(err)
		resp, err := jwt.DecodeAuthorizationResponseClaims(string(out))
		s.Require().NoError(err)

		return resp
	}

	tests := []struct {
		name         string
		svc          natscallout.Service
		request      []byte
		validateFunc func(out []byte, err error)
	}{
		{
			name:    "when the role answers requests, it may answer each once",
			svc:     natscallout.Service{Issuer: s.issuer, Account: "OSAPI", Decide: allow},
			request: request(s),
			validateFunc: func(out []byte, err error) {
				uc, err := jwt.DecodeUserClaims(answer(out, err).Jwt)
				s.Require().NoError(err)
				s.Require().NotNil(uc.Resp)
				s.Equal(1, uc.Resp.MaxMsgs)
				s.Equal("OSAPI", uc.Audience)
			},
		},
		{
			name:    "when it refuses, it sends its reason to the server",
			svc:     natscallout.Service{Issuer: s.issuer, Account: "OSAPI", Decide: refuse},
			request: request(s),
			validateFunc: func(out []byte, err error) {
				s.Equal("refused", answer(out, err).Error)
			},
		},
		{
			name: "when the error is not a refusal, it sends Undecided, not its cause",
			svc: natscallout.Service{
				Issuer:  s.issuer,
				Account: "OSAPI",
				Logger:  slog.New(slog.DiscardHandler),
				Decide: func(context.Context, *jwt.AuthorizationRequest) (natscallout.Decision, error) {
					return natscallout.Decision{}, errors.New(
						"kv get ENROLLMENT/accepted.m-1: timeout",
					)
				},
			},
			request: request(s),
			validateFunc: func(out []byte, err error) {
				resp := answer(out, err)
				s.Equal(natscallout.Undecided, resp.Error)
				s.NotContains(resp.Error, "ENROLLMENT")
			},
		},
		{
			name:    "when the key cannot sign, it cannot sign the user",
			svc:     natscallout.Service{Issuer: publicOnly, Decide: allow},
			request: request(s),
			validateFunc: func(_ []byte, err error) {
				s.ErrorContains(err, "sign the user")
			},
		},
		{
			name:    "when the key cannot sign, it cannot sign a refusal",
			svc:     natscallout.Service{Issuer: publicOnly, Decide: refuse},
			request: request(s),
			validateFunc: func(_ []byte, err error) {
				s.ErrorContains(err, "sign the answer")
			},
		},
		{
			name:    "when the message is not an authorization request, it refuses it",
			svc:     natscallout.Service{Issuer: s.issuer},
			request: []byte("not a jwt"),
			validateFunc: func(_ []byte, err error) {
				s.ErrorContains(err, "the authorization request")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(tt.svc.Reply(context.Background(), tt.request))
		})
	}
}

// msgKey is a key of the context that a message handler gets.
type msgKey struct{}

func (s *CalloutPublicTestSuite) TestServe() {
	// Channels of the rows whose decisions wait on each other.
	started := make(chan struct{}, 2)
	both := make(chan struct{})
	decided := make(chan string, 2)
	release := make(chan struct{})
	calls := make(chan struct{}, 2)
	msgCtx := make(chan any, 1)

	tests := []struct {
		name  string
		setup func()
		// service is the service that the row serves, with logs as its log.
		service func(logs *lockedBuffer) natscallout.Service
		// subscribeErr is the error of the subscription, when it fails, and
		// respondErr the error of each answer.
		subscribeErr error
		respondErr   error
		// validateFunc gets the handler of the subscription, the cancel of
		// the ctx of Serve, the error of Serve and the log.
		validateFunc func(
			handlers <-chan natsclient.MsgHandler,
			cancel context.CancelFunc,
			done <-chan error,
			logs *lockedBuffer,
		)
	}{
		{
			name: "when the subscription fails it is the error",
			service: func(*lockedBuffer) natscallout.Service {
				return natscallout.Service{Issuer: s.issuer}
			},
			subscribeErr: errors.New("no permission"),
			validateFunc: func(_ <-chan natsclient.MsgHandler, _ context.CancelFunc, done <-chan error, _ *lockedBuffer) {
				s.ErrorContains(<-done, "subscribe to $SYS.REQ.USER.AUTH: no permission")
			},
		},
		{
			// A NATS subscription calls its handler for one message at a
			// time. Here the first decision waits until the second one has
			// started, so a Serve that decides in its handler never gets
			// the second.
			name: "when the first request waits it decides a second request",
			service: func(*lockedBuffer) natscallout.Service {
				return natscallout.Service{
					Issuer:  s.issuer,
					Account: "OSAPI",
					Logger:  slog.New(slog.DiscardHandler),
					Decide: func(context.Context, *jwt.AuthorizationRequest) (natscallout.Decision, error) {
						started <- struct{}{}
						select {
						case <-both:
							decided <- "both"
						case <-time.After(2 * time.Second):
							decided <- "alone"
						}

						return natscallout.Decision{}, natscallout.ErrRefused
					},
				}
			},
			validateFunc: func(handlers <-chan natsclient.MsgHandler, _ context.CancelFunc, _ <-chan error, _ *lockedBuffer) {
				handler := <-handlers
				handler(context.Background(), &nats.Msg{Data: request(s)})
				handler(context.Background(), &nats.Msg{Data: request(s)})
				<-started
				<-started
				close(both)
				s.Equal("both", <-decided)
				s.Equal("both", <-decided)
			},
		},
		{
			name:  "when ctx ends a request that waits for a slot has no answer",
			setup: func() { natscallout.SetMaxInFlight(1) },
			service: func(*lockedBuffer) natscallout.Service {
				return natscallout.Service{
					Issuer:  s.issuer,
					Account: "OSAPI",
					Decide: func(context.Context, *jwt.AuthorizationRequest) (natscallout.Decision, error) {
						calls <- struct{}{}
						<-release

						return natscallout.Decision{}, errors.New("no bucket")
					},
				}
			},
			validateFunc: func(handlers <-chan natsclient.MsgHandler, cancel context.CancelFunc, _ <-chan error, _ *lockedBuffer) {
				handler := <-handlers
				handler(context.Background(), &nats.Msg{Data: request(s)})
				<-calls
				cancel()
				handler(context.Background(), &nats.Msg{Data: request(s)})
				close(release)
				// The second request is not decided after ctx ended.
				s.Never(
					func() bool { return len(calls) > 0 },
					100*time.Millisecond,
					10*time.Millisecond,
				)
			},
		},
		{
			// nats-client gives the handler the context of the message, with
			// its trace, so the reads of a decision are in that trace.
			name: "when a request comes its decision gets the context of the message",
			service: func(*lockedBuffer) natscallout.Service {
				return natscallout.Service{
					Issuer:  s.issuer,
					Account: "OSAPI",
					Logger:  slog.New(slog.DiscardHandler),
					Decide: func(ctx context.Context, _ *jwt.AuthorizationRequest) (natscallout.Decision, error) {
						msgCtx <- ctx.Value(msgKey{})

						return natscallout.Decision{}, natscallout.ErrRefused
					},
				}
			},
			validateFunc: func(handlers <-chan natsclient.MsgHandler, _ context.CancelFunc, _ <-chan error, _ *lockedBuffer) {
				handler := <-handlers
				handler(
					context.WithValue(context.Background(), msgKey{}, "the message"),
					&nats.Msg{Data: request(s)},
				)
				s.Equal("the message", <-msgCtx)
			},
		},
		{
			name:       "when an answer cannot be sent it is logged",
			respondErr: errors.New("no reply subject"),
			service: func(logs *lockedBuffer) natscallout.Service {
				return natscallout.Service{
					Issuer:  s.issuer,
					Account: "OSAPI",
					Logger:  slog.New(slog.NewTextHandler(logs, nil)),
					Decide: func(context.Context, *jwt.AuthorizationRequest) (natscallout.Decision, error) {
						return natscallout.Decision{}, natscallout.ErrRefused
					},
				}
			},
			validateFunc: func(handlers <-chan natsclient.MsgHandler, _ context.CancelFunc, _ <-chan error, logs *lockedBuffer) {
				handler := <-handlers
				// A message with no subscription has nowhere to send the
				// answer.
				handler(context.Background(), &nats.Msg{Data: request(s)})
				s.Eventually(func() bool {
					return strings.Contains(logs.String(),
						"could not send the answer to an authorization request")
				}, 2*time.Second, 10*time.Millisecond)
			},
		},
		{
			name: "when a request is not one it is logged and has no answer",
			service: func(logs *lockedBuffer) natscallout.Service {
				return natscallout.Service{
					Issuer: s.issuer, Logger: slog.New(slog.NewTextHandler(logs, nil)),
				}
			},
			validateFunc: func(handlers <-chan natsclient.MsgHandler, _ context.CancelFunc, done <-chan error, logs *lockedBuffer) {
				handler := <-handlers
				// The answer runs in its own goroutine: wait for its log
				// line, so that the test does not end before the answer
				// runs.
				handler(context.Background(), &nats.Msg{Data: []byte("not a request")})
				s.Eventually(func() bool {
					return strings.Contains(
						logs.String(),
						"could not answer an authorization request",
					)
				}, 2*time.Second, 10*time.Millisecond)
				s.NotContains(logs.String(), "could not send the answer")
				s.NoError(<-done)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setup != nil {
				tt.setup()
			}
			logs := &lockedBuffer{}
			svc := tt.service(logs)
			ctx, cancel := context.WithCancel(context.Background())
			s.T().Cleanup(cancel)
			handlers := make(chan natsclient.MsgHandler, 1)
			done := make(chan error, 1)
			conn := mocks.NewMockConn(gomock.NewController(s.T()))
			conn.EXPECT().
				QueueSubscribe(gomock.Any(), natscallout.Subject, "osapi-controllers", gomock.Any()).
				DoAndReturn(func(
					_ context.Context,
					_ string,
					_ string,
					h natsclient.MsgHandler,
				) (*nats.Subscription, error) {
					if tt.subscribeErr != nil {
						return nil, tt.subscribeErr
					}
					handlers <- h

					return &nats.Subscription{}, nil
				})
			conn.EXPECT().Respond(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(tt.respondErr).
				AnyTimes()
			_, err := svc.Serve(ctx, conn)
			done <- err

			tt.validateFunc(handlers, cancel, done, logs)
		})
	}
}

func (s *CalloutPublicTestSuite) TearDownSubTest() {
	natscallout.ResetMaxInFlight()
}

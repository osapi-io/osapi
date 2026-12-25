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

package reconciler_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
)

// subject is the subject of the requests of the tests.
const subject = "osapi.rotate.request"

type SubscriptionPublicTestSuite struct {
	suite.Suite
}

// connect is a client of a NATS server that refuses each subscription to
// subject when refuse is true, and echoes its requests otherwise.
func (s *SubscriptionPublicTestSuite) connect(
	refuse bool,
) *natsclient.Client {
	allowed := []string{"_INBOX.>", subject}
	if refuse {
		allowed = []string{"_INBOX.>"}
	}
	srv, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1,
		Users: []*natsserver.User{{
			Username: "controller", Password: "pass",
			Permissions: &natsserver.Permissions{
				Subscribe: &natsserver.SubjectPermission{Allow: allowed},
			},
		}},
	})
	s.Require().NoError(err)
	srv.Start()
	s.T().Cleanup(srv.Shutdown)
	s.Require().True(srv.ReadyForConnections(wait))
	nc := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{srv.ClientURL()},
		Auth: natsclient.AuthOptions{
			AuthType: natsclient.UserPassAuth, Username: "controller", Password: "pass",
		},
	})
	s.Require().NoError(nc.Connect(context.Background()))
	s.T().Cleanup(nc.Close)

	return nc
}

// echo is the Subscription of a handler on nc that answers each request with
// its data. subs gets each subscription that it makes.
func (s *SubscriptionPublicTestSuite) echo(
	nc *natsclient.Client,
	subs chan<- *nats.Subscription,
) *reconciler.Subscription {
	return reconciler.Keep(func(context.Context) (*nats.Subscription, error) {
		sub, err := nc.Subscribe(context.Background(), subject,
			func(ctx context.Context, msg *nats.Msg) {
				// An assertion on this goroutine races the suite's T.
				//nolint:errcheck // answers checks the answer that comes
				_ = nc.Respond(ctx, msg, msg.Data)
			})
		subs <- sub

		return sub, err
	}, nc.Refusal)
}

// answers is whether a handler on nc answers a request.
func (s *SubscriptionPublicTestSuite) answers(
	nc *natsclient.Client,
) bool {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	msg, err := nc.Request(ctx, subject, []byte("x"))

	return err == nil && string(msg.Data) == "x"
}

func (s *SubscriptionPublicTestSuite) TestCheck() {
	ctx := context.Background()
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when there is no subscription, it subscribes, and a valid one stays",
			validateFunc: func() {
				nc, subs := s.connect(false), make(chan *nats.Subscription, 2)
				kept := s.echo(nc, subs)

				s.Require().NoError(kept.Check(ctx))
				s.Require().NoError(kept.Check(ctx))

				s.Len(subs, 1)
				s.True(s.answers(nc))
			},
		},
		{
			name: "when the subscription stopped, it is the error, and the handler answers again",
			validateFunc: func() {
				nc, subs := s.connect(false), make(chan *nats.Subscription, 2)
				kept := s.echo(nc, subs)
				s.Require().NoError(kept.Check(ctx))
				s.Require().NoError((<-subs).Unsubscribe())

				err := kept.Check(ctx)

				s.Require().ErrorIs(err, reconciler.ErrStopped)
				s.ErrorContains(err, subject)
				s.True(s.answers(nc))
				s.NoError(kept.Check(ctx))
			},
		},
		{
			name: "when NATS refused the subject, it is the error, and it subscribes again",
			validateFunc: func() {
				nc, subs := s.connect(true), make(chan *nats.Subscription, 2)
				kept := s.echo(nc, subs)
				s.Require().NoError(kept.Check(ctx))
				s.Eventually(func() bool { return nc.Refusal(subject) != nil },
					wait, time.Millisecond)

				s.ErrorIs(kept.Check(ctx), nats.ErrPermissionViolation)

				s.Require().Len(subs, 2)
				s.False((<-subs).IsValid())
				s.True((<-subs).IsValid())
			},
		},
		{
			name: "when the subscribe fails, it is the error, and the next check subscribes",
			validateFunc: func() {
				errDown := errors.New("nats down")
				calls := 0
				kept := reconciler.Keep(func(context.Context) (*nats.Subscription, error) {
					calls++

					return nil, errDown
				}, nil)

				s.Require().ErrorIs(kept.Check(ctx), errDown)
				s.Require().ErrorIs(kept.Check(ctx), errDown)
				s.Equal(2, calls)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *SubscriptionPublicTestSuite) TestStop() {
	tests := []struct {
		name string
		// checked is a subscription that a Check made.
		checked bool
	}{
		{name: "when it has a subscription, the subscription ends", checked: true},
		{name: "when it has none, it does nothing"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			nc, subs := s.connect(false), make(chan *nats.Subscription, 2)
			kept := s.echo(nc, subs)
			if tc.checked {
				s.Require().NoError(kept.Check(context.Background()))
			}

			kept.Stop()

			if tc.checked {
				s.False((<-subs).IsValid())
			}
			// The end was asked for: the next check only subscribes.
			s.NoError(kept.Check(context.Background()))
			s.True(s.answers(nc))
		})
	}
}

// TestKeep runs the Check in a manager, as each request handler of
// osapi runs: the loop of a handler whose subscription stops or is refused has
// the error, and subscribes again with no request of a person.
func (s *SubscriptionPublicTestSuite) TestKeep() {
	tests := []struct {
		name string
		// refuse is a NATS that refuses the subject; otherwise the
		// subscription stops.
		refuse  bool
		wantErr string
	}{
		{
			name:    "when the subscription stops, the loop has the error and the handler answers again",
			wantErr: reconciler.ErrStopped.Error(),
		},
		{
			name:    "when NATS refuses the subject, the loop has the error",
			refuse:  true,
			wantErr: "the server refused the subscription to " + subject,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			nc, subs := s.connect(tc.refuse), make(chan *nats.Subscription, 100)
			kept := s.echo(nc, subs)
			d := reconciler.Define("rotate-requests", "Keeps a subscription.",
				reconciler.RunStep, reconciler.InAgent(), reconciler.Each(),
				reconciler.Every(20*time.Millisecond))
			s.Require().NoError(reconciler.Provide(d,
				func() reconciler.Step { return kept.Check }))
			m, err := reconciler.New(reconciler.Config{
				Process: reconciler.ProcessAgent, Definitions: []*reconciler.Definition{d},
			})
			s.Require().NoError(err)
			// The status of a run lasts until the next run: keep the errors.
			var seen atomic.Pointer[job.Loop]
			done := make(chan struct{})
			defer close(done)
			go func() {
				for {
					select {
					case <-done:
						return
					default:
						if l := m.Loops()[0]; strings.Contains(l.LastErr, tc.wantErr) {
							seen.Store(&l)
						}
						time.Sleep(time.Millisecond)
					}
				}
			}()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			m.Start(ctx)
			first := <-subs

			if !tc.refuse {
				s.Require().True(s.answers(nc))
				s.Require().NoError(first.Unsubscribe())
			}

			s.Eventually(func() bool { return seen.Load() != nil }, wait, time.Millisecond)
			second := <-subs
			s.NotSame(first, second)
			if !tc.refuse {
				s.True(s.answers(nc))
			}
		})
	}
}

func TestSubscriptionPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SubscriptionPublicTestSuite))
}

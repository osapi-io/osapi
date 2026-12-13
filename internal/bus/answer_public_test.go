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
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	natstest "github.com/nats-io/nats-server/v2/test"
	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
)

type AnswerPublicTestSuite struct {
	suite.Suite
}

func TestAnswerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AnswerPublicTestSuite))
}

// answerServer is a NATS server with the users of the roles that answer
// and ask, and an observer with each subject, and its URL.
func (s *AnswerPublicTestSuite) answerServer() string {
	auth := config.NATSServerAuth{Type: "user_pass", Users: []config.NATSServerUser{
		{Username: "controller", Password: "c", Role: string(bus.RoleController)},
		{Username: "agent", Password: "a", Role: string(bus.RoleAgent)},
		{Username: "observer", Password: "o"},
	}}
	opts := natstest.DefaultTestOptions
	opts.Port = -1
	for _, u := range auth.Users {
		opts.Users = append(
			opts.Users,
			&natsserver.User{Username: u.Username, Password: u.Password},
		)
	}
	s.Require().NoError(bus.ApplyRoles(&opts, auth, "osapi", config.NATS{}))
	srv := natstest.RunServer(&opts)
	s.T().Cleanup(srv.Shutdown)

	return srv.ClientURL()
}

func (s *AnswerPublicTestSuite) TestAnswer() {
	tests := []struct {
		name  string
		reply string
		// answered is whether the responder answers on reply.
		answered bool
	}{
		{name: "a reply subject in the inbox gets the answer", reply: "_INBOX.r1", answered: true},
		{name: "a reply subject outside the inbox gets nothing", reply: "outside.subject.a"},
		{name: "another reply subject outside the inbox gets nothing", reply: "outside.subject.b"},
		{name: "a reply subject that looks like the inbox gets nothing", reply: "_INBOXX.r1"},
		{name: "no reply subject gets nothing"},
	}

	url := s.answerServer()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	controller := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{url}, Name: "controller",
		Auth: natsclient.AuthOptions{
			AuthType: natsclient.UserPassAuth, Username: "controller", Password: "c",
		},
	})
	s.Require().NoError(controller.Connect(ctx))
	defer controller.Close()
	var calls atomic.Int32
	_, err := controller.Subscribe(
		ctx,
		"osapi.join.renew",
		bus.Answer(slog.New(slog.DiscardHandler),
			nats.InboxPrefix, func(ctx context.Context, msg *nats.Msg) {
				calls.Add(1)
				//nolint:errcheck // the row checks the answer that comes
				_ = controller.Respond(ctx, msg, []byte("answer"))
			}),
	)
	s.Require().NoError(err)
	agent, err := nats.Connect(url, nats.UserInfo("agent", "a"))
	s.Require().NoError(err)
	defer agent.Close()
	observer, err := nats.Connect(url, nats.UserInfo("observer", "o"))
	s.Require().NoError(err)
	defer observer.Close()

	for _, tc := range tests {
		s.Run(tc.name, func() {
			calls.Store(0)
			var got *nats.Subscription
			if tc.reply != "" {
				got, err = observer.SubscribeSync(tc.reply)
				s.Require().NoError(err)
				defer func() { s.NoError(got.Unsubscribe()) }()
				s.Require().NoError(observer.Flush())
			}
			s.Require().NoError(agent.PublishMsg(
				&nats.Msg{Subject: "osapi.join.renew", Reply: tc.reply, Data: []byte("request")},
			))
			// The responder takes the messages of its subscription in
			// order, so when this request has its answer, the one before
			// it was handled.
			_, err = agent.Request("osapi.join.renew", []byte("after"), 5*time.Second)
			s.Require().NoError(err)

			wantCalls := int32(1)
			if tc.answered {
				wantCalls = 2
			}
			s.Equal(wantCalls, calls.Load())
			if got != nil {
				s.Require().NoError(observer.Flush())
				msgs, _, err := got.Pending()
				s.Require().NoError(err)
				s.Equal(tc.answered, msgs == 1)
			}
		})
	}
}

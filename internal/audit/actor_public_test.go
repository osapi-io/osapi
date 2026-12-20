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

package audit_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os/user"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
)

type ActorPublicTestSuite struct {
	suite.Suite
}

func TestActorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ActorPublicTestSuite))
}

func (s *ActorPublicTestSuite) TestChange() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the entry has what the change gives, with an ID and a time",
			validateFunc: func() {
				e := audit.Change(
					context.Background(),
					audit.ActorSystem,
					"auto_admit",
					"agent.admit",
					"m-1",
					200,
					"hostname=web-01",
				)
				s.NotEmpty(e.ID)
				s.False(e.Timestamp.IsZero())
				s.Equal(audit.ActorSystem, e.Actor)
				s.Equal("auto_admit", e.User)
				s.Equal("agent.admit", e.Action)
				s.Equal("agent.admit", e.OperationID, "the list filters by operation")
				s.Equal("m-1", e.Target)
				s.Equal(200, e.ResponseCode)
				s.Empty(e.TraceID)
				s.NotNil(e.Roles, "an empty list: the response's roles are never null")
			},
		},
		{
			name: "when the context has a trace, the entry has its ID",
			validateFunc: func() {
				ctx := trace.ContextWithSpanContext(
					context.Background(),
					trace.NewSpanContext(trace.SpanContextConfig{
						TraceID: trace.TraceID{1}, SpanID: trace.SpanID{1},
					}),
				)
				s.Equal(
					trace.TraceID{1}.String(),
					audit.Change(ctx, audit.ActorLocal, "ops", "x", "y", 200, "").TraceID,
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ActorPublicTestSuite) TestLocalUser() {
	tests := []struct {
		name     string
		user     *user.User
		err      error
		sudoUser string
		want     string
	}{
		{
			name: "when a user runs the command, it is that user",
			user: &user.User{Username: "ops", Uid: "1000"},
			want: "ops",
		},
		{
			name:     "when sudo runs it as root, it is the user that sudo names",
			user:     &user.User{Username: "root", Uid: "0"},
			sudoUser: "alice",
			want:     "alice",
		},
		{
			name: "when root runs it with no sudo, it is root",
			user: &user.User{Username: "root", Uid: "0"},
			want: "root",
		},
		{
			name:     "when sudo runs it as another user, it is that user",
			user:     &user.User{Username: "osapi-nats", Uid: "998"},
			sudoUser: "alice",
			want:     "osapi-nats",
		},
		{
			name: "when the user cannot be read, it is unknown",
			err:  errors.New("no passwd"),
			want: "unknown",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			audit.SetCurrentUser(func() (*user.User, error) { return tc.user, tc.err })
			audit.SetLookupEnv(func(key string) (string, bool) {
				if key == "SUDO_USER" && tc.sudoUser != "" {
					return tc.sudoUser, true
				}

				return "", false
			})
			s.Equal(tc.want, audit.LocalUser())
		})
	}
}

func (s *ActorPublicTestSuite) TestRecordLocal() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the write fails, the entry is not written again, and the log says why",
			validateFunc: func() {
				audit.SetCurrentUser(
					func() (*user.User, error) { return &user.User{Username: "ops"}, nil },
				)
				var logs bytes.Buffer
				defer slog.SetDefault(slog.Default())
				slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
				var got []audit.Entry
				audit.RecordLocal(
					context.Background(),
					func(_ context.Context, e audit.Entry) error {
						got = append(got, e)

						return errors.New("the stream is down")
					},
					"token.generate",
					"admin@example.com",
					"roles=[admin]",
				)
				s.Require().Len(got, 1, "a failed write does not panic or retry")
				s.Equal(audit.ActorLocal, got[0].Actor)
				s.Equal("ops", got[0].User)
				s.Equal("token.generate", got[0].Action)
				s.Equal("admin@example.com", got[0].Target)
				s.Contains(logs.String(), "the audit entry of a local command was not written")
				s.Contains(logs.String(), "the stream is down")
			},
		},
		{
			name: "when there is no writer, it does not panic",
			validateFunc: func() {
				s.NotPanics(func() { audit.RecordLocal(context.Background(), nil, "x", "y", "") })
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ActorPublicTestSuite) TestRecordLocalFailure() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a change fails, the entry has the code 500 and the error",
			validateFunc: func() {
				var got []audit.Entry
				audit.RecordLocalFailure(
					context.Background(),
					func(_ context.Context, e audit.Entry) error {
						got = append(got, e)

						return nil
					},
					"key.rotate",
					"jetstream",
					"key_id=61be55a8e2f6b4e1",
					errors.New("start NATS: unit failed"),
				)
				s.Require().Len(got, 1)
				s.Equal(audit.ActorLocal, got[0].Actor)
				s.Equal("key.rotate", got[0].Action)
				s.Equal(500, got[0].ResponseCode)
				s.Equal(
					"key_id=61be55a8e2f6b4e1 error=start NATS: unit failed",
					got[0].RequestSummary,
				)
			},
		},
		{
			name: "when there is no writer, it does not panic",
			validateFunc: func() {
				s.NotPanics(func() {
					audit.RecordLocalFailure(
						context.Background(),
						nil,
						"x",
						"y",
						"",
						errors.New("z"),
					)
				})
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ActorPublicTestSuite) TearDownSubTest() {
	audit.ResetLookupEnv()
	audit.ResetCurrentUser()
}

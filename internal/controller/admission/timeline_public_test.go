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
	"errors"

	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	admissionMocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
	"github.com/osapi-io/osapi/internal/job"
)

// timelineLog keeps the events that the watcher writes.
type timelineLog struct {
	events []string
	err    error
}

// timeline is a generated Timeline whose writes are kept in l, and return
// l.err.
func (l *timelineLog) timeline(
	ctrl *gomock.Controller,
) *admissionMocks.MockTimeline {
	m := admissionMocks.NewMockTimeline(ctrl)
	m.EXPECT().
		WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, machineID, hostname, event, message string, actor job.Actor) error {
			l.events = append(l.events,
				machineID+" "+hostname+" "+event+" by "+actor.Kind+" "+actor.Name+": "+message)

			return l.err
		}).
		AnyTimes()

	return m
}

// TestTimeline: each decision of admission writes one event to the
// machine's timeline, with its hostname (osapi-io/osapi#1424), and who made
// it: the user of the request, or the join token by its ID, never its secret.
func (s *StorePublicTestSuite) TestTimeline() {
	log := &timelineLog{}
	s.watcher.SetTimeline(log.timeline(gomock.NewController(s.T())))
	defer s.watcher.SetTimeline(nil)
	ctx := authtoken.WithSubject(context.Background(), "ops@example.com")

	s.pending("m-1", "web-01")
	s.Require().NoError(s.watcher.Admit(ctx, "m-1", s.fp))
	s.Require().NoError(s.watcher.Revoke(ctx, "m-1"))
	s.pending("m-2", "web-02")
	s.Require().NoError(s.watcher.Reject(ctx, "m-2", "unknown host"))
	s.pending("m-3", "web-03")
	s.Require().NoError(s.watcher.Delete(ctx, "m-3"))
	s.pending("m-5", "web-05")
	s.Require().NoError(s.watcher.DeleteBy(ctx, "reconciler:cluster", "m-5"))
	s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
	_, err := s.watcher.Join(ctx, joinRequest("osapi_jt_t1.secret"))
	s.Require().NoError(err)

	s.Equal([]string{
		"m-1 web-01 admitted by user ops@example.com: admitted",
		"m-1 web-01 revoked by user ops@example.com: revoked",
		"m-2 web-02 rejected by user ops@example.com: rejected: unknown host",
		"m-3 web-03 deleted by user ops@example.com: deleted",
		"m-5 web-05 deleted by reconciler reconciler:cluster: deleted",
		"m-1 web-01 admitted by join-token t1: admitted",
	}, log.events)
	for _, e := range log.events {
		s.NotContains(e, "secret")
	}

	// A decision that fails writes no event.
	log.events = nil
	s.Error(s.watcher.Admit(ctx, "m-none", s.fp))
	s.Error(s.watcher.Reject(ctx, "m-none", "x"))
	s.Error(s.watcher.Revoke(ctx, "m-none"))
	s.Error(s.watcher.Delete(ctx, "m-none"))
	s.Empty(log.events)

	// A timeline that fails is logged, and the decision stands.
	log.err = errors.New("kv down")
	s.pending("m-4", "web-04")
	s.NoError(s.watcher.Admit(ctx, "m-4", s.fp))
	s.Len(log.events, 1)
}

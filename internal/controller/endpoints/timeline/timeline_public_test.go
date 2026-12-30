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

package timeline_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/timeline"
	"github.com/osapi-io/osapi/internal/controller/endpoints/timeline/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/timeline/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-timeline-group"}

// TimelinePublicTestSuite runs requests through the group's generated routes,
// with the auth, the decoding and the status mapping of the endpoint
// runtime, as the controller serves them.
type TimelinePublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	jobs *mocks.MockJobs
	recs *mocks.MockReconcilers
}

func (s *TimelinePublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.jobs = mocks.NewMockJobs(s.ctrl)
	s.recs = mocks.NewMockReconcilers(s.ctrl)
}

func (s *TimelinePublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

// token is a token with perms. The test binary registers only this group,
// so a role does not resolve to the permissions of the other groups.
func token(
	perms ...string,
) string {
	//nolint:errcheck // the signing key of the tests is valid
	t, _ := authtoken.New().Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, nil)

	return t
}

// operator is a token with the read permissions of the operator, the
// automation and the read roles: no audit:read.
var operator = token("timeline:read", "agent:read", "job:read", "reconciler:read")

// auditor is a token with the read permissions of the auditor that a list
// uses: no agent:read and no reconciler:read.
var auditor = token("timeline:read", "audit:read", "job:read")

func (s *TimelinePublicTestSuite) TestRoutes() {
	noJobs := func() {
		s.jobs.EXPECT().FailedJobs(gomock.Any(), int64(0), gomock.Any()).Return(nil)
	}

	tests := []struct {
		name     string
		path     string
		token    string
		setup    func()
		wantCode int
		wantBody string
	}{
		{
			name:  "when an operator lists the events, it gets each kind but audit",
			path:  "/api/timeline",
			token: operator,
			setup: func() {
				s.jobs.EXPECT().TimelineEvents(gomock.Any(), int64(0), gomock.Any()).Return(nil)
				noJobs()
				s.recs.EXPECT().Results(gomock.Any()).Return([]reconciler.NamedResult{}, nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{"items":[]}`,
		},
		{
			name:  "when an operator lists the agent events of a host after a cursor, it is a 200",
			path:  "/api/timeline?kind=agent&host=web-01&after=1797798665123456789&limit=500",
			token: operator,
			setup: func() {
				s.jobs.EXPECT().
					TimelineEvents(gomock.Any(), int64(1797798665123456789), gomock.Any()).
					Return(nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:     "when an operator asks for the audit events, it is a 403",
			path:     "/api/timeline?kind=audit",
			token:    operator,
			setup:    func() {},
			wantCode: http.StatusForbidden,
			wantBody: "audit:read",
		},
		{
			name:     "when a token with no timeline:read lists the events, it is a 403",
			path:     "/api/timeline",
			token:    token("agent:read", "audit:read", "job:read"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
			wantBody: "timeline:read",
		},
		{
			name:  "when an auditor lists the timeline of a job, it is a 200",
			path:  "/api/timeline?job=550e8400-e29b-41d4-a716-446655440000",
			token: auditor,
			setup: func() {
				s.jobs.EXPECT().
					GetJobStatus(gomock.Any(), "550e8400-e29b-41d4-a716-446655440000").
					Return(&job.QueuedJob{ID: "550e8400-e29b-41d4-a716-446655440000"}, nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{"items":[]}`,
		},
		{
			name:     "when the kind is not a kind of event, it is a 400",
			path:     "/api/timeline?kind=pod",
			token:    operator,
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when after is not a number, it is a 400",
			path:     "/api/timeline?after=abc",
			token:    operator,
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the limit is 0, it is a 400",
			path:     "/api/timeline?limit=0",
			token:    operator,
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the limit is over 500, it is a 400",
			path:     "/api/timeline?limit=501",
			token:    operator,
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:  "when an operator lists the timeline of a reconciler, it is a 200",
			path:  "/api/timeline?reconciler=cluster",
			token: operator,
			setup: func() {
				s.recs.EXPECT().Timeline(gomock.Any(), "cluster").Return(nil, nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{"items":[]}`,
		},
		{
			name:     "when the machine is over 64 characters, it is a 400",
			path:     "/api/timeline?machine=" + strings.Repeat("a", 65),
			token:    operator,
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the host is over 255 characters, it is a 400",
			path:     "/api/timeline?host=" + strings.Repeat("a", 256),
			token:    operator,
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			srv := server.New(slog.New(slog.DiscardHandler), authtoken.Keys{signingKey}, nil,
				timeline.Deps{Jobs: s.jobs, Reconcilers: s.recs})
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			s.Equal(tc.wantCode, rec.Code)
			if tc.wantBody != "" {
				s.Contains(rec.Body.String(), tc.wantBody)
			}
		})
	}
}

func TestTimelinePublicTestSuite(t *testing.T) {
	suite.Run(t, new(TimelinePublicTestSuite))
}

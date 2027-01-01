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

package client_test

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// MigrationsPublicTestSuite checks the audit entries of the migrations that
// an install update through the controller ran.
type MigrationsPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
}

func TestMigrationsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MigrationsPublicTestSuite))
}

func (s *MigrationsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
}

// TestRecordMigrations writes one entry install.migrate for each migration
// in the answer of an install update, with the actor of the job.
func (s *MigrationsPublicTestSuite) TestRecordMigrations() {
	update := job.OperationType(job.CategoryBehavior + ".install.update")
	user := authtoken.WithSubject(context.Background(), "ops@example.com")
	ran := []byte(`{"changed":true,"migrations":[` +
		`{"number":5,"name":"move-audit-log","module":"osapi","state":"ran",` +
		`"build":"v0.7.0","changes":["/var/lib/osapi/audit.log: move"]},` +
		`{"number":6,"name":"acme.move-store","module":"example.com/acme","state":"failed",` +
		`"build":"v0.7.0","why":"the two files differ"}]}`)
	tests := []struct {
		name         string
		ctx          context.Context
		req          *job.Request
		resp         *job.Response
		auditErr     error
		validateFunc func(entries []audit.Entry)
	}{
		{
			name: "when a user's update ran migrations, each is an entry as the user",
			ctx:  user,
			req:  &job.Request{Operation: update},
			resp: &job.Response{
				Status: types.AgentJobStatusCompleted, Data: ran, Hostname: "web-01",
			},
			validateFunc: func(entries []audit.Entry) {
				s.Require().Len(entries, 2)
				for _, e := range entries {
					s.Equal(audit.ActorUser, e.Actor)
					s.Equal("ops@example.com", e.User)
					s.Equal("install.migrate", e.Action)
				}
				s.Equal("move-audit-log", entries[0].Target)
				s.Equal(http.StatusOK, entries[0].ResponseCode)
				s.Equal("host=web-01 number=5 module=osapi build=v0.7.0 changes=1",
					entries[0].RequestSummary)
				s.Equal("acme.move-store", entries[1].Target)
				s.Equal(http.StatusInternalServerError, entries[1].ResponseCode)
				s.Equal("host=web-01 number=6 module=example.com/acme build=v0.7.0 changes=0"+
					" error=the two files differ", entries[1].RequestSummary)
			},
		},
		{
			name: "when a reconciler sent the job, the reconciler is the actor",
			ctx: job.WithActor(context.Background(),
				job.Actor{Kind: job.ActorReconciler, Name: "reconciler:cluster"}),
			req: &job.Request{Operation: update},
			resp: &job.Response{
				Status: types.AgentJobStatusCompleted, Data: ran, Hostname: "web-01",
			},
			validateFunc: func(entries []audit.Entry) {
				s.Require().Len(entries, 2)
				s.Equal(audit.ActorReconciler, entries[0].Actor)
				s.Equal("reconciler:cluster", entries[0].User)
			},
		},
		{
			name: "when an entry cannot be written, the next one is still written",
			ctx:  user,
			req:  &job.Request{Operation: update},
			resp: &job.Response{
				Status: types.AgentJobStatusCompleted, Data: ran, Hostname: "web-01",
			},
			auditErr: errors.New("stream down"),
			validateFunc: func(entries []audit.Entry) {
				s.Len(entries, 2)
			},
		},
		{
			name: "when the update ran no migration, there is no entry",
			req:  &job.Request{Operation: update},
			resp: &job.Response{
				Status: types.AgentJobStatusCompleted, Data: []byte(`{"changed":false}`),
			},
			validateFunc: func(entries []audit.Entry) {
				s.Empty(entries)
			},
		},
		{
			name: "when a migration failed, its error is an entry of 500",
			ctx:  user,
			req:  &job.Request{Operation: update},
			resp: &job.Response{
				Status: types.AgentJobStatusFailed, Hostname: "web-01",
				Error: "install install: the migration 0005 move-audit-log: the two files differ",
			},
			validateFunc: func(entries []audit.Entry) {
				s.Require().Len(entries, 1)
				s.Equal("move-audit-log", entries[0].Target)
				s.Equal(http.StatusInternalServerError, entries[0].ResponseCode)
				s.Equal("host=web-01 number=5 error=the two files differ",
					entries[0].RequestSummary)
				s.Equal("ops@example.com", entries[0].User)
			},
		},
		{
			name: "when the install failed before a migration, there is no entry",
			req:  &job.Request{Operation: update},
			resp: &job.Response{Status: types.AgentJobStatusFailed, Error: "install install: boom"},
			validateFunc: func(entries []audit.Entry) {
				s.Empty(entries)
			},
		},
		{
			name: "when the job is another operation, there is no entry",
			req: &job.Request{
				Operation: job.OperationType(job.CategoryBehavior + ".install.get"),
			},
			resp: &job.Response{Status: types.AgentJobStatusCompleted, Data: ran},
			validateFunc: func(entries []audit.Entry) {
				s.Empty(entries)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			c, err := newTrusted(jobmocks.NewMockNATSClient(s.ctrl),
				&client.Options{JobsBucket: "jobs", StreamName: "JOBS"})
			s.Require().NoError(err)
			var entries []audit.Entry
			c.SetAudit(auditLog(s.ctrl, &entries, tc.auditErr))

			client.ExportRecordMigrations(cmp.Or(tc.ctx, context.Background()), c, tc.req, tc.resp)

			tc.validateFunc(entries)
		})
	}
}

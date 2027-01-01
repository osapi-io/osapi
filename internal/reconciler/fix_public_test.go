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
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type fixProvider struct{}

type nameIn struct {
	Name string `json:"name" validate:"required,max=8"`
}

// objectIn is an input with a rule that the controller checks with a lookup.
type objectIn struct {
	Name   string `json:"name"   validate:"required,max=8"`
	Object string `json:"object" validate:"required,install_object"`
}

type nameOut struct {
	Changed bool `json:"changed"`
}

func setName(context.Context, fixProvider, nameIn) (nameOut, error) { return nameOut{}, nil }

// names is the behavior that the fixes of the tests run.
var names = behavior.Define("fixname", "Names",
	behavior.Write("set", setName),
)

type FixPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	jobs  *jobmocks.MockJobClient
	audit *auditmocks.MockWriter
}

func (s *FixPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.jobs = jobmocks.NewMockJobClient(s.ctrl)
	s.audit = auditmocks.NewMockWriter(s.ctrl)
}

func (s *FixPublicTestSuite) TearDownSubTest() {
	validation.RegisterLookup(validation.RuleInstallObject, nil)
	s.ctrl.Finish()
}

// response is the answer of one host to a fix.
func response(
	host string,
	status types.AgentJobStatus,
	msg string,
) *job.Response {
	return &job.Response{
		Hostname: host, Status: status, Error: msg, Data: json.RawMessage(`{"changed":true}`),
	}
}

func (s *FixPublicTestSuite) TestFix() {
	errBoom := errors.New("boom")
	op := job.OperationType("behavior.fixname.set")
	// fixer is the actor of the jobs of the reconciler fixer, which has no token.
	fixer := job.Actor{Kind: job.ActorReconciler, Name: "reconciler:fixer"}
	allowed := reconciler.Define("fixer", "Fixes names.", handle,
		reconciler.Allows(types.Permission("fixname:write")), reconciler.Audits("fixname.set"))
	// undeclared has the permission and does not name the action.
	undeclared := reconciler.Define("fixer", "Fixes names.", handle,
		reconciler.Allows(types.Permission("fixname:write")), reconciler.Audits("fixname.get"))
	refused := reconciler.Define("fixer", "Fixes names.", handle)
	tests := []struct {
		name       string
		request    func() reconciler.Request
		method     string
		target     string
		input      any
		cancel     bool
		setup      func()
		wantErr    []error
		wantNotErr error
		// wantText is a part of the error.
		wantText     string
		validateFunc func(got reconciler.Fixed)
	}{
		{
			name:    "when the host fixes it, the answer has its row and the audit entry is 200",
			method:  "set",
			target:  "web-01",
			input:   nameIn{Name: "web-01"},
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Cond(func(ctx context.Context) bool {
						return job.ActorOf(ctx) == fixer
					}), "web-01", job.CategoryBehavior, op, nameIn{Name: "web-01"}).
					Return("job-1", response("web-01", types.AgentJobStatusCompleted, ""), nil)
				s.expectAudit(http.StatusOK, nil)
			},
			validateFunc: func(got reconciler.Fixed) {
				s.Equal("job-1", got.JobID)
				s.Equal("web-01", got.Results[0]["hostname"])
			},
		},
		{
			name:    "when the input is nil, the fix runs with no validation",
			method:  "set",
			target:  "web-01",
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				s.jobs.EXPECT().Modify(gomock.Any(), "web-01", job.CategoryBehavior, op, nil).
					Return("job-1", response("web-01", types.AgentJobStatusCompleted, ""), nil)
				s.expectAudit(http.StatusOK, nil)
			},
		},
		{
			name:    "when a rule reads what it needs for the target, it gets the target of the fix",
			method:  "set",
			target:  "m-1",
			input:   objectIn{Name: "web-01", Object: "osapi-1.1.0"},
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				validation.RegisterLookup(validation.RuleInstallObject,
					func(_ context.Context, target string, _ validator.FieldLevel) (string, error) {
						return "the object is not for " + target, nil
					})
				s.expectAudit(http.StatusConflict, nil)
			},
			wantErr: []error{
				reconciler.ErrEnded, behavior.ErrInvalid,
			},
			wantText: "object: the object is not for m-1 (rule install_object)",
		},
		{
			name:    "when a rule cannot read what it needs, the key runs again",
			method:  "set",
			target:  "m-1",
			input:   objectIn{Name: "web-01", Object: "osapi-1.1.0"},
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				validation.RegisterLookup(validation.RuleInstallObject,
					func(context.Context, string, validator.FieldLevel) (string, error) {
						return "", errBoom
					})
				s.expectAudit(http.StatusInternalServerError, nil)
			},
			wantErr:    []error{validation.ErrUnread},
			wantNotErr: reconciler.ErrEnded,
		},
		{
			name:    "when the behavior has no such method, the key ends",
			method:  "nosuch",
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup:   func() { s.expectAudit(http.StatusConflict, nil) },
			wantErr: []error{reconciler.ErrEnded},
		},
		{
			name:    "when the request has no reconciler, it is ErrDeps and no audit entry",
			method:  "set",
			request: func() reconciler.Request { return reconciler.Request{Key: "agents.web-01"} },
			setup:   func() {},
			wantErr: []error{reconciler.ErrDeps},
		},
		{
			name:    "when the reconciler does not allow the permission, the key ends",
			method:  "set",
			input:   nameIn{Name: "web-01"},
			request: func() reconciler.Request { return s.request(refused, nil) },
			setup:   func() { s.expectAudit(http.StatusConflict, nil) },
			wantErr: []error{reconciler.ErrEnded, reconciler.ErrNotAllowed},
		},
		{
			name:     "when the reconciler does not name the action in Audits, the key ends before the job",
			method:   "set",
			input:    nameIn{Name: "web-01"},
			request:  func() reconciler.Request { return s.request(undeclared, nil) },
			setup:    func() { s.expectAudit(http.StatusConflict, nil) },
			wantErr:  []error{reconciler.ErrEnded, reconciler.ErrNotDeclared},
			wantText: "reconciler:fixer does not name fixname.set in Audits",
		},
		{
			name:    "when the input breaks its validate tags, the key ends",
			method:  "set",
			input:   nameIn{},
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup:   func() { s.expectAudit(http.StatusConflict, nil) },
			wantErr: []error{reconciler.ErrEnded, behavior.ErrInvalid},
		},
		{
			name:    "when the host does not have the thing, the key ends",
			method:  "set",
			target:  "web-01",
			input:   nameIn{Name: "web-01"},
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "web-01", job.CategoryBehavior, op, gomock.Any()).
					Return("", nil, job.ErrNotFound)
				s.expectAudit(http.StatusConflict, nil)
			},
			wantErr: []error{reconciler.ErrEnded, behavior.ErrNotFound},
		},
		{
			name:    "when the job cannot be sent, it is an error that runs again",
			method:  "set",
			target:  "web-01",
			input:   nameIn{Name: "web-01"},
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "web-01", job.CategoryBehavior, op, gomock.Any()).
					Return("", nil, errBoom)
				s.expectAudit(http.StatusInternalServerError, nil)
			},
			wantErr:    []error{errBoom},
			wantNotErr: reconciler.ErrEnded,
		},
		{
			name:    "when a host fails, it is an error that runs again",
			method:  "set",
			target:  "_all",
			input:   nameIn{Name: "web-01"},
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				s.jobs.EXPECT().
					ModifyBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op, gomock.Any()).
					Return("job-1", map[string]*job.Response{
						"web-01": response("web-01", types.AgentJobStatusFailed, "boom"),
						"web-02": response("web-02", types.AgentJobStatusSkipped, ""),
					}, nil)
				s.expectAudit(http.StatusInternalServerError, nil)
			},
			wantNotErr: reconciler.ErrEnded,
		},
		{
			name:    "when a host skips the method, the key ends",
			method:  "set",
			target:  "web-01",
			input:   nameIn{Name: "web-01"},
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "web-01", job.CategoryBehavior, op, gomock.Any()).
					Return("job-1", response("web-01", types.AgentJobStatusSkipped, ""), nil)
				s.expectAudit(http.StatusConflict, nil)
			},
			wantErr: []error{reconciler.ErrEnded},
		},
		{
			name:    "when the change of a host is pending, it is ErrPending and the audit entry is 202",
			method:  "set",
			target:  "web-01",
			input:   nameIn{Name: "web-01"},
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "web-01", job.CategoryBehavior, op, gomock.Any()).
					Return("job-1", response("web-01", types.AgentJobStatusPending, ""), nil)
				s.expectAudit(http.StatusAccepted, nil)
			},
			wantErr: []error{reconciler.ErrPending},
		},
		{
			name:    "when the reconcile ends during the fix, its audit entry is still written",
			method:  "set",
			target:  "web-01",
			input:   nameIn{Name: "web-01"},
			cancel:  true,
			request: func() reconciler.Request { return s.request(allowed, nil) },
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "web-01", job.CategoryBehavior, op, gomock.Any()).
					Return("job-1", response("web-01", types.AgentJobStatusCompleted, ""), nil)
				s.expectAudit(http.StatusOK, nil)
			},
		},
		{
			name:   "when the audit entry cannot be written, the fix still succeeds",
			method: "set",
			target: "web-01",
			input:  nameIn{Name: "web-01"},
			request: func() reconciler.Request {
				return s.request(allowed, slog.New(slog.DiscardHandler))
			},
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "web-01", job.CategoryBehavior, op, gomock.Any()).
					Return("job-1", response("web-01", types.AgentJobStatusCompleted, ""), nil)
				s.expectAudit(http.StatusOK, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				// The job client is a mock: it answers on an ended ctx.
				cancel()
			}

			got, err := reconciler.Fix(
				ctx,
				tc.request(),
				names,
				tc.method,
				tc.target,
				tc.input,
			)

			for _, want := range tc.wantErr {
				s.ErrorIs(err, want)
			}
			if tc.wantNotErr != nil {
				s.Error(err)
				s.NotErrorIs(err, tc.wantNotErr)
			}
			if tc.wantText != "" {
				s.ErrorContains(err, tc.wantText)
			}
			if len(tc.wantErr) == 0 && tc.wantNotErr == nil {
				s.NoError(err)
			}
			if tc.validateFunc != nil {
				tc.validateFunc(got)
			}
		})
	}
}

// request is a request of agents.web-01 for def, with the mocks.
func (s *FixPublicTestSuite) request(
	def *reconciler.Definition,
	log *slog.Logger,
) reconciler.Request {
	return reconciler.NewRequest("agents.web-01", def, s.jobs, s.audit, log)
}

// expectAudit expects one audit entry of the reconciler with code, and
// answers err.
func (s *FixPublicTestSuite) expectAudit(
	code int,
	err error,
) {
	s.audit.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, e audit.Entry) error {
			s.NoError(ctx.Err())
			s.Equal(audit.ActorReconciler, e.Actor)
			s.Equal("reconciler:fixer", e.User)
			s.Equal(code, e.ResponseCode)

			return err
		})
}

func TestFixPublicTestSuite(t *testing.T) {
	suite.Run(t, new(FixPublicTestSuite))
}

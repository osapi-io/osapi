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
package job_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	_ "github.com/osapi-io/osapi/internal/behaviors/command"
	_ "github.com/osapi-io/osapi/internal/behaviors/container/docker"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	jobgroup "github.com/osapi-io/osapi/internal/controller/endpoints/job"
	"github.com/osapi-io/osapi/internal/controller/endpoints/job/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/job/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	jobID    = "550e8400-e29b-41d4-a716-446655440000"
	newJobID = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
)

// signingKey signs every token a case sends.
var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-job-group"}

var when = time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

// queued is a job with each field the list and the get read.
func queued() *job.QueuedJob {
	return &job.QueuedJob{
		ID: jobID, Status: "completed", Created: "2026-11-17T08:00:00Z",
		Operation: map[string]any{
			"type": "user.create",
			"data": map[string]any{"name": "ops", "password": "hunter2"},
		},
		Result:    json.RawMessage(`{"ok":true}`),
		Changed:   ptr(true),
		Hostname:  "web-01",
		UpdatedAt: "2026-11-17T08:00:01Z",
	}
}

// execJob is a job for target whose operation needs command:execute.
func execJob(
	target string,
) *job.QueuedJob {
	return &job.QueuedJob{
		ID: jobID, Target: target, Status: "failed",
		Operation: map[string]any{
			"type": "behavior.command.exec",
			"data": map[string]any{"command": "uptime"},
		},
	}
}

// helloJob registers the behavior acme.hello of an extension for the row,
// and gives its job, and the deny list denials, or err when it does not
// read.
func (s *MethodsPublicTestSuite) helloJob(
	err error,
	denials []types.ExtensionDenial,
) {
	behavior.Register(behavior.Define("acme.hello", "An extension's behavior",
		behavior.Node, behavior.Read("get", readHello)))
	s.T().Cleanup(func() { behavior.Unregister("acme.hello") })
	qj := execJob("web-01")
	qj.Operation["type"] = "behavior.acme.hello.get"
	s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
	s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(denials, err)
}

// readHello is the read of the behavior of an extension in a test.
func readHello(
	_ context.Context,
	_ struct{},
	_ struct{},
) (struct{}, error) {
	return struct{}{}, nil
}

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	jobs *mocks.MockJobs
}

func (s *MethodsPublicTestSuite) SetupSuite() {
	validation.RegisterTargetValidator(func(_ context.Context) ([]validation.AgentTarget, error) {
		return []validation.AgentTarget{
			{Hostname: "web-01", Labels: map[string]string{"group": "web"}},
		}, nil
	})
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.jobs = mocks.NewMockJobs(s.ctrl)
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *MethodsPublicTestSuite) deps() jobgroup.Deps {
	return jobgroup.Deps{Jobs: s.jobs, Hostnames: func(context.Context) map[string]string {
		return map[string]string{"d530664edc1c431e": "web-01"}
	}}
}

// TestSpecStatuses: the spec has an enum for the status of a job and for the
// status of a job on a host, so a client checks a value when it compiles.
func (s *MethodsPublicTestSuite) TestSpecStatuses() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the status of a job and of a job on a host are enums of their own values",
			validateFunc: func() {
				doc, err := endpoint.OpenAPI(endpoint.Lookup(jobgroup.Group.Name()))
				s.Require().NoError(err)

				job := doc.Components.Schemas["JobStatus"].Value.Enum
				s.Contains(job, string(types.JobStatusSkipped))
				s.NotContains(job, string(types.AgentJobStatusTimeout))
				host := doc.Components.Schemas["AgentJobStatus"].Value.Enum
				s.Contains(host, string(types.AgentJobStatusTimeout))
				s.NotContains(host, string(types.JobStatusPartialFailure))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		in           jobgroup.ListInput
		scope        []string
		setup        func()
		validateFunc func(jobgroup.ListJobsResponse, error)
	}{
		{
			name: "when the caller gives no limit, it reads the default page and masks secrets",
			setup: func() {
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatus(""), false, 10, 0, gomock.Nil()).
					Return(&client.ListJobsResult{
						Jobs: []*job.QueuedJob{
							queued(),
							{ID: newJobID, Status: "submitted"},
						},
						TotalCount:   42,
						StatusCounts: map[types.JobStatus]int{"completed": 41, "submitted": 1},
					}, nil)
			},
			validateFunc: func(got jobgroup.ListJobsResponse, err error) {
				s.Require().NoError(err)
				s.Equal(42, got.TotalItems)
				s.Equal(41, got.StatusCounts["completed"])
				s.Require().Len(got.Items, 2)
				first := got.Items[0]
				s.Equal(jobID, first.ID)
				s.Equal("web-01", first.Hostname)
				s.Equal(
					"web-01",
					first.Target,
					"a job with no stored target has the host that answered",
				)
				s.Equal(map[string]any{"ok": true}, first.Result)
				s.Equal(ptr(true), first.Changed)
				data, _ := first.Operation.Data.(map[string]any)
				s.NotEqual("hunter2", data["password"])
				s.Nil(got.Items[1].Result)
				s.Nil(got.Items[1].Operation)
			},
		},
		{
			name: "when a job ran command exec, its arguments are their length and their SHA-256",
			setup: func() {
				j := queued()
				j.Operation = map[string]any{
					"type": "behavior.command.exec",
					"data": map[string]any{"command": "curl", "args": []any{"marker"}},
				}
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatus(""), false, 10, 0, gomock.Nil()).
					Return(&client.ListJobsResult{Jobs: []*job.QueuedJob{j}, TotalCount: 1}, nil)
			},
			validateFunc: func(got jobgroup.ListJobsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				data, _ := got.Items[0].Operation.Data.(map[string]any)
				s.Equal("curl", data["command"])
				s.Equal("(10 bytes, sha256 "+
					"cafd8c2aed7df1215aba869a0ae5b6f06b9b8f354aa09461fbe8433ac3f84c7a)",
					data["args"])
				body, err := json.Marshal(got)
				s.Require().NoError(err)
				s.NotContains(string(body), "marker")
			},
		},
		{
			name: "when the caller gives a status, a limit and an offset, it reads that page",
			in:   jobgroup.ListInput{Status: "failed", Limit: 3, Offset: 6},
			setup: func() {
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatusFailed, false, 3, 6, gomock.Nil()).
					Return(&client.ListJobsResult{}, nil)
			},
			validateFunc: func(got jobgroup.ListJobsResponse, err error) {
				s.Require().NoError(err)
				s.Empty(got.Items)
			},
		},
		{
			name: "when the job client fails, the caller gets a message without its error",
			setup: func() {
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatus(""), false, 10, 0, gomock.Nil()).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ jobgroup.ListJobsResponse, err error) {
				s.EqualError(err, "failed to list jobs")
			},
		},
		{
			name:  "when the token is scoped, the job client keeps only the jobs in its scope",
			scope: []string{"group:web"},
			setup: func() {
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatus(""), false, 10, 0, gomock.Not(gomock.Nil())).
					DoAndReturn(func(
						_ context.Context, _ types.JobStatus, _ bool, _ int, _ int, keep func(string) bool,
					) (*client.ListJobsResult, error) {
						s.True(keep("group:web.dev"))
						s.True(keep("web-01"), "a host whose agent has a label in the scope")
						s.False(keep("group:db"))
						s.False(keep("_all"))
						s.False(keep("_any"))
						s.False(keep(""), "a job with no stored target")

						return &client.ListJobsResult{TotalCount: 1}, nil
					})
			},
			validateFunc: func(got jobgroup.ListJobsResponse, err error) {
				s.Require().NoError(err)
				s.Equal(1, got.TotalItems)
			},
		},
		{
			name: "when the caller asks for the writes, the job client lists only the writes",
			in:   jobgroup.ListInput{Writes: true},
			setup: func() {
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatus(""), true, 10, 0, gomock.Nil()).
					Return(&client.ListJobsResult{TotalCount: 2}, nil)
			},
			validateFunc: func(got jobgroup.ListJobsResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
			},
		},
		{
			name: "when the result of a job is not JSON, it is an error",
			setup: func() {
				j := queued()
				j.Result = json.RawMessage(`{`)
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatus(""), false, 10, 0, gomock.Nil()).
					Return(&client.ListJobsResult{Jobs: []*job.QueuedJob{j}, TotalCount: 1}, nil)
			},
			validateFunc: func(_ jobgroup.ListJobsResponse, err error) {
				s.EqualError(err, "failed to read the result of job "+jobID)
			},
		},
		{
			name: "when a job has hosts that are done, the item has the two counts",
			setup: func() {
				j := queued()
				j.HostsDone, j.HostsExpected = 2, 3
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatus(""), false, 10, 0, gomock.Nil()).
					Return(&client.ListJobsResult{Jobs: []*job.QueuedJob{j}, TotalCount: 1}, nil)
			},
			validateFunc: func(got jobgroup.ListJobsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal(2, got.Items[0].HostsDone)
				s.Equal(3, got.Items[0].HostsExpected)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			// The input as the route decodes it, with the default of each field.
			_, ok := server.Defaults(&tc.in)
			s.Require().True(ok)
			tc.validateFunc(jobgroup.List(ctx, s.deps(), tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		scope        []string
		setup        func()
		validateFunc func(jobgroup.DetailResponse, error)
	}{
		{
			name: "when the job is a broadcast, it has each agent's answer, state and the timeline",
			setup: func() {
				qj := queued()
				qj.Responses = map[string]job.Response{
					"web-01": {
						Status: types.AgentJobStatusCompleted, Hostname: "web-01",
						Data: json.RawMessage(`{"uptime":5}`), Changed: ptr(false),
					},
					"web-02": {
						Status: types.AgentJobStatusFailed, Hostname: "web-02", Error: "boom",
						Steps: []types.Step{
							{
								Behavior: "netconfig",
								Method:   "update",
								Changed:  ptr(true),
								Steps: []types.Step{
									{Behavior: "managedfile", Method: "update", Error: "boom"},
								},
							},
						},
					},
				}
				// The states are by machine ID: m-9 sorts last, but its
				// hostname sorts first.
				qj.AgentStates = map[string]job.AgentState{
					"m-9": {Hostname: "web-01", Status: "completed", Duration: "1.2s"},
					"m-2": {Hostname: "web-02", Status: "failed", Error: "boom"},
				}
				qj.Timeline = []job.TimelineEvent{
					{Timestamp: when, Event: "submitted", Hostname: "_all", Message: "sent"},
					{Timestamp: when, Event: "failed", Hostname: "web-02", Error: "boom"},
				}
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(got jobgroup.DetailResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Responses, 2, "a list, sorted by hostname")
				s.Equal("web-01", got.Responses[0].Hostname)
				s.Equal(map[string]any{"uptime": float64(5)}, got.Responses[0].Data)
				s.Equal(ptr(false), got.Responses[0].Changed)
				s.Equal("web-02", got.Responses[1].Hostname)
				s.Equal("boom", got.Responses[1].Error)
				s.Nil(got.Responses[1].Data)
				s.Nil(got.Responses[0].Steps, "a method that called no other behavior")
				s.Len(got.Responses[1].Steps, 1)
				s.Equal(
					[]string{"web-02: netconfig update (changed) → managedfile update (failed)"},
					got.Chain,
					"one line for each host whose method called other behaviors",
				)
				s.Require().Len(got.AgentStates, 2)
				s.Equal(
					jobgroup.AgentState{Hostname: "web-01", Status: "completed", Duration: "1.2s"},
					got.AgentStates[0],
				)
				s.Equal("boom", got.AgentStates[1].Error)
				s.Require().Len(got.Timeline, 2)
				s.Equal("2026-11-17T08:00:00Z", got.Timeline[0].Timestamp)
				s.Equal("boom", got.Timeline[1].Error)
			},
		},
		{
			name: "when the result of the job is not JSON, it is an error",
			setup: func() {
				qj := queued()
				qj.Result = json.RawMessage(`{`)
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(_ jobgroup.DetailResponse, err error) {
				s.EqualError(err, "failed to read the result of job "+jobID)
			},
		},
		{
			name: "when the answer of an agent is not JSON, it is an error",
			setup: func() {
				qj := queued()
				qj.Responses = map[string]job.Response{
					"web-01": {Hostname: "web-01", Data: json.RawMessage(`{`)},
				}
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(_ jobgroup.DetailResponse, err error) {
				s.EqualError(err, "failed to read the response of web-01 to job "+jobID)
			},
		},
		{
			name: "when the job ran a behavior, its operation is in words",
			setup: func() {
				qj := queued()
				qj.Operation = map[string]any{"type": "behavior.pending.list"}
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(got jobgroup.DetailResponse, err error) {
				s.Require().NoError(err)
				s.Equal("behavior.pending.list", got.Operation.Type)
				s.Equal("pending · list", got.Operation.Words)
			},
		},
		{
			name: "when the job ran command shell, its answer holds no part of the command",
			setup: func() {
				qj := queued()
				qj.Operation = map[string]any{
					"type": "behavior.command.shell",
					"data": map[string]any{"command": "echo marker", "cwd": "/tmp"},
				}
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(got jobgroup.DetailResponse, err error) {
				s.Require().NoError(err)
				data, _ := got.Operation.Data.(map[string]any)
				s.Equal("/tmp", data["cwd"])
				s.Equal("(11 bytes, sha256 "+
					"d08e644fd55ce07ba6e7b030e5cdd5181ec48150a490dd6af8231825beebcaae)",
					data["command"])
				body, err := json.Marshal(got)
				s.Require().NoError(err)
				s.NotContains(string(body), "marker")
			},
		},
		{
			name: "when the job ran docker exec, its answer holds no part of the command",
			setup: func() {
				qj := queued()
				qj.Operation = map[string]any{
					"type": "behavior.docker.exec",
					"data": map[string]any{
						"name": "web", "command": []any{"sh", "-c", "echo marker"},
					},
				}
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(got jobgroup.DetailResponse, err error) {
				s.Require().NoError(err)
				data, _ := got.Operation.Data.(map[string]any)
				s.Equal("web", data["name"])
				s.Contains(data["command"], "sha256")
				body, err := json.Marshal(got)
				s.Require().NoError(err)
				s.NotContains(string(body), "marker")
			},
		},
		{
			name: "when the target is a machine ID, it has its hostname",
			setup: func() {
				qj := queued()
				qj.Target = "d530664edc1c431e"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(got jobgroup.DetailResponse, err error) {
				s.Require().NoError(err)
				s.Equal("d530664edc1c431e", got.Target)
				s.Equal("web-01", got.TargetHost)
			},
		},
		{
			name: "when a dead letter carries the job, it is a dead letter",
			setup: func() {
				qj := queued()
				qj.Status = types.JobStatusSubmitted
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), gomock.Any(), gomock.Any()).
					Return([]job.DeadLetter{{Seq: 2, JobID: "other"}, {Seq: 1, JobID: jobID}}, 2, nil)
			},
			validateFunc: func(got jobgroup.DetailResponse, err error) {
				s.Require().NoError(err)
				s.True(got.DeadLetter)
			},
		},
		{
			name: "when the dead letters cannot be read, it is an error",
			setup: func() {
				qj := queued()
				qj.Status = types.JobStatusFailed
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, 0, errors.New("nats down"))
			},
			validateFunc: func(_ jobgroup.DetailResponse, err error) {
				s.Error(err)
			},
		},
		{
			name: "when the job has no agents and no timeline, those fields are absent",
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(queued(), nil)
			},
			validateFunc: func(got jobgroup.DetailResponse, err error) {
				s.Require().NoError(err)
				s.Nil(got.Responses)
				s.Nil(got.AgentStates)
				s.Nil(got.Timeline)
			},
		},
		{
			name: "when the job is not there, it is ErrNotFound and names the ID",
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(_ jobgroup.DetailResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotFound)
				s.ErrorContains(err, jobID)
			},
		},
		{
			name: "when the job client fails, the caller gets a message without its error",
			setup: func() {
				s.jobs.EXPECT().
					GetJobStatus(gomock.Any(), jobID).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ jobgroup.DetailResponse, err error) {
				s.EqualError(err, "failed to get job")
			},
		},
		{
			name:  "when a scoped token gets a job in its scope, it is the job",
			scope: []string{"group:web"},
			setup: func() {
				qj := queued()
				qj.Target = "group:web.dev"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(got jobgroup.DetailResponse, err error) {
				s.Require().NoError(err)
				s.Equal("group:web.dev", got.Target)
			},
		},
		{
			name:  "when a scoped token gets a job outside its scope, it is ErrNotFound",
			scope: []string{"group:web"},
			setup: func() {
				qj := queued()
				qj.Target = "group:db"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(_ jobgroup.DetailResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotFound)
			},
		},
		{
			name:  "when a scoped token gets a job sent to _all, it is ErrNotFound",
			scope: []string{"group:web"},
			setup: func() {
				qj := queued()
				qj.Target = "_all"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(_ jobgroup.DetailResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotFound)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			// A row that reads no dead letter of its own finds none.
			s.jobs.EXPECT().ListDeadLetters(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, 0, nil).AnyTimes()
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			tc.validateFunc(
				jobgroup.Get(ctx, s.deps(), jobgroup.GetInput{ID: jobID}),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestDelete() {
	tests := []struct {
		name         string
		scope        []string
		setup        func()
		validateFunc func(error)
	}{
		{
			name:         "when the job is there, it goes",
			setup:        func() { s.jobs.EXPECT().DeleteJob(gomock.Any(), jobID).Return(nil) },
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name: "when the job is not there, it is ErrNotFound",
			setup: func() {
				s.jobs.EXPECT().DeleteJob(gomock.Any(), jobID).Return(job.ErrNotFound)
			},
			validateFunc: func(err error) { s.ErrorIs(err, jobgroup.ErrNotFound) },
		},
		{
			name: "when the job client fails, the caller gets a message without its error",
			setup: func() {
				s.jobs.EXPECT().DeleteJob(gomock.Any(), jobID).Return(errors.New("nats: timeout"))
			},
			validateFunc: func(err error) { s.EqualError(err, "failed to delete job") },
		},
		{
			name:  "when a scoped token deletes a job in its scope, it goes",
			scope: []string{"group:web"},
			setup: func() {
				qj := queued()
				qj.Target = "group:web"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
				s.jobs.EXPECT().DeleteJob(gomock.Any(), jobID).Return(nil)
			},
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:  "when a scoped token deletes a job outside its scope, it is ErrNotFound",
			scope: []string{"group:web"},
			setup: func() {
				qj := queued()
				qj.Target = "_all"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(err error) { s.ErrorIs(err, jobgroup.ErrNotFound) },
		},
		{
			name:  "when a scoped token deletes a job that is not there, it is ErrNotFound",
			scope: []string{"group:web"},
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(err error) { s.ErrorIs(err, jobgroup.ErrNotFound) },
		},
		{
			name:  "when a scoped token deletes and the job client fails, it is a message without its error",
			scope: []string{"group:web"},
			setup: func() {
				s.jobs.EXPECT().
					GetJobStatus(gomock.Any(), jobID).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(err error) { s.EqualError(err, "failed to get job") },
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			_, err := jobgroup.Delete(
				authtoken.WithTargets(context.Background(), tc.scope),
				s.deps(),
				jobgroup.DeleteInput{ID: jobID},
			)
			tc.validateFunc(err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestRetry() {
	tests := []struct {
		name   string
		target string
		scope  []string
		role   types.Role
		// extra are permissions that the token has past its role.
		extra        []authtoken.Permission
		setup        func()
		validateFunc func(jobgroup.CreateJobResponse, error)
	}{
		{
			name: "when a person disabled the extension of the job, it is ErrDisabled with who " +
				"and why",
			target: "web-01",
			extra:  []authtoken.Permission{"acme.hello:read"},
			setup: func() {
				s.helloJob(nil, []types.ExtensionDenial{{
					Name: "acme.hello", Reason: "a bug", By: "alice",
					At: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC),
				}})
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrDisabled)
				s.ErrorContains(err, "job "+jobID+": the extension acme.hello is disabled in the "+
					"fleet, by alice at 2026-12-27T10:00:00Z: a bug")
			},
		},
		{
			name:   "when the deny list does not read, the job of an extension is not sent",
			target: "web-01",
			extra:  []authtoken.Permission{"acme.hello:read"},
			setup:  func() { s.helloJob(errors.New("nats: timeout"), nil) },
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				var internal *endpoint.InternalError
				s.ErrorAs(err, &internal)
			},
		},
		{
			name:   "when the extension of the job is not disabled, the job is sent",
			target: "web-01",
			extra:  []authtoken.Permission{"acme.hello:read"},
			setup: func() {
				s.helloJob(nil, nil)
				s.jobs.EXPECT().RetryJob(gomock.Any(), jobID, "web-01").
					Return(&client.CreateJobResult{JobID: newJobID}, nil)
			},
			validateFunc: func(got jobgroup.CreateJobResponse, err error) {
				s.Require().NoError(err)
				s.Equal(newJobID, got.JobID)
			},
		},
		{
			name:  "when a scoped token retries without a target, it is ErrOutOfScope",
			scope: []string{"group:web"},
			setup: func() {},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrOutOfScope)
				s.ErrorContains(err, "_any")
			},
		},
		{
			name:   "when a scoped token retries to a target outside its scope, it is ErrOutOfScope",
			target: "group:db",
			scope:  []string{"group:web"},
			setup:  func() {},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrOutOfScope)
			},
		},
		{
			name:   "when a scoped token retries to a target in its scope, the job is sent",
			target: "group:web.dev",
			scope:  []string{"group:web"},
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("group:web"), nil)
				s.jobs.EXPECT().
					RetryJob(gomock.Any(), jobID, "group:web.dev").
					Return(&client.CreateJobResult{JobID: newJobID}, nil)
			},
			validateFunc: func(got jobgroup.CreateJobResponse, err error) {
				s.Require().NoError(err)
				s.Equal(newJobID, got.JobID)
			},
		},
		{
			name:   "when a scoped token retries a job outside its scope, it is ErrNotFound",
			target: "group:web.dev",
			scope:  []string{"group:web"},
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("group:db"), nil)
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotFound)
			},
		},
		{
			name:   "when an admin retries the job, it answers the new job",
			target: "web-01",
			role:   types.RoleAdmin,
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("web-01"), nil)
				s.jobs.EXPECT().
					RetryJob(gomock.Any(), jobID, "web-01").
					Return(&client.CreateJobResult{
						JobID:     newJobID,
						Status:    "submitted",
						Revision:  7,
						Timestamp: "2026-11-17T08:00:00Z",
					}, nil)
			},
			validateFunc: func(got jobgroup.CreateJobResponse, err error) {
				s.Require().NoError(err)
				s.Equal(jobgroup.CreateJobResponse{
					JobID:     newJobID,
					Status:    "submitted",
					Revision:  7,
					Timestamp: "2026-11-17T08:00:00Z",
				}, got)
			},
		},
		{
			name:   "when an operator retries a command, which it may not send, it is ErrNotPermitted",
			target: "web-01",
			role:   types.RoleOperator,
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("web-01"), nil)
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotPermitted)
				s.ErrorContains(err, "command:execute")
			},
		},
		{
			name:   "when an operator retries a read, which it may send, the job is sent",
			target: "web-01",
			role:   types.RoleOperator,
			setup: func() {
				qj := execJob("web-01")
				qj.Operation["type"] = "behavior.docker.list"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
				s.jobs.EXPECT().
					RetryJob(gomock.Any(), jobID, "web-01").
					Return(&client.CreateJobResult{JobID: newJobID}, nil)
			},
			validateFunc: func(got jobgroup.CreateJobResponse, err error) {
				s.Require().NoError(err)
				s.Equal(newJobID, got.JobID)
			},
		},
		{
			name:   "when the behavior is an extension's vendor.name, its method is found and needs its permission",
			target: "web-01",
			role:   types.RoleAdmin,
			setup: func() {
				// The behavior of an extension is in the registry of this row
				// only: the other tests see the built-ins.
				behavior.Register(behavior.Define("acme.hello", "An extension's behavior",
					behavior.Node, behavior.Read("get", readHello)))
				s.T().Cleanup(func() { behavior.Unregister("acme.hello") })
				qj := execJob("web-01")
				qj.Operation["type"] = "behavior.acme.hello.get"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotPermitted)
				s.ErrorContains(err, "which needs acme.hello:read")
			},
		},
		{
			name: "when the operation is of no method of its behavior, it is ErrNotPermitted",
			setup: func() {
				qj := execJob("_any")
				qj.Operation["type"] = "behavior.command.nothing"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotPermitted)
				s.ErrorContains(err, "behavior.command.nothing")
			},
		},
		{
			name: "when the operation is of no registered behavior, it is ErrNotPermitted",
			setup: func() {
				qj := execJob("_any")
				qj.Operation["type"] = "behavior.nothing.exec"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotPermitted)
			},
		},
		{
			name: "when the operation is of no behavior, it is ErrNotPermitted",
			setup: func() {
				qj := execJob("_any")
				qj.Operation["type"] = "command.exec"
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotPermitted)
			},
		},
		{
			name: "when the operation has no type, it is ErrNotPermitted",
			setup: func() {
				qj := execJob("_any")
				delete(qj.Operation, "type")
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(qj, nil)
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotPermitted)
			},
		},
		{
			name: "when the job is not there, it is ErrNotFound",
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(nil, job.ErrNotFound)
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotFound)
			},
		},
		{
			name: "when the job cannot be read, the caller gets a message without its error",
			setup: func() {
				s.jobs.EXPECT().
					GetJobStatus(gomock.Any(), jobID).
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.EqualError(err, "failed to get job")
			},
		},
		{
			name: "when the job is gone by the retry, it is ErrNotFound",
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("_any"), nil)
				s.jobs.EXPECT().RetryJob(gomock.Any(), jobID, "").Return(nil, job.ErrNotFound)
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrNotFound)
			},
		},
		{
			name: "when the job holds sealed secrets, it is ErrSealed",
			setup: func() {
				sealed := execJob("_any")
				sealed.Operation["sealed_keys"] = map[string]any{"m-1": "key"}
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(sealed, nil)
				s.jobs.EXPECT().
					RetryJob(gomock.Any(), jobID, "").
					Return(nil, fmt.Errorf("job %s: %w", jobID, job.ErrSealedJob))
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.ErrorIs(err, jobgroup.ErrSealed)
				s.ErrorContains(err, "send the request again")
			},
		},
		{
			name: "when the job client fails, the caller gets a message without its error",
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("_any"), nil)
				s.jobs.EXPECT().
					RetryJob(gomock.Any(), jobID, "").
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ jobgroup.CreateJobResponse, err error) {
				s.EqualError(err, "failed to retry job")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			perms, _ := authtoken.RolePermissions(cmp.Or(tc.role, types.RoleAdmin))
			granted := map[authtoken.Permission]bool{}
			for _, p := range append(perms, tc.extra...) {
				granted[p] = true
			}
			ctx := authtoken.WithPermissions(
				authtoken.WithTargets(context.Background(), tc.scope), granted)
			tc.validateFunc(jobgroup.Retry(ctx, s.deps(), jobgroup.RetryInput{
				ID: jobID, Body: jobgroup.RetryJobRequest{TargetHostname: tc.target},
			}))
		})
	}
}

func token(
	perms ...string,
) string {
	t, _ := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, nil)

	return t
}

// scopedToken is a token with perms that may act only on targets.
func scopedToken(
	targets []string,
	perms ...string,
) string {
	t, _ := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, targets)

	return t
}

// TestRoutes runs requests through the generated routes, with the auth, the
// decoding, the validation and the status mapping of the endpoint runtime.
func (s *MethodsPublicTestSuite) TestDeadLetters() {
	dls := []job.DeadLetter{
		{Seq: 3, JobID: "job-web", Deliveries: 5, Consumer: "jobs-agent"},
		{Seq: 2, JobID: "job-db", Deliveries: 5},
		{Seq: 1, Deliveries: 5},
	}
	jobs := func() {
		s.jobs.EXPECT().GetJobStatus(gomock.Any(), "job-web").Return(&job.QueuedJob{
			ID: "job-web", Target: "web-01", Error: "agent did not answer",
			Operation: map[string]interface{}{"type": "node.hostname.get"},
		}, nil).AnyTimes()
		s.jobs.EXPECT().GetJobStatus(gomock.Any(), "job-db").
			Return(nil, job.ErrNotFound).AnyTimes()
	}
	tests := []struct {
		name         string
		in           jobgroup.DeadLetterListInput
		scope        []string
		setup        func()
		validateFunc func(jobgroup.DeadLetterList, error)
	}{
		{
			name: "each dead letter, with its job when the job is there",
			setup: func() {
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 20, 0).Return(dls, 654, nil)
				jobs()
			},
			validateFunc: func(got jobgroup.DeadLetterList, err error) {
				s.Require().NoError(err)
				s.Equal(654, got.TotalItems)
				s.Require().Len(got.Items, 3)
				s.Equal("web-01", got.Items[0].Target)
				s.Equal("node.hostname.get", got.Items[0].Operation.Type)
				s.Equal("agent did not answer", got.Items[0].Error)
				s.Empty(got.Items[1].Target, "a job that is gone leaves its fields empty")
				s.Empty(got.Items[2].JobID)
			},
		},
		{
			name: "a dead letter with a record has the job of its record, and the status " +
				"of the job while the store has it",
			setup: func() {
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 20, 0).Return([]job.DeadLetter{
					{Seq: 2, JobID: "job-web", Record: &job.DeadLetterRecord{
						JobID: "job-web", Target: "_any", Operation: "behavior.hostname.update",
						Error: "boom",
					}},
					{Seq: 1, JobID: "job-db", Record: &job.DeadLetterRecord{JobID: "job-db"}},
				}, 2, nil)
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "job-web").Return(&job.QueuedJob{
					ID: "job-web", Status: types.JobStatusSubmitted, Target: "web-01",
					Operation: map[string]interface{}{"type": "node.hostname.get"},
				}, nil)
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "job-db").
					Return(nil, job.ErrNotFound)
			},
			validateFunc: func(got jobgroup.DeadLetterList, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 2)
				s.Equal("_any", got.Items[0].Target)
				s.Equal(&jobgroup.Operation{
					Type: "behavior.hostname.update", Words: "hostname · update",
				}, got.Items[0].Operation)
				s.Equal("boom", got.Items[0].Error)
				s.Equal(types.JobStatusSubmitted, got.Items[0].JobStatus)
				s.Equal("job-db", got.Items[1].JobID)
				s.Nil(got.Items[1].Operation)
				s.Empty(got.Items[1].JobStatus)
			},
		},
		{
			name: "an offset reads the page after it",
			in:   jobgroup.DeadLetterListInput{Limit: 2, Offset: 1},
			setup: func() {
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 2, 1).Return(dls[1:], 3, nil)
				jobs()
			},
			validateFunc: func(got jobgroup.DeadLetterList, err error) {
				s.Require().NoError(err)
				s.Equal(3, got.TotalItems)
				s.Require().Len(got.Items, 2)
				s.Equal(uint64(2), got.Items[0].Seq)
			},
		},
		{
			name:  "a scoped token pages its own dead letters with the offset",
			in:    jobgroup.DeadLetterListInput{Limit: 1, Offset: 1},
			scope: []string{"web-01"},
			setup: func() {
				two := []job.DeadLetter{
					{Seq: 5, JobID: "job-web", Deliveries: 5},
					{Seq: 4, JobID: "job-db", Deliveries: 5},
					{Seq: 3, JobID: "job-web", Deliveries: 5},
				}
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 1, 0).Return(two[:1], 3, nil)
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 3, 0).Return(two, 3, nil)
				jobs()
			},
			validateFunc: func(got jobgroup.DeadLetterList, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Require().Len(got.Items, 1)
				s.Equal(uint64(3), got.Items[0].Seq)
			},
		},
		{
			name:  "a scoped token's offset past its own is an empty page",
			in:    jobgroup.DeadLetterListInput{Limit: 1, Offset: 5},
			scope: []string{"web-01"},
			setup: func() {
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 1, 0).Return(dls[:1], 3, nil)
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 3, 0).Return(dls, 3, nil)
				jobs()
			},
			validateFunc: func(got jobgroup.DeadLetterList, err error) {
				s.Require().NoError(err)
				s.Equal(1, got.TotalItems)
				s.Empty(got.Items)
			},
		},
		{
			name:  "a scoped token sees only the dead letters of its targets",
			in:    jobgroup.DeadLetterListInput{Limit: 5},
			scope: []string{"web-01"},
			setup: func() {
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 5, 0).Return(dls, 3, nil)
				jobs()
			},
			validateFunc: func(got jobgroup.DeadLetterList, err error) {
				s.Require().NoError(err)
				s.Equal(1, got.TotalItems, "the total counts only what the token sees")
				s.Require().Len(got.Items, 1)
				s.Equal("job-web", got.Items[0].JobID)
			},
		},
		{
			name:  "a scoped token reads past the newest limit to find its own",
			in:    jobgroup.DeadLetterListInput{Limit: 1},
			scope: []string{"web-01"},
			setup: func() {
				newest := job.DeadLetter{Seq: 4, JobID: "job-db", Deliveries: 5}
				all := append([]job.DeadLetter{newest}, dls...)
				gomock.InOrder(
					s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 1, 0).Return(all[:1], 4, nil),
					s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 4, 0).Return(all, 4, nil),
				)
				jobs()
			},
			validateFunc: func(got jobgroup.DeadLetterList, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal("job-web", got.Items[0].JobID)
			},
		},
		{
			name:  "a scoped token keeps only the newest limit of its own",
			in:    jobgroup.DeadLetterListInput{Limit: 1},
			scope: []string{"web-01"},
			setup: func() {
				two := []job.DeadLetter{
					{Seq: 5, JobID: "job-web", Deliveries: 5},
					{Seq: 4, JobID: "job-web", Deliveries: 5},
				}
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 1, 0).Return(two[:1], 2, nil)
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 2, 0).Return(two, 2, nil)
				jobs()
			},
			validateFunc: func(got jobgroup.DeadLetterList, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Require().Len(got.Items, 1)
				s.Equal(uint64(5), got.Items[0].Seq)
			},
		},
		{
			name:  "a scoped token's second read that fails is a 500",
			in:    jobgroup.DeadLetterListInput{Limit: 1},
			scope: []string{"web-01"},
			setup: func() {
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 1, 0).Return(dls[:1], 3, nil)
				s.jobs.EXPECT().
					ListDeadLetters(gomock.Any(), 3, 0).
					Return(nil, 0, errors.New("nats down"))
			},
			validateFunc: func(_ jobgroup.DeadLetterList, err error) {
				s.ErrorContains(err, "failed to list the dead letters")
			},
		},
		{
			name: "a job store that does not answer is a 500, not a job that is gone",
			setup: func() {
				s.jobs.EXPECT().ListDeadLetters(gomock.Any(), 20, 0).Return(dls[1:2], 1, nil)
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "job-db").
					Return(nil, errors.New("nats down"))
			},
			validateFunc: func(_ jobgroup.DeadLetterList, err error) {
				s.ErrorContains(err, "failed to list the dead letters")
			},
		},
		{
			name: "a stream that cannot be read is a 500",
			setup: func() {
				s.jobs.EXPECT().
					ListDeadLetters(gomock.Any(), 20, 0).
					Return(nil, 0, errors.New("nats down"))
			},
			validateFunc: func(_ jobgroup.DeadLetterList, err error) {
				s.ErrorContains(err, "failed to list the dead letters")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			// The input as the route decodes it, with the default of each field.
			_, ok := server.Defaults(&tc.in)
			s.Require().True(ok)
			tc.validateFunc(jobgroup.DeadLetters(ctx, s.deps(), tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestDeadLetterGet() {
	recorded := job.DeadLetter{
		Seq: 7, JobID: "job-web", Deliveries: 5, Consumer: "jobs-agent_modify_any",
		Record: &job.DeadLetterRecord{
			JobID: "job-web", Target: "web-01", Operation: "behavior.hostname.update",
		},
	}
	tests := []struct {
		name         string
		scope        []string
		setup        func()
		validateFunc func(jobgroup.DeadLetter, error)
	}{
		{
			name: "a dead letter whose job is gone has the job of its record",
			setup: func() {
				s.jobs.EXPECT().GetDeadLetter(gomock.Any(), uint64(7)).Return(recorded, nil)
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "job-web").
					Return(nil, job.ErrNotFound)
			},
			validateFunc: func(got jobgroup.DeadLetter, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(7), got.Seq)
				s.Equal("job-web", got.JobID)
				s.Equal("web-01", got.Target)
				s.Equal("hostname · update", got.Operation.Words)
				s.Equal(uint64(5), got.Deliveries)
				s.Empty(got.JobStatus)
			},
		},
		{
			name:  "a token whose scope has the target reads it",
			scope: []string{"web-01"},
			setup: func() {
				s.jobs.EXPECT().GetDeadLetter(gomock.Any(), uint64(7)).Return(recorded, nil)
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "job-web").Return(&job.QueuedJob{
					ID: "job-web", Status: types.JobStatusSubmitted,
				}, nil)
			},
			validateFunc: func(got jobgroup.DeadLetter, err error) {
				s.Require().NoError(err)
				s.Equal(types.JobStatusSubmitted, got.JobStatus)
			},
		},
		{
			name:  "a dead letter outside the scope of the token is not found",
			scope: []string{"db-01"},
			setup: func() {
				s.jobs.EXPECT().GetDeadLetter(gomock.Any(), uint64(7)).Return(recorded, nil)
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "job-web").
					Return(nil, job.ErrNotFound)
			},
			validateFunc: func(_ jobgroup.DeadLetter, err error) {
				s.ErrorIs(err, jobgroup.ErrNotFound)
			},
		},
		{
			name: "a sequence that the stream does not have is not found",
			setup: func() {
				s.jobs.EXPECT().GetDeadLetter(gomock.Any(), uint64(7)).
					Return(job.DeadLetter{}, fmt.Errorf("dead letter 7: %w", job.ErrNotFound))
			},
			validateFunc: func(_ jobgroup.DeadLetter, err error) {
				s.ErrorIs(err, jobgroup.ErrNotFound)
				s.ErrorContains(err, "dead letter 7 not found")
			},
		},
		{
			name: "a job store that does not answer is a 500, not a job that is gone",
			setup: func() {
				s.jobs.EXPECT().GetDeadLetter(gomock.Any(), uint64(7)).Return(recorded, nil)
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), "job-web").
					Return(nil, errors.New("nats down"))
			},
			validateFunc: func(_ jobgroup.DeadLetter, err error) {
				s.ErrorContains(err, "failed to read the dead letter")
			},
		},
		{
			name: "a stream that cannot be read is a 500",
			setup: func() {
				s.jobs.EXPECT().GetDeadLetter(gomock.Any(), uint64(7)).
					Return(job.DeadLetter{}, errors.New("nats down"))
			},
			validateFunc: func(_ jobgroup.DeadLetter, err error) {
				s.ErrorContains(err, "failed to read the dead letter")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			tc.validateFunc(
				jobgroup.DeadLetterGet(ctx, s.deps(), jobgroup.DeadLetterGetInput{Seq: 7}),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestRoutes() {
	tests := []struct {
		name     string
		method   string
		path     string
		body     string
		token    string
		setup    func()
		wantCode int
		wantBody string
		wantLoc  string
	}{
		{
			name:   "when the token has job:read, list is a 200",
			method: http.MethodGet,
			path:   "/api/job?status=completed&limit=5&offset=10",
			token:  token("job:read"),
			setup: func() {
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatusCompleted, false, 5, 10, gomock.Nil()).
					Return(&client.ListJobsResult{TotalCount: 0}, nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{}`,
		},
		{
			name:     "when the status is not one of the five, it is a 400",
			method:   http.MethodGet,
			path:     "/api/job?status=lost",
			token:    token("job:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when writes is true, list is a 200 of the writes",
			method: http.MethodGet,
			path:   "/api/job?writes=true",
			token:  token("job:read"),
			setup: func() {
				s.jobs.EXPECT().
					ListJobs(gomock.Any(), types.JobStatus(""), true, 10, 0, gomock.Nil()).
					Return(&client.ListJobsResult{TotalCount: 0}, nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:     "when writes is not a boolean, it is a 400",
			method:   http.MethodGet,
			path:     "/api/job?writes=maybe",
			token:    token("job:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the limit is 0, it is a 400",
			method:   http.MethodGet,
			path:     "/api/job?limit=0",
			token:    token("job:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the limit of the dead letters is 0, it is a 400",
			method:   http.MethodGet,
			path:     "/api/job/deadletter?limit=0",
			token:    token("job:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the limit is over 100, it is a 400",
			method:   http.MethodGet,
			path:     "/api/job?limit=101",
			token:    token("job:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the offset is negative, it is a 400",
			method:   http.MethodGet,
			path:     "/api/job?offset=-1",
			token:    token("job:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when there is no token, it is a 401",
			method:   http.MethodGet,
			path:     "/api/job",
			setup:    func() {},
			wantCode: http.StatusUnauthorized,
		},
		{
			name:     "when the token lacks job:read, it is a 403",
			method:   http.MethodGet,
			path:     "/api/job/" + jobID,
			token:    token("agent:read"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when the job is there, get is a 200",
			method: http.MethodGet,
			path:   "/api/job/" + jobID,
			token:  token("job:read"),
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).
					Return(&job.QueuedJob{ID: jobID, Status: "completed"}, nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{"id":"` + jobID + `","status":"completed","changed":null}`,
		},
		{
			name:   "when a completed job changed nothing, get sends changed false for the job and the host",
			method: http.MethodGet,
			path:   "/api/job/" + jobID,
			token:  token("job:read"),
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).
					Return(&job.QueuedJob{
						ID: jobID, Status: "completed", Changed: ptr(false),
						Responses: map[string]job.Response{"web-01": {
							Status:   types.AgentJobStatusCompleted,
							Hostname: "web-01",
							Changed:  ptr(false),
						}},
					}, nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{"id":"` + jobID + `","status":"completed","changed":false,` +
				`"responses":[{"hostname":"web-01","status":"completed","changed":false}]}`,
		},
		{
			name:     "when the ID is not a UUID, it is a 400",
			method:   http.MethodGet,
			path:     "/api/job/not-a-uuid",
			token:    token("job:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when the job is not there, it is a 404",
			method: http.MethodGet,
			path:   "/api/job/" + jobID,
			token:  token("job:read"),
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(nil, job.ErrNotFound)
			},
			wantCode: http.StatusNotFound,
		},
		{
			name:     "when the token has only job:read, delete is a 403",
			method:   http.MethodDelete,
			path:     "/api/job/" + jobID,
			token:    token("job:read"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when the token has job:write, delete is a 204",
			method: http.MethodDelete,
			path:   "/api/job/" + jobID,
			token:  token("job:write"),
			setup: func() {
				s.jobs.EXPECT().DeleteJob(gomock.Any(), jobID).Return(nil)
			},
			wantCode: http.StatusNoContent,
		},
		{
			name:   "when a retry has no body, it goes to the default target and is a 201",
			method: http.MethodPost,
			path:   "/api/job/" + jobID + "/retry",
			token:  token("job:write", "command:execute"),
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("web-01"), nil)
				s.jobs.EXPECT().RetryJob(gomock.Any(), jobID, "").
					Return(&client.CreateJobResult{JobID: newJobID, Status: "submitted"}, nil)
			},
			wantCode: http.StatusCreated,
			wantBody: `{"job_id":"` + newJobID + `","status":"submitted"}`,
			wantLoc:  "/api/job/" + newJobID,
		},
		{
			name:   "when a retry names a target, the new job goes there",
			method: http.MethodPost,
			path:   "/api/job/" + jobID + "/retry",
			body:   `{"target_hostname":"_all"}`,
			token:  token("job:write", "command:execute"),
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("web-01"), nil)
				s.jobs.EXPECT().RetryJob(gomock.Any(), jobID, "_all").
					Return(&client.CreateJobResult{JobID: newJobID, Status: "submitted"}, nil)
			},
			wantCode: http.StatusCreated,
			wantLoc:  "/api/job/" + newJobID,
		},
		{
			name:   "when the token lacks the permission of the job's operation, the retry is a 403",
			method: http.MethodPost,
			path:   "/api/job/" + jobID + "/retry",
			token:  token("job:write"),
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("web-01"), nil)
			},
			wantCode: http.StatusForbidden,
		},
		{
			name:     "when a scoped token retries to _any, it is a 403",
			method:   http.MethodPost,
			path:     "/api/job/" + jobID + "/retry",
			token:    scopedToken([]string{"group:web"}, "job:write"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:     "when the retry's target is not a valid target, it is a 400",
			method:   http.MethodPost,
			path:     "/api/job/" + jobID + "/retry",
			body:     `{"target_hostname":"not a target!"}`,
			token:    token("job:write"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when the old job holds sealed secrets, the retry is a 409",
			method: http.MethodPost,
			path:   "/api/job/" + jobID + "/retry",
			token:  token("job:write", "command:execute"),
			setup: func() {
				s.jobs.EXPECT().GetJobStatus(gomock.Any(), jobID).Return(execJob("web-01"), nil)
				s.jobs.EXPECT().
					RetryJob(gomock.Any(), jobID, "").
					Return(nil, job.ErrSealedJob)
			},
			wantCode: http.StatusConflict,
		},
		{
			name:   "when the job client fails, it is a 500 that does not name its error",
			method: http.MethodDelete,
			path:   "/api/job/" + jobID,
			token:  token("job:write"),
			setup: func() {
				s.jobs.EXPECT().DeleteJob(gomock.Any(), jobID).Return(errors.New("nats: timeout"))
			},
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"failed to delete job","reason":"server_error"}`,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			srv := server.New(slog.Default(), authtoken.Keys{signingKey}, nil, s.deps())
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			s.Equal(tc.wantCode, rec.Code, rec.Body.String())
			if tc.wantBody != "" {
				s.JSONEq(tc.wantBody, rec.Body.String())
			}
			s.Equal(tc.wantLoc, rec.Header().Get("Location"))
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

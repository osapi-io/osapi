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
package dispatch_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type provider struct{}

type kvIn struct {
	Key     string            `json:"key"     validate:"omitempty"`
	Content string            `json:"content" validate:"omitempty,template=vars"`
	Vars    map[string]string `json:"vars"    validate:"omitempty"`
}

type kvOut struct {
	Key     string `json:"key"`
	Changed bool   `json:"changed"`
}

func list(context.Context, provider, kvIn) ([]kvOut, error) { return nil, nil }
func get(context.Context, provider, kvIn) (kvOut, error)    { return kvOut{}, nil }
func set(context.Context, provider, kvIn) (kvOut, error)    { return kvOut{}, nil }

var kv = behavior.Define("kv", "Keys",
	behavior.Read("list", list),
	behavior.Read("get", get).Key("key"),
	behavior.Write("set", set),
)

// answer is a method's response as the generated type has it.
type answer struct {
	JobID   string           `json:"job_id"`
	Results []map[string]any `json:"results"`
}

type DispatchPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	jobs *jobmocks.MockJobClient
}

func (s *DispatchPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.jobs = jobmocks.NewMockJobClient(s.ctrl)
}

func (s *DispatchPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func completed(
	host string,
	data string,
	changed *bool,
) *job.Response {
	return &job.Response{
		Hostname: host,
		Status:   types.AgentJobStatusCompleted,
		Data:     json.RawMessage(data),
		Changed:  changed,
	}
}

func yes() *bool {
	b := true

	return &b
}

func (s *DispatchPublicTestSuite) TestRun() {
	errBoom := errors.New("boom")
	op := job.OperationType("behavior.kv.")
	// runRowsRow is a case of a broadcast's rows are in hostname order on each call, a host whose result the controller refused is not ok, and an answer that does not fit the method's output is the host's failed row.
	type runRowsRow struct {
		name     string
		method   string
		resp     *job.Response
		wantBody string
	}
	runRows := func(tc runRowsRow) {
		op := job.OperationType("behavior.kv.")
		responses := func() map[string]*job.Response {
			out := map[string]*job.Response{}
			for _, h := range []string{"web3", "web1", "web5", "web2", "web4", "web6", "web8", "web7"} {
				out[h] = completed(h, `{"key":"a"}`, nil)
			}

			return out
		}

		s.Run("when a read is broadcast, the rows are in hostname order", func() {
			var want string
			for i := range 20 {
				s.jobs.EXPECT().
					QueryBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", responses(), nil)
				got, err := dispatch.Run[answer](
					context.Background(),
					dispatch.Deps{JobClient: s.jobs},
					kv,
					"get",
					"_all",
					false,
					kvIn{},
				)
				s.Require().NoError(err)
				data, err := json.Marshal(got)
				s.Require().NoError(err)
				if i == 0 {
					want = sortedBody(data)
				}
				s.Require().JSONEq(want, string(data))
			}
		})

		s.Run("when the rows are not the generated type, it is an internal error", func() {
			s.jobs.EXPECT().
				Query(gomock.Any(), "server1", job.CategoryBehavior, op+"get", kvIn{}).
				Return("job-1", completed("server1", `{"key":"a"}`, nil), nil)
			_, err := dispatch.Run[struct {
				Results []int `json:"results"`
			}](context.Background(), dispatch.Deps{JobClient: s.jobs}, kv, "get", "server1", false, kvIn{})
			var internal *endpoint.InternalError
			s.ErrorAs(err, &internal)
		})
		s.jobs.EXPECT().
			QueryBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+job.OperationType(tc.method), kvIn{}).
			Return("job-1", map[string]*job.Response{"server1": tc.resp}, nil)
		got, err := dispatch.Run[answer](context.Background(), dispatch.Deps{JobClient: s.jobs},
			kv, tc.method, "_all", false, kvIn{})
		s.Require().NoError(err)
		data, err := json.Marshal(got)
		s.Require().NoError(err)
		s.JSONEq(tc.wantBody, string(data))
	}

	tests := []struct {
		name     string
		method   string
		target   string
		noWait   bool
		input    kvIn
		setup    func()
		wantErr  func(error)
		wantBody string
		// check, when set, is the whole check of the row.
		check func()
	}{
		{
			name: "when the behavior of the route is not registered, it is an internal error",
			check: func() {
				_, err := dispatch.Run[answer](context.Background(),
					dispatch.Deps{JobClient: s.jobs}, nil, "get", "server1", false, kvIn{})
				var internal *endpoint.InternalError
				s.ErrorAs(err, &internal)
				s.ErrorContains(err, "the behavior of the route is not registered")
			},
		},
		{
			name: "when a write does not wait, it answers 202 with the job, no rows and the span",
			check: func() {
				recorder := tracetest.NewSpanRecorder()
				tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
				ctx, span := tp.Tracer("test").Start(context.Background(), "request")
				s.jobs.EXPECT().
					Publish(gomock.Any(), types.JobTypeModify, "server1", job.CategoryBehavior, op+"set", kvIn{}).
					Return("job-1", nil)

				got, err := dispatch.Run[answer](
					ctx, dispatch.Deps{JobClient: s.jobs}, kv, "set", "server1", true, kvIn{})
				span.End()

				var accepted *endpoint.AnswerError
				s.Require().ErrorAs(err, &accepted)
				s.Equal(http.StatusAccepted, accepted.Code)
				data, err := json.Marshal(got)
				s.Require().NoError(err)
				s.JSONEq(`{"job_id":"job-1","results":[]}`, string(data))
				s.Require().Len(recorder.Ended(), 1)
				s.Contains(recorder.Ended()[0].Attributes(), attribute.Bool("osapi.no_wait", true))
			},
		},
		{
			name:   "when a read of _all does not wait, the job is sent and not collected",
			method: "get",
			target: "_all",
			noWait: true,
			setup: func() {
				s.jobs.EXPECT().
					Publish(gomock.Any(), types.JobTypeQuery, "_all", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", nil)
			},
			wantErr: func(err error) {
				var accepted *endpoint.AnswerError
				s.Require().ErrorAs(err, &accepted)
				s.Equal(http.StatusAccepted, accepted.Code)
			},
		},
		{
			name:   "when the job store is full, a job that does not wait is ErrStoreFull",
			method: "set",
			target: "server1",
			noWait: true,
			setup: func() {
				s.jobs.EXPECT().
					Publish(gomock.Any(), types.JobTypeModify, "server1", job.CategoryBehavior, op+"set", kvIn{}).
					Return("", fmt.Errorf("store: %w", job.ErrStoreFull))
			},
			wantErr: func(err error) { s.Equal(job.ErrStoreFull, err) },
		},
		{
			name:   "when a job that does not wait cannot be sent, it is an internal error",
			method: "set",
			target: "server1",
			noWait: true,
			setup: func() {
				s.jobs.EXPECT().
					Publish(gomock.Any(), types.JobTypeModify, "server1", job.CategoryBehavior, op+"set", kvIn{}).
					Return("", errBoom)
			},
			wantErr: func(err error) {
				var internal *endpoint.InternalError
				s.Require().ErrorAs(err, &internal)
				s.ErrorIs(internal.Cause, errBoom)
			},
		},
		{
			name:   "when a list on one host returns a row per element",
			method: "list",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Query(gomock.Any(), "server1", job.CategoryBehavior, op+"list", kvIn{}).
					Return("job-1", completed("server1", `[{"key":"a"},{"key":"b"}]`, nil), nil)
			},
			wantBody: `{"job_id":"job-1","results":[{"hostname":"server1","key":"a","status":"ok"},` +
				`{"hostname":"server1","key":"b","status":"ok"}]}`,
		},
		{
			name:   "when a read's host answers nothing, it is one row",
			method: "get",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Query(gomock.Any(), "server1", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", &job.Response{Hostname: "server1", Status: types.AgentJobStatusCompleted}, nil)
			},
			wantBody: `{"job_id":"job-1","results":[{"hostname":"server1","status":"ok"}]}`,
		},
		{
			name:   "when a write's output has no changed, the job's is used",
			method: "set",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "server1", job.CategoryBehavior, op+"set", kvIn{}).
					Return("job-1", completed("server1", `{"key":"a"}`, yes()), nil)
			},
			wantBody: `{"job_id":"job-1","results":[{"changed":true,"hostname":"server1","key":"a","status":"ok"}]}`,
		},
		{
			name:   "when a write's output and job have no changed, the row has none",
			method: "set",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "server1", job.CategoryBehavior, op+"set", kvIn{}).
					Return("job-1", completed("server1", `{"key":"a"}`, nil), nil)
			},
			wantBody: `{"job_id":"job-1","results":[{"hostname":"server1","key":"a","status":"ok"}]}`,
		},
		{
			name:   "when a read finds no item on a host, its row is not_found",
			method: "get",
			target: "_all",
			setup: func() {
				s.jobs.EXPECT().
					QueryBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", map[string]*job.Response{
						"server1": completed("server1", `{"key":"a"}`, nil),
						"server2": {
							Hostname: "server2",
							Status:   types.AgentJobStatusNotFound,
							Error:    `key "a": not found`,
						},
					}, nil)
			},
			wantBody: `{"job_id":"job-1","results":[` +
				`{"hostname":"server1","key":"a","status":"ok"},` +
				`{"error":"key \"a\": not found","hostname":"server2","status":"not_found"}]}`,
		},
		{
			name:   "when a host cut its list, each of its rows says truncated",
			method: "list",
			target: "_all",
			setup: func() {
				cut := completed("server1", `[{"key":"a"}]`, nil)
				cut.Truncated = true
				s.jobs.EXPECT().
					QueryBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+"list", kvIn{}).
					Return("job-1", map[string]*job.Response{
						"server1": cut,
						"server2": completed("server2", `[{"key":"b"}]`, nil),
					}, nil)
			},
			wantBody: `{"job_id":"job-1","results":[` +
				`{"hostname":"server1","key":"a","status":"ok","truncated":true},` +
				`{"hostname":"server2","key":"b","status":"ok"}]}`,
		},
		{
			name:   "when a list is empty, the host's row has only its name and status",
			method: "list",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Query(gomock.Any(), "server1", job.CategoryBehavior, op+"list", kvIn{}).
					Return("job-1", completed("server1", `[]`, nil), nil)
			},
			wantBody: `{"job_id":"job-1","results":[{"hostname":"server1","status":"ok"}]}`,
		},
		{
			name:   "when a read is broadcast, each host's answer is its own row",
			method: "get",
			target: "_all",
			setup: func() {
				s.jobs.EXPECT().
					QueryBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", map[string]*job.Response{
						"server1": completed("server1", `{"key":"a"}`, nil),
					}, nil)
			},
			wantBody: `{"job_id":"job-1","results":[{"hostname":"server1","key":"a","status":"ok"}]}`,
		},
		{
			name:   "when a broadcast reaches no host, there are no rows",
			method: "set",
			target: "_all",
			setup: func() {
				s.jobs.EXPECT().
					ModifyBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+"set", kvIn{}).
					Return("job-1", map[string]*job.Response{}, nil)
			},
			wantBody: `{"job_id":"job-1","results":[]}`,
		},
		{
			name:   "when a host fails, skips or times out, its row says so",
			method: "set",
			target: "_all",
			setup: func() {
				s.jobs.EXPECT().
					ModifyBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+"set", kvIn{}).
					Return("job-1", map[string]*job.Response{
						"server1": {
							Hostname: "server1",
							Status:   types.AgentJobStatusFailed,
							Error:    "boom",
						},
						"server2": {
							Hostname: "server2",
							Status:   types.AgentJobStatusSkipped,
							Error:    "unsupported",
						},
						"server3": {Hostname: "server3", Status: types.AgentJobStatusTimeout},
					}, nil)
			},
			wantBody: `{"job_id":"job-1","results":[` +
				`{"error":"boom","hostname":"server1","status":"failed"},` +
				`{"error":"unsupported","hostname":"server2","status":"skipped"},` +
				`{"error":"","hostname":"server3","status":"timeout"}]}`,
		},
		{
			name:   "when a change is pending, its row has the output and when it rolls back",
			method: "set",
			target: "_all",
			setup: func() {
				s.jobs.EXPECT().
					ModifyBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+"set", kvIn{}).
					Return("job-1", map[string]*job.Response{
						"server1": {
							Hostname: "server1",
							Status:   types.AgentJobStatusPending,
							Data:     []byte(`{"key":"a"}`),
							Error:    "pending: at noon",
						},
					}, nil)
			},
			wantBody: `{"job_id":"job-1","results":[` +
				`{"error":"pending: at noon","hostname":"server1","key":"a","status":"pending"}]}`,
		},
		{
			name: "when a broadcast fails, it is an internal error", method: "get", target: "_all",
			setup: func() {
				s.jobs.EXPECT().
					QueryBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+"get", kvIn{}).
					Return("", nil, errBoom)
			},
			wantErr: func(err error) {
				var internal *endpoint.InternalError
				s.Require().ErrorAs(err, &internal)
				s.ErrorIs(internal.Cause, errBoom)
			},
		},
		{
			name:   "when the job store is full, a broadcast is ErrStoreFull",
			method: "get",
			target: "_all",
			setup: func() {
				s.jobs.EXPECT().
					QueryBroadcast(gomock.Any(), "_all", job.CategoryBehavior, op+"get", kvIn{}).
					Return("", nil, fmt.Errorf("store: %w", job.ErrStoreFull))
			},
			wantErr: func(err error) { s.Equal(job.ErrStoreFull, err) },
		},
		{
			name:   "when the job store is full, a job is ErrStoreFull",
			method: "get",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Query(gomock.Any(), "server1", job.CategoryBehavior, op+"get", kvIn{}).
					Return("", nil, fmt.Errorf("store: %w", job.ErrStoreFull))
			},
			wantErr: func(err error) { s.Equal(job.ErrStoreFull, err) },
		},
		{
			name:   "when the host does not have it, it is ErrNotFound",
			method: "get",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Query(gomock.Any(), "server1", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", nil, job.NewResponseError(&job.Response{
						Hostname: "server1", Status: types.AgentJobStatusFailed,
						ErrorCode: job.ErrorCodeNotFound, Error: `key "a": not found`,
					}))
			},
			wantErr: func(err error) {
				s.ErrorIs(err, behavior.ErrNotFound)
				s.EqualError(err, `key "a": not found`)
			},
		},
		{
			name:   "when osapi did not deploy it, it is ErrNotManaged",
			method: "get",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Query(gomock.Any(), "server1", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", nil, job.NewResponseError(&job.Response{
						Hostname: "server1", Status: types.AgentJobStatusFailed,
						ErrorCode: job.ErrorCodeNotManaged, Error: "/etc/a: not managed by osapi",
					}))
			},
			wantErr: func(err error) {
				s.ErrorIs(err, behavior.ErrNotManaged)
				s.EqualError(err, "/etc/a: not managed by osapi")
			},
		},
		{
			name:   "when the host lacks a program, it is ErrNotInstalled",
			method: "get",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Query(gomock.Any(), "server1", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", nil, job.NewResponseError(&job.Response{
						Hostname: "server1", Status: types.AgentJobStatusFailed,
						ErrorCode: job.ErrorCodeNotInstalled, Error: "ufw: not installed",
					}))
			},
			wantErr: func(err error) {
				s.ErrorIs(err, behavior.ErrNotInstalled)
				s.EqualError(err, "ufw: not installed")
			},
		},
		{
			name:   "when the host refuses the input, it is ErrInvalid",
			method: "get",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Query(gomock.Any(), "server1", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", nil, job.NewResponseError(&job.Response{
						Hostname:  "server1",
						Status:    types.AgentJobStatusFailed,
						ErrorCode: job.ErrorCodeInvalid,
						Error:     "/etc/a: a directory, not a file: invalid input",
					}))
			},
			wantErr: func(err error) {
				s.ErrorIs(err, dispatch.ErrInvalid)
				s.EqualError(err, "/etc/a: a directory, not a file: invalid input")
			},
		},
		{
			name:   "when the message of the host has no words of the cause, the refusal has them",
			method: "get",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Query(gomock.Any(), "server1", job.CategoryBehavior, op+"get", kvIn{}).
					Return("job-1", nil, job.NewResponseError(&job.Response{
						Hostname: "server1", Status: types.AgentJobStatusFailed,
						ErrorCode: job.ErrorCodeInvalid, Error: "/etc/a is a directory",
					}))
			},
			wantErr: func(err error) {
				s.ErrorIs(err, dispatch.ErrInvalid)
				s.EqualError(err, "invalid input: /etc/a is a directory")
			},
		},
		{
			name:   "when the job runs and fails, the host's row says why",
			method: "set",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "server1", job.CategoryBehavior, op+"set", kvIn{}).
					Return("job-1", nil, job.NewResponseError(&job.Response{
						Hostname: "server1", Status: types.AgentJobStatusFailed, Error: "refused",
					}))
			},
			wantBody: `{"job_id":"job-1","results":[{"error":"refused","hostname":"server1","status":"failed"}]}`,
		},
		{
			name:   "when the job cannot be sent, it is an internal error",
			method: "set",
			target: "server1",
			setup: func() {
				s.jobs.EXPECT().
					Modify(gomock.Any(), "server1", job.CategoryBehavior, op+"set", kvIn{}).
					Return("", nil, errBoom)
			},
			wantErr: func(err error) {
				var internal *endpoint.InternalError
				s.ErrorAs(err, &internal)
			},
		},
		{
			name: "when the controller refused a host's result, its row is failed",
			check: func() {
				runRows(runRowsRow{
					name:   "when the controller refused a host's result, its row is failed",
					method: "get",
					resp: &job.Response{
						Hostname: "server1",
						Status:   types.AgentJobStatusRefused,
						Error:    "refused the result",
					},
					wantBody: `{"job_id":"job-1","results":[{"error":"refused the result","hostname":"server1","status":"failed"}]}`,
				})
			},
		},
		{
			name: "when a host's answer is not the method's output, its row is failed",
			check: func() {
				runRows(runRowsRow{
					name:     "when a host's answer is not the method's output, its row is failed",
					method:   "get",
					resp:     completed("server1", `["not","an","object"]`, nil),
					wantBody: `{"job_id":"job-1","results":[{"error":"the answer of the host could not be read: json: cannot unmarshal array into Go value of type map[string]interface {}","hostname":"server1","status":"failed"}]}`,
				})
			},
		},
		{
			name: "when a host's list answer is not a list, its row is failed",
			check: func() {
				runRows(runRowsRow{
					name:     "when a host's list answer is not a list, its row is failed",
					method:   "list",
					resp:     completed("server1", `{"key":"a"}`, nil),
					wantBody: `{"job_id":"job-1","results":[{"error":"the answer of the host could not be read: json: cannot unmarshal object into Go value of type []map[string]interface {}","hostname":"server1","status":"failed"}]}`,
				})
			},
		},
		{
			name: "the controller step runs before the job is queued, so the job data has the hash and not the plain password; a step that fails queues nothing",
			check: func() {
				account := behavior.Define("account", "Accounts",
					behavior.Write("update", setPassword).Before(
						func(_ context.Context, in pwIn) (pwIn, error) {
							if in.Password == "boom" {
								return pwIn{}, errors.New("no salt")
							}
							in.PasswordHash, in.Password = "$6$hash", ""

							return in, nil
						}),
				)
				op := job.OperationType("behavior.account.update")
				tests := []struct {
					name         string
					validateFunc func()
				}{
					{
						name: "when the step runs, the job has the hash and not the password",
						validateFunc: func() {
							s.jobs.EXPECT().
								Modify(gomock.Any(), "server1", job.CategoryBehavior, op,
									pwIn{Name: "web", PasswordHash: "$6$hash"}).
								Return("job-1", completed("server1", `{"changed":true}`, yes()), nil)

							_, err := dispatch.Run[answer](
								context.Background(),
								dispatch.Deps{JobClient: s.jobs},
								account,
								"update",
								"server1",
								false,
								pwIn{Name: "web", Password: "hunter2"},
							)
							s.NoError(err)
						},
					},
					{
						name: "when the step fails, no job is queued",
						validateFunc: func() {
							_, err := dispatch.Run[answer](
								context.Background(),
								dispatch.Deps{JobClient: s.jobs},
								account,
								"update",
								"server1",
								false,
								pwIn{Name: "web", Password: "boom"},
							)
							s.ErrorContains(err, "the controller step failed")
						},
					},
				}

				for _, tc := range tests {
					s.Run(tc.name, tc.validateFunc)
				}
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.check != nil {
				tc.check()

				return
			}
			tc.setup()
			got, err := dispatch.Run[answer](
				context.Background(),
				dispatch.Deps{JobClient: s.jobs},
				kv,
				tc.method,
				tc.target,
				tc.noWait,
				tc.input,
			)
			if tc.wantErr != nil {
				tc.wantErr(err)

				return
			}
			s.Require().NoError(err)
			data, err := json.Marshal(got)
			s.Require().NoError(err)
			s.JSONEq(tc.wantBody, sortedBody(data))
		})
	}
}

// sortedBody is a response with its rows in hostname order, the order that a
// broadcast gives them in.
func sortedBody(
	data []byte,
) string {
	var a answer
	//nolint:errcheck // the body is the JSON that the server answered, which the row checks
	_ = json.Unmarshal(data, &a)
	sort.SliceStable(a.Results, func(i, j int) bool {
		return fmt.Sprint(a.Results[i]["hostname"]) < fmt.Sprint(a.Results[j]["hostname"])
	})
	//nolint:errcheck // the rows came from JSON, so they encode again
	out, _ := json.Marshal(a)

	return string(out)
}

// pwIn is the input of a write whose controller step hashes its password.
type pwIn struct {
	Name         string       `json:"name"`
	Password     secret.Value `json:"password,omitempty"`
	PasswordHash string       `json:"password_hash,omitempty" before:"set"`
}

func setPassword(context.Context, provider, pwIn) (kvOut, error) { return kvOut{}, nil }

func TestDispatchPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DispatchPublicTestSuite))
}

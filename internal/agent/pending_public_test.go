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

package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	agentmocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/mocks"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
	diskMocks "github.com/osapi-io/osapi/internal/provider/node/disk/mocks"
	hostMocks "github.com/osapi-io/osapi/internal/provider/node/host/mocks"
	loadMocks "github.com/osapi-io/osapi/internal/provider/node/load/mocks"
	memoryMocks "github.com/osapi-io/osapi/internal/provider/node/memory/mocks"
	"github.com/osapi-io/osapi/internal/rescue"
	rescuemocks "github.com/osapi-io/osapi/internal/rescue/mocks"
	processMocks "github.com/osapi-io/osapi/internal/telemetry/process/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	pendingJobID = "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"
	// holderJobID is a job whose change pendingJobID repeats.
	holderJobID = "7e1d4c8a-2b3f-4a9c-8d5e-6f0a1b2c3d4e"
	// pendingMachineID is the machine ID of the agent, which keys its file
	// records. A rename does not change it.
	pendingMachineID = "3b8e1f0a6c2d4e5f9a7b1c3d5e7f9a0b"
)

type PendingPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	jobs  *mocks.MockJobClient
	run   *rescuemocks.MockRunner
	state *providermocks.MockFileState
	fs    avfs.VFS
	store *rescue.Store
	agent *agent.Agent
}

// netconfigDef is the definition of netconfig, whose Rescues the rescue of a
// netplan change reads, kept before a test of the package resets the
// registry.
var netconfigDef = behavior.Lookup(netconfig.Behavior.Name())

func (s *PendingPublicTestSuite) SetupSubTest() {
	behavior.Register(netconfigDef)
	s.ctrl = gomock.NewController(s.T())
	s.jobs = mocks.NewMockJobClient(s.ctrl)
	s.run = rescuemocks.NewMockRunner(s.ctrl)
	s.run.EXPECT().
		RunPrivilegedCmd(gomock.Any(), gomock.Any(), gomock.Any()).
		Return("", nil).
		AnyTimes()
	s.state = providermocks.NewMockFileState(s.ctrl)
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
	s.store = rescue.NewAt(
		s.fs,
		s.run,
		rescue.Dir,
		func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) },
	).OnPlatform("debian")
	s.agent = newTestAgent(newTestAgentParams{
		jobClient:       s.jobs,
		streamName:      "test-stream",
		hostProvider:    hostMocks.NewDefaultMockProvider(s.ctrl),
		diskProvider:    diskMocks.NewDefaultMockProvider(s.ctrl),
		memoryProvider:  memoryMocks.NewDefaultMockProvider(s.ctrl),
		loadProvider:    loadMocks.NewDefaultMockProvider(s.ctrl),
		processProvider: processMocks.NewDefaultMockProvider(s.ctrl),
	})
	s.agent.SetPending(s.store, time.Minute, s.state, "file-state")
	agent.SetAgentMachineID(s.agent, pendingMachineID)
	agent.SetAgentHostname(s.agent, "web-01")
}

func (s *PendingPublicTestSuite) TearDownSubTest() {
	agent.ResetAgentProcessorFn(s.agent)
	s.ctrl.Finish()
}

// begin makes a pending change of pendingJobID that touched path, with the
// copy that its rescue unit keeps before the change: no file.
func (s *PendingPublicTestSuite) begin() {
	j := &rescue.Job{ID: pendingJobID, Hostname: "web-1", Delay: time.Minute, Store: s.store}
	s.Require().NoError(j.Begin(context.Background(), "netconfig", "update",
		[]rescue.File{{Path: "/etc/netplan/osapi-x.yaml"}}))
	s.Require().NoError(s.fs.MkdirAll(rescue.RescueDir+"/"+pendingJobID+"/before", 0o700))
}

// settled expects the record of /etc/netplan/osapi-x.yaml to be read, with no
// pending change, by the machine ID of the agent, not its hostname.
func (s *PendingPublicTestSuite) settled(
	err error,
) {
	key := managedfile.StateKey(pendingMachineID, "/etc/netplan/osapi-x.yaml")
	s.state.EXPECT().KVGet(gomock.Any(), "file-state", key).Return(nil, err)
}

func (s *PendingPublicTestSuite) msg(
	ackErr error,
	acks bool,
) jetstream.Msg {
	m := agentmocks.NewMockMsg(s.ctrl)
	m.EXPECT().Subject().Return("jobs.modify.host.test-agent").AnyTimes()
	m.EXPECT().Data().Return([]byte(pendingJobID)).AnyTimes()
	m.EXPECT().Metadata().Return(&jetstream.MsgMetadata{NumDelivered: 1}, nil).AnyTimes()
	m.EXPECT().Headers().Return(nil).AnyTimes()
	m.EXPECT().InProgress().Return(nil).AnyTimes()
	if acks {
		m.EXPECT().Ack().Return(ackErr)
	}

	return m
}

func (s *PendingPublicTestSuite) TestHandle() {
	var (
		mu    sync.Mutex
		order []string
		done  chan struct{}
		logs  *bytes.Buffer
	)
	record := func(what string) {
		mu.Lock()
		defer mu.Unlock()
		order = append(order, what)
	}
	tests := []struct {
		name     string
		ackErr   error
		writeErr error
		repeat   bool // the job repeats a pending change, so it does not ack early
		// interleave is whether the confirm of the first change comes while
		// the repeat writes its pending result.
		interleave   bool
		processor    func(context.Context, job.Request) (json.RawMessage, error)
		setup        func()
		validateFunc func(error)
	}{
		{
			name: "when a job begins a change, the message is acked and the first result is pending",
			processor: func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
				if err := rescue.FromContext(ctx).
					Begin(ctx, "netconfig", "update", nil); !s.NoError(
					err,
				) {
					return nil, err
				}

				return json.RawMessage(`{"changed":true}`), nil
			},
			setup: func() {
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusPending, gomock.Any(), gomock.Any()).
					Return(errors.New("down"))
			},
			validateFunc: func(err error) {
				s.NoError(err)
				s.True(s.store.Announced(pendingJobID))
				result, err := s.store.Result(pendingJobID)
				s.Require().NoError(err)
				s.JSONEq(`{"changed":true}`, string(result))
			},
		},
		{
			name: "when the pending change cannot be marked, the agent logs it",
			processor: func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
				// The processor runs on a goroutine of the agent, so an error is
				// its answer, which fails the row.
				if err := rescue.FromContext(ctx).
					Begin(ctx, "netconfig", "update", nil); err != nil {
					return nil, err
				}
				// A mark that is a directory does not write.
				if err := s.fs.MkdirAll(rescue.Dir+"/"+pendingJobID+"/handled", 0o700); err != nil {
					return nil, err
				}

				return json.RawMessage(`{"changed":true}`), nil
			},
			setup: func() {
				logs = &bytes.Buffer{}
				agent.SetAgentLogger(s.agent, slog.New(slog.NewTextHandler(logs, nil)))
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusPending, gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
				s.Contains(logs.String(), "the pending change was not marked")
			},
		},
		{
			name:     "when the pending result cannot be written, the reporter writes it later",
			ackErr:   errors.New("acked"),
			writeErr: errors.New("no NATS"),
			processor: func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
				if err := rescue.FromContext(ctx).
					Begin(ctx, "netconfig", "update", nil); !s.NoError(
					err,
				) {
					return nil, err
				}

				return json.RawMessage(`{}`), nil
			},
			validateFunc: func(err error) {
				s.NoError(err)
				s.False(s.store.Announced(pendingJobID))
				s.True(s.store.Handled(pendingJobID), "the reporter writes it again")
			},
		},
		{
			name: "when the result cannot be kept, the pending result is still written",
			processor: func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
				if err := rescue.FromContext(ctx).
					Begin(ctx, "netconfig", "update", nil); !s.NoError(
					err,
				) {
					return nil, err
				}

				return json.RawMessage(`{}`), nil
			},
			setup: func() {
				failing := failfs.New(memfs.New())
				_ = failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, p *failfs.FailParam) error {
						if fn == avfs.FnOpenFile && strings.HasSuffix(p.Path, "result.json") {
							return errors.New("full")
						}

						return nil
					},
				)
				s.agent.SetPending(rescue.NewAt(
					failing,
					s.run,
					rescue.Dir,
					func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) },
				).OnPlatform("debian"),
					time.Minute, s.state, "file-state")
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusPending, gomock.Any(), gomock.Any()).Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:   "when a job repeats a pending change, it is pending with it and changed nothing",
			repeat: true,
			processor: func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
				holder := &rescue.Job{ID: holderJobID, Delay: time.Minute, Store: s.store}
				if err := holder.Begin(ctx, "netconfig", "update",
					[]rescue.File{{Path: "/etc/netplan/osapi-x.yaml"}}); !s.NoError(err) {
					return nil, err
				}
				c, err := s.store.Get(holderJobID)
				if !s.NoError(err) {
					return nil, err
				}
				rescue.FromContext(ctx).Follow(c)

				return json.RawMessage(`{"changed":false}`), nil
			},
			setup: func() {
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusPending, gomock.Any(), gomock.Any()).Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
				s.False(s.store.Handled(pendingJobID), "the repeat has no snapshot of its own")
				s.False(s.store.Announced(pendingJobID))
				_, _, confirmErr := s.store.Confirm(context.Background(), holderJobID)
				s.Require().NoError(confirmErr)
				s.Equal(
					[]rescue.Follower{{Job: pendingJobID, Result: []byte(`{"changed":false}`)}},
					s.store.ConfirmFollowers(holderJobID),
				)
			},
		},
		{
			name:       "when the confirm comes while the repeat writes, the final result is last",
			repeat:     true,
			interleave: true,
			processor: func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
				holder := &rescue.Job{ID: holderJobID, Delay: time.Minute, Store: s.store}
				if err := holder.Begin(ctx, "netconfig", "update",
					[]rescue.File{{Path: "/etc/netplan/osapi-x.yaml"}}); !s.NoError(err) {
					return nil, err
				}
				c, err := s.store.Get(holderJobID)
				if !s.NoError(err) {
					return nil, err
				}
				rescue.FromContext(ctx).Follow(c)

				return json.RawMessage(`{}`), nil
			},
			setup: func() {
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), gomock.Any(), gomock.Any(),
					gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
				s.jobs.EXPECT().WriteJobResponse(gomock.Any(), holderJobID, gomock.Any(),
					gomock.Any(), types.AgentJobStatusCompleted, gomock.Any(), gomock.Any(),
					gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
				s.jobs.EXPECT().WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(),
					gomock.Any(), types.AgentJobStatusCompleted, gomock.Any(), gomock.Any(),
					gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(context.Context, string, string, []byte, types.AgentJobStatus,
						string, job.ErrorCode, *bool, []types.Step, bool,
					) error {
						record("completed")

						return nil
					})
			},
			validateFunc: func(err error) {
				s.NoError(err)
				<-done
				s.Equal([]string{"pending", "completed"}, order)
			},
		},
		{
			name:   "when the change a repeat waits for ended, the repeat fails and is sent again",
			repeat: true,
			processor: func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
				holder := &rescue.Job{ID: holderJobID, Delay: time.Minute, Store: s.store}
				if err := holder.Begin(ctx, "netconfig", "update", nil); !s.NoError(err) {
					return nil, err
				}
				c, err := s.store.Get(holderJobID)
				if !s.NoError(err) {
					return nil, err
				}
				rescue.FromContext(ctx).Follow(c)
				_, _, err = s.store.Confirm(ctx, holderJobID)
				if !s.NoError(err) {
					return nil, err
				}
				if err := s.store.FinishConfirm(holderJobID); !s.NoError(err) {
					return nil, err
				}

				return json.RawMessage(`{}`), nil
			},
			setup: func() {
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the change rolled back at once, its records are settled",
			processor: func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
				j := rescue.FromContext(ctx)
				if err := j.Begin(
					ctx,
					"netconfig",
					"update",
					[]rescue.File{{Path: "/etc/netplan/osapi-x.yaml"}},
				); !s.NoError(
					err,
				) {
					return nil, err
				}
				// The rescue unit of the job rolls the change back.
				go func() {
					_, _ = s.store.RescueWhenDue(context.Background(), pendingJobID, func() {})
				}()
				// The processor runs on a goroutine of the agent: a check here
				// does not stop the test.
				s.NoError(j.Abort(ctx, "apply failed"))

				return nil, errors.New("apply failed, so the change was rolled back")
			},
			setup: func() {
				s.settled(errors.New("timeout"))
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			order = nil
			done = make(chan struct{})
			agent.SetAgentProcessorFn(s.agent, "test", tc.processor)
			s.jobs.EXPECT().
				HasJobResponse(gomock.Any(), pendingJobID, gomock.Any()).
				Return(false, nil)
			s.jobs.EXPECT().GetJobData(gomock.Any(), "jobs."+pendingJobID).Return(signedJob(`{
				"id": "`+pendingJobID+`", "subject": "jobs.modify.host.test-agent", "operation": {"type": "test.do", "data": {}}}`), nil)
			s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
				types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).Return(nil)
			s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
				types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).Return(nil)
			s.jobs.EXPECT().WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
				gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, _, _ string, _ []byte, status types.AgentJobStatus,
					msg string, _ job.ErrorCode, changed *bool, _ []types.Step, _ bool,
				) error {
					if status == types.AgentJobStatusPending && tc.interleave {
						// The confirm of the first change arrives now.
						_, _, confirmErr := s.store.Confirm(context.Background(), holderJobID)
						s.Require().NoError(confirmErr)
						go func() {
							defer close(done)
							_ = agent.ExportFinishConfirm(
								context.Background(), s.agent, holderJobID,
							)
						}()
						time.Sleep(50 * time.Millisecond)
						select {
						case <-done:
							s.Fail("the confirm finished while the repeat held the lock")
						default:
						}
						record("pending")
					}
					if status == types.AgentJobStatusPending {
						s.Contains(
							msg,
							"pending: the rescue rolls the change back at 2026-01-01T00:01:00Z",
						)
						if changed != nil {
							s.False(*changed, "a repeat changed nothing")
						}
					}

					return tc.writeErr
				})
			if tc.setup != nil {
				tc.setup()
			}
			tc.validateFunc(
				agent.ExportHandleJobMessage(
					context.Background(),
					s.agent,
					s.msg(tc.ackErr, !tc.repeat),
				),
			)
		})
	}
}

func (s *PendingPublicTestSuite) TestConfirm() {
	tests := []struct {
		name         string
		op           string
		data         string
		setup        func()
		validateFunc func(json.RawMessage, error)
	}{
		{
			name: "when the change is pending, it is confirmed and the job gets its final result",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.SaveResult(pendingJobID, []byte(`{"changed":true}`)))
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(),
					[]byte(
						`{"changed":true}`,
					), types.AgentJobStatusCompleted, "", job.ErrorCode(""),
					gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(errors.New("down"))
			},
			validateFunc: func(out json.RawMessage, err error) {
				s.Require().NoError(err)
				s.JSONEq(`{"job_id":"`+pendingJobID+`","confirmed":true}`, string(out))
				confirming, err := s.store.Confirming()
				s.Require().NoError(err)
				s.Empty(confirming, "a finished confirm leaves no snapshot")
			},
		},
		{
			name: "when a repeat waits for the change, it is completed with no change of its own",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.Follow(pendingJobID, holderJobID, []byte(`{"n":1}`)))
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(),
					gomock.Any(), types.AgentJobStatusCompleted, "", job.ErrorCode(""),
					gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
				s.jobs.EXPECT().WriteJobResponse(gomock.Any(), holderJobID, gomock.Any(),
					[]byte(`{"n":1}`), types.AgentJobStatusCompleted, "", job.ErrorCode(""),
					gomock.Cond(func(changed *bool) bool { return changed != nil && !*changed }),
					gomock.Any(), gomock.Any()).Return(nil)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), gomock.Any(),
					types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(nil).Times(2)
			},
			validateFunc: func(_ json.RawMessage, err error) {
				s.Require().NoError(err)
				confirming, err := s.store.Confirming()
				s.Require().NoError(err)
				s.Empty(confirming)
			},
		},
		{
			name: "when the event of a repeat cannot be written, the agent logs it",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.Follow(pendingJobID, holderJobID, nil))
				s.settled(jetstream.ErrKeyNotFound)
				logs := &bytes.Buffer{}
				agent.SetAgentLogger(s.agent, slog.New(slog.NewTextHandler(logs, nil)))
				s.jobs.EXPECT().WriteJobResponse(gomock.Any(), gomock.Any(), gomock.Any(),
					gomock.Any(), types.AgentJobStatusCompleted, "", job.ErrorCode(""),
					gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(2)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).Return(nil)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), holderJobID,
					types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(errors.New("down"))
				s.T().Cleanup(func() {
					s.Contains(logs.String(), "failed to write the confirmed event of a repeat")
				})
			},
			validateFunc: func(_ json.RawMessage, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the result of a repeat cannot be written, the confirm stays",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.Follow(pendingJobID, holderJobID, nil))
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(),
					gomock.Any(), types.AgentJobStatusCompleted, gomock.Any(), gomock.Any(),
					gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).Return(nil)
				s.jobs.EXPECT().WriteJobResponse(gomock.Any(), holderJobID, gomock.Any(),
					gomock.Any(), types.AgentJobStatusCompleted, gomock.Any(), gomock.Any(),
					gomock.Any(), gomock.Any(), gomock.Any()).Return(errors.New("down"))
			},
			validateFunc: func(_ json.RawMessage, err error) {
				s.ErrorContains(err, "write the result of "+holderJobID)
				confirming, err := s.store.Confirming()
				s.Require().NoError(err)
				s.Equal([]string{pendingJobID}, confirming)
			},
		},
		{
			name: "when the result of a repeat does not read, the confirm stays",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.Follow(pendingJobID, holderJobID, []byte(`{"n":1}`)))
				failing := failfs.New(s.fs)
				s.Require().NoError(failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, p *failfs.FailParam) error {
						if fn == avfs.FnReadFile && strings.Contains(p.Path, "/followers/") {
							return errors.New("unreadable")
						}

						return nil
					},
				))
				s.agent.SetPending(rescue.NewAt(
					failing,
					s.run,
					rescue.Dir,
					func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) },
				).OnPlatform("debian"),
					time.Minute, s.state, "file-state")
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(),
					gomock.Any(), types.AgentJobStatusCompleted, gomock.Any(), gomock.Any(),
					gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).Return(nil)
			},
			validateFunc: func(_ json.RawMessage, err error) {
				s.ErrorContains(err, "read the result of "+holderJobID+": unreadable")
				confirming, err := s.store.Confirming()
				s.Require().NoError(err)
				s.Equal([]string{pendingJobID}, confirming)
			},
		},
		{
			name: "when the records cannot be settled, it is an error and the confirm stays",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				s.settled(errors.New("timeout"))
			},
			validateFunc: func(_ json.RawMessage, err error) {
				s.ErrorContains(err, "settle the records of "+pendingJobID)
				confirming, err := s.store.Confirming()
				s.Require().NoError(err)
				s.Equal([]string{pendingJobID}, confirming)
			},
		},
		{
			name: "when the final result cannot be written, the confirm stays and comes again",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.SaveResult(pendingJobID, []byte(`{"changed":true}`)))
				s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound).Times(2)
				gomock.InOrder(
					s.jobs.EXPECT().
						WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
							types.AgentJobStatusCompleted, gomock.Any(), gomock.Any(),
							gomock.Any(), gomock.Any(), gomock.Any()).
						Return(errors.New("down")),
					s.jobs.EXPECT().
						WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(),
							[]byte(`{"changed":true}`), types.AgentJobStatusCompleted,
							gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil),
				)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).Return(nil)
				_, err := agent.ExportProcessJobOperation(s.agent, job.Request{
					Category: job.PendingCategory, Operation: job.PendingConfirm,
					Data: json.RawMessage(`{"job_id":"` + pendingJobID + `"}`),
				})
				s.ErrorContains(err, "write the result of "+pendingJobID)
				confirming, err := s.store.Confirming()
				s.Require().NoError(err)
				s.Equal([]string{pendingJobID}, confirming, "the snapshot and the result stay")
			},
			validateFunc: func(out json.RawMessage, err error) {
				s.Require().NoError(err)
				s.JSONEq(`{"job_id":"`+pendingJobID+`","confirmed":true}`, string(out))
				confirming, err := s.store.Confirming()
				s.Require().NoError(err)
				s.Empty(confirming)
			},
		},
		{
			name: "when the snapshot of a confirm cannot be removed, it is an error and stays",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				failing := failfs.New(memfs.New())
				store := rescue.NewAt(failing, s.run, rescue.Dir, time.Now).OnPlatform("debian")
				s.agent.SetPending(store, time.Minute, s.state, "file-state")
				j := &rescue.Job{
					ID:       pendingJobID,
					Hostname: "web-1",
					Delay:    time.Minute,
					Store:    store,
				}
				s.Require().NoError(j.Begin(context.Background(), "netconfig", "update", nil))
				_ = failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == avfs.FnRemoveAll {
							return errors.New("busy")
						}

						return nil
					},
				)
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
						types.AgentJobStatusCompleted, gomock.Any(), gomock.Any(),
						gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).Return(nil)
			},
			validateFunc: func(_ json.RawMessage, err error) {
				s.ErrorContains(err, "remove the snapshot of "+pendingJobID)
			},
		},
		{
			name: "when the snapshot cannot be renamed, the confirm fails",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				failing := failfs.New(s.fs)
				_ = failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == avfs.FnRename {
							return &os.LinkError{Op: "rename", Err: fs.ErrPermission}
						}

						return nil
					},
				)
				store := rescue.NewAt(failing, s.run, rescue.Dir, time.Now).OnPlatform("debian")
				s.agent.SetPending(store, time.Minute, s.state, "file-state")
			},
			validateFunc: func(_ json.RawMessage, err error) {
				s.ErrorContains(err, "confirm "+pendingJobID)
				s.ErrorIs(err, fs.ErrPermission)
			},
		},
		{
			name: "when the final result cannot be written, it is an error",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
						gomock.Any(),
						gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("down"))
			},
			validateFunc: func(_ json.RawMessage, err error) {
				s.ErrorContains(err, "write the result of "+pendingJobID)
			},
		},
		{
			name: "when the change was confirmed before, the confirm changes nothing",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			validateFunc: func(out json.RawMessage, err error) {
				s.Require().NoError(err)
				s.JSONEq(`{"job_id":"`+pendingJobID+`","confirmed":false}`, string(out))
			},
		},
		{
			name: "when the rescue rolled the change back, the confirm is a no-op",
			op:   job.PendingConfirm,
			data: `{"job_id":"` + pendingJobID + `"}`,
			setup: func() {
				s.begin()
				_, err := s.store.Rescue(context.Background(), pendingJobID, "")
				s.Require().NoError(err)
			},
			validateFunc: func(out json.RawMessage, err error) {
				s.Require().NoError(err)
				s.JSONEq(`{"job_id":"`+pendingJobID+`","confirmed":false}`, string(out))
			},
		},
		{
			name: "when the job is not an ID, the confirm is an error",
			op:   job.PendingConfirm,
			data: `{"job_id":"../x"}`,
			validateFunc: func(_ json.RawMessage, err error) {
				s.ErrorContains(err, "confirm ../x")
			},
		},
		{
			name: "when the confirm has no job, it is an error",
			op:   job.PendingConfirm,
			data: `{}`,
			validateFunc: func(_ json.RawMessage, err error) {
				s.ErrorContains(err, "needs the job_id")
			},
		},
		{
			name: "when the operation is not a confirm, it is an error",
			op:   "other",
			validateFunc: func(_ json.RawMessage, err error) {
				s.ErrorContains(err, "unsupported pending operation: other")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.setup != nil {
				tc.setup()
			}
			tc.validateFunc(agent.ExportProcessJobOperation(s.agent, job.Request{
				Category: job.PendingCategory, Operation: tc.op, Data: json.RawMessage(tc.data),
			}))
		})
	}
}

func (s *PendingPublicTestSuite) TestReport() {
	tests := []struct {
		name  string
		times int
		setup func()
		// wantErr is the error of each run, which the status of agent-pending has.
		wantErr string
	}{
		{
			name: "when a pending result was not written, it is written and marked",
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.SaveResult(pendingJobID, []byte(`{}`)))
				s.Require().NoError(s.store.MarkHandled(pendingJobID))
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
						types.AgentJobStatusPending, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.T().Cleanup(func() { s.True(s.store.Announced(pendingJobID)) })
			},
		},
		{
			name: "when the result of a change does not read, it is announced with no data",
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.MarkHandled(pendingJobID))
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), nil,
						types.AgentJobStatusPending, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.T().Cleanup(func() { s.True(s.store.Announced(pendingJobID)) })
			},
			wantErr: "announced with no data: ",
		},
		{
			name: "when the pending result cannot be written, it is tried again later",
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.SaveResult(pendingJobID, []byte(`{}`)))
				s.Require().NoError(s.store.MarkHandled(pendingJobID))
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
						types.AgentJobStatusPending, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("down"))
			},
			wantErr: "report the pending change of ",
		},
		{
			name: "when a change is announced, or its job runs still, nothing is written",
			setup: func() {
				s.begin()
				other := &rescue.Job{ID: "b" + pendingJobID[1:], Delay: time.Minute, Store: s.store}
				s.Require().NoError(other.Begin(context.Background(), "netconfig", "x", nil))
				s.Require().NoError(s.store.MarkHandled(pendingJobID))
				s.Require().NoError(s.store.MarkAnnounced(pendingJobID))
			},
		},
		{
			name: "when the rescue ran, the job fails as rolled back and the rescue is forgotten",
			setup: func() {
				s.begin()
				_, err := s.store.Rescue(context.Background(), pendingJobID, "")
				s.Require().NoError(err)
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
						types.AgentJobStatusFailed,
						"rolled back: the controller did not hear from web-1 within 1m0s",
						job.ErrorCodeRolledBack, gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).Return(nil)
				s.T().Cleanup(func() {
					rolled, err := s.store.RolledBack()
					s.NoError(err)
					s.Empty(rolled)
				})
			},
		},
		{
			name: "when the rescue had a reason and failed steps, the result says so",
			setup: func() {
				j := &rescue.Job{ID: pendingJobID, Delay: time.Minute, Store: s.store}
				s.Require().NoError(j.Begin(context.Background(), "netconfig", "update",
					[]rescue.File{{Path: "/etc/netplan/osapi-x.yaml", Existed: true}}))
				_, err := s.store.Rescue(
					context.Background(),
					pendingJobID,
					"the host started again",
				)
				s.Require().NoError(err)
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
						types.AgentJobStatusFailed, gomock.Any(), job.ErrorCodeRolledBack,
						gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, _ []byte, _ types.AgentJobStatus,
						msg string, _ job.ErrorCode, _ *bool, _ []types.Step, _ bool,
					) error {
						s.Contains(
							msg,
							"rolled back: the host started again; put back /etc/netplan/osapi-x.yaml: no copy from before the change",
						)

						return errors.New("down")
					})
				s.T().Cleanup(func() {
					rolled, err := s.store.RolledBack()
					s.NoError(err)
					s.Len(rolled, 1, "a rollback that was not reported stays")
				})
			},
			wantErr: "report the rollback of ",
		},
		{
			name: "when the store cannot be read, the reporter goes on",
			setup: func() {
				failing := failfs.New(memfs.New())
				_ = failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == avfs.FnReadDir {
							return errors.New("denied")
						}

						return nil
					},
				)
				store := rescue.NewAt(failing, s.run, rescue.Dir, time.Now).OnPlatform("debian")
				s.agent.SetPending(store, 0, nil, "")
			},
			wantErr: "read the confirms: ",
		},
		{
			name: "when a confirm did not finish, as after a restart, the reporter finishes it",
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.SaveResult(pendingJobID, []byte(`{"ok":true}`)))
				_, _, err := s.store.Confirm(context.Background(), pendingJobID)
				s.Require().NoError(err)
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), []byte(`{"ok":true}`),
						types.AgentJobStatusCompleted, gomock.Any(), gomock.Any(),
						gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).Return(nil)
				s.T().Cleanup(func() {
					confirming, err := s.store.Confirming()
					s.NoError(err)
					s.Empty(confirming)
				})
			},
		},
		{
			name: "when a confirm cannot be finished, the snapshot stays for the next pass",
			setup: func() {
				s.begin()
				_, _, err := s.store.Confirm(context.Background(), pendingJobID)
				s.Require().NoError(err)
				s.settled(errors.New("timeout"))
				s.T().Cleanup(func() {
					confirming, err := s.store.Confirming()
					s.NoError(err)
					s.Equal([]string{pendingJobID}, confirming)
				})
			},
			wantErr: "finish the confirm of ",
		},
		{
			name: "when a confirm has no readable change, the reporter goes on and the snapshot stays",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll(rescue.Dir+"/"+pendingJobID+".confirm", 0o700))
				s.T().Cleanup(func() {
					confirming, err := s.store.Confirming()
					s.NoError(err)
					s.Equal([]string{pendingJobID}, confirming)
				})
			},
			wantErr: "finish the confirm of ",
		},
		{
			name:  "when the report cannot be marked, the result is still written",
			times: 1,
			setup: func() {
				failing := failfs.New(memfs.New())
				store := rescue.NewAt(failing, s.run, rescue.Dir, time.Now).OnPlatform("debian")
				s.agent.SetPending(store, time.Minute, s.state, "file-state")
				j := &rescue.Job{
					ID:       pendingJobID,
					Hostname: "web-1",
					Delay:    time.Minute,
					Store:    store,
				}
				s.Require().NoError(j.Begin(context.Background(), "netconfig", "update", nil))
				_, err := store.Rescue(context.Background(), pendingJobID, "")
				s.Require().NoError(err)
				_ = failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, p *failfs.FailParam) error {
						if fn == avfs.FnOpenFile && strings.HasSuffix(p.Path, ".reported") {
							return errors.New("full")
						}

						return nil
					},
				)
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
						types.AgentJobStatusFailed, gomock.Any(), job.ErrorCodeRolledBack,
						gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).Return(nil)
			},
		},
		{
			name:  "when what the rescue kept cannot be removed, the result is written once",
			times: 3,
			setup: func() {
				failing := failfs.New(memfs.New())
				store := rescue.NewAt(failing, s.run, rescue.Dir, time.Now).OnPlatform("debian")
				s.agent.SetPending(store, time.Minute, s.state, "file-state")
				j := &rescue.Job{
					ID:       pendingJobID,
					Hostname: "web-1",
					Delay:    time.Minute,
					Store:    store,
				}
				s.Require().NoError(j.Begin(context.Background(), "netconfig", "update",
					[]rescue.File{{Path: "/etc/netplan/osapi-x.yaml"}}))
				_, err := store.Rescue(context.Background(), pendingJobID, "")
				s.Require().NoError(err)
				_ = failing.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == avfs.FnRemoveAll {
							return errors.New("permission denied")
						}

						return nil
					},
				)
				s.state.EXPECT().KVGet(gomock.Any(), "file-state", gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound).Times(1)
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
						types.AgentJobStatusFailed, gomock.Any(), job.ErrorCodeRolledBack,
						gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).Times(1)
				s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), pendingJobID,
					types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).Return(nil).Times(1)
				s.T().Cleanup(func() { s.True(store.Reported(pendingJobID)) })
			},
			wantErr: "remove the rescue of ",
		},
		{
			name: "when a repeat waits for a change that the rescue rolled back, it fails too",
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.Follow(pendingJobID, holderJobID, nil))
				_, err := s.store.Rescue(context.Background(), pendingJobID, "")
				s.Require().NoError(err)
				s.settled(jetstream.ErrKeyNotFound)
				for _, id := range []string{pendingJobID, holderJobID} {
					s.jobs.EXPECT().
						WriteJobResponse(gomock.Any(), id, gomock.Any(), gomock.Any(),
							types.AgentJobStatusFailed, gomock.Any(), job.ErrorCodeRolledBack,
							gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil)
					s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), id,
						types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).Return(nil)
				}
				s.T().Cleanup(func() {
					rolled, err := s.store.RolledBack()
					s.NoError(err)
					s.Empty(rolled)
				})
			},
		},
		{
			name: "when the events of a rollback cannot be written, the agent logs them",
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.Follow(pendingJobID, holderJobID, nil))
				_, err := s.store.Rescue(context.Background(), pendingJobID, "")
				s.Require().NoError(err)
				s.settled(jetstream.ErrKeyNotFound)
				logs := &bytes.Buffer{}
				agent.SetAgentLogger(s.agent, slog.New(slog.NewTextHandler(logs, nil)))
				for _, id := range []string{pendingJobID, holderJobID} {
					s.jobs.EXPECT().
						WriteJobResponse(gomock.Any(), id, gomock.Any(), gomock.Any(),
							types.AgentJobStatusFailed, gomock.Any(), job.ErrorCodeRolledBack,
							gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil)
					s.jobs.EXPECT().WriteStatusEvent(gomock.Any(), id,
						types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).
						Return(errors.New("down"))
				}
				s.T().Cleanup(func() {
					s.Equal(
						2,
						strings.Count(logs.String(), "failed to write the rolled back event"),
					)
				})
			},
		},
		{
			name: "when the failure of a repeat cannot be written, the rollback is reported later",
			setup: func() {
				s.begin()
				s.Require().NoError(s.store.Follow(pendingJobID, holderJobID, nil))
				_, err := s.store.Rescue(context.Background(), pendingJobID, "")
				s.Require().NoError(err)
				s.settled(jetstream.ErrKeyNotFound)
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), pendingJobID, gomock.Any(), gomock.Any(),
						types.AgentJobStatusFailed, gomock.Any(), job.ErrorCodeRolledBack,
						gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.jobs.EXPECT().
					WriteJobResponse(gomock.Any(), holderJobID, gomock.Any(), gomock.Any(),
						types.AgentJobStatusFailed, gomock.Any(), job.ErrorCodeRolledBack,
						gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("down"))
				s.T().Cleanup(func() { s.False(s.store.Reported(pendingJobID)) })
			},
			wantErr: "report the rollback of ",
		},
		{
			name: "when the records cannot be settled, the rollback is reported later",
			setup: func() {
				s.begin()
				_, err := s.store.Rescue(context.Background(), pendingJobID, "")
				s.Require().NoError(err)
				s.settled(errors.New("timeout"))
			},
			wantErr: "report the rollback of ",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			tc.setup()
			for range max(tc.times, 1) {
				// The reconcile that runs it has a span.
				ctx, reconcile := otel.Tracer("test").Start(context.Background(), "reconcile")
				err := agent.ExportReportPending(ctx, s.agent)
				reconcile.End()
				if tc.wantErr != "" {
					s.ErrorContains(err, tc.wantErr)
				} else {
					s.NoError(err)
				}
			}
			names := make([]string, 0, len(recorder.Ended()))
			for _, span := range recorder.Ended() {
				names = append(names, span.Name())
			}
			s.Contains(names, "pending.report")
		})
	}
}

func (s *PendingPublicTestSuite) TestFinishConfirm() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when no confirm began, another caller finished it and nothing is written",
			validateFunc: func() {
				s.NoError(agent.ExportFinishConfirm(context.Background(), s.agent, pendingJobID))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *PendingPublicTestSuite) TestNoStore() {
	s.Run("when the agent has no store, no change can be pending", func() {
		a := newTestAgent(newTestAgentParams{jobClient: s.jobs, streamName: "test-stream"})
		s.Nil(agent.ExportPendingJob(a, pendingJobID))
		s.NoError(
			agent.ExportSettle(
				context.Background(),
				a,
				[]rescue.File{{Path: "/etc/netplan/osapi-x.yaml"}},
				pendingJobID,
			),
		)
	})
}

func (s *PendingPublicTestSuite) TestDelay() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a delay is set, a change waits it: agent.pending.rescue_after",
			validateFunc: func() {
				s.agent.SetPending(s.store, 90*time.Second, s.state, "file-state")
				s.Equal(90*time.Second, agent.ExportPendingJob(s.agent, pendingJobID).Delay)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestPendingPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PendingPublicTestSuite))
}

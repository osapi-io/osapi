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

package agentcmd_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	// The rescue of netconfig is a declaration of the behavior, so the
	// tests of a netplan change register it.
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/cli/commands/agentcmd"
	"github.com/osapi-io/osapi/internal/cli/commands/agentcmd/mocks"
	"github.com/osapi-io/osapi/internal/rescue"
	_ "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig"
)

const rescueJob = "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"

type RescuePublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	run  *mocks.MockRunner
	fs   avfs.VFS
}

func (s *RescuePublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.run = mocks.NewMockRunner(s.ctrl)
	s.fs = memfs.New()
}

// pending writes a pending change of job that touched no file. A rescue by
// the command stops the unit first, and one by the unit itself does not.
func (s *RescuePublicTestSuite) pending(
	stops bool,
	due time.Time,
) {
	s.Require().NoError(s.fs.MkdirAll(rescue.Dir+"/"+rescueJob, 0o700))
	s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
	s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
		Return("", nil).AnyTimes()
	data, err := json.Marshal(rescue.Change{JobID: rescueJob, Behavior: "netconfig", RescueAt: due})
	s.Require().NoError(err)
	s.Require().NoError(s.fs.WriteFile(rescue.Dir+"/"+rescueJob+"/change.json", data, 0o600))
	if stops {
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).Return("", nil)
	}
}

// movedConf is a conf file of sysctl in the directory that
// behaviors.sysctl.dir moves the files to.
const movedConf = "/srv/sysctl.d/osapi-net.ipv4.ip_forward.conf"

// movedSysctl sets behaviors.sysctl.dir to the directory of movedConf, and
// writes a pending change of sysctl that wrote movedConf, which did not
// exist before it. The rescue unit kept its copy, which has no file.
func (s *RescuePublicTestSuite) movedSysctl() {
	behavior.Lookup(sysctl.Behavior.Name()).
		SetSettings(sysctl.Settings{Dir: filepath.Dir(movedConf)})
	s.T().Cleanup(func() { behavior.Lookup(sysctl.Behavior.Name()).SetSettings(nil) })
	s.Require().NoError(s.fs.MkdirAll(rescue.Dir+"/"+rescueJob, 0o700))
	s.Require().NoError(s.fs.MkdirAll(rescue.RescueDir+"/"+rescueJob+"/before", 0o700))
	s.Require().NoError(s.fs.MkdirAll(filepath.Dir(movedConf), 0o755))
	s.Require().NoError(s.fs.WriteFile(movedConf, []byte("net.ipv4.ip_forward = 1\n"), 0o644))
	data, err := json.Marshal(rescue.Change{
		JobID: rescueJob, Behavior: "sysctl", Files: []rescue.File{{Path: movedConf}},
	})
	s.Require().NoError(err)
	s.Require().NoError(s.fs.WriteFile(rescue.Dir+"/"+rescueJob+"/change.json", data, 0o600))
	s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).Return("", nil)
}

func (s *RescuePublicTestSuite) TestRescue() {
	tests := []struct {
		name    string
		in      agentcmd.RescueInput
		pending bool
		waits   bool
		// future is whether the rescue time of the change is an hour ahead.
		future bool
		// cancelled is whether the unit is stopped before its rescue time.
		cancelled bool
		// check is whether the agent asked for the check of a new config.
		check bool
		// notify is whether the command can tell systemd.
		notify bool
		// tracerErr is the error of the tracer of the agent.
		tracerErr error
		// setup puts more on the host before the rescue.
		setup        func()
		wantReady    bool
		wantTarget   string
		validateFunc func(agentcmd.RescueOutput, error)
	}{
		{
			name:       "when the tracer cannot start, the change is still rolled back, with no span",
			in:         agentcmd.RescueInput{Job: rescueJob},
			pending:    true,
			tracerErr:  errors.New("no exporter"),
			wantTarget: rescueJob,
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{rescueJob}, got.RolledBack)
			},
		},
		{
			name:       "when the job's change is pending, it is rolled back and audited",
			in:         agentcmd.RescueInput{Job: rescueJob},
			pending:    true,
			wantTarget: rescueJob,
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{rescueJob}, got.RolledBack)
			},
		},
		{
			name:       "when behaviors.sysctl.dir moved the conf files, the rescue removes the one that the change wrote there",
			in:         agentcmd.RescueInput{Job: rescueJob},
			setup:      s.movedSysctl,
			wantTarget: rescueJob,
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{rescueJob}, got.RolledBack)
				_, err = s.fs.Stat(movedConf)
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		{
			name: "when the controller confirmed it first, nothing is rolled back",
			in:   agentcmd.RescueInput{Job: rescueJob},
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Empty(got.RolledBack)
			},
		},
		{
			name:       "when --all is given, each pending change is rolled back and audited",
			in:         agentcmd.RescueInput{All: true},
			pending:    true,
			wantTarget: "all",
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{rescueJob}, got.RolledBack)
			},
		},
		{
			name: "when --all finds nothing, nothing is rolled back",
			in:   agentcmd.RescueInput{All: true},
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{}, got.RolledBack)
			},
		},
		{
			name:       "when the unit waits for a change that is due, it is rolled back and audited",
			in:         agentcmd.RescueInput{Job: rescueJob, Wait: true},
			pending:    true,
			waits:      true,
			wantTarget: rescueJob,
			notify:     true,
			wantReady:  true,
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{rescueJob}, got.RolledBack)
			},
		},
		{
			name:       "when the unit does not run under systemd, it rolls back and tells no one",
			in:         agentcmd.RescueInput{Job: rescueJob, Wait: true},
			pending:    true,
			waits:      true,
			wantTarget: rescueJob,
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{rescueJob}, got.RolledBack)
			},
		},
		{
			name:      "when the unit is stopped before its time, it ends clean and rolls back nothing",
			in:        agentcmd.RescueInput{Job: rescueJob, Wait: true},
			pending:   true,
			waits:     true,
			future:    true,
			cancelled: true,
			notify:    true,
			wantReady: true,
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{}, got.RolledBack)
			},
		},
		{
			name:  "when the check is asked for, the config is checked and nothing is rolled back",
			in:    agentcmd.RescueInput{Job: rescueJob, Check: true},
			check: true,
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{}, got.RolledBack)
			},
		},
		{
			name: "when the check has no request, it is an error",
			in:   agentcmd.RescueInput{Job: rescueJob, Check: true},
			validateFunc: func(_ agentcmd.RescueOutput, err error) {
				s.ErrorContains(err, "no pending check for job")
			},
		},
		{
			name: "when the controller confirmed it before the unit's time, nothing is rolled back",
			in:   agentcmd.RescueInput{Job: rescueJob, Wait: true},
			validateFunc: func(got agentcmd.RescueOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]string{}, got.RolledBack)
			},
		},
		{
			name: "when the unit waits for a job that is not an ID, it is an error",
			in:   agentcmd.RescueInput{Job: "a.b", Wait: true},
			validateFunc: func(_ agentcmd.RescueOutput, err error) {
				s.ErrorContains(err, "not a job ID")
			},
		},
		{
			name: "when neither is given, it is an error",
			validateFunc: func(_ agentcmd.RescueOutput, err error) {
				s.ErrorContains(err, "name the job with --job")
			},
		},
		{
			name: "when the job is not an ID, it is an error",
			in:   agentcmd.RescueInput{Job: "a.b"},
			validateFunc: func(_ agentcmd.RescueOutput, err error) {
				s.ErrorContains(err, "not a job ID")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			due := time.Time{}
			if tc.future {
				due = time.Now().Add(time.Hour)
			}
			if tc.pending {
				s.pending(!tc.waits, due)
			}
			if tc.setup != nil {
				tc.setup()
			}
			if tc.check {
				s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
				s.Require().NoError(s.fs.MkdirAll(rescue.Dir+"/"+rescueJob+".check", 0o700))
				s.Require().NoError(s.fs.WriteFile(
					rescue.Dir+"/"+rescueJob+".check/request.json",
					[]byte(
						`{"behavior":"netconfig","path":"/etc/netplan/osapi-x.yaml","content":"eA=="}`,
					),
					0o600,
				))
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancelled {
				cancel()
			}
			var told []string
			notify := func(state string) error {
				told = append(told, state)

				return nil
			}
			if !tc.notify {
				notify = nil
			}
			// The tracer of the deps is the global provider, as
			// tracing.InitTracer sets it. stopped is the spans that had
			// ended when the rescue stopped the tracer, or -1 for no stop.
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			defer otel.SetTracerProvider(previous)
			service, stopped := "", -1
			tracer := func(_ context.Context, name string) (func(context.Context) error, error) {
				if tc.tracerErr != nil {
					return nil, tc.tracerErr
				}
				service = name
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
				)

				return func(context.Context) error {
					stopped = len(recorder.Ended())
					return nil
				}, nil
			}
			var entries []audit.Entry
			w := auditmocks.NewMockWriter(gomock.NewController(s.T()))
			w.EXPECT().Write(gomock.Any(), audittest.Action("pending.rescue")).
				DoAndReturn(func(_ context.Context, e audit.Entry) error {
					entries = append(entries, e)

					return nil
				}).
				AnyTimes()

			got, err := agentcmd.Rescue(ctx, agentcmd.Deps{
				FS:       s.fs,
				Runner:   s.run,
				Platform: "debian",
				Audit:    w.Write,
				Notify:   notify,
				Tracer:   tracer,
				Logger:   slog.New(slog.DiscardHandler),
			}, tc.in)

			tc.validateFunc(got, err)
			if tc.wantReady {
				s.Equal([]string{"READY=1"}, told)
			} else {
				s.Empty(told)
			}
			spans := recorder.Ended()
			if tc.tracerErr != nil {
				s.Empty(spans)
				s.Equal(-1, stopped)
			} else {
				s.Equal("osapi-agent", service)
				s.Require().NotEmpty(spans)
				s.Equal("pending.rescue_command", spans[len(spans)-1].Name())
				s.Equal(len(spans), stopped)
			}
			if tc.wantTarget == "" {
				s.Empty(entries)

				return
			}
			s.Require().Len(entries, 1)
			s.Equal(audit.ActorLocal, entries[0].Actor)
			s.Equal("pending.rescue", entries[0].Action)
			s.Equal(tc.wantTarget, entries[0].Target)
			s.Equal("rolled back: "+rescueJob, entries[0].RequestSummary)
		})
	}
}

func TestRescuePublicTestSuite(t *testing.T) {
	suite.Run(t, new(RescuePublicTestSuite))
}

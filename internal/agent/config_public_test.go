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
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/avfs/avfs"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

func (s *AgentPublicTestSuite) TestApplyConfig() {
	// expect expects cfg, and its timeline event config_applied with the text
	// event, when event is not "".
	expect := func(cfg job.AgentConfig, event string) {
		s.mockJobClient.EXPECT().GetAgentConfig(gomock.Any(), "m-1", gomock.Any()).Return(cfg, nil)
		if event != "" {
			s.mockJobClient.EXPECT().
				WriteAgentTimelineEvent(gomock.Any(), "m-1", gomock.Any(), "config_applied", event, gomock.Any()).
				Return(nil)
		}
	}
	web := map[string]string{"group": "web"}
	// level is the log level of the agent of the row that sets one.
	var level *slog.LevelVar
	// consumerCtx is the context of the consumers of the row that runs
	// them.
	var consumerCtx context.Context

	tests := []struct {
		name string
		// labels and maxJobs are of the agent's config file.
		labels  map[string]string
		maxJobs int
		// taken is the version file of the agent before the row, when it
		// has one, and wantTaken its content after the row, when it is set.
		taken     string
		wantTaken string
		// factsInterval is the facts interval of the file, when the row
		// sets one.
		factsInterval string
		// setup expects the config of the row, and may apply one before it.
		setup func(a *agent.Agent)
		// wantErr is the error of the run, which the status of agent-config
		// has.
		wantErr      string
		validateFunc func(a *agent.Agent, labels map[string]string, version int)
	}{
		{
			name:   "when the config is older than the version that the agent took, it refuses it",
			labels: map[string]string{"group": "db"},
			taken:  "5",
			setup: func(*agent.Agent) {
				expect(job.AgentConfig{Version: 3, Labels: web}, "")
			},
			wantTaken: "5",
			wantErr:   "refused the config version 3, older than 5",
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(map[string]string{"group": "db"}, labels)
				s.Zero(version)
			},
		},
		{
			name:   "when the agent starts again, it applies the version that it took again",
			labels: map[string]string{"group": "db"},
			taken:  "2",
			setup: func(*agent.Agent) {
				expect(
					job.AgentConfig{Version: 2, Labels: web},
					"config version 2, labels group=web, max jobs 5, log level info, facts interval 1m0s",
				)
			},
			wantTaken: "2",
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(web, labels)
				s.Equal(2, version)
			},
		},
		{
			name:   "when a newer config applies, the agent keeps its version",
			labels: map[string]string{"group": "db"},
			taken:  "2",
			setup: func(*agent.Agent) {
				expect(
					job.AgentConfig{Version: 4, Labels: web},
					"config version 4, labels group=web, max jobs 5, log level info, facts interval 1m0s",
				)
			},
			wantTaken: "4",
			validateFunc: func(_ *agent.Agent, _ map[string]string, version int) {
				s.Equal(4, version)
			},
		},
		{
			name:   "when the config removes a key of the join token, the agent drops it",
			labels: map[string]string{"group": "web", "track": "t26"},
			setup: func(*agent.Agent) {
				expect(
					job.AgentConfig{
						Version: 1, Labels: map[string]string{"team": "a"},
						RemovedLabels: []string{"group"},
					},
					"config version 1, labels team=a,track=t26, max jobs 5, log level info, facts interval 1m0s",
				)
			},
			validateFunc: func(_ *agent.Agent, labels map[string]string, _ int) {
				s.Equal(map[string]string{"team": "a", "track": "t26"}, labels)
			},
		},
		{
			name:   "when the version file does not parse, it keeps the labels",
			labels: map[string]string{"group": "db"},
			taken:  "x",
			setup: func(*agent.Agent) {
				expect(job.AgentConfig{Version: 4, Labels: web}, "")
			},
			wantErr: "the version of the agent's config: parse ",
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(map[string]string{"group": "db"}, labels)
				s.Zero(version)
			},
		},
		{
			name:   "when the version file does not read, it keeps the labels",
			labels: map[string]string{"group": "db"},
			setup: func(a *agent.Agent) {
				agent.SetAppFs(a, failingOn(s.appFs, avfs.FnOpenFile))
				expect(job.AgentConfig{Version: 4, Labels: web}, "")
			},
			wantErr: "the version of the agent's config: read ",
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(map[string]string{"group": "db"}, labels)
				s.Zero(version)
			},
		},
		{
			name:   "when the version does not write, it keeps the labels",
			labels: map[string]string{"group": "db"},
			setup: func(a *agent.Agent) {
				agent.SetAppFs(a, failingOn(s.appFs, avfs.FnRename))
				expect(job.AgentConfig{Version: 4, Labels: web}, "")
			},
			wantErr: "keep the version of the agent's config: ",
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(map[string]string{"group": "db"}, labels)
				s.Zero(version)
			},
		},
		{
			name:          "when the facts interval of the file does not parse, it refuses the config",
			labels:        map[string]string{"group": "db"},
			factsInterval: "soon",
			setup: func(*agent.Agent) {
				expect(job.AgentConfig{Version: 1, Labels: web}, "")
			},
			wantErr: "agent.facts.interval: time: invalid duration",
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(map[string]string{"group": "db"}, labels)
				s.Zero(version)
			},
		},
		{
			name:   "when the facts interval of the config does not parse, it refuses the config",
			labels: map[string]string{"group": "db"},
			setup: func(*agent.Agent) {
				expect(job.AgentConfig{Version: 1, Labels: web, FactsInterval: "soon"}, "")
			},
			wantErr: "refused the config version 1: facts_interval: ",
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(map[string]string{"group": "db"}, labels)
				s.Zero(version)
			},
		},
		{
			name:   "when the log level of the config does not parse, it refuses the config",
			labels: map[string]string{"group": "db"},
			setup: func(*agent.Agent) {
				expect(job.AgentConfig{Version: 1, Labels: web, LogLevel: "loud"}, "")
			},
			wantErr: "refused the config version 1: ",
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(map[string]string{"group": "db"}, labels)
				s.Zero(version)
			},
		},
		{
			name:   "when the config cannot be read, it keeps the labels",
			labels: map[string]string{"group": "db"},
			setup: func(*agent.Agent) {
				s.mockJobClient.EXPECT().
					GetAgentConfig(gomock.Any(), "m-1", gomock.Any()).
					Return(job.AgentConfig{}, errors.New("nats down"))
			},
			wantErr: "read the agent's config: nats down",
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(map[string]string{"group": "db"}, labels)
				s.Zero(version)
			},
		},
		{
			name:   "when the version is the one that it applied, it changes nothing",
			labels: map[string]string{"group": "db"},
			setup: func(*agent.Agent) {
				expect(job.AgentConfig{}, "")
			},
			validateFunc: func(_ *agent.Agent, labels map[string]string, _ int) {
				s.Equal(map[string]string{"group": "db"}, labels)
			},
		},
		{
			name:    "when the config has new labels, they lie over the file's, and the timeline says so",
			labels:  map[string]string{"group": "db", "dc": "east"},
			maxJobs: 10,
			setup: func(*agent.Agent) {
				expect(
					job.AgentConfig{Version: 2, Labels: web},
					"config version 2, labels dc=east,group=web, max jobs 10, log level info, facts interval 1m0s",
				)
			},
			validateFunc: func(_ *agent.Agent, labels map[string]string, version int) {
				s.Equal(map[string]string{"group": "web", "dc": "east"}, labels)
				s.Equal(2, version)
			},
		},
		{
			name:    "when the config has max jobs, it replaces the file's",
			labels:  web,
			maxJobs: 10,
			setup: func(*agent.Agent) {
				expect(
					job.AgentConfig{Version: 1, Labels: web, MaxJobs: 2},
					"config version 1, labels group=web, max jobs 2, log level info, facts interval 1m0s",
				)
			},
			validateFunc: func(a *agent.Agent, _ map[string]string, _ int) {
				s.Equal(2, agent.ExportMaxJobs(a))
			},
		},
		{
			name:    "when a version has no max jobs, it gives the file's back",
			labels:  web,
			maxJobs: 10,
			setup: func(a *agent.Agent) {
				expect(
					job.AgentConfig{Version: 1, Labels: web, MaxJobs: 2},
					"config version 1, labels group=web, max jobs 2, log level info, facts interval 1m0s",
				)
				_, _, err := agent.ExportApplyConfig(a, "m-1")
				s.Require().NoError(err)
				expect(
					job.AgentConfig{Version: 2, Labels: web},
					"config version 2, labels group=web, max jobs 10, log level info, facts interval 1m0s",
				)
			},
			validateFunc: func(a *agent.Agent, _ map[string]string, _ int) {
				s.Equal(10, agent.ExportMaxJobs(a))
			},
		},
		{
			name:    "when the config has a log level, it replaces the file's at once",
			labels:  web,
			maxJobs: 10,
			setup: func(a *agent.Agent) {
				level = new(slog.LevelVar)
				a.SetLogLevel(level)
				expect(
					job.AgentConfig{Version: 1, Labels: web, LogLevel: types.LogDebug},
					"config version 1, labels group=web, max jobs 10, log level debug, facts interval 1m0s",
				)
			},
			validateFunc: func(*agent.Agent, map[string]string, int) {
				s.Equal(slog.LevelDebug, level.Level())
			},
		},
		{
			name:    "when a version has no log level, it gives the file's back",
			labels:  web,
			maxJobs: 10,
			setup: func(a *agent.Agent) {
				level = new(slog.LevelVar)
				a.SetLogLevel(level)
				expect(
					job.AgentConfig{Version: 1, Labels: web, LogLevel: types.LogDebug},
					"config version 1, labels group=web, max jobs 10, log level debug, facts interval 1m0s",
				)
				_, _, err := agent.ExportApplyConfig(a, "m-1")
				s.Require().NoError(err)
				expect(
					job.AgentConfig{Version: 2, Labels: web},
					"config version 2, labels group=web, max jobs 10, log level info, facts interval 1m0s",
				)
			},
			validateFunc: func(*agent.Agent, map[string]string, int) {
				s.Equal(slog.LevelInfo, level.Level())
			},
		},
		{
			name:    "when a second facts interval comes, the loop gets the newest",
			labels:  web,
			maxJobs: 10,
			setup: func(a *agent.Agent) {
				expect(
					job.AgentConfig{Version: 1, Labels: web, FactsInterval: "5m"},
					"config version 1, labels group=web, max jobs 10, log level info, facts interval 5m0s",
				)
				_, _, err := agent.ExportApplyConfig(a, "m-1")
				s.Require().NoError(err)
				expect(
					job.AgentConfig{Version: 2, Labels: web, FactsInterval: "10m"},
					"config version 2, labels group=web, max jobs 10, log level info, facts interval 10m0s",
				)
			},
			validateFunc: func(a *agent.Agent, _ map[string]string, _ int) {
				got, err := agent.ExportFactsInterval(a)
				s.NoError(err)
				s.Equal(10*time.Minute, got)
			},
		},
		{
			name:    "when a version has no facts interval, it gives the file's back",
			labels:  web,
			maxJobs: 10,
			setup: func(a *agent.Agent) {
				expect(
					job.AgentConfig{Version: 1, Labels: web, FactsInterval: "5m"},
					"config version 1, labels group=web, max jobs 10, log level info, facts interval 5m0s",
				)
				_, _, err := agent.ExportApplyConfig(a, "m-1")
				s.Require().NoError(err)
				expect(
					job.AgentConfig{Version: 2, Labels: web},
					"config version 2, labels group=web, max jobs 10, log level info, facts interval 1m0s",
				)
			},
			validateFunc: func(a *agent.Agent, _ map[string]string, _ int) {
				got, err := agent.ExportFactsInterval(a)
				s.NoError(err)
				s.Equal(time.Minute, got)
			},
		},
		{
			name:   "when the facts interval is not above zero, it is the file's",
			labels: web,
			setup: func(*agent.Agent) {
				expect(job.AgentConfig{Version: 1, Labels: web, FactsInterval: "0s"}, "")
			},
			validateFunc: func(a *agent.Agent, _ map[string]string, _ int) {
				got, err := agent.ExportFactsInterval(a)
				s.NoError(err)
				s.Equal(time.Minute, got)
			},
		},
		{
			name:   "when a new version has the same labels, it writes no event",
			labels: web,
			setup: func(*agent.Agent) {
				expect(job.AgentConfig{Version: 3, Labels: web}, "")
			},
			validateFunc: func(_ *agent.Agent, _ map[string]string, version int) {
				s.Equal(3, version)
			},
		},
		{
			name: "when the agent has no labels of its own, it takes the config's",
			setup: func(*agent.Agent) {
				s.mockJobClient.EXPECT().GetAgentConfig(gomock.Any(), "m-1", gomock.Any()).
					Return(job.AgentConfig{Version: 1, Labels: web}, nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(_ *agent.Agent, labels map[string]string, _ int) {
				s.Equal(web, labels)
			},
		},
		{
			name:   "when consumers run, they start again on the new labels",
			labels: map[string]string{"group": "db"},
			setup: func(a *agent.Agent) {
				ctx, cancel := context.WithCancel(context.Background())
				s.T().Cleanup(func() {
					cancel()
					agent.WaitAgentWG(a)
				})
				var consumerCancel context.CancelFunc
				consumerCtx, consumerCancel = context.WithCancel(ctx)
				agent.SetAgentLifecycle(ctx, consumerCtx, a, cancel, consumerCancel)
				s.mockJobClient.EXPECT().GetAgentConfig(gomock.Any(), "m-1", gomock.Any()).
					Return(job.AgentConfig{Version: 1, Labels: web}, nil)
				s.mockJobClient.EXPECT().
					WriteAgentTimelineEvent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), "test-stream", gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), "test-stream", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					AnyTimes()
			},
			validateFunc: func(_ *agent.Agent, labels map[string]string, _ int) {
				s.Equal(web, labels)
				// The consumers of the old labels stop.
				s.Error(consumerCtx.Err())
			},
		},
	}
	versionFile := filepath.Join(keyDir, agent.ConfigVersionFile)
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().NoError(s.appFs.MkdirAll(keyDir, 0o700))
			_ = s.appFs.Remove(versionFile)
			if tt.taken != "" {
				s.Require().NoError(avfs.WriteFile(s.appFs, versionFile, []byte(tt.taken), 0o640))
			}
			s.appConfig.Agent.Labels = tt.labels
			if tt.maxJobs > 0 {
				s.appConfig.Agent.MaxJobs = tt.maxJobs
			}
			if tt.factsInterval != "" {
				was := s.appConfig.Agent.Facts.Interval
				s.appConfig.Agent.Facts.Interval = tt.factsInterval
				defer func() { s.appConfig.Agent.Facts.Interval = was }()
			}
			a := s.buildAgent()
			tt.setup(a)

			labels, version, err := agent.ExportApplyConfig(a, "m-1")
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
			} else {
				s.NoError(err)
			}
			tt.validateFunc(a, labels, version)
			if tt.wantTaken != "" {
				data, err := avfs.ReadFile(s.appFs, versionFile)
				s.Require().NoError(err)
				s.Equal(tt.wantTaken, string(data))
			}
		})
	}
}

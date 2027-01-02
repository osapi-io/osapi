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
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go"
	"github.com/osapi-io/gohai/pkg/gohai"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// agentKeys are new keys of the agent in its key directory.
func (s *AgentPublicTestSuite) agentKeys() *pki.Manager {
	keys := pki.New(s.appFs, keyDir, "agent")
	s.Require().NoError(keys.LoadOrGenerate(context.Background()))

	return keys
}

// loopNames are the names of the loops that a runs.
func loopNames(
	a *agent.Agent,
) []string {
	loops := agent.ExportLoops(a)
	names := make([]string, 0, len(loops))
	for _, l := range loops {
		names = append(names, l.Name)
	}

	return names
}

func (s *AgentPublicTestSuite) TestStartLoops() {
	tests := []struct {
		name  string
		setup func() *agent.Agent
		want  []string
	}{
		{
			name: "when the agent is admitted, it runs no enrollment and no renewal",
			setup: func() *agent.Agent {
				m := s.newRegistryMocks()
				m.jobClient.EXPECT().
					PutRecord(gomock.Any(), "registry", gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				a := s.registryAgent(m)
				agent.SetAgentState(a, types.AgentReady)

				return a
			},
			want: []string{"agent-config", "agent-facts", "agent-follow", "agent-heartbeat"},
		},
		{
			name: "when the agent is pending, it asks to be admitted",
			setup: func() *agent.Agent {
				m := s.newRegistryMocks()
				m.jobClient.EXPECT().
					PutRecord(gomock.Any(), "registry", gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				m.kv.EXPECT().Subscribe(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(&nats.Subscription{}, nil).MinTimes(1)
				m.kv.EXPECT().PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).MinTimes(1)
				a := s.registryAgent(m)
				agent.SetAgentState(a, types.AgentPending)

				return a
			},
			want: []string{
				"agent-config", "agent-enroll", "agent-facts", "agent-follow", "agent-heartbeat",
			},
		},
		{
			name: "when the agent has creds, a store of pending changes and no registry, it runs the loops of each",
			setup: func() *agent.Agent {
				a, _, _, _ := s.renewSetup("nats", nil, 0)
				loopReads(s.mockJobClient)
				agent.SetAgentState(a, types.AgentReady)
				a.SetPending(rescue.New(s.appFs, nil), 0, nil, "")

				return a
			},
			want: []string{
				"agent-config", "agent-facts", "agent-follow", "agent-pending", "agent-renew",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			a := tc.setup()
			if agent.GetAgentPKIManager(a) == nil {
				agent.SetAgentPKIManager(a, s.agentKeys())
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			s.Require().NoError(agent.ExportStartLoops(ctx, a))

			s.Equal(tc.want, loopNames(a))
			// Each loop runs at the start, with no error.
			s.Eventually(func() bool {
				for _, l := range agent.ExportLoops(a) {
					if l.LastRun.IsZero() || l.LastErr != "" {
						return false
					}
				}

				return true
			}, 5*time.Second, 5*time.Millisecond)
			cancel()
			agent.ExportStopLoops(a)
		})
	}
}

// loopAgent is an admitted agent whose loops write its registration to
// regs.
func (s *AgentPublicTestSuite) loopAgent(
	m registryMocks,
	regs chan<- job.AgentRegistration,
) *agent.Agent {
	m.jobClient.EXPECT().PutRecord(gomock.Any(), "registry", gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _, _ string, data []byte) error {
			var reg job.AgentRegistration
			s.NoError(json.Unmarshal(data, &reg))
			regs <- reg

			return nil
		}).AnyTimes()
	// A heartbeat can find that a condition started, and writes its event.
	m.jobClient.EXPECT().WriteAgentTimelineEvent(gomock.Any(), gomock.Any(),
		gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	a := s.registryAgent(m)
	agent.SetAgentState(a, types.AgentReady)
	agent.SetAgentMachineID(a, "test-machine-id")
	agent.SetAgentHostname(a, "web-01")
	agent.SetAgentPKIManager(a, s.agentKeys())

	return a
}

// until waits for a registration that ok accepts. The interval of the heartbeat
// is 10 seconds, so a registration that comes sooner is one that a change woke.
func (s *AgentPublicTestSuite) until(
	regs <-chan job.AgentRegistration,
	ok func(job.AgentRegistration) bool,
) {
	for {
		select {
		case reg := <-regs:
			if ok(reg) {
				return
			}
		case <-time.After(5 * time.Second):
			s.FailNow("no registration has the change")
		}
	}
}

// TestWake: a new value that the registration or the facts have does not wait
// for the interval of its loop.
func (s *AgentPublicTestSuite) TestWake() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a job renames the host, the agent registers with the new name, also while another loop waits for NATS",
			validateFunc: func() {
				ctrl := gomock.NewController(s.T())
				m := registryMocks{
					ctrl:      ctrl,
					jobClient: mocks.NewMockJobClient(ctrl),
					kv:        s.newRegistryMocks().kv,
				}
				// agent-follow waits for the record of the controller's key
				// until its ctx ends.
				blocked := make(chan struct{})
				var once atomic.Bool
				m.jobClient.EXPECT().ControllerKey(gomock.Any()).
					DoAndReturn(func(ctx context.Context) (pki.ControllerKeyRecord, bool, error) {
						if once.CompareAndSwap(false, true) {
							close(blocked)
						}
						<-ctx.Done()

						return pki.ControllerKeyRecord{}, false, ctx.Err()
					}).AnyTimes()
				loopReads(m.jobClient)
				m.jobClient.EXPECT().
					WriteAgentSeen(gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				regs := make(chan job.AgentRegistration, 100)
				a := s.loopAgent(m, regs)
				ctrlPub, _ := s.controllerKeyPair()
				agent.GetAgentPKIManager(a).SetControllerPublicKey(ctrlPub)
				var name atomic.Value
				name.Store("web-01")
				agent.SetGetAgentHostnameFn(func(string) (string, error) {
					got, _ := name.Load().(string)

					return got, nil
				})
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				s.Require().NoError(agent.ExportStartLoops(ctx, a))
				<-blocked
				s.until(
					regs,
					func(reg job.AgentRegistration) bool { return reg.Hostname == "web-01" },
				)

				name.Store("db-01")
				// The job returns after the registration with the new name.
				agent.ExportNoteRename(a, job.Request{
					Category: job.CategoryBehavior, Operation: "hostname.update",
				})

				renamed := false
				for len(regs) > 0 {
					renamed = renamed || (<-regs).Hostname == "db-01"
				}
				s.True(renamed)
				cancel()
				agent.ExportStopLoops(a)
			},
		},
		{
			name: "when a person drains the agent, the registration shows it at once, and the drain outlives the run",
			validateFunc: func() {
				m := s.newRegistryMocks()
				regs := make(chan job.AgentRegistration, 100)
				ctrl := gomock.NewController(s.T())
				m.jobClient = mocks.NewMockJobClient(ctrl)
				// The drain comes after the first registration, and agent-follow
				// does not end, so only the drain wakes the heartbeat.
				drain := make(chan struct{})
				m.jobClient.EXPECT().
					CheckDrainFlag(gomock.Any(), gomock.Any()).
					DoAndReturn(func(context.Context, string) (string, error) {
						<-drain

						return "1", nil
					}).
					AnyTimes()
				m.jobClient.EXPECT().ControllerKey(gomock.Any()).
					DoAndReturn(func(ctx context.Context) (pki.ControllerKeyRecord, bool, error) {
						<-ctx.Done()

						return pki.ControllerKeyRecord{}, false, ctx.Err()
					}).AnyTimes()
				loopReads(m.jobClient)
				m.jobClient.EXPECT().
					WriteAgentSeen(gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				// The end of the drain is written with the ctx of the agent: the
				// ctx of the run that started it ended.
				m.jobClient.EXPECT().WriteAgentTimelineEvent(gomock.Any(), gomock.Any(),
					gomock.Any(), "cordoned", gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, _, _, _, _ string, _ job.Actor) error {
						s.NoError(ctx.Err())

						return nil
					})
				a := s.loopAgent(m, regs)
				ctrlPub, _ := s.controllerKeyPair()
				agent.GetAgentPKIManager(a).SetControllerPublicKey(ctrlPub)
				release := agent.HoldConsumers(a)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				s.Require().NoError(agent.ExportStartLoops(ctx, a))

				s.until(regs, func(reg job.AgentRegistration) bool {
					return reg.State == types.AgentReady
				})
				close(drain)
				s.until(regs, func(reg job.AgentRegistration) bool {
					return reg.State == types.AgentDraining
				})
				release()
				s.until(regs, func(reg job.AgentRegistration) bool {
					return reg.State == types.AgentCordoned
				})
				cancel()
				agent.ExportStopLoops(a)
			},
		},
		{
			name: "when NATS has a next certificate, the registration shows it at once",
			validateFunc: func() {
				m := s.newRegistryMocks()
				regs := make(chan job.AgentRegistration, 100)
				m.jobClient = mocks.NewMockJobClient(gomock.NewController(s.T()))
				loopReads(m.jobClient)
				m.jobClient.EXPECT().
					WriteAgentSeen(gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				ctrlPub, ctrlPriv := s.controllerKeyPair()
				current, next := certPEM("current"), certPEM("next")
				rec := pki.CertRecord{Serial: 1, Name: "nats", Current: current, Next: next}
				rec.Sign(ctrlPriv)
				// The record comes after the first registration.
				offer := make(chan struct{})
				m.jobClient.EXPECT().NATSCert(gomock.Any()).
					DoAndReturn(func(context.Context) (pki.CertRecord, bool, error) {
						<-offer

						return rec, true, nil
					}).AnyTimes()
				s.appConfig.Agent.NATS.TLS.CAFile = natsCAFile
				s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o644))
				a := s.loopAgent(m, regs)
				agent.GetAgentPKIManager(a).SetControllerPublicKey(ctrlPub)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				s.Require().NoError(agent.ExportStartLoops(ctx, a))

				s.until(regs, func(reg job.AgentRegistration) bool {
					return reg.NATSCertNext == ""
				})
				close(offer)
				s.until(regs, func(reg job.AgentRegistration) bool {
					return reg.NATSCertNext == pki.CertFingerprint(next)
				})
				cancel()
				agent.ExportStopLoops(a)
			},
		},
		{
			name: "when the config has a new facts interval, the facts are collected at once",
			validateFunc: func() {
				m := s.newRegistryMocks()
				ctrl := gomock.NewController(s.T())
				m.jobClient = mocks.NewMockJobClient(ctrl)
				var collected atomic.Int32
				first := make(chan struct{})
				agent.SetCollectFactsFn(func(ctx context.Context) (*gohai.Facts, error) {
					if collected.Add(1) == 1 {
						close(first)
					}

					return agent.FakeFacts(ctx)
				})
				m.jobClient.EXPECT().GetAgentConfig(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(context.Context, string, string) (job.AgentConfig, error) {
						// The first facts come before the new interval.
						<-first

						return job.AgentConfig{Version: 1, FactsInterval: "5m"}, nil
					})
				loopReads(m.jobClient)
				m.jobClient.EXPECT().
					WriteAgentSeen(gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				a := s.loopAgent(m, make(chan job.AgentRegistration, 100))
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				s.Require().NoError(agent.ExportStartLoops(ctx, a))

				// The interval of the file is one minute.
				s.Eventually(func() bool { return collected.Load() >= 2 },
					5*time.Second, time.Millisecond)
				cancel()
				agent.ExportStopLoops(a)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			tc.validateFunc()
		})
	}
}

// TestFollow: the registration reports the next certificate after the run, and
// a part that fails does not hold the other one.
func (s *AgentPublicTestSuite) TestFollow() {
	current, next := certPEM("current"), certPEM("next")
	tests := []struct {
		name    string
		keyErr  error
		wantErr string
	}{
		{name: "when each part works, it gives the next certificate"},
		{
			name:    "when the key record does not read, the certificate still follows",
			keyErr:  errors.New("timeout"),
			wantErr: "read the controller key record: timeout",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.appConfig.Agent.NATS.TLS.CAFile = natsCAFile
			a := s.buildAgent()
			m := pki.New(s.appFs, keyDir, "agent")
			pub, priv := s.controllerKeyPair()
			m.SetControllerPublicKey(pub)
			agent.SetAgentPKIManager(a, m)
			s.Require().NoError(avfs.WriteFile(s.appFs, natsCAFile, current, 0o644))
			rec := pki.CertRecord{Serial: 1, Name: "nats", Current: current, Next: next}
			rec.Sign(priv)
			s.mockJobClient.EXPECT().NATSCert(gomock.Any()).Return(rec, true, nil)
			s.mockJobClient.EXPECT().ControllerKey(gomock.Any()).
				Return(pki.ControllerKeyRecord{}, false, tc.keyErr)

			got, err := agent.ExportFollow(context.Background(), a)

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			s.Equal(pki.CertFingerprint(next), got)
		})
	}
}

// TestFollowConfig: a part that fails does not hold the other ones.
func (s *AgentPublicTestSuite) TestFollowConfig() {
	denied := []types.ExtensionDenial{{Name: "acme.raid", Reason: "a bug", By: "alice"}}
	tests := []struct {
		name         string
		drainErr     error
		deniedErr    error
		validateFunc func(a *agent.Agent, err error)
	}{
		{
			name: "when each part works, the config applies, and the agent has the deny list",
			validateFunc: func(a *agent.Agent, err error) {
				s.NoError(err)
				s.Equal(2, agent.ExportMaxJobs(a))
				s.Contains(agent.ExportRefused(a, "acme.raid"), "disabled in the fleet, by alice")
			},
		},
		{
			name:     "when the drain flag does not read, the config still applies",
			drainErr: errors.New("timeout"),
			validateFunc: func(a *agent.Agent, err error) {
				s.EqualError(err, "read the drain flag, the state stays: timeout")
				s.Equal(2, agent.ExportMaxJobs(a))
			},
		},
		{
			name:      "when the deny list does not read, the config still applies",
			deniedErr: errors.New("timeout"),
			validateFunc: func(a *agent.Agent, err error) {
				s.EqualError(err, "read the deny list of the extensions: timeout")
				s.Equal(2, agent.ExportMaxJobs(a))
				s.Equal("the agent has not read the deny list of the extensions",
					agent.ExportRefused(a, "acme.raid"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			a := s.buildAgent()
			agent.SetAgentPKIManager(a, nil)
			agent.SetAgentMachineID(a, "m-1")
			s.mockJobClient.EXPECT().CheckDrainFlag(gomock.Any(), "m-1").Return("", tc.drainErr)
			s.mockJobClient.EXPECT().GetAgentConfig(gomock.Any(), "m-1", gomock.Any()).
				Return(job.AgentConfig{Version: 1, MaxJobs: 2}, nil)
			s.mockJobClient.EXPECT().ExtensionDenials(gomock.Any()).Return(denied, tc.deniedErr)
			s.mockJobClient.EXPECT().WriteAgentTimelineEvent(gomock.Any(), gomock.Any(),
				gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)

			err := agent.ExportFollowConfig(context.Background(), a)

			tc.validateFunc(a, err)
		})
	}
}

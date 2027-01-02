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

package validation_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/validation"
)

type TargetPublicTestSuite struct {
	suite.Suite
}

// TearDownSubTest removes the MethodRuns that a row registered.
func (s *TargetPublicTestSuite) TearDownSubTest() {
	validation.RegisterMethodRuns(nil)
}

type targetInput struct {
	Target string `validate:"required,valid_target"`
}

// linuxProbe is a method of the behavior probe that runs only on Linux, the
// method of each request.
func linuxProbe(
	reflect.Type,
) (string, func(string) bool) {
	return "probe · get", func(platform string) bool { return platform != "darwin" }
}

func (s *TargetPublicTestSuite) TestValidTarget() {
	tests := []struct {
		name         string
		setupLister  func()
		input        targetInput
		wantOK       bool
		contains     []string
		validateFunc func()
	}{
		{
			name: "when target is _any",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "_any"},
			wantOK: true,
		},
		{
			name: "when target is _all",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "_all"},
			wantOK: true,
		},
		{
			name: "when target is _all and all agents pending",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", State: "Pending"},
							{Hostname: "server2", State: "Pending"},
						}, nil
					},
				)
			},
			input:    targetInput{Target: "_all"},
			wantOK:   false,
			contains: []string{"all agents are pending PKI enrollment"},
		},
		{
			name: "when target is _any and all agents pending",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", State: "Pending"},
						}, nil
					},
				)
			},
			input:    targetInput{Target: "_any"},
			wantOK:   false,
			contains: []string{"all agents are pending PKI enrollment"},
		},
		{
			name: "when target is _any and no ready agent runs the method, it says why",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "mac-01", State: "Ready", Platform: "darwin"},
							{Hostname: "mac-02", State: "Ready", Platform: "darwin"},
							{Hostname: "web-01", State: "Draining", Platform: "debian"},
							{Hostname: "web-02", State: "Cordoned", Platform: "debian"},
							{Hostname: "web-03", State: "Pending", Platform: "debian"},
						}, nil
					},
				)
				validation.RegisterMethodRuns(linuxProbe)
			},
			input:  targetInput{Target: "_any"},
			wantOK: false,
			contains: []string{
				"Target: no ready agent runs probe · get: 1 agent is cordoned; " +
					"1 agent is draining; 2 agents are on darwin, where the method does not run; " +
					"1 agent is pending (rule valid_target)",
			},
		},
		{
			name: "when target is _any and a ready agent runs the method",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "mac-01", State: "Ready", Platform: "darwin"},
							{Hostname: "web-01", State: "Ready", Platform: "debian"},
						}, nil
					},
				)
				validation.RegisterMethodRuns(linuxProbe)
			},
			input:  targetInput{Target: "_any"},
			wantOK: true,
		},
		{
			name: "when target is _any and the platform of a ready agent is not known",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{{Hostname: "web-01", State: "Ready"}}, nil
					},
				)
				validation.RegisterMethodRuns(linuxProbe)
			},
			input:  targetInput{Target: "_any"},
			wantOK: true,
		},
		{
			name: "when target is _any and the registry has no agent",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return nil, nil
					},
				)
				validation.RegisterMethodRuns(linuxProbe)
			},
			input:  targetInput{Target: "_any"},
			wantOK: false,
			contains: []string{
				"Target: no ready agent runs probe · get: the registry has no agent (rule valid_target)",
			},
		},
		{
			name: "when target is _any and the agents do not read, it is refused",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return nil, errors.New("nats down")
					},
				)
				validation.RegisterMethodRuns(linuxProbe)
			},
			input:  targetInput{Target: "_any"},
			wantOK: false,
			contains: []string{
				"Target: the controller could not read the agents: try again (rule valid_target)",
			},
		},
		{
			name: "when target is _any and the request is of no method, the agents are not checked",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "mac-01", Platform: "darwin"},
						}, nil
					},
				)
				validation.RegisterMethodRuns(func(reflect.Type) (string, func(string) bool) {
					return "", nil
				})
			},
			input:  targetInput{Target: "_any"},
			wantOK: true,
		},
		{
			name: "when target is _any and no lister reads the agents, as in a local command",
			setupLister: func() {
				validation.RegisterTargetValidator(nil)
				validation.RegisterMethodRuns(linuxProbe)
			},
			input:  targetInput{Target: "_any"},
			wantOK: true,
		},
		{
			name: "when target is _all, the method is not checked",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "mac-01", Platform: "darwin"},
						}, nil
					},
				)
				validation.RegisterMethodRuns(linuxProbe)
			},
			input:  targetInput{Target: "_all"},
			wantOK: true,
		},
		{
			name: "when target is _all and lister returns error",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return nil, fmt.Errorf("nats down")
					},
				)
			},
			input:  targetInput{Target: "_all"},
			wantOK: true, // error → can't determine pending, allow through
		},
		{
			name: "when target is _all and no agents registered",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{}, nil
					},
				)
			},
			input:  targetInput{Target: "_all"},
			wantOK: true, // no agents → can't determine pending, allow through
		},
		{
			name: "when target is _all and lister is nil",
			setupLister: func() {
				validation.RegisterTargetValidator(nil)
			},
			input:  targetInput{Target: "_all"},
			wantOK: true, // nil lister → can't determine pending, allow through
		},
		{
			name: "when target is _all with mix of pending and ready agents",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", State: "Pending"},
							{Hostname: "server2", State: "Ready"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "_all"},
			wantOK: true,
		},
		{
			name: "when a pending agent is listed before a ready agent with its hostname",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{MachineID: "m1", Hostname: "web-01", State: "Pending"},
							{MachineID: "m2", Hostname: "web-01", State: "Ready"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "web-01"},
			wantOK: true,
		},
		{
			name: "when the registry fails, the failure is kept for a short time",
			validateFunc: func() {
				calls := 0
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						calls++

						return nil, errors.New("nats down")
					},
				)
				_, ok := validation.Struct(context.Background(), targetInput{Target: "web-01"})
				s.False(ok)
				_, ok = validation.Struct(context.Background(), targetInput{Target: "web-01"})
				s.False(ok)
				s.Equal(1, calls)
			},
		},
		{
			name: "when a read of the registry is slow, a hit in the cache does not wait for it",
			validateFunc: func() {
				release := make(chan struct{})
				var calls atomic.Int32
				validation.RegisterTargetValidator(
					func(ctx context.Context) ([]validation.AgentTarget, error) {
						if calls.Add(1) > 1 {
							select {
							case <-release:
							case <-ctx.Done():
							}
						}

						return []validation.AgentTarget{{MachineID: "m1", Hostname: "web-01"}}, nil
					},
				)
				_, ok := validation.Struct(context.Background(), targetInput{Target: "web-01"})
				s.True(ok)

				missed := make(chan struct{})
				go func() {
					// A miss reads the registry again, and that read waits.
					_, _ = validation.Struct(context.Background(), targetInput{Target: "web-99"})
					close(missed)
				}()
				for calls.Load() <= 1 {
					time.Sleep(time.Millisecond)
				}
				hit := make(chan bool, 1)
				go func() {
					_, ok := validation.Struct(context.Background(), targetInput{Target: "web-01"})
					hit <- ok
				}()
				select {
				case ok := <-hit:
					s.True(ok)
				case <-time.After(time.Second):
					s.Fail("a hit in the cache waited for the read of the registry")
				}
				close(release)
				<-missed
			},
		},
		{
			name: "when the request ends during a read of the registry, it does not wait for the read",
			validateFunc: func() {
				release := make(chan struct{})
				validation.RegisterTargetValidator(
					func(ctx context.Context) ([]validation.AgentTarget, error) {
						select {
						case <-release:
						case <-ctx.Done():
						}

						return []validation.AgentTarget{{MachineID: "m1", Hostname: "web-01"}}, nil
					},
				)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
				defer cancel()
				_, ok := validation.Struct(ctx, targetInput{Target: "web-01"})
				s.False(ok)
				close(release)
			},
		},
		{
			name: "when the lister changes during a read, the read of the old one is not kept",
			validateFunc: func() {
				release := make(chan struct{})
				var started atomic.Bool
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						started.Store(true)
						<-release

						return []validation.AgentTarget{{MachineID: "m1", Hostname: "web-old"}}, nil
					},
				)
				read := make(chan bool, 1)
				go func() {
					_, ok := validation.Struct(context.Background(), targetInput{Target: "web-old"})
					read <- ok
				}()
				for !started.Load() {
					time.Sleep(time.Millisecond)
				}
				var calls atomic.Int32
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						calls.Add(1)

						return []validation.AgentTarget{{MachineID: "m2", Hostname: "web-new"}}, nil
					},
				)
				close(release)
				s.True(<-read)

				_, ok := validation.Struct(context.Background(), targetInput{Target: "web-new"})
				s.True(ok)
				s.Equal(int32(1), calls.Load())
			},
		},
		{
			name: "when the lister and the enforcement change while a request reads them",
			validateFunc: func() {
				lister := func(_ context.Context) ([]validation.AgentTarget, error) {
					return []validation.AgentTarget{{MachineID: "m1", Hostname: "web-01"}}, nil
				}
				validation.RegisterTargetValidator(lister)
				done := make(chan struct{})
				go func() {
					defer close(done)
					for range 50 {
						validation.RegisterTargetValidator(lister)
						validation.SetEnforceVerifiedRegistrations(false)
					}
				}()
				for range 50 {
					_, _ = validation.Struct(context.Background(), targetInput{Target: "web-01"})
				}
				<-done
			},
		},
		{
			name: "when target is a label with exact match",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "group:web"},
			wantOK: true,
		},
		{
			name: "when target is a label with hierarchical prefix match",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{
								Hostname: "server1",
								Labels:   map[string]string{"group": "web.dev.us-east"},
							},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "group:web.dev"},
			wantOK: true,
		},
		{
			name: "when target label does not match any agent",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "env:prod"},
			wantOK: false,
		},
		{
			name: "when label has empty key",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: ":value"},
			wantOK: false,
		},
		{
			name: "when label has empty value",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "key:"},
			wantOK: false,
		},
		{
			name: "when label is malformed colons",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: ":::"},
			wantOK: false,
		},
		{
			name: "when label key has invalid characters",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "gr@up:web"},
			wantOK: false,
		},
		{
			name: "when label value segment has invalid characters",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "group:web/dev"},
			wantOK: false,
		},
		{
			name: "when target is a known agent hostname",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:  targetInput{Target: "server1"},
			wantOK: true,
		},
		{
			name: "when target matches a pending agent returns false with pending message",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "pending-host", State: "Pending"},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:    targetInput{Target: "pending-host"},
			wantOK:   false,
			contains: []string{"valid_target", "pending PKI enrollment"},
		},
		{
			name: "when target is an unknown hostname",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{Hostname: "server1", Labels: map[string]string{"group": "web"}},
							{Hostname: "server2"},
						}, nil
					},
				)
			},
			input:    targetInput{Target: "nonexistent"},
			wantOK:   false,
			contains: []string{"valid_target", "target agent", "nonexistent", "not found"},
		},
		{
			name: "when lister returns error for hostname",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return nil, fmt.Errorf("nats connection failed")
					},
				)
			},
			input:  targetInput{Target: "server1"},
			wantOK: false,
		},
		{
			name: "when lister returns error for label",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return nil, fmt.Errorf("nats connection failed")
					},
				)
			},
			input:  targetInput{Target: "group:web"},
			wantOK: false,
		},
		{
			name: "when lister is nil",
			setupLister: func() {
				validation.RegisterTargetValidator(nil)
			},
			input:  targetInput{Target: "server1"},
			wantOK: false,
		},
		{
			name: "when same target validated twice uses cache",
			validateFunc: func() {
				callCount := 0
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						callCount++

						return []validation.AgentTarget{
							{Hostname: "server1"},
						}, nil
					},
				)

				// First call populates cache.
				_, ok := validation.Struct(context.Background(), targetInput{Target: "server1"})
				s.True(ok)
				s.Equal(1, callCount)

				// Second call should use cache, not call lister again.
				_, ok = validation.Struct(context.Background(), targetInput{Target: "server1"})
				s.True(ok)
				s.Equal(1, callCount)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.validateFunc != nil {
				tt.validateFunc()

				return
			}

			tt.setupLister()

			errMsg, ok := validation.Struct(context.Background(), tt.input)
			s.Equal(tt.wantOK, ok)

			if !ok {
				for _, c := range tt.contains {
					s.Contains(errMsg, c)
				}
			}
		})
	}

	// Covers the other two routing inputs: a hostname and
	// a label are both refused when the registration behind them is unverified.
	enforcingTests := []struct {
		name         string
		agents       []validation.AgentTarget
		target       string
		validateFunc func(bool)
	}{
		{
			name: "a verified hostname is a valid target",
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", Verified: true},
			},
			target:       "web-01",
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "an unverified hostname is not a valid target",
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", Verified: false},
			},
			target:       "web-01",
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "an unverified label is not a valid target",
			agents: []validation.AgentTarget{
				{
					MachineID: "m1",
					Hostname:  "web-01",
					Labels:    map[string]string{"group": "web"},
					Verified:  false,
				},
			},
			target:       "group:web",
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "a verified label is a valid target",
			agents: []validation.AgentTarget{
				{
					MachineID: "m1",
					Hostname:  "web-01",
					Labels:    map[string]string{"group": "web"},
					Verified:  true,
				},
			},
			target:       "group:web",
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "the machine ID of a host whose hostname is held is a valid target",
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", Signed: true, HeldBy: "m2"},
			},
			target:       "m1",
			validateFunc: func(ok bool) { s.True(ok) },
		},
		{
			name: "the machine ID of a registration that its key did not sign is not a valid target",
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01"},
			},
			target:       "m1",
			validateFunc: func(ok bool) { s.False(ok) },
		},
		{
			name: "a label of a host whose hostname is held is not a valid target",
			agents: []validation.AgentTarget{
				{
					MachineID: "m1", Hostname: "web-01", Signed: true, HeldBy: "m2",
					Labels: map[string]string{"group": "web"},
				},
			},
			target:       "group:web",
			validateFunc: func(ok bool) { s.False(ok) },
		},
	}

	for _, tt := range enforcingTests {
		s.Run(tt.name, func() {
			agents := tt.agents
			validation.RegisterTargetValidator(
				func(_ context.Context) ([]validation.AgentTarget, error) {
					return agents, nil
				},
			)
			validation.SetEnforceVerifiedRegistrations(true)
			defer validation.SetEnforceVerifiedRegistrations(false)

			_, ok := validation.Struct(context.Background(), targetInput{Target: tt.target})
			tt.validateFunc(ok)
		})
	}

	validation.RegisterTargetValidator(
		func(_ context.Context) ([]validation.AgentTarget, error) {
			return []validation.AgentTarget{
				{MachineID: "abc123-def456", Hostname: "web-01"},
			}, nil
		},
	)

	// Machine ID should pass validation
	_, ok := validation.Struct(context.Background(), targetInput{Target: "abc123-def456"})
	s.True(ok)

	// A host that registered, or took a new
	// name, after the cache was filled is found, because a miss in the cache
	// reads the registry again. A registry that fails on that read refuses.
	readsAgainOnAMissTests := []struct {
		name   string
		second error
		want   bool
	}{
		{name: "a renamed host is found", want: true},
		{name: "a registry that fails refuses", second: errors.New("nats down"), want: false},
	}

	for _, tt := range readsAgainOnAMissTests {
		s.Run(tt.name, func() {
			calls := 0
			validation.RegisterTargetValidator(
				func(_ context.Context) ([]validation.AgentTarget, error) {
					calls++
					if calls == 1 {
						return []validation.AgentTarget{{MachineID: "m1", Hostname: "web-01"}}, nil
					}
					if tt.second != nil {
						return nil, tt.second
					}

					return []validation.AgentTarget{{MachineID: "m1", Hostname: "web-02"}}, nil
				},
			)

			_, ok := validation.Struct(context.Background(), targetInput{Target: "web-01"})
			s.True(ok, "fills the cache")
			_, ok = validation.Struct(context.Background(), targetInput{Target: "web-02"})
			s.Equal(tt.want, ok)
			s.Equal(2, calls)
		})
	}

	// Checks that valid_target lists the
	// agents with the request's context, so the lookup is in the request's
	// trace and a cancelled request stops it. Before #868 it used
	// context.Background(), and the lister saw none of the request's values.
	type key struct{}
	type in struct {
		Target string `validate:"valid_target"`
	}

	usesRequestContextTests := []struct {
		name string
		call func(ctx context.Context) bool
	}{
		{
			name: "when a struct is validated the lister gets the request's context",
			call: func(ctx context.Context) bool {
				_, ok := validation.Struct(ctx, in{Target: "web-01"})
				return ok
			},
		},
		{
			name: "when a target is resolved the lister gets the caller's context",
			call: func(ctx context.Context) bool {
				return validation.ResolveTarget(ctx, "web-01") != ""
			},
		},
	}

	for _, tc := range usesRequestContextTests {
		s.Run(tc.name, func() {
			var got any
			validation.RegisterTargetValidator(
				func(ctx context.Context) ([]validation.AgentTarget, error) {
					got = ctx.Value(key{})
					return []validation.AgentTarget{{MachineID: "m1", Hostname: "web-01"}}, nil
				},
			)

			s.True(tc.call(context.WithValue(context.Background(), key{}, "request")))
			s.Equal("request", got)
		})
	}
}

// TestLookupSpan checks that a registry read by a target check has a span
// that says what it is for, with the target, so a trace tells it from the
// agent.list of a job: validate.target for a rule, validate.any_agent for a
// job of a method to _any, target.resolve for a hostname. A read from the
// cache calls nothing, so it has no span.
func (s *TargetPublicTestSuite) TestLookupSpan() {
	type in struct {
		Target string `validate:"valid_target"`
	}
	// method is the request of a method, whose target is its Hostname.
	type method struct {
		Hostname string `validate:"valid_target"`
	}

	tests := []struct {
		name   string
		cached bool
		// methodRuns is the MethodRuns of the row, or none.
		methodRuns validation.MethodRuns
		call       func(ctx context.Context)
		// want is the names of the spans of the registry, in their order.
		want   []string
		target string
	}{
		{
			name: "when a rule validates a hostname opens validate.target",
			call: func(ctx context.Context) {
				_, _ = validation.Struct(ctx, in{Target: "web-01"})
			},
			want:   []string{"validate.target"},
			target: "web-01",
		},
		{
			name: "when a rule validates _all opens validate.target",
			call: func(ctx context.Context) {
				_, _ = validation.Struct(ctx, in{Target: "_all"})
			},
			want:   []string{"validate.target"},
			target: "_all",
		},
		{
			name:       "when a rule validates _any for a method opens validate.any_agent",
			methodRuns: linuxProbe,
			call: func(ctx context.Context) {
				_, _ = validation.Struct(ctx, method{Hostname: "_any"})
			},
			want:   []string{"validate.target", "validate.any_agent"},
			target: "_any",
		},
		{
			name: "when a hostname is resolved opens target.resolve",
			call: func(ctx context.Context) {
				_ = validation.ResolveTarget(ctx, "web-01")
			},
			want:   []string{"target.resolve"},
			target: "web-01",
		},
		{
			name:   "when the agents are cached opens no span",
			cached: true,
			call: func(ctx context.Context) {
				_, _ = validation.Struct(ctx, in{Target: "web-01"})
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			validation.RegisterTargetValidator(
				func(context.Context) ([]validation.AgentTarget, error) {
					return []validation.AgentTarget{{MachineID: "m1", Hostname: "web-01"}}, nil
				},
			)
			validation.RegisterMethodRuns(tc.methodRuns)
			if tc.cached {
				_, _ = validation.Struct(context.Background(), in{Target: "web-01"})
			}
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)

			ctx, request := otel.Tracer("test").
				Start(context.Background(), "GET /api/node/:hostname")
			tc.call(ctx)
			request.End()

			var lookups []sdktrace.ReadOnlySpan
			for _, sp := range recorder.Ended() {
				if sp.Name() != "GET /api/node/:hostname" {
					lookups = append(lookups, sp)
				}
			}
			s.Require().Len(lookups, len(tc.want))
			for i, sp := range lookups {
				s.Equal(tc.want[i], sp.Name())
				s.Equal(request.SpanContext().SpanID(), sp.Parent().SpanID())
				s.Contains(sp.Attributes(), attribute.String("osapi.target", tc.target))
			}
		})
	}
}

func (s *TargetPublicTestSuite) TestResolveTarget() {
	tests := []struct {
		name         string
		setupLister  func()
		target       string
		validateFunc func(string)
	}{
		{
			name:   "when target is _any returns unchanged",
			target: "_any",
			validateFunc: func(got string) {
				s.Equal("_any", got)
			},
		},
		{
			name:   "when target is _all returns unchanged",
			target: "_all",
			validateFunc: func(got string) {
				s.Equal("_all", got)
			},
		},
		{
			name:   "when target is label returns unchanged",
			target: "group:web",
			validateFunc: func(got string) {
				s.Equal("group:web", got)
			},
		},
		{
			name: "when target is hostname resolves to machine ID",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{MachineID: "abc123", Hostname: "web-01"},
						}, nil
					},
				)
			},
			target: "web-01",
			validateFunc: func(got string) {
				s.Equal("abc123", got)
			},
		},
		{
			name: "when target is machine ID returns unchanged",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{MachineID: "abc123", Hostname: "web-01"},
						}, nil
					},
				)
			},
			target: "abc123",
			validateFunc: func(got string) {
				s.Equal("abc123", got)
			},
		},
		{
			name: "when the hostname of one agent is the machine ID of another, the machine ID claims it",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{
							{MachineID: "def456", Hostname: "web-02"},
							{MachineID: "abc123", Hostname: "def456"},
						}, nil
					},
				)
			},
			target: "def456",
			validateFunc: func(got string) {
				s.Equal("def456", got)
			},
		},
		{
			name: "when target not found returns unchanged",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return []validation.AgentTarget{}, nil
					},
				)
			},
			target: "unknown",
			validateFunc: func(got string) {
				s.Equal("unknown", got)
			},
		},
		{
			name: "when lister errors returns unchanged",
			setupLister: func() {
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return nil, fmt.Errorf("nats down")
					},
				)
			},
			target: "web-01",
			validateFunc: func(got string) {
				s.Equal("web-01", got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setupLister != nil {
				tt.setupLister()
			}
			got := validation.ResolveTarget(context.Background(), tt.target)
			tt.validateFunc(got)
		})
	}

	// Covers what changes once the controller verifies
	// registrations: an unverified one stops deciding where work goes, and a
	// contested hostname resolves the same way every time.
	enforcingTests := []struct {
		name         string
		enforce      bool
		agents       []validation.AgentTarget
		target       string
		validateFunc func(string)
	}{
		{
			name:    "a verified registration resolves to its machine ID",
			enforce: true,
			agents: []validation.AgentTarget{
				{MachineID: "machine-001", Hostname: "web-01", Verified: true},
			},
			target:       "web-01",
			validateFunc: func(got string) { s.Equal("machine-001", got) },
		},
		{
			name:    "an unverified registration does not claim the hostname",
			enforce: true,
			agents: []validation.AgentTarget{
				{MachineID: "machine-evil", Hostname: "web-01", Verified: false},
			},
			target: "web-01",
			validateFunc: func(got string) {
				// Unresolved, so the target is returned unchanged rather than
				// routed to a machine that never enrolled under this name.
				s.Equal("web-01", got)
			},
		},
		{
			name:    "a contested hostname resolves deterministically",
			enforce: true,
			agents: []validation.AgentTarget{
				{MachineID: "machine-zulu", Hostname: "web-01", Verified: true},
				{MachineID: "machine-alpha", Hostname: "web-01", Verified: true},
			},
			target: "web-01",
			validateFunc: func(got string) {
				s.Equal("machine-alpha", got)
			},
		},
		{
			name:    "with enforcement off an unverified registration still resolves",
			enforce: false,
			agents: []validation.AgentTarget{
				{MachineID: "machine-001", Hostname: "web-01", Verified: false},
			},
			target:       "web-01",
			validateFunc: func(got string) { s.Equal("machine-001", got) },
		},
		{
			name:    "a machine ID target is refused when unverified",
			enforce: true,
			agents: []validation.AgentTarget{
				{MachineID: "machine-001", Hostname: "web-01", Verified: false},
			},
			target:       "machine-001",
			validateFunc: func(got string) { s.Equal("machine-001", got) },
		},
		{
			name:    "a held hostname resolves to the machine that has it, not to the one that reports it too",
			enforce: true,
			agents: []validation.AgentTarget{
				{MachineID: "machine-001", Hostname: "web-01", Signed: true, HeldBy: "machine-002"},
				{MachineID: "machine-002", Hostname: "web-01", Signed: true, Verified: true},
			},
			target:       "web-01",
			validateFunc: func(got string) { s.Equal("machine-002", got) },
		},
		{
			name:    "a registration with the machine ID of a target that its key did not sign does not block its hostname",
			enforce: true,
			agents: []validation.AgentTarget{
				{MachineID: "web-01", Hostname: "web-09"},
				{MachineID: "machine-002", Hostname: "web-01", Signed: true, Verified: true},
			},
			target:       "web-01",
			validateFunc: func(got string) { s.Equal("machine-002", got) },
		},
	}

	for _, tt := range enforcingTests {
		s.Run(tt.name, func() {
			agents := tt.agents
			validation.RegisterTargetValidator(
				func(_ context.Context) ([]validation.AgentTarget, error) {
					return agents, nil
				},
			)
			validation.SetEnforceVerifiedRegistrations(tt.enforce)
			defer validation.SetEnforceVerifiedRegistrations(false)

			tt.validateFunc(validation.ResolveTarget(context.Background(), tt.target))
		})
	}
}

// TestPendingTarget covers the hint that tells an operator to accept a pending
// agent, which is now derived from the target rather than from a variable two
// concurrent requests could overwrite.
func (s *TargetPublicTestSuite) TestPendingTarget() {
	tests := []struct {
		name         string
		agents       []validation.AgentTarget
		lister       bool
		target       string
		validateFunc func(string, bool)
	}{
		{
			name:   "a pending agent named by hostname",
			lister: true,
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", State: "Pending"},
			},
			target: "web-01",
			validateFunc: func(t string, ok bool) {
				s.True(ok)
				s.Equal("web-01", t)
			},
		},
		{
			name:   "a pending agent named by machine ID",
			lister: true,
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", State: "Pending"},
			},
			target: "m1",
			validateFunc: func(t string, ok bool) {
				s.True(ok)
				s.Equal("m1", t)
			},
		},
		{
			name:   "a ready agent is not pending",
			lister: true,
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", State: "Ready"},
			},
			target:       "web-01",
			validateFunc: func(_ string, ok bool) { s.False(ok) },
		},
		{
			name:   "a target matching no agent at all",
			lister: true,
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", State: "Pending"},
			},
			target:       "web-99",
			validateFunc: func(_ string, ok bool) { s.False(ok) },
		},
		{
			name:   "a broadcast when every agent is pending",
			lister: true,
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", State: "Pending"},
				{MachineID: "m2", Hostname: "web-02", State: "Pending"},
			},
			target: "_all",
			validateFunc: func(t string, ok bool) {
				s.True(ok)
				s.Equal("_all", t)
			},
		},
		{
			name:   "a broadcast when one agent is ready",
			lister: true,
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", State: "Pending"},
				{MachineID: "m2", Hostname: "web-02", State: "Ready"},
			},
			target:       "_any",
			validateFunc: func(_ string, ok bool) { s.False(ok) },
		},
		{
			name:         "no agents registered",
			lister:       true,
			agents:       []validation.AgentTarget{},
			target:       "web-01",
			validateFunc: func(_ string, ok bool) { s.False(ok) },
		},
		{
			name:   "a pending agent listed before a ready agent with its hostname is not pending",
			lister: true,
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", State: "Pending"},
				{MachineID: "m2", Hostname: "web-01", State: "Ready"},
			},
			target:       "web-01",
			validateFunc: func(_ string, ok bool) { s.False(ok) },
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.lister {
				agents := tt.agents
				validation.RegisterTargetValidator(
					func(_ context.Context) ([]validation.AgentTarget, error) {
						return agents, nil
					},
				)
			}

			tt.validateFunc(validation.PendingTarget(context.Background(), tt.target))
		})
	}
}

// TestUnverifiedTarget covers the hint for a target whose agent is registered
// and that the controller does not route to: its registration is not signed
// by its admitted key, so "not found" would say the wrong thing
// (osapi-io/osapi#1484).
func (s *TargetPublicTestSuite) TestUnverifiedTarget() {
	tests := []struct {
		name     string
		agents   []validation.AgentTarget
		err      error
		target   string
		wantOK   bool
		contains []string
	}{
		{
			name:   "an unverified agent by hostname says why",
			agents: []validation.AgentTarget{{MachineID: "m1", Hostname: "debian-lts"}},
			target: "debian-lts",
			contains: []string{
				`agent "debian-lts" is registered`, "not signed by the key",
				"KeyMismatch", "osapi client agent get --hostname debian-lts",
			},
		},
		{
			name:     "an unverified agent by machine ID names its hostname",
			agents:   []validation.AgentTarget{{MachineID: "m1", Hostname: "debian-lts"}},
			target:   "m1",
			contains: []string{`agent "debian-lts" is registered`},
		},
		{
			name: "a held hostname says which machine has it, and how to rename the host",
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", Signed: true, HeldBy: "m2"},
			},
			target: "web-01",
			contains: []string{
				`the name "web-01" is held by machine m2`, "goes to machine m1",
				"osapi client node hostname update --target m1 --name <name>",
			},
		},
		{
			name: "an unverified twin of a verified agent is no reason",
			agents: []validation.AgentTarget{
				{MachineID: "m1", Hostname: "web-01", Verified: true},
				{MachineID: "m2", Hostname: "web-01"},
			},
			target: "web-01",
			wantOK: true,
		},
		{
			name:     "an agent that does not exist is not found",
			agents:   []validation.AgentTarget{{MachineID: "m1", Hostname: "debian-lts"}},
			target:   "web-99",
			contains: []string{`target agent "web-99" not found`},
		},
		{
			name:     "a registry that cannot be read is not found",
			err:      errors.New("nats: timeout"),
			target:   "debian-lts",
			contains: []string{`target agent "debian-lts" not found`},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			agents, lerr := tt.agents, tt.err
			validation.RegisterTargetValidator(
				func(_ context.Context) ([]validation.AgentTarget, error) {
					return agents, lerr
				},
			)
			validation.SetEnforceVerifiedRegistrations(true)
			defer validation.SetEnforceVerifiedRegistrations(false)

			msg, ok := validation.Struct(context.Background(), targetInput{Target: tt.target})
			s.Equal(tt.wantOK, ok)
			for _, c := range tt.contains {
				s.Contains(msg, c)
			}
		})
	}
	s.Run("a verified agent with the name is no reason, called alone", func() {
		validation.RegisterTargetValidator(
			func(_ context.Context) ([]validation.AgentTarget, error) {
				return []validation.AgentTarget{
					{MachineID: "m2", Hostname: "web-01"},
					{MachineID: "m1", Hostname: "web-01", Verified: true},
				}, nil
			},
		)
		validation.SetEnforceVerifiedRegistrations(true)
		defer validation.SetEnforceVerifiedRegistrations(false)
		_, ok := validation.UnverifiedTarget(context.Background(), "web-01")
		s.False(ok)
	})
	s.Run("no lister", func() {
		validation.RegisterTargetValidator(nil)
		_, ok := validation.UnverifiedTarget(context.Background(), "web-01")
		s.False(ok)
	})
}

func (s *TargetPublicTestSuite) TestScopeEntry() {
	tests := []struct {
		name  string
		entry string
		want  bool
	}{
		{name: "when the entry is a hostname", entry: "web-01", want: true},
		{name: "when the entry is a label", entry: "group:web", want: true},
		{name: "when the entry is a nested label", entry: "group:web.dev", want: true},
		{name: "when the entry is _all", entry: "_all", want: false},
		{name: "when the entry is _any", entry: "_any", want: false},
		{name: "when the entry is _local", entry: "_local", want: false},
		{name: "when the entry is empty", entry: "", want: false},
		{name: "when the label has no value", entry: "group:", want: false},
		{name: "when the label has no key", entry: ":web", want: false},
		{name: "when the label value is not subject safe", entry: "group:w*b", want: false},
		{name: "when the hostname starts with a dash", entry: "-web", want: false},
		{name: "when the hostname has an empty label", entry: "web..example", want: false},
		{name: "when the hostname ends with a dash", entry: "web-", want: false},
		{
			name:  "when the hostname is longer than 253 characters",
			entry: strings.Repeat(strings.Repeat("a", 63)+".", 4) + "a",
			want:  false,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, validation.ScopeEntry(tt.entry))
		})
	}
}

func (s *TargetPublicTestSuite) TestInScope() {
	agents := []validation.AgentTarget{
		{
			MachineID: "m-web1", Hostname: "web-01", Verified: true,
			Labels: map[string]string{"group": "web.dev"},
		},
		{
			MachineID: "m-db1", Hostname: "db-01", Verified: true,
			Labels: map[string]string{"group": "db"},
		},
		{MachineID: "m-app1", Hostname: "app-01"},
		{
			MachineID: "m-dup", Hostname: "web-09", Signed: true, HeldBy: "m-web9",
			Labels: map[string]string{"group": "db"},
		},
	}
	tests := []struct {
		name    string
		target  string
		scope   []string
		listErr error
		noList  bool
		enforce bool
		want    bool
	}{
		{name: "when the scope is empty", target: "_all", want: true},
		{name: "when a scoped token targets _all", target: "_all", scope: []string{"group:web"}},
		{name: "when a scoped token targets _any", target: "_any", scope: []string{"group:web"}},
		{
			name:   "when the label target is the scope's label",
			target: "group:web", scope: []string{"group:web"}, want: true,
		},
		{
			name:   "when the label target is under the scope's label",
			target: "group:web.dev", scope: []string{"group:web"}, want: true,
		},
		{
			name:   "when the label target is wider than the scope's label",
			target: "group:web", scope: []string{"group:web.dev"},
		},
		{
			name:   "when the label target only shares a prefix of the value",
			target: "group:webapp", scope: []string{"group:web"},
		},
		{
			name:   "when the label target has another key",
			target: "env:web", scope: []string{"group:web"},
		},
		{
			name:   "when the label target is not in a hostname scope",
			target: "group:web", scope: []string{"web-01"},
		},
		{
			name:   "when the scope names the host",
			target: "web-01", scope: []string{"web-01"}, want: true,
		},
		{
			name:   "when the scope names the host and the target is its machine ID",
			target: "m-web1", scope: []string{"web-01"}, want: true,
		},
		{
			name:   "when the host has a label the scope covers",
			target: "web-01", scope: []string{"group:web"}, want: true,
		},
		{
			name:   "when the host has no label the scope covers",
			target: "db-01", scope: []string{"group:web"},
		},
		{
			name:   "when the host is another host of a hostname scope",
			target: "db-01", scope: []string{"web-01"},
		},
		{
			name:   "when the host is not registered",
			target: "gone-01", scope: []string{"group:web"},
		},
		{
			name:   "when the registry cannot be read",
			target: "web-01", scope: []string{"group:web"}, listErr: errors.New("nats down"),
		},
		{
			name:   "when no registry is registered",
			target: "web-01", scope: []string{"group:web"}, noList: true,
		},
		{
			name:    "when the scope names the held hostname of a host and the target is its machine ID",
			target:  "m-dup",
			scope:   []string{"web-09"},
			enforce: true,
		},
		{
			name:   "when a host with a held hostname has a label the scope covers",
			target: "m-dup", scope: []string{"group:db"}, enforce: true, want: true,
		},
		{
			name:   "when the machine ID is of a registration that is not verified",
			target: "m-app1", scope: []string{"app-01"}, enforce: true,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var lister validation.AgentLister = func(
				_ context.Context,
			) ([]validation.AgentTarget, error) {
				return agents, tt.listErr
			}
			if tt.noList {
				lister = nil
			}
			validation.RegisterTargetValidator(lister)
			validation.SetEnforceVerifiedRegistrations(tt.enforce)
			defer validation.SetEnforceVerifiedRegistrations(false)

			s.Equal(tt.want, validation.InScope(context.Background(), tt.target, tt.scope))
		})
	}
}

// TestForgetAgent is a registration that changed after the list of the
// agents was read. Before, a job to a name that moved went to the machine
// that had the name for up to the 5 seconds of the cache.
func (s *TargetPublicTestSuite) TestForgetAgent() {
	// before and after are the list of the registry before and after the
	// registration changed.
	before := []validation.AgentTarget{
		{MachineID: "m-a", Hostname: "web-01"},
		{MachineID: "m-c", Hostname: "web-03"},
	}
	after := []validation.AgentTarget{
		{MachineID: "m-a", Hostname: "web-02"},
		{MachineID: "m-b", Hostname: "web-01"},
	}

	tests := []struct {
		name string
		// reads is how many requests read the list before the change, and
		// drops how many times the change is reported before the last.
		reads int
		drops int
		// inFlight is a read of the registry that starts before the last
		// report, and gives the list from before the change after it.
		inFlight   bool
		machineID  string
		hostname   string
		registered bool
		// validateFunc gets whether the last report dropped the list, and
		// the machine of web-01 after it.
		validateFunc func(dropped bool, web01 string)
	}{
		{
			name:       "when a registration has a new hostname, the list drops and web-01 is the new machine",
			reads:      1,
			machineID:  "m-a",
			hostname:   "web-02",
			registered: true,
			validateFunc: func(dropped bool, web01 string) {
				s.True(dropped)
				s.Equal("m-b", web01)
			},
		},
		{
			name:       "when a machine that the list does not have registers, the list drops",
			reads:      1,
			machineID:  "m-b",
			hostname:   "web-01",
			registered: true,
			validateFunc: func(dropped bool, web01 string) {
				s.True(dropped)
				s.Equal("m-b", web01)
			},
		},
		{
			name:      "when the registration of a machine of the list goes, the list drops",
			reads:     1,
			machineID: "m-c",
			validateFunc: func(dropped bool, web01 string) {
				s.True(dropped)
				s.Equal("m-b", web01)
			},
		},
		{
			name:       "when a registration only reports again, the list stays",
			reads:      1,
			machineID:  "m-a",
			hostname:   "web-01",
			registered: true,
			validateFunc: func(dropped bool, web01 string) {
				s.False(dropped)
				s.Equal("m-a", web01)
			},
		},
		{
			name:      "when a machine that the list does not have goes, the list stays",
			reads:     1,
			machineID: "m-z",
			validateFunc: func(dropped bool, web01 string) {
				s.False(dropped)
				s.Equal("m-a", web01)
			},
		},
		{
			name:       "when no request read the list, it has nothing to drop",
			machineID:  "m-a",
			hostname:   "web-02",
			registered: true,
			validateFunc: func(dropped bool, web01 string) {
				s.False(dropped)
				s.Equal("m-b", web01)
			},
		},
		{
			// Each registration reports each 10 seconds: a list that a drop
			// ended writes no second audit entry for the same change.
			name:       "when a drop ended the list, a second report of the change drops nothing",
			reads:      1,
			drops:      1,
			machineID:  "m-b",
			hostname:   "web-01",
			registered: true,
			validateFunc: func(dropped bool, web01 string) {
				s.False(dropped)
				s.Equal("m-b", web01)
			},
		},
		{
			name: "when a read of the registry is in progress at a report of the change, " +
				"the read fills no list, so the next request reads the new list",
			reads:      1,
			drops:      1,
			inFlight:   true,
			machineID:  "m-a",
			hostname:   "web-02",
			registered: true,
			validateFunc: func(dropped bool, web01 string) {
				s.False(dropped)
				s.Equal("m-b", web01)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var changed, block atomic.Bool
			started, release := make(chan struct{}), make(chan struct{})
			validation.RegisterTargetValidator(
				func(context.Context) ([]validation.AgentTarget, error) {
					if block.CompareAndSwap(true, false) {
						close(started)
						<-release

						return before, nil
					}
					if changed.Load() {
						return after, nil
					}

					return before, nil
				},
			)
			for range tc.reads {
				validation.ResolveTarget(context.Background(), "web-01")
			}
			changed.Store(true)
			cache := validation.AgentCache{}
			for range tc.drops {
				cache.ForgetAgent(tc.machineID, tc.hostname, tc.registered)
			}

			read := make(chan struct{})
			if tc.inFlight {
				block.Store(true)
				go func() {
					defer close(read)
					validation.ResolveTarget(context.Background(), "web-01")
				}()
				<-started
			}

			dropped := cache.ForgetAgent(tc.machineID, tc.hostname, tc.registered)

			if tc.inFlight {
				close(release)
				<-read
			}
			tc.validateFunc(dropped, validation.ResolveTarget(context.Background(), "web-01"))
		})
	}
}

func (s *TargetPublicTestSuite) TestTargetsOf() {
	web1 := validation.AgentTarget{MachineID: "m-web1", Hostname: "web-01"}
	web1Again := validation.AgentTarget{MachineID: "m-web2", Hostname: "web-01"}
	db1 := validation.AgentTarget{MachineID: "m-db1", Hostname: "db-01"}
	tests := []struct {
		name          string
		list          []validation.AgentTarget
		wantHostname  map[string][]validation.AgentTarget
		wantMachineID map[string][]validation.AgentTarget
	}{
		{
			name:          "when the list is empty, it has no keys",
			wantHostname:  map[string][]validation.AgentTarget{},
			wantMachineID: map[string][]validation.AgentTarget{},
		},
		{
			name: "when each agent has its own hostname, each key has one agent",
			list: []validation.AgentTarget{web1, db1},
			wantHostname: map[string][]validation.AgentTarget{
				"web-01": {web1},
				"db-01":  {db1},
			},
			wantMachineID: map[string][]validation.AgentTarget{
				"m-web1": {web1},
				"m-db1":  {db1},
			},
		},
		{
			name: "when two registrations claim a hostname, the key has both",
			list: []validation.AgentTarget{web1, web1Again},
			wantHostname: map[string][]validation.AgentTarget{
				"web-01": {web1, web1Again},
			},
			wantMachineID: map[string][]validation.AgentTarget{
				"m-web1": {web1},
				"m-web2": {web1Again},
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			byHostname, byMachineID := validation.ExportTargetsOf(tc.list)

			s.Equal(tc.wantHostname, byHostname)
			s.Equal(tc.wantMachineID, byMachineID)
		})
	}
}

func TestTargetPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TargetPublicTestSuite))
}

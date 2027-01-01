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

package command_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/command/mocks"
)

type ProcessPublicTestSuite struct {
	suite.Suite
}

// SetupTest gives the registries their first state, so that the tests can
// run again in one process.
func (s *ProcessPublicTestSuite) SetupTest() {
	command.ResetRegistry()
}

type ctxKey struct{}

// seen is what Serve did with the component: whether it started, and the
// context of its stop. Serve calls them from other goroutines.
type seen struct {
	mu      sync.Mutex
	started bool
	stopCtx context.Context
	stopErr error
}

// component is a mock component that records its calls in p.
func (s *ProcessPublicTestSuite) component(
	p *seen,
) command.Component {
	c := mocks.NewMockComponent(gomock.NewController(s.T()))
	c.EXPECT().Start().DoAndReturn(func() error {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.started = true

		return nil
	}).AnyTimes()
	c.EXPECT().Stop(gomock.Any()).Do(func(ctx context.Context) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.stopCtx = ctx
		p.stopErr = ctx.Err()
	}).AnyTimes()

	return c
}

func (s *ProcessPublicTestSuite) TestServe() {
	tests := []struct {
		name   string
		setup  func(context.Context, localDeps) (command.Running, error)
		method string
		uses   bool
		// wait is the Wait of the process.
		wait time.Duration
		// extra is a second method of the group.
		extra        *command.LocalMethod
		validateFunc func(err error, setupCtx context.Context, p *seen, cleaned context.Context)
		// check, when set, is the whole check of the row.
		check func()
	}{
		{
			name:   "when the setup works, the parts run until the context ends, then stop and clean up",
			method: "start",
			uses:   true,
			validateFunc: func(err error, setupCtx context.Context, p *seen, cleaned context.Context) {
				s.Require().NoError(err)
				s.Equal("root", setupCtx.Value(ctxKey{}))
				s.True(p.started)
				s.Require().NotNil(p.stopCtx)
				s.NoError(p.stopErr)
				s.Equal("root", p.stopCtx.Value(ctxKey{}))
				_, ok := p.stopCtx.Deadline()
				s.True(ok)
				s.Equal(p.stopCtx, cleaned)
			},
		},
		{
			name:   "when the process waits for its work at its stop, the stop gets the wait too",
			method: "start",
			uses:   true,
			wait:   time.Hour,
			validateFunc: func(err error, _ context.Context, p *seen, _ context.Context) {
				s.Require().NoError(err)
				deadline, ok := p.stopCtx.Deadline()
				s.Require().True(ok)
				s.Greater(time.Until(deadline), time.Hour)
			},
		},
		{
			name:   "when the setup fails, its error is the command's, and nothing starts",
			method: "start",
			uses:   true,
			setup: func(context.Context, localDeps) (command.Running, error) {
				return command.Running{}, errors.New("no port")
			},
			validateFunc: func(err error, _ context.Context, p *seen, _ context.Context) {
				s.EqualError(err, "no port")
				s.False(p.started)
			},
		},
		{
			name:   "when the method is not the group's, it is an error",
			method: "stop",
			uses:   true,
			validateFunc: func(err error, _ context.Context, _ *seen, _ context.Context) {
				s.ErrorContains(err, "has no method stop")
			},
		},
		{
			name:   "when the method is not a process, it is an error, not a panic",
			method: "get",
			uses:   true,
			extra: command.Method[struct{}, struct{}]("get").
				Handle(func(context.Context, localDeps, struct{}) (struct{}, error) {
					return struct{}{}, nil
				}),
			validateFunc: func(err error, _ context.Context, _ *seen, _ context.Context) {
				s.ErrorContains(err, "method get of the zzproc group is not a process")
			},
		},
		{
			name:   "when the Setup returns another type, it is an error, not a panic",
			method: "run",
			uses:   true,
			extra: command.Process("run").
				Setup(func(context.Context, localDeps) (int, error) { return 1, nil }),
			validateFunc: func(err error, _ context.Context, _ *seen, _ context.Context) {
				s.ErrorContains(
					err,
					"the Setup is func(context.Context, command_test.localDeps) (int, error)",
				)
			},
		},
		{
			name:   "when nothing gives the deps, it is an error",
			method: "start",
			validateFunc: func(err error, _ context.Context, _ *seen, _ context.Context) {
				s.ErrorContains(err, "is not given")
			},
		},
		{
			name: "when a component does not start, the process stops the components before it and fails at once",
			check: func() {
				first := &seen{}
				ok := s.component(first)
				failed := mocks.NewMockComponent(gomock.NewController(s.T()))
				failed.EXPECT().Start().Return(errors.New("no machine ID"))
				// No Stop: a Start that fails leaves nothing running.
				after := mocks.NewMockComponent(gomock.NewController(s.T()))

				cleaned := false
				g := command.Define("zzprocfail", "Process", command.Uses[struct{}](),
					command.Process("start").Short("Start it").
						Setup(func(context.Context, struct{}) (command.Running, error) {
							return command.Running{
								Components: []command.Component{ok, failed, after},
								Cleanup:    func(context.Context) { cleaned = true },
							}, nil
						}))
				command.Provide(g, func() struct{} { return struct{}{} })

				// The context never ends: Serve must return on the failed start.
				cmd := &cobra.Command{}
				cmd.SetContext(context.Background())

				done := make(chan error, 1)
				go func() { done <- command.Serve(cmd, g, "start") }()

				select {
				case err := <-done:
					s.EqualError(err, "no machine ID")
				case <-time.After(5 * time.Second):
					s.Fail("Serve waited after a component did not start")
				}
				first.mu.Lock()
				defer first.mu.Unlock()
				s.True(first.started)
				s.NotNil(first.stopCtx)
				s.True(cleaned)
			},
		},
		{
			name: "when the command has no context, the setup gets a background context",
			check: func() {
				g := command.Define("zzproc", "Process", command.Uses[struct{}](),
					command.Process("start").Short("Start it").
						Setup(func(ctx context.Context, _ struct{}) (command.Running, error) {
							s.NotNil(ctx)

							return command.Running{}, errors.New("stop here")
						}))

				s.EqualError(command.Serve(&cobra.Command{}, g, "start"), "stop here")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.check != nil {
				tc.check()

				return
			}
			p := &seen{}
			c := s.component(p)
			var setupCtx, cleaned context.Context
			setup := tc.setup
			if setup == nil {
				setup = func(ctx context.Context, _ localDeps) (command.Running, error) {
					setupCtx = ctx

					return command.Running{
						Components: []command.Component{c},
						Cleanup:    func(ctx context.Context) { cleaned = ctx },
						Wait:       tc.wait,
					}, nil
				}
			}
			methods := []command.Option{
				command.Uses[localDeps](),
				command.Process("start").Short("Start it").Setup(setup),
			}
			if tc.extra != nil {
				methods = append(methods, tc.extra)
			}
			g := command.Define("zzproc", "Process", methods...)
			if tc.uses {
				command.Provide(g, func() localDeps { return localDeps{} })
			}

			ctx, cancel := context.WithCancel(
				context.WithValue(context.Background(), ctxKey{}, "root"),
			)
			cmd := &cobra.Command{}
			cmd.SetContext(ctx)
			time.AfterFunc(10*time.Millisecond, cancel)
			defer cancel()

			tc.validateFunc(command.Serve(cmd, g, tc.method), setupCtx, p, cleaned)
		})
	}
}

// TestProcess holds that a process, which prints nothing, breaks no
// rule of the output.
func (s *ProcessPublicTestSuite) TestProcess() {
	g := command.Define("zzprocout", "Process", command.Uses[struct{}](),
		command.Process("start").Short("Start it").
			Setup(func(context.Context, struct{}) (command.Running, error) {
				return command.Running{}, nil
			}))
	command.AddCommands(g, &cobra.Command{Use: "start"})

	s.True(g.Method("start").IsProcess())
	s.Nil(g.Method("start").Output())
	for _, p := range command.ValidateOutput() {
		s.NotEqual("zzprocout", p.Group)
	}
}

func (s *ProcessPublicTestSuite) TestThen() {
	var order []string
	add := func(name string) func(context.Context) {
		return func(context.Context) { order = append(order, name) }
	}

	command.Then(command.Running{Cleanup: add("close")}, add("trace")).Cleanup(context.Background())
	command.Then(command.Running{}, add("only")).Cleanup(context.Background())

	s.Equal([]string{"close", "trace", "only"}, order)
}

func (s *ProcessPublicTestSuite) TestFlag() {
	m := command.Process("start").Flag("agent.max_jobs", "agent.hostname")
	s.Equal([]string{"agent.max_jobs", "agent.hostname"}, m.ConfigKeys())
}

func TestProcessPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ProcessPublicTestSuite))
}

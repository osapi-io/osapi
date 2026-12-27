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
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/command"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type RunnerPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	esc  *hostmocks.MockEscalator
	p    command.Provider
}

func (s *RunnerPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.esc = hostmocks.NewMockEscalator(s.ctrl)
	p, err := internalbehavior.Lookup(command.Behavior.Name()).Provider("debian", behavior.Host{
		Escalator: s.esc, CommandEnabled: func() bool { return true },
	})
	s.Require().NoError(err)
	s.p = p.(command.Provider)
}

func (s *RunnerPublicTestSuite) TearDownTest() {
	s.ctrl.Finish()
}

// answer is the JSON of the result of the step run.
func (s *RunnerPublicTestSuite) answer(
	r command.RunStepResult,
) []byte {
	b, err := json.Marshal(r)
	s.Require().NoError(err)

	return b
}

func (s *RunnerPublicTestSuite) TestExec() {
	tests := []struct {
		name    string
		in      command.ExecInput
		step    command.RunStepInput
		answer  command.RunStepResult
		err     error
		want    command.Result
		wantErr string
	}{
		{
			name: "when the program exits zero, the broker ran it as root",
			in: command.ExecInput{
				Command: "echo",
				Args:    []string{"hi"},
				Cwd:     "/tmp",
				Timeout: 5,
			},
			step: command.RunStepInput{
				Program: "echo",
				Args:    []string{"hi"},
				Cwd:     "/tmp",
				Timeout: 5,
			},
			answer: command.RunStepResult{Stdout: "hi\n", DurationMs: 3},
			want:   command.Result{Stdout: "hi\n", DurationMs: 3, Changed: true},
		},
		{
			name:   "when the program exits non-zero it is a result",
			in:     command.ExecInput{Command: "false"},
			step:   command.RunStepInput{Program: "false"},
			answer: command.RunStepResult{Stderr: "no\n", ExitCode: 1},
			want:   command.Result{Stderr: "no\n", ExitCode: 1, Changed: true},
		},
		{
			name:    "when the broker refuses the step",
			in:      command.ExecInput{Command: "nope"},
			step:    command.RunStepInput{Program: "nope"},
			err:     errors.New("the behavior command is not enabled"),
			wantErr: "run nope: the behavior command is not enabled",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.esc.EXPECT().
				Escalate(gomock.Any(), command.Name, "run", tc.step).
				Return(s.answer(tc.answer), tc.err)

			got, err := s.p.Exec(context.Background(), tc.in)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *RunnerPublicTestSuite) TestShell() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a command line runs in /bin/sh -c as root, with its directory and timeout",
			validateFunc: func() {
				s.esc.EXPECT().
					Escalate(gomock.Any(), command.Name, "run", command.RunStepInput{
						Program: "/bin/sh",
						Args:    []string{"-c", "echo a | wc -l"},
						Cwd:     "/",
						Timeout: 9,
					}).
					Return(s.answer(command.RunStepResult{Stdout: "1\n"}), nil)

				got, err := s.p.Shell(context.Background(),
					command.ShellInput{Command: "echo a | wc -l", Cwd: "/", Timeout: 9})
				s.NoError(err)
				s.Equal(command.Result{Stdout: "1\n", Changed: true}, got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestDisabled: a host whose enabled list does not name command runs no
// command, and sends nothing to the broker.
func (s *RunnerPublicTestSuite) TestDisabled() {
	tests := []struct {
		name    string
		enabled func() bool
	}{
		{
			name:    "a host whose enabled list does not name command refuses exec and shell",
			enabled: func() bool { return false },
		},
		{name: "a host with no reader of the enabled list refuses exec and shell"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p, err := internalbehavior.Lookup(command.Behavior.Name()).Provider("debian",
				behavior.Host{Escalator: s.esc, CommandEnabled: tc.enabled})
			s.Require().NoError(err)

			_, err = p.(command.Provider).Exec(
				context.Background(),
				command.ExecInput{Command: "true"},
			)
			s.ErrorIs(err, behavior.ErrCommandDisabled)
			_, err = p.(command.Provider).Shell(
				context.Background(),
				command.ShellInput{Command: "true"},
			)
			s.ErrorContains(err, "osapi agent privileged enable --name command")
		})
	}
}

// TestSpans: the spans of exec and shell hold no argument and no part of the
// command line, also when the broker refuses the step.
func (s *RunnerPublicTestSuite) TestSpans() {
	tests := []struct {
		name   string
		method string
		input  string
		err    error
	}{
		{
			name:   "when exec runs",
			method: "exec",
			input:  `{"command":"curl","args":["-H","marker"]}`,
		},
		{
			name:   "when the broker refuses exec",
			method: "exec",
			input:  `{"command":"curl","args":["marker"]}`,
			err:    errors.New("refused"),
		},
		{
			name:   "when shell runs",
			method: "shell",
			input:  `{"command":"echo marker","cwd":"/tmp"}`,
		},
	}
	prev := otel.GetTracerProvider()
	s.T().Cleanup(func() { otel.SetTracerProvider(prev) })

	for _, tc := range tests {
		s.Run(tc.name, func() {
			spans := tracetest.NewSpanRecorder()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			s.esc.EXPECT().
				Escalate(gomock.Any(), command.Name, "run", gomock.Any()).
				Return(s.answer(command.RunStepResult{Stdout: "ok"}), tc.err)

			_, err := internalbehavior.Lookup(command.Behavior.Name()).Method(tc.method).
				Invoke(context.Background(), s.p, []byte(tc.input))
			s.ErrorIs(err, tc.err)

			s.Require().NotEmpty(spans.Ended())
			for _, sp := range spans.Ended() {
				s.NotContains(
					fmt.Sprint(sp.Name(), sp.Attributes(), sp.Events(), sp.Status()),
					"marker",
				)
			}
		})
	}
}

func TestRunnerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RunnerPublicTestSuite))
}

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

package docker_test

import (
	"context"
	"encoding/json"
	"errors"
	osexec "os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/container/docker"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

const (
	cid     = "abc123"
	psLine  = `{"ID":"abc123","Names":"web","Image":"nginx","State":"%s","Status":"x"}`
	inspect = `[{"Id":"abc123","NetworkSettings":{"Ports":{"80/tcp":[],"443/tcp":[{"HostIp":"0.0.0.0","HostPort":"8443"}]}}}]`
)

type HostPublicTestSuite struct {
	suite.Suite
}

// docker answers as a host whose one container, web, is in state; an empty
// state is a host with no container. expect gets the calls that the test
// expects, with what each answers: m is the agent's, and root is the one of
// the privileged steps, which run as root.
func (s *HostPublicTestSuite) provider(
	state string,
	enabled bool,
	expect func(m, root *hostmocks.MockExec),
) docker.Provider {
	ctrl := gomock.NewController(s.T())
	m := hostmocks.NewMockExec(ctrl)
	root := hostmocks.NewMockExec(ctrl)
	esc := hostmocks.NewMockEscalator(ctrl)
	esc.EXPECT().Escalate(gomock.Any(), docker.Name, gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ string, step string, in any) ([]byte, error) {
			out, err := internalbehavior.Lookup(docker.Behavior.Name()).
				PrivilegedStep(step).
				Run(ctx, behavior.Host{Exec: root}, in)
			if err != nil {
				return nil, err
			}

			return json.Marshal(out)
		}).AnyTimes()
	extensiontest.ReadsThroughRunCmd(m)
	answer := func(args []string) (string, error) {
		switch strings.Join(args, " ") {
		case "version --format {{.Server.Version}}":
			if state == "down" {
				return "", errors.New("no daemon")
			}
			if state == "absent" {
				return "", osexec.ErrNotFound
			}
			return "29.1.3\n", nil
		case "ps -a --no-trunc --format {{json .}}":
			if state == "" {
				return "", nil
			}
			if state == "prefix" {
				// web's ID starts with abc, and a second container is named abc.
				return `{"ID":"abc123","Names":"web","State":"running"}` + "\n" +
					`{"ID":"fff999","Names":"abc","State":"exited"}` + "\n", nil
			}
			if state == "ambiguous" {
				return `{"ID":"abc123","Names":"web","State":"running"}` + "\n" +
					`{"ID":"abc456","Names":"api","State":"exited"}` + "\n", nil
			}
			if state == "two" {
				return `{"ID":"def456","Names":"web","State":"running"}` + "\n" +
					`{"ID":"abc123","Names":"api","State":"exited"}` + "\n", nil
			}
			return strings.Replace(psLine, "%s", state, 1) + "\n", nil
		case "inspect " + cid:
			if state == "uninspected" {
				return "", errors.New("no such object")
			}
			return inspect, nil
		}
		// gohai inspects each container of ps in one call.
		if strings.HasPrefix(strings.Join(args, " "), "inspect ") {
			return "[]", nil
		}
		return "", nil
	}
	m.EXPECT().RunCmd(gomock.Any(), "docker", gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, args []string) (string, error) {
			return answer(args)
		}).AnyTimes()
	// The read step reads the containers as root, through gohai.
	root.EXPECT().RunReadCmd(gomock.Any(), "docker", gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, args []string) ([]byte, error) {
			out, err := answer(args)

			return []byte(out), err
		}).AnyTimes()
	if expect != nil {
		expect(m, root)
	}
	p, err := docker.NewCLI(behavior.Host{
		Exec: m, Escalator: esc, CommandEnabled: func() bool { return enabled },
	})
	s.Require().NoError(err)

	return p
}

func (s *HostPublicTestSuite) TestReads() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a host whose docker does not answer is skipped",
			validateFunc: func() {
				_, err := s.provider("down", true, nil).List(context.Background(), "")
				s.ErrorIs(err, behavior.ErrUnsupported)
				_, err = s.provider("down", true, nil).Get(context.Background(), "web")
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name: "running leaves out a stopped container, and ports without a host port show alone",
			validateFunc: func() {
				got, err := s.provider("exited", true, nil).List(context.Background(), "running")
				s.Require().NoError(err)
				s.Empty(got)
				got, err = s.provider("running", true, nil).List(context.Background(), "")
				s.Require().NoError(err)
				s.Equal([]string{"0.0.0.0:8443->443/tcp", "80/tcp"}, got[0].Ports)
				got, err = s.provider("two", true, nil).List(context.Background(), "")
				s.Require().NoError(err)
				s.Equal([]string{"api", "web"}, []string{got[0].Name, got[1].Name})
			},
		},
		{
			name: "a read in part, where docker inspect fails, lists with its warning and gets and finds each container",
			validateFunc: func() {
				p := s.provider("uninspected", true, nil)
				got, err := p.List(context.Background(), "")
				s.Require().Len(got, 1)
				s.Equal("web", got[0].Name)
				warnings, err := behavior.Split(err)
				s.Require().NoError(err)
				s.Equal([]string{"docker inspect: no such object"}, warnings)
				e, err := p.Get(context.Background(), "web")
				s.Require().NoError(err)
				s.Equal(cid, e.ID)
				r, err := p.Create(
					context.Background(),
					docker.CreateInput{Name: "web", Image: "nginx"},
				)
				s.Require().NoError(err)
				s.Equal(docker.Result{Name: "web", ID: cid}, r)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestReadPaths: the agent reads through the read step, and a host with no
// escalator reads through gohai itself.
func (s *HostPublicTestSuite) TestReadPaths() {
	// gohai answers as the agent's docker, with the errors of version and of
	// inspect.
	agent := func(
		version error,
		inspect error,
	) docker.Provider {
		ctrl := gomock.NewController(s.T())
		m := hostmocks.NewMockExec(ctrl)
		extensiontest.ReadsThroughRunCmd(m)
		m.EXPECT().RunCmd(gomock.Any(), "docker", gomock.Any()).
			DoAndReturn(func(_ context.Context, _ string, args []string) (string, error) {
				switch args[0] {
				case "version":
					return "29.1.3\n", version
				case "ps":
					return strings.Replace(psLine, "%s", "running", 1) + "\n", nil
				case "inspect":
					if inspect != nil {
						return "", inspect
					}
					return "[]", nil
				}

				return "", nil
			}).AnyTimes()
		p, err := docker.NewCLI(behavior.Host{Exec: m})
		s.Require().NoError(err)

		return p
	}
	tests := []struct {
		name     string
		provider func() docker.Provider
		wantIs   error
		wantErr  string
		wantLen  int
		// wantWarnings are the warnings of a read in part.
		wantWarnings []string
	}{
		{
			name:     "when the host has no docker command, it is skipped",
			provider: func() docker.Provider { return s.provider("absent", true, nil) },
			wantIs:   behavior.ErrUnsupported,
		},
		{
			name: "when the escalation fails, it is the error",
			provider: func() docker.Provider {
				ctrl := gomock.NewController(s.T())
				esc := hostmocks.NewMockEscalator(ctrl)
				esc.EXPECT().Escalate(gomock.Any(), docker.Name, "containers", gomock.Any()).
					Return(nil, errors.New("refused"))
				p, err := docker.NewCLI(
					behavior.Host{Exec: hostmocks.NewMockExec(ctrl), Escalator: esc},
				)
				s.Require().NoError(err)

				return p
			},
			wantErr: "refused",
		},
		{
			name:     "when there is no escalator, the read runs gohai",
			provider: func() docker.Provider { return agent(nil, nil) },
			wantLen:  1,
		},
		{
			name:     "when there is no escalator and docker does not answer, it is skipped",
			provider: func() docker.Provider { return agent(errors.New("no daemon"), nil) },
			wantIs:   behavior.ErrUnsupported,
		},
		{
			name: "when there is no escalator and docker inspect fails, the read is in part",
			provider: func() docker.Provider {
				return agent(nil, errors.New("no such object"))
			},
			wantLen:      1,
			wantWarnings: []string{"docker inspect: no such object"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := tc.provider().List(context.Background(), "")
			warnings, err := behavior.Split(err)
			s.Equal(tc.wantWarnings, warnings)
			switch {
			case tc.wantIs != nil:
				s.ErrorIs(err, tc.wantIs)
			case tc.wantErr != "":
				s.EqualError(err, tc.wantErr)
			default:
				s.Require().NoError(err)
				s.Len(got, tc.wantLen)
			}
		})
	}
}

func (s *HostPublicTestSuite) TestLookup() {
	ctx := context.Background()
	tests := []struct {
		name      string
		state     string
		lookup    string
		wantName  string
		wantErrIs error
		wantErr   string
	}{
		{
			name:     "a name is the container of that name, not one whose ID starts with it",
			state:    "prefix",
			lookup:   "abc",
			wantName: "abc",
		},
		{
			name:     "a start of one ID is that container",
			state:    "prefix",
			lookup:   "abc1",
			wantName: "web",
		},
		{
			name:    "a start of two IDs is an error",
			state:   "ambiguous",
			lookup:  "abc",
			wantErr: "is the start of the ID of 2 containers",
		},
		{
			name:      "a start of no ID is not found",
			state:     "ambiguous",
			lookup:    "zzz",
			wantErrIs: behavior.ErrNotFound,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := s.provider(tc.state, true, nil).Get(ctx, tc.lookup)
			switch {
			case tc.wantErrIs != nil:
				s.ErrorIs(err, tc.wantErrIs)
			case tc.wantErr != "":
				s.ErrorContains(err, tc.wantErr)
			default:
				s.Require().NoError(err)
				s.Equal(tc.wantName, got.Name)
			}
		})
	}
}

// TestEnvRefused: a variable that docker's env file cannot hold as one line
// is refused before docker runs, for create and for exec.
func (s *HostPublicTestSuite) TestEnvRefused() {
	ctx := context.Background()
	for name, env := range map[string]map[string]secret.Value{
		"a key with =":                   {"A=B": "1"},
		"a key with a line end":          {"A\nB": "1"},
		"a key that starts with a digit": {"1A": "1"},
		"a value with a line end":        {"A": "1\nB=2"},
	} {
		s.Run(name, func() {
			_, err := s.provider("", true, nil).
				Create(ctx, docker.CreateInput{Name: "web", Image: "nginx", Env: env})
			s.ErrorContains(err, "environment variable")
			_, err = s.provider("running", true, nil).
				Exec(ctx, docker.ExecInput{Name: "web", Command: []string{"env"}, Env: env})
			s.ErrorContains(err, "environment variable")
		})
	}
}

func (s *HostPublicTestSuite) TestCreate() {
	ctx := context.Background()
	boom := errors.New("boom")
	full := docker.CreateInput{
		Name: "web", Image: "nginx", HostName: "box", DNS: []string{"1.1.1.1"},
		Ports: []string{"8080:80"}, Volumes: []string{"/a:/b"},
		Env: map[string]secret.Value{"B": "2", "A": "1"}, Command: []string{"run"}, AutoStart: true,
	}

	s.Run("each option goes to docker create, the environment on standard input", func() {
		p := s.provider("", true, func(m, root *hostmocks.MockExec) {
			root.EXPECT().RunPrivilegedCmdWithStdin(gomock.Any(), "docker", []string{
				"create", "--name", "web", "--hostname", "box", "--dns", "1.1.1.1",
				"-p", "8080:80", "-v", "/a:/b", "--env-file", "/dev/stdin", "--", "nginx", "run",
			}, "A=1\nB=2\n").Return(cid+"\n", nil)
			m.EXPECT().
				RunPrivilegedCmd(gomock.Any(), "docker", []string{"start", "web"}).
				Return("", nil)
		})
		got, err := p.Create(ctx, full)
		s.Require().NoError(err)
		s.Equal(docker.Result{Name: "web", ID: cid, Changed: true}, got)
	})
	s.Run("a name that the ID of another container starts with is still made", func() {
		p := s.provider("running", true, func(_, root *hostmocks.MockExec) {
			root.EXPECT().RunCmd(gomock.Any(), "docker",
				[]string{"create", "--name", "abc", "--", "nginx"}).Return("fff999\n", nil)
		})
		created, err := p.Create(ctx, docker.CreateInput{Name: "abc", Image: "nginx"})
		s.Require().NoError(err)
		s.Equal(docker.Result{Name: "abc", ID: "fff999", Changed: true}, created)
	})
	s.Run("a create that fails names the container", func() {
		p := s.provider("", true, func(_, root *hostmocks.MockExec) {
			root.EXPECT().
				RunCmd(gomock.Any(), "docker", gomock.Any()).
				Return("no such image", boom)
		})
		_, err := p.Create(ctx, docker.CreateInput{Name: "web", Image: "nginx"})
		s.ErrorIs(err, boom)
		s.ErrorContains(err, "docker create web")
		s.ErrorContains(err, "no such image")
	})
	s.Run("a start after the create that fails is the error", func() {
		p := s.provider("", true, func(m, root *hostmocks.MockExec) {
			root.EXPECT().RunCmd(gomock.Any(), "docker", gomock.Any()).Return(cid, nil)
			m.EXPECT().
				RunPrivilegedCmd(gomock.Any(), "docker", []string{"start", "web"}).
				Return("", boom)
		})
		_, err := p.Create(ctx, docker.CreateInput{Name: "web", Image: "nginx", AutoStart: true})
		s.ErrorIs(err, boom)
	})
	s.Run("a container that exists and is stopped is started when auto_start is set", func() {
		p := s.provider("exited", true, func(m, _ *hostmocks.MockExec) {
			m.EXPECT().
				RunPrivilegedCmd(gomock.Any(), "docker", []string{"start", "web"}).
				Return("", nil)
		})
		got, err := p.Create(ctx, docker.CreateInput{Name: "web", Image: "nginx", AutoStart: true})
		s.Require().NoError(err)
		s.Equal(docker.Result{Name: "web", ID: cid, Changed: true}, got)
	})
	s.Run("a start of a container that exists that fails is the error", func() {
		p := s.provider("exited", true, func(m, _ *hostmocks.MockExec) {
			m.EXPECT().
				RunPrivilegedCmd(gomock.Any(), "docker", []string{"start", "web"}).
				Return("", boom)
		})
		_, err := p.Create(ctx, docker.CreateInput{Name: "web", Image: "nginx", AutoStart: true})
		s.ErrorIs(err, boom)
	})
	// A create with a command or a bind mount runs a command on the host as
	// root, so a host whose enabled list does not name command refuses it
	// (GHSA-5wjc-r9cp-cx5x).
	commandsOff := []struct {
		name         string
		in           docker.CreateInput
		expect       func(m, root *hostmocks.MockExec)
		validateFunc func(docker.Result, error)
	}{
		{
			name: "with commands off, a create with a command is refused",
			in:   docker.CreateInput{Name: "new", Image: "alpine", Command: []string{"id"}},
			validateFunc: func(_ docker.Result, err error) {
				s.ErrorIs(err, behavior.ErrCommandDisabled)
			},
		},
		{
			name: "with commands off, a create with a bind mount is refused",
			in:   docker.CreateInput{Name: "new", Image: "alpine", Volumes: []string{"/:/host"}},
			validateFunc: func(_ docker.Result, err error) {
				s.ErrorIs(err, behavior.ErrCommandDisabled)
			},
		},
		{
			name: "with commands off, a create with neither is made",
			in:   docker.CreateInput{Name: "new", Image: "alpine"},
			expect: func(_, root *hostmocks.MockExec) {
				root.EXPECT().
					RunCmd(gomock.Any(), "docker", []string{"create", "--name", "new", "--", "alpine"}).
					Return("abc\n", nil)
			},
			validateFunc: func(got docker.Result, err error) {
				s.Require().NoError(err)
				s.True(got.Changed)
			},
		},
	}
	for _, tt := range commandsOff {
		s.Run(tt.name, func() {
			// With no expect, a privileged call fails the mock.
			tt.validateFunc(s.provider("", false, tt.expect).Create(ctx, tt.in))
		})
	}
	s.Run("a host whose docker does not answer is skipped", func() {
		_, err := s.provider("down", true, nil).
			Create(ctx, docker.CreateInput{Name: "web", Image: "nginx"})
		s.ErrorIs(err, behavior.ErrUnsupported)
	})
}

func (s *HostPublicTestSuite) TestChanges() {
	ctx := context.Background()
	boom := errors.New("boom")
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "delete runs docker rm -f, and its failure is the error",
			validateFunc: func() {
				p := s.provider("running", true, func(m, _ *hostmocks.MockExec) {
					m.EXPECT().
						RunPrivilegedCmd(gomock.Any(), "docker", []string{"rm", "-f", "web"}).
						Return("busy", boom)
				})
				_, err := p.Delete(ctx, "web")
				s.ErrorIs(err, boom)
			},
		},
		{
			name: "delete on a host whose docker does not answer is skipped",
			validateFunc: func() {
				_, err := s.provider("down", true, nil).Delete(ctx, "web")
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name: "start and stop that fail are the error",
			validateFunc: func() {
				p := s.provider("exited", true, func(m, _ *hostmocks.MockExec) {
					m.EXPECT().
						RunPrivilegedCmd(gomock.Any(), "docker", []string{"start", "web"}).
						Return("", boom)
				})
				_, err := p.Start(ctx, "web")
				s.ErrorIs(err, boom)
				p = s.provider("running", true, func(m, _ *hostmocks.MockExec) {
					m.EXPECT().
						RunPrivilegedCmd(gomock.Any(), "docker", []string{"stop", "web"}).
						Return("", boom)
				})
				_, err = p.Stop(ctx, "web", 0)
				s.ErrorIs(err, boom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *HostPublicTestSuite) TestExec() {
	ctx := context.Background()
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a host whose enabled list does not name command refuses it",
			validateFunc: func() {
				_, err := s.provider("running", false, nil).
					Exec(ctx, docker.ExecInput{Name: "web", Command: []string{"id"}})
				s.ErrorContains(err, "osapi agent privileged enable --name command")
			},
		},
		{
			name: "the environment goes on standard input, never in the arguments, and a code other than 0 is an answer",
			validateFunc: func() {
				p := s.provider("running", true, func(_, root *hostmocks.MockExec) {
					root.EXPECT().RunPrivilegedCmdFull(gomock.Any(), "docker", []string{
						"exec", "--env-file", "/dev/stdin", "-w", "/tmp", "--", "web", "false",
					}, "A=1\nB=2\n").Return("out", "err", 1, nil)
				})
				got, err := p.Exec(ctx, docker.ExecInput{
					Name: "web", Command: []string{"false"}, WorkingDir: "/tmp",
					Env: map[string]secret.Value{"B": "2", "A": "1"},
				})
				s.Require().NoError(err)
				s.Equal(
					docker.ExecResult{Stdout: "out", Stderr: "err", ExitCode: 1, Changed: true},
					got,
				)
			},
		},
		{
			name: "a command with no environment has no standard input",
			validateFunc: func() {
				p := s.provider("running", true, func(_, root *hostmocks.MockExec) {
					root.EXPECT().
						RunCmdFull(gomock.Any(), "docker", []string{"exec", "--", "web", "true"}, "", 0).
						Return(&behavior.CmdResult{Stdout: "ok"}, nil)
				})
				got, err := p.Exec(ctx, docker.ExecInput{Name: "web", Command: []string{"true"}})
				s.Require().NoError(err)
				s.Equal(docker.ExecResult{Stdout: "ok", Changed: true}, got)
			},
		},
		{
			name: "a command whose environment docker cannot read is the error",
			validateFunc: func() {
				boom := errors.New("boom")
				p := s.provider("running", true, func(_, root *hostmocks.MockExec) {
					root.EXPECT().
						RunPrivilegedCmdFull(gomock.Any(), "docker", gomock.Any(), "A=1\n").
						Return("", "", -1, boom)
				})
				_, err := p.Exec(ctx, docker.ExecInput{
					Name: "web", Command: []string{"x"}, Env: map[string]secret.Value{"A": "1"},
				})
				s.ErrorIs(err, boom)
			},
		},
		{
			name: "a step input that root refuses is the error",
			validateFunc: func() {
				_, err := s.provider("running", true, nil).
					Exec(ctx, docker.ExecInput{Name: "web", Command: []string{"x"}, WorkingDir: "/a/../b"})
				s.ErrorContains(err, "..")
			},
		},
		{
			name: "a command that docker cannot run is the error",
			validateFunc: func() {
				boom := errors.New("boom")
				p := s.provider("running", true, func(_, root *hostmocks.MockExec) {
					root.EXPECT().
						RunCmdFull(gomock.Any(), "docker", []string{"exec", "--", "web", "x"}, "", 0).
						Return(nil, boom)
				})
				_, err := p.Exec(ctx, docker.ExecInput{Name: "web", Command: []string{"x"}})
				s.ErrorIs(err, boom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestHostPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HostPublicTestSuite))
}

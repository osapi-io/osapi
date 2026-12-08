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

package schedule_test

import (
	"context"
	"errors"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	filemocks "github.com/osapi-io/osapi/internal/behaviors/managedfile/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/object"
	objectmocks "github.com/osapi-io/osapi/internal/behaviors/object/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/schedule"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	servicemocks "github.com/osapi-io/osapi/internal/behaviors/service/mocks"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// LinuxPublicTestSuite covers what no example can: a host with no facts,
// a directory of units that cannot be read, a provider that the agent
// does not have, and the check of a command on its own.
type LinuxPublicTestSuite struct {
	suite.Suite

	files    *filemocks.MockProvider
	objects  *objectmocks.MockProvider
	services *servicemocks.MockProvider
	exec     *hostmocks.MockExec
}

func (s *LinuxPublicTestSuite) SetupSubTest() {
	ctrl := gomock.NewController(s.T())
	s.files = filemocks.NewMockProvider(ctrl)
	s.objects = objectmocks.NewMockProvider(ctrl)
	s.services = servicemocks.NewMockProvider(ctrl)
	s.exec = hostmocks.NewMockExec(ctrl)
}

// required are the providers that schedule requires.
func (s *LinuxPublicTestSuite) required() map[string]any {
	return map[string]any{
		managedfile.Behavior.Name: s.files,
		object.Behavior.Name:      s.objects,
		service.Behavior.Name:     s.services,
	}
}

// TestNewLinux: an agent in a container, or with a required provider
// missing, has no schedule.
func (s *LinuxPublicTestSuite) TestNewLinux() {
	tests := []struct {
		name      string
		container bool
		drop      string
	}{
		{name: "when the agent is in a container", container: true},
		{name: "when the agent has no object store", drop: object.Behavior.Name},
		{name: "when the agent has no file state", drop: managedfile.Behavior.Name},
		{name: "when the agent has no services", drop: service.Behavior.Name},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			required := s.required()
			delete(required, tc.drop)

			_, err := schedule.NewLinux(host.Host{
				FS: memfs.New(), Container: tc.container, Required: required,
			})

			s.ErrorIs(err, behavior.ErrUnsupported)
		})
	}
}

// TestList: a directory of units that cannot be read fails the list, and
// a host with no directory of units has no schedule.
func (s *LinuxPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		fs           func() *failfs.FailFS
		validateFunc func([]schedule.Entry, error)
	}{
		{
			name: "when the directory of units cannot be read",
			fs: func() *failfs.FailFS {
				base := memfs.New()
				s.Require().NoError(base.MkdirAll("/etc/systemd/system", 0o755))
				f := failfs.New(base)
				s.Require().
					NoError(f.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == avfs.FnReadDir {
							return errors.New("disk on fire")
						}

						return nil
					}))

				return f
			},
			validateFunc: func(list []schedule.Entry, err error) {
				s.ErrorContains(err, "disk on fire")
				s.Nil(list)
			},
		},
		{
			name: "when the host has no directory of units",
			fs: func() *failfs.FailFS {
				return failfs.New(memfs.New())
			},
			validateFunc: func(list []schedule.Entry, err error) {
				s.NoError(err)
				s.Empty(list)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			p, err := schedule.NewLinux(host.Host{FS: tc.fs(), Required: s.required()})
			s.Require().NoError(err)

			tc.validateFunc(p.List(context.Background()))
		})
	}
}

// TestTemplate: a template renders with the vars, and with the facts of a
// host that gives them.
func (s *LinuxPublicTestSuite) TestTemplate() {
	tests := []struct {
		name  string
		text  string
		facts func() map[string]any
		want  string
	}{
		{
			name: "when the host has no facts, the template renders with the vars",
			text: "/bin/echo {{ .Vars.a }}",
			want: "ExecStart=/bin/echo x\n",
		},
		{
			name:  "when the host has facts, the template renders with them",
			text:  "/bin/echo {{ .Facts.os }}",
			facts: func() map[string]any { return map[string]any{"os": "linux"} },
			want:  "ExecStart=/bin/echo linux\n",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.exec.EXPECT().
				RunCmdFull(gomock.Any(), "systemd-analyze", []string{"calendar", "--", "daily"}, "", 0).
				Return(&exec.CmdResult{}, nil)
			s.objects.EXPECT().Object(gomock.Any(), "t.tmpl").
				Return(object.Object{Content: tc.text, ContentType: types.ContentTemplate}, nil)
			s.services.EXPECT().Deploy(gomock.Any(), gomock.Any(), true).
				DoAndReturn(func(_ context.Context, u service.Unit, _ bool) (bool, error) {
					if u.Name == "t" {
						s.Contains(u.Content, tc.want)
					}

					return false, nil
				}).Times(2)
			s.services.EXPECT().
				Act(gomock.Any(), gomock.Any(), "t.timer").
				Return(false, nil).
				Times(2)
			p, err := schedule.NewLinux(host.Host{
				FS: memfs.New(), Exec: s.exec, Facts: tc.facts, Required: s.required(),
			})
			s.Require().NoError(err)

			changed, err := p.Create(context.Background(), schedule.CreateInput{
				Name: "t", Object: "t.tmpl", Schedule: "daily", Vars: map[string]string{"a": "x"},
			})

			s.NoError(err)
			s.False(changed)
		})
	}
}

// TestCheckCommand: the check of a command for ExecStart=.
func (s *LinuxPublicTestSuite) TestCheckCommand() {
	tests := []struct {
		name    string
		line    string
		wantErr string
	}{
		{name: "when an absolute path with words", line: "/usr/bin/backup --full"},
		{name: "when a quote of the other kind is inside a quote", line: `/bin/echo "it's"`},
		{name: "when empty", line: "", wantErr: "one command line"},
		{name: "when a carriage return", line: "/bin/a\r/bin/b", wantErr: "one command line"},
		{name: "when a prefix of systemd", line: "+/bin/a", wantErr: "absolute path"},
		{name: "when a quote with no end", line: "/bin/echo 'a", wantErr: "end to each quote"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := schedule.ExportCheckCommand(tc.line)

			if tc.wantErr == "" {
				s.NoError(err)

				return
			}
			s.ErrorIs(err, behavior.ErrInvalid)
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

func TestLinuxPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LinuxPublicTestSuite))
}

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

	"github.com/osapi-io/osapi/internal/behaviors/schedule"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	servicemocks "github.com/osapi-io/osapi/internal/behaviors/service/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	filemocks "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	objectmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object/mocks"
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
		managedfile.Behavior.Name(): s.files,
		object.Behavior.Name():      s.objects,
		service.Behavior.Name():     s.services,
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
		{name: "when the agent has no object store", drop: object.Behavior.Name()},
		{name: "when the agent has no file state", drop: managedfile.Behavior.Name()},
		{name: "when the agent has no services", drop: service.Behavior.Name()},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			required := s.required()
			delete(required, tc.drop)

			_, err := schedule.NewLinux(behavior.Host{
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
			name: "when a timer is not a unit of schedule, it is not listed",
			fs: func() *failfs.FailFS {
				base := memfs.New()
				s.Require().NoError(base.MkdirAll("/etc/systemd/system", 0o755))
				for _, name := range []string{"nightly", "backup", "report"} {
					s.Require().NoError(base.WriteFile(
						"/etc/systemd/system/osapi-"+name+".timer", []byte("[Timer]\n"), 0o644))
				}
				s.recorded(map[string]map[string]string{
					"nightly": {service.MetaBehavior: "schedule", "schedule": "daily"},
					"backup":  {service.MetaBehavior: "service"},
					"report":  {"object": "report.timer"},
				})

				return failfs.New(base)
			},
			validateFunc: func(list []schedule.Entry, err error) {
				s.NoError(err)
				s.Equal([]schedule.Entry{{Name: "nightly", Schedule: "daily"}}, list)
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
			p, err := schedule.NewLinux(behavior.Host{FS: tc.fs(), Required: s.required()})
			s.Require().NoError(err)

			tc.validateFunc(p.List(context.Background()))
		})
	}
}

// recorded makes the record of the timer of each name hold its metadata.
func (s *LinuxPublicTestSuite) recorded(
	metadata map[string]map[string]string,
) {
	for name, meta := range metadata {
		path := "/etc/systemd/system/osapi-" + name + ".timer"
		s.files.EXPECT().Read(gomock.Any(), path).
			Return(managedfile.Record{Path: path, Metadata: meta}, nil)
	}
}

// TestGet: a timer that a different behavior deployed, or whose record has
// no behavior, is not a schedule.
func (s *LinuxPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		metadata     map[string]string
		validateFunc func(schedule.Entry, error)
	}{
		{
			name:     "when the timer is a unit of schedule, it is found",
			metadata: map[string]string{service.MetaBehavior: "schedule", "schedule": "daily"},
			validateFunc: func(e schedule.Entry, err error) {
				s.NoError(err)
				s.Equal(schedule.Entry{Name: "nightly", Schedule: "daily"}, e)
			},
		},
		{
			name:     "when the timer is a unit of service, it is not found",
			metadata: map[string]string{service.MetaBehavior: "service"},
			validateFunc: func(_ schedule.Entry, err error) {
				s.ErrorIs(err, behavior.ErrNotFound)
			},
		},
		{
			name: "when the record has limits that are not JSON, the read fails",
			metadata: map[string]string{
				service.MetaBehavior: "schedule", "schedule": "daily", "limits": "{",
			},
			validateFunc: func(_ schedule.Entry, err error) {
				s.ErrorContains(err, `the limits of schedule "nightly"`)
			},
		},
		{
			name:     "when the record of the timer has no behavior, it is not found",
			metadata: map[string]string{"object": "nightly.timer"},
			validateFunc: func(_ schedule.Entry, err error) {
				s.ErrorIs(err, behavior.ErrNotFound)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.recorded(map[string]map[string]string{"nightly": tc.metadata})
			p, err := schedule.NewLinux(behavior.Host{FS: memfs.New(), Required: s.required()})
			s.Require().NoError(err)

			tc.validateFunc(p.Get(context.Background(), "nightly"))
		})
	}
}

// TestDelete: the timer is removed before its service, so that the timer
// cannot start the service after the service is gone. A failure stops the
// delete.
func (s *LinuxPublicTestSuite) TestDelete() {
	tests := []struct {
		name         string
		timerErr     error
		validateFunc func(bool, error)
	}{
		{
			name: "when each unit is removed, the timer goes first",
			validateFunc: func(changed bool, err error) {
				s.NoError(err)
				s.True(changed)
			},
		},
		{
			name:     "when the timer cannot be removed, the service stays",
			timerErr: errors.New("bus is down"),
			validateFunc: func(changed bool, err error) {
				s.EqualError(err, "bus is down")
				s.False(changed)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			timer := s.services.EXPECT().Remove(gomock.Any(), "nightly.timer").
				Return(tc.timerErr == nil, tc.timerErr)
			if tc.timerErr == nil {
				s.services.EXPECT().Remove(gomock.Any(), "nightly").Return(true, nil).
					After(timer)
			}
			p, err := schedule.NewLinux(behavior.Host{FS: memfs.New(), Required: s.required()})
			s.Require().NoError(err)

			tc.validateFunc(p.Delete(context.Background(), "nightly"))
		})
	}
}

// TestTemplate: a template renders with the vars, and with the facts of a
// host that gives them.
func (s *LinuxPublicTestSuite) TestTemplate() {
	tests := []struct {
		name  string
		text  string
		facts func() *types.Facts
		want  string
	}{
		{
			name: "when the host has no facts, the template renders with the vars",
			text: "/bin/echo {{ .Vars.a }}",
			want: "ExecStart=/bin/echo x\n",
		},
		{
			name:  "when the host has facts, the template renders with them",
			text:  `/bin/echo {{ .Fact "arch" }}`,
			facts: func() *types.Facts { return &types.Facts{Architecture: "arm64"} },
			want:  "ExecStart=/bin/echo arm64\n",
		},
		{
			name: "when the host is renamed after the provider is made, the template renders the new name",
			text: "/bin/echo {{ .Hostname }}",
			want: "ExecStart=/bin/echo web-02\n",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.exec.EXPECT().
				RunCmdFull(gomock.Any(), "systemd-analyze", []string{"calendar", "--", "daily"}, "", 0).
				Return(&behavior.CmdResult{}, nil)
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
			name := "web-01"
			p, err := schedule.NewLinux(behavior.Host{
				FS: memfs.New(), Exec: s.exec, Facts: tc.facts, Required: s.required(),
				Hostname: func() string { return name },
			})
			s.Require().NoError(err)
			// A rename after the build reaches the next create.
			name = "web-02"

			result, err := p.Create(context.Background(), schedule.CreateInput{
				Name: "t", Object: "t.tmpl", Schedule: "daily", Vars: map[string]string{"a": "x"},
			})

			s.NoError(err)
			s.False(result.Changed)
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
			err := schedule.CheckCommand(tc.line)

			if tc.wantErr == "" {
				s.NoError(err)

				return
			}
			s.ErrorIs(err, behavior.ErrInvalid)
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}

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

package service_test

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/provider/localstate"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	managedfilemocks "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	objectmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object/mocks"
)

const (
	unitPath = "/etc/systemd/system/osapi-app.service"
	unitText = "[Service]\nExecStart=/usr/local/bin/app\n"
)

// LinuxPublicTestSuite covers what no example can: systemctl
// daemon-reload failing, which a fake host's commands do not do.
type LinuxPublicTestSuite struct {
	suite.Suite

	files   *managedfilemocks.MockProvider
	objects *objectmocks.MockProvider
	exec    *hostmocks.MockExec
	fs      avfs.VFS
}

func (s *LinuxPublicTestSuite) SetupSubTest() {
	ctrl := gomock.NewController(s.T())
	s.files = managedfilemocks.NewMockProvider(ctrl)
	// Whether a file is at a path changes no answer that these callers read:
	// they read only whether osapi deployed it.
	s.files.EXPECT().Exists(gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
	s.objects = objectmocks.NewMockProvider(ctrl)
	s.exec = hostmocks.NewMockExec(ctrl)
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll("/etc/systemd/system", 0o755))
}

func (s *LinuxPublicTestSuite) provider() service.Provider {
	p, err := internalbehavior.Lookup(service.Behavior.Name()).
		Provider(internalbehavior.PlatformLinux, behavior.Host{
			FS:   s.fs,
			Exec: s.exec,
			Required: map[string]any{
				managedfile.Behavior.Name(): s.files,
				object.Behavior.Name():      s.objects,
			},
		})
	s.Require().NoError(err)

	return p.(service.Provider)
}

// marked matches a write of the unit whose record carries the mark of a
// reload that did not finish, beside the object it came from.
func marked() gomock.Matcher {
	return gomock.Cond(func(f managedfile.File) bool {
		return f.Path == unitPath && string(f.Content) == unitText &&
			f.Object == "app.service" && f.ObjectSHA256 == "abc" &&
			maps.Equal(f.Metadata, map[string]string{
				"object": "app.service", managedfile.Unapplied: "true",
			})
	})
}

// TestRetryAfterAFailedDeploy: a unit whose file landed and whose reload of
// systemd failed is reloaded by a retry with the same input. The record of
// the file is marked, so the retry's write changes; managedfile's own test
// shows that a marked record makes a write of the same content change. A
// call after a reload that worked changes nothing.
func (s *LinuxPublicTestSuite) TestRetryAfterAFailedDeploy() {
	tests := []struct {
		name        string
		written     bool
		reload      error
		markErr     error
		wantChanged bool
		wantError   string
	}{
		{
			name:      "when the reload fails, the record is marked",
			written:   true,
			reload:    errors.New("bus is down"),
			wantError: "systemctl daemon-reload: bus is down",
		},
		{
			name:      "when the reload fails and the record cannot be marked, it is both errors",
			written:   true,
			reload:    errors.New("bus is down"),
			markErr:   errors.New("store down"),
			wantError: "systemctl daemon-reload: bus is down\nstore down",
		},
		{
			name:        "when the retry's write changes the marked record, it reloads",
			written:     true,
			wantChanged: true,
		},
		{
			name: "when systemd was reloaded, it changes nothing",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.files.EXPECT().Read(gomock.Any(), unitPath).Return(managedfile.Record{
				Path: unitPath, Metadata: map[string]string{"object": "app.service"},
			}, nil)
			s.objects.EXPECT().Object(gomock.Any(), "app.service").
				Return(object.Object{Content: unitText, SHA256: "abc"}, nil)
			s.files.EXPECT().Write(gomock.Any(), gomock.Cond(func(f managedfile.File) bool {
				return f.Metadata[managedfile.Unapplied] == ""
			})).Return(tc.written, nil)
			if tc.written {
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "systemctl", []string{"daemon-reload"}).
					Return("", tc.reload)
			}
			if tc.reload != nil {
				s.files.EXPECT().Write(gomock.Any(), marked()).Return(true, tc.markErr)
			}

			changed, err := s.provider().Deploy(
				context.Background(), service.Unit{Name: "app", Object: "app.service"}, false)

			s.Equal(tc.wantChanged, changed)
			if tc.wantError != "" {
				s.EqualError(err, tc.wantError)

				return
			}
			s.NoError(err)
		})
	}
}

// TestNewLinux: an agent with no file state reads the services and refuses
// each write, as in a container, and one with no object store refuses a
// deploy of an object. No method calls a nil provider.
func (s *LinuxPublicTestSuite) TestNewLinux() {
	tests := []struct {
		name         string
		noFiles      bool
		noObjects    bool
		settle       string
		validateFunc func(service.Provider, error)
	}{
		{
			name:    "when managedfile has no provider, a deploy is unsupported",
			noFiles: true,
			validateFunc: func(p service.Provider, err error) {
				s.Require().NoError(err)
				s.NotPanics(func() {
					_, err = p.Deploy(
						context.Background(),
						service.Unit{Name: "app", Content: unitText},
						true,
					)
				})
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name:      "when there is no object store, a deploy of an object is unsupported",
			noObjects: true,
			validateFunc: func(p service.Provider, err error) {
				s.Require().NoError(err)
				s.NotPanics(func() {
					_, err = p.Deploy(
						context.Background(),
						service.Unit{Name: "app", Object: "app.service"},
						true,
					)
				})
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name:   "when the settle of the settings is not a duration, it is the error",
			settle: "soon",
			validateFunc: func(_ service.Provider, err error) {
				s.ErrorContains(err, "the settle of the settings")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			required := map[string]any{}
			if !tc.noFiles {
				required[managedfile.Behavior.Name()] = s.files
			}
			if !tc.noFiles && tc.settle == "" {
				s.files.EXPECT().Read(gomock.Any(), unitPath).
					Return(managedfile.Record{}, managedfile.ErrNotManaged)
			}
			if !tc.noObjects {
				required[object.Behavior.Name()] = s.objects
			}
			p, err := internalbehavior.Lookup(service.Behavior.Name()).
				Provider(internalbehavior.PlatformLinux, behavior.Host{
					FS:       s.fs,
					Exec:     s.exec,
					Settings: service.Settings{Settle: tc.settle},
					Required: required,
				})
			sp, _ := p.(service.Provider)
			tc.validateFunc(sp, err)
		})
	}
}

// TestDeploy: a name that ends in @ is a template unit, such as
// osapi-app@.service for app@, which systemd starts only as an instance.
func (s *LinuxPublicTestSuite) TestDeploy() {
	tests := []struct {
		name     string
		unit     service.Unit
		wantPath string
	}{
		{
			name:     "when the name ends in @, it deploys a template unit",
			unit:     service.Unit{Name: "app@", Content: unitText},
			wantPath: "/etc/systemd/system/osapi-app@.service",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.files.EXPECT().Read(gomock.Any(), tc.wantPath).
				Return(managedfile.Record{}, managedfile.ErrNotManaged)
			s.files.EXPECT().Write(gomock.Any(), gomock.Cond(func(f managedfile.File) bool {
				return f.Path == tc.wantPath && string(f.Content) == unitText
			})).Return(true, nil)
			s.exec.EXPECT().
				RunPrivilegedCmd(gomock.Any(), "systemctl", []string{"daemon-reload"}).
				Return("", nil)

			changed, err := s.provider().Deploy(context.Background(), tc.unit, true)

			s.Require().NoError(err)
			s.True(changed)
		})
	}
}

// TestFor: a unit records the behavior that deployed it. A provider of
// service refuses a unit of schedule, and the provider that For gives
// schedule refuses a unit of service, each with ErrNotManaged. A deploy
// through For records the behavior and the metadata of schedule. A
// provider that only reads, as in a container, is the same for each
// behavior.
func (s *LinuxPublicTestSuite) TestFor() {
	scheduled := managedfile.Record{
		Path: unitPath, Metadata: map[string]string{service.MetaBehavior: "schedule"},
	}
	tests := []struct {
		name         string
		owner        string
		record       managedfile.Record
		recordErr    error
		container    bool
		run          func(service.Provider) (bool, error)
		validateFunc func(bool, error)
	}{
		{
			name:      "when the provider only reads, For gives it back",
			owner:     "schedule",
			container: true,
			run: func(p service.Provider) (bool, error) {
				return p.Deploy(
					context.Background(),
					service.Unit{Name: "app", Content: unitText},
					true,
				)
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name:   "when service deploys a unit of schedule, it is not managed",
			record: scheduled,
			run: func(p service.Provider) (bool, error) {
				return p.Deploy(
					context.Background(),
					service.Unit{Name: "app", Content: unitText},
					true,
				)
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorIs(err, behavior.ErrNotManaged)
				s.ErrorContains(err, "is a unit of schedule")
			},
		},
		{
			name:   "when service removes a unit of schedule, it is not managed",
			record: scheduled,
			run: func(p service.Provider) (bool, error) {
				return p.Remove(context.Background(), "app")
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorIs(err, behavior.ErrNotManaged)
			},
		},
		{
			name:   "when service acts on a unit of schedule, it is not managed",
			record: scheduled,
			run: func(p service.Provider) (bool, error) {
				return p.Act(context.Background(), "start", "app")
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorIs(err, behavior.ErrNotManaged)
			},
		},
		{
			name:  "when schedule deploys a unit of service, it is not managed",
			owner: "schedule",
			record: managedfile.Record{
				Path:     unitPath,
				Metadata: map[string]string{"object": "app.service"},
			},
			run: func(p service.Provider) (bool, error) {
				return p.Deploy(
					context.Background(),
					service.Unit{Name: "app", Content: unitText},
					true,
				)
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorIs(err, behavior.ErrNotManaged)
				s.ErrorContains(err, "is a unit of service")
			},
		},
		{
			name:      "when schedule deploys a new unit, it records schedule and its metadata",
			owner:     "schedule",
			recordErr: managedfile.ErrNotManaged,
			run: func(p service.Provider) (bool, error) {
				s.files.EXPECT().Write(gomock.Any(), gomock.Cond(func(f managedfile.File) bool {
					return maps.Equal(f.Metadata, map[string]string{
						service.MetaBehavior: "schedule", "schedule": "daily",
					})
				})).Return(true, nil)
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "systemctl", []string{"daemon-reload"}).
					Return("", nil)

				return p.Deploy(
					context.Background(),
					service.Unit{Name: "app", Content: unitText},
					true,
				)
			},
			validateFunc: func(changed bool, err error) {
				s.NoError(err)
				s.True(changed)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.files.EXPECT().Read(gomock.Any(), unitPath).Return(tc.record, tc.recordErr).AnyTimes()
			p := s.provider()
			if tc.container {
				reader, err := internalbehavior.Lookup(service.Behavior.Name()).
					Provider(internalbehavior.PlatformLinux, behavior.Host{
						FS: s.fs, Exec: s.exec, Container: true,
					})
				s.Require().NoError(err)
				p = reader.(service.Provider)
			}
			if tc.owner != "" {
				before := p
				p = service.For(p, tc.owner, map[string]string{"schedule": "daily"})
				if tc.container {
					s.Same(before, p)
				}
			}

			tc.validateFunc(tc.run(p))
		})
	}
}

// TestRemove: a unit with no link that does not run, such as one that
// systemd cannot load because of a bad line, has nothing to disable, so no
// disable runs and its file is removed. A unit with a link that systemctl
// enable made, or a unit that still runs because its stop failed, keeps its
// file when the disable fails.
func (s *LinuxPublicTestSuite) TestRemove() {
	// removeWithoutTheUnitFileRow is a case of a record of a unit whose file is not on the host, such as the record that a VM built again with the same name keeps, is dropped, and the remove changes nothing.
	type removeWithoutTheUnitFileRow struct {
		name      string
		remove    error
		wantError string
	}
	removeWithoutTheUnitFile := func(tc removeWithoutTheUnitFileRow) {
		s.files.EXPECT().Read(gomock.Any(), unitPath).Return(managedfile.Record{
			Path: unitPath, Metadata: map[string]string{"object": "app.service"},
		}, nil)
		s.files.EXPECT().Remove(gomock.Any(), unitPath).Return(false, tc.remove)

		changed, err := s.provider().Remove(context.Background(), "app")

		s.False(changed)
		if tc.wantError != "" {
			s.EqualError(err, tc.wantError)

			return
		}
		s.NoError(err)
	}

	// rootCall is a call of systemctl as root, and its error.
	type rootCall struct {
		args []string
		err  error
	}
	tests := []struct {
		name         string
		disable      error
		skipsDisable bool
		// calls, when not nil, are the calls of systemctl as root before
		// the remove, in place of disable --now.
		calls []rootCall
		// service is the name of the service, app when it is empty.
		service string
		links   []string
		// symlinks are the links below /etc/systemd/system, by their path
		// in it, to their targets.
		symlinks map[string]string
		// unreadable is a directory that cannot be read.
		unreadable   string
		units        string
		unitsErr     error
		removes      bool
		validateFunc func(bool, error)
		// check, when set, is the whole check of the row.
		check func()
	}{
		{
			name:    "when the unit has a link and the disable works, the unit is removed",
			links:   []string{"multi-user.target.wants/osapi-app.service"},
			removes: true,
			validateFunc: func(changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
			},
		},
		{
			name:  "when the unit has an alias and the disable works, the unit is removed",
			links: []string{"multi-user.target.wants"},
			symlinks: map[string]string{
				"app.service": "/etc/systemd/system/osapi-app.service",
			},
			removes: true,
			validateFunc: func(changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
			},
		},
		{
			name:         "when the unit has no link and does not run, no disable runs and it is removed",
			skipsDisable: true,
			links:        []string{"multi-user.target.wants/other.service", "osapi-app.service.d"},
			symlinks: map[string]string{
				"other-alias.service":                       "/etc/systemd/system/other.service",
				"multi-user.target.wants/other@web.service": "/etc/systemd/system/other@.service",
			},
			removes: true,
			validateFunc: func(changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
			},
		},
		{
			name:    "when the disable fails and the unit has a link, it fails",
			disable: errors.New("exit status 1"),
			links:   []string{"multi-user.target.wants/osapi-app.service"},
			validateFunc: func(changed bool, err error) {
				s.EqualError(err, "systemctl disable: exit status 1")
				s.False(changed)
			},
		},
		{
			name:    "when a template has an enabled instance, it is disabled with no stop and removed",
			service: "app@",
			links:   []string{"multi-user.target.wants"},
			symlinks: map[string]string{
				"multi-user.target.wants/osapi-app@web.service": "/etc/systemd/system/osapi-app@.service",
			},
			calls:   []rootCall{{args: []string{"disable", "osapi-app@.service"}}},
			removes: true,
			validateFunc: func(changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
			},
		},
		{
			name:    "when the disable of a template with an enabled instance fails, it fails",
			service: "app@",
			links:   []string{"multi-user.target.wants"},
			symlinks: map[string]string{
				"multi-user.target.wants/osapi-app@web.service": "/etc/systemd/system/osapi-app@.service",
			},
			calls: []rootCall{{
				args: []string{"disable", "osapi-app@.service"}, err: errors.New("exit status 1"),
			}},
			validateFunc: func(changed bool, err error) {
				s.EqualError(err, "systemctl disable: exit status 1")
				s.False(changed)
			},
		},
		{
			name:    "when an instance of a template runs with no link, it is stopped and the template removed",
			service: "app@",
			units: "osapi-app@web.service loaded active running App\n" +
				"osapi-app@3-192.0.2.1:8080-192.0.2.2:5555.service loaded active running App\n" +
				"osapi-app@db.service loaded inactive dead App\n" +
				"osapi-app@web.socket loaded active listening App\n" +
				"osapi-app.service loaded active running App\n" +
				"osapi-other@web.service loaded active running Other\n",
			calls: []rootCall{
				{args: []string{"stop", "osapi-app@web.service"}},
				{args: []string{"stop", "osapi-app@3-192.0.2.1:8080-192.0.2.2:5555.service"}},
			},
			removes: true,
			validateFunc: func(changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
			},
		},
		{
			name:    "when the stop of an instance fails, the template keeps its file",
			service: "app@",
			units:   "osapi-app@web.service loaded active running App\n",
			calls: []rootCall{{
				args: []string{"stop", "osapi-app@web.service"}, err: errors.New("exit status 1"),
			}},
			validateFunc: func(changed bool, err error) {
				s.EqualError(err, "systemctl stop: exit status 1")
				s.False(changed)
			},
		},
		{
			name:     "when the instances of a template cannot be read, it fails",
			service:  "app@",
			unitsErr: errors.New("bus is down"),
			calls:    []rootCall{},
			validateFunc: func(changed bool, err error) {
				s.ErrorContains(err, "bus is down")
				s.False(changed)
			},
		},
		{
			name:       "when the disable fails and a .wants directory cannot be read, it fails",
			disable:    errors.New("exit status 1"),
			links:      []string{"multi-user.target.wants"},
			unreadable: "/etc/systemd/system/multi-user.target.wants",
			validateFunc: func(changed bool, err error) {
				s.EqualError(err, "systemctl disable: exit status 1")
				s.False(changed)
			},
		},
		{
			name:       "when the disable fails and a link cannot be read, it fails",
			disable:    errors.New("exit status 1"),
			unreadable: "/etc/systemd/system",
			validateFunc: func(changed bool, err error) {
				s.EqualError(err, "systemctl disable: exit status 1")
				s.False(changed)
			},
		},
		{
			name:    "when the stop of a unit that was never enabled fails, the unit keeps its file",
			disable: errors.New("exit status 1"),
			units:   "osapi-app.service loaded active running App\n",
			validateFunc: func(changed bool, err error) {
				s.EqualError(err, "systemctl disable: exit status 1")
				s.False(changed)
				_, statErr := s.fs.Stat(unitPath)
				s.NoError(statErr)
			},
		},
		{
			name:     "when the disable fails and the state of the unit cannot be read, it fails",
			disable:  errors.New("exit status 1"),
			unitsErr: errors.New("bus is down"),
			validateFunc: func(changed bool, err error) {
				s.EqualError(err, "systemctl disable: exit status 1")
				s.False(changed)
			},
		},
		{
			name: "when the unit file is not there, the record is dropped",
			check: func() {
				removeWithoutTheUnitFile(removeWithoutTheUnitFileRow{
					name: "when the unit file is not there, the record is dropped",
				})
			},
		},
		{
			name: "when the record cannot be dropped, it fails",
			check: func() {
				removeWithoutTheUnitFile(removeWithoutTheUnitFileRow{
					name:      "when the record cannot be dropped, it fails",
					remove:    errors.New("update state: kv is down"),
					wantError: "update state: kv is down",
				})
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.check != nil {
				tc.check()

				return
			}
			name := cmp.Or(tc.service, "app")
			unit := "osapi-" + name + ".service"
			path := "/etc/systemd/system/" + unit
			s.Require().NoError(s.fs.WriteFile(path, []byte(unitText), 0o644))
			for _, l := range tc.links {
				s.Require().NoError(s.fs.MkdirAll(s.fs.Join("/etc/systemd/system", l), 0o755))
			}
			for link, to := range tc.symlinks {
				s.Require().NoError(s.fs.Symlink(to, s.fs.Join("/etc/systemd/system", link)))
			}
			if tc.units != "" || tc.unitsErr != nil {
				// systemd booted the host, so the state of the unit is read
				// from systemctl.
				s.Require().NoError(s.fs.MkdirAll("/run/systemd/system", 0o755))
				s.exec.EXPECT().RunReadCmd(
					gomock.Any(), "systemctl", gomock.Cond(func(a []string) bool {
						return len(a) > 0 && a[0] == "list-units"
					}),
				).Return([]byte(tc.units), tc.unitsErr)
				if tc.unitsErr == nil {
					s.exec.EXPECT().RunReadCmd(
						gomock.Any(), "systemctl", gomock.Cond(func(a []string) bool {
							return len(a) > 0 && a[0] == "list-unit-files"
						}),
					).Return([]byte{}, nil)
				}
			}
			fsys := s.fs
			if tc.unreadable != "" {
				broken := failfs.New(s.fs)
				s.Require().NoError(broken.SetFailFunc(
					func(_ avfs.VFSBase, f avfs.FnVFS, p *failfs.FailParam) error {
						if f == avfs.FnReadDir && p.Path == tc.unreadable {
							return errors.New("permission denied")
						}

						return nil
					}))
				fsys = broken
			}
			s.files.EXPECT().Read(gomock.Any(), path).
				Return(managedfile.Record{Path: path}, nil)
			switch {
			case tc.calls != nil:
				for _, c := range tc.calls {
					s.exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", c.args).
						Return("", c.err)
				}
			case !tc.skipsDisable:
				s.exec.EXPECT().RunPrivilegedCmd(
					gomock.Any(), "systemctl", []string{"disable", "--now", unit},
				).Return("", tc.disable)
			}
			if tc.removes {
				s.files.EXPECT().Remove(gomock.Any(), path).Return(true, nil)
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "systemctl", []string{"daemon-reload"})
			}
			p, err := internalbehavior.Lookup(service.Behavior.Name()).
				Provider(internalbehavior.PlatformLinux, behavior.Host{
					FS:   fsys,
					Exec: s.exec,
					Required: map[string]any{
						managedfile.Behavior.Name(): s.files,
						object.Behavior.Name():      s.objects,
					},
				})
			s.Require().NoError(err)

			changed, err := p.(service.Provider).Remove(context.Background(), name)

			tc.validateFunc(changed, err)
		})
	}
}

// TestRetryAfterAFailedRemove: when the reload fails after a remove, the
// unit file is put back with its record marked, so a retry removes it and
// reloads again. Without the file, nothing can be put back.
func (s *LinuxPublicTestSuite) TestRetryAfterAFailedRemove() {
	tests := []struct {
		name      string
		onDisk    bool
		markErr   error
		wantError string
	}{
		{
			name:      "when the file is there, it is put back",
			onDisk:    true,
			wantError: "systemctl daemon-reload: bus is down, so " + unitPath + " was put back",
		},
		{
			name:      "when the file is there and cannot be put back, it is both errors",
			onDisk:    true,
			markErr:   errors.New("store down"),
			wantError: "systemctl daemon-reload: bus is down\nstore down",
		},
		{
			name:      "when the file cannot be read, it is not put back",
			wantError: "systemctl daemon-reload: bus is down",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.onDisk {
				s.Require().NoError(s.fs.WriteFile(unitPath, []byte(unitText), 0o644))
			} else {
				// A directory at the path is there, and cannot be read as
				// a file.
				s.Require().NoError(s.fs.Mkdir(unitPath, 0o755))
			}
			s.files.EXPECT().Read(gomock.Any(), unitPath).Return(managedfile.Record{
				Path: unitPath, Metadata: map[string]string{"object": "app.service"},
				ObjectSHA256: "abc",
			}, nil)
			s.files.EXPECT().Remove(gomock.Any(), unitPath).Return(true, nil)
			s.exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", []string{"daemon-reload"}).
				Return("", errors.New("bus is down"))
			if tc.onDisk {
				s.files.EXPECT().Write(gomock.Any(), marked()).Return(true, tc.markErr)
			}

			changed, err := s.provider().Remove(context.Background(), "app")

			s.False(changed)
			s.EqualError(err, tc.wantError)
		})
	}
}

// TestRetryAfterAFailedRecord: managedfile writes the record of a new unit
// file before the file, so a deploy whose last record failed leaves a
// record that the retry accepts as osapi's own. The retry records the unit
// file and reloads systemd, and does not refuse the file.
func (s *LinuxPublicTestSuite) TestRetryAfterAFailedRecord() {
	tests := []struct {
		name         string
		validateFunc func(first error, changed bool, retry error)
	}{
		{
			name: "when the record after the unit file fails, a retry deploys it",
			validateFunc: func(first error, changed bool, retry error) {
				s.ErrorContains(first, "update state: store down")
				s.Require().NoError(retry)
				s.True(changed)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			local := localstate.New(s.fs, "/var/lib/osapi/state")
			state := providermocks.NewMockFileState(gomock.NewController(s.T()))
			failed := false
			state.EXPECT().KVGet(gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(local.KVGet).AnyTimes()
			state.EXPECT().KVPut(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, b, k string, v []byte) (uint64, error) {
					// The record after the file fails one time.
					if !failed && !strings.Contains(string(v), managedfile.Unapplied) {
						failed = true

						return 0, errors.New("store down")
					}

					return local.KVPut(ctx, b, k, v)
				}).AnyTimes()
			files, err := behavior.Build(managedfile.Behavior, behavior.Host{
				Platform: "debian", FS: s.fs, FileState: state,
				FileStateBucket: "file-state", Hostname: func() string { return "web-01" },
			})
			s.Require().NoError(err)
			p, err := internalbehavior.Lookup(service.Behavior.Name()).
				Provider(internalbehavior.PlatformLinux, behavior.Host{
					FS:   s.fs,
					Exec: s.exec,
					Required: map[string]any{
						managedfile.Behavior.Name(): files,
						object.Behavior.Name():      s.objects,
					},
				})
			s.Require().NoError(err)
			s.exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", []string{"daemon-reload"})
			unit := service.Unit{Name: "app", Content: unitText}

			_, first := p.(service.Provider).Deploy(context.Background(), unit, true)
			changed, retry := p.(service.Provider).Deploy(context.Background(), unit, true)

			tc.validateFunc(first, changed, retry)
		})
	}
}

// TestServices: a unit is managed by the behavior that deployed it. A
// unit of schedule reads as managed false from service, and a unit of
// service reads as managed false through the provider that For gives
// schedule. Each read gives the behavior of the unit.
func (s *LinuxPublicTestSuite) TestServices() {
	tests := []struct {
		name         string
		owner        string
		metadata     map[string]string
		wantBehavior string
		wantManaged  bool
	}{
		{
			name:         "when service reads its own unit, it is managed",
			metadata:     map[string]string{"object": "app.service"},
			wantBehavior: "service",
			wantManaged:  true,
		},
		{
			name:         "when service reads a unit of schedule, it is not managed",
			metadata:     map[string]string{service.MetaBehavior: "schedule"},
			wantBehavior: "schedule",
		},
		{
			name:         "when schedule reads its own unit, it is managed",
			owner:        "schedule",
			metadata:     map[string]string{service.MetaBehavior: "schedule"},
			wantBehavior: "schedule",
			wantManaged:  true,
		},
		{
			name:         "when schedule reads a unit of service, it is not managed",
			owner:        "schedule",
			metadata:     map[string]string{"object": "app.service"},
			wantBehavior: "service",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			// systemd booted the host, so gohai reads the units from
			// systemctl, one time for the list and one time for the unit.
			s.Require().NoError(s.fs.MkdirAll("/run/systemd/system", 0o755))
			s.exec.EXPECT().RunReadCmd(
				gomock.Any(), "systemctl", gomock.Cond(func(a []string) bool {
					return len(a) > 0 && a[0] == "list-units"
				}),
			).Return([]byte("osapi-app.service loaded active running App\n"), nil).Times(2)
			s.exec.EXPECT().RunReadCmd(
				gomock.Any(), "systemctl", gomock.Cond(func(a []string) bool {
					return len(a) > 0 && a[0] == "list-unit-files"
				}),
			).Return([]byte{}, nil).Times(2)
			s.files.EXPECT().Read(gomock.Any(), unitPath).
				Return(managedfile.Record{Path: unitPath, Metadata: tc.metadata}, nil).
				Times(2)
			p := s.provider()
			if tc.owner != "" {
				p = service.For(p, tc.owner, nil)
			}

			list, err := p.Services(context.Background())
			s.Require().NoError(err)
			one, err := p.Service(context.Background(), "app")
			s.Require().NoError(err)

			s.Require().Len(list, 1)
			for _, e := range []service.Entry{list[0], one} {
				s.Equal("app", e.Name)
				s.Equal(tc.wantBehavior, e.Behavior)
				s.Equal(tc.wantManaged, e.Managed)
			}
		})
	}
}

// TestAct: a start or a restart of a service watches it for the settle
// time. A service that dies at once, or that systemd restarts after its
// process ended, fails the action with its state and the newest lines of
// its journal. A service that stays up, or that fails only after the settle
// time, passes. A job that is cancelled during the watch stops with its
// error and reads no journal. A timer is not watched. reads are what
// systemctl list-units prints for the unit, one read each: before the
// action, each read of the watch, then the read of its result.
func (s *LinuxPublicTestSuite) TestAct() {
	const (
		dead    = "osapi-app.service loaded inactive dead App\n"
		running = "osapi-app.service loaded active running App\n"
		failed  = "osapi-app.service loaded failed failed App\n"
		restart = "osapi-app.service loaded activating auto-restart App\n"
		journal = "app: starting\napp: cannot open /etc/app.conf\n"
	)
	tests := []struct {
		name       string
		action     string
		service    string
		unit       string
		settle     string
		reads      []string
		journalErr error
		cancelled  bool
		// systemd is what systemctl --version prints for gohai on a host
		// with cgroups, systemdErr its error, and journalArgs the arguments
		// of the read of the journal on it.
		systemd      string
		systemdErr   error
		journalArgs  []string
		validateFunc func(changed bool, err error, journalRead bool)
	}{
		{
			name:   "when the service stays up for the settle time, the start changes the host",
			action: "start",
			// 300 ms is two reads: at 250 ms and at 300 ms.
			settle: "300ms",
			reads:  []string{dead, running, running, running},
			validateFunc: func(changed bool, err error, journalRead bool) {
				s.NoError(err)
				s.True(changed)
				s.False(journalRead)
			},
		},
		{
			name:   "when the service dies at once, the start fails with its state and its journal",
			action: "start",
			settle: "300ms",
			reads:  []string{dead, failed},
			validateFunc: func(changed bool, err error, journalRead bool) {
				s.EqualError(err, "osapi-app.service did not stay up: it is failed; "+
					"the newest lines of its journal:\napp: starting\napp: cannot open /etc/app.conf")
				s.False(changed)
				s.True(journalRead)
			},
		},
		{
			name: "when the service dies at once on systemd 245 or later, the journal is read " +
				"with the namespace of osapi",
			action:  "start",
			settle:  "300ms",
			reads:   []string{dead, failed},
			systemd: "systemd 255 (255.4-1ubuntu8)\n",
			journalArgs: []string{
				"--namespace=+osapi", "--unit=osapi-app.service", "--output=cat", "-n", "2",
			},
			validateFunc: func(_ bool, err error, journalRead bool) {
				s.ErrorContains(err, "app: cannot open /etc/app.conf")
				s.True(journalRead)
			},
		},
		{
			name:    "when the service dies at once on systemd 239, the journal is read with no namespace",
			action:  "start",
			settle:  "300ms",
			reads:   []string{dead, failed},
			systemd: "systemd 239 (239-82.el8)\n",
			validateFunc: func(_ bool, err error, journalRead bool) {
				s.ErrorContains(err, "app: cannot open /etc/app.conf")
				s.True(journalRead)
			},
		},
		{
			name: "when the service dies at once and the version of systemd does not read, the " +
				"error has its journal and the error of the version",
			action:     "start",
			settle:     "300ms",
			reads:      []string{dead, failed},
			systemdErr: errors.New("exit 1"),
			validateFunc: func(_ bool, err error, journalRead bool) {
				s.EqualError(err, "osapi-app.service did not stay up: it is failed; "+
					"the newest lines of its journal:\napp: starting\napp: cannot open /etc/app.conf\n"+
					"read the systemd version: systemctl --version: exit 1")
				s.True(journalRead)
			},
		},
		{
			name:       "when the version of systemd and the journal do not read, the error has the two",
			action:     "start",
			settle:     "300ms",
			reads:      []string{dead, failed},
			systemdErr: errors.New("exit 1"),
			journalErr: errors.New("exit status 1"),
			validateFunc: func(_ bool, err error, journalRead bool) {
				s.EqualError(err, "osapi-app.service did not stay up: it is failed, "+
					"and its journal: exit status 1\n"+
					"read the systemd version: systemctl --version: exit 1")
				s.True(journalRead)
			},
		},
		{
			name:   "when the service fails after the settle time, the start passes",
			action: "start",
			settle: "300ms",
			// The read after the watch is the first that shows it failed.
			reads: []string{dead, running, running, failed},
			validateFunc: func(changed bool, err error, journalRead bool) {
				s.NoError(err)
				s.False(changed)
				s.False(journalRead)
			},
		},
		{
			name:   "when systemd restarts the service in the settle time, the restart fails",
			action: "restart",
			settle: "300ms",
			reads:  []string{running, running, restart},
			validateFunc: func(changed bool, err error, journalRead bool) {
				s.ErrorContains(err, "osapi-app.service did not stay up: it is auto-restart; "+
					"the newest lines of its journal:\n")
				s.False(changed)
				s.True(journalRead)
			},
		},
		{
			name:       "when the journal cannot be read, the error says so",
			action:     "start",
			settle:     "300ms",
			reads:      []string{dead, failed},
			journalErr: errors.New("exit status 1"),
			validateFunc: func(_ bool, err error, journalRead bool) {
				s.EqualError(err, "osapi-app.service did not stay up: it is failed, "+
					"and its journal: exit status 1")
				s.True(journalRead)
			},
		},
		{
			name:      "when the job is cancelled during the watch, the start stops",
			action:    "start",
			settle:    "300ms",
			cancelled: true,
			// The read before the action: the watch stops before its first read.
			reads: []string{dead},
			validateFunc: func(changed bool, err error, journalRead bool) {
				s.ErrorIs(err, context.Canceled)
				s.False(changed)
				s.False(journalRead)
			},
		},
		{
			name:   "when the settle is 0s, the start does not watch the service",
			action: "start",
			settle: "0s",
			reads:  []string{dead, running},
			validateFunc: func(changed bool, err error, _ bool) {
				s.NoError(err)
				s.True(changed)
			},
		},
		{
			name:    "when a timer starts, it is not watched",
			action:  "start",
			service: "app.timer",
			unit:    "osapi-app.timer",
			settle:  "300ms",
			reads: []string{
				"osapi-app.timer loaded inactive dead App timer\n",
				"osapi-app.timer loaded active waiting App timer\n",
			},
			validateFunc: func(changed bool, err error, _ bool) {
				s.NoError(err)
				s.True(changed)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			name := cmp.Or(tc.service, "app")
			unit := cmp.Or(tc.unit, "osapi-app.service")
			path := "/etc/systemd/system/" + unit
			s.Require().NoError(s.fs.MkdirAll("/run/systemd/system", 0o755))
			s.files.EXPECT().Read(gomock.Any(), path).
				Return(managedfile.Record{Path: path}, nil)
			read := 0
			s.exec.EXPECT().RunReadCmd(
				gomock.Any(), "systemctl", gomock.Cond(func(a []string) bool {
					return len(a) > 0 && a[0] == "list-units"
				}),
			).DoAndReturn(func(context.Context, string, []string) ([]byte, error) {
				read++

				return []byte(tc.reads[read-1]), nil
			}).Times(len(tc.reads))
			s.exec.EXPECT().RunReadCmd(
				gomock.Any(), "systemctl", gomock.Cond(func(a []string) bool {
					return len(a) > 0 && a[0] == "list-unit-files"
				}),
			).Return([]byte{}, nil).Times(len(tc.reads))
			// gohai reads the result of a unit that failed.
			s.exec.EXPECT().RunReadCmd(
				gomock.Any(), "systemctl", gomock.Cond(func(a []string) bool {
					return len(a) > 0 && a[0] == "show"
				}),
			).Return([]byte{}, nil).AnyTimes()
			s.exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", []string{tc.action, unit}).
				Return("", nil)
			if tc.systemd != "" || tc.systemdErr != nil {
				s.Require().NoError(s.fs.MkdirAll("/sys/fs/cgroup", 0o755))
				s.Require().NoError(s.fs.WriteFile("/sys/fs/cgroup/cgroup.controllers",
					[]byte("cpu memory\n"), 0o644))
				s.exec.EXPECT().RunReadCmd(gomock.Any(), "systemctl", []string{"--version"}).
					Return([]byte(tc.systemd), tc.systemdErr)
			}
			journalArgs := tc.journalArgs
			if journalArgs == nil {
				journalArgs = []string{"--unit=" + unit, "--output=cat", "-n", "2"}
			}
			journalRead := false
			s.exec.EXPECT().RunCmd(gomock.Any(), "journalctl", journalArgs).
				DoAndReturn(func(context.Context, string, []string) (string, error) {
					journalRead = true

					return journal, tc.journalErr
				}).MaxTimes(1)
			p, err := internalbehavior.Lookup(service.Behavior.Name()).
				Provider(internalbehavior.PlatformLinux, behavior.Host{
					FS:       s.fs,
					Exec:     s.exec,
					Settings: service.Settings{Settle: tc.settle, JournalLines: 2},
					Required: map[string]any{
						managedfile.Behavior.Name(): s.files,
						object.Behavior.Name():      s.objects,
					},
				})
			s.Require().NoError(err)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancelled {
				cancel()
			}
			changed, err := p.(service.Provider).Act(ctx, tc.action, name)

			tc.validateFunc(changed, err, journalRead)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}

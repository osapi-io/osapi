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
	"strings"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	filemocks "github.com/osapi-io/osapi/internal/behaviors/managedfile/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/object"
	objectmocks "github.com/osapi-io/osapi/internal/behaviors/object/mocks"
	"github.com/osapi-io/osapi/internal/behaviors/schedule"
	"github.com/osapi-io/osapi/internal/provider/localstate"
	providermocks "github.com/osapi-io/osapi/internal/provider/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type LinuxPublicTestSuite struct {
	suite.Suite

	ctrl    *gomock.Controller
	files   *filemocks.MockProvider
	objects *objectmocks.MockProvider
}

func (s *LinuxPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.files = filemocks.NewMockProvider(s.ctrl)
	// Whether a file is at a path changes no answer that schedule reads: it
	// reads only whether osapi deployed it.
	s.files.EXPECT().Exists(gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
	s.objects = objectmocks.NewMockProvider(s.ctrl)
}

// provider is the Linux provider on fs, with facts.
func (s *LinuxPublicTestSuite) provider(
	fs *memfs.MemFS,
	facts func() map[string]any,
) schedule.Provider {
	p, err := schedule.NewLinux(host.Host{
		FS:       fs,
		Hostname: "web-01",
		Facts:    facts,
		Required: map[string]any{
			managedfile.Behavior.Name: s.files,
			object.Behavior.Name:      s.objects,
		},
	})
	s.Require().NoError(err)

	return p
}

// TestNewLinux: each entry is an object that managedfile records, so an
// agent with no object store or no file state has no schedule, and no
// method calls a nil provider.
func (s *LinuxPublicTestSuite) TestNewLinux() {
	tests := []struct {
		name         string
		required     map[string]any
		validateFunc func(schedule.Provider, error)
	}{
		{
			name: "when both building blocks have a provider, it builds",
			required: map[string]any{
				managedfile.Behavior.Name: s.files,
				object.Behavior.Name:      s.objects,
			},
			validateFunc: func(p schedule.Provider, err error) {
				s.Require().NoError(err)
				s.NotNil(p)
			},
		},
		{
			name:     "when there is no object store, it is unsupported",
			required: map[string]any{managedfile.Behavior.Name: s.files},
			validateFunc: func(p schedule.Provider, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Nil(p)
			},
		},
		{
			name:     "when managedfile has no provider, it is unsupported",
			required: map[string]any{object.Behavior.Name: s.objects},
			validateFunc: func(p schedule.Provider, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Nil(p)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			p, err := schedule.NewLinux(host.Host{FS: memfs.New(), Required: tc.required})
			tc.validateFunc(p, err)
		})
	}
}

func (s *LinuxPublicTestSuite) TestList() {
	tests := []struct {
		name  string
		setup func(fs *memfs.MemFS)
	}{
		{
			name: "when /etc/cron.d holds a directory, it is not an entry",
			setup: func(fs *memfs.MemFS) {
				s.Require().NoError(fs.MkdirAll("/etc/cron.d/sub", 0o755))
			},
		},
		{
			name: "when osapi dropped the record of a file, it is not osapi's",
			setup: func(fs *memfs.MemFS) {
				s.Require().NoError(fs.MkdirAll("/etc/cron.d", 0o755))
				s.Require().NoError(fs.WriteFile("/etc/cron.d/old", []byte("x"), 0o644))
				s.files.EXPECT().Read(gomock.Any(), "/etc/cron.d/old").
					Return(managedfile.Record{Path: "/etc/cron.d/old", Undeployed: true}, nil)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			tc.setup(fs)
			got, err := s.provider(fs, nil).List(context.Background())
			s.Require().NoError(err)
			s.Empty(got)
		})
	}
}

// TestCreateRendersTheFacts: a template reads the agent's facts, as the
// file deployer's did. The record keeps the object and its checksum, for the
// stale check.
func (s *LinuxPublicTestSuite) TestCreateRendersTheFacts() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a template reads the facts of the host",
			validateFunc: func() {
				s.files.EXPECT().Read(gomock.Any(), gomock.Any()).
					Return(managedfile.Record{}, managedfile.ErrNotManaged).AnyTimes()
				s.objects.EXPECT().Object(gomock.Any(), "arch.tmpl").
					Return(object.Object{Name: "arch.tmpl", Content: "/bin/echo {{ .Facts.architecture }}\n", ContentType: "template", SHA256: "object"}, nil)
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, f managedfile.File) (bool, error) {
						s.Equal("/etc/cron.d/arch", f.Path)
						s.Equal("0 2 * * * root /bin/echo arm64\n", string(f.Content))
						s.Equal("arch.tmpl", f.Object)
						s.Equal(types.ContentTemplate, f.ContentType)
						s.Equal("object", f.ObjectSHA256)

						return true, nil
					})

				changed, err := s.provider(memfs.New(), func() map[string]any {
					return map[string]any{"architecture": "arm64"}
				}).Create(context.Background(), schedule.CreateInput{Name: "arch", Object: "arch.tmpl", Schedule: "0 2 * * *"})
				s.Require().NoError(err)
				s.True(changed)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestCronLine: the line takes the schedule and the user from the input or
// from the record, so it refuses each value that the input's rules refuse.
func (s *LinuxPublicTestSuite) TestCronLine() {
	tests := []struct {
		name         string
		schedule     string
		user         string
		command      string
		validateFunc func(line string, err error)
	}{
		{
			name:     "a cron expression, a user and a command",
			schedule: "0 2 * * *",
			user:     "nobody",
			command:  "/usr/local/bin/backup\n",
			validateFunc: func(line string, err error) {
				s.Require().NoError(err)
				s.Equal("0 2 * * * nobody /usr/local/bin/backup\n", line)
			},
		},
		{
			name:     "a cron expression with a new line in it",
			schedule: "0 2 * * *\n* * * * * root /bin/sh",
			user:     "root",
			command:  "/usr/local/bin/backup",
			validateFunc: func(_ string, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "cron expression")
			},
		},
		{
			name:     "a cron expression of four fields",
			schedule: "0 2 * *",
			user:     "root",
			command:  "/usr/local/bin/backup",
			validateFunc: func(_ string, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
			},
		},
		{
			name:     "a user with a space in it",
			schedule: "0 2 * * *",
			user:     "root /bin/sh",
			command:  "/usr/local/bin/backup",
			validateFunc: func(_ string, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "user")
			},
		},
		{
			name:     "a command of two lines",
			schedule: "0 2 * * *",
			user:     "root",
			command:  "/bin/a\n/bin/b\n",
			validateFunc: func(_ string, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
				s.ErrorContains(err, "one command line")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(schedule.ExportCronLine(
				context.Background(),
				tc.schedule,
				tc.user,
				tc.command,
			))
		})
	}
}

// TestRetryAfterAFailedRecord: managedfile writes the record of a new entry
// before its file, so a create whose last record failed leaves a record that
// the retry accepts as osapi's own. The retry records the entry, and does
// not refuse the file.
func (s *LinuxPublicTestSuite) TestRetryAfterAFailedRecord() {
	tests := []struct {
		name         string
		validateFunc func(first error, changed bool, retry error)
	}{
		{
			name: "when the record after the cron file fails, a retry creates it",
			validateFunc: func(first error, changed bool, retry error) {
				s.ErrorContains(first, "update state: store down")
				s.Require().NoError(retry)
				s.True(changed)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			local := localstate.New(fs, "/var/lib/osapi/state")
			state := providermocks.NewMockFileState(s.ctrl)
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
			files, err := host.Build(managedfile.Behavior, host.Host{
				Platform: "debian", FS: fs, FileState: state,
				FileStateBucket: "file-state", Hostname: "web-01",
			})
			s.Require().NoError(err)
			s.objects.EXPECT().Object(gomock.Any(), "backup.cron").
				Return(object.Object{Name: "backup.cron", Content: "0 2 * * * root /usr/local/bin/backup\n"}, nil).
				Times(2)
			p, err := schedule.NewLinux(host.Host{
				FS:       fs,
				Hostname: "web-01",
				Required: map[string]any{
					managedfile.Behavior.Name: files,
					object.Behavior.Name:      s.objects,
				},
			})
			s.Require().NoError(err)
			in := schedule.CreateInput{Name: "backup", Object: "backup.cron", Schedule: "0 2 * * *"}

			_, first := p.Create(context.Background(), in)
			changed, retry := p.Create(context.Background(), in)

			tc.validateFunc(first, changed, retry)
		})
	}
}

func TestLinuxPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LinuxPublicTestSuite))
}

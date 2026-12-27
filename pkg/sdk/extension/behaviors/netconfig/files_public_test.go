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

package netconfig_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/rescue"
	rescuemocks "github.com/osapi-io/osapi/internal/rescue/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	managedfilemocks "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// FilesPublicTestSuite covers what no example can: netplan generate
// refusing a file, which a fake host's commands do not do.
type FilesPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	fs    avfs.VFS
	exec  *hostmocks.MockExec
	run   *rescuemocks.MockRunner
	files *managedfilemocks.MockProvider
	told  int
	// steps records the calls of the provider to other behaviors, as the
	// chain of a job records them.
	steps *internalbehavior.Step
	// store is the store of the job of the test, and unit the rescue unit that
	// runs on it.
	store    *rescue.Store
	unit     sync.WaitGroup
	unitCtx  context.Context
	stopUnit context.CancelFunc
}

func (s *FilesPublicTestSuite) TestNewFiles() {
	tests := []struct {
		name string
		// files gives managedfile a provider.
		files        bool
		validateFunc func(*netconfig.ExportFiles, error)
	}{
		{
			name:  "when managedfile has a provider, it builds",
			files: true,
			validateFunc: func(p *netconfig.ExportFiles, err error) {
				s.Require().NoError(err)
				s.NotNil(p)
			},
		},
		{
			name: "when managedfile has no provider, it is unsupported",
			validateFunc: func(p *netconfig.ExportFiles, err error) {
				s.ErrorIs(err, behavior.ErrUnsupported)
				s.Nil(p)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			required := map[string]any{}
			if tc.files {
				required[managedfile.Behavior.Name()] = s.files
			}
			p, err := netconfig.ExportNewFiles(behavior.Host{
				Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
				FS:       s.fs,
				Required: required,
			})
			tc.validateFunc(p, err)
		})
	}
}

func (s *FilesPublicTestSuite) TestRefusedFileIsRolledBack() {
	const path = netconfig.NetplanDir + "/osapi-eth1.yaml"
	tests := []struct {
		name      string
		previous  string
		expect    func(files *managedfilemocks.MockProvider)
		wantError string
	}{
		{
			name:     "when the file had content, it gets the content back",
			previous: "network:\n  version: 2\n",
			expect: func(files *managedfilemocks.MockProvider) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				files.EXPECT().Write(gomock.Any(), gomock.Cond(func(f managedfile.File) bool {
					return string(f.Content) == "network:\n  version: 2\n"
				})).Return(true, nil)
			},
			wantError: "so its content was put back",
		},
		{
			name: "when the file is new, it is removed",
			expect: func(files *managedfilemocks.MockProvider) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				files.EXPECT().Remove(gomock.Any(), path).Return(true, nil)
			},
			wantError: "so it was removed",
		},
		{
			name:     "when the content cannot be put back, it says so",
			previous: "network:\n  version: 2\n",
			expect: func(files *managedfilemocks.MockProvider) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				files.EXPECT().Write(gomock.Any(), gomock.Any()).
					Return(false, errors.New("disk full"))
			},
			wantError: "and its content was not put back",
		},
		{
			name: "when the new file cannot be removed, it says so",
			expect: func(files *managedfilemocks.MockProvider) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				files.EXPECT().Remove(gomock.Any(), path).Return(false, errors.New("busy"))
			},
			wantError: "and it was not removed",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll(netconfig.NetplanDir, 0o755))
			if tc.previous != "" {
				s.Require().NoError(fs.WriteFile(path, []byte(tc.previous), 0o600))
			}
			files := managedfilemocks.NewMockProvider(ctrl)
			tc.expect(files)
			exec := hostmocks.NewMockExec(ctrl)
			exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"generate"}).
				Return("", errors.New("bad yaml"))
			p, err := netconfig.ExportNewFiles(behavior.Host{
				Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
				FS:       fs,
				Exec:     exec,
				Required: map[string]any{managedfile.Behavior.Name(): files},
			})
			s.Require().NoError(err)

			_, err = p.Apply(context.Background(), netconfig.ExportFile{Path: path, Content: "bad"})

			s.ErrorContains(err, tc.wantError)
			s.ErrorContains(err, "bad yaml")
		})
	}
}

// TestOneChangeAtATime: changes from jobs that run at once, such as a dns
// write and a route write, reach netplan generate and apply one at a time.
// netplan reads each file in the directory, so two at once would apply one
// file half written, or roll back the other's.
func (s *FilesPublicTestSuite) TestOneChangeAtATime() {
	ctrl := gomock.NewController(s.T())
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll(netconfig.NetplanDir, 0o755))
	files := managedfilemocks.NewMockProvider(ctrl)
	files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
	var active, peak atomic.Int32
	exec := hostmocks.NewMockExec(ctrl)
	exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
		DoAndReturn(func(context.Context, string, []string) (string, error) {
			n := active.Add(1)
			if n > peak.Load() {
				peak.Store(n)
			}
			time.Sleep(20 * time.Millisecond)
			active.Add(-1)

			return "", nil
		}).AnyTimes()
	p, err := netconfig.ExportNewFiles(behavior.Host{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		FS:       fs,
		Exec:     exec,
		Required: map[string]any{managedfile.Behavior.Name(): files},
	})
	s.Require().NoError(err)

	var wg sync.WaitGroup
	for _, name := range []string{"osapi-dns-eth0.yaml", "osapi-eth0-routes.yaml", "osapi-eth1.yaml"} {
		wg.Go(func() {
			_, err := p.Apply(
				context.Background(),
				netconfig.ExportFile{
					Path:    netconfig.NetplanDir + "/" + name,
					Content: "network: {}\n",
				},
			)
			s.NoError(err)
		})
	}
	wg.Wait()

	s.Equal(int32(1), peak.Load())
}

// TestFailedStepIsInTheTree is a chain that fails after a step changed the
// host, as a job records it: the step tree marks the call that failed, and
// the write under it that changed the host. Nothing undoes a write that
// netplan generate accepted, so a failed netplan apply leaves the new file,
// and a second write marks its record so a retry applies it.
func (s *FilesPublicTestSuite) TestFailedStepIsInTheTree() {
	const path = netconfig.NetplanDir + "/osapi-dns-eth1.yaml"
	tests := []struct {
		name      string
		previous  string
		expect    func(files *managedfilemocks.MockProvider, exec *hostmocks.MockExec)
		wantError string
		wantSteps string
	}{
		{
			name: "when netplan apply fails, the file stays written",
			expect: func(files *managedfilemocks.MockProvider, exec *hostmocks.MockExec) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil).Times(2)
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"generate"}).
					Return("", nil)
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("", errors.New("link down"))
			},
			wantError: "netplan apply: link down",
			wantSteps: "netconfig update (failed) → (managedfile update (changed), managedfile update (changed))",
		},
		{
			name:     "when netplan generate refuses the file, the put back is a step",
			previous: "network:\n  version: 2\n",
			expect: func(files *managedfilemocks.MockProvider, exec *hostmocks.MockExec) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil).Times(2)
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"generate"}).
					Return("", errors.New("bad yaml"))
			},
			wantError: "so its content was put back",
			wantSteps: "netconfig update (failed) → (managedfile update (changed), managedfile update (changed))",
		},
		{
			name:     "when netplan generate refuses the file, the error has what it said",
			previous: "network:\n  version: 2\n",
			expect: func(files *managedfilemocks.MockProvider, exec *hostmocks.MockExec) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil).Times(2)
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"generate"}).
					Return("Error in network definition: unknown key 'dummy-devices'\n",
						errors.New("exit status 1"))
			},
			wantError: "exit status 1: Error in network definition: unknown key 'dummy-devices'",
			wantSteps: "netconfig update (failed) → (managedfile update (changed), managedfile update (changed))",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll(netconfig.NetplanDir, 0o755))
			if tc.previous != "" {
				s.Require().NoError(fs.WriteFile(path, []byte(tc.previous), 0o600))
			}
			files := managedfilemocks.NewMockProvider(ctrl)
			exec := hostmocks.NewMockExec(ctrl)
			exec.EXPECT().RunCmd(gomock.Any(), "netplan", []string{"status", "--format", "json"}).
				Return(`{"eth1":{"type":"ethernet","id":"eth1"}}`, nil)
			tc.expect(files, exec)
			p, err := netconfig.ExportNewDebian(behavior.Host{
				Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
				FS:       fs,
				Exec:     exec,
				Required: map[string]any{managedfile.Behavior.Name(): files},
			})
			s.Require().NoError(err)
			root := &internalbehavior.Step{}

			_, err = behavior.Call(
				internalbehavior.Record(context.Background(), root),
				netconfig.Behavior,
				netconfig.Update,
				p,
				netconfig.UpdateInput{
					Name: "eth1",
					DNS:  &netconfig.DNS{Servers: []string{"192.0.2.53"}},
				},
			)

			s.ErrorContains(err, tc.wantError)
			s.Equal(tc.wantSteps, types.FormatSteps(root.Wire()))
		})
	}
}

// marked matches a write of content whose record carries the mark of a step
// that did not finish, with metadata beside it.
func marked(
	content string,
	metadata map[string]string,
) gomock.Matcher {
	return gomock.Cond(func(f managedfile.File) bool {
		want := map[string]string{managedfile.Unapplied: "true"}
		for k, v := range metadata {
			want[k] = v
		}

		return string(f.Content) == content && f.Mode == 0o600 && maps.Equal(f.Metadata, want)
	})
}

// TestRetryAfterAFailedApply: a file that netplan accepts and does not apply
// is applied by a retry with the same input. The record of the file is
// marked, so the retry's write changes; managedfile's own test shows that a
// marked record makes a write of the same content change. A call after an
// apply that worked changes nothing.
func (s *FilesPublicTestSuite) TestRetryAfterAFailedApply() {
	const (
		path    = netconfig.NetplanDir + "/osapi-eth1.yaml"
		content = "network:\n  version: 2\n"
	)
	meta := map[string]string{"interface": "eth1"}
	failed := errors.New("link is busy")
	tests := []struct {
		name        string
		expect      func(files *managedfilemocks.MockProvider, exec *hostmocks.MockExec)
		wantChanged bool
		wantError   string
	}{
		{
			name: "when netplan apply fails, the record is marked",
			expect: func(files *managedfilemocks.MockProvider, exec *hostmocks.MockExec) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"generate"})
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("", failed)
				files.EXPECT().Write(gomock.Any(), marked(content, meta)).Return(true, nil)
			},
			wantError: "netplan apply: link is busy",
		},
		{
			name: "when the record cannot be marked, it says so",
			expect: func(files *managedfilemocks.MockProvider, exec *hostmocks.MockExec) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"generate"})
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("", failed)
				files.EXPECT().Write(gomock.Any(), marked(content, meta)).
					Return(false, errors.New("disk full"))
			},
			wantError: "netplan apply: link is busy, and its record was not marked, so a retry " +
				"with the same input does not apply it again: disk full",
		},
		{
			name: "when the retry's write changes the marked record, it applies",
			expect: func(files *managedfilemocks.MockProvider, exec *hostmocks.MockExec) {
				files.EXPECT().Write(gomock.Any(), gomock.Cond(func(f managedfile.File) bool {
					return maps.Equal(f.Metadata, meta)
				})).Return(true, nil)
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"generate"})
				exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"})
			},
			wantChanged: true,
		},
		{
			name: "when the file was applied, it changes nothing",
			expect: func(files *managedfilemocks.MockProvider, _ *hostmocks.MockExec) {
				files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(false, nil)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			files := managedfilemocks.NewMockProvider(ctrl)
			exec := hostmocks.NewMockExec(ctrl)
			tc.expect(files, exec)
			p, err := netconfig.ExportNewFiles(behavior.Host{
				Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
				FS:       memfs.New(),
				Exec:     exec,
				Required: map[string]any{managedfile.Behavior.Name(): files},
			})
			s.Require().NoError(err)

			changed, err := p.Apply(context.Background(), netconfig.ExportFile{
				Path: path, Content: content, Metadata: meta,
			})

			s.Equal(tc.wantChanged, changed)
			if tc.wantError != "" {
				s.EqualError(err, tc.wantError)

				return
			}
			s.NoError(err)
		})
	}
}

// TestRetryAfterAFailedRemove: when netplan apply fails after a remove, the
// file is put back with its record marked, so a retry removes it and applies
// again. Without the file or its record, nothing can be put back.
func (s *FilesPublicTestSuite) TestRetryAfterAFailedRemove() {
	const (
		path    = netconfig.NetplanDir + "/osapi-eth1.yaml"
		content = "network:\n  version: 2\n"
	)
	meta := map[string]string{"interface": "eth1"}
	tests := []struct {
		name      string
		onDisk    bool
		recErr    error
		putBack   bool
		putErr    error
		wantError string
	}{
		{
			name:      "when the file and its record are there, the file is put back",
			onDisk:    true,
			putBack:   true,
			wantError: "netplan apply: link is busy, so " + path + " was put back",
		},
		{
			name:      "when the file cannot be put back, it says so",
			onDisk:    true,
			putBack:   true,
			putErr:    errors.New("disk full"),
			wantError: "netplan apply: link is busy, and " + path + " was not put back: disk full",
		},
		{
			name:      "when the file cannot be read, it is not put back",
			wantError: "netplan apply: link is busy",
		},
		{
			name:      "when the record cannot be read, the file is not put back",
			onDisk:    true,
			recErr:    managedfile.ErrUnreadable,
			wantError: "netplan apply: link is busy",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll(netconfig.NetplanDir, 0o755))
			if tc.onDisk {
				s.Require().NoError(fs.WriteFile(path, []byte(content), 0o600))
			}
			files := managedfilemocks.NewMockProvider(ctrl)
			files.EXPECT().Read(gomock.Any(), path).
				Return(managedfile.Record{Path: path, Metadata: meta}, tc.recErr)
			files.EXPECT().Remove(gomock.Any(), path).Return(true, nil)
			exec := hostmocks.NewMockExec(ctrl)
			exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
				Return("", errors.New("link is busy"))
			if tc.putBack {
				files.EXPECT().Write(gomock.Any(), marked(content, meta)).
					Return(tc.putErr == nil, tc.putErr)
			}
			p, err := netconfig.ExportNewFiles(behavior.Host{
				Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
				FS:       fs,
				Exec:     exec,
				Required: map[string]any{managedfile.Behavior.Name(): files},
			})
			s.Require().NoError(err)

			changed, err := p.Remove(context.Background(), path)

			s.False(changed)
			s.EqualError(err, tc.wantError)
		})
	}
}

func TestFilesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(FilesPublicTestSuite))
}

func (s *FilesPublicTestSuite) TestSection() {
	for t, want := range map[string]string{
		"wifi":         "wifis",
		"bridge":       "bridges",
		"bond":         "bonds",
		"tunnel":       "tunnels",
		"vxlan":        "tunnels",
		"dummy-device": "dummy-devices",
		"ethernet":     "ethernets",
		"":             "ethernets",
	} {
		s.Equal(want, netconfig.ExportSection(t))
	}
}

// The tests below cover a change in a job, which is pending: it is validated
// on a copy, has a snapshot and a rescue unit, and rolls back at once when
// netplan apply fails.

const pendingJob = "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"

func (s *FilesPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll(netconfig.NetplanDir+"/old", 0o755))
	s.Require().
		NoError(s.fs.WriteFile(netconfig.NetplanDir+"/50-cloud-init.yaml", []byte("cloud"), 0o600))
	s.Require().NoError(s.fs.WriteFile(netconfig.NetplanDir+"/notes.txt", []byte("x"), 0o600))
	s.exec = hostmocks.NewMockExec(s.ctrl)
	s.run = rescuemocks.NewMockRunner(s.ctrl)
	s.files = managedfilemocks.NewMockProvider(s.ctrl)
	s.told = 0
	s.steps = &internalbehavior.Step{}
	s.unitCtx, s.stopUnit = context.WithCancel(context.Background())
}

func (s *FilesPublicTestSuite) TearDownSubTest() {
	s.stopUnit()
	s.unit.Wait()
	s.ctrl.Finish()
}

func (s *FilesPublicTestSuite) provider() *netconfig.ExportFiles {
	p, err := netconfig.ExportNewFiles(behavior.Host{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		FS:       s.fs,
		Exec:     s.exec,
		Required: map[string]any{managedfile.Behavior.Name(): s.files},
	})
	s.Require().NoError(err)

	return p
}

func (s *FilesPublicTestSuite) job() *rescue.Job {
	s.store = rescue.NewAt(s.fs, s.run, rescue.Dir,
		func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }).
		OnPlatform("debian")

	return &rescue.Job{
		ID: pendingJob, Hostname: "web-1", Delay: 90 * time.Second,
		Store:   s.store,
		OnBegin: func() { s.told++ },
	}
}

// generate expects the check of the new config: the agent starts the check
// unit, which runs as root and builds a tree of its own, and err is what the
// command of the check answers.
func (s *FilesPublicTestSuite) generate(
	err error,
) {
	tree := rescue.CheckDir + "/" + pendingJob
	s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl",
		[]string{"start", "osapi-netplan-check@" + pendingJob + ".service"}).
		DoAndReturn(func(ctx context.Context, _ string, _ []string) (string, error) {
			if err := s.store.RunCheck(ctx, pendingJob); err != nil {
				// systemctl start answers with the exit status of the unit.
				return "", errors.New("exit status 1")
			}

			return "", nil
		})
	s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan",
		[]string{"generate", "--root-dir", tree}).
		DoAndReturn(func(context.Context, string, []string) (string, error) {
			copied, readErr := s.fs.ReadFile(tree + netconfig.NetplanDir + "/50-cloud-init.yaml")
			s.Require().NoError(readErr)
			s.Equal("cloud", string(copied))
			info, statErr := s.fs.Stat(tree + netconfig.NetplanDir + "/50-cloud-init.yaml")
			s.Require().NoError(statErr)
			s.Equal("-rw-------", info.Mode().Perm().String())

			return tree + netconfig.NetplanDir + "/osapi-dns.yaml:1:1: refused key", err
		})
}

// arm expects the start of the rescue unit. A unit that starts runs, as the
// unit of the host does: it waits, and rolls the change back when the change
// asks.
func (s *FilesPublicTestSuite) arm(
	err error,
) {
	s.run.EXPECT().
		RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Cond(func(args []string) bool {
			return len(args) == 2 && args[0] == "start" &&
				strings.HasPrefix(args[1], "osapi-rescue@")
		})).
		DoAndReturn(func(context.Context, string, []string) (string, error) {
			if err == nil {
				store := s.store
				s.unit.Add(1)
				go func() {
					defer s.unit.Done()
					//nolint:errcheck // the unit runs until the test ends its ctx, and the rows read what it did
					_, _ = store.RescueWhenDue(s.unitCtx, pendingJob, func() {})
				}()
			}

			return "", err
		})
}

// rescued expects the roll back of the unit: it applies the tried config.
func (s *FilesPublicTestSuite) rescued(
	err error,
) {
	s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Cond(func(args []string) bool {
		return len(args) == 3 && args[0] == "apply" && args[1] == "--state"
	})).Return("", err)
}

// TestPendingConflict: while a path has a pending change of another job, a
// repeat of that change touches nothing and follows it, and a different
// change is refused with the job and the time of its rescue. The mocks of the
// records and of netplan expect no call, so a call fails the test.
func (s *FilesPublicTestSuite) TestPendingConflict() {
	const (
		path  = netconfig.NetplanDir + "/osapi-dns.yaml"
		other = "b9a5c3e2-7b1d-4c8e-a0f6-2d4b8e1c7a35"
	)
	tests := []struct {
		name   string
		onDisk string
		// listFails is whether the store of the pending changes cannot be read.
		listFails bool
		call      func(*netconfig.ExportFiles, context.Context) (bool, error)
		want      string
		// follows is the job that the repeat waits for.
		follows string
	}{
		{
			name:      "when the pending changes cannot be read, a write changes nothing",
			listFails: true,
			call: func(p *netconfig.ExportFiles, ctx context.Context) (bool, error) {
				return p.Apply(ctx, netconfig.ExportFile{Path: path, Content: "new"})
			},
			want: "read the pending changes",
		},
		{
			name:      "when the pending changes cannot be read, a removal changes nothing",
			listFails: true,
			call: func(p *netconfig.ExportFiles, ctx context.Context) (bool, error) {
				return p.Remove(ctx, path)
			},
			want: "read the pending changes",
		},
		{
			name:    "when the same content is written again, the job follows the change",
			follows: other,
			onDisk:  "pending",
			call: func(p *netconfig.ExportFiles, ctx context.Context) (bool, error) {
				return p.Apply(ctx, netconfig.ExportFile{Path: path, Content: "pending"})
			},
		},
		{
			name:   "when other content is written, it is refused with the job and the rescue time",
			onDisk: "pending",
			call: func(p *netconfig.ExportFiles, ctx context.Context) (bool, error) {
				return p.Apply(ctx, netconfig.ExportFile{Path: path, Content: "other"})
			},
			want: path + " has a pending change from job " + other +
				", which the rescue rolls back at 2026-01-01T00:01:30Z",
		},
		{
			name:    "when the file that a pending change removed is removed again, the job follows it",
			follows: other,
			call: func(p *netconfig.ExportFiles, ctx context.Context) (bool, error) {
				return p.Remove(ctx, path)
			},
		},
		{
			name:   "when a file that a pending change wrote is removed, it is refused",
			onDisk: "pending",
			call: func(p *netconfig.ExportFiles, ctx context.Context) (bool, error) {
				return p.Remove(ctx, path)
			},
			want: "has a pending change from job " + other,
		},
		{
			name: "when a file that a pending change removed is written, it is refused",
			call: func(p *netconfig.ExportFiles, ctx context.Context) (bool, error) {
				return p.Apply(ctx, netconfig.ExportFile{Path: path, Content: "new"})
			},
			want: "has a pending change from job " + other,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			holder := s.job()
			holder.ID = other
			s.arm(nil)
			s.Require().NoError(holder.Begin(context.Background(), "netconfig", "update "+path,
				[]rescue.File{{Path: path, Existed: true}}))
			if tc.onDisk != "" {
				s.Require().NoError(s.fs.WriteFile(path, []byte(tc.onDisk), 0o600))
			}
			if tc.listFails {
				broken := failfs.New(memfs.New())
				//nolint:errcheck // SetFailFunc always returns nil
				_ = broken.SetFailFunc(
					func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
						if fn == avfs.FnReadDir {
							return errors.New("denied")
						}

						return nil
					},
				)
				s.fs = broken
			}

			j := s.job()
			changed, err := tc.call(s.provider(), rescue.WithJob(context.Background(), j))

			s.False(changed)
			s.Equal(tc.follows, j.Follows())
			if tc.follows != "" {
				s.False(j.Began())
			}
			if tc.want == "" {
				s.NoError(err)

				return
			}
			s.ErrorContains(err, tc.want)
			//nolint:errcheck // a file that is not there reads as empty, as a row with no file wants
			content, _ := s.fs.ReadFile(path)
			s.Equal(tc.onDisk, string(content))
		})
	}
}

func (s *FilesPublicTestSuite) TestApply() {
	const path = netconfig.NetplanDir + "/osapi-dns.yaml"
	tests := []struct {
		name         string
		previous     string
		setup        func()
		validateFunc func(*rescue.Job, bool, error)
	}{
		{
			name: "when the change applies, it is pending with a snapshot of the new file",
			setup: func() {
				s.generate(nil)
				s.arm(nil)
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("", nil)
			},
			validateFunc: func(j *rescue.Job, changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
				s.True(j.Began())
				s.Equal(1, s.told)
				c, err := j.Store.Get(pendingJob)
				s.Require().NoError(err)
				s.Equal([]rescue.File{{Path: path}}, c.Files)
				s.Equal("update "+path, c.Summary)
				_, statErr := s.fs.Stat(rescue.CheckDir + "/" + pendingJob)
				s.Error(statErr)
			},
		},
		{
			name:     "when the file had content, the snapshot keeps it with its mode",
			previous: "old",
			setup: func() {
				s.generate(nil)
				s.arm(nil)
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("", nil)
			},
			validateFunc: func(j *rescue.Job, _ bool, err error) {
				s.Require().NoError(err)
				c, err := j.Store.Get(pendingJob)
				s.Require().NoError(err)
				s.Equal([]rescue.File{{Path: path, Existed: true}}, c.Files)
			},
		},
		{
			name: "when netplan apply fails, the change rolls back at once",
			setup: func() {
				s.generate(nil)
				s.arm(nil)
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(true, nil)
				s.exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("bad route", errors.New("exit status 1"))
				s.rescued(nil)
			},
			validateFunc: func(j *rescue.Job, changed bool, err error) {
				s.ErrorContains(
					err,
					"netplan apply: exit status 1: bad route, so the change was rolled back",
				)
				s.False(changed)
				s.True(j.Aborted())
			},
		},
		{
			name: "when the roll back fails too, both are in the error",
			setup: func() {
				s.generate(nil)
				s.arm(nil)
				s.files.EXPECT().
					Write(gomock.Any(), gomock.Any()).
					Return(false, errors.New("disk full"))
				s.rescued(errors.New("exit status 1"))
			},
			validateFunc: func(_ *rescue.Job, _ bool, err error) {
				s.ErrorContains(err, "disk full, and the roll back failed")
			},
		},
		{
			name: "when netplan generate refuses the config, nothing changes",
			setup: func() {
				s.generate(errors.New("exit status 1"))
			},
			validateFunc: func(j *rescue.Job, _ bool, err error) {
				s.ErrorContains(
					err,
					"netplan generate refused "+path+": exit status 1: "+
						rescue.CheckDir+"/"+pendingJob+netconfig.NetplanDir+"/osapi-dns.yaml:1:1: refused key",
				)
				s.False(j.Began())
			},
		},
		{
			name: "when the rescue unit does not start, nothing changes",
			setup: func() {
				s.generate(nil)
				s.arm(errors.New("exit status 1"))
			},
			validateFunc: func(_ *rescue.Job, _ bool, err error) {
				s.ErrorContains(err, "make the change pending")
				s.Zero(s.told)
			},
		},
		{
			name:     "when the file already has the content, the change is not pending",
			previous: "new",
			setup: func() {
				s.Require().NoError(s.fs.Chmod(path, 0o600))
				s.files.EXPECT().Write(gomock.Any(), gomock.Any()).Return(false, nil)
			},
			validateFunc: func(j *rescue.Job, changed bool, err error) {
				s.Require().NoError(err)
				s.False(changed)
				s.False(j.Began())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.previous != "" {
				s.Require().NoError(s.fs.WriteFile(path, []byte(tc.previous), 0o644))
			}
			tc.setup()
			j := s.job()
			changed, err := s.provider().Apply(rescue.WithJob(context.Background(), j),
				netconfig.ExportFile{Path: path, Content: "new"})
			tc.validateFunc(j, changed, err)
		})
	}
}

func (s *FilesPublicTestSuite) TestRemove() {
	const path = netconfig.NetplanDir + "/osapi-dns.yaml"
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(*rescue.Job, bool, error)
	}{
		{
			name: "when osapi manages the file, its removal is pending",
			setup: func() {
				s.files.EXPECT().
					Read(gomock.Any(), path).
					Return(managedfile.Record{Path: path}, nil)
				s.arm(nil)
				s.files.EXPECT().Remove(gomock.Any(), path).Return(true, nil)
				s.exec.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("", nil)
			},
			validateFunc: func(j *rescue.Job, changed bool, err error) {
				s.Require().NoError(err)
				s.True(changed)
				c, err := j.Store.Get(pendingJob)
				s.Require().NoError(err)
				s.Equal("delete "+path, c.Summary)
				s.Equal([]rescue.File{{Path: path, Existed: true}}, c.Files)
			},
		},
		{
			name: "when the removal fails, the change rolls back at once",
			setup: func() {
				s.files.EXPECT().
					Read(gomock.Any(), path).
					Return(managedfile.Record{Path: path}, nil)
				s.arm(nil)
				s.files.EXPECT().Remove(gomock.Any(), path).Return(false, errors.New("busy"))
				s.rescued(nil)
			},
			validateFunc: func(j *rescue.Job, _ bool, err error) {
				s.ErrorContains(err, "busy, so the change was rolled back")
				s.True(j.Aborted())
			},
		},
		{
			name: "when netplan apply fails after a removal, the change rolls back at once",
			setup: func() {
				s.files.EXPECT().
					Read(gomock.Any(), path).
					Return(managedfile.Record{Path: path}, nil)
				s.arm(nil)
				s.files.EXPECT().Remove(gomock.Any(), path).Return(true, nil)
				s.exec.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", []string{"apply"}).
					Return("", errors.New("exit status 1"))
				s.rescued(nil)
			},
			validateFunc: func(_ *rescue.Job, changed bool, err error) {
				s.ErrorContains(err, "so the change was rolled back")
				s.False(changed)
			},
		},
		{
			name: "when the rescue unit does not start, nothing changes",
			setup: func() {
				s.files.EXPECT().
					Read(gomock.Any(), path).
					Return(managedfile.Record{Path: path}, nil)
				s.arm(errors.New("exit status 1"))
			},
			validateFunc: func(_ *rescue.Job, _ bool, err error) {
				s.ErrorContains(err, "make the change pending")
			},
		},
		{
			name: "when osapi does not manage the file, the removal is not pending",
			setup: func() {
				s.files.EXPECT().Read(gomock.Any(), path).
					Return(managedfile.Record{Path: path, Undeployed: true}, nil)
				s.files.EXPECT().Exists(gomock.Any(), path).Return(true, nil)
				s.files.EXPECT().Remove(gomock.Any(), path).Return(false, nil)
			},
			validateFunc: func(j *rescue.Job, changed bool, err error) {
				s.Require().NoError(err)
				s.False(changed)
				s.False(j.Began())
			},
		},
		{
			name: "when osapi has no record of the file, the read of it is no failed step",
			setup: func() {
				s.files.EXPECT().Read(gomock.Any(), path).
					Return(managedfile.Record{}, managedfile.ErrNotManaged)
				s.files.EXPECT().Exists(gomock.Any(), path).Return(true, nil)
				s.files.EXPECT().Remove(gomock.Any(), path).Return(false, nil)
			},
			validateFunc: func(j *rescue.Job, changed bool, err error) {
				s.Require().NoError(err)
				s.False(changed)
				s.False(j.Began())
				s.Equal(
					"(managedfile status, managedfile delete)",
					types.FormatSteps(s.steps.Wire()),
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Require().NoError(s.fs.WriteFile(path, []byte("dns"), 0o600))
			tc.setup()
			j := s.job()
			changed, err := s.provider().Remove(
				internalbehavior.Record(rescue.WithJob(context.Background(), j), s.steps),
				path,
			)
			tc.validateFunc(j, changed, err)
		})
	}
}

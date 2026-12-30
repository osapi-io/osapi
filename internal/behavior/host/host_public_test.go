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

package host_test

import (
	"context"
	"errors"
	"io"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behavior/host/mocks"
)

type dirSettings struct {
	Dir string `mapstructure:"dir" doc:"Where it writes."`
}

type writer struct{ dir string }

type noIn struct{}

type noOut struct{}

func read(
	_ context.Context,
	_ writer,
	_ noIn,
) (noOut, error) {
	return noOut{}, nil
}

type HostPublicTestSuite struct {
	suite.Suite
}

func (s *HostPublicTestSuite) TestSources() {
	ctrl := gomock.NewController(s.T())
	exec := mocks.NewMockExec(ctrl)
	exec.EXPECT().RunReadCmd(gomock.Any(), "hostname", []string{"-s"}).
		DoAndReturn(func(ctx context.Context, _ string, _ []string) ([]byte, error) {
			s.True(host.FromGohai(ctx))

			return []byte("web-01\n"), nil
		})
	now := func() time.Time { return time.Unix(1, 0) }
	h := host.Host{Exec: exec, Now: now, Platform: "debian"}
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a host with an Exec gives gohai its family, clock and commands",
			validateFunc: func() {
				src := h.Sources()
				s.Equal("debian", src.Family)
				s.Equal(time.Unix(1, 0), src.Now())
				out, err := src.Exec.Execute(context.Background(), "hostname", "-s")
				s.NoError(err)
				s.Equal("web-01\n", string(out))
			},
		},
		{
			name: "a host with no Exec gives gohai none, and a command of a provider is not gohai's",
			validateFunc: func() {
				s.Nil(host.Host{}.Sources().Exec)
				s.False(
					host.FromGohai(context.Background()),
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestListenICMP opens an ICMP datagram socket as the user of the test.
// macOS gives one to each user. Linux gives one only to a group in
// net.ipv4.ping_group_range, and the kernel default, "1 0", which Ubuntu
// keeps, gives none. Thus a refusal on Linux is a pass, when the error is
// the refusal of the kernel.
func (s *HostPublicTestSuite) TestListenICMP() {
	for _, network := range []string{"udp4", "udp6"} {
		s.Run(network, func() {
			c, err := host.ListenICMP(network)
			if err != nil {
				s.Equal("linux", runtime.GOOS)
				s.True(errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM))

				return
			}
			s.NoError(c.Close())
		})
	}
}

func (s *HostPublicTestSuite) TestTime() {
	fixed := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		name string
		h    host.Host
		want time.Time
	}{
		{
			name: "a host with a clock gives its time",
			h:    host.Host{Now: func() time.Time { return fixed }},
			want: fixed,
		},
		{name: "a host with no clock gives time.Now"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.want.IsZero() {
				s.WithinDuration(time.Now(), tc.h.Time(), time.Minute)

				return
			}
			s.Equal(tc.want, tc.h.Time())
		})
	}
}

func (s *HostPublicTestSuite) TestWait() {
	fixed := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		name string
		h    host.Host
		want time.Time
	}{
		{
			name: "a host with a timer gives its channel",
			h: host.Host{After: func(d time.Duration) <-chan time.Time {
				ch := make(chan time.Time, 1)
				ch <- fixed.Add(d)

				return ch
			}},
			want: fixed.Add(time.Hour),
		},
		{name: "a host with no timer waits on time.After"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.want.IsZero() {
				s.WithinDuration(time.Now(), <-tc.h.Wait(time.Millisecond), time.Minute)

				return
			}
			s.Equal(tc.want, <-tc.h.Wait(time.Hour))
		})
	}
}

func (s *HostPublicTestSuite) TestReadBuildInfo() {
	info := &debug.BuildInfo{Path: "github.com/osapi-io/osapi"}
	tests := []struct {
		name    string
		h       host.Host
		want    *debug.BuildInfo
		wantErr string
	}{
		{
			name: "a host with a reader gives its build info",
			h: host.Host{
				BuildInfo: func(io.ReaderAt) (*debug.BuildInfo, error) { return info, nil },
			},
			want: info,
		},
		{
			name:    "a host with no reader reads the file, which is no Go binary here",
			wantErr: "unrecognized file format",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := tc.h.ReadBuildInfo(strings.NewReader("a text of more than 16 bytes"))

			s.Equal(tc.want, got)
			if tc.wantErr == "" {
				s.NoError(err)
			} else {
				s.ErrorContains(err, tc.wantErr)
			}
		})
	}
}

func (s *HostPublicTestSuite) TestRunsCommands() {
	tests := []struct {
		name string
		h    host.Host
		want bool
	}{
		{
			name: "a host whose enabled list names command runs a caller's command",
			h:    host.Host{CommandEnabled: func() bool { return true }},
			want: true,
		},
		{
			name: "a host whose enabled list does not name command runs none",
			h:    host.Host{CommandEnabled: func() bool { return false }},
		},
		{name: "a host with no reader of the enabled list runs none"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.h.RunsCommands())
		})
	}
}

func (s *HostPublicTestSuite) TestName() {
	name := "web-01"
	tests := []struct {
		name string
		h    host.Host
		want string
	}{
		{
			name: "a host renamed after it is made gives the new name",
			h:    host.Host{Hostname: func() string { return name }},
			want: "web-02",
		},
		{name: "a host with no hostname gives no name"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			name = "web-02"
			s.Equal(tc.want, tc.h.Name())
		})
	}
}

func (s *HostPublicTestSuite) TestID() {
	tests := []struct {
		name         string
		h            host.Host
		validateFunc func(id string)
	}{
		{
			name: "a host gives the machine ID that it reads when it starts",
			h:    host.Host{MachineID: func() string { return "9e4b2d7a1c6f3e8b5a0d2c4f6e8a1b3d" }},
			validateFunc: func(id string) {
				s.Equal("9e4b2d7a1c6f3e8b5a0d2c4f6e8a1b3d", id)
			},
		},
		{
			name: "a host with no machine ID gives none",
			validateFunc: func(id string) {
				s.Empty(id)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.h.ID())
		})
	}
}

func (s *HostPublicTestSuite) TestSettings() {
	tests := []struct {
		name string
		h    host.Host
		want dirSettings
	}{
		{
			name: "when the settings are the type asked for",
			h:    host.Host{Settings: dirSettings{Dir: "/etc/x"}},
			want: dirSettings{Dir: "/etc/x"},
		},
		{
			name: "when they are another type, the zero value",
			h:    host.Host{Settings: 3},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, host.Settings[dirSettings](tc.h))
		})
	}
}

func (s *HostPublicTestSuite) TestBuild() {
	// writerB has settings; userB requires filesB, which can fail.
	writerB := func(decoded any, buildErr error) *behavior.Behavior {
		b := behavior.Define("x", "Writes", behavior.Node,
			behavior.Config(dirSettings{Dir: "/etc/x"}),
			behavior.Platform("debian", func(h host.Host) (writer, error) {
				return writer{dir: host.Settings[dirSettings](h).Dir}, buildErr
			}),
			behavior.Read("get", read),
		)
		if decoded != nil {
			b.SetSettings(decoded)
		}

		return b
	}
	userB := func(filesErr error) *behavior.Behavior {
		filesB := behavior.Define("files", "Files", behavior.Node,
			behavior.Platform("debian", func(host.Host) (files, error) {
				return files{dir: "/srv"}, filesErr
			}),
		)

		return behavior.Define("user", "Users", behavior.Node,
			behavior.Requires(filesB),
			behavior.Platform("debian", func(h host.Host) (user, error) {
				f, _ := h.Required[filesB.Name].(files)

				return user{files: f}, nil
			}),
		)
	}

	tests := []struct {
		name     string
		b        *behavior.Behavior
		platform behavior.PlatformName
		want     any
		wantErr  string
	}{
		{
			name:     "when the config has been read, the builder gets the decoded settings",
			b:        writerB(dirSettings{Dir: "/srv/x"}, nil),
			platform: "debian",
			want:     writer{dir: "/srv/x"},
		},
		{
			name:     "when it has not, the builder gets the defaults",
			b:        writerB(nil, nil),
			platform: "debian",
			want:     writer{dir: "/etc/x"},
		},
		{
			name:     "when the platform has no provider",
			b:        writerB(nil, nil),
			platform: "fedora",
		},
		{
			name: "when only linux is declared and the host is darwin",
			b: behavior.Define("x", "Writes", behavior.Node,
				behavior.Platform(behavior.PlatformLinux, func(host.Host) (writer, error) {
					return writer{dir: "/etc/x"}, nil
				}),
				behavior.Read("get", read),
			),
			platform: "darwin",
		},
		{
			name:     "when the builder fails",
			b:        writerB(nil, errors.New("no socket")),
			platform: "debian",
			wantErr:  "x provider on debian: no socket",
		},
		{
			name:     "when a required behavior builds, the builder gets its provider",
			b:        userB(nil),
			platform: "debian",
			want:     user{files: files{dir: "/srv"}},
		},
		{
			name:     "when a required behavior declines the host, the builder gets none",
			b:        userB(behavior.ErrUnsupported),
			platform: "debian",
			want:     user{},
		},
		{
			name:     "when a required behavior fails to build, so does this one",
			b:        userB(errors.New("no socket")),
			platform: "debian",
			wantErr:  "user requires files: files provider on debian: no socket",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := host.Build(tc.b, host.Host{Platform: tc.platform})

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

// TestBuilder: a behavior that two others require is built once on one
// host, and each of them gets that one provider; a failed build is not
// tried again.
func (s *HostPublicTestSuite) TestBuilder() {
	shared := func(n *int, err error) *behavior.Behavior {
		return behavior.Define("store", "Store", behavior.Node,
			behavior.Platform("debian", func(host.Host) (*counted, error) {
				*n++

				return &counted{n: *n}, err
			}),
		)
	}
	needs := func(name string, store *behavior.Behavior) *behavior.Behavior {
		return behavior.Define(name, name, behavior.Node,
			behavior.Requires(store),
			behavior.Platform("debian", func(h host.Host) (*counted, error) {
				c, _ := h.Required[store.Name].(*counted)

				return c, nil
			}),
		)
	}
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when two behaviors require one, it is built once",
			validateFunc: func() {
				var n int
				store := shared(&n, nil)
				bd := host.NewBuilder(host.Host{Platform: "debian"})

				a, err := bd.Build(needs("a", store))
				s.Require().NoError(err)
				b, err := bd.Build(needs("b", store))
				s.Require().NoError(err)
				own, err := bd.Build(store)
				s.Require().NoError(err)

				s.Equal(1, n)
				s.Same(a, b)
				s.Same(a, own)
			},
		},
		{
			name: "when the shared behavior fails, its error is kept",
			validateFunc: func() {
				var n int
				store := shared(&n, errors.New("no socket"))
				bd := host.NewBuilder(host.Host{Platform: "debian"})

				_, errA := bd.Build(needs("a", store))
				_, errB := bd.Build(needs("b", store))

				s.EqualError(errA, "a requires store: store provider on debian: no socket")
				s.EqualError(errB, "b requires store: store provider on debian: no socket")
				s.Equal(1, n)
			},
		},
		{
			name: "when Build is called on its own, each call builds",
			validateFunc: func() {
				var n int
				store := shared(&n, nil)
				h := host.Host{Platform: "debian"}

				_, err := host.Build(needs("a", store), h)
				s.Require().NoError(err)
				_, err = host.Build(needs("b", store), h)
				s.Require().NoError(err)

				s.Equal(2, n)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestRoot: with Root, a provider's privileged commands go to the broker,
// named with its behavior, and its other commands to Exec.
func (s *HostPublicTestSuite) TestRoot() {
	ctx := context.Background()
	tests := []struct {
		name string
		// expect sets what the exec and the root get.
		expect func(exec *mocks.MockExec, root *mocks.MockRoot)
		// run runs the command, and gives what it gave.
		run     func(e host.Exec) ([]any, error)
		want    []any
		wantErr string
	}{
		{
			name: "when a command runs as the agent, the exec runs it",
			expect: func(exec *mocks.MockExec, _ *mocks.MockRoot) {
				exec.EXPECT().RunCmd(ctx, "ip", []string{"a"}).Return("up", nil)
			},
			run: func(e host.Exec) ([]any, error) {
				out, err := e.RunCmd(ctx, "ip", []string{"a"})

				return []any{out}, err
			},
			want: []any{"up"},
		},
		{
			name: "when a privileged command runs, the root runs it",
			expect: func(_ *mocks.MockExec, root *mocks.MockRoot) {
				root.EXPECT().RunRoot(ctx, "netplan", "netplan", []string{"apply"}, "").
					Return("ok\n", "warn\n", 0, nil)
			},
			run: func(e host.Exec) ([]any, error) {
				out, err := e.RunPrivilegedCmd(ctx, "netplan", []string{"apply"})

				return []any{out}, err
			},
			want: []any{"ok\nwarn\n"},
		},
		{
			name: "when a privileged command with standard input exits non-zero",
			expect: func(_ *mocks.MockExec, root *mocks.MockRoot) {
				root.EXPECT().RunRoot(ctx, "netplan", "netplan", []string{"get"}, "x").
					Return("", "bad\n", 2, nil)
			},
			run: func(e host.Exec) ([]any, error) {
				out, err := e.RunPrivilegedCmdWithStdin(ctx, "netplan", []string{"get"}, "x")

				return []any{out}, err
			},
			want:    []any{"bad\n"},
			wantErr: "command netplan failed with exit code 2: bad",
		},
		{
			name: "when the root refuses a privileged command",
			expect: func(_ *mocks.MockExec, root *mocks.MockRoot) {
				root.EXPECT().RunRoot(ctx, "netplan", "netplan", []string{"get"}, "").
					Return("", "", 0, errors.New("refused"))
			},
			run: func(e host.Exec) ([]any, error) {
				_, err := e.RunPrivilegedCmd(ctx, "netplan", []string{"get"})

				return nil, err
			},
			wantErr: "refused",
		},
		{
			name: "when a privileged command gives each stream and its exit code",
			expect: func(_ *mocks.MockExec, root *mocks.MockRoot) {
				root.EXPECT().RunRoot(ctx, "netplan", "netplan", []string{"get"}, "y").
					Return("o", "e", 3, nil)
			},
			run: func(e host.Exec) ([]any, error) {
				stdout, stderr, code, err := e.RunPrivilegedCmdFull(
					ctx, "netplan", []string{"get"}, "y")

				return []any{stdout, stderr, code}, err
			},
			want: []any{"o", "e", 3},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			exec := mocks.NewMockExec(ctrl)
			root := mocks.NewMockRoot(ctrl)
			b := behavior.Define("netplan", "Netplan", behavior.Node,
				behavior.Platform("debian", func(h host.Host) (host.Exec, error) {
					return h.Exec, nil
				}),
			)
			p, err := host.Build(b, host.Host{Platform: "debian", Exec: exec, Root: root})
			s.Require().NoError(err)
			tc.expect(exec, root)

			got, err := tc.run(p.(host.Exec))
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *HostPublicTestSuite) TestRootExec() {
	ctx := context.Background()
	tests := []struct {
		name     string
		behavior string
		want     string
	}{
		{
			name:     "when a command runs as root, the root runs it for the behavior",
			behavior: "netplan",
			want:     "ok\n",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			root := mocks.NewMockRoot(ctrl)
			root.EXPECT().RunRoot(ctx, tc.behavior, "systemctl", []string{"start", "u"}, "").
				Return(tc.want, "", 0, nil)
			e := host.RootExec(mocks.NewMockExec(ctrl), root, tc.behavior)

			got, err := e.RunPrivilegedCmd(ctx, "systemctl", []string{"start", "u"})
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

// counted is a provider that records which build of its behavior made it.
type counted struct{ n int }

// files is a provider another behavior requires.
type files struct{ dir string }

// user is a provider built on files.
type user struct{ files files }

func (s *HostPublicTestSuite) TestEscalate() {
	tests := []struct {
		name    string
		data    []byte
		err     error
		none    bool
		want    int
		wantErr string
	}{
		{name: "when the step runs, its output is decoded", data: []byte("42"), want: 42},
		{name: "when the step fails", err: errors.New("refused"), wantErr: "refused"},
		{
			name: "when the output is not the type", data: []byte(`"x"`),
			wantErr: "decode the output of sysctl apply",
		},
		{name: "when the host has no Escalator", none: true, wantErr: "runs no privileged step"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			h := host.Host{}
			if !tc.none {
				esc := mocks.NewMockEscalator(gomock.NewController(s.T()))
				esc.EXPECT().Escalate(gomock.Any(), "sysctl", "apply", "in").Return(tc.data, tc.err)
				h.Escalator = esc
			}
			got, err := host.Escalate[int](context.Background(), h, "sysctl", "apply", "in")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func TestHostPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HostPublicTestSuite))
}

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

package behavior_test

import (
	"context"
	"encoding/json"
	"io"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behavior/host"
	hostmocks "github.com/osapi-io/osapi/internal/behavior/host/mocks"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type HostPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
}

func (s *HostPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
}

func (s *HostPublicTestSuite) TestHost() {
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		name         string
		h            behavior.Host
		validateFunc func(h behavior.Host)
	}{
		{
			name: "when the host gives its clock, its names and its settings",
			h: behavior.Host{
				Platform: behavior.PlatformDebian,
				FS:       memfs.New(),
				Now:      func() time.Time { return clock },
				After: func(d time.Duration) <-chan time.Time {
					ch := make(chan time.Time, 1)
					ch <- clock.Add(d)

					return ch
				},
				Hostname:  func() string { return "web-01" },
				MachineID: func() string { return "abc" },
				Settings:  settings{Greeting: "hi"},
			},
			validateFunc: func(h behavior.Host) {
				s.Equal(clock, h.Time())
				s.Equal(clock.Add(time.Hour), <-h.Wait(time.Hour))
				s.Equal("web-01", h.Name())
				s.Equal("abc", h.ID())
				s.Equal("hi", behavior.Settings[settings](h).Greeting)
				src := h.Sources()
				s.Equal("debian", src.Family)
				s.Nil(src.Exec)
			},
		},
		{
			name: "when the host enables command and reads the build info of a binary",
			h: behavior.Host{
				CommandEnabled: func() bool { return true },
				BuildInfo: func(io.ReaderAt) (*debug.BuildInfo, error) {
					return &debug.BuildInfo{Path: "acme"}, nil
				},
			},
			validateFunc: func(h behavior.Host) {
				s.True(h.RunsCommands())
				info, err := h.ReadBuildInfo(strings.NewReader(""))
				s.Require().NoError(err)
				s.Equal("acme", info.Path)
			},
		},
		{
			name: "when the host gives nothing",
			validateFunc: func(h behavior.Host) {
				s.Empty(h.Name())
				s.Empty(h.ID())
				s.Equal(settings{}, behavior.Settings[settings](h))
				s.False(h.RunsCommands())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.h)
		})
	}
}

func (s *HostPublicTestSuite) TestExec() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the agent gives the host, its programs run through the agent",
			validateFunc: func() {
				e := hostmocks.NewMockExec(s.ctrl)
				e.EXPECT().RunPrivilegedCmd(gomock.Any(), "timedatectl", []string{"status"}).
					Return("ok", nil)
				e.EXPECT().RunCmdFull(gomock.Any(), "date", nil, "/", 5).
					Return(&exec.CmdResult{Stdout: "now", ExitCode: 1}, nil)
				h := behavior.ExportHostOf(host.Host{Exec: e})
				out, err := h.Exec.RunPrivilegedCmd(context.Background(), "timedatectl",
					[]string{"status"})
				s.NoError(err)
				s.Equal("ok", out)
				r, err := h.Exec.RunCmdFull(context.Background(), "date", nil, "/", 5)
				s.NoError(err)
				s.Equal(&behavior.CmdResult{Stdout: "now", ExitCode: 1}, r)
				// The host of the agent goes back as the same Exec.
				s.Same(e, behavior.ExportInternal(h).Exec)
			},
		},
		{
			name: "when a test gives its own Exec, gohai and the agent run through it",
			validateFunc: func() {
				e := mocks.NewMockExec(s.ctrl)
				e.EXPECT().RunReadCmd(gomock.Any(), "hostname", []string{"-f"}).
					Return([]byte("web-01\n"), nil)
				e.EXPECT().RunCmdFull(gomock.Any(), "date", nil, "", 0).
					Return(&behavior.CmdResult{Stderr: "no"}, nil)
				h := behavior.Host{Exec: e}
				out, err := h.Sources().Exec.Execute(context.Background(), "hostname", "-f")
				s.NoError(err)
				s.Equal("web-01\n", string(out))
				r, err := behavior.ExportInternal(h).Exec.
					RunCmdFull(context.Background(), "date", nil, "", 0)
				s.NoError(err)
				s.Equal(&exec.CmdResult{Stderr: "no"}, r)
			},
		},
		{
			name: "when the agent gives the rest of its host, the host keeps each part both ways",
			validateFunc: func() {
				esc := mocks.NewMockEscalator(s.ctrl)
				root := mocks.NewMockRootRunner(s.ctrl)
				objects := mocks.NewMockObjects(s.ctrl)
				state := mocks.NewMockFileState(s.ctrl)
				required := map[string]any{"managedfile": "p"}
				in := host.Host{
					Required:        required,
					Escalator:       esc,
					Root:            root,
					Objects:         objects,
					FileState:       state,
					FileStateBucket: "file-state",
					CommandEnabled:  func() bool { return true },
					ListenICMP:      host.ListenICMP,
				}
				h := behavior.ExportHostOf(in)
				s.Equal(required, h.Required)
				s.Same(esc, h.Escalator)
				s.Same(root, h.Root)
				s.Same(objects, h.Objects)
				s.Same(state, h.FileState)
				s.Equal("file-state", h.FileStateBucket)
				s.True(h.RunsCommands())
				s.NotNil(h.ListenICMP)
				back := behavior.ExportInternal(h)
				s.Equal(required, back.Required)
				s.Same(esc, back.Escalator)
				s.Same(root, back.Root)
				s.Same(objects, back.Objects)
				s.Same(state, back.FileState)
				s.Equal("file-state", back.FileStateBucket)
				s.True(back.RunsCommands())
			},
		},
		{
			name: "when the host has no Exec, the internal host has none",
			validateFunc: func() {
				s.Nil(behavior.ExportHostOf(host.Host{}).Exec)
				s.Nil(behavior.ExportInternal(behavior.Host{}).Exec)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *HostPublicTestSuite) TestFacts() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the agent gives its facts, an extension reads a copy of them, typed, and gives it back",
			validateFunc: func() {
				want := &types.Facts{CPUCount: 4, Architecture: "arm64"}
				h := behavior.ExportHostOf(host.Host{Facts: func() *types.Facts { return want }})
				s.Equal(want, h.Facts())
				s.NotSame(want, h.Facts())
				s.Equal(want, behavior.ExportInternal(h).Facts())
			},
		},
		{
			name: "when the agent has no facts yet, an extension reads nil",
			validateFunc: func() {
				h := behavior.ExportHostOf(host.Host{Facts: func() *types.Facts { return nil }})
				s.Nil(h.Facts())
			},
		},
		{
			name: "when an extension writes into its copy, the facts of the agent do not change",
			validateFunc: func() {
				agent := agentFacts()
				h := behavior.ExportHostOf(host.Host{Facts: func() *types.Facts { return agent }})
				writeInto(h.Facts())
				s.Equal(agentFacts(), agent)
				s.Equal(agentFacts(), h.Facts())
			},
		},
		{
			name: "when an extension writes into its copy while the agent reads its facts, nothing races",
			validateFunc: func() {
				agent := agentFacts()
				h := behavior.ExportHostOf(host.Host{Facts: func() *types.Facts { return agent }})
				var wg sync.WaitGroup
				for range 4 {
					wg.Go(func() { writeInto(h.Facts()) })
					wg.Go(func() {
						_, err := json.Marshal(agent)
						s.NoError(err)
					})
				}
				wg.Wait()
				s.Equal(agentFacts(), agent)
			},
		},
		{
			name: "when the host gives no facts, each side gives none",
			validateFunc: func() {
				s.Nil(behavior.ExportHostOf(host.Host{}).Facts)
				s.Nil(behavior.ExportInternal(behavior.Host{}).Facts)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// agentFacts are facts with each kind of value that a copy must not share:
// a list of interfaces and of routes, and an extension fact with a map and
// a list in it, as JSON decodes them.
func agentFacts() *types.Facts {
	return &types.Facts{
		Interfaces: []types.NetworkInterface{{Name: "eth0"}},
		Routes:     []types.Route{{Destination: "0.0.0.0"}},
		Facts: map[string]any{
			"acme.raid": map[string]any{
				"disks": []any{"sda", map[string]any{"name": "sdb"}},
				"count": float64(2),
			},
		},
	}
}

// writeInto changes each value of f that agentFacts gives, as an extension
// that writes into its facts would.
func writeInto(
	f *types.Facts,
) {
	f.Interfaces[0].Name = "changed"
	f.Routes[0].Destination = "changed"
	raid := f.Facts["acme.raid"].(map[string]any)
	disks := raid["disks"].([]any)
	disks[0] = "changed"
	disks[1].(map[string]any)["name"] = "changed"
	raid["count"] = float64(0)
	f.Facts["acme.new"] = true
}

func TestHostPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HostPublicTestSuite))
}

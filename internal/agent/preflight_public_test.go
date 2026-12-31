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

package agent_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/agent"
	agentmocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	execmocks "github.com/osapi-io/osapi/internal/exec/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

type PreflightPublicTestSuite struct {
	suite.Suite

	mockCtrl    *gomock.Controller
	mockExecMgr *execmocks.MockManager
	logger      *slog.Logger
	appFs       avfs.VFS
}

func TestPreflightPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PreflightPublicTestSuite))
}

func (s *PreflightPublicTestSuite) SetupTest() {
	s.logger = slog.New(slog.NewTextHandler(os.Stdout, nil))
}

func (s *PreflightPublicTestSuite) SetupSubTest() {
	s.appFs = memfs.New()
	s.mockCtrl = gomock.NewController(s.T())
	s.mockExecMgr = execmocks.NewMockManager(s.mockCtrl)
}

func (s *PreflightPublicTestSuite) TearDownSubTest() {
	s.mockCtrl.Finish()
	agent.ResetPreflight()
	agent.ResetProcessGroups()
	agent.ResetGetgroups()
	agent.ResetLookPath()
	behavior.Reset()
}

// clean is a status of a process with no capability and NoNewPrivs 1.
const clean = `Name:	osapi
CapInh:	0000000000000000
CapPrm:	0000000000000000
CapEff:	0000000000000000
CapBnd:	0000000000000000
CapAmb:	0000000000000000
NoNewPrivs:	1
`

// groupNames are the names that the fake lookup gives each group ID.
var groupNames = map[string]string{"4": "adm", "27": "sudo", "998": "docker", "44": "video"}

func (s *PreflightPublicTestSuite) TestRunPreflight() {
	logs := func() {
		behavior.Register(behavior.Define("logs", "Logs", behavior.Node, behavior.Groups("adm")))
	}
	tests := []struct {
		name       string
		platform   string
		username   string
		userErr    error
		status     string
		noStatus   bool
		groups     []int
		groupsErr  error
		enabled    []string
		enabledErr error
		pingErr    error
		// staging is the staging directory that the broker names, or the
		// one of the agent when it is empty.
		staging string
		// cache is a file of the cache of zypper, and label how preflight
		// reads its SELinux label.
		cache     bool
		label     func(string) (string, error)
		setup     func()
		wantOK    bool
		wantPass  []string
		wantFatal map[string]string
		wantWarn  map[string]string
		wantNone  []string
	}{
		{
			name:     "when the agent user has no path to root, each check passes",
			username: "osapi",
			status:   clean,
			wantOK:   true,
			wantPass: []string{
				"groups", "CapPrm", "CapEff", "CapAmb", "CapBnd",
				"NoNewPrivs", "broker", "staging", "zypp",
			},
		},
		{
			name:     "when the broker names another staging directory, the start fails",
			username: "osapi",
			status:   clean,
			staging:  "/var/lib/osapi/agent/large",
			wantFatal: map[string]string{
				"staging": `behaviors.managedfile.staging is "/var/lib/osapi/agent/staging", ` +
					`and the root broker names "/var/lib/osapi/agent/large"`,
			},
		},
		{
			name:     "when a file of the cache of zypper has no label, it warns",
			username: "osapi",
			status:   clean,
			cache:    true,
			label: func(string) (string, error) {
				return "system_u:object_r:unlabeled_t:s0", nil
			},
			wantOK: true,
			wantWarn: map[string]string{
				"zypp": "remove /var/tmp/zypp.tmp and run zypper clean --all",
			},
		},
		{
			name:     "when SELinux keeps the agent from the label of a file of the cache, it warns",
			username: "osapi",
			status:   clean,
			cache:    true,
			label:    func(string) (string, error) { return "", fs.ErrPermission },
			wantOK:   true,
			wantWarn: map[string]string{"zypp": "SELinux keeps the agent from"},
		},
		{
			name:     "when each file of the cache of zypper has its label, it passes",
			username: "osapi",
			status:   clean,
			cache:    true,
			label: func(string) (string, error) {
				return "system_u:object_r:rpm_var_cache_t:s0", nil
			},
			wantOK:   true,
			wantPass: []string{"zypp"},
		},
		{
			name:     "when the host has no SELinux, the cache of zypper passes",
			username: "osapi",
			status:   clean,
			cache:    true,
			label:    func(string) (string, error) { return "", errors.New("no data") },
			wantOK:   true,
			wantPass: []string{"zypp"},
		},
		{
			name:     "when the user is not the agent user, each finding is a warning",
			username: "dev",
			status:   strings.ReplaceAll(clean, "NoNewPrivs:\t1", "NoNewPrivs:\t0"),
			groups:   []int{27},
			wantOK:   true,
			wantWarn: map[string]string{
				"group:sudo": "gives root around the broker",
				"NoNewPrivs": "NoNewPrivs 0",
			},
		},
		{
			name:     "when the user is unknown, each finding is a warning",
			userErr:  errors.New("no user"),
			status:   strings.ReplaceAll(clean, "NoNewPrivs:\t1", "NoNewPrivs:\t0"),
			wantOK:   true,
			wantWarn: map[string]string{"NoNewPrivs": "NoNewPrivs 0"},
		},
		{
			name:     "when the agent user has a capability, it fails",
			username: "osapi",
			status: strings.ReplaceAll(clean, "CapBnd:\t0000000000000000",
				"CapBnd:\t000001ffffffffff"),
			wantFatal: map[string]string{"CapBnd": "a bounding set that is not empty"},
			wantPass:  []string{"CapPrm", "NoNewPrivs"},
		},
		{
			name:      "when the status of the process cannot be read, it fails",
			username:  "osapi",
			noStatus:  true,
			wantFatal: map[string]string{"capabilities": "read "},
		},
		{
			name:     "when the agent is in a root group, it fails, and an undeclared group warns",
			username: "osapi",
			status:   clean,
			setup:    logs,
			enabled:  []string{"logs"},
			groups:   []int{os.Getgid(), 4, 27, 998, 44, 4242},
			wantFatal: map[string]string{
				"group:sudo":   "gives root around the broker",
				"group:docker": "gives root around the broker",
			},
			wantWarn: map[string]string{
				"group:video": "which no enabled behavior on debian declares",
				"group:4242":  "which no enabled behavior on debian declares",
			},
			wantNone: []string{"group:adm", "groups"},
		},
		{
			name:     "when a group is declared by a behavior that is not enabled, it warns",
			username: "osapi",
			status:   clean,
			setup:    logs,
			enabled:  []string{"missing"},
			groups:   []int{4},
			wantOK:   true,
			wantWarn: map[string]string{"group:adm": "which no enabled behavior"},
		},
		{
			name:       "when the enabled list cannot be read, each group warns",
			username:   "osapi",
			status:     clean,
			setup:      logs,
			enabledErr: errors.New("unsafe"),
			groups:     []int{4},
			wantOK:     true,
			wantWarn:   map[string]string{"group:adm": "which no enabled behavior"},
		},
		{
			name:      "when the groups cannot be read, the groups pass",
			username:  "osapi",
			status:    clean,
			groupsErr: errors.New("no groups"),
			wantOK:    true,
			wantPass:  []string{"groups"},
		},
		{
			name:     "when the broker does not answer, it warns",
			username: "osapi",
			status:   clean,
			pingErr:  errors.New("dial unix: no such file"),
			wantOK:   true,
			wantWarn: map[string]string{"broker": "each write that needs root fails"},
			wantNone: []string{"staging"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			platform := tc.platform
			if platform == "" {
				platform = "debian"
			}
			if !tc.noStatus {
				s.Require().NoError(s.appFs.MkdirAll("/proc/self", 0o755))
				s.Require().
					NoError(s.appFs.WriteFile("/proc/self/status", []byte(tc.status), 0o600))
			}
			agent.SetPreflightHost(
				func() (*user.User, error) {
					if tc.userErr != nil {
						return nil, tc.userErr
					}

					return &user.User{Username: tc.username}, nil
				},
				func() ([]string, error) { return tc.enabled, tc.enabledErr })
			agent.SetProcessGroups(func() ([]int, error) { return tc.groups, tc.groupsErr })
			agent.SetLookupGroupID(func(id string) (*user.Group, error) {
				if n, ok := groupNames[id]; ok {
					return &user.Group{Gid: id, Name: n}, nil
				}

				return nil, errors.New("no group " + id)
			})
			if tc.setup != nil {
				tc.setup()
			}
			if tc.cache {
				s.Require().NoError(s.appFs.MkdirAll("/var/cache/zypp/raw/repo-oss", 0o755))
				s.Require().NoError(s.appFs.WriteFile(
					"/var/cache/zypp/raw/repo-oss/repomd.xml", []byte("x"), 0o644))
			}
			if tc.label != nil {
				agent.SetFileLabel(tc.label)
			}
			broker := agentmocks.NewMockBroker(s.mockCtrl)
			staging := tc.staging
			if staging == "" {
				staging = managedfile.Staging()
			}
			broker.EXPECT().Ping(gomock.Any()).Return(staging, tc.pingErr)

			results, ok := agent.RunPreflight(
				context.Background(),
				s.appFs,
				broker,
				platform,
			)

			s.Equal(tc.wantOK && len(tc.wantFatal) == 0, ok)
			byName := map[string]agent.PreflightResult{}
			for _, r := range results {
				s.NotContains(byName, r.Name)
				byName[r.Name] = r
				if !r.Passed {
					s.NotEmpty(r.Error, r.Name)
				}
			}
			for _, n := range tc.wantPass {
				s.Require().Contains(byName, n)
				s.True(byName[n].Passed)
			}
			for n, want := range tc.wantFatal {
				s.Require().Contains(byName, n)
				s.False(byName[n].Passed)
				s.True(byName[n].Fatal)
				s.Contains(byName[n].Error, want)
			}
			for n, want := range tc.wantWarn {
				s.Require().Contains(byName, n)
				s.False(byName[n].Passed)
				s.False(byName[n].Fatal)
				s.Contains(byName[n].Error, want)
			}
			for _, n := range tc.wantNone {
				s.NotContains(byName, n)
			}
		})
	}
}

func (s *PreflightPublicTestSuite) TestXattr() {
	tests := []struct {
		name         string
		set          bool
		validateFunc func(string, error)
	}{
		{
			name: "when the file has the attribute, it is its value",
			set:  true,
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("a value", got)
			},
		},
		{
			name: "when the file does not have it",
			validateFunc: func(_ string, err error) {
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := filepath.Join(s.T().TempDir(), "f")
			s.Require().NoError(os.WriteFile(path, nil, 0o600))
			if tc.set {
				s.Require().NoError(unix.Lsetxattr(path, "user.osapi", []byte("a value\x00"), 0))
			}

			tc.validateFunc(agent.Xattr(path, "user.osapi"))
		})
	}
}

func (s *PreflightPublicTestSuite) TestSelinuxLabel() {
	tests := []struct {
		name string
	}{
		{name: "when the host has SELinux, a file has its label, and else none"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := filepath.Join(s.T().TempDir(), "f")
			s.Require().NoError(os.WriteFile(path, nil, 0o600))

			got, err := agent.SelinuxLabel(path)

			if _, statErr := os.Stat("/sys/fs/selinux/enforce"); statErr == nil {
				s.Require().NoError(err)
				s.Contains(got, ":object_r:")

				return
			}
			s.Error(err)
		})
	}
}

func (s *PreflightPublicTestSuite) TestDefaultProcessGroups() {
	tests := []struct {
		name      string
		getgroups func() ([]int, error)
		wantGID   bool
		wantErr   string
	}{
		{
			name:      "when read from the process it has the agent's group",
			getgroups: os.Getgroups,
			wantGID:   true,
		},
		{
			name:      "when the groups cannot be read it returns the error",
			getgroups: func() ([]int, error) { return nil, errors.New("boom") },
			wantErr:   "boom",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			agent.SetGetgroups(tc.getgroups)

			groups, err := agent.ExportDefaultProcessGroups()

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantGID, slices.Contains(groups, os.Getgid()))
		})
	}
}

func (s *PreflightPublicTestSuite) TestMissingPrograms() {
	tests := []struct {
		name  string
		setup func()
		want  []string
	}{
		{
			name: "when every declared program is installed",
			setup: func() {
				behavior.Register(behavior.Define("neighbors", "Neighbors", behavior.Node,
					behavior.Runs("ip"),
				))
				agent.SetLookPath(func(string) (string, error) { return "/usr/sbin/ip", nil })
			},
		},
		{
			name: "when a program two behaviors declare is missing, it is named once",
			setup: func() {
				behavior.Register(behavior.Define("neighbors", "Neighbors", behavior.Node,
					behavior.Runs("ip"),
				))
				behavior.Register(behavior.Define("routes", "Routes", behavior.Node,
					behavior.Runs("ip"),
				))
				calls := 0
				agent.SetLookPath(func(string) (string, error) {
					calls++
					s.Equal(1, calls, "a program is looked up once")

					return "", fmt.Errorf("not found")
				})
			},
			want: []string{"ip"},
		},
		{
			name: "when a root program is not on PATH but is in an sbin directory, it is not missing",
			setup: func() {
				behavior.Register(behavior.Define("users", "Users", behavior.Node,
					behavior.Root("useradd", "x").RootEquivalent(),
				))
				agent.SetLookPath(func(p string) (string, error) {
					if p == "/usr/sbin/useradd" {
						return p, nil
					}

					return "", fmt.Errorf("not found")
				})
			},
		},
		{
			name: "when a root program is in no directory, it is missing",
			setup: func() {
				behavior.Register(behavior.Define("users", "Users", behavior.Node,
					behavior.Root("useradd", "x").RootEquivalent(),
				))
				agent.SetLookPath(
					func(string) (string, error) { return "", fmt.Errorf("not found") },
				)
			},
			want: []string{"useradd"},
		},
		{
			name: "when a behavior runs any program, it needs none",
			setup: func() {
				behavior.Register(behavior.Define("command", "Command", behavior.Node,
					behavior.Runs(behavior.AnyProgram),
				))
				agent.SetLookPath(
					func(string) (string, error) { return "", fmt.Errorf("not found") },
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			got := agent.MissingPrograms("debian")

			s.Equal(tc.want, got)
		})
	}
}

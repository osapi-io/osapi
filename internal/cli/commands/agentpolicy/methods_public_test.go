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

package agentpolicy_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/cli/commands/agentpolicy"
	"github.com/osapi-io/osapi/internal/securitypolicy"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

// deps gives the behaviors bs, and a host with files.
func deps(
	bs []*behavior.Behavior,
	files map[string]string,
) agentpolicy.Deps {
	fs := memfs.New()
	for path, body := range files {
		//nolint:errcheck // a memory filesystem does not fail
		_ = fs.MkdirAll(filepath.Dir(path), 0o755)
		//nolint:errcheck // a memory filesystem does not fail
		_ = avfs.WriteFile(fs, path, []byte(body), 0o644)
	}

	return agentpolicy.Deps{
		Behaviors:  func() []*behavior.Behavior { return bs },
		Collectors: func() ([]collectors.Spec, error) { return nil, nil },
		Agent: func() securitypolicy.Agent {
			return securitypolicy.Agent{
				Config: "/etc/osapi/agent.yaml",
				State:  "/var/lib/osapi/agent",
				Socket: "/run/osapi/root.sock",
			}
		},
		FS: fs,
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name     string
		kind     string
		specsErr error
		bs       []*behavior.Behavior
		wantName string
		want     string
		wantErr  string
	}{
		{
			name:     "the module of the behaviors",
			kind:     "selinux",
			wantName: "osapi",
			bs: []*behavior.Behavior{behavior.Define("a", "A", behavior.Node,
				behavior.Root("sysctl", "-n", "x"))},
			want: "(allow init_t net_conf_t",
		},
		{
			name:     "the profile of the agent",
			kind:     "apparmor",
			wantName: "osapi-agent",
			want:     "profile osapi-agent flags=(complain,attach_disconnected)",
		},
		{
			name:     "the collectors fail",
			kind:     "apparmor",
			specsErr: errors.New("no collectors"),
			wantErr:  "no collectors",
		},
		{
			name: "a behavior that reads a path with no label",
			kind: "selinux",
			bs: []*behavior.Behavior{behavior.Define("a", "A", behavior.Node,
				behavior.Root("sshd", "-t").Reads("/etc/ssh/sshd_config"))},
			wantErr: "/etc/ssh/sshd_config has no SELinux label",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := deps(tc.bs, nil)
			d.Collectors = func() ([]collectors.Spec, error) { return nil, tc.specsErr }
			got, err := agentpolicy.Get(
				context.Background(),
				d,
				agentpolicy.GetInput{Kind: tc.kind},
			)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantName, got.Name)
			s.Contains(got.Policy, tc.want)
		})
	}
}

func (s *MethodsPublicTestSuite) TestStatus() {
	const (
		enforce = "/sys/fs/selinux/enforce"
		config  = "/etc/selinux/config"
		store   = "/var/lib/selinux/targeted/active/modules/400/osapi/cil"
		aa      = "/sys/module/apparmor/parameters/enabled"
		aaProfs = "/sys/kernel/security/apparmor/profiles"
	)
	none := func(o agentpolicy.StatusOutput) agentpolicy.StatusOutput {
		o.Module, o.Profile = "osapi", "osapi-agent"
		if o.SELinux == "" {
			o.SELinux = "absent"
		}
		if o.AppArmor == "" {
			o.AppArmor = "absent"
		}
		return o
	}
	tests := []struct {
		name    string
		files   map[string]string
		want    agentpolicy.StatusOutput
		wantErr string
	}{
		{
			name: "a host with no SELinux",
			want: none(agentpolicy.StatusOutput{}),
		},
		{
			name: "a host that enforces and loads the module",
			files: map[string]string{
				enforce: "1", config: "SELINUX=enforcing\nSELINUXTYPE=targeted\n", store: "x",
			},
			want: none(agentpolicy.StatusOutput{SELinux: "enforcing", Loaded: true}),
		},
		{
			name:  "a permissive host that does not load the module",
			files: map[string]string{enforce: "0", config: "SELINUX=permissive\n"},
			want:  none(agentpolicy.StatusOutput{SELinux: "permissive"}),
		},
		{
			name: "a host with SELinux and a store that gohai cannot read",
			files: map[string]string{
				enforce: "1", "/var/lib/selinux/targeted/active/modules": "a file",
			},
			wantErr: "read /var/lib/selinux/targeted/active/modules",
		},
		{
			name: "a host with AppArmor that loads the profile",
			files: map[string]string{
				aa:      "Y\n",
				aaProfs: "other (enforce)\nosapi-agent (complain)\n",
			},
			want: none(agentpolicy.StatusOutput{AppArmor: "enabled", ProfileLoaded: true}),
		},
		{
			name:  "a host with AppArmor that does not load the profile",
			files: map[string]string{aa: "Y\n", aaProfs: "other (enforce)\n"},
			want:  none(agentpolicy.StatusOutput{AppArmor: "enabled"}),
		},
		{
			name:  "a host with AppArmor and no list of profiles, as in a container",
			files: map[string]string{aa: "Y\n"},
			want:  none(agentpolicy.StatusOutput{AppArmor: "enabled"}),
		},
		{
			name:    "a host with AppArmor and a list that gohai cannot read",
			files:   map[string]string{aa: "Y\n", aaProfs + "/x": ""},
			wantErr: "read /sys/kernel/security/apparmor/profiles",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := agentpolicy.Status(context.Background(), deps(nil, tc.files),
				agentpolicy.StatusInput{})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

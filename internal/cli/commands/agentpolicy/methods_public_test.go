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
	"path/filepath"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli/commands/agentpolicy"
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
		_ = fs.MkdirAll(filepath.Dir(path), 0o755)
		_ = avfs.WriteFile(fs, path, []byte(body), 0o644)
	}

	return agentpolicy.Deps{Behaviors: func() []*behavior.Behavior { return bs }, FS: fs}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name    string
		bs      []*behavior.Behavior
		want    string
		wantErr string
	}{
		{
			name: "the module of the behaviors",
			bs: []*behavior.Behavior{behavior.Define("a", "A", behavior.Node,
				behavior.Root("sysctl", "-n", "x"))},
			want: "(allow init_t net_conf_t",
		},
		{
			name: "a behavior that reads a path with no label",
			bs: []*behavior.Behavior{behavior.Define("a", "A", behavior.Node,
				behavior.Root("sshd", "-t").Reads("/etc/ssh/sshd_config"))},
			wantErr: "/etc/ssh/sshd_config has no SELinux label",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := agentpolicy.Get(context.Background(), deps(tc.bs, nil),
				agentpolicy.GetInput{})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				return
			}
			s.Require().NoError(err)
			s.Equal("osapi", got.Module)
			s.Contains(got.Policy, tc.want)
		})
	}
}

func (s *MethodsPublicTestSuite) TestStatus() {
	const (
		enforce = "/sys/fs/selinux/enforce"
		config  = "/etc/selinux/config"
		store   = "/var/lib/selinux/targeted/active/modules/400/osapi/cil"
	)
	tests := []struct {
		name    string
		files   map[string]string
		want    agentpolicy.StatusOutput
		wantErr string
	}{
		{
			name: "a host with no SELinux",
			want: agentpolicy.StatusOutput{SELinux: "absent", Module: "osapi"},
		},
		{
			name: "a host that enforces and loads the module",
			files: map[string]string{
				enforce: "1", config: "SELINUX=enforcing\nSELINUXTYPE=targeted\n", store: "x",
			},
			want: agentpolicy.StatusOutput{SELinux: "enforcing", Module: "osapi", Loaded: true},
		},
		{
			name:  "a permissive host that does not load the module",
			files: map[string]string{enforce: "0", config: "SELINUX=permissive\n"},
			want:  agentpolicy.StatusOutput{SELinux: "permissive", Module: "osapi"},
		},
		{
			name:    "a host with SELinux and no config of it",
			files:   map[string]string{enforce: "1"},
			wantErr: "read /etc/selinux/config",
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

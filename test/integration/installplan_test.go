//go:build integration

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

package integration_test

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

// InstallPlanSuite checks, as root, the dry run of osapi install on the
// host of the suite's own server, which the suite installed: it reads the
// host and changes nothing.
type InstallPlanSuite struct {
	suite.Suite
}

func TestInstallPlanSuite(t *testing.T) {
	suite.Run(t, new(InstallPlanSuite))
}

func (s *InstallPlanSuite) TestDryRun() {
	tests := []struct {
		name string
		args []string
		// want are the configs whose step changes them, and keep those
		// whose step does not.
		want []string
		keep []string
		// migrations is whether the plan has the state of each migration of
		// the build on the host.
		migrations bool
	}{
		{
			name: "when the install plans the host, it has the state of each migration of the " +
				"build, and what each pending one changes",
			migrations: true,
		},
		{
			name: "when the install gives the TLS credentials of NATS, the plan changes the TLS " +
				"keys of the config of NATS and of the controller",
			args: []string{"--tls-credentials", "nats"},
			want: []string{"/etc/osapi/nats.yaml", "/etc/osapi/controller.yaml"},
		},
		{
			name: "when the install gives no TLS credentials, the plan keeps each config",
			keep: []string{"/etc/osapi/nats.yaml", "/etc/osapi/controller.yaml"},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if !serviceServer() {
				s.T().
					Skip("the dry run reads the configs of the suite's own server, which runs only as root")
			}
			args := append([]string{"install", "--dry-run", "--url", "http://localhost", "--json"},
				tt.args...)

			stdout, stderr, code := runService(args...)

			s.T().Log(stderr)
			s.Require().Zero(code)
			var out struct {
				Migrations []struct {
					Name  string `json:"name"`
					State string `json:"state"`
				} `json:"migrations"`
				Steps []struct {
					Behavior string `json:"behavior"`
					Method   string `json:"method"`
					Item     string `json:"item"`
					Changed  bool   `json:"changed"`
				} `json:"steps"`
			}
			s.Require().NoError(parseJSON(stdout, &out))
			changed := map[string]bool{}
			for _, st := range out.Steps {
				if st.Behavior == "file" {
					changed[st.Item] = st.Changed
				}
			}
			for _, f := range tt.want {
				s.True(changed[f])
			}
			for _, f := range tt.keep {
				s.Contains(changed, f)
				s.False(changed[f])
			}
			if tt.migrations {
				s.NotNil(out.Migrations)
				for _, m := range out.Migrations {
					s.Contains([]string{"ran", "pending", "failed"}, m.State, m.Name)
				}
			}
		})
	}
}

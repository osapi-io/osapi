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

package install

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/initsys"
)

// update writes the golden units again:
//
//	go test ./internal/behaviors/install -run TestLayoutTestSuite/TestGoldenUnits -update
var update = flag.Bool("update", false, "write the golden units again")

type LayoutTestSuite struct {
	suite.Suite
}

func TestLayoutTestSuite(t *testing.T) {
	suite.Run(t, new(LayoutTestSuite))
}

func (s *LayoutTestSuite) TestValueAt() {
	tests := []struct {
		name string
		m    map[string]any
		want any
	}{
		{
			name: "when the path is there, it is its value",
			m:    map[string]any{"agent": map[string]any{"labels": "x"}},
			want: "x",
		},
		{
			name: "when a key on the path is not a map, there is no value",
			m:    map[string]any{"agent": "off"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, valueAt(tc.m, []string{"agent", "labels"}))
		})
	}
}

func (s *LayoutTestSuite) TestUnitArgsOf() {
	tests := []struct {
		name         string
		body         string
		validateFunc func(got unitArgs, err error)
	}{
		{
			name: "when the config sets agent.broker.runtime, the unit of the broker gives it",
			body: "agent:\n  broker:\n    runtime: 7m\n",
			validateFunc: func(got unitArgs, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					"--runtime", "7m", "--managedfile-staging", "/var/lib/osapi/agent/staging",
				}, got.broker)
				s.Contains(
					string(agentUnits("/usr/local/bin/osapi", nil, got, nil)[1].body),
					"agent privileged serve --runtime 7m "+
						"--managedfile-staging /var/lib/osapi/agent/staging\n",
				)
			},
		},
		{
			name: "when the config sets behaviors.managedfile.staging, the unit of the broker gives it",
			body: "behaviors:\n  managedfile:\n    staging: /var/lib/osapi/agent/large\n",
			validateFunc: func(got unitArgs, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					"--runtime", "5m", "--managedfile-staging", "/var/lib/osapi/agent/large",
				}, got.broker)
			},
		},
		{
			name: "when the config sets agent.shutdown_timeout, systemd waits 1m more for a stop",
			body: "agent:\n  shutdown_timeout: 10m\n",
			validateFunc: func(got unitArgs, err error) {
				s.Require().NoError(err)
				s.Equal("10m", got.shutdown)
				units := agentUnits("/usr/local/bin/osapi", nil, got, nil)
				s.Contains(string(units[len(units)-1].body), "TimeoutStopSec=660\n")
			},
		},
		{
			name: "when the config sets none, each is the default of its key",
			body: "agent:\n  join: x\n",
			validateFunc: func(got unitArgs, err error) {
				s.Require().NoError(err)
				s.Equal(unitArgs{
					broker: []string{
						"--runtime", "5m", "--managedfile-staging", "/var/lib/osapi/agent/staging",
					},
					shutdown: "35m",
				}, got)
			},
		},
		{
			name: "when the config is not YAML, it is the error",
			body: "agent: [\n",
			validateFunc: func(got unitArgs, err error) {
				s.ErrorContains(err, "the settings of the units of "+AgentConfig)
				s.Empty(got)
			},
		},
		{
			name: "when the broker of the config is not of its type, it is the error",
			body: "agent:\n  broker: 7\n",
			validateFunc: func(got unitArgs, err error) {
				s.ErrorContains(err, "the settings of the units of "+AgentConfig)
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(unitArgsOf([]byte(tc.body)))
		})
	}
}

func (s *LayoutTestSuite) TestNATSUnits() {
	tests := []struct {
		name string
		want string
	}{
		{
			// NATS signs its credentials again at its start, and then the
			// install copies them.
			name: "when systemd starts NATS, the start returns when NATS is ready",
			want: "\nType=notify\n",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Contains(string(natsUnits("/usr/local/bin/osapi", nil)[0].body), tc.want)
		})
	}
}

// TestSecrets: each directory of the keys and the credentials that the
// install makes for a component is a secret of the trust, which no broad
// domain reads or writes.
func (s *LayoutTestSuite) TestSecrets() {
	tests := []struct {
		name string
		dir  string
	}{
		{name: "when it is the keys of the controller", dir: ControllerKeyDir},
		{name: "when it is the credentials of NATS of the controller", dir: controllerAuth},
		{name: "when it is the store of NATS", dir: NATSStoreDir},
		{name: "when it is the keys of the signer", dir: SignerDir},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Contains(AgentFiles.Secrets, tc.dir)
		})
	}
}

func (s *LayoutTestSuite) TestSetKey() {
	tests := []struct {
		name string
		m    map[string]any
		v    any
		want map[string]any
	}{
		{
			name: "when a key on the path is not a map, it becomes one with the value",
			m:    map[string]any{"agent": "off"},
			v:    "x",
			want: map[string]any{"agent": map[string]any{"labels": "x"}},
		},
		{
			name: "when the value is nil, the key goes away",
			m:    map[string]any{"agent": map[string]any{"labels": "x", "join": "j"}},
			want: map[string]any{"agent": map[string]any{"join": "j"}},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			setKey(tc.m, []string{"agent", "labels"}, tc.v)
			s.Equal(tc.want, tc.m)
		})
	}
}

// TestGoldenUnits holds each unit of the install, with the limits of a
// config that sets each map, on a systemd with the namespace of the journal,
// to its golden file in testdata/units.
func (s *LayoutTestSuite) TestGoldenUnits() {
	nats := []string{
		initsys.SliceLine, "MemoryHigh=1G", "TasksMax=4096", initsys.NamespaceLine,
		"Environment=GOMEMLIMIT=966367641",
	}
	controller := []string{
		initsys.SliceLine, "CPUWeight=100", "LogRateLimitBurst=1000",
		"LogRateLimitIntervalSec=30s", initsys.NamespaceLine,
	}
	agent := []string{initsys.SliceLine, "IOWeight=200", initsys.NamespaceLine}
	units := natsUnits("/usr/local/bin/osapi", nats)
	units = append(units, controllerUnits("/usr/local/bin/osapi", true, controller)...)
	units = append(
		units,
		agentUnits("/usr/local/bin/osapi", []string{"systemd-journal"},
			unitArgs{broker: []string{"--runtime", "5m"}}, agent)...)
	files := map[string][]byte{}
	for _, u := range units {
		files[filepath.Base(initsys.SystemdPath("osapi-"+u.name))] = u.body
	}
	for _, f := range []fileItem{
		componentSlice, workSlice(initsys.Directives{"MemoryHigh": "2G", "TasksMax": 256}),
	} {
		files[filepath.Base(f.path)] = f.body
	}
	golden := func(want string, got string) {
		s.Equal(want, got)
	}
	tests := []struct {
		name         string
		file         string
		validateFunc func(want string, got string)
	}{
		{
			name:         "when NATS has limits, its unit has them in osapi.slice",
			file:         "osapi-nats.service",
			validateFunc: golden,
		},
		{
			name:         "when the controller has limits, its unit has them in osapi.slice",
			file:         "osapi-controller.service",
			validateFunc: golden,
		},
		{
			name:         "when the controller logs into the namespace, its signer does too, in osapi.slice",
			file:         "osapi-signer.service",
			validateFunc: golden,
		},
		{
			name:         "when the agent has limits, its unit has them in osapi.slice",
			file:         "osapi-agent.service",
			validateFunc: golden,
		},
		{
			name:         "when the broker runs, its template is in osapi-work.slice",
			file:         "osapi-privileged@.service",
			validateFunc: golden,
		},
		{
			name:         "when the rescue runs at boot, it is in osapi.slice",
			file:         "osapi-rescue-boot.service",
			validateFunc: golden,
		},
		{
			name:         "when osapi.slice is written, it has no limit",
			file:         "osapi.slice",
			validateFunc: golden,
		},
		{
			name:         "when the broker has a map, osapi-work.slice has its limits",
			file:         "osapi-work.slice",
			validateFunc: golden,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := filepath.Join("testdata", "units", tc.file)
			got, ok := files[tc.file]
			s.Require().True(ok)
			if *update {
				s.Require().NoError(os.MkdirAll(filepath.Dir(path), 0o755))
				s.Require().NoError(os.WriteFile(path, got, 0o600))
			}
			want, err := os.ReadFile(path)
			s.Require().NoError(err)
			tc.validateFunc(string(want), string(got))
		})
	}
}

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
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/initsys"
)

type LimitsSuite struct {
	suite.Suite
}

func TestLimitsSuite(t *testing.T) {
	suite.Run(t, new(LimitsSuite))
}

// TestSlices: each component runs in osapi.slice, and the root broker in
// osapi-work.slice, which systemd makes a child of osapi.slice (ADR 0050).
func (s *LimitsSuite) TestSlices() {
	if !serviceServer() {
		s.T().
			Skip("the components run under their real units only as root, against the suite's own server, with osapi's NATS")
	}
	tests := []struct {
		name string
		unit string
		want string
	}{
		{
			name: "when NATS runs, it is in osapi.slice",
			unit: "osapi-nats.service",
			want: initsys.Slice,
		},
		{
			name: "when the controller runs, it is in osapi.slice",
			unit: "osapi-controller.service",
			want: initsys.Slice,
		},
		{
			name: "when the signer runs, it is in osapi.slice",
			unit: "osapi-signer.service",
			want: initsys.Slice,
		},
		{
			name: "when the agent runs, it is in osapi.slice",
			unit: "osapi-agent.service",
			want: initsys.Slice,
		},
		{
			name: "when osapi-work.slice is loaded, its parent is osapi.slice",
			unit: initsys.WorkSlice, want: initsys.Slice,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			out, err := exec.Command("systemctl", "show", "-p", "Slice", "--value", tc.unit).
				Output()
			s.Require().NoError(err)
			s.Equal(tc.want, strings.TrimSpace(string(out)))
		})
	}
}

// TestNamespace: on systemd 245 or later, each component logs into the
// journal namespace of osapi, and the broker into the default one.
func (s *LimitsSuite) TestNamespace() {
	if !serviceServer() {
		s.T().
			Skip("the components run under their real units only as root, against the suite's own server, with osapi's NATS")
	}
	tests := []struct {
		name string
		unit string
		want string
	}{
		{
			name: "when NATS runs, it logs into osapi",
			unit: "osapi-nats.service",
			want: initsys.Namespace,
		},
		{
			name: "when the controller runs, it logs into osapi", unit: "osapi-controller.service",
			want: initsys.Namespace,
		},
		{
			name: "when the signer runs, it logs into osapi",
			unit: "osapi-signer.service",
			want: initsys.Namespace,
		},
		{
			name: "when the agent runs, it logs into osapi",
			unit: "osapi-agent.service",
			want: initsys.Namespace,
		},
		{
			name: "when the rescue runs at boot, it logs into the default journal",
			unit: "osapi-rescue-boot.service",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			out, err := exec.Command("systemctl", "show", "-p", "LogNamespace", "--value", tc.unit).
				Output()
			s.Require().NoError(err)
			s.Equal(tc.want, strings.TrimSpace(string(out)))
		})
	}
}

// TestReadback: the install writes the limits of the unit of each component,
// as it read them back after the restart, in the state of the component.
// With no map in a config, each file is an empty list.
func (s *LimitsSuite) TestReadback() {
	if !serviceServer() {
		s.T().
			Skip("the install writes the limits only for the real units, as root, against the suite's own server")
	}
	tests := []struct {
		name string
		path string
	}{
		{name: "when NATS is installed, its limits are in its state", path: initsys.NATSLimits},
		{
			name: "when the controller is installed, its limits are in its state",
			path: initsys.ControllerLimits,
		},
		{
			name: "when the agent is installed, its limits are in its state",
			path: initsys.AgentLimits,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			data, err := os.ReadFile(tc.path)
			s.Require().NoError(err)
			var limits []struct {
				Unit      string `json:"unit"`
				Directive string `json:"directive"`
				Differs   string `json:"differs"`
			}
			s.Require().NoError(json.Unmarshal(data, &limits))
			var differ []string
			for _, l := range limits {
				if l.Differs != "" {
					differ = append(differ, l.Unit+" "+l.Directive+": "+l.Differs)
				}
			}
			s.Empty(differ)
		})
	}
}

// TestJournal: on systemd 245 or later, each read of the journal reads the
// namespace of osapi too, so the lines of the components are in it.
func (s *LimitsSuite) TestJournal() {
	if !serviceServer() {
		s.T().
			Skip("the components log into the namespace only under their real units, as root, against the suite's own server")
	}
	tests := []struct {
		name         string
		args         []string
		validateFunc func(results []map[string]any)
	}{
		{
			name: "when the sources of the journal are listed, osapi is one of them",
			args: []string{"client", "node", "log", "source", "list"},
			validateFunc: func(results []map[string]any) {
				names := make([]any, 0, len(results))
				for _, r := range results {
					names = append(names, r["name"])
				}
				s.Contains(names, "osapi")
			},
		},
		{
			name: "when the entries of the agent are listed, they have the lines of the agent",
			args: []string{"client", "node", "log", "list", "--unit", "osapi-agent.service"},
			validateFunc: func(results []map[string]any) {
				units := make([]any, 0, len(results))
				for _, r := range results {
					units = append(units, r["unit"])
				}
				s.Contains(units, "osapi")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			stdout, _, code := runCLI(append(tc.args, "--target", target, "--json")...)
			s.Require().Zero(code)
			var resp struct {
				Results []map[string]any `json:"results"`
			}
			s.Require().NoError(json.Unmarshal([]byte(stdout), &resp))
			tc.validateFunc(resp.Results)
		})
	}
}

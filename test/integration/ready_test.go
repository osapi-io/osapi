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

// This file has no build tag: its tests run with the unit tests, and
// waitForAgent, in integration_test.go, uses its function.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

// readyAgent is empty when list, the output of agent list --json, has a
// Ready agent that target names, or why it has none. valid_target sends a
// job only to a Ready agent: a call to an agent that is Pending, Draining
// or Cordoned fails with "no ready agent runs".
func readyAgent(
	list string,
	target string,
) string {
	var resp struct {
		Items []struct {
			Hostname string `json:"hostname"`
			State    string `json:"state"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(list)), &resp); err != nil {
		return fmt.Sprintf("agent list: %v", err)
	}
	var states []string
	for _, a := range resp.Items {
		if target != "_any" && a.Hostname != target {
			continue
		}
		if a.State == "Ready" {
			return ""
		}
		states = append(states, a.Hostname+" is "+a.State)
	}
	if len(states) == 0 {
		return "agent list has no agent of the target " + target
	}

	return "no Ready agent of the target " + target + ": " + strings.Join(states, ", ")
}

type ReadyTestSuite struct {
	suite.Suite
}

func (s *ReadyTestSuite) TestReadyAgent() {
	tests := []struct {
		name   string
		list   string
		target string
		want   string
	}{
		{
			name:   "when an agent is Ready, _any has one",
			list:   `{"items":[{"hostname":"web-01","state":"Ready"}]}`,
			target: "_any",
		},
		{
			name: "when no agent is Ready, _any has none, with the state of each",
			list: `{"items":[{"hostname":"web-01","state":"Pending"},` +
				`{"hostname":"web-02","state":"Draining"},{"hostname":"web-03","state":"Cordoned"}]}`,
			target: "_any",
			want: "no Ready agent of the target _any: web-01 is Pending, " +
				"web-02 is Draining, web-03 is Cordoned",
		},
		{
			name: "when only a different host is Ready, a hostname target has none",
			list: `{"items":[{"hostname":"web-01","state":"Cordoned"},` +
				`{"hostname":"web-02","state":"Ready"}]}`,
			target: "web-01",
			want:   "no Ready agent of the target web-01: web-01 is Cordoned",
		},
		{
			name: "when the host of a hostname target is Ready, it has one",
			list: `{"items":[{"hostname":"web-01","state":"Ready"},` +
				`{"hostname":"web-02","state":"Pending"}]}`,
			target: "web-01",
		},
		{
			name:   "when the list has no agent, it has none",
			list:   `{"items":[]}`,
			target: "_any",
			want:   "agent list has no agent of the target _any",
		},
		{
			name:   "when the list is not JSON, it says why",
			list:   "not json",
			target: "_any",
			want:   "agent list: invalid character 'o' in literal null (expecting 'u')",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, readyAgent(tc.list, tc.target))
		})
	}
}

func TestReadyTestSuite(t *testing.T) {
	suite.Run(t, new(ReadyTestSuite))
}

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
	"testing"

	"github.com/stretchr/testify/suite"
)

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

func (s *LayoutTestSuite) TestBrokerRuntime() {
	tests := []struct {
		name         string
		body         string
		validateFunc func(got string, err error)
	}{
		{
			name: "when the config sets agent.broker.runtime, the unit of the broker gives it",
			body: "agent:\n  broker:\n    runtime: 7m\n",
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("7m", got)
				s.Contains(
					string(agentUnits("/usr/local/bin/osapi", nil, got, nil)[1].body),
					"agent privileged serve --runtime 7m\n",
				)
			},
		},
		{
			name: "when the config sets none, it is the default of the key",
			body: "agent:\n  join: x\n",
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("5m", got)
			},
		},
		{
			name: "when the config is not YAML, it is the error",
			body: "agent: [\n",
			validateFunc: func(got string, err error) {
				s.ErrorContains(err, "agent.broker.runtime of "+AgentConfig)
				s.Empty(got)
			},
		},
		{
			name: "when the broker of the config is not of its type, it is the error",
			body: "agent:\n  broker: 7\n",
			validateFunc: func(got string, err error) {
				s.ErrorContains(err, "agent.broker.runtime of "+AgentConfig)
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(brokerRuntime([]byte(tc.body)))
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

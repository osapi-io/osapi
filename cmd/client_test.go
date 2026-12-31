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

package cmd

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
)

type ClientTestSuite struct {
	suite.Suite

	// config is the config of the process, and the timeouts what it
	// parsed, which each subtest restores.
	config   config.Config
	timeouts struct {
		client time.Duration
		exec   time.Duration
	}
}

func TestClientTestSuite(t *testing.T) {
	suite.Run(t, new(ClientTestSuite))
}

func (s *ClientTestSuite) SetupSubTest() {
	s.config, s.timeouts = appConfig, timeouts
}

func (s *ClientTestSuite) TearDownSubTest() {
	appConfig, timeouts = s.config, s.timeouts
}

func (s *ClientTestSuite) TestParseTimeouts() {
	tests := []struct {
		name         string
		client       string
		exec         string
		validateFunc func(err error)
	}{
		{
			name:   "when the two timeouts are durations, the CLI uses them",
			client: "30s",
			exec:   "5m",
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal(5*time.Minute, execTimeout())
			},
		},
		{
			name:   "when the timeout of the client is not a duration, it is the error",
			client: "soon",
			exec:   "5m",
			validateFunc: func(err error) {
				s.ErrorContains(err, "parse controller.client.timeout")
			},
		},
		{
			name:   "when the timeout of a command is not a duration, it is the error",
			client: "30s",
			exec:   "soon",
			validateFunc: func(err error) {
				s.ErrorContains(err, "parse agent.exec.timeout")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			appConfig.Controller.Client.Timeout = tc.client
			appConfig.Agent.Exec.Timeout = tc.exec

			tc.validateFunc(parseTimeouts())
		})
	}
}

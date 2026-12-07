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

package host_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/provider/gohaitest"
	"github.com/osapi-io/osapi/internal/provider/node/host"
)

type HostPublicTestSuite struct {
	suite.Suite

	// restore puts back what a row replaced.
	restore func()
}

func (s *HostPublicTestSuite) TearDownSubTest() {
	if s.restore != nil {
		s.restore()
		s.restore = nil
	}
}

func TestHostPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(HostPublicTestSuite))
}

// linux is the files and commands of a Linux host with a name, an OS and
// an uptime.
var (
	linuxFiles = map[string]string{
		"/etc/os-release": "ID=ubuntu\nVERSION_ID=\"24.04\"\n",
		"/proc/uptime":    "3600.50 100.00\n",
		"/proc/stat":      "btime 1700000000\n",
	}
	linuxCommands = map[string]string{
		"hostname -s": "osapi-test\n",
		"hostname":    "osapi-test.invalid\n",
	}
)

func (s *HostPublicTestSuite) TestGetHostname() {
	tests := []struct {
		name         string
		files        map[string]string
		commands     map[string]string
		validateFunc func(got string, err error)
	}{
		{
			name:     "when the host has a name, it returns the full name",
			files:    linuxFiles,
			commands: linuxCommands,
			validateFunc: func(got string, err error) {
				s.Require().NoError(err)
				s.Equal("osapi-test.invalid", got)
			},
		},
		{
			name: "when the host has no name, it returns the error",
			validateFunc: func(_ string, err error) {
				s.ErrorContains(err, "get hostname")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			g := &host.Gohai{Sources: gohaitest.Linux(s.T(), tt.files, tt.commands)}
			tt.validateFunc(g.GetHostname(context.Background()))
		})
	}
}

func (s *HostPublicTestSuite) TestGetOSInfo() {
	tests := []struct {
		name         string
		files        map[string]string
		collect      func(context.Context, source.Sources) (any, error)
		validateFunc func(got *host.Result, err error)
	}{
		{
			name:  "when /etc/os-release has the OS, it returns it",
			files: linuxFiles,
			validateFunc: func(got *host.Result, err error) {
				s.Require().NoError(err)
				s.Equal(&host.Result{Distribution: "ubuntu", Version: "24.04"}, got)
			},
		},
		{
			// The platform collector reads what it can.
			name: "when the host has no os-release, it returns no distribution",
			validateFunc: func(got *host.Result, err error) {
				s.Require().NoError(err)
				s.Empty(got.Distribution)
			},
		},
		{
			name: "when the platform collector fails, it returns the error",
			collect: func(context.Context, source.Sources) (any, error) {
				return nil, errors.New("no os-release")
			},
			validateFunc: func(_ *host.Result, err error) {
				s.EqualError(err, "get OS: no os-release")
			},
		},
		{
			name: "when the collector gives a result of a different type, it returns an error",
			collect: func(context.Context, source.Sources) (any, error) {
				return "ubuntu", nil
			},
			validateFunc: func(_ *host.Result, err error) {
				s.EqualError(err, "get OS: the collector gave string")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.collect != nil {
				s.restore = host.SetCollectPlatform(tt.collect)
			}
			g := &host.Gohai{Sources: gohaitest.Linux(s.T(), tt.files, nil)}
			tt.validateFunc(g.GetOSInfo(context.Background()))
		})
	}
}

func (s *HostPublicTestSuite) TestGetUptime() {
	tests := []struct {
		name         string
		files        map[string]string
		validateFunc func(got time.Duration, err error)
	}{
		{
			name:  "when /proc/uptime has the uptime, it returns it in whole seconds",
			files: linuxFiles,
			validateFunc: func(got time.Duration, err error) {
				s.Require().NoError(err)
				s.Equal(3600*time.Second, got)
			},
		},
		{
			name: "when the host has no uptime, it returns the error",
			validateFunc: func(_ time.Duration, err error) {
				s.ErrorContains(err, "get uptime")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			g := &host.Gohai{Sources: gohaitest.Linux(s.T(), tt.files, nil)}
			tt.validateFunc(g.GetUptime(context.Background()))
		})
	}
}

func (s *HostPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		validateFunc func(got *host.Gohai)
	}{
		{
			name: "when it is made, it returns a provider",
			validateFunc: func(got *host.Gohai) {
				s.NotNil(got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(host.New())
		})
	}
}

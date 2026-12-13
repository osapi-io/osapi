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
	"context"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/privileged"
)

// SystemdTestSuite starts real units over the private socket of systemd,
// as the broker does. It runs only as root on Linux, as in CI.
type SystemdTestSuite struct {
	suite.Suite

	sd    privileged.Systemd
	close func() error
}

func TestSystemdTestSuite(t *testing.T) {
	suite.Run(t, new(SystemdTestSuite))
}

func (s *SystemdTestSuite) SetupTest() {
	skipWrite(s.T())
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		s.T().Skip("the test starts units of systemd, as root on Linux")
	}
	sd, closeFn, err := privileged.DialSystemd()
	s.Require().NoError(err)
	s.sd, s.close = sd, closeFn
}

func (s *SystemdTestSuite) TearDownTest() {
	if s.close != nil {
		s.NoError(s.close())
	}
}

func (s *SystemdTestSuite) TestBusRun() {
	sandbox := []string{"NoNewPrivileges=yes", "CapabilityBoundingSet=", "PrivateTmp=yes"}
	tests := []struct {
		name         string
		props        []string
		argv         []string
		cancelIn     time.Duration
		validateFunc func(privileged.Output, error)
	}{
		{
			name:  "when the process exits 0, the run gives exit 0",
			props: sandbox,
			argv:  []string{"/bin/sh", "-c", "exit 0"},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.Zero(got)
			},
		},
		{
			name:  "when the process exits 3, the run gives exit 3",
			props: sandbox,
			argv:  []string{"/bin/sh", "-c", "exit 3"},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.Output{Exit: 3}, got)
			},
		},
		{
			name:  "when a signal ends the process, the run gives 255 and the result",
			props: sandbox,
			argv:  []string{"/bin/sh", "-c", "kill -9 $$"},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.Output{
					Exit:   255,
					Stderr: "systemd: osapi-int-systemd-2.service ended with the result signal\n",
				}, got)
			},
		},
		{
			name:     "when ctx ends while the unit runs, the stop finds and removes it",
			props:    sandbox,
			argv:     []string{"/bin/sleep", "60"},
			cancelIn: 500 * time.Millisecond,
			validateFunc: func(_ privileged.Output, err error) {
				s.ErrorContains(err, "context deadline exceeded")
			},
		},
		{
			name:  "when an argument has a $, the process gets it unchanged",
			props: sandbox,
			argv: []string{
				"/bin/sh", "-c", `[ "$1|$2|$3" = '$$|${HOME}|$PATH' ]`,
				"sh", "$$", "${HOME}", "$PATH",
			},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.Zero(got)
			},
		},
	}
	for i, tc := range tests {
		s.Run(tc.name, func() {
			unit := "osapi-int-systemd-" + strconv.Itoa(i) + ".service"
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancelIn > 0 {
				ctx, cancel = context.WithTimeout(ctx, tc.cancelIn)
				defer cancel()
			}
			got, err := privileged.BusRun(s.sd)(ctx,
				privileged.UnitArgv(unit, tc.props, tc.argv), "")
			tc.validateFunc(got, err)
			// A unit that ended is removed already, and the stop takes it as done.
			s.NoError(privileged.StopUnit(s.sd, func(privileged.Entry) {})(unit))
			s.Eventually(func() bool {
				_, err := s.sd.State(context.Background(), unit)

				return err != nil
			}, 5*time.Second, 100*time.Millisecond)
			_, err = s.sd.State(context.Background(), unit)
			s.ErrorIs(err, privileged.ErrNoUnit)
		})
	}
}

func (s *SystemdTestSuite) TestUnitProperties() {
	// systemd accepts the unit of each call and step of each registered
	// behavior, with a command that does nothing.
	for _, b := range behavior.All() {
		for _, p := range behavior.LinuxFamilies() {
			var units [][]string
			for _, c := range b.GrantedCalls(p) {
				units = append(units, c.From.CallUnit(c.Call, privileged.SELinuxRefuses))
			}
			for _, g := range b.GrantedSteps(p) {
				units = append(units, g.From.Unit(g.Step.WritePaths, g.Step.Caps,
					g.Step.Relaxed...))
			}
			for _, props := range units {
				s.Run("when a unit of "+b.Name+" on "+string(p)+" starts, systemd takes it",
					func() {
						unit := privileged.UnitName("int-systemd")
						// A host can lack a user of a unit, and the unit then
						// exits 217: the start, not the exit, is what systemd
						// takes.
						_, err := privileged.BusRun(s.sd)(context.Background(),
							privileged.UnitArgv(unit, append(props, "RuntimeMaxSec=10000ms"),
								[]string{"/bin/true"}), "")
						s.Require().NoError(err)
					})
			}
		}
	}
}

func (s *SystemdTestSuite) TestUnitRun() {
	tests := []struct {
		name         string
		argv         []string
		validateFunc func(privileged.Output, error)
	}{
		{
			name: "when the output passes MaxOutput, the run gives it truncated and no error",
			argv: []string{"/bin/sh", "-c", "head -c 3000000 /dev/zero; sleep 60"},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.True(got.Truncated)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			// The broker keeps the files of a unit in /run, its runtime
			// directory.
			dir, err := os.MkdirTemp("/run", "osapi-int-")
			s.Require().NoError(err)
			//nolint:errcheck // a cleanup at the end of the run has nothing to tell
			defer func() { _ = os.RemoveAll(dir) }()
			unit := privileged.UnitName("int-systemd")
			run := privileged.UnitRun(dir, privileged.BusRun(s.sd),
				privileged.StopUnit(s.sd, func(privileged.Entry) {}))
			got, err := run(context.Background(), privileged.UnitArgv(unit, nil, tc.argv), "")
			tc.validateFunc(got, err)
		})
	}
}

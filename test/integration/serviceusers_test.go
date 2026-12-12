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
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

// ServiceUsersSuite checks, as root, that each component of the suite's own
// server runs as its own user under its real unit: osapi-nats,
// osapi-controller and osapi.
type ServiceUsersSuite struct {
	suite.Suite
}

func TestServiceUsersSuite(t *testing.T) {
	suite.Run(t, new(ServiceUsersSuite))
}

func (s *ServiceUsersSuite) TestUnitUser() {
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
			name: "when NATS runs, its process is osapi-nats",
			unit: "osapi-nats",
			want: serviceUnits["osapi-nats"],
		},
		{
			name: "when the controller runs, its process is osapi-controller",
			unit: "osapi-controller", want: serviceUnits["osapi-controller"],
		},
		{
			name: "when the agent runs, its process is osapi",
			unit: "osapi-agent",
			want: serviceUnits["osapi-agent"],
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			pid, err := exec.Command("systemctl", "show", "-p", "MainPID", "--value", tc.unit).
				Output()
			s.Require().NoError(err)
			s.Require().NotEqual("0", strings.TrimSpace(string(pid)))
			user, err := exec.Command("ps", "-o", "user=", "-p", strings.TrimSpace(string(pid))).
				Output()
			s.Require().NoError(err)
			s.Equal(tc.want, strings.TrimSpace(string(user)))
		})
	}
}

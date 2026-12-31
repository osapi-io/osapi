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
// stopServers, in service_test.go, uses its function on the host.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

// osapiUnits are the units of osapi in list, the output of systemctl
// list-unit-files --no-legend: each unit whose name starts with osapi.
// stopServers lists each unit file, with no pattern: with a pattern that
// matches no unit, systemctl exits 1, as after a clean uninstall.
func osapiUnits(
	list string,
) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(list), "\n") {
		if unit, _, _ := strings.Cut(line, " "); strings.HasPrefix(unit, "osapi") {
			out = append(out, unit)
		}
	}

	return out
}

type UnitsTestSuite struct {
	suite.Suite
}

func (s *UnitsTestSuite) TestOsapiUnits() {
	tests := []struct {
		name string
		list string
		want []string
	}{
		{
			name: "when no unit is of osapi, it is none",
			list: "ssh.service enabled enabled\nsystemd-networkd.service enabled enabled\n",
		},
		{
			name: "when the list is empty, it is none",
		},
		{
			name: "when units are of osapi, it is each of them",
			list: "osapi-agent.service enabled enabled\nssh.service enabled enabled\n" +
				"osapi-backup.timer disabled enabled\n",
			want: []string{"osapi-agent.service", "osapi-backup.timer"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, osapiUnits(tc.list))
		})
	}
}

func TestUnitsTestSuite(t *testing.T) {
	suite.Run(t, new(UnitsTestSuite))
}

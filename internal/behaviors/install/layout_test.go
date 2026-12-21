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
	"slices"
	"strings"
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
			s.Contains(string(natsUnits("/usr/local/bin/osapi", "")[0].body), tc.want)
		})
	}
}

func (s *LayoutTestSuite) TestFIPSUnits() {
	units := func(fips string) map[string]string {
		bin := "/usr/local/bin/osapi"
		out := map[string]string{}
		for _, u := range slices.Concat(natsUnits(bin, fips), controllerUnits(bin, true, fips),
			agentUnits(bin, nil, fips)) {
			out[u.name] = string(u.body)
		}

		return out
	}
	tests := []struct {
		name string
		fips string
		want string
	}{
		{
			name: "when the mode is off, each service starts with FIPS 140-3 mode off",
			fips: "off",
			want: "\nEnvironment=GODEBUG=fips140=off\n",
		},
		{
			name: "when the mode is on, each service starts in FIPS 140-3 mode",
			fips: "on",
			want: "\nEnvironment=GODEBUG=fips140=on\n",
		},
		{
			name: "when the mode is only, each service starts in FIPS 140-3 only mode",
			fips: "only",
			want: "\nEnvironment=GODEBUG=fips140=only\n",
		},
		{
			name: "when there is no mode, no service has one, so each has that of its build",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := units(tc.fips)
			for _, name := range []string{natsUnit, controllerUnit, agentUnit} {
				if tc.want == "" {
					s.NotContains(got[name], "GODEBUG")

					continue
				}
				s.Contains(got[name], tc.want)
				// The line is in the section of the service.
				s.Greater(strings.Index(got[name], tc.want), strings.Index(got[name], "[Service]"))
			}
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

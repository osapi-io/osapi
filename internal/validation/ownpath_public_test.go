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

package validation_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/validation"
)

type OwnpathPublicTestSuite struct {
	suite.Suite
}

func (s *OwnpathPublicTestSuite) TestOsapiPath() {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "when it is the binary", path: "/usr/local/bin/osapi", want: true},
		{name: "when it is the directory of the configs", path: "/etc/osapi", want: true},
		{name: "when it is a config", path: "/etc/osapi/osapi.yaml", want: true},
		{name: "when it is in the state", path: "/var/lib/osapi/agent/pki/agent.key", want: true},
		{
			name: "when it is the socket of the broker",
			path: "/run/osapi/privileged.sock",
			want: true,
		},
		{
			name: "when it is the AppArmor profile of the agent",
			path: "/etc/apparmor.d/osapi-agent", want: true,
		},
		{
			name: "when it is the link that disables the AppArmor profile",
			path: "/etc/apparmor.d/disable/osapi-agent", want: true,
		},
		{name: "when it is a unit", path: "/etc/systemd/system/osapi-agent.service", want: true},
		{
			name: "when it is a drop-in of a unit",
			path: "/etc/systemd/system/osapi-agent.service.d/a.conf", want: true,
		},
		{
			name: "when it is the link that starts a unit at boot",
			path: "/etc/systemd/system/multi-user.target.wants/osapi-agent.service", want: true,
		},
		{
			name: "when it is a drop-in of the running system",
			path: "/run/systemd/system/osapi-agent.service.d/a.conf", want: true,
		},
		{
			name: "when it is a drop-in of a package",
			path: "/usr/lib/systemd/system/osapi-agent.service.d/a.conf", want: true,
		},
		{
			name: "when it is a drop-in of a local package",
			path: "/usr/local/lib/systemd/system/osapi-agent.service.d/a.conf", want: true,
		},
		{
			name: "when it is a drop-in on a host with its own /lib",
			path: "/lib/systemd/system/osapi-agent.service.d/a.conf", want: true,
		},
		{name: "when it is not clean", path: "/etc/x/..//osapi/osapi.yaml", want: true},
		{name: "when only the start of its name is osapi", path: "/etc/osapi-example.conf"},
		{name: "when it is the AppArmor profile of an application", path: "/etc/apparmor.d/app"},
		{name: "when it is beside the binary", path: "/usr/local/bin/app"},
		{name: "when it is a unit of an application", path: "/etc/systemd/system/app.service"},
		{name: "when it is above a path of osapi", path: "/etc"},
		{name: "when it is the root", path: "/"},
		{name: "when it is relative", path: "etc/osapi"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, validation.OsapiPath(tc.path))
		})
	}
}

func (s *OwnpathPublicTestSuite) TestAboveOsapiPath() {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "when it is the root", path: "/", want: true},
		{name: "when it is the directory of the binary", path: "/usr/local/bin", want: true},
		{name: "when it is above the state", path: "/var/lib", want: true},
		{name: "when it is the directory of the units", path: "/etc/systemd/system", want: true},
		{name: "when it is not clean", path: "/usr/local/bin/", want: true},
		{name: "when it is a path of osapi", path: "/etc/osapi"},
		{name: "when only the start of its name is the same", path: "/usr/local/b"},
		{name: "when it holds drop-ins", path: "/etc/systemd/system/app.service.d"},
		{name: "when it is of an application", path: "/usr/local/share/app"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, validation.AboveOsapiPath(tc.path))
		})
	}
}

func (s *OwnpathPublicTestSuite) TestInProcess() {
	tests := []struct {
		name string
		ctx  context.Context
		in   any
		tag  string
		want string
	}{
		{
			name: "when a request names a path of osapi, it is refused",
			ctx:  context.Background(), in: "/etc/osapi/osapi.yaml", tag: "not_osapi_path",
			want: `"/etc/osapi/osapi.yaml" is a path of osapi, which osapi install and ` +
				"the service behavior change (rule not_osapi_path)",
		},
		{
			name: "when a request names another path, it passes",
			ctx:  context.Background(), in: "/etc/app.conf", tag: "not_osapi_path",
		},
		{
			name: "when a call in the process names a path of osapi, it passes",
			ctx:  validation.InProcess(context.Background()),
			in:   "/etc/osapi/osapi.yaml", tag: "not_osapi_path",
		},
		{
			name: "when a request gives an enabled list without install, it is refused",
			ctx:  context.Background(), in: []string{"sysctl"}, tag: "has_install",
			want: "add install to the list: without it, the host takes no later update " +
				"(rule has_install)",
		},
		{
			name: "when a request gives an enabled list with install, it passes",
			ctx:  context.Background(), in: []string{"sysctl", "install"}, tag: "has_install",
		},
		{
			name: "when a request gives an empty enabled list, it passes",
			ctx:  context.Background(), in: []string{}, tag: "has_install",
		},
		{
			name: "when a request gives a unit file in osapi.slice, it is refused",
			ctx:  context.Background(), in: "[Service]\nSlice=osapi.slice\n", tag: "no_osapi_slice",
			want: "names Slice=osapi.slice: a unit that osapi deploys runs outside osapi.slice " +
				"and the slices whose names start with osapi-, which only osapi install writes, " +
				"and names no specifier, which can expand to one (rule no_osapi_slice)",
		},
		{
			name: "when a request gives a unit file with a specifier in Slice=, it is refused",
			ctx:  context.Background(), in: "[Service]\nSlice=%p.slice\n", tag: "no_osapi_slice",
			want: "names Slice=%p.slice: a unit that osapi deploys runs outside osapi.slice " +
				"and the slices whose names start with osapi-, which only osapi install writes, " +
				"and names no specifier, which can expand to one (rule no_osapi_slice)",
		},
		{
			name: "when a request gives a unit file in a slice of its own, it passes",
			ctx:  context.Background(), in: "[Service]\nSlice=app.slice\n", tag: "no_osapi_slice",
		},
		{
			name: "when a call in the process gives a unit file in osapi.slice, it passes",
			ctx:  validation.InProcess(context.Background()),
			in:   "[Service]\nSlice=osapi.slice\n", tag: "no_osapi_slice",
		},
		{
			name: "when a call in the process gives an enabled list without install, it passes",
			ctx:  validation.InProcess(context.Background()), in: []string{"sysctl"},
			tag: "has_install",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := validation.Var(tc.ctx, tc.in, tc.tag)

			s.Equal(tc.want == "", ok)
			s.Equal(tc.want, got)
		})
	}
}

func TestOwnpathPublicTestSuite(t *testing.T) {
	suite.Run(t, new(OwnpathPublicTestSuite))
}

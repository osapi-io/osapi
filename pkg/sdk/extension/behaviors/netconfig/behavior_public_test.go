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

package netconfig_test

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type BehaviorPublicTestSuite struct {
	suite.Suite
}

func (s *BehaviorPublicTestSuite) TestBehavior() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			// The writes of dns, interface and route take the rule, and their
			// spec takes its pattern.
			name: "the rescue_after rule gives a spec the pattern of a duration",
			validateFunc: func() {
				type delayed struct {
					RescueAfter string `json:"rescue_after" validate:"omitempty,rescue_after"`
				}
				sch, err := behavior.SchemaFor(reflect.TypeFor[delayed]())
				s.Require().NoError(err)
				s.True(
					regexp.MustCompile(sch.Properties["rescue_after"].Pattern).MatchString("90s"),
				)
			},
		},
		{
			// ip link delete needs CAP_NET_ADMIN in its transient unit, else
			// the kernel refuses it.
			name: "ip link delete runs with CAP_NET_ADMIN",
			validateFunc: func() {
				for _, c := range behavior.Lookup(netconfig.Behavior.Name()).EachRootCall() {
					if strings.HasPrefix(c.String(), "ip link delete ") {
						s.Contains(c.Caps, "CAP_NET_ADMIN")

						return
					}
				}
				s.Fail("netconfig has no root call ip link delete")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestExamples runs every example and refusal on a fake host with each
// platform's provider, through the methods, and checks what each changes.
func (s *BehaviorPublicTestSuite) TestExamples() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each example holds on each platform",
			validateFunc: func() {
				extensiontest.Check(s.T(), netconfig.Behavior)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestRescues: the rescue of each platform runs the commands of netplan or
// of NetworkManager that the definition declares, and nothing that a
// snapshot names.
func (s *BehaviorPublicTestSuite) TestRescues() {
	tests := []struct {
		name         string
		validateFunc func(debian behavior.Rescue, linux behavior.Rescue)
	}{
		{
			name: "when netplan rescues a change, it applies and checks the tree",
			validateFunc: func(debian behavior.Rescue, _ behavior.Rescue) {
				s.Equal(netconfig.NetplanDir, debian.ConfigDir)
				s.Equal([]string{"netplan", "apply", "--state", "/s"}, debian.Command("/s"))
				s.Equal([]string{"netplan", "generate", "--root-dir", "/r"}, debian.Check("/r"))
			},
		},
		{
			name: "when NetworkManager rescues a change, it loads and activates each profile",
			validateFunc: func(_ behavior.Rescue, linux behavior.Rescue) {
				s.True(linux.Checkpoint)
				path := netconfig.NetworkManagerDir + "/osapi-eth0.nmconnection"
				s.Equal([]string{"nmcli", "connection", "load", path}, linux.Load(path))
				s.Equal([]string{"nmcli", "connection", "up", "id", "osapi-eth0"}, linux.Up(path))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := behavior.Lookup(netconfig.Behavior.Name()).Rescuers
			tc.validateFunc(r[behavior.PlatformDebian], r[behavior.PlatformLinux])
		})
	}
}

// TestRootCalls holds the shapes of the calls of the rescue and the check:
// each takes the unit of a job, and only that unit.
func (s *BehaviorPublicTestSuite) TestRootCalls() {
	const job = "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"
	tests := []struct {
		name string
		call string
		args []string
		want bool
	}{
		{
			name: "when the rescue starts the unit of a job, the shape takes it",
			call: "rescue-start",
			args: []string{"start", rescue.Unit(job)},
			want: true,
		},
		{
			name: "when the rescue stops the unit of a job, the shape takes it",
			call: "rescue-stop",
			args: []string{"stop", rescue.Unit(job)},
			want: true,
		},
		{
			name: "when the check starts the unit of a job, the shape takes it",
			call: "check",
			args: []string{"start", rescue.CheckUnit(job)},
			want: true,
		},
		{
			name: "when the rescue starts the check unit, the shape refuses it",
			call: "rescue-start",
			args: []string{"start", rescue.CheckUnit(job)},
		},
		{
			name: "when the check starts the rescue unit, the shape refuses it",
			call: "check",
			args: []string{"start", rescue.Unit(job)},
		},
		{
			name: "when the job is in uppercase, the shape refuses it",
			call: "rescue-start",
			args: []string{"start", "osapi-rescue@9A5C3E2F-7B1D-4C8E-A0F6-2D4B8E1C7A35.service"},
		},
		{
			name: "when the job has a wrong length, the shape refuses it",
			call: "rescue-stop",
			args: []string{"stop", "osapi-rescue@9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a3.service"},
		},
		{
			name: "when the call has an extra argument, the shape refuses it",
			call: "check",
			args: []string{"start", rescue.CheckUnit(job), "--no-block"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var call *behavior.RootCall
			for _, c := range behavior.Lookup(netconfig.Behavior.Name()).RootCalls {
				if c.Name == tc.call {
					call = c
				}
			}
			s.Require().NotNil(call)
			s.Equal("systemctl", call.Program)
			s.Equal(tc.want, call.Matches(tc.args))
		})
	}
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}

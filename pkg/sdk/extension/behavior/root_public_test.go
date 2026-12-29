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

package behavior_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/securitypolicy"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

type RootPublicTestSuite struct {
	suite.Suite
}

func (s *RootPublicTestSuite) TestRoot() {
	tests := []struct {
		name         string
		opts         []behavior.Option
		validateFunc func(def *internalbehavior.Behavior)
	}{
		{
			name: "when each method can run a call as root, it has each declaration",
			opts: []behavior.Option{behavior.Root("netplan", "apply",
				behavior.Arg(behavior.Lit("osapi-"), behavior.Class("[a-z]", 1, 8))).
				Named("apply").
				As("chrony").
				Reads("/etc/netplan/*").
				Writes("/run/netplan/*").
				Needs("CAP_NET_ADMIN").
				MaxRuntime(time.Minute).
				Stdin().
				Relaxes(behavior.ProtectKernelTunables).
				RootEquivalent()},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Require().Len(def.RootCalls, 1)
				c := def.RootCalls[0]
				s.Equal("netplan", c.Program)
				s.Equal([]internalbehavior.RootArg{
					internalbehavior.Arg(internalbehavior.Lit("apply")),
					internalbehavior.Arg(internalbehavior.Lit("osapi-"),
						internalbehavior.Class("[a-z]", 1, 8)),
				}, c.Args)
				s.Equal("apply", c.Name)
				s.Equal("chrony", c.User)
				s.Equal([]string{"/etc/netplan/*"}, c.ReadPaths)
				s.Equal([]string{"/run/netplan/*"}, c.WritePaths)
				s.Equal([]string{"CAP_NET_ADMIN"}, c.Caps)
				s.Equal(time.Minute, c.Runtime)
				s.True(c.ReadsStdin)
				s.Equal([]internalbehavior.Relax{internalbehavior.ProtectKernelTunables}, c.Relaxed)
				s.True(c.RootEq)
			},
		},
		{
			name: "when a call writes nothing itself",
			opts: []behavior.Option{behavior.Root("systemctl", "daemon-reload").WritesNothing()},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Require().Len(def.RootCalls, 1)
				s.True(def.RootCalls[0].NoWrites)
				s.Empty(def.RootCalls[0].WritePaths)
			},
		},
		{
			name: "when the policy is made, the call of the extension gets its domain and profile",
			opts: []behavior.Option{
				behavior.Root("rsync", "-a").Writes("/srv/backup/*").Needs("CAP_CHOWN"),
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				defs := []*internalbehavior.Behavior{def}
				module, err := securitypolicy.SELinux(defs, nil, securitypolicy.Agent{})
				s.Require().NoError(err)
				s.Contains(module, "(type osapi_call_acme_options_rsync_t)")
				s.Contains(
					module,
					"(allow osapi_call_acme_options_rsync_t self (capability (chown)))",
				)
				profile, err := securitypolicy.AppArmor(defs, nil, securitypolicy.Agent{})
				s.Require().NoError(err)
				s.Contains(
					profile,
					"profile osapi-call-acme.options-rsync flags=(attach_disconnected) {",
				)
				s.Contains(profile, "  /srv/backup/*{,/**} rwk,")
			},
		},
		{
			name: "when a call is for one platform",
			opts: []behavior.Option{behavior.RootOnPlatform(behavior.PlatformDebian,
				"update-ca-certificates")},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Require().Len(def.RootCalls, 1)
				s.Equal(internalbehavior.PlatformDebian, def.RootCalls[0].Platform)
				s.Equal("update-ca-certificates", def.RootCalls[0].Program)
			},
		},
		{
			name: "when one method runs the call",
			opts: []behavior.Option{
				behavior.Write("update", set).RootCall(behavior.Root("systemctl", "daemon-reload")),
			},
			validateFunc: func(def *internalbehavior.Behavior) {
				s.Empty(def.RootCalls)
				s.Require().Len(def.Methods[0].RootCalls, 1)
				s.Equal("systemctl", def.Methods[0].RootCalls[0].Program)
				s.Equal("update", def.Methods[0].RootCalls[0].Method)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			internalbehavior.Reset()
			defer internalbehavior.Reset()
			tc.validateFunc(defOf(tc.opts...))
		})
	}
}

func TestRootPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RootPublicTestSuite))
}

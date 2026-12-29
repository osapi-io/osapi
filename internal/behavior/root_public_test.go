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
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

type RootPublicTestSuite struct {
	suite.Suite
}

func TestRootPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RootPublicTestSuite))
}

// unit is the argument of a unit instance: a prefix, a UUID and a suffix.
var unit = behavior.Arg(
	behavior.Lit("osapi-rescue@"), behavior.Class("[0-9a-f]", 8),
	behavior.Lit("-"), behavior.Class("[0-9a-f]", 4),
	behavior.Lit(".service"),
)

// rootBehavior is a behavior with the calls opts, served on debian.
func rootBehavior(
	opts ...behavior.Option,
) *behavior.Behavior {
	return behavior.Define("probe", "Probe", append([]behavior.Option{
		behavior.Node, onDebian,
		behavior.Write("update", set).Describe("Set").AdminOnly(),
	}, opts...)...)
}

func (s *RootPublicTestSuite) TestMatches() {
	tests := []struct {
		name string
		call *behavior.RootCall
		args []string
		want bool
	}{
		{
			name: "when the literals match",
			call: behavior.Root("netplan", "apply"),
			args: []string{"apply"},
			want: true,
		},
		{
			name: "when a literal differs",
			call: behavior.Root("netplan", "apply"),
			args: []string{"apply2"},
		},
		{
			name: "when there is an extra argument",
			call: behavior.Root("netplan", "apply"),
			args: []string{"apply", "x"},
		},
		{
			name: "when NoArgs has no argument",
			call: behavior.Root("update-ca-trust", behavior.NoArgs),
			want: true,
		},
		{
			name: "when NoArgs has an argument",
			call: behavior.Root("update-ca-trust", behavior.NoArgs),
			args: []string{"x"},
		},
		{
			name: "when the call declares no shape",
			call: behavior.Root("netplan"),
			args: []string{"apply"},
		},
		{
			name: "when a value of OneOf matches",
			call: behavior.Root("shutdown", behavior.OneOf("-r", "-h"), "now"),
			args: []string{"-h", "now"},
			want: true,
		},
		{
			name: "when no value of OneOf matches",
			call: behavior.Root("shutdown", behavior.OneOf("-r", "-h"), "now"),
			args: []string{"-k", "now"},
		},
		{
			name: "when the segments match",
			call: behavior.Root("systemctl", "start", unit),
			args: []string{"start", "osapi-rescue@0123abcd-ef01.service"},
			want: true,
		},
		{
			name: "when a class is too long",
			call: behavior.Root("ip", behavior.Class("[a-z]", 1, 2)),
			args: []string{"abc"},
		},
		{
			name: "when a literal holds a character that a pattern reads",
			call: behavior.Root("ip", "a.b"),
			args: []string{"axb"},
		},
		{
			name: "when a class matches only a part",
			call: behavior.Root("ip", behavior.Class("[a-z]", 1, 8)),
			args: []string{"abc;x"},
		},
		{
			name: "when a class with a dash matches the dash",
			call: behavior.Root("ip", behavior.Class("[a-z0-9-_]", 1, 8)),
			args: []string{"a-_9"},
			want: true,
		},
		{
			name: "when a class with a dash before _ meets a colon",
			call: behavior.Root("ip", behavior.Class("[a-z0-9-_]", 1, 8)),
			args: []string{":"},
		},
		{
			name: "when a class with a dash before _ meets an upper case letter",
			call: behavior.Root("ip", behavior.Class("[a-z0-9-_]", 1, 8)),
			args: []string{"A"},
		},
		{
			name: "when a class with a dash between ranges meets a character between them",
			call: behavior.Root("ip", behavior.Class("[a-c-e]", 1, 8)),
			args: []string{"d"},
		},
		{
			name: "when a class with a dash between ranges matches its ends",
			call: behavior.Root("ip", behavior.Class("[a-c-e]", 1, 8)),
			args: []string{"c-e"},
			want: true,
		},
		{
			name: "when a class does not expand",
			call: behavior.Root("ip", behavior.Class("[z-a]", 1)),
			args: []string{"a"},
		},
		{
			name: "when an argument is empty",
			call: behavior.Root("ip", behavior.Arg()),
			args: []string{"x"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.call.Matches(tc.args))
		})
	}
}

func (s *RootPublicTestSuite) TestRootCallsOn() {
	withProviders := behavior.Define("certificate", "CAs", behavior.Node, onDebian,
		behavior.Platform(behavior.PlatformLinux, func(host.Host) (testProvider, error) {
			return testProvider{}, nil
		}),
		behavior.RootOnPlatform(behavior.PlatformDebian, "update-ca-certificates", behavior.NoArgs),
		behavior.RootOnPlatform(behavior.PlatformLinux, "update-ca-trust", behavior.NoArgs),
		behavior.Write("update", set).Describe("Set").On(behavior.PlatformDebian).
			Root("netplan", "apply"),
	)
	noProviders := behavior.Define("x", "X", behavior.Node,
		behavior.RootOnPlatform(behavior.PlatformSUSE, "update-ca-certificates", behavior.NoArgs))
	tests := []struct {
		name     string
		b        *behavior.Behavior
		platform behavior.PlatformName
		want     []string
	}{
		{
			name:     "when the platform has its own calls and a method's",
			b:        withProviders,
			platform: behavior.PlatformDebian,
			want:     []string{"update-ca-certificates", "netplan"},
		},
		{
			name:     "when the platform falls back to linux",
			b:        withProviders,
			platform: "rhel",
			want:     []string{"update-ca-trust"},
		},
		{
			name: "when the platform is empty, it is each platform",
			b:    withProviders,
			want: []string{"update-ca-certificates", "update-ca-trust", "netplan"},
		},
		{
			name:     "when the behavior has no provider and the platform declares a call",
			b:        noProviders,
			platform: behavior.PlatformSUSE,
			want:     []string{"update-ca-certificates"},
		},
		{
			name:     "when the behavior has no provider and the platform declares none",
			b:        noProviders,
			platform: behavior.PlatformDebian,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, c := range tc.b.RootCallsOn(tc.platform) {
				got = append(got, c.Program)
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *RootPublicTestSuite) TestString() {
	tests := []struct {
		name string
		call *behavior.RootCall
		want string
	}{
		{
			name: "when the call has literals",
			call: behavior.Root("netplan", "apply"),
			want: "netplan apply",
		},
		{
			name: "when the call is NoArgs",
			call: behavior.Root("update-ca-trust", behavior.NoArgs),
			want: `update-ca-trust ""`,
		},
		{
			name: "when the call has no shape",
			call: behavior.Root("netplan"),
			want: "netplan (no shape)",
		},
		{
			name: "when a class has one length",
			call: behavior.Root("ip", behavior.Class("[a-z]", 1)),
			want: "ip [a-z]{1}",
		},
		{
			name: "when a class has a range of lengths",
			call: behavior.Root("ip", behavior.Class("[a-z]", 1, 3)),
			want: "ip [a-z]{1,3}",
		},
		{
			name: "when the call has OneOf",
			call: behavior.Root("shutdown", behavior.OneOf("-r", "-h"), "now"),
			want: "shutdown (-r|-h) now",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.call.String())
		})
	}
}

func (s *RootPublicTestSuite) TestRoot() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the call reads a path",
			validateFunc: func() {
				s.Equal([]string{"/x"}, behavior.Root("x", behavior.NoArgs).Reads("/x").ReadPaths)
			},
		},
		{
			name: "when the call reads its standard input",
			validateFunc: func() {
				s.True(behavior.Root("x", behavior.NoArgs).Stdin().ReadsStdin)
			},
		},
		{
			name: "when a behavior names two calls, each keeps its words",
			validateFunc: func() {
				b := behavior.Define("sysctl", "Kernel parameters", behavior.Node,
					behavior.Root("sysctl", "--system"), behavior.Root("modprobe", "-r", "dummy"),
				)
				s.Require().Len(b.RootCalls, 2)
				s.Equal("sysctl --system", b.RootCalls[0].String())
				s.Equal("modprobe -r dummy", b.RootCalls[1].String())
			},
		},
		{
			name: "when the call sets its runtime",
			validateFunc: func() {
				s.Equal(time.Minute,
					behavior.Root("x", behavior.NoArgs).MaxRuntime(time.Minute).Runtime)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *RootPublicTestSuite) TestRuntimeOf() {
	tests := []struct {
		name string
		in   time.Duration
		want time.Duration
	}{
		{name: "when the runtime is zero, it is the default of 5 minutes", want: 5 * time.Minute},
		{name: "when the runtime is set", in: time.Second, want: time.Second},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.RuntimeOf(tc.in))
		})
	}
}

func (s *RootPublicTestSuite) TestMethodRoot() {
	tests := []struct {
		name         string
		validateFunc func(calls []*behavior.RootCall)
	}{
		{
			name: "when a method declares calls, each call names the method",
			validateFunc: func(calls []*behavior.RootCall) {
				s.Require().Len(calls, 2)
				s.Equal("update", calls[0].Method)
				s.Equal("update", calls[1].Method)
			},
		},
		{
			name: "when a method declares a RootCall, it keeps its marks",
			validateFunc: func(calls []*behavior.RootCall) {
				s.True(calls[1].RootEq)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Define("hostname", "Hostname", behavior.Node, onDebian,
				behavior.Write("update", set).Describe("Set").
					Root("hostnamectl", "set-hostname", behavior.Class("[a-z]", 1)).
					RootCall(behavior.Root("docker", "ps").RootEquivalent()),
			)
			tc.validateFunc(b.RootCallsOn(""))
		})
	}
}

func (s *RootPublicTestSuite) TestProblems() {
	tests := []struct {
		name string
		b    *behavior.Behavior
		want []string
	}{
		{
			name: "when each call keeps the rule",
			b: rootBehavior(
				behavior.Root("netplan", "apply").WritesNothing(),
				behavior.Root("systemctl", "start", unit).WritesNothing(),
				behavior.Root("ip", "link", "delete", behavior.Arg(
					behavior.Class("[a-z]", 1), behavior.Class("[a-z0-9.-]", 0, 14))).
					WritesNothing(),
				behavior.Root("shutdown", behavior.OneOf("-r", "-h"), "now").WritesNothing(),
				behavior.Root("docker", "ps").WritesNothing().RootEquivalent(),
				behavior.Root("update-ca-trust", behavior.NoArgs).
					WritesNothing().
					Reads("/etc/pki/ca-trust"),
			),
		},
		{
			name: "when a call declares no writes, or Writes and WritesNothing",
			b: rootBehavior(
				behavior.Root("netplan", "apply"),
				behavior.Root("netplan", "generate").Writes("/run/netplan/*").WritesNothing(),
			),
			want: []string{
				"netplan: it declares no writes; name each file that it writes itself with " +
					".Writes(paths...), or declare .WritesNothing()",
				"netplan: it declares Writes and WritesNothing; keep one",
			},
		},
		{
			name: "when a call or its behavior relaxes ProtectSystem, it writes each file",
			b: rootBehavior(
				behavior.Root("apt-get", "update").RootEquivalent().
					Relaxes(behavior.ProtectSystem),
			),
		},
		{
			name: "when a call of a method has its shape only, it writes nothing",
			b: behavior.Define("probe", "Probe", behavior.Node, onDebian,
				behavior.Write("update", set).Describe("Set").AdminOnly().
					Root("netplan", "apply")),
		},
		{
			name: "when osapi has no path for the program",
			b:    rootBehavior(behavior.Root("motdctl", "apply").WritesNothing()),
			want: []string{"motdctl: osapi has no path for it; add it to internal/rootpath"},
		},
		{
			name: "when the program is on the denylist",
			b:    rootBehavior(behavior.Root("chown", "root", "/x").WritesNothing()),
			want: []string{"chown: it is on the denylist; run it in a privileged step, " +
				"or mark the call RootEquivalent()"},
		},
		{
			name: "when an argument is not a string, a Segment or a RootArg",
			b:    rootBehavior(behavior.Root("ip", "link", 1).WritesNothing()),
			want: []string{"ip: argument 2 is not a string, a Segment or a RootArg, but int"},
		},
		{
			name: "when the call declares no shape",
			b:    rootBehavior(behavior.Root("netplan").WritesNothing()),
			want: []string{"netplan: it declares no arguments; give the exact shape of its " +
				"arguments, or NoArgs, or run it in a privileged step that builds its arguments"},
		},
		{
			name: "when a call that is RootEquivalent declares no shape",
			b:    rootBehavior(behavior.Root("docker").WritesNothing().RootEquivalent()),
			want: []string{"docker: it declares no arguments; give the exact shape of its " +
				"arguments, or NoArgs, or run it in a privileged step that builds its arguments"},
		},
		{
			name: "when NoArgs is not the whole list",
			b:    rootBehavior(behavior.Root("netplan", "apply", behavior.NoArgs).WritesNothing()),
			want: []string{"netplan: NoArgs is the whole argument list, not argument 2"},
		},
		{
			name: "when an argument is empty",
			b:    rootBehavior(behavior.Root("ip", behavior.Arg()).WritesNothing()),
			want: []string{"ip: argument 1 is empty"},
		},
		{
			name: "when a class is not a bracket class",
			b:    rootBehavior(behavior.Root("ip", behavior.Class("a-z", 1)).WritesNothing()),
			want: []string{
				"ip: argument 1: the class \"a-z\" is not a bracket class such as [0-9a-f]",
			},
		},
		{
			name: "when the first class holds -",
			b:    rootBehavior(behavior.Root("ip", behavior.Class("[a-z-]", 1)).WritesNothing()),
			want: []string{"ip: argument 1 starts with the class [a-z-], which holds -, so " +
				"the argument can be an option"},
		},
		{
			name: "when a class holds $, which systemd expands",
			b:    rootBehavior(behavior.Root("ip", behavior.Class("[a-z$]", 1)).WritesNothing()),
			want: []string{"ip: argument 1: the class [a-z$] holds '$', which an argument " +
				"must not hold"},
		},
		{
			name: "when a class has no length",
			b:    rootBehavior(behavior.Root("ip", behavior.Class("[a-z]", 0)).WritesNothing()),
			want: []string{"ip: argument 1: the class [a-z] needs a length of at least 1, or " +
				"0 after the first segment"},
		},
		{
			name: "when a OneOf has no value, or a value with syntax",
			b: rootBehavior(
				behavior.Root("ip", behavior.OneOf()).WritesNothing(),
				behavior.Root("ip", behavior.OneOf("a\nb")).WritesNothing(),
			),
			want: []string{
				"ip: argument 1: OneOf has no value",
				"ip: argument 1: the literal \"a\\nb\" holds a control character",
			},
		},
		{
			name: "when a literal is not UTF-8",
			b:    rootBehavior(behavior.Root("ip", "a\xff").WritesNothing()),
			want: []string{"ip: argument 1: the literal \"a\\xff\" is not UTF-8"},
		},
		{
			name: "when a literal is empty",
			b:    rootBehavior(behavior.Root("ip", "").WritesNothing()),
			want: []string{"ip: argument 1 has an empty literal"},
		},
		{
			name: "when a declared read path is one that the behavior writes",
			b: rootBehavior(
				behavior.Writes("/usr/local/share/ca-certificates/osapi-*.crt"),
				behavior.Root("update-ca-certificates", behavior.NoArgs).WritesNothing().
					Reads("/usr/local/share/ca-certificates"),
			),
			want: []string{"update-ca-certificates: it reads /usr/local/share/ca-certificates, " +
				"which the behavior writes; root would then read what the agent chose"},
		},
		{
			name: "when a pattern that the behavior writes matches a declared read path",
			b: rootBehavior(
				behavior.Writes("/etc/pki/*/osapi.pem"),
				behavior.Root("update-ca-trust", behavior.NoArgs).WritesNothing().
					Reads("/etc/pki/anchors/osapi.pem"),
			),
			want: []string{"update-ca-trust: it reads /etc/pki/anchors/osapi.pem, " +
				"which the behavior writes; root would then read what the agent chose"},
		},
		{
			name: "when the program has no path on a platform, it has no rule there",
			b: behavior.Define("probe", "Probe", behavior.Node,
				behavior.Write("update", set).Describe("Set").AdminOnly(),
				behavior.Root("netplan", "apply").WritesNothing()),
		},
		{
			name: "when a read runs a program as root",
			b: behavior.Define("probe", "Probe", behavior.Node, onDebian,
				behavior.Read("get", get).Describe("Get").Root("netplan", "apply")),
			want: []string{"a read never runs a program as root; only a write or an action does"},
		},
		{
			name: "when a probe gets past a shape",
			b: rootBehavior(
				behavior.Root("ip", behavior.Class("[a-z/.]", 1, 3)).WritesNothing(),
			),
			want: []string{"ip on debian: the probe parent-path (\"/usr/sbin/ip ../\") " +
				"matches its shape"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, p := range behavior.ValidateBehavior(tc.b) {
				if p.Rule == behavior.RuleRoot {
					got = append(got, p.Message)
				}
			}
			if strings.HasPrefix(tc.name, "when a probe") {
				s.Contains(got, tc.want[0])

				return
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *RootPublicTestSuite) TestExpandClass() {
	tests := []struct {
		set     string
		want    string
		wantErr string
	}{
		{set: "[0-9a-f]", want: "0123456789abcdef"},
		{set: "[aa]", want: "a"},
		{set: "[+--]", want: "+,-"},
		{set: "[ -~]", wantErr: "holds ' '"},
		{set: "[#-%]", wantErr: "holds '$'"},
		{set: "[!a]", wantErr: "is negated"},
		{set: "[^a]", wantErr: "is negated"},
		{set: `[a\]`, wantErr: "holds ], [ or \\"},
		{set: "[z-a]", wantErr: "is empty"},
		{set: "[a]b", wantErr: "is not a bracket class"},
	}
	for _, tc := range tests {
		s.Run(tc.set, func() {
			got, err := behavior.ExpandClass(tc.set)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *RootPublicTestSuite) TestProbes() {
	oneOf := behavior.Root("shutdown", behavior.OneOf("-r", "-h"), "now", "zz")
	joined := behavior.Root("ip", behavior.Arg(behavior.OneOf("b"), behavior.Class("[a-z]", 1)))
	tests := []struct {
		name         string
		call         *behavior.RootCall
		validateFunc func(probes []behavior.Probe)
	}{
		{
			name: "when the call has segments, each kind of probe is there",
			call: behavior.Root("systemctl", "start", unit),
			validateFunc: func(probes []behavior.Probe) {
				names := probeNames(probes)
				for _, name := range []string{
					"real", "extra-argument", "separator", "too-long", "parent-path",
					"literal",
				} {
					s.Contains(names, name)
				}
				s.True(probes[0].Permit)
				s.Equal([]string{"start", "osapi-rescue@00000000-0000.service"}, probes[0].Args)
			},
		},
		{
			name: "when the call has a class, an option is probed",
			call: behavior.Root("ip", behavior.Class("[a-z]", 1)),
			validateFunc: func(probes []behavior.Probe) {
				s.Contains(probeNames(probes), "option")
			},
		},
		{
			name: "when the call has no shape",
			call: behavior.Root("netplan"),
			validateFunc: func(probes []behavior.Probe) {
				s.Nil(probes)
			},
		},
		{
			name: "when the program has no path",
			call: behavior.Root("motdctl", "x"),
			validateFunc: func(probes []behavior.Probe) {
				s.Nil(probes)
			},
		},
		{
			name: "when the call is NoArgs",
			call: behavior.Root("update-ca-trust", behavior.NoArgs),
			validateFunc: func(probes []behavior.Probe) {
				s.Equal([]string{"real", "extra-argument"}, probeNames(probes))
			},
		},
		{
			name: "when the call has OneOf",
			call: oneOf,
			validateFunc: func(probes []behavior.Probe) {
				s.Equal([]string{"-r", "now", "zz"}, probes[0].Args)
				s.Contains(probeArgs(probes), "-r now zy")
			},
		},
		{
			name: "when an argument joins segments",
			call: joined,
			validateFunc: func(probes []behavior.Probe) {
				s.Contains(probeArgs(probes), "baa")
				s.Contains(probeArgs(probes), "ba")
			},
		},
		{
			name: "when a class does not expand",
			call: behavior.Root("ip", behavior.Arg(behavior.Class("[a", 1))),
			validateFunc: func(probes []behavior.Probe) {
				s.Contains(probeArgs(probes), "a")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.call.Probes())
		})
	}
}

// probeNames are the names of probes.
func probeNames(
	probes []behavior.Probe,
) []string {
	out := make([]string, 0, len(probes))
	for _, p := range probes {
		out = append(out, p.Name)
	}

	return out
}

// probeArgs are the arguments of each probe, joined.
func probeArgs(
	probes []behavior.Probe,
) []string {
	out := make([]string, 0, len(probes))
	for _, p := range probes {
		out = append(out, strings.Join(p.Args, " "))
	}

	return out
}

func (s *RootPublicTestSuite) TestDenied() {
	tests := []struct {
		name    string
		program string
		want    bool
	}{
		{name: "when the program is a shell", program: "bash", want: true},
		{name: "when the program is not denied", program: "netplan"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.Denied(tc.program))
		})
	}
}

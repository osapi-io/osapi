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
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

type PlatformPublicTestSuite struct {
	suite.Suite
}

func (s *PlatformPublicTestSuite) TestProvider() {
	// providerPrefersOwnPlatformRow is a case of provider prefers own platform.
	type providerPrefersOwnPlatformRow struct {
		name     string
		platform behavior.PlatformName
		want     testProvider
	}
	providerPrefersOwnPlatform := func(tc providerPrefersOwnPlatformRow) {
		b := behavior.Define("sysctl", "Kernel parameters", behavior.Node,
			behavior.Platform("linux", func(host.Host) (testProvider, error) {
				return testProvider{prefix: "linux"}, nil
			}),
			behavior.Platform("debian", func(host.Host) (testProvider, error) {
				return testProvider{prefix: "debian"}, nil
			}),
		)

		got, err := b.Provider(tc.platform, host.Host{})

		s.Require().NoError(err)
		s.Equal(tc.want, got)
	}

	// providerSudoRow is a case of a program declared with RootOnPlatform holds on each host that its platform's provider serves, and linux does not hold on debian when debian has its own provider.
	type providerSudoRow struct {
		name     string
		platform behavior.PlatformName
		want     []string
	}
	providerSudo := func(tc providerSudoRow) {
		linux := func(host.Host) (testProvider, error) { return testProvider{}, nil }
		b := behavior.Define(
			"certificate",
			"CAs",
			behavior.Node,
			behavior.Platform(behavior.PlatformDebian, linux),
			behavior.Platform(behavior.PlatformLinux, linux),
			behavior.RootOnPlatform(
				behavior.PlatformDebian,
				"update-ca-certificates",
				behavior.NoArgs,
			),
			behavior.RootOnPlatform(behavior.PlatformLinux, "update-ca-trust", behavior.NoArgs),
			behavior.Read("list", get),
		)
		root, _ := b.Programs(tc.platform)
		s.Equal(tc.want, root)
	}

	tests := []struct {
		name     string
		declared behavior.PlatformName
		platform behavior.PlatformName
		host     any
		build    func(host.Host) (testProvider, error)
		want     any
		wantErr  string
		// check, when set, is the whole check of the row.
		check func()
	}{
		{
			name:     "when only linux is declared, a distribution without its own provider gets it",
			declared: "linux",
			platform: "rocky",
			host:     host.Host{Hostname: func() string { return "web-01" }},
			build: func(h host.Host) (testProvider, error) {
				return testProvider{prefix: h.Name()}, nil
			},
			want: testProvider{prefix: "web-01"},
		},
		{
			name:     "when only linux is declared, darwin gets none",
			declared: "linux",
			platform: "darwin",
			host:     host.Host{},
			build: func(host.Host) (testProvider, error) {
				return testProvider{}, nil
			},
		},
		{
			name:     "when the platform is declared, its builder gets the host",
			platform: "debian",
			host:     host.Host{Hostname: func() string { return "web-01" }},
			build: func(h host.Host) (testProvider, error) {
				return testProvider{prefix: h.Name()}, nil
			},
			want: testProvider{prefix: "web-01"},
		},
		{
			name:     "when the platform is not declared",
			platform: "fedora",
			host:     host.Host{},
			build: func(host.Host) (testProvider, error) {
				return testProvider{}, nil
			},
		},
		{
			name:     "when the builder fails",
			platform: "debian",
			host:     host.Host{},
			build: func(host.Host) (testProvider, error) {
				return testProvider{}, errors.New("no socket")
			},
			wantErr: "sysctl provider on debian: no socket",
		},
		{
			name:     "when the host is not the type the builder takes",
			platform: "debian",
			host:     "not a host",
			build: func(host.Host) (testProvider, error) {
				return testProvider{}, nil
			},
			wantErr: "the builder takes a host.Host, not a string",
		},
		{
			name:     "when the host is debian",
			platform: "debian",
			want:     testProvider{prefix: "debian"},
			check: func() {
				providerPrefersOwnPlatform(providerPrefersOwnPlatformRow{
					name:     "when the host is debian",
					platform: "debian",
					want:     testProvider{prefix: "debian"},
				})
			},
		},
		{
			name: "when the host is another distribution",
			check: func() {
				providerPrefersOwnPlatform(providerPrefersOwnPlatformRow{
					name:     "when the host is another distribution",
					platform: "fedora",
					want:     testProvider{prefix: "linux"},
				})
			},
		},
		{
			name: "when the platform has its own provider",
			check: func() {
				providerSudo(providerSudoRow{
					name:     "when the platform has its own provider",
					platform: "debian",
					want:     []string{"update-ca-certificates"},
				})
			},
		},
		{
			name: "when the linux provider serves the platform",
			check: func() {
				providerSudo(providerSudoRow{
					name:     "when the linux provider serves the platform",
					platform: "rhel",
					want:     []string{"update-ca-trust"},
				})
			},
		},
		{
			name: "when the platform is empty",
			check: func() {
				providerSudo(providerSudoRow{
					name: "when the platform is empty",
					want: []string{"update-ca-certificates", "update-ca-trust"},
				})
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.check != nil {
				tc.check()

				return
			}
			declared := tc.declared
			if declared == "" {
				declared = "debian"
			}
			b := behavior.Define("sysctl", "Kernel parameters", behavior.Node,
				behavior.Platform(declared, tc.build),
			)

			got, err := b.Provider(tc.platform, tc.host)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

// TestProviderPrefersOwnPlatform: a distribution with a provider of its own
// gets it, not the linux one.
func (s *PlatformPublicTestSuite) TestExampleRunsOn() {
	provider := func(host.Host) (testProvider, error) { return testProvider{}, nil }
	both := []behavior.Option{
		behavior.Platform(behavior.PlatformDebian, provider),
		behavior.Platform(behavior.PlatformLinux, provider),
	}
	linuxOnly := []behavior.Option{behavior.Platform(behavior.PlatformLinux, provider)}
	debianOnly := []behavior.Option{behavior.Platform(behavior.PlatformDebian, provider)}

	tests := []struct {
		name     string
		opts     []behavior.Option
		on       []behavior.PlatformName
		platform behavior.PlatformName
		want     bool
	}{
		{
			name:     "when the example names no platform, it runs where a provider is",
			opts:     linuxOnly,
			platform: behavior.PlatformDebian,
			want:     true,
		},
		{
			name:     "when the behavior has no provider for the host, it does not run",
			opts:     debianOnly,
			platform: behavior.PlatformSUSE,
		},
		{
			name:     "when a linux example meets a host that gets the linux provider, it runs",
			opts:     linuxOnly,
			on:       []behavior.PlatformName{behavior.PlatformLinux},
			platform: behavior.PlatformDebian,
			want:     true,
		},
		{
			name:     "when a linux example meets a host with a provider of its own, it does not run",
			opts:     both,
			on:       []behavior.PlatformName{behavior.PlatformLinux},
			platform: behavior.PlatformDebian,
		},
		{
			name:     "when a linux example meets a family with no platform, it runs",
			opts:     both,
			on:       []behavior.PlatformName{behavior.PlatformLinux},
			platform: "fedora",
			want:     true,
		},
		{
			name:     "when a debian example meets a fedora host, it does not run",
			opts:     both,
			on:       []behavior.PlatformName{behavior.PlatformDebian},
			platform: "fedora",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Define("x", "X", append([]behavior.Option{behavior.Node}, tc.opts...)...)
			ex := behavior.Example{Platforms: tc.on}
			s.Equal(tc.want, b.ExampleRunsOn(ex, tc.platform))
		})
	}
}

func (s *PlatformPublicTestSuite) TestOn() {
	linux := func(host.Host) (testProvider, error) { return testProvider{}, nil }
	tests := []struct {
		name       string
		on         []behavior.PlatformName
		platforms  []behavior.PlatformName
		host       behavior.PlatformName
		wantRuns   bool
		serves     behavior.PlatformName
		wantServes bool
		// wantOnHost is RunsOnHost: a provider for the host, and RunsOn.
		wantOnHost bool
	}{
		{
			name: "when the method names no platform", platforms: []behavior.PlatformName{"linux"},
			host: "fedora", wantRuns: true, serves: "linux", wantServes: true, wantOnHost: true,
		},
		{
			name: "when the host is the platform On names", on: []behavior.PlatformName{"debian"},
			platforms: []behavior.PlatformName{"linux"}, host: "debian", wantRuns: true,
			serves: "linux", wantServes: true, wantOnHost: true,
		},
		{
			name: "when the host is another distribution", on: []behavior.PlatformName{"debian"},
			platforms: []behavior.PlatformName{"linux"}, host: "fedora", wantRuns: false,
			serves: "suse", wantServes: false,
		},
		{
			name:       "when On names linux and the host is a distribution",
			on:         []behavior.PlatformName{"linux"},
			platforms:  []behavior.PlatformName{"linux", "suse"},
			host:       "fedora",
			wantRuns:   true,
			serves:     "suse",
			wantServes: false,
			wantOnHost: true,
		},
		{
			name:       "when only linux is declared and the host is darwin",
			platforms:  []behavior.PlatformName{"linux"},
			host:       "darwin",
			wantRuns:   true,
			serves:     "linux",
			wantServes: true,
			wantOnHost: false,
		},
		{
			name:       "when On names a platform with no provider",
			on:         []behavior.PlatformName{"suse"},
			platforms:  []behavior.PlatformName{"debian"},
			host:       "suse",
			wantRuns:   true,
			serves:     "debian",
			wantServes: false,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			opts := []behavior.Option{behavior.Node, behavior.Read("get", get).On(tc.on...)}
			for _, p := range tc.platforms {
				opts = append(opts, behavior.Platform(p, linux))
			}
			b := behavior.Define("sysctl", "Kernel parameters", opts...)

			s.Equal(tc.wantRuns, b.Methods[0].RunsOn(tc.host))
			s.Equal(tc.wantServes, b.Serves(b.Methods[0], tc.serves))
			s.Equal(tc.wantOnHost, b.RunsOnHost(b.Methods[0], tc.host))
		})
	}
}

// TestPrograms: the programs of b on a platform. A program of a platform's
// provider holds only on the hosts that provider serves, so a Debian host
// with its own provider does not need the dnf of the linux one.
func (s *PlatformPublicTestSuite) TestPrograms() {
	newP := func(host.Host) (testProvider, error) { return testProvider{}, nil }
	hostname := behavior.Define(
		"hostname",
		"Hostname",
		behavior.Node,
		behavior.Root("tee", "/etc/motd").RootEquivalent(),
		behavior.Runs("sysctl"),
		behavior.RunsOnPlatform(behavior.PlatformDebian, "dpkg-query"),
		behavior.RunsOnPlatform(behavior.PlatformLinux, "lsblk"),
		behavior.RunsIfPresent("zfs"),
		behavior.Read("get", get).Runs("cat"),
		behavior.Write("update", get).
			On("debian").
			Root("hostnamectl", "set-hostname").
			Root("tee", "/etc/motd"),
	)
	updates := behavior.Define(
		"updates",
		"Updates",
		behavior.Node,
		behavior.Platform(behavior.PlatformDebian, newP),
		behavior.Platform(behavior.PlatformLinux, newP),
		behavior.RunsOnPlatform(behavior.PlatformDebian, "apt"),
		behavior.RunsOnPlatform(behavior.PlatformLinux, "dnf"),
		behavior.Read("list", get),
	)
	debianOnly := behavior.Define("updates", "Updates", behavior.Node,
		behavior.Platform(behavior.PlatformDebian, newP),
		behavior.RunsOnPlatform(behavior.PlatformDebian, "apt"),
		behavior.Read("list", get),
	)
	tests := []struct {
		name     string
		b        *behavior.Behavior
		platform behavior.PlatformName
		wantRoot []string
		wantRuns []string
	}{
		{
			name: "when the method runs on the platform", b: hostname, platform: "debian",
			wantRoot: []string{"tee", "hostnamectl"},
			wantRuns: []string{"sysctl", "dpkg-query", "lsblk", "cat"},
		},
		{
			name: "when the method does not run on the platform", b: hostname, platform: "fedora",
			wantRoot: []string{"tee"}, wantRuns: []string{"sysctl", "lsblk", "cat"},
		},
		{
			name:     "when the platform is empty",
			b:        hostname,
			platform: "",
			wantRoot: []string{
				"tee",
				"hostnamectl",
			},
			wantRuns: []string{"sysctl", "dpkg-query", "lsblk", "cat"},
		},
		{
			name:     "when the platform has its own provider",
			b:        updates,
			platform: "debian",
			wantRuns: []string{"apt"},
		},
		{
			name:     "when the platform gets the linux provider",
			b:        updates,
			platform: "fedora",
			wantRuns: []string{"dnf"},
		},
		{
			name:     "when the platform is empty, each provider's programs hold",
			b:        updates,
			platform: "",
			wantRuns: []string{"apt", "dnf"},
		},
		{
			name:     "when no provider serves the platform",
			b:        debianOnly,
			platform: "fedora",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			root, runs := tc.b.Programs(tc.platform)
			s.Equal(tc.wantRoot, root)
			s.Equal(tc.wantRuns, runs)
		})
	}
}

func (s *PlatformPublicTestSuite) TestRuns() {
	tests := []struct {
		name string
		opts []behavior.Option
		want []string
	}{
		{
			name: "each Runs adds its programs, in order",
			opts: []behavior.Option{behavior.Runs("ip"), behavior.Runs("ss", "awk")},
			want: []string{"ip", "ss", "awk"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Define(
				"neighbors",
				"Neighbor table",
				append([]behavior.Option{behavior.Node}, tc.opts...)...)
			s.Equal(tc.want, b.Runs)
		})
	}
}

func (s *PlatformPublicTestSuite) TestReadsFiles() {
	tests := []struct {
		name string
		opts []behavior.Option
		want []string
	}{
		{
			name: "each ReadsFiles adds its paths, in order",
			opts: []behavior.Option{
				behavior.ReadsFiles("/etc/sysctl.conf"),
				behavior.ReadsFiles("/lib/sysctl.d", "/run/sysctl.d"),
			},
			want: []string{"/etc/sysctl.conf", "/lib/sysctl.d", "/run/sysctl.d"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Define(
				"sysctl",
				"Kernel parameters",
				append([]behavior.Option{behavior.Node}, tc.opts...)...)
			s.Equal(tc.want, b.ReadFiles)
		})
	}
}

func TestPlatformPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PlatformPublicTestSuite))
}

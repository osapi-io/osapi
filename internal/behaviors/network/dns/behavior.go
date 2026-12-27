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

// Package dns is the dns behavior: the DNS resolvers of each interface of
// the host.
//
//nolint:goconst // the example data of the definition
package dns

import (
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// resolvedRunning is the runtime directory of systemd-resolved. gohai runs
// resolvectl only when it exists, as it does while resolved runs.
var resolvedRunning = behavior.Exists("/run/systemd/resolve/resolv.conf", "nameserver 127.0.0.53\n")

// The host of the examples: osapi0 has resolvectl's servers and domain. The
// integration test runs the write examples on a CI runner, which makes
// osapi0, a dummy interface, so they never change the runner's own network,
// whose interface is not always eth0.
var linuxHost = []behavior.ExampleOption{
	behavior.Exists("/sys/class/net/osapi0/ifindex", "2"),
	// The profile of osapi0 that osapi made, on NetworkManager.
	behavior.Exists(
		netconfig.KeyfileOf("osapi0"),
		osapi0Keyfile,
	),
	resolvedRunning,
	behavior.Prints("resolvectl dns", "Global:\nLink 2 (osapi0): 1.1.1.1 8.8.8.8\n"),
	behavior.Prints("resolvectl domain", "Global:\nLink 2 (osapi0): example.com\n"),
}

// onDebian and onLinux limit an example to the provider of netconfig on the
// Debian family, which uses netplan, or on the other families, which use
// NetworkManager.
var (
	onDebian = behavior.OnPlatform(behavior.PlatformDebian)
	onLinux  = behavior.OnPlatform(behavior.PlatformLinux)
)

// osapi0Dummy is the config part of osapi0, a dummy that osapi made, and
// osapi0Keyfile its keyfile with that part.
var (
	osapi0Dummy   = &netconfig.Config{Type: "dummy", Addresses: []string{"198.51.100.5/24"}}
	osapi0Keyfile = netconfig.DummyKeyfile("osapi0", osapi0Dummy, nil, nil)
)

// nmWrites is what a write of the profile of osapi0 runs with
// NetworkManager.
var nmWrites = []behavior.ExampleOption{
	onLinux,
	behavior.Ran("nmcli", "connection", "load", netconfig.KeyfileOf("osapi0")),
	behavior.Ran("nmcli", "connection", "up", "id", "osapi-osapi0"),
}

// nmLinks is what nmcli gives for the links of a host with NetworkManager
// and no systemd-resolved: osapi0 has its own server and domain, and eth0 the
// server of DHCP.
const nmLinks = "GENERAL.DEVICE:osapi0\nIP4.DNS[1]:192.0.2.53\nIP4.DOMAIN[1]:corp.example\n" +
	"GENERAL.DEVICE:eth0\nIP4.DNS[1]:192.0.2.1\nGENERAL.DEVICE:lo\n"

// nmHost is a host with NetworkManager and no systemd-resolved, such as
// openSUSE: resolv.conf has the servers of each link, and nmcli the servers
// of each one. osapi0 has a profile of osapi.
var nmHost = []behavior.ExampleOption{
	behavior.Exists("/sys/class/net/osapi0/ifindex", "2"),
	behavior.Exists(
		"/etc/resolv.conf",
		"nameserver 192.0.2.53\nnameserver 192.0.2.1\nsearch corp.example\n",
	),
	behavior.Prints(
		"nmcli -t -f GENERAL.DEVICE,IP4.DNS,IP6.DNS,IP4.DOMAIN,IP6.DOMAIN device show",
		nmLinks,
	),
	behavior.Exists(netconfig.KeyfileOf("osapi0"), osapi0Keyfile),
}

// osapi0File and osapi0YAML are the netplan file that sets osapi0's resolvers.
const (
	osapi0File = netconfig.NetplanDir + "/osapi-dns-osapi0.yaml"
	osapi0YAML = "network:\n  version: 2\n  ethernets:\n    osapi0:\n      nameservers:\n" +
		"        addresses:\n          - 9.9.9.9\n"
)

// Behavior is the DNS resolvers of each interface of the host. gohai reads
// them on every platform; a netplan file of their own sets them on the
// Debian family.
var Behavior = behavior.Register(behavior.Define(
	"dns",
	"The DNS resolvers of each interface of the host",
	behavior.Title("DNS"),
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaNetworking),
	behavior.CLI,
	// The one provider writes through netconfig, which has a provider for
	// debian and for linux. Declared for each, the writes run their examples
	// with each provider of netconfig.
	behavior.Platform(behavior.PlatformDebian, newLinux),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Requires(netconfig.Behavior),
	behavior.UsesSteps(netconfig.Behavior, "write", "remove", rescue.CheckpointStep),
	behavior.UsesCalls(
		netconfig.Behavior,
		"generate",
		"apply",
		"rescue-start",
		"rescue-stop",
		"check",
		"load",
		"up",
	),
	behavior.Runs("ip"),
	// A host with no systemd-resolved, such as openSUSE with NetworkManager
	// or a container, has no resolvectl: gohai reads the links from nmcli
	// there, or only resolv.conf in a container (osapi-io/osapi#1496).
	behavior.RunsIfPresent("resolvectl"),
	behavior.RunsIfPresent("ethtool"),
	behavior.Writes(
		netconfig.NetplanDir+"/osapi-dns-*.yaml",
		netconfig.NetworkManagerDir+"/osapi-*.nmconnection",
	),
	behavior.Read("get", Get).Key("interface_name").
		Describe("Get the DNS resolvers of an interface").
		Explain("Reads the servers and the search domains of the interface: resolvectl, "+
			"or nmcli on a host with NetworkManager and no systemd-resolved, "+
			"with resolv.conf on a host that has no resolvers per interface, "+
			"such as a container.").
		Example("An interface with servers and a domain", GetInput{InterfaceName: "osapi0"},
			Entry{Servers: []string{"1.1.1.1", "8.8.8.8"}, SearchDomains: []string{"example.com"}},
			append(
				[]behavior.ExampleOption{
					behavior.OnPlatform(behavior.PlatformDebian, behavior.PlatformLinux),
					behavior.Live("interface_name", behavior.FactInterface),
				},
				linuxHost...)...,
		).
		Example("A container with no resolvers per interface", GetInput{InterfaceName: "osapi0"},
			Entry{Servers: []string{"192.0.2.2"}, SearchDomains: []string{"svc.local"}},
			behavior.OnPlatform(behavior.PlatformDebian, behavior.PlatformLinux),
			behavior.Exists("/etc/resolv.conf", "nameserver 192.0.2.2\nsearch svc.local\n"),
			behavior.Live("interface_name", behavior.FactInterface),
		).
		Example("An interface on a host with NetworkManager and no systemd-resolved",
			GetInput{InterfaceName: "osapi0"},
			Entry{Servers: []string{"192.0.2.53"}, SearchDomains: []string{"corp.example"}},
			append(slices.Clone(nmHost),
				behavior.OnPlatform(behavior.PlatformDebian, behavior.PlatformLinux),
				behavior.NotLive("it reads the servers that the fake host gives each link"),
			)...,
		).
		Fails("An interface the host does not have", GetInput{InterfaceName: "eth9"}, "not found",
			linuxHost...).
		Fails("An interface name that is not alphanumeric", GetInput{InterfaceName: "osapi0;reboot"},
			"interface_name"),
	behavior.Write("update", Update).AdminOnly().Key("interface_name").
		Describe("Set the DNS resolvers of an interface").
		Explain("Writes a netplan file of the interface's own, "+
			"such as /etc/netplan/osapi-dns-eth0.yaml for eth0, under the netplan definition that "+
			"matches the interface, and applies it. A definition that matches several "+
			"interfaces, such as cloud-init's all for en*, gives each of them the resolvers. An empty list writes "+
			"nothing for that list, so the interface keeps what DHCP gives it. override_dhcp drops the servers and "+
			"domains DHCP gives, and then an empty list keeps the interface's current ones in the file; "+
			"an interface with no resolvers yet starts from none. On the families with NetworkManager, the resolvers go "+
			"in the profile of osapi of the interface, such as osapi-eth0 in "+netconfig.KeyfileOf("eth0")+" for eth0, "+
			"as ipv4.dns, ipv6.dns and ipv4.dns-search, and override_dhcp sets ignore-auto-dns. NetworkManager takes "+
			"no DNS of a family that the profile does not configure: a server of that family is refused, "+
			"and the search domains go on IPv6 when IPv4 has no config. In a container it "+
			"reports skipped.").
		Example("Set the servers of an interface", UpdateInput{InterfaceName: "osapi0", Servers: []string{"9.9.9.9"}},
			Result{InterfaceName: "osapi0", Changed: true},
			append(
				append([]behavior.ExampleOption{
					onDebian,
					behavior.Prints("netplan status --format json", `{"osapi0":{"type":"ethernet","id":"osapi0"}}`),
					behavior.Wrote(osapi0File, osapi0YAML),
					behavior.Ran("netplan", "generate"),
					behavior.Ran("netplan", "apply"),
				}, linuxHost...),
				behavior.Reads(GetInput{InterfaceName: "osapi0"}, Entry{Servers: []string{"9.9.9.9"}}),
			)...,
		).
		Example("Set the search domains, and keep the servers",
			UpdateInput{
				InterfaceName: "osapi0",
				SearchDomains: []string{"corp.example"},
				OverrideDHCP:  true,
			},
			Result{InterfaceName: "osapi0", Changed: true},
			append(
				append([]behavior.ExampleOption{
					onDebian,
					behavior.Prints(
						"netplan status --format json",
						`{"osapi0":{"type":"ethernet","id":"osapi0"}}`,
					),
					behavior.Wrote(
						osapi0File,
						"network:\n  version: 2\n  ethernets:\n    osapi0:\n      nameservers:\n"+
							"        addresses:\n          - 1.1.1.1\n          - 8.8.8.8\n        search:\n          - corp.example\n"+
							"      dhcp4-overrides:\n        use-dns: false\n      dhcp6-overrides:\n        use-dns: false\n",
					),
					behavior.Ran("netplan", "generate"),
					behavior.Ran("netplan", "apply"),
				}, linuxHost...),
				behavior.Reads(GetInput{InterfaceName: "osapi0"}, Entry{SearchDomains: []string{"corp.example"}}),
			)...,
		).
		Example("An interface with no resolvers yet, with DHCP's dropped",
			UpdateInput{InterfaceName: "osapi0", Servers: []string{"9.9.9.9"}, OverrideDHCP: true},
			Result{InterfaceName: "osapi0", Changed: true},
			onDebian,
			behavior.Exists("/sys/class/net/osapi0/ifindex", "2"),
			resolvedRunning,
			behavior.Prints("resolvectl dns", "Global:\nLink 3 (eth1): 1.1.1.1\n"),
			behavior.Prints("resolvectl domain", "Global:\n"),
			behavior.Prints("netplan status --format json", `{"osapi0":{"type":"ethernet","id":"osapi0"}}`),
			behavior.Wrote(osapi0File, "network:\n  version: 2\n  ethernets:\n    osapi0:\n      nameservers:\n"+
				"        addresses:\n          - 9.9.9.9\n"+
				"      dhcp4-overrides:\n        use-dns: false\n      dhcp6-overrides:\n        use-dns: false\n"),
			behavior.Ran("netplan", "generate"),
			behavior.Ran("netplan", "apply"),
			behavior.Reads(GetInput{InterfaceName: "osapi0"}, Entry{Servers: []string{"9.9.9.9"}}),
		).
		Example("Set the servers of an interface, in its profile of NetworkManager",
			UpdateInput{InterfaceName: "osapi0", Servers: []string{"9.9.9.9"}},
			Result{InterfaceName: "osapi0", Changed: true},
			append(
				append(slices.Clone(linuxHost), nmWrites...),
				behavior.Wrote(
					netconfig.KeyfileOf("osapi0"),
					netconfig.DummyKeyfile("osapi0", osapi0Dummy,
						&netconfig.DNS{Servers: []string{"9.9.9.9"}}, nil),
				),
				behavior.NoReadBack("NetworkManager gives systemd-resolved no server of a dummy, "+
					"as on Fedora, so dns get there finds none"),
			)...,
		).
		Example("Drop what DHCP gives on a host with NetworkManager, and keep the server of the one interface",
			UpdateInput{
				InterfaceName: "osapi0",
				SearchDomains: []string{"corp.example"},
				OverrideDHCP:  true,
			},
			Result{InterfaceName: "osapi0", Changed: true},
			append(
				append(slices.Clone(nmHost), nmWrites...),
				behavior.Wrote(netconfig.KeyfileOf("osapi0"), netconfig.DummyKeyfile("osapi0", osapi0Dummy,
					&netconfig.DNS{
						Servers: []string{
							"192.0.2.53",
						},
						SearchDomains: []string{"corp.example"},
						OverrideDHCP:  true,
					}, nil)),
				behavior.NotLive("it keeps the servers that the fake host gives the link"),
			)...,
		).
		Fails("No servers and no search domains", UpdateInput{InterfaceName: "osapi0"},
			"(rule required_without)").
		Fails("An empty list of servers and an empty list of search domains",
			UpdateInput{InterfaceName: "osapi0", Servers: []string{}, SearchDomains: []string{}},
			"servers").
		Fails("An interface the host does not have, to keep the servers of",
			UpdateInput{
				InterfaceName: "eth9",
				SearchDomains: []string{"corp.example"},
			}, "not found",
			append([]behavior.ExampleOption{
				behavior.Prints(
					"netplan status --format json",
					`{"osapi0":{"type":"ethernet","id":"osapi0"}}`,
				),
			}, linuxHost...)...).
		Fails("A server that is not an IP address",
			UpdateInput{InterfaceName: "osapi0", Servers: []string{"one.one"}}, "ip").
		Fails("A search domain that is not a host name",
			UpdateInput{
				InterfaceName: "osapi0",
				SearchDomains: []string{"bad domain"},
			}, "hostname").
		Fails("More than 16 servers",
			UpdateInput{
				InterfaceName: "osapi0",
				Servers:       strings.Split(strings.Repeat("1.1.1.1 ", 17), " ")[:17],
			},
			"servers").
		Fails("More than 16 search domains",
			UpdateInput{
				InterfaceName: "osapi0",
				SearchDomains: strings.Split(strings.Repeat("a.b ", 17), " ")[:17],
			},
			"search_domains").
		Fails("An interface name that is not alphanumeric",
			UpdateInput{
				InterfaceName: "osapi0;reboot",
				Servers:       []string{"9.9.9.9"},
			}, "interface_name").
		Fails("An interface name that is the name of a routes file",
			UpdateInput{
				InterfaceName: "osapi0-routes",
				Servers:       []string{"9.9.9.9"},
			}, "(rule interface_name)").
		Fails("A rescue delay that is not a duration",
			UpdateInput{InterfaceName: "osapi0", Servers: []string{"9.9.9.9"}, RescueAfter: "soon"},
			"rescue_after").
		Fails("A rescue delay under 15s",
			UpdateInput{InterfaceName: "osapi0", Servers: []string{"9.9.9.9"}, RescueAfter: "5s"},
			"(rule rescue_after)"),
	behavior.Write("delete", Delete).AdminOnly().Key("interface_name").
		Describe("Drop the DNS resolvers osapi set on an interface").
		Explain("Removes the interface's netplan file and applies what is left. On the families "+
			"with NetworkManager, drops the resolvers from the profile of osapi of the interface, "+
			"and removes the profile when it has no other part. An interface osapi set nothing on "+
			"does not change.").
		Example("An interface osapi set", DeleteInput{InterfaceName: "osapi0"},
			Result{InterfaceName: "osapi0", Changed: true},
			append(
				slices.Clone(linuxHost),
				onDebian,
				behavior.After(UpdateInput{InterfaceName: "osapi0", Servers: []string{"9.9.9.9"}}),
				behavior.Prints("netplan status --format json", `{"osapi0":{"type":"ethernet","id":"osapi0"}}`),
				behavior.Removed(osapi0File),
				behavior.Ran("netplan", "apply"),
				behavior.ReadsNone(GetInput{InterfaceName: "osapi0"}, Entry{Servers: []string{"9.9.9.9"}}, "servers"),
			)...,
		).
		Example("An interface osapi set, in its profile of NetworkManager", DeleteInput{InterfaceName: "osapi0"},
			Result{InterfaceName: "osapi0", Changed: true},
			append(
				append(slices.Clone(linuxHost), nmWrites...),
				behavior.After(UpdateInput{InterfaceName: "osapi0", Servers: []string{"9.9.9.9"}}),
				behavior.Wrote(netconfig.KeyfileOf("osapi0"), osapi0Keyfile),
				behavior.ReadsNone(GetInput{InterfaceName: "osapi0"}, Entry{Servers: []string{"9.9.9.9"}}, "servers"),
			)...,
		).
		Example("An interface osapi set nothing on", DeleteInput{InterfaceName: "osapi0"},
			Result{InterfaceName: "osapi0"},
			behavior.ReadsNone(GetInput{InterfaceName: "osapi0"}, Entry{Servers: []string{"9.9.9.9"}}, "servers"),
		).
		Fails("An interface name that is not alphanumeric", DeleteInput{InterfaceName: "osapi0;reboot"},
			"interface_name").
		Fails("A rescue delay that is not a duration",
			DeleteInput{InterfaceName: "osapi0", RescueAfter: "soon"}, "rescue_after").
		Fails("A rescue delay under 15s",
			DeleteInput{InterfaceName: "osapi0", RescueAfter: "5s"}, "(rule rescue_after)"),
))

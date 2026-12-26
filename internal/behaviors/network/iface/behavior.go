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

// Package iface is the interface behavior: the network interfaces of the
// host.
//
//nolint:goconst // the example data of the definition
package iface

import (
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/network/netconfig"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/validation/rule"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// macPattern is a MAC address as netplan's macaddress takes it: six octets
// in hex, split by colons.
const macPattern = `^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`

var macRE = pattern.New(macPattern)

// The host of the Linux examples: eth0 has a DHCP address and the default
// route, and lo is left out of a list.
var linuxHost = []behavior.HostOption{
	behavior.OnPlatform(behavior.PlatformDebian, behavior.PlatformLinux),
	behavior.Exists("/sys/class/net/eth0/ifindex", "2"),
	behavior.Exists("/sys/class/net/eth0/mtu", "1500"),
	behavior.Exists("/sys/class/net/eth0/address", "52:54:00:12:34:56"),
	behavior.Exists("/sys/class/net/eth0/flags", "0x1003"),
	behavior.Exists("/sys/class/net/eth0/type", "1"),
	behavior.Exists("/sys/class/net/lo/ifindex", "1"),
	behavior.Exists("/sys/class/net/lo/mtu", "65536"),
	behavior.Exists("/sys/class/net/lo/address", "00:00:00:00:00:00"),
	behavior.Exists("/sys/class/net/lo/flags", "0x9"),
	behavior.Exists("/sys/class/net/lo/type", "772"),
	behavior.Prints("ip -o addr show", "1: lo    inet 127.0.0.1/8 scope host lo\n"+
		"2: eth0    inet 192.0.2.5/24 brd 192.0.2.255 scope global dynamic eth0\n"+
		"2: eth0    inet6 2001:db8::5/64 scope global\n"+
		"2: eth0    inet6 fe80::5054:ff:fe12:3456/64 scope link\n"),
	behavior.Prints("ip -o -4 route show table main",
		"default via 192.0.2.1 dev eth0 proto dhcp src 192.0.2.5 metric 100\n"+
			"192.0.2.0/24 dev eth0 proto kernel scope link src 192.0.2.5\n"),
}

// eth0Entry is eth0 of linuxHost.
var eth0Entry = Entry{
	Name: "eth0", State: "up", MAC: "52:54:00:12:34:56", MTU: 1500,
	IPv4: "192.0.2.5", IPv6: "2001:db8::5",
	Addresses: []string{"192.0.2.5/24", "2001:db8::5/64", "fe80::5054:ff:fe12:3456/64"},
	DHCP4:     true, Primary: true,
}

// osapi0 is the dummy interface of the write examples, and the config osapi
// writes for it. The integration tests run the examples on a live host, so
// no example sets a gateway: a default route through osapi0 would take the
// host's traffic.
const (
	osapi0Status = `{"lo":{"type":"ethernet"}}`
	osapi0File   = netconfig.NetplanDir + "/osapi-osapi0.yaml"
	osapi0YAML   = "network:\n  version: 2\n  dummy-devices:\n    osapi0:\n" +
		"      dhcp4: false\n      dhcp6: false\n" +
		"      addresses:\n        - 198.51.100.5/24\n"
)

// osapi0Static is a dummy interface with a static address.
var osapi0Static = CreateInput{
	Name:      "osapi0",
	Type:      "dummy",
	Addresses: []string{"198.51.100.5/24"},
}

// osapi0Host is a host with the link of osapi0, which netplan status does
// not list until netplan manages it.
var osapi0Host = []behavior.HostOption{
	behavior.Exists("/sys/class/net/osapi0/ifindex", "3"),
	behavior.Exists("/sys/class/net/osapi0/flags", "0x82"),
	behavior.Prints("netplan status --format json", osapi0Status),
}

// onDebian and onLinux limit an example to the provider of netconfig on the
// Debian family, which uses netplan, or on the other families, which use
// NetworkManager.
var (
	onDebian = behavior.OnPlatform(behavior.PlatformDebian)
	onLinux  = behavior.OnPlatform(behavior.PlatformLinux)
)

// nmWrites is what a write of the profile of osapi0 runs with
// NetworkManager.
var nmWrites = []behavior.HostOption{
	onLinux,
	behavior.Ran("nmcli", "connection", "load", netconfig.KeyfileOf("osapi0")),
	behavior.Ran("nmcli", "connection", "up", "id", "osapi-osapi0"),
}

// osapi0Keyfile is the keyfile of osapi0 with config.
func osapi0Keyfile(
	config netconfig.Config,
) string {
	return netconfig.DummyKeyfile("osapi0", &config, nil, nil)
}

// writes is what a write of osapi0's config runs, on a host that does not
// have osapi0 yet: netplan makes it.
var writes = []behavior.HostOption{
	onDebian,
	behavior.Prints("netplan status --format json", osapi0Status),
	behavior.Ran("netplan", "generate"),
	behavior.Ran("netplan", "apply"),
}

// eth1Host is a host with eth1, an interface that netplan does not manage.
var eth1Host = []behavior.HostOption{
	onDebian,
	behavior.Exists("/sys/class/net/eth1/ifindex", "3"),
	behavior.Exists("/sys/class/net/eth1/flags", "0x1003"),
	behavior.Prints("netplan status --format json", osapi0Status),
	behavior.Ran("netplan", "generate"),
	behavior.Ran("netplan", "apply"),
	behavior.NotLive("it configures an interface that the host has"),
}

// refuse adds to a write the refusals of each rule of Config, with as
// making the method's input of a Config.
func refuse(
	m *behavior.Method,
	as func(Config) any,
) *behavior.Method {
	for _, r := range []struct {
		doc   string
		in    Config
		field string
	}{
		{"An address without a prefix", Config{Addresses: []string{"198.51.100.5"}}, "addresses"},
		{"More than 16 addresses", Config{Addresses: seventeen}, "addresses"},
		{"An IPv4 gateway that is not IPv4", Config{Gateway4: "fe80::1"}, "gateway4"},
		{"An IPv6 gateway that is not IPv6", Config{Gateway6: "198.51.100.1"}, "gateway6"},
		{"A rescue delay that is not a duration", Config{RescueAfter: "soon"}, "rescue_after"},
		{"An MTU below 68", Config{MTU: 10}, "mtu"},
		{"An MTU above 9000", Config{MTU: 9001}, "mtu"},
		{"A MAC address netplan does not take", Config{MACAddress: "0000.5e00.5301"}, "mac_address"},
		{"A name that is not an interface name", Config{Name: "eth0;reboot"}, "name"},
		{"A name that is the name of a DNS file", Config{Name: "dns-osapi0"}, "(rule interface_name)"},
		{"A name that is the name of a routes file", Config{Name: "osapi0-routes"}, "(rule interface_name)"},
		{"A type osapi does not know", Config{Type: "vlan"}, "type"},
	} {
		if r.in.Name == "" {
			r.in.Name = "osapi0"
		}
		m = m.Fails(r.doc, as(r.in), r.field)
	}

	return m
}

// seventeen is one address more than a config takes.
var seventeen = strings.Split(strings.Repeat("198.51.100.5/24 ", 17), " ")[:17]

// Behavior is the network interfaces of the host. gohai reads them on every
// platform; a netplan file of osapi's own configures one on the Debian
// family.
var Behavior = behavior.Register(behavior.Define(
	"interface",
	"The network interfaces of the host",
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
		"link-delete",
	),
	behavior.Runs("ip"),
	behavior.RunsIfPresent("ethtool"),
	behavior.Writes(
		netconfig.NetplanDir+"/osapi-*.yaml",
		netconfig.NetworkManagerDir+"/osapi-*.nmconnection",
	),
	behavior.Validator("mac_address", macRE.MatchString,
		func(t rule.Target) { t.Pattern(macPattern) },
		"is not a MAC address of six octets split by colons"),
	behavior.Read("list", List).
		Describe("List the network interfaces of the host").
		Explain("Reads each interface but the loopback, in the order of its index: "+
			"/sys/class/net and ip. dhcp4 is true "+
			"when a route of the interface has proto dhcp, and primary when it has the "+
			"default route.").
		Example("A Linux host", ListInput{}, []Entry{eth0Entry}, linuxHost...),
	behavior.Read("get", Get).Key("name").
		Describe("Get a network interface of the host").
		Explain("Reads the interface as list does.").
		Example("An interface with a DHCP address", GetInput{Name: "eth0"}, eth0Entry,
			append(slices.Clone(linuxHost), behavior.Live("name", behavior.FactInterface))...).
		Fails("An interface the host does not have", GetInput{Name: "eth9"}, "not found",
			linuxHost...).
		Fails("A name that is not an interface name", GetInput{Name: "eth0;reboot"}, "name").
		Fails("A fact the agent does not know", GetInput{Name: "@fact.nonexistent"}, "name"),
	refuse(behavior.Write("create", Create).AdminOnly().Key("name").
		Describe("Configure a network interface").
		Explain("Writes a netplan file of the interface's own, such as "+
			"/etc/netplan/osapi-osapi0.yaml for osapi0, under a netplan definition that "+
			"is the interface's own, and applies it. type is ethernet, the default, or "+
			"dummy. An ethernet is an interface the host has, in the netplan section that "+
			"netplan status gives for it: one the host does not have is not found. A dummy "+
			"goes under dummy-devices, and netplan apply makes it, so the host need not "+
			"have it. dummy-devices needs netplan 0.107 or later. dhcp4 and dhcp6 are "+
			"false unless given, so the interface has only the addresses given. An "+
			"interface that a match defines, such as cloud-init's all for en*, is refused, "+
			"because the config would change each interface the match takes, now and later. "+
			"On the families with NetworkManager, the config goes in a profile of osapi of the "+
			"interface, such as osapi-osapi0 in "+netconfig.KeyfileOf("osapi0")+" for osapi0, "+
			"which nmcli connection load reads and nmcli connection up activates: "+
			"NetworkManager makes a dummy. A bridge, a bond and a VLAN keep the settings of "+
			"their kind. A profile of another type, or a port, is refused. "+
			"An interface osapi already configures does not change: update replaces its "+
			"config. In a container it reports skipped.").
		Example("A dummy interface with a static address", osapi0Static,
			Result{Name: "osapi0", Changed: true},
			append(
				append([]behavior.HostOption{behavior.Wrote(osapi0File, osapi0YAML)}, writes...),
				behavior.Reads(GetInput{Name: "osapi0"}, Entry{Name: "osapi0", Addresses: []string{"198.51.100.5/24"}}),
			)...,
		).
		Example("Each setting",
			CreateInput{
				Name: "osapi0", Type: "dummy", DHCP6: true, Addresses: []string{"2001:db8::5/64"},
				MTU: 9000, MACAddress: "52:54:00:aa:bb:cc",
			},
			Result{Name: "osapi0", Changed: true},
			append(
				append([]behavior.HostOption{
					behavior.Wrote(osapi0File, "network:\n  version: 2\n  dummy-devices:\n    osapi0:\n"+
						"      dhcp4: false\n      dhcp6: true\n"+
						"      addresses:\n        - 2001:db8::5/64\n"+
						"      mtu: 9000\n      macaddress: 52:54:00:aa:bb:cc\n"),
				}, writes...),
				behavior.Reads(GetInput{Name: "osapi0"}, Entry{Name: "osapi0", MTU: 9000, MAC: "52:54:00:aa:bb:cc"}),
			)...,
		).
		Example("A dummy interface with a static address, which NetworkManager makes", osapi0Static,
			Result{Name: "osapi0", Changed: true},
			append(
				slices.Clone(nmWrites),
				behavior.Wrote(netconfig.KeyfileOf("osapi0"), osapi0Keyfile(netconfig.Config{
					Type: "dummy", Addresses: []string{"198.51.100.5/24"},
				})),
				behavior.Reads(GetInput{Name: "osapi0"}, Entry{Name: "osapi0", Addresses: []string{"198.51.100.5/24"}}),
			)...,
		).
		Example("An interface the host has",
			CreateInput{Name: "eth1", DHCP4: true, WakeOnLAN: true},
			Result{Name: "eth1", Changed: true},
			append([]behavior.HostOption{
				behavior.Wrote(netconfig.NetplanDir+"/osapi-eth1.yaml",
					"network:\n  version: 2\n  ethernets:\n    eth1:\n"+
						"      dhcp4: true\n      dhcp6: false\n      wakeonlan: true\n"),
			}, eth1Host...)...).
		Example("An interface osapi already configures", osapi0Static, Result{Name: "osapi0"},
			append(
				slices.Clone(osapi0Host),
				behavior.After(osapi0Static),
				behavior.Reads(GetInput{Name: "osapi0"}, Entry{Name: "osapi0", Addresses: []string{"198.51.100.5/24"}}),
			)...,
		).
		Fails("An interface in a match that takes other interfaces",
			CreateInput{Name: "enp0s1", DHCP4: true}, "also takes enp0s2",
			onDebian,
			behavior.Exists("/sys/class/net/enp0s1/ifindex", "2"),
			behavior.Prints("netplan status --format json",
				`{"enp0s1":{"type":"ethernet","id":"all"},"enp0s2":{"type":"ethernet","id":"all"}}`),
		).
		Fails("An interface in a match that takes it alone, for now",
			CreateInput{Name: "enp0s1", DHCP4: true}, "any interface it matches later",
			onDebian,
			behavior.Exists("/sys/class/net/enp0s1/ifindex", "2"),
			behavior.Prints("netplan status --format json", `{"enp0s1":{"type":"ethernet","id":"all"}}`),
		).
		Fails("An interface the host does not have", CreateInput{Name: "eth9", DHCP4: true}, "not found",
			osapi0Host...).
		Fails("A rescue delay under 15s", CreateInput{Name: "osapi0", DHCP4: true, RescueAfter: "5s"},
			"(rule rescue_after)"),
		func(c Config) any { return CreateInput(c) }),
	refuse(behavior.Write("update", Update).AdminOnly().Key("name").
		Describe("Change the config osapi has of a network interface").
		Explain("Writes the interface's netplan file over the one osapi has, as create "+
			"writes it, and applies it. Without type dummy, the config goes in the section "+
			"that netplan status gives, which is dummy-devices for a dummy, so a dummy "+
			"stays a dummy. On the families with NetworkManager, writes the config part of "+
			"the profile of osapi of the interface, and loads and activates it. An interface "+
			"osapi does not configure is not found: create configures it.").
		Example("Move an interface to DHCP", UpdateInput{Name: "osapi0", Type: "dummy", DHCP4: true},
			Result{Name: "osapi0", Changed: true},
			append(
				slices.Clone(writes),
				behavior.After(osapi0Static),
				behavior.Wrote(osapi0File, "network:\n  version: 2\n  dummy-devices:\n    osapi0:\n"+
					"      dhcp4: true\n      dhcp6: false\n"),
				behavior.ReadsNone(GetInput{Name: "osapi0"}, Entry{Name: "osapi0", Addresses: []string{"198.51.100.5/24"}}),
			)...,
		).

		// A dummy gets no lease: NetworkManager fails the activation of DHCP
		// there, so the example of NetworkManager changes the address.
		Example("Change the address of an interface, in its profile of NetworkManager",
			UpdateInput{Name: "osapi0", Type: "dummy", Addresses: []string{"198.51.100.6/24"}},
			Result{Name: "osapi0", Changed: true},
			append(
				slices.Clone(nmWrites),
				behavior.After(osapi0Static),
				behavior.Wrote(netconfig.KeyfileOf("osapi0"), osapi0Keyfile(netconfig.Config{
					Type: "dummy", Addresses: []string{"198.51.100.6/24"},
				})),
				behavior.Reads(GetInput{Name: "osapi0"}, Entry{Name: "osapi0", Addresses: []string{"198.51.100.6/24"}}),
			)...,
		).
		Fails("An interface osapi does not configure", UpdateInput{Name: "osapi0", DHCP4: true},
			"not found").
		Fails("A rescue delay over 10m", UpdateInput{Name: "osapi0", DHCP4: true, RescueAfter: "11m"},
			"(rule rescue_after)"),
		func(c Config) any { return UpdateInput(c) }),
	behavior.Write("delete", Delete).AdminOnly().Key("name").
		Describe("Drop the config osapi has of a network interface").
		Explain("Removes the interface's netplan file and applies what is left. netplan "+
			"apply leaves the link of a dummy, so delete then deletes the link with ip "+
			"link delete. On the families with NetworkManager, drops the config part from the "+
			"profile of osapi of the interface. A profile with no other part goes, and "+
			"NetworkManager removes the dummy that it made. An interface osapi does not "+
			"configure does not change.").
		Example("A dummy interface osapi configures", DeleteInput{Name: "osapi0"},
			Result{Name: "osapi0", Changed: true},
			append(slices.Clone(osapi0Host),
				onDebian,
				behavior.After(osapi0Static),
				behavior.Removed(osapi0File),
				behavior.Ran("netplan", "apply"),
				behavior.Ran("ip", "link", "delete", "osapi0"),
				behavior.ReadsNone(GetInput{Name: "osapi0"}, Entry{Name: "osapi0"}, "name"),
			)...,
		).
		Example("A dummy interface osapi configures, in its profile of NetworkManager",
			DeleteInput{Name: "osapi0"},
			Result{Name: "osapi0", Changed: true},
			onLinux,
			behavior.After(osapi0Static),
			behavior.Removed(netconfig.KeyfileOf("osapi0")),
			behavior.Ran("nmcli", "connection", "load", netconfig.KeyfileOf("osapi0")),
			behavior.ReadsNone(GetInput{Name: "osapi0"}, Entry{Name: "osapi0"}, "name"),
		).
		Example("An interface osapi does not configure", DeleteInput{Name: "osapi0"},
			Result{Name: "osapi0"},
			behavior.ReadsNone(GetInput{Name: "osapi0"}, Entry{Name: "osapi0"}, "name"),
		).
		Fails("A name that is not an interface name", DeleteInput{Name: "eth0;reboot"}, "name").
		Fails("A rescue delay that is not a duration", DeleteInput{Name: "osapi0", RescueAfter: "soon"},
			"rescue_after").
		Fails("A rescue delay under 15s", DeleteInput{Name: "osapi0", RescueAfter: "5s"},
			"(rule rescue_after)"),
))

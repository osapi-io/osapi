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

// Package netconfig is the netconfig behavior: the network config of an
// interface that osapi keeps, in parts that the dns, interface and route
// behaviors write, applied with the network program of the host's family.
package netconfig

import (
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The values that several examples share.
const (
	exampleEth0         = "eth0"
	exampleNameserver   = "192.0.2.53"
	exampleNetwork      = "203.0.113.0/24"
	exampleGateway      = "192.0.2.1"
	exampleDummy        = "osapi0"
	exampleDummyAddress = "198.51.100.5/24"
	exampleBridge       = "br0"
	exampleBond         = "bond0"
	exampleVLAN         = "eth0.10"
	exampleEnp0s1       = "enp0s1"
	exampleBadName      = "eth0;reboot"
)

// durationPattern is a Go duration, such as 90s or 2m.
const durationPattern = `^([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$`

// The files of the examples, and their YAML.
const (
	eth0DNS     = NetplanDir + "/osapi-dns-eth0.yaml"
	eth0DNSYAML = "network:\n  version: 2\n  ethernets:\n    eth0:\n      nameservers:\n" +
		"        addresses:\n          - 192.0.2.53\n"
	eth0Routes     = NetplanDir + "/osapi-eth0-routes.yaml"
	eth0RoutesYAML = "network:\n  version: 2\n  ethernets:\n    eth0:\n      routes:\n" +
		"        - to: 203.0.113.0/24\n          via: 192.0.2.1\n          metric: 100\n"
	osapi0Config     = NetplanDir + "/osapi-osapi0.yaml"
	osapi0ConfigYAML = "network:\n  version: 2\n  dummy-devices:\n    osapi0:\n" +
		"      dhcp4: false\n      dhcp6: false\n      addresses:\n        - 198.51.100.5/24\n"
)

// status is netplan status for a host with eth0 on its own definition, and
// enp0s1 and enp0s2 on cloud-init's all.
const status = `{"netplan-global-state":{"online":true},` +
	`"eth0":{"index":2,"type":"ethernet","id":"eth0"},` +
	`"enp0s1":{"index":3,"type":"ethernet","id":"all"},"enp0s2":{"index":4,"type":"ethernet","id":"all"},` +
	`"lo":{"index":1,"type":"ethernet"}}`

// The inputs of the examples.
var (
	eth0DNSIn    = UpdateInput{Name: exampleEth0, DNS: &DNS{Servers: []string{exampleNameserver}}}
	eth0RoutesIn = UpdateInput{
		Name:   exampleEth0,
		Routes: []Route{{Destination: exampleNetwork, Via: exampleGateway, Metric: 100}},
	}
	osapi0In = UpdateInput{Name: exampleDummy, Config: &Config{
		Type: types.InterfaceDummy, Addresses: []string{exampleDummyAddress},
	}}
)

// onDebian and onLinux limit an example to the provider of netplan, or of
// NetworkManager.
var (
	onDebian = behavior.OnPlatform(behavior.PlatformDebian)
	onLinux  = behavior.OnPlatform(behavior.PlatformLinux)
)

// The keyfiles of the examples.
var (
	eth0Keyfile   = KeyfileOf(exampleEth0)
	osapi0Keyfile = KeyfileOf(exampleDummy)
)

// keyfile is the keyfile of osapi of the interface name, with the groups
// after its connection group, for the examples.
func keyfile(
	name string,
	typ string,
	groups string,
) string {
	return "[connection]\nid=osapi-" + name + "\nuuid=" +
		profileUUID("osapi-"+name).String() + "\ntype=" + typ +
		"\ninterface-name=" + name + "\nautoconnect-priority=999\n\n" + groups
}

// nmFields is what nmcli --terse prints for fields of a profile: each with
// its value, and no line for a field with no value, as nmcli prints none for
// a setting that the type of the profile cannot have.
func nmFields(
	fields []string,
	values ...string,
) string {
	var b strings.Builder
	for i, v := range values {
		if v != "" {
			b.WriteString(fields[i] + ":" + v + "\n")
		}
	}

	return b.String()
}

// eth0Base is the profile of NetworkManager that DHCP configures on eth0:
// the base of the first write of osapi.
var eth0Base = []behavior.ExampleOption{
	behavior.Prints(
		"nmcli -t -f GENERAL.CON-UUID device show eth0",
		"GENERAL.CON-UUID:0f6d5a3e-8b1c-4e2a-9d7f-3c5b1a2e4f60\n",
	),
	behavior.Prints("nmcli -t -f "+strings.Join(baseFields, ",")+
		" connection show uuid 0f6d5a3e-8b1c-4e2a-9d7f-3c5b1a2e4f60",
		nmFields(baseFields, "802-3-ethernet", "", "", "auto", "", "", "", "", "no", "",
			"auto", "", "", "", "", "no", "", "auto", "")),
}

// eth0DNSKeyfile is the keyfile of the dns part of eth0 over its base.
var eth0DNSKeyfile = keyfile(exampleEth0, "ethernet", "[ipv4]\nmethod=auto\ndns=192.0.2.53;\n\n"+
	"[ipv6]\nmethod=auto\n\n[user]\norg.freedesktop.NetworkManager.origin=osapi\n"+
	`osapi.base={"type":"ethernet","ipv4":{"method":"auto"},"ipv6":{"method":"auto"}}`+"\n"+
	`osapi.dns={"servers":["192.0.2.53"]}`+"\n")

// The UUIDs of the base profiles of the examples of each kind.
const (
	br0ID  = "3b1e7c2a-5d4f-4e8b-9a6c-1f2e3d4c5b6a"
	bondID = "4c2f8d3b-6e5a-4f9c-8b7d-2a3f4e5d6c7b"
	vlanID = "5d3a9e4c-7f6b-4a0d-9c8e-3b4a5f6e7d8c"
	eth0ID = "6e4b0f5d-8a7c-4b1e-8d9f-4c5b6a7f8e9d"
)

// kindHost is a host where the interface name has a base profile id of
// the type that nmcli calls t, with a static IPv4 address and no IPv6, and
// the settings of its kind, fields, with kindValues. A bridge or a
// bond has no active port. It runs the load and the activation of the
// keyfile of osapi.
func kindHost(
	name string,
	t string,
	id string,
	fields []string,
	kindValues []string,
	more ...behavior.ExampleOption,
) []behavior.ExampleOption {
	return append([]behavior.ExampleOption{
		onLinux,
		behavior.Prints(
			"nmcli -t -f GENERAL.CON-UUID device show "+name,
			"GENERAL.CON-UUID:"+id+"\n",
		),
		behavior.Prints("nmcli -t -f "+strings.Join(baseFields, ",")+" connection show uuid "+id,
			nmFields(baseFields, t, "", "", "manual", "192.0.2.10/24", "", "", "", "no", "",
				"ignore", "", "", "", "", "no", "", "", "")),
		behavior.Prints("nmcli -t -f "+strings.Join(fields, ",")+" connection show uuid "+id,
			nmFields(fields, kindValues...)),
		behavior.Prints("nmcli -t -f UUID connection show --active", id+"\n"),
		behavior.Ran("nmcli", "connection", "load", KeyfileOf(name)),
		behavior.Ran("nmcli", "connection", "up", "id", "osapi-"+name),
	}, more...)
}

// kindKeyfile is the keyfile of osapi of name, over a base of type t with
// the static IPv4 address of kindHost and the settings of its kind, with the
// dns part of eth0DNSIn.
func kindKeyfile(
	name string,
	t string,
	settings map[string]string,
) string {
	content, err := profile{
		Base: base{
			Type: t, IPv4: ipConfig{Method: "manual", Addresses: []string{"192.0.2.10/24"}},
			IPv6: ipConfig{Method: "ignore"}, Settings: settings,
		},
		DNS: eth0DNSIn.DNS,
	}.render(name)
	wiring.Report(err)

	return content
}

// netplanRuns is what a write runs on a host with status: netplan status for
// the definition, then netplan generate and apply.
var netplanRuns = []behavior.ExampleOption{
	onDebian,
	behavior.Prints("netplan status --format json", status),
	behavior.Ran("netplan", "generate"),
	behavior.Ran("netplan", "apply"),
}

// netplanRunFiles are the files that netplan generate and apply write: the
// configs of networkd, NetworkManager, udev and netplan, the database of
// udev of each link, which the udevadm of apply writes, and the units of
// netplan in /run/systemd/system, such as netplan-ovs-cleanup.service, with
// the directories of its link and of its drop-in, which the generator makes.
var netplanRunFiles = []string{
	"/run/systemd/network/*", "/run/NetworkManager/*", "/run/udev/rules.d/*", "/run/netplan/*",
	"/run/udev/data/*",
	"/run/systemd/system/netplan-*",
	"/run/systemd/system/systemd-networkd.service.wants",
	"/run/systemd/system/systemd-networkd-wait-online.service.d",
}

// ifaceArg is an interface name, as the root calls take it.
var ifaceArg = []behavior.Segment{
	behavior.Class("[a-zA-Z0-9_]", 1), behavior.Class("[a-zA-Z0-9_.-]", 0, 14),
}

// Behavior writes, validates and applies the parts of the config of an
// interface for the dns, interface and route behaviors, which require it.
// The provider of the Debian family keeps each part in a netplan file of its
// own, and the provider of the other families keeps each part in one profile
// of NetworkManager, each file with its record through managedfile.
var Behavior = behavior.Register(behavior.Define(
	"netconfig",
	"The network config of an interface that osapi keeps, written and applied",
	behavior.Node,
	behavior.Internal,
	behavior.Platform(behavior.PlatformDebian, newDebian),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Requires(managedfile.Behavior),
	// generate writes the files of networkd and NetworkManager under /run,
	// with the mode 0640 and the group systemd-network: without CAP_CHOWN
	// the files keep the group root, networkd cannot read them, and the host
	// loses the addresses of each link that netplan configures. apply also
	// renames links and sets their state, and has udev read the links again
	// through /sys.
	behavior.RootOnPlatform(behavior.PlatformDebian, "netplan", "generate").Named("generate").
		Writes(netplanRunFiles...).Needs("CAP_CHOWN"),
	behavior.RootOnPlatform(behavior.PlatformDebian, "netplan", "apply").Named("apply").
		Writes(netplanRunFiles...).Needs("CAP_CHOWN", "CAP_NET_ADMIN"),
	// The rescue of a pending change runs in a unit of root that osapi
	// install writes. The agent starts and stops the instance of one job,
	// named by its lowercase UUID.
	behavior.Root("systemctl", "start", rescue.UnitArg(rescue.TemplateUnit)).Named("rescue-start").
		WritesNothing(),
	behavior.Root("systemctl", "stop", rescue.UnitArg(rescue.TemplateUnit)).Named("rescue-stop").
		WritesNothing(),
	// The check of a new config runs in a unit of root too.
	behavior.RootOnPlatform(behavior.PlatformDebian, "systemctl", "start", rescue.UnitArg(rescue.CheckTemplate)).
		Named("check").
		WritesNothing(),
	// netplan apply leaves the link of a dummy after its config goes.
	behavior.RootOnPlatform(behavior.PlatformDebian, "ip", "link", "delete", behavior.Arg(ifaceArg...)).
		Named("link-delete").
		Needs("CAP_NET_ADMIN").
		WritesNothing(),
	// nmcli talks to NetworkManager on the system bus, which makes each
	// change: load reads one keyfile of osapi, and up activates its profile.
	behavior.RootOnPlatform(behavior.PlatformLinux, "nmcli", "connection", "load",
		behavior.Arg(append(append([]behavior.Segment{behavior.Lit(NetworkManagerDir + "/osapi-")},
			ifaceArg...), behavior.Lit(".nmconnection"))...)).Named("load").WritesNothing(),
	behavior.RootOnPlatform(
		behavior.PlatformLinux,
		"nmcli",
		"connection",
		"up",
		"id",
		behavior.Arg(
			append([]behavior.Segment{behavior.Lit("osapi-")}, ifaceArg...)...),
	).Named("up").WritesNothing(),
	behavior.Relaxes(behavior.ProtectKernelTunables),
	behavior.RunsOnPlatform(behavior.PlatformDebian, "netplan"),
	behavior.RunsOnPlatform(behavior.PlatformLinux, "nmcli"),
	behavior.RunsIfPresent("ethtool"),
	behavior.Writes(
		NetplanDir+"/"+rescue.NetplanFiles,
		NetworkManagerDir+"/"+rescue.NetworkManagerFiles,
	),
	// netplan apply --state deletes each virtual interface that the tried
	// config defines and the restored one does not, as the revert of netplan
	// try does: a plain netplan apply leaves it. osapi itself never deletes
	// an interface.
	behavior.Rescues(behavior.PlatformDebian, behavior.Rescue{
		ConfigDir: NetplanDir,
		Command: func(stateDir string) []string {
			return []string{netplanProgram, "apply", "--state", stateDir}
		},
		Extension: ".yaml",
		Files:     rescue.NetplanFiles,
		Check: func(root string) []string {
			return []string{netplanProgram, "generate", "--root-dir", root}
		},
	}),
	// NetworkManager has no command that restores a tree, so the rescue rolls
	// the checkpoint back, puts each file back and loads it, and activates a
	// profile that no checkpoint put back, as after a reboot.
	behavior.Rescues(behavior.PlatformLinux, behavior.Rescue{
		ConfigDir:  NetworkManagerDir,
		Extension:  ".nmconnection",
		Files:      rescue.NetworkManagerFiles,
		Checkpoint: true,
		Load: func(path string) []string {
			return []string{"nmcli", "connection", "load", path}
		},
		Up: func(path string) []string {
			return []string{"nmcli", "connection", "up", "id", rescue.ProfileOf(path)}
		},
	}),
	// rescue_after is the delay that the writes of dns, interface and route
	// take, which each requires netconfig: the API refuses a delay out of
	// range, and makes no job.
	behavior.Validator("rescue_after", rescue.ValidDelay,
		func(t behavior.Target) { t.Pattern(durationPattern) },
		"is not a duration from 15s to 10m"),
	// Root writes the netplan files and the keyfiles, through these steps,
	// for netconfig and for each behavior that uses it.
	behavior.Options(managedfile.Steps(false,
		NetplanDir+"/"+rescue.NetplanFiles, NetworkManagerDir+"/"+rescue.NetworkManagerFiles)...),
	// The agent reads them through this step: each is 0600.
	readStep(),
	// The confirm of a change that keeps a checkpoint of NetworkManager
	// destroys it through this step.
	checkpointStep(),
	behavior.Write("update", Update).
		Describe("Write one part of the config of an interface, and apply it").
		Explain("Takes exactly one part: config, dns or routes. On the Debian family, writes "+
			"the part in a netplan file of its own with mode 0600, validates the whole config "+
			"with netplan generate, and applies it with netplan apply. The dns part goes "+
			"under the netplan definition that matches the interface, such as cloud-init's "+
			"all for en*. The config and routes parts go only under the interface's own "+
			"definition, and an interface that a match defines is refused. A dummy goes "+
			"under dummy-devices. When netplan generate refuses the file, the file gets "+
			"back the content it had, or a new file is removed. On the other families, writes "+
			"each part of the interface in one profile of NetworkManager, such as osapi-eth0 in "+
			eth0Keyfile+" for eth0, with mode 0600, loads it with nmcli "+
			"connection load, and activates it with nmcli connection up. At the first write, "+
			"the profile that is active on the interface is the base that each part goes over, "+
			"and a base of a type other than ethernet, dummy, bridge, bond or VLAN, a port, or "+
			"802.1X is refused: a config part needs no base. The profile of osapi keeps the settings "+
			"of a bridge, of a bond and of a VLAN, and names the parent of a VLAN by its interface. "+
			"A bridge or a bond that an active port names by the UUID of its profile is refused, "+
			"because the port would leave it. When NetworkManager refuses the keyfile, the file gets "+
			"back the content it had, or a new file is removed. A part that is already as given "+
			"changes nothing.").
		Example("The dns part of an interface", eth0DNSIn,
			Result{Name: exampleEth0, Part: PartDNS, Changed: true},
			append(
				[]behavior.ExampleOption{behavior.Wrote(eth0DNS, eth0DNSYAML)},
				netplanRuns...)...,
		).
		Example("The routes part of an interface", eth0RoutesIn,
			Result{Name: exampleEth0, Part: PartRoutes, Changed: true},
			append(
				[]behavior.ExampleOption{behavior.Wrote(eth0Routes, eth0RoutesYAML)},
				netplanRuns...)...,
		).
		Example("The config part of a dummy, which netplan makes", osapi0In,
			Result{Name: exampleDummy, Part: PartConfig, Changed: true},
			append(
				[]behavior.ExampleOption{behavior.Wrote(osapi0Config, osapi0ConfigYAML)},
				netplanRuns...)...,
		).
		Example("The dns part of an interface, over the profile of NetworkManager that DHCP configures",
			eth0DNSIn,
			Result{Name: exampleEth0, Part: PartDNS, Changed: true},
			append(slices.Clone(eth0Base), onLinux,
				behavior.Wrote(eth0Keyfile, eth0DNSKeyfile),
				behavior.Ran("nmcli", "connection", "load", eth0Keyfile),
				behavior.Ran("nmcli", "connection", "up", "id", "osapi-eth0"))...,
		).
		Example("The config part of a dummy, which NetworkManager makes", osapi0In,
			Result{Name: exampleDummy, Part: PartConfig, Changed: true},
			onLinux,
			behavior.Wrote(osapi0Keyfile, keyfile(exampleDummy, "dummy",
				"[ipv4]\nmethod=manual\naddress1=198.51.100.5/24\n\n[ipv6]\nmethod=ignore\n\n"+
					"[user]\norg.freedesktop.NetworkManager.origin=osapi\n"+
					`osapi.base={"type":"dummy","ipv4":{"method":"disabled"},"ipv6":{"method":"ignore"}}`+"\n"+
					`osapi.config={"type":"dummy","addresses":["198.51.100.5/24"]}`+"\n")),
			behavior.Ran("nmcli", "connection", "load", osapi0Keyfile),
			behavior.Ran("nmcli", "connection", "up", "id", "osapi-osapi0"),
		).
		Example("The dns part of a bridge, with the settings of the bridge kept in the profile of NetworkManager",
			UpdateInput{Name: exampleBridge, DNS: eth0DNSIn.DNS},
			Result{Name: exampleBridge, Part: PartDNS, Changed: true},
			kindHost(
				exampleBridge,
				"bridge",
				br0ID,
				kindFields["bridge"],
				[]string{"yes", "32768", "15", "2", "20", "300"},
				behavior.Wrote(KeyfileOf(exampleBridge), kindKeyfile(exampleBridge, "bridge", map[string]string{
					"stp": "true", "priority": "32768", "forward-delay": "15", "hello-time": "2",
					"max-age": "20", "ageing-time": "300",
				})),
			)...,
		).
		Example("The dns part of a bond, with its options kept in the profile of NetworkManager",
			UpdateInput{Name: exampleBond, DNS: eth0DNSIn.DNS},
			Result{Name: exampleBond, Part: PartDNS, Changed: true},
			kindHost(
				exampleBond,
				"bond",
				bondID,
				kindFields["bond"],
				[]string{"mode=active-backup,miimon=100"},
				behavior.Wrote(KeyfileOf(exampleBond), kindKeyfile(exampleBond, "bond", map[string]string{
					"mode": "active-backup", "miimon": "100",
				})),
			)...,
		).
		Example("The dns part of a VLAN whose base names its parent by UUID, which the profile of NetworkManager names by interface",
			UpdateInput{Name: exampleVLAN, DNS: eth0DNSIn.DNS},
			Result{Name: exampleVLAN, Part: PartDNS, Changed: true},
			kindHost(
				exampleVLAN,
				"vlan",
				vlanID,
				kindFields["vlan"],
				[]string{eth0ID, "10"},
				behavior.Prints("nmcli -t -f connection.interface-name connection show uuid "+eth0ID,
					"connection.interface-name:eth0\n"),
				behavior.Wrote(KeyfileOf(exampleVLAN), kindKeyfile(exampleVLAN, "vlan", map[string]string{
					"parent": exampleEth0, "id": "10",
				})),
			)...,
		).
		Example("The dns part of a bond, in the section that netplan status gives",
			UpdateInput{Name: exampleBond, DNS: &DNS{Servers: []string{exampleNameserver}}},
			Result{Name: exampleBond, Part: PartDNS, Changed: true},
			onDebian,
			behavior.Prints("netplan status --format json",
				`{"bond0":{"index":4,"type":"bond","id":"bond0"}}`),
			behavior.Wrote(NetplanDir+"/osapi-dns-bond0.yaml", "network:\n  version: 2\n  bonds:\n"+
				"    bond0:\n      nameservers:\n        addresses:\n          - 192.0.2.53\n"),
			behavior.Ran("netplan", "generate"),
			behavior.Ran("netplan", "apply"),
		).
		Example("The dns part of an interface in a match, under the ID of the match",
			UpdateInput{Name: exampleEnp0s1, DNS: &DNS{
				SearchDomains: []string{".", "example.com"}, OverrideDHCP: true,
			}},
			Result{Name: exampleEnp0s1, Part: PartDNS, Changed: true},
			append([]behavior.ExampleOption{
				behavior.Wrote(NetplanDir+"/osapi-dns-enp0s1.yaml", "network:\n  version: 2\n  ethernets:\n"+
					"    all:\n      nameservers:\n        search:\n          - example.com\n"+
					"      dhcp4-overrides:\n        use-dns: false\n"+
					"      dhcp6-overrides:\n        use-dns: false\n"),
			}, netplanRuns...)...,
		).
		Example("The dns part of a Wi-Fi card that netplan does not list",
			UpdateInput{Name: "wlan0", DNS: &DNS{Servers: []string{exampleNameserver}}},
			Result{Name: "wlan0", Part: PartDNS, Changed: true},
			append([]behavior.ExampleOption{
				behavior.Exists("/sys/class/net/wlan0/type", "1\n"),
				behavior.Exists("/sys/class/net/wlan0/phy80211", ""),
				behavior.Wrote(NetplanDir+"/osapi-dns-wlan0.yaml", "network:\n  version: 2\n  wifis:\n"+
					"    wlan0:\n      nameservers:\n        addresses:\n          - 192.0.2.53\n"),
			}, netplanRuns...)...,
		).
		Example("The dns part of a VLAN on a netplan without status",
			UpdateInput{Name: exampleVLAN, DNS: &DNS{Servers: []string{exampleNameserver}}},
			Result{Name: exampleVLAN, Part: PartDNS, Changed: true},
			onDebian,
			behavior.Prints("netplan status --format json", "Invalid command: status\n"),
			behavior.Exists("/sys/class/net/eth0.10/type", "1\n"),
			behavior.Exists("/sys/class/net/eth0.10/uevent", "DEVTYPE=vlan\nINTERFACE=eth0.10\n"),
			behavior.Wrote(NetplanDir+"/osapi-dns-eth0.10.yaml", "network:\n  version: 2\n  vlans:\n"+
				"    eth0.10:\n      nameservers:\n        addresses:\n          - 192.0.2.53\n"),
			behavior.Ran("netplan", "generate"),
			behavior.Ran("netplan", "apply"),
		).
		Example("The config part of a bridge on a netplan without status, with each setting",
			UpdateInput{Name: exampleBridge, Config: &Config{
				DHCP6: true, Addresses: []string{exampleDummyAddress},
				Gateway4: "198.51.100.1", Gateway6: "2001:db8::1",
				MTU: 9000, MACAddress: "52:54:00:aa:bb:cc", WakeOnLAN: true,
			}},
			Result{Name: exampleBridge, Part: PartConfig, Changed: true},
			onDebian,
			behavior.Prints("netplan status --format json", "Invalid command: status\n"),
			behavior.Exists("/sys/class/net/br0/type", "1\n"),
			behavior.Exists("/sys/class/net/br0/bridge/bridge_id", "8000.000000000000\n"),
			behavior.Wrote(NetplanDir+"/osapi-br0.yaml", "network:\n  version: 2\n  bridges:\n"+
				"    br0:\n      dhcp4: false\n      dhcp6: true\n"+
				"      addresses:\n        - 198.51.100.5/24\n"+
				"      routes:\n        - to: default\n          via: 198.51.100.1\n"+
				"        - to: default\n          via: 2001:db8::1\n"+
				"      mtu: 9000\n      macaddress: 52:54:00:aa:bb:cc\n      wakeonlan: true\n"),
			behavior.Ran("netplan", "generate"),
			behavior.Ran("netplan", "apply"),
		).
		Example("A part that is already as given", eth0DNSIn,
			Result{Name: exampleEth0, Part: PartDNS},
			onDebian,
			behavior.Prints("netplan status --format json", status),
			behavior.After(eth0DNSIn),
		).
		Fails("No part", UpdateInput{Name: exampleEth0}, "required_without_all").
		Fails("Two parts", UpdateInput{Name: exampleEth0, DNS: &DNS{}, Config: &Config{}},
			"excluded_with").
		Fails("The dns and routes parts", UpdateInput{
			Name: exampleEth0, DNS: &DNS{},
			Routes: []Route{{Destination: exampleNetwork, Via: exampleGateway}},
		}, "excluded_with").
		// JSON drops an empty list, so the check sees no part.
		Fails("An empty routes part", UpdateInput{Name: exampleEth0, Routes: []Route{}},
			"required_without_all").
		Fails("The config part of an interface in a match that takes other interfaces",
			UpdateInput{Name: exampleEnp0s1, Config: &Config{DHCP4: true}}, "also takes enp0s2",
			onDebian, behavior.Prints("netplan status --format json", status)).
		Fails("The dns part of a port of a bond, whose profile osapi does not copy",
			UpdateInput{
				Name: "eth1",
				DNS:  &DNS{Servers: []string{exampleNameserver}},
			}, "a port of bond0",
			onLinux,
			behavior.Prints("nmcli -t -f GENERAL.CON-UUID device show eth1",
				"GENERAL.CON-UUID:7a1e2b3c-4d5e-4f60-8a1b-2c3d4e5f6a7b\n"),
			behavior.Prints("nmcli -t -f "+strings.Join(baseFields, ",")+
				" connection show uuid 7a1e2b3c-4d5e-4f60-8a1b-2c3d4e5f6a7b",
				nmFields(baseFields, "802-3-ethernet", exampleBond))).
		Fails("The dns part of a bridge whose port names it by the UUID of its profile",
			UpdateInput{Name: exampleBridge, DNS: eth0DNSIn.DNS},
			"nmcli connection modify eth1-port connection.master br0",
			onLinux,
			behavior.Prints("nmcli -t -f GENERAL.CON-UUID device show br0", "GENERAL.CON-UUID:"+br0ID+"\n"),
			behavior.Prints("nmcli -t -f "+strings.Join(baseFields, ",")+" connection show uuid "+br0ID,
				nmFields(baseFields, "bridge")),
			behavior.Prints("nmcli -t -f "+strings.Join(kindFields["bridge"], ",")+" connection show uuid "+br0ID,
				nmFields(kindFields["bridge"], "no")),
			behavior.Prints("nmcli -t -f UUID connection show --active", br0ID+"\n"+vlanID+"\n"),
			behavior.Prints("nmcli -t -f connection.master,connection.id connection show uuid "+vlanID,
				"connection.master:"+br0ID+"\nconnection.id:eth1-port\n"),
		).
		Fails("The dns part of an interface with no profile of NetworkManager",
			UpdateInput{
				Name: "eth2",
				DNS:  &DNS{Servers: []string{exampleNameserver}},
			}, "no active profile",
			onLinux).
		Fails("A name that is not an interface name",
			UpdateInput{Name: exampleBadName, DNS: &DNS{}}, "name"),
	behavior.Write("delete", Delete).
		Describe("Remove one part of the config of an interface, and apply what is left").
		Explain("On the Debian family, removes the netplan file of the part and runs netplan "+
			"apply. netplan apply leaves the link of a dummy, so a removal of its config part "+
			"then deletes the link with ip link delete. On the other families, writes the "+
			"profile of osapi with the parts that are left, and loads and activates it. When "+
			"no part is left, removes the keyfile and loads its path: NetworkManager drops the "+
			"profile, removes a dummy that the profile made, and connects the interface with "+
			"its next profile. A part that osapi does not keep does not change.").
		Example("The dns part of an interface", DeleteInput{Name: exampleEth0, Part: PartDNS},
			Result{Name: exampleEth0, Part: PartDNS, Changed: true},
			onDebian,
			behavior.Prints("netplan status --format json", status),
			behavior.After(eth0DNSIn),
			behavior.Removed(eth0DNS),
			behavior.Ran("netplan", "apply"),
		).
		Example("The last part of an interface, whose keyfile goes",
			DeleteInput{Name: exampleEth0, Part: PartDNS},
			Result{Name: exampleEth0, Part: PartDNS, Changed: true},
			append(slices.Clone(eth0Base), onLinux,
				behavior.After(eth0DNSIn),
				behavior.Removed(eth0Keyfile),
				behavior.Ran("nmcli", "connection", "load", eth0Keyfile))...,
		).
		Example("The config part of a dummy", DeleteInput{Name: exampleDummy, Part: PartConfig},
			Result{Name: exampleDummy, Part: PartConfig, Changed: true},
			onDebian,
			behavior.Prints("netplan status --format json", status),
			behavior.Exists("/sys/class/net/osapi0/ifindex", "3"),
			behavior.After(osapi0In),
			behavior.Removed(osapi0Config),
			behavior.Ran("netplan", "apply"),
			behavior.Ran("ip", "link", "delete", exampleDummy),
		).
		Example("A part that osapi does not keep", DeleteInput{Name: exampleEth0, Part: PartRoutes},
			Result{Name: exampleEth0, Part: PartRoutes},
		).
		Fails("A part that is not config, dns or routes", DeleteInput{Name: exampleEth0, Part: "mtu"}, "part").
		Fails("A name that is not an interface name",
			DeleteInput{Name: exampleBadName, Part: PartDNS}, "name"),
	behavior.Read("get", Get).Key("name").
		NotAFact("the parts are osapi's own config of the interface, not a fact of the host").
		Describe("Get each part of the config that osapi keeps of an interface").
		Explain("On the Debian family, reads the netplan file of each part. On the other "+
			"families, reads each part from the user data of the keyfile of the interface. A "+
			"part with no file is not kept.").
		Example("An interface with a dns part in its keyfile", GetInput{Name: exampleEth0},
			Entry{Name: exampleEth0, DNS: &DNS{Servers: []string{exampleNameserver}}},
			onLinux,
			behavior.Exists(eth0Keyfile, eth0DNSKeyfile),
		).
		Example("An interface with a dns part and a routes part", GetInput{Name: exampleEth0},
			Entry{
				Name: exampleEth0,
				DNS:  &DNS{Servers: []string{exampleNameserver}},
				Routes: []Route{{
					Destination: exampleNetwork, Via: exampleGateway, Metric: 100,
				}},
			},
			onDebian,
			behavior.Exists(eth0DNS, eth0DNSYAML),
			behavior.Exists(eth0Routes, eth0RoutesYAML),
		).
		Example("A bridge with gateways, and a dns part that drops what DHCP gives",
			GetInput{Name: exampleBridge},
			Entry{
				Name: exampleBridge,
				Config: &Config{
					DHCP4: true, Gateway4: "198.51.100.1", Gateway6: "2001:db8::1",
				},
				DNS: &DNS{Servers: []string{exampleNameserver}, OverrideDHCP: true},
			},
			onDebian,
			behavior.Exists(NetplanDir+"/osapi-br0.yaml", "network:\n  version: 2\n  bridges:\n"+
				"    br0:\n      dhcp4: true\n      dhcp6: false\n"+
				"      routes:\n        - to: default\n          via: 198.51.100.1\n"+
				"        - to: default\n          via: 2001:db8::1\n"),
			behavior.Exists(NetplanDir+"/osapi-dns-br0.yaml", "network:\n  version: 2\n  bridges:\n"+
				"    br0:\n      nameservers:\n        addresses:\n          - 192.0.2.53\n"+
				"      dhcp4-overrides:\n        use-dns: false\n"+
				"      dhcp6-overrides:\n        use-dns: false\n"),
		).
		Example("A dummy with a config part", GetInput{Name: exampleDummy},
			Entry{Name: exampleDummy, Config: &Config{
				Type: types.InterfaceDummy, Addresses: []string{exampleDummyAddress},
			}},
			onDebian,
			behavior.Exists(osapi0Config, osapi0ConfigYAML),
		).
		Example("An interface with no part", GetInput{Name: exampleEth0}, Entry{Name: exampleEth0}).
		Fails("A name that is not an interface name", GetInput{Name: exampleBadName}, "name"),
))

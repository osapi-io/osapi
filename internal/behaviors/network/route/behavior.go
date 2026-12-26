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

// Package route is the route behavior: the routes of an interface.
//
//nolint:goconst // the example data of the definition
package route

import (
	"slices"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/network/iface"
	"github.com/osapi-io/osapi/internal/behaviors/network/netconfig"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/validation/rule"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The host of the Linux examples: eth0 has a DHCP default route, the route
// of its link and a static route.
var linuxHost = []behavior.HostOption{
	behavior.OnPlatform(behavior.PlatformDebian, behavior.PlatformLinux),
	behavior.Exists("/sys/class/net/eth0/ifindex", "2"),
	behavior.Exists("/sys/class/net/eth0/flags", "0x1003"),
	behavior.Exists("/sys/class/net/eth1/ifindex", "3"),
	behavior.Exists("/sys/class/net/eth1/flags", "0x1003"),
	behavior.Prints("ip -o -4 route show table main",
		"default via 192.0.2.1 dev eth0 proto dhcp src 192.0.2.5 metric 100\n"+
			"192.0.2.0/24 dev eth0 proto kernel scope link src 192.0.2.5\n"+
			"203.0.113.0/24 via 192.0.2.254 dev eth0 proto static metric 50\n"),
}

// The routes of eth0 on linuxHost.
var eth0Routes = []Entry{
	{
		Destination: "default",
		Gateway:     "192.0.2.1",
		Interface:   "eth0",
		Family:      "inet",
		Metric:      100,
		Proto:       "dhcp",
	},
	{
		Destination: "192.0.2.0/24",
		Interface:   "eth0",
		Family:      "inet",
		Proto:       "kernel",
		Scope:       "link",
	},
	{
		Destination: "203.0.113.0/24",
		Gateway:     "192.0.2.254",
		Interface:   "eth0",
		Family:      "inet",
		Metric:      50,
		Proto:       "static",
	},
}

// osapi0 is the interface of the write examples, and the routes osapi writes
// for it. The integration tests run the examples on a live host, with osapi0
// a dummy interface, so a route goes only to documentation addresses.
const (
	osapi0File = netconfig.NetplanDir + "/osapi-osapi0-routes.yaml"
	routesHead = "network:\n  version: 2\n  ethernets:\n    osapi0:\n      routes:\n"
	v4YAML     = "        - to: 203.0.113.0/24\n          via: 198.51.100.1\n"
	v6YAML     = "        - to: 2001:db8:1::/48\n          via: 2001:db8::1\n          metric: 200\n"
)

// v4 and v6 are two routes of osapi0.
var (
	v4 = CreateInput{Name: "osapi0", Destination: "203.0.113.0/24", Via: "198.51.100.1"}
	v6 = CreateInput{
		Name:        "osapi0",
		Destination: "2001:db8:1::/48",
		Via:         "2001:db8::1",
		Metric:      200,
	}
)

// onDebian and onLinux limit an example to the provider of netconfig on the
// Debian family, which uses netplan, or on the other families, which use
// NetworkManager.
var (
	onDebian = behavior.OnPlatform(behavior.PlatformDebian)
	onLinux  = behavior.OnPlatform(behavior.PlatformLinux)
)

// osapi0Dummy is the config part of osapi0, a dummy that osapi made.
var osapi0Dummy = &netconfig.Config{Type: "dummy", Addresses: []string{"198.51.100.5/24"}}

// osapi0Keyfile is the keyfile of osapi0, with routes.
func osapi0Keyfile(
	routes ...netconfig.Route,
) string {
	return netconfig.DummyKeyfile("osapi0", osapi0Dummy, nil, routes)
}

// osapi0Host is a host with osapi0, which netplan does not manage, so
// netplan status does not list it. On NetworkManager, osapi made it, so it
// has a profile of osapi. It has the addresses that the integration tests
// give it, whose networks have the gateways of the examples.
var osapi0Host = []behavior.HostOption{
	behavior.Exists("/sys/class/net/osapi0/ifindex", "3"),
	behavior.Exists("/sys/class/net/osapi0/flags", "0x82"),
	behavior.Prints("ip -o addr show", "3: osapi0    inet 198.51.100.5/24 scope global osapi0\n"+
		"3: osapi0    inet6 2001:db8::5/64 scope global\n"),
	behavior.Prints("netplan status --format json", `{"lo":{"type":"ethernet"}}`),
	behavior.Exists(netconfig.KeyfileOf("osapi0"), osapi0Keyfile()),
}

// enp0s1Address is the address of enp0s1, whose network has the gateway of v4.
const enp0s1Address = "2: enp0s1    inet 198.51.100.7/24 scope global enp0s1\n"

// writes is osapi0Host, what a write of osapi0's routes runs with netplan,
// and what the example adds.
func writes(
	more ...behavior.HostOption,
) []behavior.HostOption {
	return append(append(slices.Clone(osapi0Host),
		onDebian,
		behavior.Ran("netplan", "generate"),
		behavior.Ran("netplan", "apply"),
	), more...)
}

// nmWrites is osapi0Host, what a write of osapi0's routes runs with
// NetworkManager, and what the example adds.
func nmWrites(
	more ...behavior.HostOption,
) []behavior.HostOption {
	return append(append(slices.Clone(osapi0Host),
		onLinux,
		behavior.Ran("nmcli", "connection", "load", netconfig.KeyfileOf("osapi0")),
		behavior.Ran("nmcli", "connection", "up", "id", "osapi-osapi0"),
	), more...)
}

// v4Route and v6Route are v4 and v6 as netconfig keeps them.
var (
	v4Route = netconfig.Route{Destination: v4.Destination, Via: v4.Via}
	v6Route = netconfig.Route{Destination: v6.Destination, Via: v6.Via, Metric: v6.Metric}
)

// refuse adds to a write the refusals of the validate tags of Route, with as
// making the method's input of a Route.
// withRescue is r with the rescue delay after.
func withRescue(
	r Route,
	after string,
) Route {
	r.RescueAfter = after

	return r
}

func refuse(
	m *behavior.Method,
	as func(Route) any,
) *behavior.Method {
	for _, r := range []struct {
		doc   string
		edit  func(*Route)
		field string
	}{
		{"A destination that is not CIDR", func(r *Route) { r.Destination = "192.0.2.0" }, "destination"},
		{"A gateway that is not an address", func(r *Route) { r.Via = "gateway" }, "via"},
		{"A metric below 0", func(r *Route) { r.Metric = -1 }, "metric"},
		{"A metric over 4294967295", func(r *Route) { r.Metric = 4294967296 }, "metric"},
		{"A name that is not an interface name", func(r *Route) { r.Name = "eth0;reboot" }, "name"},
		{"A name that is the name of a DNS file", func(r *Route) { r.Name = "dns-osapi0" }, "(rule interface_name)"},
		{"A rescue delay that is not a duration", func(r *Route) { r.RescueAfter = "soon" }, "rescue_after"},
	} {
		in := Route(v4)
		r.edit(&in)
		m = m.Fails(r.doc, as(in), r.field)
	}

	return m
}

// Behavior is the routes of an interface. gohai reads them on every platform;
// a netplan file of osapi's own writes them on the Debian family, one route a
// call, as ip route add and ip route del do.
var Behavior = behavior.Register(behavior.Define(
	"route",
	"The routes of an interface",
	behavior.Title("Interface route"),
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaNetworking),
	behavior.CLI,
	behavior.Of(iface.Behavior),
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
	behavior.RunsIfPresent("ethtool"),
	behavior.Writes(
		netconfig.NetplanDir+"/osapi-*-routes.yaml",
		netconfig.NetworkManagerDir+"/osapi-*.nmconnection",
	),
	// The API refuses a default route, and makes no job: the interface
	// behavior sets the gateway.
	behavior.Validator("not_default_route", notDefault,
		func(t rule.Target) { t.Describe("A network that is not a default route.") },
		"is a default route, which osapi does not write: "+
			"give the interface a gateway with osapi client node interface"),
	behavior.Read("list", List).
		Describe("List the routes of an interface").
		Explain("Reads the routes of the main table that go out of the interface, with ip "+
			"route. proto says where a route came from, such as dhcp, "+
			"kernel or static. An interface with no routes has none; one the host does not "+
			"have is not found.").
		Example("An interface with routes", ListInput{Name: "eth0"}, eth0Routes,
			append(slices.Clone(linuxHost), behavior.Live("name", behavior.FactInterface))...).
		Example("An interface with no routes", ListInput{Name: "eth1"}, []Entry{},
			append(
				slices.Clone(linuxHost),
				behavior.NotLive(
					"a second interface with no routes, which a real host may not have",
				),
			)...).
		Fails("An interface the host does not have", ListInput{Name: "eth9"}, "not found",
			linuxHost...).
		Fails("A name that is not an interface name", ListInput{Name: "eth0;reboot"}, "name"),
	refuse(behavior.Write("create", Create).AdminOnly().
		Describe("Add a static route to an interface").
		Explain("Adds the route to the interface's netplan file, such as "+
			"/etc/netplan/osapi-osapi0-routes.yaml for osapi0, under a netplan definition "+
			"that is the interface's own, and applies it. A route osapi already has, the "+
			"same, does not change; one to the same destination by another gateway or "+
			"metric is refused: update changes it. A default route is refused: the "+
			"interface behavior sets the gateway. A gateway that is in no network of the "+
			"interface is refused, because the host adds no route through it: give the "+
			"interface an address in that network first. An interface the host does not have is "+
			"not found. An interface that a match defines, such as cloud-init's all for "+
			"en*, is refused, because the route would go on each interface the match "+
			"takes. On the families with NetworkManager, the route goes in the profile of "+
			"osapi of the interface, such as osapi-osapi0 in "+netconfig.KeyfileOf("osapi0")+
			" for osapi0, as an item of ipv4.routes or ipv6.routes. In a container it "+
			"reports skipped.").
		Example("A route", v4, Result{Destination: v4.Destination, Changed: true},
			writes(
				behavior.Wrote(osapi0File, routesHead+v4YAML),
				behavior.Reads(ListInput{Name: "osapi0"}, Entry{Destination: "203.0.113.0/24", Gateway: "198.51.100.1"}),
			)...,
		).
		Example("A second route, with a metric", v6, Result{Destination: v6.Destination, Changed: true},
			writes(
				behavior.After(v4),
				behavior.Wrote(osapi0File, routesHead+v4YAML+v6YAML),
				behavior.Reads(ListInput{Name: "osapi0"}, Entry{Destination: "2001:db8:1::/48", Gateway: "2001:db8::1", Metric: 200}),
			)...,
		).
		Example("A route, in the profile of NetworkManager", v4, Result{Destination: v4.Destination, Changed: true},
			nmWrites(
				behavior.Wrote(netconfig.KeyfileOf("osapi0"), osapi0Keyfile(v4Route)),
				behavior.Reads(ListInput{Name: "osapi0"}, Entry{Destination: "203.0.113.0/24", Gateway: "198.51.100.1"}),
			)...,
		).
		Example("A route osapi already has", v4, Result{Destination: v4.Destination},
			append(
				slices.Clone(osapi0Host),
				behavior.After(v4),
				behavior.Reads(ListInput{Name: "osapi0"}, Entry{Destination: "203.0.113.0/24", Gateway: "198.51.100.1"}),
			)...,
		).
		Fails("A default route",
			CreateInput{Name: "osapi0", Destination: "0.0.0.0/0", Via: "198.51.100.1"},
			"(rule not_default_route)").
		Fails("A gateway of the other family",
			CreateInput{Name: "osapi0", Destination: "203.0.113.0/24", Via: "2001:db8::1"},
			"not an address of the family", osapi0Host...).
		Fails("A gateway that the interface cannot reach",
			CreateInput{Name: "osapi0", Destination: "203.0.113.0/24", Via: "192.0.2.1"},
			"osapi0 cannot reach the gateway 192.0.2.1", osapi0Host...).
		Fails("Another route to a destination osapi has",
			CreateInput{Name: "osapi0", Destination: "203.0.113.0/24", Via: "198.51.100.2"},
			"update changes it", append(slices.Clone(osapi0Host), behavior.After(v4))...).
		Fails("An interface in a match that takes other interfaces",
			CreateInput{
				Name:        "enp0s1",
				Destination: v4.Destination,
				Via:         v4.Via,
			}, "also takes enp0s2",
			onDebian,
			behavior.Exists("/sys/class/net/enp0s1/ifindex", "2"),
			behavior.Prints("ip -o addr show", enp0s1Address),
			behavior.Prints("netplan status --format json",
				`{"enp0s1":{"type":"ethernet","id":"all"},"enp0s2":{"type":"ethernet","id":"all"}}`),
		).
		Fails("An interface in a match that takes it alone, for now",
			CreateInput{Name: "enp0s1", Destination: v4.Destination, Via: v4.Via},
			"any interface it matches later",
			onDebian,
			behavior.Exists("/sys/class/net/enp0s1/ifindex", "2"),
			behavior.Prints("ip -o addr show", enp0s1Address),
			behavior.Prints("netplan status --format json", `{"enp0s1":{"type":"ethernet","id":"all"}}`),
		).
		Fails("An interface the host does not have",
			CreateInput{Name: "eth9", Destination: v4.Destination, Via: v4.Via}, "not found",
			osapi0Host...).
		Fails("A rescue delay under 15s", CreateInput(withRescue(Route(v4), "5s")), "(rule rescue_after)"),
		func(r Route) any { return CreateInput(r) }),
	refuse(behavior.Write("update", Update).AdminOnly().
		Describe("Change the gateway or the metric of a route").
		Explain("Writes the route over the one osapi has to the same destination, in the "+
			"netplan file or in the profile of NetworkManager of the interface, and applies it. "+
			"A destination osapi has no route to is not found: create adds it.").
		Example("A new gateway and metric",
			UpdateInput{
				Name:        "osapi0",
				Destination: "203.0.113.0/24",
				Via:         "198.51.100.2",
				Metric:      10,
			},
			Result{Destination: v4.Destination, Changed: true},
			writes(
				behavior.After(v4),
				behavior.Wrote(osapi0File, routesHead+
					"        - to: 203.0.113.0/24\n          via: 198.51.100.2\n          metric: 10\n"),
				behavior.Reads(
					ListInput{Name: "osapi0"},
					Entry{Destination: "203.0.113.0/24", Gateway: "198.51.100.2", Metric: 10},
				),
			)...,
		).
		Example("A new gateway, in the profile of NetworkManager",
			UpdateInput{
				Name:        "osapi0",
				Destination: "203.0.113.0/24",
				Via:         "198.51.100.2",
				Metric:      10,
			},
			Result{Destination: v4.Destination, Changed: true},
			nmWrites(
				behavior.After(v4),
				behavior.Wrote(netconfig.KeyfileOf("osapi0"), osapi0Keyfile(netconfig.Route{
					Destination: "203.0.113.0/24", Via: "198.51.100.2", Metric: 10,
				})),
				behavior.Reads(
					ListInput{Name: "osapi0"},
					Entry{Destination: "203.0.113.0/24", Gateway: "198.51.100.2", Metric: 10},
				),
			)...,
		).
		Fails("A destination osapi has no route to", UpdateInput(v4), "not found", osapi0Host...).
		Fails("A gateway that the interface cannot reach",
			UpdateInput{Name: "osapi0", Destination: "203.0.113.0/24", Via: "192.0.2.1"},
			"osapi0 cannot reach the gateway 192.0.2.1",
			append(slices.Clone(osapi0Host), behavior.After(v4))...).
		Fails("A rescue delay over 10m", UpdateInput(withRescue(Route(v4), "11m")), "(rule rescue_after)").
		Fails("A default route",
			UpdateInput{Name: "osapi0", Destination: "::/0", Via: "2001:db8::1"},
			"(rule not_default_route)"),
		func(r Route) any { return UpdateInput(r) }),
	behavior.Write("delete", Delete).AdminOnly().
		Describe("Drop a route that osapi wrote").
		Explain("Drops the route from the interface's netplan file, or from its profile of "+
			"NetworkManager, and applies what is left; the last route removes the netplan "+
			"file. A route osapi does not have does not change.").
		Example("One of two routes", DeleteInput{Name: "osapi0", Destination: v4.Destination},
			Result{Destination: v4.Destination, Changed: true},
			writes(
				behavior.After(v4),
				behavior.After(v6),
				behavior.Wrote(osapi0File, routesHead+v6YAML),
				behavior.ReadsNone(ListInput{Name: "osapi0"}, Entry{Destination: "203.0.113.0/24"}, "destination"),
			)...,
		).
		Example("The last route", DeleteInput{Name: "osapi0", Destination: v4.Destination},
			Result{Destination: v4.Destination, Changed: true},
			append(
				slices.Clone(osapi0Host),
				onDebian,
				behavior.After(v4),
				behavior.Removed(osapi0File),
				behavior.Ran("netplan", "apply"),
				behavior.ReadsNone(ListInput{Name: "osapi0"}, Entry{Destination: "203.0.113.0/24"}, "destination"),
			)...,
		).
		Example("One of two routes, in the profile of NetworkManager",
			DeleteInput{Name: "osapi0", Destination: v4.Destination},
			Result{Destination: v4.Destination, Changed: true},
			nmWrites(
				behavior.After(v4),
				behavior.After(v6),
				behavior.Wrote(netconfig.KeyfileOf("osapi0"), osapi0Keyfile(v6Route)),
				behavior.ReadsNone(ListInput{Name: "osapi0"}, Entry{Destination: "203.0.113.0/24"}, "destination"),
			)...,
		).
		Example("A route osapi does not have", DeleteInput{Name: "osapi0", Destination: v4.Destination},
			Result{Destination: v4.Destination},
			behavior.ReadsNone(ListInput{Name: "osapi0"}, Entry{Destination: "203.0.113.0/24"}, "destination"),
		).
		Fails("A destination that is not CIDR", DeleteInput{Name: "osapi0", Destination: "192.0.2.0"},
			"destination").
		Fails("A name that is not an interface name", DeleteInput{Name: "eth0;reboot", Destination: v4.Destination},
			"name").
		Fails("A rescue delay that is not a duration",
			DeleteInput{
				Name:        "osapi0",
				Destination: v4.Destination,
				RescueAfter: "soon",
			}, "rescue_after").
		Fails("A rescue delay under 15s",
			DeleteInput{
				Name:        "osapi0",
				Destination: v4.Destination,
				RescueAfter: "5s",
			}, "(rule rescue_after)"),
))

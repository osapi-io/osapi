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

// Package sysctl is the sysctl behavior: kernel parameters osapi writes to
// /etc/sysctl.d and applies.
//
// The files follow the layout every behavior has (see docs/docs/sidebar/
// development/behaviors.md): behavior.go is the definition, types.go the
// input and output types, methods.go the methods, provider.go the interface
// each platform implements, and gen/ what osapi generates from them.
//
//nolint:goconst // the example data of the definition
package sysctl

import (
	"path"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/validation/rule"
)

// keyPattern is a sysctl parameter name: letters, digits, dots, underscores
// and hyphens. A slash or a space is refused, so a key cannot leave the
// directory in a file name. The first character is a letter or a digit, so
// sysctl does not read the key as an option, such as -p. Each dot is between
// two parts that are not empty: sysctl -w sets net..ipv4.ip_default_ttl as
// net.ipv4.ip_default_ttl, but the patterns of network and refused do not
// match the first spelling.
const keyPattern = `^[a-zA-Z0-9][a-zA-Z0-9_-]*(\.[a-zA-Z0-9_-]+)*$`

var keyRE = pattern.New(keyPattern)

// network are the parameters under net. that can cut the host off from
// osapi, as path.Match patterns: a usual value of each changes the
// addresses or the routes of the host, the hop limit of its packets, or
// which packets and neighbors it answers
// (Documentation/networking/ip-sysctl.rst). A tuning key, such as
// net.core.*, net.ipv4.tcp_* or net.ipv4.ip_nonlocal_bind, is not one.
// net.ipv4.ip_forward is not one either: a host of containers sets it.
var network = []string{
	"net.ipv[46].conf.*.forwarding",
	"net.ipv[46].conf.*.accept_redirects",
	"net.ipv4.conf.*.secure_redirects",
	"net.ipv4.conf.*.send_redirects",
	"net.ipv4.conf.*.rp_filter",
	"net.ipv4.conf.*.arp_*",
	"net.ipv6.conf.*.disable_ipv6",
	"net.ipv6.conf.*.accept_ra*",
	"net.ipv6.conf.*.autoconf",
	"net.ipv6.conf.*.addr_gen_mode",
	"net.ipv6.conf.*.hop_limit",
	"net.ipv4.ip_default_ttl",
}

// networkSafe reports whether no pattern of network matches key. A pattern
// that does not parse matches each key, as in checkRefused.
func networkSafe(
	key string,
) bool {
	return !slices.ContainsFunc(network, func(p string) bool {
		ok, err := path.Match(p, key)

		return ok || err != nil
	})
}

// Behavior is the sysctl definition. Everything else, the routes, the agent's
// dispatch, the CLI commands, the spec and the docs, is built from it.
var Behavior = behavior.Register(behavior.Define(
	Name, "Kernel parameters, written to sysctl.d files and applied",
	behavior.Node,
	behavior.Config(defaults),
	behavior.Requires(managedfile.Behavior),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	// Root writes the conf files and sets the parameters, through these
	// steps. To set a kernel parameter is root equivalent.
	behavior.Options(steps()...),
	// The apply step writes /proc/sys, which the sandbox of the agent keeps
	// read-only.
	behavior.Relaxes(behavior.ProtectKernelTunables),
	// The conf files, in the default directory. behaviors.sysctl.dir can
	// move them.
	behavior.Writes(DefaultDir+"/osapi-*.conf"),
	behavior.API,
	behavior.Area(area.Config),
	behavior.CLI,
	behavior.Validator("sysctl_key", keyRE.MatchString,
		func(t rule.Target) { t.Pattern(keyPattern) },
		"is not a valid sysctl key: it starts with a letter or a digit, has only letters, "+
			"digits, dots, underscores and hyphens, and has no two dots together and no dot at the end"),
	// sysctl_value and sysctl_settable are what the steps of sysctl allow as
	// root, so the API refuses the rest and sends no job.
	behavior.Validator("sysctl_value", confValue.MatchString,
		func(t rule.Target) { t.Pattern(`^` + stepValue + `$`) },
		"is not a value that sysctl sets: it starts with a letter, a digit or _, and has "+
			"up to 64 letters, digits, _, dots, spaces and tabs"),
	behavior.Validator("sysctl_settable", func(k string) bool { return checkRefused(k) == nil },
		func(t rule.Target) {
			t.Describe("osapi does not set a parameter that makes the kernel run a program as " +
				"root, or that weakens a defense of the host: " + strings.Join(refused, ", ") + ".")
		},
		"is a kernel parameter that osapi refuses to set"),
	// sysctl_network keeps osapi in contact with the host, unless the
	// caller sets allow_disruptive. delete does not use it: it puts back the
	// value from before osapi set the key.
	behavior.Validator("sysctl_network", networkSafe,
		func(t rule.Target) {
			t.Describe("Without allow_disruptive, osapi does not set a network parameter that " +
				"can cut the host off from osapi: " + strings.Join(network, ", ") + ".")
		},
		"is a network parameter that can cut the host off from osapi: a usual value changes "+
			"the addresses or the routes of the host, the hop limit of its packets, or the packets "+
			"and the neighbors that it answers. Set allow_disruptive (--allow-disruptive) to set "+
			"it, or set it on the host by hand with a timer that puts the old value back "+
			"(Sysctl management, Network parameters)"),
	behavior.Read("list", List).
		Describe("List the kernel's parameters and which osapi manages").
		Explain("Lists every parameter the kernel shows under /proc/sys, with its current "+
			"value, as sysctl -a does, and marks the ones osapi manages. A prefix, such as "+
			"net.ipv4, limits the list to that part of the tree. The kernel can lack a "+
			"parameter that osapi manages, for example when its module is not loaded. "+
			"Then the list shows the value that osapi wrote.").
		Example("Every parameter, and which osapi manages", ListInput{}, []Entry{
			{Key: "kernel.panic", Value: "0"},
			{Key: "net.ipv4.ip_forward", Value: "1", Managed: true},
			{Key: "net.ipv4.ping_group_range", Value: "0 2147483647"},
		}, kernel()...).
		Example("One part of the tree", ListInput{Prefix: "net.ipv4"}, []Entry{
			{Key: "net.ipv4.ip_forward", Value: "1", Managed: true},
			{Key: "net.ipv4.ping_group_range", Value: "0 2147483647"},
		}, kernel()...).
		Example("A managed parameter the kernel does not have right now",
			ListInput{Prefix: "net.bridge"}, []Entry{
				{Key: "net.bridge.bridge-nf-call-iptables", Value: "1", Managed: true},
			},
			behavior.After(CreateInput{Key: "net.bridge.bridge-nf-call-iptables", Value: "1"}),
		).
		Fails("A prefix that is not a parameter name", ListInput{Prefix: "../etc"},
			"invalid sysctl key"),
	behavior.Read("get", Get).Key("key").
		Describe("Get a kernel parameter's current value, and whether osapi manages it").
		Example("A parameter osapi manages", GetInput{Key: "vm.swappiness"},
			Entry{Key: "vm.swappiness", Value: "10", Managed: true},
			behavior.After(CreateInput{Key: "vm.swappiness", Value: "10"}),
			behavior.Exists(proc("vm.swappiness"), "10\n"),
		).
		Example("A parameter osapi does not manage", GetInput{Key: "vm.swappiness"},
			Entry{Key: "vm.swappiness", Value: "60"},
			behavior.Exists(proc("vm.swappiness"), "60\n"),
		).
		Example("A value of several fields", GetInput{Key: "net.ipv4.ping_group_range"},
			Entry{Key: "net.ipv4.ping_group_range", Value: "0 2147483647"},
			behavior.Exists(proc("net.ipv4.ping_group_range"), "0\t2147483647\n"),
		).
		Example("A managed parameter the kernel does not have right now",
			GetInput{Key: "net.bridge.bridge-nf-call-iptables"},
			Entry{Key: "net.bridge.bridge-nf-call-iptables", Value: "1", Managed: true},
			behavior.After(CreateInput{Key: "net.bridge.bridge-nf-call-iptables", Value: "1"}),
		).
		Fails("A parameter the kernel does not have", GetInput{Key: "vm.nosuch"}, "not found").
		Fails("No key", GetInput{}, "key must not be empty").
		Fails("A key that is not a parameter name", GetInput{Key: "vm.swappiness;reboot"},
			"invalid sysctl key").
		Fails("A key holding a value", GetInput{Key: "vm.swappiness=1"}, "invalid sysctl key"),
	behavior.Write("create", Create).AdminOnly().
		Describe("Manage a kernel parameter and apply it").
		Explain("Writes osapi-net.ipv4.ip_forward.conf for net.ipv4.ip_forward to behaviors.sysctl.dir, /etc/sysctl.d by default, "+
			"and sets it with sysctl -w. Root does both, in the privileged steps of sysctl, "+
			"which refuse the parameters that make the kernel run a program as root, such as "+
			"kernel.core_pattern. To set a kernel parameter is root equivalent. "+
			"The API refuses a network parameter that can cut the host off from osapi, "+
			"such as net.ipv6.conf.all.forwarding, unless allow_disruptive is set. "+
			"The file keeps the value that the kernel had before osapi first set the parameter, "+
			"on a # Before: line. A delete puts that value back. "+
			"It fails when sysctl -w fails, because the value is not set. "+
			"A second run with the same value changes nothing and reports changed: false. "+
			"If the kernel has a different value, for example after a failed apply, "+
			"it applies the value again.").
		Example("Turn on IP forwarding",
			CreateInput{Key: "net.ipv4.ip_forward", Value: "1"},
			MutationResult{Key: "net.ipv4.ip_forward", Changed: true},
			behavior.Wrote(conf("net.ipv4.ip_forward"), "net.ipv4.ip_forward = 1\n"),
			behavior.Ran("sysctl", "-e", "-w", "net.ipv4.ip_forward=1"),
			behavior.Reads(GetInput{Key: "net.ipv4.ip_forward"}, Entry{Key: "net.ipv4.ip_forward", Value: "1", Managed: true}),
		).
		Example("A network parameter that can cut the host off, with allow_disruptive",
			CreateInput{Key: "net.ipv6.conf.all.forwarding", Value: "1", AllowDisruptive: true},
			MutationResult{Key: "net.ipv6.conf.all.forwarding", Changed: true},
			behavior.Wrote(conf("net.ipv6.conf.all.forwarding"), "net.ipv6.conf.all.forwarding = 1\n"),
			behavior.Ran("sysctl", "-e", "-w", "net.ipv6.conf.all.forwarding=1"),
			behavior.Reads(GetInput{Key: "net.ipv6.conf.all.forwarding"},
				Entry{Key: "net.ipv6.conf.all.forwarding", Value: "1", Managed: true}),
		).
		Fails("No key", CreateInput{Value: "1"}, "key must not be empty").
		Fails("A key that is not a parameter name",
			CreateInput{Key: "../etc/passwd", Value: "1"}, "invalid sysctl key").
		Fails("A key that would read as a flag",
			CreateInput{Key: "-w", Value: "1"}, "invalid sysctl key").
		Fails("A key that would be a hidden file",
			CreateInput{Key: ".hidden", Value: "1"}, "invalid sysctl key").
		Fails("No value", CreateInput{Key: "vm.swappiness"}, "value must not be empty").
		Fails("A value on two lines",
			CreateInput{Key: "vm.swappiness", Value: "10\nkernel.panic = 0"}, "sysctl_value").
		Fails("A parameter that makes the kernel run a program as root",
			CreateInput{Key: coreDumpPattern, Value: "core"},
			"sysctl_settable").
		Fails("A network parameter that can cut the host off",
			CreateInput{Key: "net.ipv6.conf.all.forwarding", Value: "1"}, "sysctl_network").
		Fails("A key over 128 characters",
			CreateInput{Key: strings.Repeat("a", 129), Value: "1"}, "max").
		Fails("A value that sysctl does not set, such as a path",
			CreateInput{Key: "vm.swappiness", Value: "/bin/sh"}, "sysctl_value"),
	behavior.Write("update", Update).AdminOnly().Key("key").
		Describe("Set a kernel parameter, manage it, and apply it").
		Explain("The same as create, addressed by the parameter: osapi manages the parameter "+
			"from then on whether it did before or not. Setting the value it already has "+
			"reports changed: false. A parameter that the kernel does not have, and that "+
			"osapi does not manage, is not found: create it.").
		Example("Lower swappiness",
			UpdateInput{Key: "vm.swappiness", Value: "10"},
			MutationResult{Key: "vm.swappiness", Changed: true},
			behavior.After(CreateInput{Key: "vm.swappiness", Value: "60"}),
			behavior.Wrote(conf("vm.swappiness"), "vm.swappiness = 10\n"),
			behavior.Ran("sysctl", "-e", "-w", "vm.swappiness=10"),
			behavior.Reads(GetInput{Key: "vm.swappiness"}, Entry{Key: "vm.swappiness", Value: "10", Managed: true}),
		).
		Example("A parameter osapi did not manage",
			UpdateInput{Key: "vm.swappiness", Value: "10"},
			MutationResult{Key: "vm.swappiness", Changed: true},
			behavior.Exists(proc("vm.swappiness"), "60\n"),
			behavior.ExistsAfter("sysctl -e -w vm.swappiness=10", proc("vm.swappiness"), "10\n"),
			behavior.Wrote(conf("vm.swappiness"), BeforePrefix+"60\nvm.swappiness = 10\n"),
			behavior.Ran("sysctl", "-e", "-w", "vm.swappiness=10"),
			behavior.Reads(GetInput{Key: "vm.swappiness"}, Entry{Key: "vm.swappiness", Value: "10", Managed: true}),
		).
		Example("A network parameter that can cut the host off, with allow_disruptive",
			UpdateInput{Key: "net.ipv4.conf.all.rp_filter", Value: "2", AllowDisruptive: true},
			MutationResult{Key: "net.ipv4.conf.all.rp_filter", Changed: true},
			behavior.After(CreateInput{Key: "net.ipv4.conf.all.rp_filter", Value: "1", AllowDisruptive: true}),
			behavior.Wrote(conf("net.ipv4.conf.all.rp_filter"), "net.ipv4.conf.all.rp_filter = 2\n"),
			behavior.Ran("sysctl", "-e", "-w", "net.ipv4.conf.all.rp_filter=2"),
			behavior.Reads(GetInput{Key: "net.ipv4.conf.all.rp_filter"},
				Entry{Key: "net.ipv4.conf.all.rp_filter", Value: "2", Managed: true}),
		).
		Fails("No key", UpdateInput{Value: "10"}, "key must not be empty").
		Fails("A key that is not a parameter name",
			UpdateInput{Key: "vm.swappiness;reboot", Value: "1"}, "invalid sysctl key").
		Fails("A key holding a value",
			UpdateInput{Key: "vm.swappiness=1", Value: "1"}, "invalid sysctl key").
		Fails("No value", UpdateInput{Key: "vm.swappiness"}, "value must not be empty").
		Fails("A key over 128 characters",
			UpdateInput{Key: strings.Repeat("a", 129), Value: "1"}, "max").
		Fails("A parameter that makes the kernel run a program as root",
			UpdateInput{Key: coreDumpPattern, Value: "core"}, "sysctl_settable").
		Fails("A network parameter that can cut the host off",
			UpdateInput{Key: "net.ipv4.conf.all.rp_filter", Value: "1"}, "sysctl_network").
		Fails("A value on two lines",
			UpdateInput{Key: "vm.swappiness", Value: "10\nkernel.panic = 0"}, "sysctl_value"),
	behavior.Write("delete", Delete).AdminOnly().Key("key").
		Describe("Stop the management of a kernel parameter").
		Explain("Sets the parameter back to the value on the # Before: line of the file that "+
			"osapi wrote for it. Then it removes the file and reloads with sysctl --system. "+
			"When a different file that sysctl --system reads sets the key, the delete puts "+
			"back nothing, and the reload sets the value of that file. Without a # Before: "+
			"line, the parameter keeps its current value until the next reboot. "+
			"A delete of a parameter that osapi does not manage reports changed: false.").
		Example("Remove a parameter", DeleteInput{Key: "vm.swappiness"},
			MutationResult{Key: "vm.swappiness", Changed: true},
			behavior.After(CreateInput{Key: "vm.swappiness", Value: "10"}),
			behavior.Removed(conf("vm.swappiness")),
			behavior.Ran("sysctl", "--system"),
			behavior.Reads(GetInput{Key: "vm.swappiness"}, Entry{Key: "vm.swappiness"}, "key", "managed"),
		).
		Example("A parameter osapi does not manage", DeleteInput{Key: "vm.swappiness"},
			MutationResult{Key: "vm.swappiness"},
			behavior.Reads(GetInput{Key: "vm.swappiness"}, Entry{Key: "vm.swappiness"}, "key", "managed"),
		).
		Example("A parameter osapi already stopped managing", DeleteInput{Key: "vm.swappiness"},
			MutationResult{Key: "vm.swappiness"},
			behavior.After(CreateInput{Key: "vm.swappiness", Value: "10"}),
			behavior.After(DeleteInput{Key: "vm.swappiness"}),
			behavior.Reads(GetInput{Key: "vm.swappiness"}, Entry{Key: "vm.swappiness"}, "key", "managed"),
		).
		Fails("No key", DeleteInput{}, "key must not be empty").
		Fails("A key that is not a parameter name", DeleteInput{Key: "vm.swappiness;reboot"},
			"invalid sysctl key").
		Fails("A key holding a value", DeleteInput{Key: "vm.swappiness=1"}, "invalid sysctl key"),
))

// conf is the file a parameter is written to under the default directory,
// for the examples.
func conf(
	key string,
) string {
	return DefaultDir + "/osapi-" + key + ".conf"
}

// proc is the file the kernel shows a parameter in, for the examples.
func proc(
	key string,
) string {
	return ProcDir + "/" + strings.ReplaceAll(key, ".", "/")
}

// kernel is a host with three parameters, one of which osapi manages, for
// the list examples. A file under the tree's root is a parameter too; a
// directory is not.
func kernel() []behavior.HostOption {
	return []behavior.HostOption{
		behavior.Exists(proc("kernel.panic"), "0\n"),
		behavior.Exists(proc("net.ipv4.ip_forward"), "1\n"),
		behavior.Exists(proc("net.ipv4.ping_group_range"), "0\t2147483647\n"),
		behavior.After(CreateInput{Key: "net.ipv4.ip_forward", Value: "1"}),
	}
}

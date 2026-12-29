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

// Package ntp is the ntp behavior: the NTP servers that chrony uses, and
// its sync status.
//
//nolint:goconst // the example data of the definition
package ntp

import (
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// serverPattern is an NTP server as chrony's server directive takes it: a
// hostname, an IPv4 address or an IPv6 address. A space or a line break is
// not one, so a server cannot add a directive of its own to the file.
const serverPattern = "^" + serverName + "$"

// serverName is serverPattern with no anchors.
const serverName = `[A-Za-z0-9][A-Za-z0-9.:-]{0,252}`

// ntpReadBack is why no read shows what a write of the servers changed:
// ntp get answers the sources that chrony resolved, as addresses, and not
// the names that the write set.
var ntpReadBack = behavior.NoReadBack("ntp get answers the sources that chrony resolved, " +
	"as addresses, and not the names of the servers that the write set")

var serverRE = pattern.New(serverPattern)

// The chronyc output of a host that is synchronized to time.cloudflare.com.
const (
	tracking = "Reference ID    : A29FC801 (time.cloudflare.com)\n" +
		"Stratum         : 3\n" +
		"System time     : 0.000003422 seconds fast of NTP time\n" +
		"Leap status     : Normal\n"
	sources = "^,*,time.cloudflare.com,3,6,377,12,0.000001,0.000002,0.001\n" +
		"^,+,0.pool.ntp.org,2,6,377,13,0.000004,0.000005,0.002\n"
)

// chronyUser is the user of chrony on Debian and Ubuntu. Only the Debian
// family runs chronyc as root: SUSE and the RHEL family restart chronyd.
const chronyUser = "_chrony"

// confdir is a chrony config that reads confDir, as the stock config of
// openSUSE does. A stock config of the RHEL family does not have it.
const confdir = "confdir /etc/chrony.d /usr/etc/chrony.d\n"

// stockRHEL is a stock chrony config of the RHEL family: it reads no
// directory under /etc.
const stockRHEL = "pool 2.fedora.pool.ntp.org iburst\nsourcedir /run/chrony-dhcp\n"

// Host options of the examples of each family.
var (
	onDebian = behavior.OnPlatform(behavior.PlatformDebian)
	// SUSE keeps its stock config in /usr/etc.
	onSUSE = []behavior.ExampleOption{
		behavior.OnPlatform(behavior.PlatformSUSE),
		behavior.Exists("/usr/etc/chrony.conf", confdir),
	}
	// A RHEL host whose config reads confDir already.
	onRHEL = []behavior.ExampleOption{
		behavior.OnPlatform(behavior.PlatformLinux),
		behavior.Exists(chronyConf, stockRHEL+confdir),
	}
	// A RHEL host with the stock config, which reads no directory.
	onStockRHEL = []behavior.ExampleOption{
		behavior.OnPlatform(behavior.PlatformLinux),
		behavior.Exists(chronyConf, stockRHEL),
	}
)

// restart is the command that makes chrony read confFile. resetFailed runs
// before it: it clears the start limit of chronyd, 5 starts in 10 seconds
// by default, which a few changes in a row reach.
var (
	restart     = []string{"systemctl", "restart", "chronyd"}
	resetFailed = []string{"systemctl", "reset-failed", "chronyd"}
)

// Behavior is the ntp definition. chronyc reads the sync status, which is
// the live state of chrony and not a fact of the host; the servers that
// osapi sets go to one file through managedfile: under
// /etc/chrony/sources.d on the Debian family, and under /etc/chrony.d on
// SUSE and the RHEL family.
var Behavior = behavior.Register(behavior.Define(
	"ntp", "The NTP servers of chrony, and its sync status",
	behavior.Title("NTP"),
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaConfig),
	behavior.CLI,
	behavior.Requires(managedfile.Behavior),
	behavior.Platform(behavior.PlatformDebian, newLinux),
	behavior.Platform(behavior.PlatformSUSE, newLinux),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Runs("chronyc"),
	// chronyc makes its client socket in /run/chrony, which is chrony's
	// and 0700, to send a command to chronyd. Without the socket, it falls
	// back to UDP, and chronyd refuses the command: "501 Not authorised".
	// chronyd takes commands on its socket from root and from its own
	// user, so the call runs as that user, with no capability.
	behavior.RootOnPlatform(behavior.PlatformDebian, "chronyc", "reload", "sources").
		As(chronyUser).
		Writes("/run/chrony/*"),
	// chronyc reload sources reads a directory of sources only. On SUSE and
	// the RHEL family, chrony reads confDir at its start only.
	behavior.RootOnPlatform(behavior.PlatformSUSE, "systemctl", "reset-failed", "chronyd").
		WritesNothing(),
	behavior.RootOnPlatform(behavior.PlatformLinux, "systemctl", "reset-failed", "chronyd").
		WritesNothing(),
	behavior.RootOnPlatform(behavior.PlatformSUSE, "systemctl", "restart", "chronyd").
		WritesNothing(),
	behavior.RootOnPlatform(behavior.PlatformLinux, "systemctl", "restart", "chronyd").
		WritesNothing(),
	behavior.Writes(debSourcesFile, confFile, chronyConf),
	// Root adds the confdir line to the config of the RHEL family.
	confdirStep(),
	// Root writes the file of the servers, through these steps, and checks
	// that each line is a server line.
	behavior.Options(managedfile.StepsChecked(false, checkSources, debSourcesFile, confFile)...),
	behavior.Validator("ntp_server", serverRE.MatchString,
		func(t behavior.Target) { t.Pattern(serverPattern) },
		"is not a hostname or an IP address"),
	behavior.Read("get", Get).
		NotAFact("the sync status and the sources are the live state of chrony, not a fact of the host").
		Describe("Get the sync status of chrony and its sources").
		Explain("Reads chronyc tracking, for whether chrony is synchronized, its stratum, "+
			"its offset from NTP time and the source that it follows, and chronyc "+
			"sources, for each source that it has.").
		Example("A host synchronized to time.cloudflare.com", GetInput{},
			Status{
				Synchronized:  true,
				Stratum:       3,
				Offset:        "+0.000003422s",
				CurrentSource: "time.cloudflare.com",
				Servers:       []string{"time.cloudflare.com", "0.pool.ntp.org"},
			},
			behavior.Prints("chronyc tracking", tracking),
			behavior.Prints("chronyc -c sources", sources),
		).
		Example("A host that chrony does not synchronize", GetInput{},
			Status{Offset: "-0.000001834s"},
			behavior.Prints("chronyc tracking",
				"System time     : 0.000001834 seconds slow of NTP time\n"+
					"Leap status     : Not synchronised\n"),
			behavior.Prints("chronyc -c sources", ""),
		),
	behavior.Write("create", Create).AdminOnly().
		Describe("Set the NTP servers that chrony uses").
		Explain("Writes a server line for each server. On the Debian family, it writes "+
			debSourcesFile+" and reloads the sources with chronyc reload sources. On SUSE "+
			"and the RHEL family, it writes "+confFile+" and restarts chronyd, because "+
			"chrony reads that directory only at its start. systemctl reset-failed chronyd "+
			"runs before the restart, so that a few changes in a row do not reach the start "+
			"limit of chronyd. The stock config of openSUSE "+
			"reads "+confDir+". The stock config of the RHEL family does not, so the write "+
			"adds the line confdir "+confDir+" to "+chronyConf+" one time. The config "+
			"keeps its mode, its owner and its SELinux label, and the line stays after a "+
			"delete. A file that has the same servers does not change, and reports "+
			"changed: false.").
		Example("Set two servers", CreateInput{Servers: []string{"0.pool.ntp.org", "1.pool.ntp.org"}},
			Result{Changed: true},
			onDebian,
			behavior.Wrote(debSourcesFile, "server 0.pool.ntp.org iburst\nserver 1.pool.ntp.org iburst\n"),
			behavior.Ran("chronyc", "reload", "sources"),
			ntpReadBack,
		).
		Example("Set a server on SUSE", CreateInput{Servers: []string{"0.pool.ntp.org"}},
			Result{Changed: true},
			append(onSUSE,
				behavior.Wrote(confFile, "server 0.pool.ntp.org iburst\n"),
				behavior.Ran(resetFailed[0], resetFailed[1:]...),
				behavior.Ran(restart[0], restart[1:]...),
				ntpReadBack,
			)...,
		).
		Example("Set a server on the RHEL family, whose stock config gets the confdir line",
			CreateInput{Servers: []string{"0.pool.ntp.org"}},
			Result{Changed: true},
			append(onStockRHEL,
				behavior.Wrote(confFile, "server 0.pool.ntp.org iburst\n"),
				behavior.Wrote(chronyConf, stockRHEL+confdirLines),
				behavior.Ran(resetFailed[0], resetFailed[1:]...),
				behavior.Ran(restart[0], restart[1:]...),
				ntpReadBack,
			)...,
		).
		Example("Set a server on the RHEL family, whose config reads "+confDir+" already",
			CreateInput{Servers: []string{"0.pool.ntp.org"}},
			Result{Changed: true},
			append(onRHEL,
				behavior.Wrote(confFile, "server 0.pool.ntp.org iburst\n"),
				behavior.Wrote(chronyConf, stockRHEL+confdir),
				behavior.Ran(resetFailed[0], resetFailed[1:]...),
				behavior.Ran(restart[0], restart[1:]...),
				ntpReadBack,
			)...,
		).
		Example("The servers that the host has", CreateInput{Servers: []string{"0.pool.ntp.org"}},
			Result{},
			onDebian,
			behavior.After(CreateInput{Servers: []string{"0.pool.ntp.org"}}),
			ntpReadBack,
		).
		Fails("A config of SUSE in /usr that reads no directory",
			CreateInput{Servers: []string{"0.pool.ntp.org"}},
			"/usr/etc/chrony.conf does not read /etc/chrony.d, and osapi does not change a config under /usr",
			behavior.OnPlatform(behavior.PlatformSUSE),
			behavior.Exists("/usr/etc/chrony.conf", "pool 2.opensuse.pool.ntp.org iburst\n")).
		Fails("A host with no chrony config", CreateInput{Servers: []string{"0.pool.ntp.org"}},
			"the host has no chrony config", behavior.OnPlatform(behavior.PlatformLinux)).
		Fails("A chrony config that the agent cannot read",
			CreateInput{Servers: []string{"0.pool.ntp.org"}}, "read /etc/chrony.conf",
			behavior.OnPlatform(behavior.PlatformLinux),
			behavior.Exists("/etc/chrony.conf/x", "")).
		Fails("No servers", CreateInput{}, "required").
		Fails("An empty list of servers", CreateInput{Servers: []string{}}, "min").
		Fails("A server with a directive after it",
			CreateInput{Servers: []string{"0.pool.ntp.org iburst\nallow all"}},
			"is not a hostname or an IP address").
		Fails("More than 16 servers", CreateInput{Servers: make17()}, "max"),
	behavior.Write("update", Update).AdminOnly().
		Describe("Replace the NTP servers that osapi set").
		Explain("The same as create, for servers that osapi set already. It fails with "+
			"not found when osapi set none. The servers that the file has already "+
			"report changed: false.").
		Example("Replace the servers", UpdateInput{Servers: []string{"time.cloudflare.com"}},
			Result{Changed: true},
			onDebian,
			behavior.After(CreateInput{Servers: []string{"0.pool.ntp.org"}}),
			behavior.Wrote(debSourcesFile, "server time.cloudflare.com iburst\n"),
			behavior.Ran("chronyc", "reload", "sources"),
			ntpReadBack,
		).
		Example("Replace the servers on SUSE", UpdateInput{Servers: []string{"time.cloudflare.com"}},
			Result{Changed: true},
			append(onSUSE,
				behavior.After(CreateInput{Servers: []string{"0.pool.ntp.org"}}),
				behavior.Wrote(confFile, "server time.cloudflare.com iburst\n"),
				behavior.Ran(resetFailed[0], resetFailed[1:]...),
				behavior.Ran(restart[0], restart[1:]...),
				ntpReadBack,
			)...,
		).
		Example("Replace the servers on the RHEL family", UpdateInput{Servers: []string{"time.cloudflare.com"}},
			Result{Changed: true},
			append(onRHEL,
				behavior.After(CreateInput{Servers: []string{"0.pool.ntp.org"}}),
				behavior.Wrote(confFile, "server time.cloudflare.com iburst\n"),
				behavior.Ran(resetFailed[0], resetFailed[1:]...),
				behavior.Ran(restart[0], restart[1:]...),
				ntpReadBack,
			)...,
		).
		Example("The servers that the file has", UpdateInput{Servers: []string{"0.pool.ntp.org"}},
			Result{},
			onDebian,
			behavior.After(CreateInput{Servers: []string{"0.pool.ntp.org"}}),
			ntpReadBack,
		).
		Fails("When osapi set no servers", UpdateInput{Servers: []string{"0.pool.ntp.org"}},
			"osapi manages no servers").
		Fails("No servers", UpdateInput{}, "required").
		Fails("An empty list of servers", UpdateInput{Servers: []string{}}, "min").
		Fails("A server with a directive after it",
			UpdateInput{Servers: []string{"0.pool.ntp.org iburst\nallow all"}},
			"is not a hostname or an IP address").
		Fails("More than 16 servers", UpdateInput{Servers: make17()}, "max"),
	behavior.Write("delete", Delete).AdminOnly().
		Describe("Remove the NTP servers that osapi set").
		Explain("Removes the file of the servers, and reloads the sources on the Debian "+
			"family or restarts chronyd on SUSE and the RHEL family, so chrony uses its "+
			"other sources. When osapi set no servers, it reports changed: false.").
		Example("Remove the servers", DeleteInput{}, Result{Changed: true},
			onDebian,
			behavior.After(CreateInput{Servers: []string{"0.pool.ntp.org"}}),
			behavior.Removed(debSourcesFile),
			behavior.Ran("chronyc", "reload", "sources"),
			ntpReadBack,
		).
		Example("Remove the servers on SUSE", DeleteInput{}, Result{Changed: true},
			append(onSUSE,
				behavior.After(CreateInput{Servers: []string{"0.pool.ntp.org"}}),
				behavior.Removed(confFile),
				behavior.Ran(resetFailed[0], resetFailed[1:]...),
				behavior.Ran(restart[0], restart[1:]...),
				ntpReadBack,
			)...,
		).
		Example("Remove the servers on the RHEL family, and keep the confdir line",
			DeleteInput{}, Result{Changed: true},
			append(onStockRHEL,
				behavior.After(CreateInput{Servers: []string{"0.pool.ntp.org"}}),
				behavior.Removed(confFile),
				behavior.Wrote(chronyConf, stockRHEL+confdirLines),
				behavior.Ran(resetFailed[0], resetFailed[1:]...),
				behavior.Ran(restart[0], restart[1:]...),
				ntpReadBack,
			)...,
		).
		Example("When osapi set no servers", DeleteInput{}, Result{},
			ntpReadBack,
		),
))

// make17 is 17 servers, one more than a request may have.
func make17() []string {
	out := make([]string, 17)
	for i := range out {
		out[i] = "0.pool.ntp.org"
	}

	return out
}

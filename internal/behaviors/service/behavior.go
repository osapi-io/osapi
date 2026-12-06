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

// Package service is the service behavior: the services of the host,
// systemd on Linux and launchd on macOS.
package service

import (
	"context"
	"strings"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/behaviors/object"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// booted is a host that systemd booted: gohai runs systemctl only when
// /run/systemd/system exists, where systemd keeps its transient units.
var booted = behavior.Exists(
	"/run/systemd/system/session-1.scope",
	"[Unit]\nDescription=Session 1\n",
)

// The commands that gohai runs to read the services, and what they print on
// the examples' host.
const (
	units = "systemctl list-units --type=service --all --no-pager --plain"
	files = "systemctl list-unit-files --type=service --no-legend --no-pager"

	sshUnit  = "ssh.service loaded active running OpenBSD Secure Shell server\n"
	sshFile  = "ssh.service enabled enabled\n"
	appDead  = "osapi-app.service loaded inactive dead Example app\n"
	appUp    = "osapi-app.service loaded active running Example app\n"
	appOff   = "osapi-app.service disabled enabled\n"
	appOn    = "osapi-app.service enabled enabled\n"
	unitText = "[Unit]\nDescription=Example app\n\n[Service]\nExecStart=/bin/sleep infinity\n\n" +
		"[Install]\nWantedBy=multi-user.target\n"
	// staticText has no [Install] section, so systemd cannot enable it.
	staticText = "[Unit]\nDescription=Example static\n\n[Service]\nExecStart=/bin/sleep infinity\n"
	appPath    = "/etc/systemd/system/osapi-app.service"
)

// ssh is the service of the examples that osapi did not deploy.
var ssh = Entry{
	Name: "ssh", State: "running", Enabled: true,
	Description: "OpenBSD Secure Shell server",
}

// appEntry is the service that the examples deploy, as a read gives it: by
// the name it was deployed with, and managed.
var appEntry = Entry{Name: "app", State: "dead", Description: "Example app", Managed: true}

// stored and deployed are the unit file of the examples: uploaded, then
// deployed with create, so osapi keeps a record of it.
var (
	stored   = behavior.Stored("app.service", unitText, types.ContentRaw)
	deployed = behavior.After(CreateInput{Name: "app", Object: "app.service"})
)

// agentUnit is a unit file with the prefix that osapi did not deploy: the
// agent's own.
var agentUnit = behavior.Exists("/etc/systemd/system/osapi-agent.service", unitText)

// Which hosts an example runs on: systemd, or launchd on a Mac.
var (
	linuxOnly  = behavior.OnPlatform(behavior.PlatformDebian, behavior.PlatformLinux)
	debianOnly = behavior.OnPlatform(behavior.PlatformDebian)
	macOnly    = behavior.OnPlatform(behavior.PlatformDarwin)
)

const (
	lcSystem  = "launchctl print system"
	lcCron    = "\t\t     412      - \tcom.apple.cron\n"
	lcAppUp   = "\t\t     612      - \tio.osapi.app\n"
	lcAppOff  = "\tdisabled services = {\n\t\t\"io.osapi.app\" => disabled\n\t}\n"
	lcAppOn   = "\tdisabled services = {\n\t\t\"io.osapi.app\" => enabled\n\t}\n"
	plistApp  = "/Library/LaunchDaemons/io.osapi.app.plist"
	plistText = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>io.osapi.app</string>
<key>ProgramArguments</key><array><string>/bin/sleep</string><string>86400</string></array>
</dict></plist>
`
	plistV2 = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>io.osapi.app</string>
<key>ProgramArguments</key><array><string>/bin/sleep</string><string>86400</string></array>
<key>KeepAlive</key><true/></dict></plist>
`
)

var (
	cron          = Entry{Name: "com.apple.cron", State: "running", Enabled: true}
	appMac        = Entry{Name: "app", State: "running", Enabled: true, Managed: true}
	storedPlist   = behavior.Stored("app.plist", plistText, types.ContentRaw)
	deployedPlist = behavior.After(CreateInput{Name: "app", Object: "app.plist"})
	agentPlist    = behavior.Exists("/Library/LaunchDaemons/io.osapi.agent.plist", plistText)
)

// lcOut is what launchctl print system prints: the services block with rows,
// and the disabled services block, disabled.
func lcOut(
	rows string,
	disabled string,
) string {
	return "system = {\n\tservices = {\n" + rows + "\t}\n" + disabled + "}\n"
}

// actionReadBack is what a read of the service answers on the live host
// after each action: start and restart leave it running, stop leaves it not
// running, enable and disable set whether it starts at boot.
var actionReadBack = map[string]behavior.HostOption{
	"start":   behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app", State: "running"}),
	"restart": behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app", State: "running"}),
	"stop": behavior.ReadsNone(GetInput{Name: "app"}, Entry{Name: "app", State: "running"},
		"name", "state"),
	"enable":  behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app", Enabled: true}),
	"disable": behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app"}, "name", "enabled"),
}

// macAction is what launchd prints, and runs, for each action on a Mac. A
// live Mac starts from a plist that create deployed: not loaded, and enabled.
var macAction = map[string][]behavior.HostOption{
	"start": {
		behavior.Prints(lcSystem, lcOut(lcCron, "")),
		behavior.PrintsAfter(
			"launchctl kickstart system/io.osapi.app",
			lcSystem,
			lcOut(lcCron+lcAppUp, ""),
		),
		behavior.Ran("launchctl", "bootstrap", "system", plistApp),
		behavior.Ran("launchctl", "kickstart", "system/io.osapi.app"),
	},
	"stop": {
		behavior.After(StartInput{Name: "app"}),
		behavior.Prints(lcSystem, lcOut(lcCron+lcAppUp, "")),
		behavior.PrintsAfter("launchctl bootout system/io.osapi.app", lcSystem, lcOut(lcCron, "")),
		behavior.Ran("launchctl", "bootout", "system/io.osapi.app"),
	},
	"restart": {
		behavior.After(StartInput{Name: "app"}),
		behavior.Prints(lcSystem, lcOut(lcCron+lcAppUp, "")),
		behavior.Ran("launchctl", "kickstart", "-k", "system/io.osapi.app"),
	},
	"enable": {
		behavior.After(DisableInput{Name: "app"}),
		behavior.Prints(lcSystem, lcOut(lcCron, lcAppOff)),
		behavior.PrintsAfter(
			"launchctl enable system/io.osapi.app",
			lcSystem,
			lcOut(lcCron, lcAppOn),
		),
		behavior.Ran("launchctl", "enable", "system/io.osapi.app"),
	},
	"disable": {
		behavior.Prints(lcSystem, lcOut(lcCron, "")),
		behavior.PrintsAfter(
			"launchctl disable system/io.osapi.app",
			lcSystem,
			lcOut(lcCron, lcAppOff),
		),
		behavior.Ran("launchctl", "disable", "system/io.osapi.app"),
	},
}

// unitPaths are the unit files and the plists that osapi writes.
var unitPaths = []string{
	"/etc/systemd/system/osapi-*.service", "/Library/LaunchDaemons/io.osapi.*.plist",
}

// serviceClass is the name of a service as validation's service_name takes
// it, in a unit name or a label of at most 255 characters.
var serviceClass = behavior.Class("[a-zA-Z0-9_@.-]", 1, 240)

// long is a service name over the 240 characters that serviceClass takes.
var long = strings.Repeat("a", 241)

// unitArg is the unit of a service that osapi deployed, as systemctl
// names it.
var unitArg = behavior.Arg(behavior.Lit(prefix), serviceClass, behavior.Lit(".service"))

// labelArg is the daemon of a service that osapi deployed, in the system
// domain of launchd.
var labelArg = behavior.Arg(behavior.Lit("system/"+labelPrefix), serviceClass)

// Behavior is the systemd services of the host. gohai reads every service.
// osapi writes and acts on the services it deploys only: each has a unit file
// /etc/systemd/system/osapi-<name>.service that managedfile has a record of,
// and whose content is an object that a person uploads once with osapi client
// file upload. A unit file with the prefix that osapi did not write, such as
// the agent's own osapi-agent.service, is not osapi's to change.
var Behavior = behavior.Register(behavior.Define(
	"service", "The services of the host: systemd on Linux, launchd on macOS",
	behavior.Node,
	behavior.API,
	behavior.Area(area.Services),
	behavior.CLI,
	behavior.Requires(object.Behavior),
	behavior.Requires(managedfile.Behavior),
	behavior.Platform(behavior.PlatformDebian, newDebian),
	behavior.Platform(behavior.PlatformLinux, newReader),
	behavior.Platform(behavior.PlatformDarwin, newDarwin),
	behavior.Writes(unitPaths...),
	// Root writes the unit or the plist, through these steps. A service
	// runs as root.
	behavior.Options(managedfile.Steps(true, unitPaths...)...),
	behavior.RunsOnPlatform(behavior.PlatformLinux, "systemctl"),
	behavior.RunsOnPlatform(behavior.PlatformDarwin, "launchctl"),
	// Each call acts on a service that osapi deployed only: a unit named
	// osapi-<name>.service, or a daemon labeled io.osapi.<name>. A service
	// runs as root, so each call is root equivalent.
	behavior.RootOnPlatform(behavior.PlatformDebian, "systemctl", "daemon-reload").
		RootEquivalent(),
	behavior.RootOnPlatform(behavior.PlatformDebian, "systemctl", "disable", "--now",
		unitArg).RootEquivalent(),
	behavior.RootOnPlatform(behavior.PlatformDebian, "systemctl",
		behavior.OneOf("start", "stop", "restart", "enable", "disable"), unitArg).
		RootEquivalent(),
	behavior.RootOnPlatform(behavior.PlatformDarwin, "launchctl", "bootstrap", "system",
		behavior.Arg(behavior.Lit(initsys.LaunchdDir+"/"+labelPrefix), serviceClass,
			behavior.Lit(".plist"))).RootEquivalent(),
	behavior.RootOnPlatform(behavior.PlatformDarwin, "launchctl",
		behavior.OneOf("kickstart", "bootout", "enable", "disable"), labelArg).
		RootEquivalent(),
	behavior.RootOnPlatform(behavior.PlatformDarwin, "launchctl", "kickstart", "-k",
		labelArg).RootEquivalent(),
	behavior.Read("list", List).
		Describe("List the services of the host").
		Explain("Lists each service that systemd has loaded, with its state, whether it "+
			"starts at boot and its description, through gohai. A service that osapi "+
			"deployed shows by the name it was deployed with, not its unit's osapi- "+
			"name, and is managed. On a Mac, it lists each daemon that launchd has loaded "+
			"in the system domain, by its label. A daemon that osapi deployed reads by the "+
			"name it was deployed with, app for io.osapi.app.").
		Example("A service that osapi deployed reads by its name", ListInput{},
			[]Entry{ssh, appEntry},
			// Only the Debian writer deploys a service.
			behavior.OnPlatform(behavior.PlatformDebian),
			stored, deployed,
			booted,
			behavior.Prints(units, sshUnit+appDead),
			behavior.Prints(files, sshFile+appOff),
		).
		Example("A host with two services", ListInput{},
			[]Entry{ssh, {Name: "osapi-app", State: "dead", Description: "Example app"}},
			linuxOnly,
			booted,
			behavior.Prints(units, sshUnit+appDead),
			behavior.Prints(files, sshFile+appOff),
		).
		Example("A Mac, with a daemon that osapi deployed", ListInput{},
			[]Entry{cron, appMac},
			macOnly, storedPlist, deployedPlist,
			behavior.Prints(lcSystem, lcOut(lcCron+lcAppUp, "")),
		),
	behavior.Read("get", Get).Key("name").
		Describe("Get one service").
		Explain("Reads one service from the same list, by its name with .service or "+
			"without it. A service that osapi deployed reads by the name it was deployed "+
			"with, such as app, as its writes take it, or by its unit's name, osapi-app. "+
			"A service that systemd has not loaded is not found. On a Mac, a daemon that osapi "+
			"deployed and launchd has not loaded is dead.").
		Example("A running service", GetInput{Name: "ssh"}, ssh,
			linuxOnly,
			behavior.Live("name", behavior.FactSSHService),
			booted,
			behavior.Prints(units, sshUnit),
			behavior.Prints(files, sshFile),
		).
		Example("A name with .service", GetInput{Name: "ssh.service"}, ssh,
			linuxOnly,
			behavior.Live("name", behavior.FactSSHUnit),
			booted,
			behavior.Prints(units, sshUnit),
			behavior.Prints(files, sshFile),
		).
		Example("A service that osapi deployed, by the name it was deployed with",
			GetInput{Name: "app"}, appEntry,
			// Only the Debian writer deploys a service.
			behavior.OnPlatform(behavior.PlatformDebian),
			stored, deployed,
			booted,
			behavior.Prints(units, appDead),
			behavior.Prints(files, appOff),
		).
		Example("A service that osapi deployed, by its unit's name",
			GetInput{Name: "osapi-app"}, appEntry,
			// Only the Debian writer deploys a service.
			behavior.OnPlatform(behavior.PlatformDebian),
			stored, deployed,
			booted,
			behavior.Prints(units, appDead),
			behavior.Prints(files, appOff),
		).
		Example("A daemon on a Mac, by its label", GetInput{Name: "com.apple.cron"}, cron,
			macOnly,
			behavior.Prints(lcSystem, lcOut(lcCron, "")),
		).
		Example("A daemon that osapi deployed and launchd has not loaded",
			GetInput{Name: "app"}, Entry{Name: "app", State: "dead", Enabled: true, Managed: true},
			macOnly, storedPlist, deployedPlist,
			behavior.Prints(lcSystem, lcOut(lcCron, "")),
		).
		Fails("A service that systemd has not loaded", GetInput{Name: "nosuch"}, "not found").
		Fails("A name with a space", GetInput{Name: "a b"}, "Name"),
	behavior.Write("create", Create).AdminOnly().
		On(behavior.PlatformDebian, behavior.PlatformDarwin).
		Describe("Deploy a service").
		Explain("Gets the object from the object store and writes it as the unit file "+
			"of the service, such as /etc/systemd/system/osapi-app.service for app, then reloads systemd. "+
			"A unit file at that path that osapi did not write, such as the agent's own "+
			"osapi-agent.service, is refused. A unit file "+
			"that already has the content does not change. The service does not start: "+
			"start and enable are their own actions. On a Mac, the object is the plist "+
			"of the daemon, /Library/LaunchDaemons/io.osapi.app.plist for app, with the label "+
			"io.osapi.app, and launchd does not load it until start.").
		Example("Deploy a unit file", CreateInput{Name: "app", Object: "app.service"},
			Result{Name: "app", Changed: true},
			debianOnly,
			behavior.Stored("app.service", unitText, types.ContentRaw),
			behavior.Wrote(appPath, unitText),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app", Managed: true}),
		).
		Example("A unit file that has the content", CreateInput{Name: "app", Object: "app.service"},
			Result{Name: "app"},
			debianOnly,
			behavior.Stored("app.service", unitText, types.ContentRaw),
			behavior.After(CreateInput{Name: "app", Object: "app.service"}),
			behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app", Managed: true}),
		).
		Example("Deploy a plist on a Mac", CreateInput{Name: "app", Object: "app.plist"},
			Result{Name: "app", Changed: true},
			macOnly, storedPlist,
			behavior.Wrote(plistApp, plistText),
			behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app", Managed: true}),
		).
		Example("A plist that has the content", CreateInput{Name: "app", Object: "app.plist"},
			Result{Name: "app"},
			macOnly, storedPlist, deployedPlist,
			behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app", Managed: true}),
		).
		Fails("An object the store does not have", CreateInput{Name: "app", Object: "nosuch"}, "not found").
		Fails("A unit file or a plist that osapi did not deploy",
			CreateInput{Name: "agent", Object: "app.service"},
			"osapi did not deploy it", stored, agentUnit, agentPlist).
		Fails("A name over 240 characters",
			CreateInput{Name: long, Object: "app.service"}, "max").
		Fails("No object", CreateInput{Name: "app"}, "Object").
		Fails("An object name over 255 characters",
			CreateInput{Name: "app", Object: strings.Repeat("a", 256)}, "Object").
		Fails("A name with a space", CreateInput{Name: "a b", Object: "app.service"}, "Name").
		Fails("A name that is an option", CreateInput{Name: "--now", Object: "app.service"},
			"not a valid service name"),
	behavior.Write("update", Update).AdminOnly().Key("name").
		On(behavior.PlatformDebian, behavior.PlatformDarwin).
		Describe("Deploy a new unit file for a service").
		Explain("Writes the object as the unit file of a service that osapi deployed, "+
			"then reloads systemd when the file changed. A service that osapi did not "+
			"deploy is not found. On a Mac, it writes the plist, and a daemon that runs keeps "+
			"its old plist until restart.").
		Example("A new unit file", UpdateInput{Name: "app", Object: "app-v2.service"},
			Result{Name: "app", Changed: true},
			debianOnly,
			stored,
			deployed,
			behavior.Stored("app-v2.service", unitText+"Restart=always\n", types.ContentRaw),
			behavior.Wrote(appPath, unitText+"Restart=always\n"),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app", Managed: true}),
		).
		Fails("A service that osapi did not deploy", UpdateInput{Name: "ssh", Object: "app.service"}, "not found").
		Example("A new plist on a Mac", UpdateInput{Name: "app", Object: "app-v2.plist"},
			Result{Name: "app", Changed: true},
			macOnly, storedPlist, deployedPlist,
			behavior.Stored("app-v2.plist", plistV2, types.ContentRaw),
			behavior.Wrote(plistApp, plistV2),
			behavior.Reads(GetInput{Name: "app"}, Entry{Name: "app", Managed: true}),
		).
		Fails("A unit file or a plist that osapi did not deploy",
			UpdateInput{Name: "agent", Object: "app.service"},
			"not found", stored, agentUnit, agentPlist).
		Fails("No object", UpdateInput{Name: "app"}, "Object").
		Fails("An object name over 255 characters",
			UpdateInput{Name: "app", Object: strings.Repeat("a", 256)}, "Object").
		Fails("A name with a space", UpdateInput{Name: "a b", Object: "app.service"}, "Name").
		Fails("A name over 240 characters", UpdateInput{Name: long, Object: "app.service"}, "max").
		Fails("A name that is an option", UpdateInput{Name: "--now", Object: "app.service"},
			"not a valid service name"),
	behavior.Write("delete", Delete).AdminOnly().Key("name").
		On(behavior.PlatformDebian, behavior.PlatformDarwin).
		Describe("Remove a service that osapi deployed").
		Explain("Stops and disables the service, removes its unit file and reloads "+
			"systemd. A service with no unit file does not change. On a Mac, it boots the "+
			"daemon out of launchd when it is loaded, and removes its plist.").
		Example("Remove a service", DeleteInput{Name: "app"},
			Result{Name: "app", Changed: true},
			debianOnly,
			behavior.Stored("app.service", unitText, types.ContentRaw),
			behavior.After(CreateInput{Name: "app", Object: "app.service"}),
			behavior.Removed(appPath),
			behavior.Ran("systemctl", "disable", "--now", "osapi-app.service"),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.ReadsNone(GetInput{Name: "app"}, Entry{Name: "app", Managed: true}, "name", "managed"),
		).
		Example("A service that osapi did not deploy", DeleteInput{Name: "app"},
			Result{Name: "app"},
			behavior.ReadsNone(GetInput{Name: "app"}, Entry{Name: "app", Managed: true}, "name", "managed"),
		).
		Example("A unit file that osapi did not deploy", DeleteInput{Name: "agent"},
			Result{Name: "agent"},
			debianOnly, agentUnit,
			behavior.ReadsNone(GetInput{Name: "agent"}, Entry{Name: "agent", Managed: true}, "name", "managed"),
		).
		Example("Remove a daemon that runs, on a Mac", DeleteInput{Name: "app"},
			Result{Name: "app", Changed: true},
			macOnly, storedPlist, deployedPlist,
			behavior.After(StartInput{Name: "app"}),
			behavior.Prints(lcSystem, lcOut(lcCron+lcAppUp, "")),
			behavior.Ran("launchctl", "bootout", "system/io.osapi.app"),
			behavior.Removed(plistApp),
			behavior.ReadsNone(GetInput{Name: "app"}, Entry{Name: "app", Managed: true}, "name", "managed"),
		).
		Example("A plist that osapi did not deploy", DeleteInput{Name: "agent"},
			Result{Name: "agent"},
			macOnly, agentPlist,
			behavior.ReadsNone(GetInput{Name: "agent"}, Entry{Name: "agent", Managed: true}, "name", "managed"),
		).
		Fails("A name with a space", DeleteInput{Name: "a b"}, "Name").
		Fails("A name over 240 characters", DeleteInput{Name: long}, "max").
		Fails("A name that is an option", DeleteInput{Name: "--now"}, "not a valid service name"),
	action(
		"start",
		Start,
		"Start a service that osapi deployed",
		"Starts the service. A service that runs does not change.",
		StartInput{
			Name: "app",
		},
		appDead,
		appOff,
		appUp,
		appOff,
		StartInput{Name: "ssh"},
		StartInput{Name: "agent"},
		StartInput{Name: "a b"},
		StartInput{Name: "--now"},
		StartInput{Name: long},
	),
	action(
		"stop",
		Stop,
		"Stop a service that osapi deployed",
		"Stops the service. A service that does not run does not change.",
		StopInput{
			Name: "app",
		},
		appUp,
		appOff,
		appDead,
		appOff,
		StopInput{Name: "ssh"},
		StopInput{Name: "agent"},
		StopInput{Name: "a b"},
		StopInput{Name: "--now"},
		StopInput{Name: long},
	),
	action(
		"restart",
		Restart,
		"Restart a service that osapi deployed",
		"Restarts the service. It always changes the host.",
		RestartInput{
			Name: "app",
		},
		appUp,
		appOn,
		appUp,
		appOn,
		RestartInput{Name: "ssh"},
		RestartInput{Name: "agent"},
		RestartInput{Name: "a b"},
		RestartInput{Name: "--now"},
		RestartInput{Name: long},
	),
	action(
		"enable",
		Enable,
		"Make a service that osapi deployed start at boot",
		"Enables the service. A service that is enabled does not change, and nor does a unit "+
			"with no [Install] section, which systemd calls static: it cannot start at boot.",
		EnableInput{
			Name: "app",
		},
		appDead,
		appOff,
		appDead,
		appOn,
		EnableInput{Name: "ssh"},
		EnableInput{Name: "agent"},
		EnableInput{Name: "a b"},
		EnableInput{Name: "--now"},
		EnableInput{Name: long},
	).
		Example("A unit with no [Install] section", EnableInput{Name: "static"},
			Result{Name: "static"},
			debianOnly,
			behavior.Stored("static.service", staticText, types.ContentRaw),
			behavior.After(CreateInput{Name: "static", Object: "static.service"}),
			booted,
			behavior.Prints(units, "osapi-static.service loaded inactive dead Example static\n"),
			behavior.Prints(files, "osapi-static.service static -\n"),
			behavior.Ran("systemctl", "enable", "osapi-static.service"),
			behavior.Reads(GetInput{Name: "static"}, Entry{Name: "static", Managed: true}, "name", "enabled", "managed"),
		),
	action(
		"disable",
		Disable,
		"Make a service that osapi deployed not start at boot",
		"Disables the service. A service that is not enabled does not change.",
		DisableInput{
			Name: "app",
		},
		appDead,
		appOn,
		appDead,
		appOff,
		DisableInput{Name: "ssh"},
		DisableInput{Name: "agent"},
		DisableInput{Name: "a b"},
		DisableInput{Name: "--now"},
		DisableInput{Name: long},
	),
))

// action is one action on a service that osapi deployed. Its example runs on
// a host where systemd prints unit and file, and unitAfter and fileAfter once
// the action ran.
func action[In any](
	name string,
	fn func(context.Context, Provider, In) (Result, error),
	describe string,
	explain string,
	in In,
	unit string,
	file string,
	unitAfter string,
	fileAfter string,
	missing In,
	agent In,
	slash In,
	option In,
	tooLong In,
) *behavior.Method {
	ran := "systemctl " + name + " osapi-app.service"
	// A live host starts each example from a unit that create deployed: dead
	// and disabled. stop and disable need it running or enabled first.
	host := []behavior.HostOption{debianOnly, stored, deployed}
	switch name {
	case "stop":
		host = append(host, behavior.After(StartInput{Name: "app"}))
	case "disable":
		host = append(host, behavior.After(EnableInput{Name: "app"}))
	}
	host = append(host,
		booted,
		behavior.Prints(units, unit),
		behavior.Prints(files, file),
		behavior.PrintsAfter(ran, units, unitAfter),
		behavior.PrintsAfter(ran, files, fileAfter),
		behavior.Ran("systemctl", name, "osapi-app.service"),
	)
	mac := append([]behavior.HostOption{macOnly, storedPlist, deployedPlist}, macAction[name]...)
	readBack := actionReadBack[name]
	host = append(host, readBack)
	mac = append(mac, readBack)
	m := behavior.Action(name, fn).AdminOnly().Key("name").
		On(behavior.PlatformDebian, behavior.PlatformDarwin).
		Describe(describe).
		Explain(explain+" A service that osapi did not deploy is not found.").
		Example(strings.ToUpper(name[:1])+name[1:]+" the service", in,
			Result{Name: "app", Changed: true},
			host...,
		).
		Example(strings.ToUpper(name[:1])+name[1:]+" the daemon on a Mac", in,
			Result{Name: "app", Changed: true},
			mac...,
		).
		Fails("A service that osapi did not deploy", missing, "not found").
		Fails("A unit file or a plist that osapi did not deploy", agent, "not found",
			agentUnit, agentPlist).
		Fails("A name with a space", slash, "Name").
		Fails("A name that is an option", option, "not a valid service name").
		Fails("A name over 240 characters", tooLong, "max")
	if name == "restart" {
		m = m.Always()
	}

	return m
}

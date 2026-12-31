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

// Package service is the service behavior: the systemd services of the
// host.
package service

import (
	"context"
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	exSSH     = "ssh"
	exRunning = "running"
	exApp     = "app"
	exUnit    = "app.service"
	exSpaced  = "a b"
	exSocket  = "app.socket"
	exTimer   = "app.timer"
	exAgent   = "agent"
	exNow     = "--now"
	exStatic  = "static"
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
	units = "systemctl list-units --type=service,socket,timer --all --no-pager --plain"
	files = "systemctl list-unit-files --type=service,socket,timer --no-legend --no-pager"
	// show reads the description of each unit that systemd has not loaded,
	// and the result of each unit that failed.
	show = "systemctl show --property=Id,Description,Result --no-pager --"

	sshUnit = "ssh.service loaded active running OpenBSD Secure Shell server\n"
	sshFile = "ssh.service enabled enabled\n"
	appDead = "osapi-app.service loaded inactive dead Example app\n"
	// appFailed is the service after its process failed.
	appFailed = "osapi-app.service loaded failed failed Example app\n"
	// appJournal is the journal of the service, as journalctl
	// --output=cat prints it.
	appJournal = "app: starting\napp: cannot open /etc/app.conf\n"
	appUp      = "osapi-app.service loaded active running Example app\n"
	appOff     = "osapi-app.service disabled enabled\n"
	appOn      = "osapi-app.service enabled enabled\n"
	unitText   = "[Unit]\nDescription=Example app\n\n[Service]\nExecStart=/bin/sleep infinity\n\n" +
		"[Install]\nWantedBy=multi-user.target\n"
	// staticText has no [Install] section, so systemd cannot enable it.
	staticText = "[Unit]\nDescription=Example static\n\n[Service]\nExecStart=/bin/sleep infinity\n"
	appPath    = "/etc/systemd/system/osapi-app.service"
	// limitedText has resource directives, the limits of the service.
	limitedText = "[Service]\nExecStart=/bin/sleep infinity\nMemoryMax=512M\nTasksMax=64\n"
	// slicedText names osapi.slice, which only osapi install writes.
	slicedText = "[Service]\nExecStart=/bin/sleep infinity\nSlice=osapi.slice\n"

	// A socket unit, which systemd starts the service of when a client
	// connects.
	sshSocket  = "ssh.socket loaded active listening OpenBSD Secure Shell server socket\n"
	sshSockOff = "ssh.socket disabled enabled\n"
	socketText = "[Unit]\nDescription=Example app socket\n\n[Socket]\nListenStream=/run/osapi-app.sock\n\n" +
		"[Install]\nWantedBy=sockets.target\n"
	socketPath = "/etc/systemd/system/osapi-app.socket"

	// A timer unit, which systemd starts the service of at the times of
	// its calendar.
	timerText = "[Unit]\nDescription=Example app timer\n\n[Timer]\nOnCalendar=daily\n\n" +
		"[Install]\nWantedBy=timers.target\n"
	timerPath = "/etc/systemd/system/osapi-app.timer"
)

// ssh is the service of the examples that osapi did not deploy.
var ssh = Entry{
	Name: exSSH, Kind: kindService, State: exRunning, Enabled: true,
	Description: "OpenBSD Secure Shell server",
}

// appEntry is the service that the examples deploy, as a read gives it: by
// the name it was deployed with, and managed.
var appEntry = Entry{
	Name:        exApp,
	Kind:        kindService,
	State:       "dead",
	Description: "Example app",
	Managed:     true,
	Behavior:    Name,
}

// stored and deployed are the unit file of the examples: uploaded, then
// deployed with create, so osapi keeps a record of it.
var (
	stored   = behavior.Stored(exUnit, unitText, types.ContentRaw)
	deployed = behavior.After(CreateInput{Name: exApp, Object: exUnit})
)

// agentUnit is a unit file with the prefix that osapi did not deploy: the
// agent's own.
var agentUnit = behavior.Exists("/etc/systemd/system/osapi-agent.service", unitText)

// actionReadBack is what a read of the service answers on the live host
// after each action: start and restart leave it running, stop leaves it not
// running, enable and disable set whether it starts at boot.
var actionReadBack = map[string]behavior.ExampleOption{
	"start":   behavior.Reads(GetInput{Name: exApp}, Entry{Name: exApp, State: exRunning}),
	"restart": behavior.Reads(GetInput{Name: exApp}, Entry{Name: exApp, State: exRunning}),
	"stop": behavior.ReadsNone(GetInput{Name: exApp}, Entry{Name: exApp, State: exRunning},
		"name", "state"),
	"enable":  behavior.Reads(GetInput{Name: exApp}, Entry{Name: exApp, Enabled: true}),
	"disable": behavior.Reads(GetInput{Name: exApp}, Entry{Name: exApp}, "name", "enabled"),
}

// unitPaths are the unit files that osapi writes.
var unitPaths = []string{
	"/etc/systemd/system/osapi-*.service",
	"/etc/systemd/system/osapi-*.socket",
	"/etc/systemd/system/osapi-*.timer",
}

// serviceClass is the name of a service as validation's service_name takes
// it, in a unit name of at most 255 characters.
var serviceClass = behavior.Class("[a-zA-Z0-9_@.-]", 1, 240)

// long is a service name over the 240 characters that serviceClass takes.
var long = strings.Repeat("a", 241)

// unitArg is the unit of a service that osapi deployed, as systemctl
// names it.
var unitArg = behavior.Arg(
	behavior.Lit(prefix),
	serviceClass,
	behavior.OneOf(".service", ".socket", ".timer"),
)

// instanceArg is a running instance of a template that osapi deployed,
// which a delete of the template stops. systemd names the instance of an
// Accept=yes socket after its connection: %u-%s:%u-%s:%u for TCP, with an
// IPv6 address in no brackets, such as
// osapi-app@3-192.0.2.1:8080-192.0.2.2:5555.service, and %u-%lu-%lu for a
// unix socket. So the instance takes : too, which no other unit takes. The
// name of the template has no @.
var instanceArg = behavior.Arg(
	behavior.Lit(prefix),
	behavior.Class("[a-zA-Z0-9_.-]", 1, 239),
	behavior.Lit("@"),
	behavior.Class("[a-zA-Z0-9_.:-]", 1, 239),
	behavior.Lit(".service"),
)

// Behavior is the systemd services of the host. gohai reads every service.
// osapi writes and acts on the services it deploys only: each has a unit file
// /etc/systemd/system/osapi-<name>.service that managedfile has a record of,
// and whose content is an object that a person uploads once with osapi client
// file upload. A unit file with the prefix that osapi did not write, such as
// the agent's own osapi-agent.service, is not osapi's to change.
var Behavior = behavior.Register(behavior.Define(
	Name, "The systemd services of the host",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaServices),
	behavior.CLI,
	behavior.Config(defaults),
	behavior.Requires(object.Behavior),
	behavior.Requires(managedfile.Behavior),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Writes(unitPaths...),
	// Root writes the unit, through these steps. A service runs as root.
	behavior.Options(managedfile.Steps(true, unitPaths...)...),
	// journalctl reads the journal of a service that a start or a restart
	// watched, and that did not stay up, as a member of systemd-journal.
	behavior.Runs("systemctl", "journalctl"),
	behavior.Groups("systemd-journal"),
	// Each call acts on a service that osapi deployed only: a unit named
	// osapi-<name>.service. A service runs as root, so each call is root
	// equivalent.
	behavior.Root("systemctl", "daemon-reload").Named("daemon-reload").RootEquivalent().
		WritesNothing(),
	behavior.Root("systemctl", "disable", exNow, unitArg).Named("disable").RootEquivalent().
		WritesNothing(),
	behavior.Root("systemctl",
		behavior.OneOf("start", "stop", "restart", "enable", "disable"), unitArg).
		Named("action").
		RootEquivalent().
		WritesNothing(),
	behavior.Root("systemctl", "stop", instanceArg).Named("stop-instance").RootEquivalent().
		WritesNothing(),
	behavior.Read("list", List).
		Describe("List the services of the host").
		Explain("Lists each service of the host, with its state, whether it "+
			"starts at boot and its description, through gohai. A service that systemd "+
			"has not loaded, such as one that is stopped and disabled, has the state dead. "+
			"A service that osapi "+
			"deployed shows by the name it was deployed with, not its unit's osapi- "+
			"name, and is managed.").
		Example("A service that osapi deployed reads by its name", ListInput{},
			[]Entry{ssh, appEntry},
			stored, deployed,
			booted,
			behavior.Prints(units, sshUnit+appDead),
			behavior.Prints(files, sshFile+appOff),
		).
		Example("A host with two services", ListInput{},
			[]Entry{
				ssh,
				{Name: "osapi-app", Kind: kindService, State: "dead", Description: "Example app"},
			},
			booted,
			behavior.Prints(units, sshUnit+appDead),
			behavior.Prints(files, sshFile+appOff),
		),
	behavior.Read("get", Get).Key("name").
		Describe("Get one service").
		Explain("Reads one service from the same list, by its name with .service or "+
			"without it, or a socket unit by its name with .socket. A service that osapi deployed reads by the name it was deployed "+
			"with, such as app, as its writes take it, or by its unit's name, osapi-app. "+
			"A service that systemd has not loaded is in the list too, with the state dead "+
			"and its description. A service that the host does not have is not found.").
		Example("A running service", GetInput{Name: exSSH}, ssh,
			behavior.Live("name", behavior.FactSSHService),
			booted,
			behavior.Prints(units, sshUnit),
			behavior.Prints(files, sshFile),
		).
		Example("A name with .service", GetInput{Name: "ssh.service"}, ssh,
			behavior.Live("name", behavior.FactSSHUnit),
			booted,
			behavior.Prints(units, sshUnit),
			behavior.Prints(files, sshFile),
		).
		Example("A service that osapi deployed, by the name it was deployed with",
			GetInput{Name: exApp}, appEntry,
			stored, deployed,
			booted,
			behavior.Prints(units, appDead),
			behavior.Prints(files, appOff),
		).
		Example("A service that osapi deployed, by its unit's name",
			GetInput{Name: "osapi-app"}, appEntry,
			stored, deployed,
			booted,
			behavior.Prints(units, appDead),
			behavior.Prints(files, appOff),
		).
		Example("A service that systemd has not loaded", GetInput{Name: exApp}, appEntry,
			stored, deployed,
			booted,
			behavior.Prints(units, ""),
			behavior.Prints(files, appOff),
			behavior.Prints(show+" osapi-app.service",
				"Id=osapi-app.service\nDescription=Example app\n"),
		).
		Example("A socket unit, by its name with .socket", GetInput{Name: "ssh.socket"},
			Entry{
				Name: exSSH, Kind: "socket", State: "listening",
				Description: "OpenBSD Secure Shell server socket",
			},
			booted,
			behavior.Prints(units, sshUnit+sshSocket),
			behavior.Prints(files, sshFile+sshSockOff),
			behavior.NotLive("the lab VMs and the runner of CI have no ssh.socket unit"),
		).
		Fails("A service that the host does not have", GetInput{Name: "nosuch"}, "not found").
		Fails("A name with a space", GetInput{Name: exSpaced}, "name"),
	behavior.Write("create", Create).AdminOnly().
		Describe("Deploy a service").
		Explain("Gets the object from the object store, or takes the content of the "+
			"input, and writes it as the unit file "+
			"of the service, such as /etc/systemd/system/osapi-app.service for app, then reloads systemd. "+
			"A name that ends in @, such as app@, is a template unit, osapi-app@.service, which "+
			"systemd starts only as an instance. A name that ends in .socket, such as "+
			"app.socket, is a socket unit, osapi-app.socket, which systemd listens on and "+
			"starts its service from when a client connects. A name that ends in .timer, "+
			"such as app.timer, is a timer unit, osapi-app.timer, which starts its service "+
			"at the times of its calendar. "+
			"A unit file at that path that osapi did not write, such as the agent's own "+
			"osapi-agent.service, is refused. A unit file "+
			"that already has the content does not change. The service does not start: "+
			"start and enable are their own actions.").
		Example("Deploy a unit file", CreateInput{Name: exApp, Object: exUnit},
			Result{Name: exApp, Changed: true},
			behavior.Stored(exUnit, unitText, types.ContentRaw),
			behavior.Wrote(appPath, unitText),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Reads(GetInput{Name: exApp}, Entry{Name: exApp, Managed: true}),
		).
		Example("A unit file that has the content", CreateInput{Name: exApp, Object: exUnit},
			Result{Name: exApp},
			behavior.Stored(exUnit, unitText, types.ContentRaw),
			behavior.After(CreateInput{Name: exApp, Object: exUnit}),
			behavior.Reads(GetInput{Name: exApp}, Entry{Name: exApp, Managed: true}),
		).
		Example("Deploy a unit file from content, with no object",
			CreateInput{Name: exApp, Content: unitText},
			Result{Name: exApp, Changed: true},
			behavior.Wrote(appPath, unitText),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Reads(GetInput{Name: exApp}, Entry{Name: exApp, Managed: true}),
		).
		Example("Deploy a socket unit from content",
			CreateInput{Name: exSocket, Content: socketText},
			Result{Name: exSocket, Changed: true},
			behavior.Wrote(socketPath, socketText),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Reads(GetInput{Name: exSocket},
				Entry{Name: exApp, Kind: "socket", Managed: true}),
		).
		Example("Deploy a timer unit from content",
			CreateInput{Name: exTimer, Content: timerText},
			Result{Name: exTimer, Changed: true},
			behavior.Wrote(timerPath, timerText),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Reads(GetInput{Name: exTimer},
				Entry{Name: exApp, Kind: "timer", Managed: true}),
		).
		Example("A unit file with resource limits, which the reads show",
			CreateInput{Name: exApp, Content: limitedText},
			Result{Name: exApp, Changed: true},
			behavior.Wrote(appPath, limitedText),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Reads(GetInput{Name: exApp}, Entry{
				Name: exApp, Managed: true, Limits: types.Limits{Memory: "512M", Tasks: 64},
			}),
		).
		Fails("A unit file in osapi.slice, where only the units of osapi run",
			CreateInput{Name: exApp, Content: slicedText}, "no_osapi_slice").
		Fails("A unit file in a slice whose name starts with osapi-",
			CreateInput{
				Name:    exApp,
				Content: strings.Replace(slicedText, "osapi.slice", "osapi-work.slice", 1),
			}, "no_osapi_slice").
		Fails("A unit file with the specifier %p in Slice=, which is osapi-app.slice",
			CreateInput{
				Name:    exApp,
				Content: strings.Replace(slicedText, "osapi.slice", "%p.slice", 1),
			}, "no_osapi_slice").
		Fails("A unit file with the specifier %N in Slice=, which is osapi-app.slice",
			CreateInput{
				Name:    exApp,
				Content: strings.Replace(slicedText, "osapi.slice", "%N.slice", 1),
			}, "no_osapi_slice").
		Fails("A unit file that continues Slice= on the next line, with osapi.slice",
			CreateInput{
				Name:    exApp,
				Content: strings.Replace(slicedText, "Slice=", "Slice=\\\n", 1),
			}, "no_osapi_slice").
		Fails("A unit file that continues the key Slice on the next line, with osapi.slice",
			CreateInput{
				Name:    exApp,
				Content: strings.Replace(slicedText, "Slice=", "Slice\\\n=", 1),
			}, "no_osapi_slice").
		Fails("An object in osapi.slice, which the host refuses",
			CreateInput{Name: exApp, Object: "sliced.service"}, "no_osapi_slice",
			behavior.Stored("sliced.service", slicedText, types.ContentRaw)).
		Fails("An object the store does not have", CreateInput{Name: exApp, Object: "nosuch"}, "not found").
		Fails("An object and content",
			CreateInput{Name: exApp, Object: exUnit, Content: unitText}, "excluded_with").
		Fails("Content over 1 MiB",
			CreateInput{Name: exApp, Content: strings.Repeat("a", 1048577)}, "max").
		Fails("A unit file that osapi did not deploy",
			CreateInput{Name: exAgent, Object: exUnit},
			"osapi did not deploy it", stored, agentUnit).
		Fails("A name over 240 characters",
			CreateInput{Name: long, Object: exUnit}, "max").
		Fails("No object", CreateInput{Name: exApp}, "object").
		Fails("An object name over 255 characters",
			CreateInput{Name: exApp, Object: strings.Repeat("a", 256)}, "object").
		Fails("A name with a space", CreateInput{Name: exSpaced, Object: exUnit}, "name").
		Fails("A name that is an option", CreateInput{Name: exNow, Object: exUnit},
			"not a valid service name"),
	behavior.Write("update", Update).AdminOnly().Key("name").
		Describe("Deploy a new unit file for a service").
		Explain("Writes the object, or the content of the input, as the unit file of a "+
			"service that osapi deployed, "+
			"then reloads systemd when the file changed. A service that osapi did not "+
			"deploy is not found.").
		Example("A new unit file", UpdateInput{Name: exApp, Object: "app-v2.service"},
			Result{Name: exApp, Changed: true},
			stored,
			deployed,
			behavior.Stored("app-v2.service", unitText+"Restart=always\n", types.ContentRaw),
			behavior.Wrote(appPath, unitText+"Restart=always\n"),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Reads(GetInput{Name: exApp}, Entry{Name: exApp, Managed: true}),
		).
		Example("A new unit file from content, with no object",
			UpdateInput{Name: exApp, Content: unitText + "Restart=always\n"},
			Result{Name: exApp, Changed: true},
			stored,
			deployed,
			behavior.Wrote(appPath, unitText+"Restart=always\n"),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Reads(GetInput{Name: exApp}, Entry{Name: exApp, Managed: true}),
		).
		Fails("A service that osapi did not deploy", UpdateInput{Name: exSSH, Object: exUnit}, "not found").
		Fails("A unit file that osapi did not deploy",
			UpdateInput{Name: exAgent, Object: exUnit},
			"not found", stored, agentUnit).
		Fails("A unit file in osapi.slice, where only the units of osapi run",
			UpdateInput{Name: exApp, Content: slicedText}, "no_osapi_slice").
		Fails("No object", UpdateInput{Name: exApp}, "object").
		Fails("An object name over 255 characters",
			UpdateInput{Name: exApp, Object: strings.Repeat("a", 256)}, "object").
		Fails("An object and content",
			UpdateInput{Name: exApp, Object: exUnit, Content: unitText}, "excluded_with").
		Fails("Content over 1 MiB",
			UpdateInput{Name: exApp, Content: strings.Repeat("a", 1048577)}, "max").
		Fails("A name with a space", UpdateInput{Name: exSpaced, Object: exUnit}, "name").
		Fails("A name over 240 characters", UpdateInput{Name: long, Object: exUnit}, "max").
		Fails("A name that is an option", UpdateInput{Name: exNow, Object: exUnit},
			"not a valid service name"),
	behavior.Write("delete", Delete).AdminOnly().Key("name").
		Describe("Remove a service that osapi deployed").
		Explain("Stops and disables the service, removes its unit file and reloads "+
			"systemd. A service with no unit file does not change.").
		Example("Remove a service", DeleteInput{Name: exApp},
			Result{Name: exApp, Changed: true},
			behavior.Stored(exUnit, unitText, types.ContentRaw),
			behavior.After(CreateInput{Name: exApp, Object: exUnit}),
			behavior.Links("/etc/systemd/system/multi-user.target.wants/osapi-app.service", appPath),
			behavior.Removed(appPath),
			behavior.Ran("systemctl", "disable", exNow, "osapi-app.service"),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.ReadsNone(GetInput{Name: exApp}, Entry{Name: exApp, Managed: true}, "name", "managed"),
		).
		Example("A service that osapi did not deploy", DeleteInput{Name: exApp},
			Result{Name: exApp},
			behavior.ReadsNone(GetInput{Name: exApp}, Entry{Name: exApp, Managed: true}, "name", "managed"),
		).
		Example("A unit file that osapi did not deploy", DeleteInput{Name: exAgent},
			Result{Name: exAgent},
			agentUnit,
			behavior.ReadsNone(GetInput{Name: exAgent}, Entry{Name: exAgent, Managed: true}, "name", "managed"),
		).
		Fails("A name with a space", DeleteInput{Name: exSpaced}, "name").
		Fails("A name over 240 characters", DeleteInput{Name: long}, "max").
		Fails("A name that is an option", DeleteInput{Name: exNow}, "not a valid service name"),
	action(
		"start",
		Start,
		"Start a service that osapi deployed",
		"Starts the service. A service that runs does not change. "+watch,
		StartInput{
			Name: exApp,
		},
		appDead,
		appOff,
		appUp,
		appOff,
		StartInput{Name: exSSH},
		StartInput{Name: exAgent},
		StartInput{Name: exSpaced},
		StartInput{Name: exNow},
		StartInput{Name: long},
	).
		Fails("A service that does not stay up", StartInput{Name: exApp},
			"osapi-app.service did not stay up: it is failed; the newest lines of its journal:\n"+
				"app: starting\napp: cannot open /etc/app.conf",
			stored, deployed,
			booted,
			behavior.Prints(units, appDead),
			behavior.Prints(files, appOff),
			behavior.PrintsAfter("systemctl start osapi-app.service", units, appFailed),
			behavior.Prints(show+" osapi-app.service", "Id=osapi-app.service\nResult=exit-code\n"),
			behavior.Prints("journalctl --unit=osapi-app.service --output=cat -n 10", appJournal),
			behavior.NotLive("the unit of the examples stays up on a live host")),
	action(
		"stop",
		Stop,
		"Stop a service that osapi deployed",
		"Stops the service. A service that does not run does not change.",
		StopInput{
			Name: exApp,
		},
		appUp,
		appOff,
		appDead,
		appOff,
		StopInput{Name: exSSH},
		StopInput{Name: exAgent},
		StopInput{Name: exSpaced},
		StopInput{Name: exNow},
		StopInput{Name: long},
	),
	action(
		"restart",
		Restart,
		"Restart a service that osapi deployed",
		"Restarts the service. It always changes the host. "+watch,
		RestartInput{
			Name: exApp,
		},
		appUp,
		appOn,
		appUp,
		appOn,
		RestartInput{Name: exSSH},
		RestartInput{Name: exAgent},
		RestartInput{Name: exSpaced},
		RestartInput{Name: exNow},
		RestartInput{Name: long},
	),
	action(
		"enable",
		Enable,
		"Make a service that osapi deployed start at boot",
		"Enables the service. A service that is enabled does not change, and nor does a unit "+
			"with no [Install] section, which systemd calls static: it cannot start at boot.",
		EnableInput{
			Name: exApp,
		},
		appDead,
		appOff,
		appDead,
		appOn,
		EnableInput{Name: exSSH},
		EnableInput{Name: exAgent},
		EnableInput{Name: exSpaced},
		EnableInput{Name: exNow},
		EnableInput{Name: long},
	).
		Example("A unit with no [Install] section", EnableInput{Name: exStatic},
			Result{Name: exStatic},
			behavior.Stored("static.service", staticText, types.ContentRaw),
			behavior.After(CreateInput{Name: exStatic, Object: "static.service"}),
			booted,
			behavior.Prints(units, "osapi-static.service loaded inactive dead Example static\n"),
			behavior.Prints(files, "osapi-static.service static -\n"),
			behavior.Ran("systemctl", "enable", "osapi-static.service"),
			behavior.Reads(GetInput{Name: exStatic}, Entry{Name: exStatic, Managed: true}, "name", "enabled", "managed"),
		),
	action(
		"disable",
		Disable,
		"Make a service that osapi deployed not start at boot",
		"Disables the service. A service that is not enabled does not change.",
		DisableInput{
			Name: exApp,
		},
		appDead,
		appOn,
		appDead,
		appOff,
		DisableInput{Name: exSSH},
		DisableInput{Name: exAgent},
		DisableInput{Name: exSpaced},
		DisableInput{Name: exNow},
		DisableInput{Name: long},
	),
))

// watch is what a start and a restart of a service check after systemctl
// returns.
const watch = "A service, not a socket or a timer, is watched for behaviors.service.settle " +
	"after systemctl returns: when systemd shows it failed, or restarting after its process " +
	"ended, the action fails with its state and the newest lines of its journal. A service " +
	"whose process ended with success, such as a oneshot service, passes."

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
	host := []behavior.ExampleOption{stored, deployed}
	switch name {
	case "stop":
		host = append(host, behavior.After(StartInput{Name: exApp}))
	case "disable":
		host = append(host, behavior.After(EnableInput{Name: exApp}))
	}
	host = append(host,
		booted,
		behavior.Prints(units, unit),
		behavior.Prints(files, file),
		behavior.PrintsAfter(ran, units, unitAfter),
		behavior.PrintsAfter(ran, files, fileAfter),
		behavior.Ran("systemctl", name, "osapi-app.service"),
	)
	host = append(host, actionReadBack[name])
	m := behavior.Action(name, fn).AdminOnly().Key("name").
		Describe(describe).
		Explain(explain+" A service that osapi did not deploy is not found.").
		Example(strings.ToUpper(name[:1])+name[1:]+" the service", in,
			Result{Name: exApp, Changed: true},
			host...,
		).
		Fails("A service that osapi did not deploy", missing, "not found").
		Fails("A unit file that osapi did not deploy", agent, "not found", agentUnit).
		Fails("A name with a space", slash, "name").
		Fails("A name that is an option", option, "not a valid service name").
		Fails("A name over 240 characters", tooLong, "max")
	if name == "restart" {
		m = m.Always()
	}

	return m
}

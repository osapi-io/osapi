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

// Package schedule is the schedule behavior: the commands that osapi runs
// at the times of a calendar, with systemd timers.
package schedule

import (
	"strings"

	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	exOsapitest = "osapitest"
	exCmd       = "osapitest.cmd"
	exSpaced    = "a b"
	exNow       = "--now"
	exNobody    = "nobody"
	exTemplate  = "osapitest.tmpl"
	exTarget    = "target"
	exDir       = "/srv"
)

// notAContentType is a content type that the behavior refuses, for its
// Fails.
const notAContentType = "zip"

// The objects and the units of the examples: a command, a new version of
// it, a template, and the units that osapi writes for the command at
// *-*-* 02:00:00 as root.
const (
	backupText   = "/usr/local/bin/backup\n"
	backupV2Text = "/usr/local/bin/backup --full\n"
	templateText = "/usr/local/bin/backup {{ .Vars.target }}\n"
	daily        = "*-*-* 02:00:00"
	servicePath  = "/etc/systemd/system/osapi-osapitest.service"
	timerPath    = "/etc/systemd/system/osapi-osapitest.timer"
	serviceText  = "[Unit]\nDescription=osapi schedule osapitest\n\n" +
		"[Service]\nType=oneshot\nUser=root\nExecStart=/usr/local/bin/backup\n"
	timerText = "[Unit]\nDescription=osapi schedule osapitest\n\n" +
		"[Timer]\nOnCalendar=*-*-* 02:00:00\nPersistent=true\n\n" +
		"[Install]\nWantedBy=timers.target\n"
	// limitsText are the directives of limits, at the end of the service.
	limitsText = "MemoryMax=512M\nMemoryLow=256M\nCPUQuota=150%\nCPUWeight=200\n" +
		"TasksMax=64\nIOWeight=50\n"
)

// limits are the resource limits of the examples.
var limits = types.Limits{
	Memory:            "512M",
	MemoryReservation: "256M",
	CPUs:              "1.5",
	CPUWeight:         200,
	Tasks:             64,
	IOWeight:          50,
}

// withLimits is a create of the schedule of the examples with limits.
func withLimits(
	l types.Limits,
) CreateInput {
	return CreateInput{Name: exOsapitest, Object: exCmd, Schedule: daily, Limits: l}
}

var (
	stored   = behavior.Stored(exCmd, backupText, types.ContentRaw)
	storedV2 = behavior.Stored("osapitest-v2.cmd", backupV2Text, types.ContentRaw)
	deployed = behavior.After(
		CreateInput{Name: exOsapitest, Object: exCmd, Schedule: daily},
	)
	// theirs is a unit at the path that osapi did not deploy.
	theirs = behavior.Exists(timerPath, timerText)
)

// entry is the schedule that the examples deploy, as a read gives it.
var entry = Entry{Name: exOsapitest, Object: exCmd, Schedule: daily, User: "root"}

// unitPaths are the unit files of a schedule, which service writes.
var unitPaths = []string{
	"/etc/systemd/system/osapi-*.service",
	"/etc/systemd/system/osapi-*.timer",
}

// Behavior is the commands that osapi runs at the times of a calendar. Each
// is an object that a person uploads once with osapi client file upload:
// one command line, which osapi runs as a user at the times of a calendar
// of systemd OnCalendar=. osapi writes it as two units of the service
// behavior: osapi-<name>.service, which runs the command, and
// osapi-<name>.timer, which starts it. The records of both name schedule, so
// service does not change them, and schedule does not change a unit of
// service. A schedule runs a command as its user, root included, so each
// write is admin only.
var Behavior = behavior.Register(behavior.Define(
	"schedule", "The commands that osapi runs at the times of a calendar",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaConfig),
	behavior.CLI,
	behavior.Requires(object.Behavior),
	behavior.Requires(managedfile.Behavior),
	behavior.Requires(service.Behavior),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Writes(unitPaths...),
	// service writes and removes the units, and reloads, enables, starts,
	// restarts and removes them, as root, for schedule.
	behavior.UsesSteps(service.Behavior, "write", "remove"),
	behavior.UsesCalls(service.Behavior, "daemon-reload", "disable", "action"),
	behavior.Runs("systemd-analyze"),
	behavior.Read("list", List).
		Describe("List the schedules that osapi deployed").
		Explain("Lists each timer unit, such as /etc/systemd/system/osapi-backup.timer, that a "+
			"schedule deployed, with its object, its calendar and its user. A unit that "+
			"osapi did not deploy, or that the service behavior deployed, is not listed.").
		Example("A schedule that osapi deployed", ListInput{}, []Entry{entry}, stored, deployed).
		Example("A host where osapi deployed none", ListInput{}, []Entry{}, theirs,
			behavior.Exists("/etc/systemd/system/sshd.service", serviceText)),
	behavior.Read("get", Get).Key("name").
		Describe("Get one schedule that osapi deployed").
		Explain("Reads the record of the timer unit of the schedule. A schedule that "+
			"osapi did not deploy is not found.").
		Example("A schedule that osapi deployed", GetInput{Name: exOsapitest}, entry, stored, deployed).
		Fails("A schedule that osapi did not deploy", GetInput{Name: exOsapitest}, "not found", theirs).
		Fails("A name with a space", GetInput{Name: exSpaced}, "name").
		Fails("A name that is an option", GetInput{Name: exNow}, "no_option").
		Fails("A name over 64 characters", GetInput{Name: strings.Repeat("a", 65)}, "name"),
	behavior.Write("create", Create).
		AdminOnly().
		Describe("Deploy a schedule").
		Explain("Gets the object from the object store: one command line. Checks the "+
			"calendar with systemd-analyze calendar. Writes "+
			"/etc/systemd/system/osapi-backup.service for backup, a oneshot unit that "+
			"runs the command as the user (root when none is given), and "+
			"osapi-backup.timer, which starts it at the times of the calendar, and at the "+
			"next boot for a time that the host missed. Then it enables and starts the "+
			"timer. The first word of the command is an absolute path, and systemd runs "+
			"the command with no shell: a command that needs one starts with /bin/sh -c. "+
			"Each % and $ is written twice, so systemd runs the characters. A ; word, a "+
			"\\ and a quote with no end are refused, by the controller for a raw object and by "+
			"the host for a template. An object of content type template, "+
			"or content_type template, is rendered with the agent's facts and the vars. A "+
			"unit that has the content does not change. A unit that osapi did not deploy, "+
			"or that the service behavior deployed, is refused. A schedule runs as its "+
			"user, root included, so only admin can deploy one.").
		Example("A schedule",
			CreateInput{Name: exOsapitest, Object: exCmd, Schedule: daily},
			Result{Name: exOsapitest, Changed: true},
			stored,
			behavior.Wrote(servicePath, serviceText),
			behavior.Wrote(timerPath, timerText),
			behavior.Ran("systemctl", "daemon-reload"),
			behavior.Ran("systemctl", "enable", "osapi-osapitest.timer"),
			behavior.Ran("systemctl", "start", "osapi-osapitest.timer"),
			behavior.Reads(GetInput{Name: exOsapitest}, entry),
		).
		Example("A schedule with a user",
			CreateInput{
				Name:     exOsapitest,
				Object:   exCmd,
				Schedule: daily,
				User:     exNobody,
			},
			Result{Name: exOsapitest, Changed: true},
			stored,
			behavior.Wrote(servicePath, strings.Replace(serviceText, "User=root", "User=nobody", 1)),
			behavior.Reads(GetInput{Name: exOsapitest},
				Entry{Name: exOsapitest, Schedule: daily, User: exNobody}),
		).
		Example("A calendar with a time zone",
			CreateInput{
				Name:     exOsapitest,
				Object:   exCmd,
				Schedule: "Mon..Fri 08:00 America/Los_Angeles",
			},
			Result{Name: exOsapitest, Changed: true},
			stored,
			behavior.Wrote(timerPath, strings.Replace(timerText,
				daily, "Mon..Fri 08:00 America/Los_Angeles", 1)),
			behavior.Reads(GetInput{Name: exOsapitest}, Entry{
				Name:     exOsapitest,
				Object:   exCmd,
				Schedule: "Mon..Fri 08:00 America/Los_Angeles",
				User:     "root",
			}),
		).
		Example("A command with % and $, which systemd runs as they are",
			CreateInput{Name: exOsapitest, Object: "osapitest.date", Schedule: daily},
			Result{Name: exOsapitest, Changed: true},
			behavior.Stored("osapitest.date", "/bin/sh -c 'date +%F > $HOME/day'\n", types.ContentRaw),
			behavior.Wrote(servicePath, strings.Replace(serviceText,
				"ExecStart=/usr/local/bin/backup", "ExecStart=/bin/sh -c 'date +%%F > $$HOME/day'", 1),
			),
			behavior.Reads(GetInput{Name: exOsapitest}, Entry{Name: exOsapitest, Object: "osapitest.date"}),
		).
		Example("A template, rendered with its vars",
			CreateInput{
				Name:        exOsapitest,
				Object:      exTemplate,
				Schedule:    daily,
				ContentType: types.ContentTemplate,
				Vars:        map[string]string{exTarget: exDir},
			},
			Result{Name: exOsapitest, Changed: true},
			behavior.Stored(exTemplate, templateText, types.ContentRaw),
			behavior.Wrote(servicePath, strings.Replace(serviceText,
				"ExecStart=/usr/local/bin/backup", "ExecStart=/usr/local/bin/backup /srv", 1)),
			behavior.Reads(GetInput{Name: exOsapitest}, Entry{Name: exOsapitest, Object: exTemplate}),
		).
		Example("A schedule with resource limits, which its service unit has",
			withLimits(limits),
			Result{Name: exOsapitest, Changed: true, Limits: limits},
			stored,
			behavior.Wrote(servicePath, serviceText+limitsText),
			behavior.Wrote(timerPath, timerText),
			behavior.Reads(GetInput{Name: exOsapitest}, Entry{Name: exOsapitest, Limits: limits}),
		).
		Example("A schedule that has the content",
			CreateInput{Name: exOsapitest, Object: exCmd, Schedule: daily},
			Result{Name: exOsapitest},
			stored, deployed,
			behavior.Reads(GetInput{Name: exOsapitest}, entry),
		).
		Fails("A memory that is not a size", withLimits(types.Limits{Memory: "512MB"}), "limit_size").
		Fails("A memory reservation over the memory",
			withLimits(types.Limits{Memory: "256M", MemoryReservation: "1G"}), "limit_reserve").
		Fails("CPUs with three decimals", withLimits(types.Limits{CPUs: "1.125"}), "limit_cpus").
		Fails("No CPUs", withLimits(types.Limits{CPUs: "0.00"}), "limit_cpus").
		Fails("A CPU weight over 10000", withLimits(types.Limits{CPUWeight: 10001}), "max").
		Fails("A CPU weight under 1", withLimits(types.Limits{CPUWeight: -1}), "min").
		Fails("Tasks under 1", withLimits(types.Limits{Tasks: -1}), "min").
		Fails("An IO weight over 10000", withLimits(types.Limits{IOWeight: 10001}), "max").
		Fails("An object the store does not have",
			CreateInput{Name: exOsapitest, Object: "nosuch", Schedule: daily}, "not found").
		Fails("A template that reads a var the request does not give",
			CreateInput{
				Name: exOsapitest, Object: exTemplate, Schedule: daily,
				ContentType: types.ContentTemplate,
			},
			"render template",
			behavior.Stored(exTemplate, templateText, types.ContentRaw)).
		Fails("A unit that osapi did not deploy",
			CreateInput{Name: exOsapitest, Object: exCmd, Schedule: daily},
			"osapi did not deploy it", stored, theirs).
		Fails("A calendar that systemd does not take",
			CreateInput{Name: exOsapitest, Object: exCmd, Schedule: "*-*-* 25:00"},
			"systemd does not take it",
			stored, behavior.Exits("systemd-analyze calendar -- *-*-* 25:00", 1)).
		Fails("An object of more than one line",
			CreateInput{Name: exOsapitest, Object: "osapitest.two", Schedule: daily},
			"one command line",
			behavior.Stored("osapitest.two", "/bin/a\n/bin/b\n", types.ContentRaw)).
		Fails("A command that is not an absolute path",
			CreateInput{Name: exOsapitest, Object: "osapitest.rel", Schedule: daily},
			"absolute path",
			behavior.Stored("osapitest.rel", "-backup\n", types.ContentRaw)).
		Fails("A command with a ; word",
			CreateInput{Name: exOsapitest, Object: "osapitest.semi", Schedule: daily},
			"no ; word",
			behavior.Stored("osapitest.semi", "/bin/true ; /bin/false\n", types.ContentRaw)).
		Fails("A command with a \\",
			CreateInput{Name: exOsapitest, Object: "osapitest.bs", Schedule: daily},
			`has no \`,
			behavior.Stored("osapitest.bs", "/bin/echo a\\b\n", types.ContentRaw)).
		Fails("A command with a quote with no end",
			CreateInput{Name: exOsapitest, Object: "osapitest.quote", Schedule: daily},
			"end to each quote",
			behavior.Stored("osapitest.quote", "/bin/echo \"a b\n", types.ContentRaw)).
		Fails("No object", CreateInput{Name: exOsapitest, Schedule: daily}, "object").
		Fails("No calendar", CreateInput{Name: exOsapitest, Object: exCmd}, "schedule").
		Fails("A calendar that starts with a dash",
			CreateInput{
				Name:     exOsapitest,
				Object:   exCmd,
				Schedule: "--help",
			}, "schedule").
		Fails("A calendar with a line break",
			CreateInput{
				Name: exOsapitest, Object: exCmd, Schedule: "daily\nExecStart=/bin/x",
			}, "schedule").
		Fails("A name with a slash",
			CreateInput{Name: "a/b", Object: exCmd, Schedule: daily}, "name").
		Fails("A name that is an option",
			CreateInput{Name: exNow, Object: exCmd, Schedule: daily},
			"no_option").
		Fails("A name over 64 characters",
			CreateInput{Name: strings.Repeat("a", 65), Object: exCmd, Schedule: daily},
			"name").
		Fails("An object name over 255 characters",
			CreateInput{Name: exOsapitest, Object: strings.Repeat("a", 256), Schedule: daily},
			"object").
		Fails("A user that is not an account name",
			CreateInput{Name: exOsapitest, Object: exCmd, Schedule: daily, User: exSpaced},
			"user").
		Fails("A content type that is not one",
			CreateInput{
				Name: exOsapitest, Object: exCmd, Schedule: daily,
				ContentType: notAContentType,
			},
			"content_type").
		Fails("A var with a line break, which would add a line to the unit",
			CreateInput{
				Name:        exOsapitest,
				Object:      exTemplate,
				Schedule:    daily,
				ContentType: types.ContentTemplate,
				Vars:        map[string]string{exTarget: "/srv\nExecStartPost=/tmp/x"},
			},
			"line breaks").
		Fails("A var name with a line break, which would add a line to the unit",
			CreateInput{
				Name:        exOsapitest,
				Object:      exTemplate,
				Schedule:    daily,
				ContentType: types.ContentTemplate,
				Vars:        map[string]string{"target\nExecStartPost=/tmp/x": exDir},
			},
			"line breaks"),
	behavior.Write("update", Update).Key("name").
		AdminOnly().
		Describe("Deploy a schedule that osapi deployed again").
		Explain("Writes the units of the schedule again, with the fields that the request "+
			"gives and the schedule's own for the rest, and restarts the timer when a unit "+
			"changed, so the timer uses the new calendar. A unit that has the content does "+
			"not change. A schedule that osapi did not deploy is not found.").
		Example("A new object",
			UpdateInput{Name: exOsapitest, Object: "osapitest-v2.cmd"},
			Result{Name: exOsapitest, Changed: true},
			stored, deployed, storedV2,
			behavior.Wrote(servicePath, strings.Replace(serviceText,
				"ExecStart=/usr/local/bin/backup", "ExecStart=/usr/local/bin/backup --full", 1)),
			behavior.Ran("systemctl", "restart", "osapi-osapitest.timer"),
			behavior.Reads(GetInput{Name: exOsapitest},
				Entry{Name: exOsapitest, Object: "osapitest-v2.cmd"}),
		).
		Example("A new calendar, with the same object",
			UpdateInput{Name: exOsapitest, Schedule: "Mon..Fri 08:00"},
			Result{Name: exOsapitest, Changed: true},
			stored, deployed,
			behavior.Wrote(timerPath, strings.Replace(timerText,
				"OnCalendar=*-*-* 02:00:00", "OnCalendar=Mon..Fri 08:00", 1)),
			behavior.Ran("systemctl", "restart", "osapi-osapitest.timer"),
			behavior.Reads(GetInput{Name: exOsapitest},
				Entry{Name: exOsapitest, Schedule: "Mon..Fri 08:00"}),
		).
		Example("A new user",
			UpdateInput{Name: exOsapitest, User: exNobody},
			Result{Name: exOsapitest, Changed: true},
			stored, deployed,
			behavior.Wrote(servicePath, strings.Replace(serviceText, "User=root", "User=nobody", 1)),
			behavior.Reads(GetInput{Name: exOsapitest}, Entry{Name: exOsapitest, User: exNobody}),
		).
		Example("New resource limits",
			UpdateInput{Name: exOsapitest, Limits: limits},
			Result{Name: exOsapitest, Changed: true, Limits: limits},
			stored, deployed,
			behavior.Wrote(servicePath, serviceText+limitsText),
			behavior.Ran("systemctl", "restart", "osapi-osapitest.timer"),
			behavior.Reads(GetInput{Name: exOsapitest}, Entry{Name: exOsapitest, Limits: limits}),
		).
		Example("A new user, with the limits of the schedule",
			UpdateInput{Name: exOsapitest, User: exNobody},
			Result{Name: exOsapitest, Changed: true, Limits: limits},
			stored, behavior.After(withLimits(limits)),
			behavior.Wrote(servicePath,
				strings.Replace(serviceText, "User=root", "User=nobody", 1)+limitsText),
			behavior.Reads(GetInput{Name: exOsapitest},
				Entry{Name: exOsapitest, User: exNobody, Limits: limits}),
		).
		Example("A schedule that has the content",
			UpdateInput{Name: exOsapitest, Object: exCmd},
			Result{Name: exOsapitest},
			stored, deployed,
			behavior.Reads(GetInput{Name: exOsapitest}, entry),
		).
		Fails("A memory that is not a size",
			UpdateInput{Name: exOsapitest, Limits: types.Limits{Memory: "-1"}}, "limit_size").
		Fails("A memory reservation over the memory",
			UpdateInput{
				Name:   exOsapitest,
				Limits: types.Limits{Memory: "1G", MemoryReservation: "2G"},
			},
			"limit_reserve").
		Fails("CPUs that are not a number",
			UpdateInput{Name: exOsapitest, Limits: types.Limits{CPUs: "two"}}, "limit_cpus").
		Fails("A CPU weight over 10000",
			UpdateInput{Name: exOsapitest, Limits: types.Limits{CPUWeight: 10001}}, "max").
		Fails("Tasks under 1", UpdateInput{Name: exOsapitest, Limits: types.Limits{Tasks: -1}}, "min").
		Fails("An IO weight under 1",
			UpdateInput{Name: exOsapitest, Limits: types.Limits{IOWeight: -1}}, "min").
		Fails("A schedule that osapi did not deploy",
			UpdateInput{Name: exOsapitest, Object: exCmd}, "not found").
		Fails("A calendar that starts with a dash",
			UpdateInput{Name: exOsapitest, Schedule: "-1"}, "schedule").
		Fails("A name with a space", UpdateInput{Name: exSpaced}, "name").
		Fails("A name that is an option", UpdateInput{Name: exNow}, "no_option").
		Fails("A name over 64 characters", UpdateInput{Name: strings.Repeat("a", 65)}, "name").
		Fails("An object name over 255 characters",
			UpdateInput{Name: exOsapitest, Object: strings.Repeat("a", 256)}, "object").
		Fails("A user that is not an account name", UpdateInput{Name: exOsapitest, User: exSpaced}, "user").
		Fails("A content type that is not one", UpdateInput{Name: exOsapitest, ContentType: notAContentType},
			"content_type").
		Fails("A var with a line break, which would add a line to the unit",
			UpdateInput{
				Name: exOsapitest,
				Vars: map[string]string{exTarget: "/srv\nExecStartPost=/tmp/x"},
			},
			"line breaks").
		Fails("A var name with a line break, which would add a line to the unit",
			UpdateInput{
				Name: exOsapitest,
				Vars: map[string]string{"target\nExecStartPost=/tmp/x": exDir},
			},
			"line breaks"),
	behavior.Write("delete", Delete).Key("name").
		AdminOnly().
		Describe("Remove a schedule that osapi deployed").
		Explain("Stops and disables the timer and removes its unit, then stops the service, "+
			"which can run the command now, and removes its unit, and reloads systemd. A "+
			"schedule that osapi did not deploy does not change, and a unit that osapi did "+
			"not deploy stays.").
		Example("Remove a schedule", DeleteInput{Name: exOsapitest},
			Result{Name: exOsapitest, Changed: true},
			stored, deployed,
			behavior.Removed(timerPath),
			behavior.Removed(servicePath),
			behavior.ReadsNone(GetInput{Name: exOsapitest}, Entry{Name: exOsapitest}, "name"),
		).
		Example("A schedule that osapi did not deploy", DeleteInput{Name: exOsapitest},
			Result{Name: exOsapitest},
			behavior.ReadsNone(GetInput{Name: exOsapitest}, Entry{Name: exOsapitest}, "name"),
		).
		Fails("A name with a space", DeleteInput{Name: exSpaced}, "name").
		Fails("A name that is an option", DeleteInput{Name: exNow}, "no_option").
		Fails("A name over 64 characters", DeleteInput{Name: strings.Repeat("a", 65)}, "name"),
))

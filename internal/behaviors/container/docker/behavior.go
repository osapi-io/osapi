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

// Package docker is the docker behavior: the Docker containers of the host.
// It reads them through gohai's docker collector, and changes them with the
// docker CLI, on each platform where docker answers.
//
//nolint:goconst // the example data of the definition
package docker

import (
	"strings"

	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The examples' container. The integration test runs the write examples on
// a live host, each from its container removed first: osapitest is a name
// that nothing else on the host has, and alpine is small.
const (
	name  = "osapitest"
	image = "alpine:3.20"
	id    = "3f4e8a1b2c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f7"
)

// The shapes of the arguments of docker as root. A name is as container_id
// has it, and the timeout of stop is 1 to 300 seconds: 0 is no -t.
var (
	shapeName = behavior.Arg(
		behavior.Class("[a-zA-Z0-9]", 1),
		behavior.Class("[a-zA-Z0-9_.-]", 0, 254),
	)
	shapeTimeout = behavior.Arg(behavior.Class("[1-9]", 1), behavior.Class("[0-9]", 0, 2))
)

// The commands that gohai's docker collector runs, and the docker CLI calls
// of the writes.
const (
	versionCmd = "docker version --format {{.Server.Version}}"
	psCmd      = "docker ps -a --no-trunc --format {{json .}}"
	inspectCmd = "docker inspect " + id
	createCmd  = "docker create --name osapitest -- alpine:3.20 sleep 300"
	// limitedCmd is the create of toLimit, with the flags of its limits.
	limitedCmd = "docker create --name osapitest --memory=512M --memory-reservation=256M " +
		"--cpus=1.5 --cpu-shares=2048 --pids-limit=64 --blkio-weight=250 -- alpine:3.20 sleep 300"
)

// ps is what docker ps prints for the container in state.
func ps(
	state string,
	summary string,
) string {
	return `{"ID":"` + id + `","Names":"osapitest","Image":"alpine:3.20","State":"` + state +
		`","Status":"` + summary + `"}` + "\n"
}

// inspected is what docker inspect prints for the container.
const inspected = `[{"Id":"` + id + `","Created":"2026-11-22T10:00:00Z","State":{},` +
	`"Config":{"Env":["PATH=/usr/local/bin:/usr/bin","APP_TOKEN=x"]},` +
	`"Mounts":[{"Type":"bind","Source":"/srv/data","Destination":"/data","RW":false}],` +
	`"NetworkSettings":{"Ports":{"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"8080"}]},` +
	`"Networks":{"bridge":{"IPAddress":"198.51.100.2","Gateway":"198.51.100.1"}}}}]`

// inspectedLimited is what docker inspect prints for the container of
// toLimit: the HostConfig that the flags of its limits set.
const inspectedLimited = `[{"Id":"` + id + `","Created":"2026-11-22T10:00:00Z","State":{},` +
	`"Config":{"Env":[]},"HostConfig":{"Memory":536870912,"MemoryReservation":268435456,` +
	`"NanoCpus":1500000000,"CpuShares":2048,"PidsLimit":64,"BlkioWeight":250}}]`

// workloadLimits are the limits of the container of toLimit.
var workloadLimits = types.Limits{
	Memory:            "512M",
	MemoryReservation: "256M",
	CPUs:              "1.5",
	CPUWeight:         200,
	Tasks:             64,
	IOWeight:          50,
}

// limited is a create of the container with l.
func limited(
	l types.Limits,
) CreateInput {
	return CreateInput{Name: name, Image: image, Limits: l}
}

// The host's docker, and the container's state on it.
var (
	answers = behavior.Prints(versionCmd, "29.1.3\n")
	details = behavior.Prints(inspectCmd, inspected)
	running = behavior.Prints(psCmd, ps("running", "Up 2 minutes"))
	made    = behavior.Prints(createCmd, id+"\n")
	created = behavior.PrintsAfter(createCmd, psCmd, ps("created", "Created"))
	started = behavior.PrintsAfter("docker start osapitest", psCmd, ps("running", "Up 1 second"))
	stopped = behavior.PrintsAfter(
		"docker stop -t 1 osapitest",
		psCmd,
		ps("exited", "Exited (143) 1 second ago"),
	)
	removed  = behavior.PrintsAfter("docker rm -f osapitest", psCmd, "")
	toCreate = CreateInput{Name: name, Image: image, Command: []string{"sleep", "300"}}
	toLimit  = CreateInput{
		Name:    name,
		Image:   image,
		Command: []string{"sleep", "300"},
		Limits:  workloadLimits,
	}
	toRun = CreateInput{
		Name:      name,
		Image:     image,
		Command:   []string{"sleep", "300"},
		AutoStart: true,
	}
)

// web is the container that the read examples list.
var web = Entry{
	ID: id, Name: name, Image: image, State: "running", Summary: "Up 2 minutes",
	Created: "2026-11-22T10:00:00Z", Ports: []string{"0.0.0.0:8080->80/tcp"},
	Mounts:   []string{"/srv/data:/data:ro"},
	Networks: []string{"bridge 198.51.100.2 via 198.51.100.1"},
	EnvNames: []string{"PATH", "APP_TOKEN"},
}

// Behavior is the docker definition.
var Behavior = behavior.Register(behavior.Define(
	"docker", "The Docker containers of the host",
	behavior.Title("Container"),
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaContainers),
	behavior.CLI,
	behavior.Platform(behavior.PlatformLinux, newCLI),
	// The docker command changes its SELinux domain to reach the socket of
	// the daemon on Fedora and openSUSE, which NoNewPrivileges=yes stops.
	behavior.Relaxes(behavior.NoNewPrivileges),
	behavior.Root("docker", "rm", "-f", shapeName).RootEquivalent().
		WritesNothing(),
	behavior.Root("docker", "start", shapeName).RootEquivalent().
		WritesNothing(),
	behavior.Root("docker", "stop", shapeName).RootEquivalent().
		WritesNothing(),
	behavior.Root("docker", "stop", "-t", shapeTimeout, shapeName).RootEquivalent().
		WritesNothing(),
	behavior.Runs("docker"),
	behavior.Options(steps()...),
	behavior.Read("list", List).
		Describe("List the containers of the host").
		Explain("Reads each container as root, in the read step containers, through gohai's "+
			"docker collector, which runs docker ps and docker inspect: the agent is in no "+
			"group that reaches docker. state limits the list to the running or the stopped ones. "+
			"A host whose docker does not answer reports skipped. The environment of a "+
			"container shows only the names of its variables: osapi never reads their values.").
		Example("A host with a container", ListInput{}, []Entry{web},
			answers, running, details,
		).
		Example("Only the stopped ones", ListInput{State: "stopped"}, []Entry{},
			answers, running, details,
		).
		Fails("A state that is not one", ListInput{State: "paused"}, "enum"),
	behavior.Read("get", Get).Key("name").
		Describe("Get one container").
		Explain("Reads one container by its name, its ID or the start of its ID. A container "+
			"that the host does not have is not found.").
		Example("A container", GetInput{Name: name}, web, answers, running, details,
			behavior.NotLive("the container is the one that the docker write examples make, "+
				"and their reads back read it")).
		Fails("A container that the host does not have", GetInput{Name: "nothere"}, "not found").
		Fails("A name that is an option", GetInput{Name: "-f"}, "container_id").
		Fails("A name longer than 255 characters", GetInput{Name: strings.Repeat("a", 256)}, "max"),
	behavior.Write("create", Create).
		AdminOnly().
		Describe("Create a container").
		Explain("Runs docker create, which pulls the image when the host does not have it. "+
			"Its permission is docker:write, which only the admin role gets: a container that "+
			"names a command and a bind mount of / runs as root on the host. A host whose "+
			"enabled list does not name command refuses a create with a command or a bind "+
			"mount, as it refuses a command. "+
			"The environment goes on docker's standard input, not in its arguments, which "+
			"each user of the host can read. auto_start starts the container once it is made. "+
			"A container of the name that the host has already is not made again, and "+
			"reports changed: false.").
		Example("Create a container", toCreate, Result{Name: name, ID: id, Changed: true},
			answers, made, created, details,
			behavior.Ran("osapi", "agent", "privileged", "run", "docker", "create"),
			behavior.Reads(GetInput{Name: "osapitest"}, Entry{Name: "osapitest", Image: "alpine:3.20"}),
		).
		Example("A container with resource limits, which docker inspect shows",
			toLimit, Result{Name: name, ID: id, Changed: true, Limits: workloadLimits},
			answers,
			behavior.Prints(limitedCmd, id+"\n"),
			behavior.PrintsAfter(limitedCmd, psCmd, ps("created", "Created")),
			behavior.Prints(inspectCmd, inspectedLimited),
			behavior.Ran("osapi", "agent", "privileged", "run", "docker", "create"),
			behavior.Reads(GetInput{Name: "osapitest"}, Entry{Name: "osapitest", Limits: workloadLimits}),
		).
		Example("A container that the host has", toCreate, Result{Name: name, ID: id},
			answers, made, created, details,
			behavior.After(toCreate),
			behavior.Reads(GetInput{Name: "osapitest"}, Entry{Name: "osapitest", Image: "alpine:3.20"}),
		).
		Fails("A name that is an option", CreateInput{Name: "-f", Image: image}, "container_id").
		Fails("No image", CreateInput{Name: name}, "required").
		Fails("An environment variable name that docker does not take as one",
			CreateInput{
				Name:  name,
				Image: image,
				Env:   map[string]secret.Value{"1X": "a"},
			}, "env_name").
		Fails("An image that is an option", CreateInput{Name: name, Image: "--privileged"}, "image_ref").
		Fails("A hostname that is an option",
			CreateInput{Name: name, Image: image, HostName: "-x"}, "dns_name").
		Fails("A hostname longer than 253 characters",
			CreateInput{
				Name: name, Image: image,
				// Labels of 63 characters, which dns_name takes, 257 in all.
				HostName: strings.Repeat(strings.Repeat("a", 63)+".", 4) + "a",
			}, "max").
		Fails("A DNS server that is not an address",
			CreateInput{Name: name, Image: image, DNS: []string{"nameserver"}}, "ip").
		Fails("A port that is not host:container",
			CreateInput{Name: name, Image: image, Ports: []string{"80"}}, "port_mapping").
		Fails("A bind mount that is not two absolute paths",
			CreateInput{
				Name:    name,
				Image:   image,
				Volumes: []string{"data:/data"},
			}, "volume_mapping").
		Fails("No name", CreateInput{Image: image}, "required").
		Fails("A name longer than 255 characters", CreateInput{Name: strings.Repeat("a", 256), Image: image}, "max").
		Fails("An image longer than 512 characters",
			CreateInput{Name: name, Image: strings.Repeat("a", 513)}, "max").
		Fails("A memory that is not a size", limited(types.Limits{Memory: "512MB"}), "limit_size").
		Fails("A memory reservation over the memory",
			limited(types.Limits{Memory: "256M", MemoryReservation: "1G"}), "limit_reserve").
		Fails("CPUs with three decimals", limited(types.Limits{CPUs: "0.125"}), "limit_cpus").
		Fails("A CPU weight over 10000", limited(types.Limits{CPUWeight: 10001}), "max").
		Fails("Tasks under 1", limited(types.Limits{Tasks: -1}), "min").
		Fails("An IO weight under 1", limited(types.Limits{IOWeight: -1}), "min"),
	behavior.Write("delete", Delete).Key("name").
		AdminOnly().
		Describe("Remove a container").
		Explain("Runs docker rm -f, which also removes a container that runs: a delete "+
			"leaves no container of the name. A container that the host does not have "+
			"reports changed: false.").
		Example("Remove a container", DeleteInput{Name: name}, Result{Name: name, Changed: true},
			answers, made, created, removed, details,
			behavior.After(toCreate),
			behavior.Ran("docker", "rm", "-f", name),
			behavior.ReadsNone(GetInput{Name: "osapitest"}, Entry{Name: "osapitest"}, "name"),
		).
		Example("A container that the host does not have", DeleteInput{Name: name},
			Result{Name: name}, answers,
			behavior.ReadsNone(GetInput{Name: "osapitest"}, Entry{Name: "osapitest"}, "name"),
		).
		Fails("A name that is an option", DeleteInput{Name: "-f"}, "container_id").
		Fails("A name longer than 255 characters", DeleteInput{Name: strings.Repeat("a", 256)}, "max"),
	behavior.Action("start", Start).AdminOnly().Key("name").
		Describe("Start a container").
		Explain("Runs docker start. A container that runs already reports changed: false, and "+
			"one that the host does not have is not found.").
		Example("Start a container", StartInput{Name: name}, Result{Name: name, Changed: true},
			answers, made, created, started, details,
			behavior.After(toCreate),
			behavior.Ran("docker", "start", name),
			behavior.Reads(GetInput{Name: "osapitest"}, Entry{Name: "osapitest", State: "running"}),
		).
		Example("A container that runs already", StartInput{Name: name}, Result{Name: name},
			answers, made, created, started, details,
			behavior.After(toRun),
			behavior.Reads(GetInput{Name: "osapitest"}, Entry{Name: "osapitest", State: "running"}),
		).
		Fails("A container that the host does not have", StartInput{Name: "nothere"}, "not found").
		Fails("A name that is an option", StartInput{Name: "-f"}, "container_id").
		Fails("A name longer than 255 characters", StartInput{Name: strings.Repeat("a", 256)}, "max"),
	behavior.Action("stop", Stop).AdminOnly().Key("name").
		Describe("Stop a container").
		Explain("Runs docker stop, which waits timeout seconds before docker kills the "+
			"container, or docker's default of 10 when it is 0. A container that does not "+
			"run reports changed: false.").
		Example("Stop a container", StopInput{Name: name, Timeout: 1}, Result{Name: name, Changed: true},
			answers, made, created, started, stopped, details,
			behavior.After(toRun),
			behavior.Ran("docker", "stop", "-t", "1", name),
			behavior.ReadsNone(GetInput{Name: "osapitest"}, Entry{Name: "osapitest", State: "running"}, "name", "state"),
		).
		Example("A container that does not run", StopInput{Name: name, Timeout: 1}, Result{Name: name},
			answers, made, created, details,
			behavior.After(toCreate),
			behavior.ReadsNone(GetInput{Name: "osapitest"}, Entry{Name: "osapitest", State: "running"}, "name", "state"),
		).
		Fails("A container that the host does not have", StopInput{Name: "nothere"}, "not found").
		Fails("A name that is an option", StopInput{Name: "-f"}, "container_id").
		Fails("A name longer than 255 characters", StopInput{Name: strings.Repeat("a", 256)}, "max").
		Fails("A timeout longer than 300 seconds", StopInput{Name: name, Timeout: 301}, "max").
		Fails("A negative timeout", StopInput{Name: name, Timeout: -1}, "min"),
	behavior.Action("exec", Exec).Key("name").
		ReadsNothing("the output of the command in the container is its result, which the call answers").
		PermitAs(types.VerbExec).
		Always().
		Describe("Run a command in a container").
		Explain("Runs docker exec, and answers what the command wrote to standard output and "+
			"to standard error, and its exit code. A command that exits with a code other "+
			"than 0 is an answer, not a failure. It changes what the command changes, which "+
			"osapi cannot tell, so it reports changed: true. Its permission is docker:exec, "+
			"which only the admin role gets, apart from the docker:execute of start and stop. A host whose enabled list does not name command "+
			"(osapi agent privileged enable --name command) refuses it, as it refuses a command. The answer fits in the 1 MiB of output that the root broker "+
			"keeps. A stream gets half of it, and the room that the other stream does not "+
			"use. A stream that is longer ends with the line [N more bytes of output not "+
			"kept].").
		Example("Run a command", ExecInput{Name: name, Command: []string{"echo", "hello"}},
			ExecResult{Stdout: "hello\n", Changed: true},
			answers, made, created, started, details,
			behavior.Prints("docker exec -- osapitest echo hello", "hello\n"),
			behavior.After(toRun),
			behavior.Ran("osapi", "agent", "privileged", "run", "docker", "exec"),
		).
		Fails("An empty command", ExecInput{Name: name, Command: []string{}}, "min").
		Fails("No command", ExecInput{Name: name}, "required").
		Fails("An environment variable name that docker does not take as one",
			ExecInput{
				Name:    name,
				Command: []string{"env"},
				Env:     map[string]secret.Value{"1X": "a"},
			},
			"env_name").
		Fails("A name that is an option", ExecInput{Name: "-f", Command: []string{"true"}}, "container_id").
		Fails("A name longer than 255 characters",
			ExecInput{Name: strings.Repeat("a", 256), Command: []string{"true"}}, "max").
		Fails("A working directory that is not absolute",
			ExecInput{Name: name, Command: []string{"pwd"}, WorkingDir: "tmp"}, "startswith"),
))

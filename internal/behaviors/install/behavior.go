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

// Package install is the install behavior: the chain of behaviors that
// osapi install runs in its own process to put NATS, the controller and the
// agent on a host as services, and that osapi uninstall runs to take them
// away.
package install

import (
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/behaviors/user"
)

// The host of the examples: the binary, a kernel whose range of ping holds
// each group, and systemd with no unit of osapi.
var exampleHost = []behavior.HostOption{
	behavior.Exists("/usr/local/bin/osapi", "osapi"),
	behavior.Exists("/proc/sys/net/ipv4/ping_group_range", "0\t2147483647\n"),
	behavior.Exists("/etc/group", "root:x:0:\nosapi:x:999:\n"),
	behavior.Exists("/etc/passwd", "root:x:0:0:root:/root:/bin/sh\n"),
	behavior.Exists("/run/systemd/system/session-1.scope", "[Unit]\n"),
	behavior.Prints(
		"systemctl list-units --type=service,socket,timer --all --no-pager --plain",
		"",
	),
	behavior.Prints(
		"systemctl list-unit-files --type=service,socket,timer --no-legend --no-pager",
		"",
	),
}

// Behavior is the install definition.
var Behavior = behavior.Register(behavior.Define(
	"install", "The install of osapi on a host",
	behavior.Node,
	behavior.Local,
	behavior.Requires(group.Behavior, user.Behavior, directory.Behavior, file.Behavior,
		service.Behavior, sysctl.Behavior),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	// The install of the agent loads the SELinux module of osapi on a host
	// where SELinux is enabled, which has semodule, and the AppArmor profile
	// of the agent on a host where AppArmor is enabled, which has
	// apparmor_parser.
	behavior.RunsIfPresent("semodule", "apparmor_parser"),
	behavior.Read("get", Get).
		Describe("Show what the install would change").
		Explain("Reads each item that update makes for the components: the groups, the "+
			"users, the directories, the files with their owners and modes, the copy of the "+
			"credentials of NATS, the enabled list of the broker, the units and the state of "+
			"each service, the range of ping of the agent, and the restart of each service "+
			"that update starts again. Each step says whether update would change it. It "+
			"changes nothing: osapi install --dry-run prints it.").
		Example("What the install of the agent would change on a new host",
			GetInput{Components: []Component{Agent}, Binary: "/usr/local/bin/osapi"},
			Result{Changed: true, Steps: []Step{
				{"group", "create", "osapi", false},
				{"user", "create", "osapi", true},
				{"group", "create", Admin, true},
				{"directory", "update", StateDir, true},
				{"directory", "update", AgentDir, true},
				{"directory", "update", AgentKeyDir, true},
				{"directory", "update", "/var/lib/osapi/privileged", true},
				{"directory", "update", "/etc/osapi/privileged", true},
				{"file", "update", "/etc/osapi/privileged/enabled", true},
				{"sysctl", "create", pingRange, false},
				{"file", "update", AgentConfig, true},
				{"service", "create", "privileged.socket", true},
				{"service", "create", "privileged@", true},
				{"service", "create", "rescue-boot", true},
				{"service", "create", "rescue@", true},
				{"service", "create", "netplan-check@", true},
				{"service", "create", "agent", true},
				{"service", "enable", "rescue-boot", true},
				{"service", "enable", "privileged.socket", true},
				{"service", "start", "privileged.socket", true},
				{"service", "enable", "agent", true},
				{"service", "start", "agent", true},
				{"file", "update", BinarySum, true},
			}}, exampleHost...).
		Fails("No component", GetInput{Binary: "/usr/local/bin/osapi"}, "components").
		Fails("An empty list of components", GetInput{
			Components: []Component{}, Binary: "/usr/local/bin/osapi",
		}, "min").
		Fails("A component that is not one", GetInput{
			Components: []Component{"web"}, Binary: "/usr/local/bin/osapi",
		}, "enum").
		Fails("A relative binary", GetInput{
			Components: []Component{NATS}, Binary: "osapi",
		}, "startswith").
		Fails("A URL that is not one of HTTP", GetInput{
			Components: []Component{
				Controller,
			},
			Binary: "/usr/local/bin/osapi",
			URL:    "ops.example.com",
		}, "http_url").
		Fails("A behavior name over 64 characters", GetInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			Privileged: []string{strings.Repeat("a", 65)},
		}, "max").
		Fails("An empty behavior name", GetInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			Privileged: []string{""},
		}, "min"),
	behavior.Write("update", Update).AdminOnly().
		Describe("Install osapi on the host").
		Explain("Makes each component, in the order NATS, the controller and the agent, "+
			"with the behaviors that it requires: group create, user create, directory update, "+
			"file update, service create or update, service enable and start, and for the agent "+
			"sysctl create for the range of ping. It waits for NATS to make its certificate "+
			"and its credentials, and copies the credentials that the controller uses. It "+
			"waits for the controller to make its key, and copies its public key, "+
			"controller.pub, to the key directory of NATS on the same host. It "+
			"writes the config of a component only when the host does not have it. It "+
			"refuses a join string when the host has the config of the agent. It refuses a "+
			"join string that is not a NATS join string (nats:// or tls://), and a config of "+
			"the agent with no NATS join string and no NATS of its own: an osapi:// join gives "+
			"the agent no NATS settings, and such an agent cannot read the certificate and the "+
			"credentials of the NATS server of the host. It restarts a "+
			"service whose unit or config changed, each one when the binary changed, and "+
			"each one with restart.").
		Fails("No component", UpdateInput{Binary: "/usr/local/bin/osapi"}, "components").
		Fails("An empty list of components", UpdateInput{
			Components: []Component{}, Binary: "/usr/local/bin/osapi",
		}, "min").
		Fails("A component that is not one", UpdateInput{
			Components: []Component{"web"}, Binary: "/usr/local/bin/osapi",
		}, "enum").
		Fails("A behavior name over 64 characters", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			Privileged: []string{strings.Repeat("a", 65)},
		}, "max").
		Fails("A relative binary", UpdateInput{
			Components: []Component{NATS}, Binary: "osapi",
		}, "startswith").
		Fails("A URL that is not one of HTTP", UpdateInput{
			Components: []Component{
				Controller,
			},
			Binary: "/usr/local/bin/osapi",
			URL:    "ops.example.com",
		}, "http_url").
		Fails("A join string on two lines", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi", Join: "a\nb",
		}, "no_linebreak").
		Fails("A tracing endpoint on two lines", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			Tracing: "collector.example.com:4317\nx",
		}, "no_linebreak").
		Fails("A tracing endpoint over 255 characters", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			Tracing: strings.Repeat("a", 256),
		}, "max").
		Fails("A server name of the collector on two lines", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			TracingServerName: "collector.example.com\nx",
		}, "no_linebreak").
		Fails("A server name of the collector over 255 characters", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			TracingServerName: strings.Repeat("a", 256),
		}, "max").
		Fails("A relative CA file of the collector", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			TracingCAFile: "ca.pem",
		}, "startswith").
		Fails("A CA file of the collector on two lines", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			TracingCAFile: "/etc/ssl/ca.pem\nx",
		}, "no_linebreak").
		Fails("A CA file of the collector over 4096 characters", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			TracingCAFile: "/" + strings.Repeat("a", 4096),
		}, "max").
		Fails("An empty behavior name", UpdateInput{
			Components: []Component{Agent}, Binary: "/usr/local/bin/osapi",
			Privileged: []string{""},
		}, "min"),
	behavior.Write("delete", Delete).AdminOnly().
		Describe("Remove osapi from the host").
		Explain("Stops and removes the units of each component, the agent first, and the "+
			"range of ping of the agent. With purge it also removes the config files and the "+
			"state directories, and when it removes each component, all of /var/lib/osapi, "+
			"so the host is new to osapi. It keeps the users and the groups: a file that a user owns "+
			"can stay on the host, and a new user with its ID would get it.").
		Example("Remove an agent that the host does not have",
			DeleteInput{Components: []Component{Agent}, Purge: true},
			Result{Steps: []Step{
				{"service", "delete", "agent", false},
				{"service", "delete", "netplan-check@", false},
				{"service", "delete", "rescue@", false},
				{"service", "delete", "rescue-boot", false},
				{"service", "delete", "privileged@", false},
				{"service", "delete", "privileged.socket", false},
				{"sysctl", "delete", pingRange, false},
				{"file", "delete", AgentConfig, false},
				{"file", "delete", "/etc/osapi/privileged/enabled", false},
				{"directory", "delete", AgentDir, false},
				{"directory", "delete", "/var/lib/osapi/privileged", false},
				{"directory", "delete", "/etc/osapi/privileged", false},
			}}, exampleHost...).
		Fails("No component", DeleteInput{}, "components").
		Fails("An empty list of components", DeleteInput{Components: []Component{}}, "min").
		Fails("A component that is not one", DeleteInput{Components: []Component{"web"}},
			"enum"),
))

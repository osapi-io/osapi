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
	"fmt"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	groupBehavior     = "group"
	exOsapi           = "osapi"
	directoryBehavior = "directory"
	fileBehavior      = "file"
	serviceBehavior   = "service"
	exSocket          = "privileged.socket"
	exWeb             = "web"
	exRelease         = "osapi-1.1.0"
)

// The host of the examples: the binary, at the path of the install and at
// the path of the binary that runs, which the plan reads, a kernel whose
// range of ping holds each group, and systemd with no unit of osapi.
var exampleHost = []behavior.ExampleOption{
	behavior.Exists(Binary, exOsapi),
	behavior.Exists(runningBinary(), exOsapi),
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

// runningBinary is the path of the binary that runs the examples. osapi dsl
// docs generate runs them from a build of go run, at a path that changes
// with each build, so the plan of get reads the same binary each time.
func runningBinary() string {
	if p, err := executable(); err == nil {
		return p
	}

	return Binary
}

// noReadBack is why no read shows what an install or an uninstall wrote:
// get is the plan of the next install, not the state of the host.
const noReadBack = "get is the plan of the next install, which update and delete do not set"

// installHost is the host of the example of update: exampleHost, with the
// config and the accounts of an agent that a person installed.
var installHost = append(slices.Clone(exampleHost),
	behavior.Exists(AgentConfig, "agent: {join: \"tls://nats.example.com:4222?token=t\"}\n"),
	behavior.Exists("/etc/group", "root:x:0:\nosapi:x:999:\nosapi-admin:x:998:\n"),
	behavior.Exists("/etc/passwd",
		"root:x:0:0:root:/root:/bin/sh\nosapi:x:999:999::/nonexistent:/usr/sbin/nologin\n"),
)

// sixLabels are more labels than the config of an agent takes.
var sixLabels = map[string]string{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6"}

// newSum is the SHA-256 of the binary of the example of an upgrade.
const newSum = "282721ce79a6517f6c85b31c7b3bbdbaab1122e21c2fb82f562333838d6756c9"

// manyKeys are 257 keys of a config, one over the most that an input takes.
func manyKeys() map[string]any {
	keys := make(map[string]any, 257)
	for i := range 257 {
		keys[fmt.Sprintf("agent.key%d", i)] = "x"
	}

	return keys
}

// configKey is the rule of a key of the config of role in update: the keys
// that config.<role> of the Cluster spec takes. The step checks each value.
func configKey(
	role clusterspec.HostRole,
) behavior.Option {
	spec := "config." + string(role) + " of the Cluster spec"

	return behavior.Validator(string(role)+"_config_key",
		func(name string) bool { return clusterspec.KeyProblem(role, name) == "" },
		func(t behavior.Target) {
			t.Describe("Each key is one that " + spec + " takes: a key of the " + string(role) +
				" in osapi config list, and not a list, a map, a key that each host keeps or a " +
				"secret that no component resolves.")
		},
		"is not a key that "+spec+" takes")
}

// Behavior is the install definition.
var Behavior = behavior.Register(behavior.Define(
	"install", "The install of osapi on a host",
	behavior.Node,
	behavior.Requires(requires...),
	// The sum of the binary that a caller names, at the path where the
	// install puts it.
	behavior.ReadsFiles(Binary),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	// Root runs the chain of the install in the step of each method.
	behavior.Options(steps()...),
	behavior.API,
	behavior.Area(types.AreaSoftware),
	behavior.CLI,
	// nats_files is the rule of --nats-auth of osapi install, which has no
	// field of a request.
	behavior.Validator("nats_files", validRemoteFiles,
		func(t behavior.Target) {
			t.Describe("A JSON object of each file and its content: controller.creds, the " +
				"other files of nats-auth that the controller uses, and nats.crt.")
		},
		"is not a JSON object of controller.creds and the other files of NATS that the "+
			"controller takes"),
	configKey(clusterspec.RoleNATS),
	configKey(clusterspec.RoleController),
	configKey(clusterspec.RoleAgent),
	behavior.Read("get", Get).
		Describe("Show what the install would change").
		Explain("Reads each item that update makes for the components: the groups, the "+
			"users, the directories, the files with their owners and modes, the copy of the "+
			"credentials of NATS, the enabled list of the broker, the units and the state of "+
			"each service, the range of ping of the agent, and the restart of each service "+
			"that update starts again, with the binary that runs. Each step says whether "+
			"update would change it. It does not read the labels, so it shows a config of "+
			"the agent that the host has as it is. It changes nothing: osapi install "+
			"--dry-run prints it.").
		Example("What the install of the agent would change on a new host",
			GetInput{Components: []Part{Agent}},
			Result{Changed: true, Steps: []Step{
				{Behavior: groupBehavior, Method: methodCreate, Item: exOsapi, Changed: false},
				{Behavior: "user", Method: methodCreate, Item: exOsapi, Changed: true},
				{Behavior: groupBehavior, Method: methodCreate, Item: Admin, Changed: true},
				{Behavior: directoryBehavior, Method: methodUpdate, Item: StateDir, Changed: true},
				{Behavior: directoryBehavior, Method: methodUpdate, Item: AgentDir, Changed: true},
				{
					Behavior: directoryBehavior,
					Method:   methodUpdate,
					Item:     AgentKeyDir,
					Changed:  true,
				},
				{
					Behavior: directoryBehavior,
					Method:   methodUpdate,
					Item:     "/var/lib/osapi/privileged",
					Changed:  true,
				},
				{
					Behavior: directoryBehavior,
					Method:   methodUpdate,
					Item:     "/etc/osapi/privileged",
					Changed:  true,
				},
				{
					Behavior: fileBehavior,
					Method:   methodUpdate,
					Item:     "/etc/osapi/privileged/enabled",
					Changed:  true,
				},
				{Behavior: "sysctl", Method: methodCreate, Item: pingRange, Changed: false},
				{Behavior: fileBehavior, Method: methodUpdate, Item: AgentConfig, Changed: true},
				{
					Behavior: fileBehavior,
					Method:   methodUpdate,
					Item:     componentSlice.path,
					Changed:  true,
				},
				{
					Behavior: fileBehavior,
					Method:   methodUpdate,
					Item:     workSlice(nil).path,
					Changed:  true,
				},
				{Behavior: serviceBehavior, Method: methodCreate, Item: exSocket, Changed: true},
				{
					Behavior: serviceBehavior,
					Method:   methodCreate,
					Item:     "privileged@",
					Changed:  true,
				},
				{
					Behavior: serviceBehavior,
					Method:   methodCreate,
					Item:     rescueBootUnit,
					Changed:  true,
				},
				{Behavior: serviceBehavior, Method: methodCreate, Item: "rescue@", Changed: true},
				{
					Behavior: serviceBehavior,
					Method:   methodCreate,
					Item:     "netplan-check@",
					Changed:  true,
				},
				{Behavior: serviceBehavior, Method: methodCreate, Item: agentUnit, Changed: true},
				{
					Behavior: serviceBehavior,
					Method:   methodEnable,
					Item:     rescueBootUnit,
					Changed:  true,
				},
				{Behavior: serviceBehavior, Method: methodEnable, Item: exSocket, Changed: true},
				{Behavior: serviceBehavior, Method: methodStart, Item: exSocket, Changed: true},
				{Behavior: serviceBehavior, Method: methodEnable, Item: agentUnit, Changed: true},
				{Behavior: serviceBehavior, Method: methodStart, Item: agentUnit, Changed: true},
				{Behavior: fileBehavior, Method: methodUpdate, Item: BinarySum, Changed: true},
			}}, exampleHost...).
		Fails("No component", GetInput{}, "components").
		Fails("An empty list of components", GetInput{
			Components: []Part{},
		}, "min").
		Fails("A component that is not one", GetInput{
			Components: []Part{exWeb},
		}, "enum").
		Fails("A URL that is not one of HTTP", GetInput{
			Components: []Part{
				Controller,
			},
			URL: "ops.example.com",
		}, "http_url").
		Fails("A behavior name over 64 characters", GetInput{
			Components: []Part{Agent},
			Privileged: []string{strings.Repeat("a", 65)},
		}, "max").
		Fails("An empty behavior name", GetInput{
			Components: []Part{Agent},
			Privileged: []string{""},
		}, "min"),
	behavior.Write("update", Update).AdminOnly().
		Disrupts("it installs osapi again on the host that runs the test, and restarts it").
		ReadsNothing(noReadBack).
		Describe("Install osapi on the host").
		Explain("Makes each component, in the order NATS, the controller and the agent, "+
			"with the behaviors that it requires: group create, user create, directory update, "+
			"file update, service create or update, service enable and start, and for the agent "+
			"sysctl create for the range of ping. It waits for NATS to make its certificate "+
			"and its credentials, starts NATS again when its binary is new, and copies the "+
			"credentials that the controller uses. The request takes no credential of NATS. It "+
			"waits for the controller to make its key, and copies its public key, "+
			"controller.pub, to the key directory of NATS on the same host. It "+
			"writes the config of NATS and of the controller only when the host does not have "+
			"it. In the config of the agent that the host has, it sets the labels, removes "+
			"each other label, and keeps each other key, such as the join string. With "+
			"managed, for a host of the Cluster spec, it writes the config of each component "+
			"from the keys of the input. It keeps the NATS settings that its file has, and "+
			"each key that can cut the host from the cluster, such as a port, a key directory or "+
			"a certificate of NATS: the input cannot have such a key. Each other edit of the file "+
			"goes away, and goes in the spec. With NATS and the controller on two hosts, only "+
			"osapi cluster apply writes the first config, so it refuses a host with none. It "+
			"refuses a config that breaks a "+
			"rule of osapi config validate, and the host keeps its file. It "+
			"refuses a join string when the host has the config of the agent. It refuses a "+
			"join string that is not a NATS join string (nats:// or tls://), and a config of "+
			"the agent with no NATS join string and no NATS of its own: an osapi:// join gives "+
			"the agent no NATS settings, and such an agent cannot read the certificate and the "+
			"credentials of the NATS server of the host. It restarts a "+
			"service whose unit or config changed, the controller when its credentials changed, "+
			"each one when the binary changed, and "+
			"each one with restart. It runs the chain as root, in the privileged step "+
			"install of the root broker, which is root equivalent: a host runs it only "+
			"when its admin ran sudo osapi agent privileged enable --name install. Thus a list of "+
			"privileged that is not empty has install: without it, the host takes no later "+
			"update. With object "+
			"and sha256, it first copies a new binary from the object store to binary. The agent "+
			"checks that a build key of the fleet that is not revoked signed the SHA-256 and "+
			"each extension of the object, as osapi cluster apply and osapi xbuild --sign ask "+
			"the controller to: allow_unsigned installs a development build with no signature. "+
			"The agent writes the object in its state directory. The step checks its "+
			"SHA-256 as root, and that it is osapi for the CPU of the host. It also checks "+
			"that the build key of /usr/local/bin/osapi.sig signed it, with each extension. "+
			"osapi cluster apply writes that file on each host. A host whose root wrote the "+
			"file /etc/osapi/privileged/allow-unsigned takes a binary with no signature. Then "+
			"the step copies the bytes that it checked, only to /usr/local/bin/osapi. The "+
			"controller refuses an object that is not osapi for each host of the "+
			"target before it sends the job. When the agent of the host runs the update, "+
			"the step restarts the agent five seconds later, so the agent writes the result of "+
			"its job first.").
		Example("Upgrade the agent to a development build from the object store, which no key "+
			"of the fleet signed, on a host that has its config and whose root allows a "+
			"development build",
			UpdateInput{
				Components:    []Part{Agent},
				Binary:        Binary,
				Object:        exRelease,
				SHA256:        newSum,
				Labels:        map[string]string{groupBehavior: exWeb},
				AllowUnsigned: true,
			},
			Result{Changed: true, Restarted: []string{"osapi-agent"}, Steps: []Step{
				{Behavior: fileBehavior, Method: methodUpdate, Item: Binary, Changed: true},
				{Behavior: groupBehavior, Method: methodCreate, Item: exOsapi, Changed: false},
				{Behavior: "user", Method: methodCreate, Item: exOsapi, Changed: false},
				{Behavior: groupBehavior, Method: methodCreate, Item: Admin, Changed: false},
				{Behavior: directoryBehavior, Method: methodUpdate, Item: StateDir, Changed: true},
				{Behavior: directoryBehavior, Method: methodUpdate, Item: AgentDir, Changed: true},
				{
					Behavior: directoryBehavior,
					Method:   methodUpdate,
					Item:     AgentKeyDir,
					Changed:  true,
				},
				{
					Behavior: directoryBehavior,
					Method:   methodUpdate,
					Item:     "/var/lib/osapi/privileged",
					Changed:  true,
				},
				{
					Behavior: directoryBehavior,
					Method:   methodUpdate,
					Item:     "/etc/osapi/privileged",
					Changed:  false,
				},
				{
					Behavior: fileBehavior,
					Method:   methodUpdate,
					Item:     "/etc/osapi/privileged/enabled",
					Changed:  true,
				},
				{Behavior: fileBehavior, Method: methodUpdate, Item: AgentConfig, Changed: true},
				{
					Behavior: fileBehavior,
					Method:   methodUpdate,
					Item:     componentSlice.path,
					Changed:  true,
				},
				{
					Behavior: fileBehavior,
					Method:   methodUpdate,
					Item:     workSlice(nil).path,
					Changed:  true,
				},
				{Behavior: serviceBehavior, Method: methodCreate, Item: exSocket, Changed: true},
				{
					Behavior: serviceBehavior,
					Method:   methodCreate,
					Item:     "privileged@",
					Changed:  true,
				},
				{
					Behavior: serviceBehavior,
					Method:   methodCreate,
					Item:     rescueBootUnit,
					Changed:  true,
				},
				{Behavior: serviceBehavior, Method: methodCreate, Item: "rescue@", Changed: true},
				{
					Behavior: serviceBehavior,
					Method:   methodCreate,
					Item:     "netplan-check@",
					Changed:  true,
				},
				{Behavior: serviceBehavior, Method: methodCreate, Item: agentUnit, Changed: true},
				{
					Behavior: serviceBehavior,
					Method:   methodEnable,
					Item:     rescueBootUnit,
					Changed:  false,
				},
				{Behavior: serviceBehavior, Method: methodEnable, Item: exSocket, Changed: false},
				{Behavior: serviceBehavior, Method: methodStart, Item: exSocket, Changed: false},
				{Behavior: serviceBehavior, Method: methodEnable, Item: agentUnit, Changed: false},
				{Behavior: serviceBehavior, Method: methodStart, Item: agentUnit, Changed: false},
				{Behavior: serviceBehavior, Method: "restart", Item: agentUnit, Changed: true},
				{Behavior: fileBehavior, Method: methodUpdate, Item: BinarySum, Changed: true},
			}},
			append(installHost,
				behavior.Exists(UnsignedSetting, ""),
				behavior.Stored(exRelease, "osapi 1.1.0", types.ContentRaw),
				behavior.Wrote(Binary, "osapi 1.1.0"),
				behavior.Wrote(BinarySum, "agent "+newSum+"\n"))...).
		Fails("No component", UpdateInput{Binary: Binary}, "components").
		Fails("An empty list of components", UpdateInput{
			Components: []Part{}, Binary: Binary,
		}, "min").
		Fails("A component that is not one", UpdateInput{
			Components: []Part{exWeb}, Binary: Binary,
		}, "enum").
		Fails("A behavior name over 64 characters", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			Privileged: []string{"install", strings.Repeat("a", 65)},
		}, "max").
		Fails("An enabled list without install", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			Privileged: []string{"sysctl"},
		}, "has_install").
		Fails("A relative binary", UpdateInput{
			Components: []Part{NATS}, Binary: exOsapi,
		}, "startswith").
		Fails("A URL that is not one of HTTP", UpdateInput{
			Components: []Part{
				Controller,
			},
			Binary: Binary,
			URL:    "ops.example.com",
		}, "http_url").
		Fails("A join string on two lines", UpdateInput{
			Components: []Part{Agent}, Binary: Binary, Join: "a\nb",
		}, "no_linebreak").
		Fails("A tracing endpoint on two lines", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			Tracing: "collector.example.com:4317\nx",
		}, "no_linebreak").
		Fails("A tracing endpoint over 255 characters", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			Tracing: strings.Repeat("a", 256),
		}, "max").
		Fails("A server name of the collector on two lines", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			TracingServerName: "collector.example.com\nx",
		}, "no_linebreak").
		Fails("A server name of the collector over 255 characters", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			TracingServerName: strings.Repeat("a", 256),
		}, "max").
		Fails("A relative CA file of the collector", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			TracingCAFile: "ca.pem",
		}, "startswith").
		Fails("A CA file of the collector on two lines", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			TracingCAFile: "/etc/ssl/ca.pem\nx",
		}, "no_linebreak").
		Fails("A CA file of the collector over 4096 characters", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			TracingCAFile: "/" + strings.Repeat("a", 4096),
		}, "max").
		Fails("An empty behavior name", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			Privileged: []string{"install", ""},
		}, "min").
		Fails("Over 256 keys of NATS", UpdateInput{
			Components: []Part{NATS}, Binary: Binary, Managed: true,
			NATSKeys: manyKeys(),
		}, "max").
		Fails("Over 256 keys of the controller", UpdateInput{
			Components: []Part{Controller}, Binary: Binary, Managed: true,
			ControllerKeys: manyKeys(),
		}, "max").
		Fails("Over 256 keys of the agent", UpdateInput{
			Components: []Part{Agent}, Binary: Binary, Managed: true,
			AgentKeys: manyKeys(),
		}, "max").
		Fails("A key of NATS that osapi does not have", UpdateInput{
			Components: []Part{NATS}, Binary: Binary, Managed: true,
			NATSKeys: map[string]any{"nats.example": "x"},
		}, "nats_config_key").
		Fails("A key of the controller that each host keeps", UpdateInput{
			Components: []Part{Controller}, Binary: Binary, Managed: true,
			ControllerKeys: map[string]any{"controller.api.port": "8080"},
		}, "controller_config_key").
		Fails("A key of the controller in the keys of the agent", UpdateInput{
			Components: []Part{Agent}, Binary: Binary, Managed: true,
			AgentKeys: map[string]any{"controller.api.port": "8080"},
		}, "agent_config_key").
		Fails("An object name over 255 characters", UpdateInput{
			Components: []Part{Agent}, Binary: Binary,
			Object: strings.Repeat("a", 256), SHA256: newSum,
		}, "max").
		Fails("Six labels, more than the agent takes", UpdateInput{
			Components: []Part{Agent}, Binary: Binary, Labels: sixLabels,
		}, "max").
		Fails("An object with no SHA-256", UpdateInput{
			Components: []Part{Agent}, Binary: Binary, Object: exRelease,
		}, "required_with").
		Fails("A SHA-256 in capitals", UpdateInput{
			Components: []Part{Agent}, Binary: Binary, Object: exRelease,
			SHA256: strings.ToUpper(newSum),
		}, "sha256_hex"),
	behavior.Write("delete", Delete).AdminOnly().
		Disrupts("it removes osapi from the host that runs the test").
		ReadsNothing(noReadBack).
		Describe("Remove osapi from the host").
		Explain("Stops and removes the units of each component, the agent first, and the "+
			"range of ping of the agent. With purge it also removes the config files and the "+
			"state directories, and when it removes each component, all of /var/lib/osapi, "+
			"so the host is new to osapi. It keeps the users and the groups: a file that a user owns "+
			"can stay on the host, and a new user with its ID would get it. When the agent of "+
			"the host runs the delete and the components name agent, the delete stops the agent "+
			"and the root broker that run it. Thus the step starts a timer of systemd, and its "+
			"result has one step, the delete of the service agent. Five seconds later the timer "+
			"removes each component that the request names. The log of the unit osapi-uninstall "+
			"has each step: journalctl -u osapi-uninstall. The controller refuses to remove "+
			"nats or a controller that runs on a host of the target, because the request needs "+
			"them: run sudo osapi uninstall on that host.").
		Example("Remove a NATS server that the host does not have",
			DeleteInput{Components: []Part{NATS}, Purge: true},
			Result{Steps: []Step{
				{Behavior: serviceBehavior, Method: methodDelete, Item: "nats", Changed: false},
				{Behavior: fileBehavior, Method: methodDelete, Item: NATSConfig, Changed: false},
				{
					Behavior: directoryBehavior,
					Method:   methodDelete,
					Item:     NATSStoreDir,
					Changed:  false,
				},
				{
					Behavior: fileBehavior,
					Method:   methodDelete,
					Item:     componentSlice.path,
					Changed:  false,
				},
			}}, exampleHost...).
		Fails("No component", DeleteInput{}, "components").
		Fails("An empty list of components", DeleteInput{Components: []Part{}}, "min").
		Fails("A component that is not one", DeleteInput{Components: []Part{exWeb}},
			"enum"),
))

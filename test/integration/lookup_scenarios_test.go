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

package integration_test

import "strings"

// lookupScenarios are the refusals of the rules that the controller checks
// with what it knows. No .Fails of a definition has one: the same input is
// valid on another controller.
func lookupScenarios() []scenario {
	object, command := "osapi-int-lookup-{stamp}", "osapi-int-lookup-{stamp}.cmd"

	return []scenario{
		{
			name: "an object that is not osapi is refused for an install", writeOp: "FILE",
			steps: []step{
				{
					name:  "store a text",
					stdin: "osapi\n",
					cli: []string{
						"client",
						"file",
						"upload",
						"--name",
						object,
						"--file",
						"/dev/stdin",
						"--json",
					},
				},
				lookupRefused(
					"the install refuses the text", "object", "install_object",
					"client", "node", "install", "update", "--target", "{target}",
					"--components", "agent", "--binary", "/usr/local/bin/osapi",
					"--object", object, "--sha256", strings.Repeat("0", 64),
				),
			},
			cleanup: []step{{
				name: "delete the object",
				cli:  []string{"client", "file", "delete", "--name", object, "--json"},
			}},
		},
		{
			name: "a command of two lines is refused for a schedule", writeOp: "FILE",
			steps: []step{
				{
					name:  "store two commands",
					stdin: "/bin/true\n/bin/false\n",
					cli: []string{
						"client",
						"file",
						"upload",
						"--name",
						command,
						"--file",
						"/dev/stdin",
						"--json",
					},
				},
				lookupRefused(
					"the schedule refuses the two commands", "object", "schedule_command",
					"client", "node", "schedule", "create", "--target", "{target}",
					"--name", "osapiintlookup", "--object", command, "--schedule", "daily",
				),
			},
			cleanup: []step{{
				name: "delete the object",
				cli:  []string{"client", "file", "delete", "--name", command, "--json"},
			}},
		},
		{
			// The controller runs on the host of the suite's agent.
			name: "the controller that answers is not removed through itself", ownServer: true,
			steps: []step{
				lookupRefused(
					"the delete refuses the controller", "components", "idle_components",
					"client", "node", "install", "delete", "--target", "{target}",
					"--components", "controller",
				),
			},
		},
	}
}

// lookupRefused is a step whose request the rule of field must refuse, in the
// controller: no host gets a job.
func lookupRefused(
	what string,
	field string,
	rule string,
	cli ...string,
) step {
	return step{
		name: what, fails: true, cli: append(cli, "--json"),
		checks: []check{
			{path: "!all", op: "contains", want: "Body." + field + ": "},
			{path: "!all", op: "contains", want: "(rule " + rule + ")"},
		},
	}
}

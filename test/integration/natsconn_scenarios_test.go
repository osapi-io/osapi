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

// natsConnScenarios read the NATS server that each process is on, from its
// heartbeat: of the controller and the NATS server in health status, and of
// an agent in agent get. Each one has the name that the NATS server gives
// in its own heartbeat: the suite can run on a different host from the
// NATS server, as it does in the lab.
func natsConnScenarios() []scenario {
	return []scenario{
		{
			name:    "each process reports the NATS server that it is on",
			ownNATS: true,
			steps: []step{
				{
					name:    "health status has the NATS server of the controller",
					cli:     []string{"client", "health", "status", "--json"},
					capture: map[string]string{"server": "registry[type=nats].nats.server_name"},
					checks: []check{
						{path: "nats.server_name", op: "==", want: "{server}"},
						{
							path: "registry[type=controller].nats.server_name",
							op:   "==",
							want: "{server}",
						},
						{path: "registry[type=controller].nats.addr", op: "nonempty"},
						{path: "registry[type=controller].nats.configured", op: "nonempty"},
						{path: "registry[type=controller].nats.server_id", op: "prefix", want: "N"},
					},
				},
				{
					name:    "read a Ready agent",
					cli:     []string{"client", "agent", "list", "--json"},
					checks:  []check{{path: "items[state=Ready].hostname", op: "nonempty"}},
					capture: map[string]string{"agent": "items[state=Ready].hostname"},
				},
				{
					name: "agent get has the NATS server of the agent",
					cli:  []string{"client", "agent", "get", "--hostname", "{agent}", "--json"},
					checks: []check{
						{path: "nats.server_name", op: "==", want: "{server}"},
						{path: "nats.addr", op: "nonempty"},
						{path: "nats.configured", op: "nonempty"},
						{path: "nats.server_id", op: "prefix", want: "N"},
					},
				},
			},
		},
	}
}

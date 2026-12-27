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

// Package connectivity is the connectivity behavior: whether the host
// reaches an address, by ICMP ping.
//
//nolint:goconst // the example data of the definition
package connectivity

import (
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Behavior is the connectivity definition. The routes, the agent's
// dispatch, the CLI commands, the spec, the docs pages and the tests of
// every layer above the provider are built from it. osapi dsl behavior spec get
// lists every option.
var Behavior = behavior.Register(behavior.Define(
	"connectivity", "Whether the host reaches an address, by ICMP ping",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaNetworking),
	behavior.CLI,
	// The agent sends the echo requests itself, on an ICMP datagram socket:
	// no root, no broker and no program.
	behavior.Platform(behavior.PlatformLinux, newPinger),
	behavior.Action("ping", Ping).
		ReadsNothing("a ping changes nothing on the host: its result is what the call answers").
		Describe("Ping an address from the host").
		Explain("Sends three ICMP echo requests from the host and reports how many came "+
			"back, and their round-trip times. A host that does not answer is 100% loss, "+
			"not an error. It changes nothing, so it reports changed: false. The agent "+
			"sends the requests on an ICMP datagram socket, with no root. On Linux, the "+
			"group of the agent must be in net.ipv4.ping_group_range, which osapi "+
			"install widens to hold it.").
		// The clock of the fake host does not move, so each round trip there
		// is 0.00ms.
		Example("A host that answers", PingInput{Address: "127.0.0.1"},
			PingResult{
				PacketsSent: 3, PacketsReceived: 3,
				MinRTT: "0.00ms", AvgRTT: "0.00ms", MaxRTT: "0.00ms",
			},
		).
		Example("A host that does not answer", PingInput{Address: "192.0.2.1"},
			PingResult{PacketsSent: 3, PacketLoss: 100},
		).
		Fails("A name, not an address", PingInput{Address: "example.com"}, "ip_or_fact"),
))

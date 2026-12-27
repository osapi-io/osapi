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

// Package uptime is the uptime behavior: how long the host has run since it
// booted.
package uptime

import (
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Behavior is the uptime definition. The routes, the agent's dispatch, the
// CLI commands, the spec, the docs pages and the tests of every layer above
// the provider are built from it. osapi dsl behavior spec get lists every option.
var Behavior = behavior.Register(behavior.Define(
	"uptime", "Get the uptime of target hosts",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaNode),
	behavior.CLI,
	// gohai reads /proc/uptime.
	behavior.Platform(behavior.PlatformLinux, newReader),
	behavior.Read("get", Get).
		Describe("Get the uptime of the host").
		Explain("Reads how long the host has run since it booted, from /proc/uptime. The "+
			"uptime is in days, hours and minutes, and in seconds. A read in part, such as "+
			"a boot time that the agent cannot read, keeps the uptime and gives the parts that "+
			"failed as warnings.").
		Example("A host up for a day, two hours and five minutes", GetInput{},
			Entry{Uptime: "1 day, 2 hours, 5 minutes", Seconds: 93900},
			behavior.Exists("/proc/uptime", "93900.42 180001.15\n"),
			behavior.Exists("/proc/stat", "btime 1767229145\n"),
		).
		Example("A host whose boot time the agent cannot read", GetInput{},
			Entry{
				Uptime: "1 day, 2 hours, 5 minutes", Seconds: 93900,
				Warnings: []string{"read /proc/stat: read /proc/stat: is a directory"},
			},
			behavior.Exists("/proc/uptime", "93900.42 180001.15\n"),
			behavior.Exists("/proc/stat/unreadable", ""),
		),
))

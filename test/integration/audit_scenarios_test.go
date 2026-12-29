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

import (
	"io"
	"net"
	"sync"
	"time"
)

// downSink is an address where nothing listens: a sink there cannot take an
// entry.
const downSink = "127.0.0.1:1"

// syslogReceiver is the address of a syslog server of the suite, which takes
// each connection and reads each message that comes. It starts once.
var syslogReceiver = sync.OnceValue(func() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return downSink
	}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				//nolint:errcheck // the receiver keeps nothing: the sink's status tells the delivery
				_, _ = io.Copy(io.Discard, conn)
			}()
		}
	}()

	return l.Addr().String()
})

// auditSinkScenarios push the audit log of a fixture to its sinks: one that
// takes each entry, and one that is down.
func auditSinkScenarios() []scenario {
	return []scenario{
		{
			name:             "the controller pushes its audit log to its sinks",
			fixture:          true,
			fixtureAutoAdmit: true,
			// Each entry that the start writes is one to send.
			fixtureController: map[string]any{"audit": map[string]any{
				"behind": 1,
				"sinks": []any{
					map[string]any{
						"name":   "int-syslog",
						"type":   "syslog",
						"config": map[string]any{"address": syslogReceiver()},
					},
					map[string]any{
						"name": "int-down", "type": "syslog",
						"config": map[string]any{"address": downSink},
					},
				},
			}},
			steps: []step{
				{
					name: "the sink that takes the log has a position, and the one that is down an error",
					on:   onFixture,
					cli:  []string{"client", "audit", "sink", "list", "--json"},
					checks: []check{
						{path: "items[name=int-syslog].type", op: "==", want: "syslog"},
						{path: "items[name=int-syslog].delivered_at", op: "nonempty"},
						{path: "items[name=int-syslog].position", op: "!=", want: "0"},
						{
							path: "items[name=int-down].error",
							op:   "contains",
							want: "connect to " + downSink,
						},
						{path: "items[name=int-down].error_at", op: "nonempty"},
						{path: "items[name=int-down].backlog", op: "!=", want: "0"},
						{path: "total_items", op: "==", want: "2"},
					},
					wait:  time.Minute,
					pause: 2 * time.Second,
				},
				{
					name: "health status has the condition of the sink that is down",
					on:   onFixture,
					cli:  []string{"client", "health", "status", "--json"},
					checks: []check{
						{
							path: "registry[type=controller].conditions",
							op:   "has",
							want: "AuditSinkBehind",
						},
					},
					wait:  time.Minute,
					pause: 2 * time.Second,
				},
			},
		},
	}
}

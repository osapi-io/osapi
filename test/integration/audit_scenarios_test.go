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

import "time"

// downSink is an address where nothing listens: a sink there cannot take an
// entry.
const downSink = "127.0.0.1:1"

// auditSinkScenarios push the audit log of a fixture to its sinks.
func auditSinkScenarios() []scenario {
	return []scenario{
		{
			name:             "a sink that is down sets AuditSinkBehind on the controller",
			fixture:          true,
			fixtureAutoAdmit: true,
			// Each entry that the start writes is one to send.
			fixtureController: map[string]any{"audit": map[string]any{
				"behind": 1,
				"sinks": []any{map[string]any{
					"name": "int-down", "type": "syslog", "address": downSink,
				}},
			}},
			steps: []step{
				{
					name: "health status has the condition of the controller",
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

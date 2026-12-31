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

// migrationScenarios read the ledger of the migrations that an agent sends
// with its registration. Each row that agent get has is a run that the
// install completed: a failed run stops the install, and the next install
// runs the migration again.
func migrationScenarios() []scenario {
	return []scenario{
		{
			name: "an agent sends the ledger of the migrations of its host",
			steps: []step{
				{
					name:    "read a Ready agent",
					cli:     []string{"client", "agent", "list", "--json"},
					checks:  []check{{path: "items[state=Ready].hostname", op: "nonempty"}},
					capture: map[string]string{"agent": "items[state=Ready].hostname"},
				},
				{
					name: "agent get has no failed run in the ledger of the host",
					cli:  []string{"client", "agent", "get", "--hostname", "{agent}", "--json"},
					checks: []check{
						{path: "hostname", op: "==", want: "{agent}"},
						{path: "migrations[result!=ok].name", op: "empty"},
					},
				},
			},
		},
	}
}

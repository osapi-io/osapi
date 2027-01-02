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

package natsperms

// The sample output of the example, which the docs page of the command
// shows as the CLI prints it. It is shortened: a real list has each stream
// and bucket.
var sampleGet = GetOutput{
	Role:      "agent",
	Namespace: "osapi",
	Publish: []string{
		"$JS.API.INFO",
		"$KV.osapi-agent-registry.agents.{{name()}}",
		"osapi.enroll.request",
	},
	Subscribe: []string{"_INBOX_agent_{{subject()}}.>", "osapi.enroll.response.>"},
	NSC: `--allow-pub "$JS.API.INFO,$KV.osapi-agent-registry.agents.{{name()}},osapi.enroll.request" ` +
		`--allow-sub "_INBOX_agent_{{subject()}}.>,osapi.enroll.response.>"`,
}

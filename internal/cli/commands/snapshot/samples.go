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

package snapshot

// The sample output of the examples, which the docs pages of the commands
// show as the CLI prints them.
var (
	sampleStores = []Store{
		{Name: "osapi-AUDIT", Messages: 4210},
		{Name: "KV_osapi-job-queue", Messages: 812},
		{Name: "KV_osapi-agent-registry", Messages: 3},
		{Name: "KV_osapi-agent-facts", Messages: 3},
		{Name: "KV_osapi-agent-state", Messages: 41},
		{Name: "KV_osapi-file-state", Messages: 6},
		{Name: "KV_osapi-agent-enrollment", Messages: 3},
		{Name: "KV_osapi-secrets", Messages: 2},
		{Name: "KV_osapi-reconcile", Messages: 57},
		{Name: "KV_osapi-cluster", Messages: 4},
		{Name: "OBJ_osapi-file-objects", Messages: 9},
	}
	sampleSave = Output{
		File:    "osapi.snapshot",
		Release: "v0.5.0",
		Stores:  sampleStores,
	}
)

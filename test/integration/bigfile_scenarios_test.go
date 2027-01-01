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

// bigfileScenarios send a file larger than the inline step through the
// Object Store (ADR 0067): the upload streams the file as the body, with
// its SHA-256 in the query, and the same file again sends none of it. The
// deploy streams the object to a staged file, and the copy step copies it
// as root, so the host has the file of the upload.
func bigfileScenarios() []scenario {
	object := "osapi-int-bigfile-{stamp}"
	path := "/opt/osapi-int-bigfile-{stamp}.bin"
	deploy := []string{
		"client", "node", "file", "update", "--target", "{target}", "--json",
		"--object-name", object, "--path", path, "--mode", "0640",
	}
	upload := []string{
		"client", "file", "upload", "--name", object,
		"--file", "{dir:bigfile}/firmware.bin", "--json",
	}
	update := []string{
		"client", "file", "update", "--name", object,
		"--file", "{dir:bigfile}/firmware.bin", "--json",
	}

	return []scenario{
		{
			name:    "a file of 64 MiB streams to the Object Store and to a host, and the same file is unchanged",
			writeOp: "FILE",
			steps: []step{
				{
					name: "make a file of 64 MiB",
					exec: []string{
						"sh", "-c", "head -c 67108864 /dev/urandom > {dir:bigfile}/firmware.bin",
					},
				},
				{
					name: "the upload streams the whole file",
					cli:  upload,
					checks: []check{
						{path: "changed", op: "==", want: "true"},
						{path: "size", op: "==", want: "67108864"},
						{path: "sha256", op: "nonempty"},
					},
					capture: map[string]string{"sum": "sha256"},
				},
				{
					name: "the same upload is unchanged",
					cli:  upload,
					checks: []check{
						{path: "changed", op: "==", want: "false"},
						{path: "sha256", op: "==", want: "{sum}"},
					},
				},
				{
					name:   "the same update is unchanged",
					cli:    update,
					checks: []check{{path: "changed", op: "==", want: "false"}},
				},
				{
					name: "the stored file has the size and the SHA-256 of the upload",
					cli:  []string{"client", "file", "get", "--name", object, "--json"},
					checks: []check{
						{path: "size", op: "==", want: "67108864"},
						{path: "sha256", op: "==", want: "{sum}"},
					},
				},
				{
					name: "make an empty file",
					exec: []string{"sh", "-c", ": > {dir:bigfile}/empty"},
				},
				{
					// The spec requires the body, which this request does not
					// have.
					name: "the update of an empty file fails", on: onDirect,
					cli: []string{
						"client", "file", "update", "--name", object,
						"--file", "{dir:bigfile}/empty", "--json",
					},
					fails:  true,
					direct: true,
					// The message depends on how the empty body came: a stream
					// with no bytes, as the CLI's, is "the file is empty", and a
					// body of length 0, as the SDK's, has no file, which is
					// required.
					checks: []check{{path: "!stderr", op: "contains", want: "invalid_request"}},
				},
				{
					name:   "the stored file is the one of before",
					cli:    []string{"client", "file", "get", "--name", object, "--json"},
					checks: []check{{path: "sha256", op: "==", want: "{sum}"}},
				},
				{
					// The answer has the result only when the agent ends within
					// the controller's job_timeout. A slow link, such as a relay
					// of the lab, streams 64 MiB in more, so the job has it.
					name:    "the deploy",
					cli:     deploy,
					capture: map[string]string{"deploy": "job_id"},
				},
				{
					name:  "the job of the deploy changed the file to the upload",
					cli:   []string{"client", "job", "get", "--id", "{deploy}", "--json"},
					wait:  2 * time.Minute,
					pause: 2 * time.Second,
					checks: []check{
						{path: "status", op: "==", want: "completed"},
						{path: "changed", op: "==", want: "true"},
						{path: "result.sha256", op: "==", want: "{sum}"},
					},
				},
				{
					name: "the host has the file of the upload",
					cli: []string{
						"client", "node", "file", "get", "--target", "{target}", "--json",
						"--path", path,
					},
					checks: []check{
						{path: "results[0].state", op: "==", want: "in-sync"},
						{path: "results[0].sha256", op: "==", want: "{sum}"},
					},
				},
				{
					name:    "the same deploy",
					cli:     deploy,
					capture: map[string]string{"again": "job_id"},
				},
				{
					name:  "the job of the same deploy is unchanged",
					cli:   []string{"client", "job", "get", "--id", "{again}", "--json"},
					wait:  2 * time.Minute,
					pause: 2 * time.Second,
					checks: []check{
						{path: "status", op: "==", want: "completed"},
						{path: "changed", op: "==", want: "false"},
					},
				},
			},
			cleanup: []step{
				{
					name: "undeploy the file",
					cli: []string{
						"client", "node", "file", "delete", "--target", "{target}", "--json",
						"--path", path,
					},
				},
				{
					name: "delete the object",
					cli:  []string{"client", "file", "delete", "--name", object, "--json"},
				},
			},
		},
	}
}

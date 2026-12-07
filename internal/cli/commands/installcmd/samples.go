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

package installcmd

import "github.com/osapi-io/osapi/internal/behaviors/install"

// The sample outputs of the examples, which the docs pages show.
var (
	sampleInstall = InstallOutput{
		Changed:   true,
		Restarted: []string{},
		Steps: []install.Step{
			{Behavior: "group", Method: "create", Item: "osapi-nats", Changed: true},
			{Behavior: "user", Method: "create", Item: "osapi-nats", Changed: true},
			{Behavior: "service", Method: "start", Item: "nats", Changed: true},
			{Behavior: "service", Method: "start", Item: "controller", Changed: true},
			{Behavior: "service", Method: "start", Item: "agent", Changed: true},
		},
		UI:   "https://hub.example.com:8080",
		Next: adminToken,
	}
	sampleUninstall = UninstallOutput{
		Changed: true,
		Steps: []install.Step{
			{Behavior: "service", Method: "delete", Item: "agent", Changed: true},
			{Behavior: "service", Method: "delete", Item: "controller", Changed: true},
			{Behavior: "service", Method: "delete", Item: "nats", Changed: true},
		},
	}
)

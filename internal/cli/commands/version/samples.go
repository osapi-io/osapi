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

package version

import "github.com/osapi-io/osapi/pkg/sdk/types"

// The sample output of the example, which the docs page of the command
// shows as the CLI prints it.
var sampleInfo = Info{
	Version:   "v1.4.0",
	Commit:    "e4a8b2dc5f0c7a1b9d3e6f2a8c4b0d7e1f5a9c3b",
	TreeState: "clean",
	BuildDate: "2026-01-14T18:22:05Z",
	BuiltBy:   "goreleaser",
	GoVersion: "go1.27.3",
	Platform:  "linux/amd64",
	Compiler:  "gc",
	ModuleSum: "h1:Qm3a8Zt0n2Jv5k7XqW1yR4sB6cD9eF0gH2iJ3kL5mN8=",
	Extensions: []types.Extension{{
		Name:          "acme.raid",
		Kind:          types.ExtensionCollector,
		Module:        "github.com/acme/gohai-raid",
		ModuleVersion: "v1.2.0",
		Sum:           "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=",
		SumStatus:     types.SumVerified,
	}},
}

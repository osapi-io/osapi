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

package extensioncmd

// sampleGenerate is the sample output of the first example, which the docs
// page of the command shows as the CLI prints it.
var sampleGenerate = GenerateOutput{
	Module: "github.com/acme/osapi-hello",
	Dir:    "/home/alice/osapi-hello",
	OSAPI:  "v1.4.0",
	Parts: []Part{
		{Kind: "behavior", Name: "acme.hello"},
		{Kind: "endpoint group", Name: "acme.greet"},
		{Kind: "reconciler", Name: "acme.tick"},
	},
	Generated: []string{
		"github.com/acme/osapi-hello/greet/gen",
		"github.com/acme/osapi-hello/hello/gen",
	},
	Next: []Step{
		{Step: "go test ./..."},
		{Step: "git add each gen directory, and commit"},
		{Step: "osapi xbuild --with github.com/acme/osapi-hello=/home/alice/osapi-hello"},
	},
}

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

package xbuildcmd

// Input is the build: the package of each extension, and where to write the
// binary.
type Input struct {
	With   []string `json:"with"   validate:"required,dive,xbuild_with" doc:"A package whose init registers an extension: <package>, <package>@<version> or <package>=<dir> (repeatable)"`
	Output string   `json:"output" validate:"required"                  doc:"The path of the binary to write, which xbuild replaces when it is there"                                                                   short:"o" default:"osapi"`
	Dir    string   `json:"dir"    validate:"omitempty"                 doc:"Write the source of the binary in this directory, and keep it (default: a temporary directory)"`
	Sign   bool     `json:"sign"   validate:"omitempty"                 doc:"Ask the controller of the config of the CLI to sign the build, with build:sign, and write the signature beside the binary as <output>.sig"`
}

// Output is the binary that xbuild wrote, and the steps after it.
type Output struct {
	_        struct{} `title:"Build"`
	Path     string   `              json:"path"`
	SHA256   string   `              json:"sha256"   label:"SHA-256"`
	Platform string   `              json:"platform"`
	With     []string `              json:"with"`
	// UI is whether the binary has the UI, and UIFrom where it is from: the
	// release, or the ui/dist of a checkout.
	UI     bool   `json:"ui"      label:"UI"`
	UIFrom string `json:"ui_from" label:"UI from" none:"no UI"`
	// Key is the number of the build key that signed the build, and
	// Signature the file of the signature, with --sign.
	Key       int    `json:"key,omitempty"       label:"Build key" none:"not signed"`
	Signature string `json:"signature,omitempty"                   none:"not signed"`
	Next      []Step `json:"next"`
}

// Step is a step after the build.
type Step struct {
	Step string `json:"step"`
}

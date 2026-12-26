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

// Input is the input of version, which has none.
type Input struct{}

// Info is the build of the binary.
type Info struct {
	_         struct{} `title:"Version"`
	Version   string   `                json:"version"`
	Commit    string   `                json:"commit"`
	TreeState string   `                json:"tree_state"      label:"Tree"`
	BuildDate string   `                json:"build_date"      label:"Built"`
	BuiltBy   string   `                json:"built_by"`
	GoVersion string   `                json:"go_version"      label:"Go"`
	Platform  string   `                json:"platform"`
	Compiler  string   `                json:"compiler"                      render:"-"`
	ModuleSum string   `                json:"module_checksum"               render:"-"`
	// Extensions are the extensions that the binary has: none until osapi
	// has extensions (osapi-io/osapi#2343).
	Extensions []Extension `json:"extensions"`
}

// Extension is an extension that the binary has, with the shape of an item
// of extension list.
type Extension struct {
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Module        string `json:"module"`
	ModuleVersion string `json:"module_version"`
}

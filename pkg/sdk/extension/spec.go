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

// Package extension is the kit that osapi is written on, and that an
// extension of osapi is written on: Go code from outside osapi that a custom
// osapi binary compiles in. Its packages are the DSLs of the parts that an
// extension adds, and the test kit:
//
//   - behavior: a behavior, one area of a host that osapi manages
//   - endpoint: an endpoint group, routes of the controller
//   - reconciler: a reconciler, a loop that fixes a state
//   - extensiontest: Check and Problems, which run the examples of a
//     behavior on a fake host
//
// Each name of the kit is its own type: no name of the internal packages of
// osapi is in its API. Packages lists each package with its names, so a
// program or an agent reads what the kit has from the kit itself, as
// osapi sdk get --name behavior prints it.
package extension

// GeneratedOnly is what the package doc of each package under runtime/ says:
// the package is for generated code only. Runtime lists these packages, and
// Packages does not.
const GeneratedOnly = "for generated code only"

// PackageSpec is one package of the kit: its import path, what it is and
// each of its exported names.
type PackageSpec struct {
	// Name is the name of the package, such as behavior.
	Name string `json:"name"`
	// Path is its import path.
	Path string `json:"path"`
	// Synopsis is the first sentence of Doc.
	Synopsis string `json:"synopsis"`
	// Doc is what it is, from its package comment.
	Doc string `json:"doc"`
	// Names are its exported names, in the order of go doc. A package of
	// Runtime has none: an author does not call it.
	Names []NameSpec `json:"names"`
}

// NameSpec is one exported name of a package of the kit.
type NameSpec struct {
	// Name is the name, such as Define, or Method.Describe for a method.
	Name string `json:"name"`
	// Kind is const, var, type, func or method.
	Kind string `json:"kind"`
	// Decl is its declaration, as go doc shows it.
	Decl string `json:"decl"`
	// Doc is what it is, from its doc comment.
	Doc string `json:"doc"`
	// Internal is each type of an internal package of osapi that the name
	// declares, aliases or uses, such as
	// github.com/osapi-io/osapi/internal/job.Client. A name of the kit has
	// none: osapi sdk validate fails on one.
	Internal []string `json:"internal,omitempty"`
}

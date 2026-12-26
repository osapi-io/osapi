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

// Package endpoint is the DSL of an osapi endpoint group: the routes of the
// controller that are not the methods of a behavior, such as the Cluster
// spec. A group is a Go value, and osapi builds each other part from it: the
// routes, the permission of each one, the API spec, the CLI commands and
// their docs pages.
//
// The built-in groups of osapi and the groups of an extension are written
// with this package in the same way:
//
//	var Group = endpoint.Register(endpoint.Define(
//		"acme.notes", "The notes of the fleet",
//		endpoint.Area(types.AreaFleet),
//		endpoint.Tag("acme_notes", "Notes", "Read the notes of the fleet."),
//		endpoint.Uses[Deps](),
//		endpoint.Get[GetInput, Notes]("get").
//			Handle(Get).
//			ID("GetAcmeNotes").
//			Describe("Get the notes").
//			Returns("The notes."),
//	))
//
// A method is a function of its deps, its input and its output: Handle
// names it. The controller gives the deps of the group, the struct that
// Uses names, when it starts.
package endpoint

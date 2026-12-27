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

// Package endpoint is the endpoint DSL of osapi, as the generated code calls
// it: the endpoint group of a behavior in gen/group.go, and the group of an
// endpoint group, which its routes and commands find by its name. It
// re-exports internal/controller/endpoint, which an extension cannot import.
//
// It is for generated code only. An author writes a group with the endpoint
// package of the kit. It has no promise of compatibility, because an
// extension generates its code again with the osapi that it pins, and the
// SDK catalog does not list it.
package endpoint

import "github.com/osapi-io/osapi/internal/controller/endpoint"

// The functions of an endpoint group. A function that is not generic is a
// variable that holds the function of osapi.
var (
	Define       = endpoint.Define
	Lookup       = endpoint.Lookup
	Area         = endpoint.Area
	Prefix       = endpoint.Prefix
	Tag          = endpoint.Tag
	CommandNotes = endpoint.CommandNotes
	NotFound     = endpoint.NotFound
	Conflict     = endpoint.Conflict
	Invalid      = endpoint.Invalid
)

// Uses names D, the struct of what the handlers of the group use.
func Uses[D any]() endpoint.Option {
	return endpoint.Uses[D]()
}

// Doc describes T, a named type of the group, in its schema.
func Doc[T any](
	doc string,
) endpoint.Option {
	return endpoint.Doc[T](doc)
}

// Get is a GET endpoint that takes In and answers with Out.
func Get[In, Out any](
	name string,
) *endpoint.Method {
	return endpoint.Get[In, Out](name)
}

// Put is a PUT endpoint that takes In and answers with Out.
func Put[In, Out any](
	name string,
) *endpoint.Method {
	return endpoint.Put[In, Out](name)
}

// Post is a POST endpoint that takes In and answers with Out.
func Post[In, Out any](
	name string,
) *endpoint.Method {
	return endpoint.Post[In, Out](name)
}

// Delete is a DELETE endpoint that takes In and answers with Out.
func Delete[In, Out any](
	name string,
) *endpoint.Method {
	return endpoint.Delete[In, Out](name)
}

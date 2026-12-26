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

package endpoint

import (
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

// Method is a method of a group: one route. Get, Post, Put and Delete make
// one, and its methods give it its handler, its docs, its CLI command and its
// errors.
type Method struct {
	m *endpoint.Method
}

func (m *Method) option() endpoint.Option {
	return m.m
}

// Get declares a method that reads, with the input In and the output Out.
func Get[In, Out any](
	name string,
) *Method {
	return &Method{m: endpoint.Get[In, Out](name)}
}

// Post declares a method that makes a thing.
func Post[In, Out any](
	name string,
) *Method {
	return &Method{m: endpoint.Post[In, Out](name)}
}

// Put declares a method that changes a thing.
func Put[In, Out any](
	name string,
) *Method {
	return &Method{m: endpoint.Put[In, Out](name)}
}

// Delete declares a method that removes a thing.
func Delete[In, Out any](
	name string,
) *Method {
	return &Method{m: endpoint.Delete[In, Out](name)}
}

// Handle is the function that runs the method:
//
//	func(ctx context.Context, d D, in In) (Out, error)
//
// with D the type that the group Uses. osapi dsl endpoint validate checks the
// signature.
func (m *Method) Handle(
	fn any,
) *Method {
	m.m.Handle(fn)

	return m
}

// ID is the operationId of the method in the spec. The SDK and the UI take
// their names from it.
func (m *Method) ID(
	id string,
) *Method {
	m.m.ID(id)

	return m
}

// Describe is what the method does, in one line, such as "Get the Cluster
// spec".
func (m *Method) Describe(
	summary string,
) *Method {
	m.m.Describe(summary)

	return m
}

// Explain is the longer text of the method in the spec.
func (m *Method) Explain(
	text string,
) *Method {
	m.m.Explain(text)

	return m
}

// Returns says what the answer of a success is, such as "The Cluster spec."
func (m *Method) Returns(
	doc string,
) *Method {
	m.m.Returns(doc)

	return m
}

// Status is the status code of a success, such as 201 or 204.
func (m *Method) Status(
	code int,
) *Method {
	m.m.Status(code)

	return m
}

// AdminOnly gives the permission of the method only to the admin role.
func (m *Method) AdminOnly() *Method {
	m.m.AdminOnly()

	return m
}

// Command is the help of the CLI command of the method: its one line, and
// the rest. The spec is for a caller of the API, and the command is for a
// person at a shell.
func (m *Method) Command(
	short string,
	long string,
) *Method {
	m.m.Command(short, long)

	return m
}

// Example is an example of the CLI command: its flags, such as --json, and
// what it shows.
func (m *Method) Example(
	flags string,
	doc ...string,
) *Method {
	m.m.Example(flags, doc...)

	return m
}

// Prints gives the last Example its output: a value of the output type of
// the method. The docs page of the command shows it.
func (m *Method) Prints(
	out any,
) *Method {
	m.m.Prints(out)

	return m
}

// Check gives the last Example a read that shows its result: the words of
// the command after osapi, its flags, and pairs of a path in its --json
// output and the value that it wants. The integration test runs it.
func (m *Method) Check(
	words string,
	flags string,
	pathsAndWants ...any,
) *Method {
	m.m.Check(words, flags, pathsAndWants...)

	return m
}

// Fails is an input that the API refuses with 400: the input of the method
// with one rule of a field broken. A test sends each one.
func (m *Method) Fails(
	doc string,
	input any,
) *Method {
	m.m.Fails(doc, input)

	return m
}

// Errors are the errors that the method returns, each with its status. An
// error that is not in the list is a 500.
func (m *Method) Errors(
	errs ...Error,
) *Method {
	in := make([]endpoint.Error, 0, len(errs))
	for _, e := range errs {
		in = append(in, e.e)
	}
	m.m.Errors(in...)

	return m
}

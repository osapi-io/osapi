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
	"github.com/osapi-io/osapi/pkg/sdk/types"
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

// Sub puts a fixed segment after the name of the group, such as pending in
// /api/agent/pending.
func (m *Method) Sub(
	segment string,
) *Method {
	m.m.Sub(segment)

	return m
}

// Action puts a segment after the key, such as drain in
// /api/agent/{hostname}/drain.
func (m *Method) Action(
	segment string,
) *Method {
	m.m.Action(segment)

	return m
}

// Key names the path fields of the key, in the order of the path, such as
// Key("vault", "key") for /api/secret/{vault}/{key}. Without it, the key is
// the one input field tagged in:"path".
func (m *Method) Key(
	fields ...string,
) *Method {
	m.m.Key(fields...)

	return m
}

// Location names the fields of the output that hold the ID of the thing
// that a 201 made. The Location header of the answer is the path of the
// group and the value of each field, joined by /.
func (m *Method) Location(
	fields ...string,
) *Method {
	m.m.Location(fields...)

	return m
}

// Permission names the permission that the method needs, in place of the
// read or the write permission of the group.
func (m *Method) Permission(
	permission types.Permission,
) *Method {
	m.m.Permission(permission)

	return m
}

// Public makes the method need no auth, such as a health probe.
func (m *Method) Public() *Method {
	m.m.Public()

	return m
}

// Answers adds a status that the method answers with its output, not with
// an error, such as the 503 of a probe whose body says what failed. The
// handler returns its output with Answer(code).
func (m *Method) Answers(
	code int,
	doc string,
) *Method {
	m.m.Answers(code, doc)

	return m
}

// Pages makes the method answer one page at a time, by a cursor: after is
// the query field of the input that names where a page starts, and next is
// the field of the output that names where the next page starts, empty on
// the last page.
func (m *Method) Pages(
	after string,
	next string,
) *Method {
	m.m.Pages(after, next)

	return m
}

// CommandSub puts the CLI command under a word that is not in the path,
// such as vault in osapi client secret vault list.
func (m *Method) CommandSub(
	word string,
) *Method {
	m.m.CommandSub(word)

	return m
}

// Use names the CLI command apart from the method, whose name is unique in
// the group: such as list under pending, when the group has a list already.
func (m *Method) Use(
	name string,
) *Method {
	m.m.Use(name)

	return m
}

// NoCommand gives the method no CLI command: a program calls it, not a
// person. Its route, its spec and its SDK method stay.
func (m *Method) NoCommand() *Method {
	m.m.NoCommand()

	return m
}

// Notes adds a Notes section to the page of the CLI command: what a person
// needs to know that the help does not say.
func (m *Method) Notes(
	text string,
) *Method {
	m.m.Notes(text)

	return m
}

// Says is what the CLI prints for a method that answers with no body, when
// it is a state and not the past tense of the method, such as draining.
func (m *Method) Says(
	text string,
) *Method {
	m.m.Says(text)

	return m
}

// CheckFails gives the last Example a read that fails with errorText, such
// as not found: the example removed the thing that the read names.
func (m *Method) CheckFails(
	words string,
	flags string,
	errorText string,
) *Method {
	m.m.CheckFails(words, flags, errorText)

	return m
}

// NoCheck says why no read shows the result of the examples of the method,
// for a write whose result no command reads back.
func (m *Method) NoCheck(
	why string,
) *Method {
	m.m.NoCheck(why)

	return m
}

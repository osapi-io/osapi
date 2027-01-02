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
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Group is a defined endpoint group. Define makes one, and Register adds it
// to osapi.
type Group struct {
	g *endpoint.Group
}

// Name is the name of the group: the word of its CLI command and the prefix
// of its permissions.
func (g *Group) Name() string {
	return g.g.Name
}

// Define makes a group with its name, a sentence that says what it is, and
// its options: its area, its tag, its deps and its methods.
func Define(
	name string,
	doc string,
	opts ...Option,
) *Group {
	in := make([]endpoint.Option, 0, len(opts))
	for _, o := range opts {
		in = append(in, o.option())
	}

	return &Group{g: endpoint.Define(name, doc, in...)}
}

// Register adds g to osapi and returns it, so that a package defines and
// registers its group in one statement, in init:
//
//	var Group = endpoint.Register(endpoint.Define(...))
//
// A second group with the same name stops the start of osapi with an error
// that names the two packages.
func Register(
	g *Group,
) *Group {
	endpoint.RegisterBy(g.g, wiring.Caller())

	return g
}

// Option is a part of the definition of a group: its area, its title, its
// tag, its deps or a method.
type Option interface {
	option() endpoint.Option
}

// option is an Option of the internal DSL.
type option struct {
	o endpoint.Option
}

func (o option) option() endpoint.Option {
	return o.o
}

// Area puts the group in an area of osapi, which groups its operations in
// the UI, the SDK and the docs.
func Area(
	area types.Area,
) Option {
	return option{endpoint.Area(area)}
}

// Resource is the resource of the permissions of the group, in place of
// its name: <resource>:read and <resource>:write. endpoint validate refuses
// a resource that a behavior or another group has.
func Resource(
	name string,
) Option {
	return option{endpoint.Resource(name)}
}

// Title is the title of the spec of the group, such as "Cluster API".
func Title(
	title string,
) Option {
	return option{endpoint.Title(title)}
}

// Tag is the tag of each operation of the group in the spec: its name, its
// name in the docs, and what it is.
func Tag(
	name string,
	display string,
	doc string,
) Option {
	return option{endpoint.Tag(name, display, doc)}
}

// CommandLong is the rest of the help of the command of the group, after
// its one line, such as what most of its commands read.
func CommandLong(
	text string,
) Option {
	return option{endpoint.CommandLong(text)}
}

// SubDoc is the one line of help of the command that the Sub segment
// makes, such as stale in osapi client file stale.
func SubDoc(
	segment string,
	short string,
) Option {
	return option{endpoint.SubDoc(segment, short)}
}

// Doc describes T, a named type of the group, in its schema.
func Doc[T any](
	doc string,
) Option {
	return option{endpoint.Doc[T](doc)}
}

// Example gives the field of T with the JSON name field its example, such
// as a JSON document, which a struct tag cannot hold.
func Example[T any](
	field string,
	example string,
) Option {
	return option{endpoint.Example[T](field, example)}
}

// Uses names D, the struct of what the handlers of the group use, such as
// a store. The controller gives one D when it starts, and a test gives one
// with fakes. Each handler takes it as its second argument.
func Uses[D any]() Option {
	return option{endpoint.Uses[D]()}
}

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

package behavior

import (
	"context"

	"github.com/osapi-io/osapi/internal/behavior"
)

// Method is a method of a behavior: a read or a write of the host. Read and
// Write make one, and its methods give it its docs, its examples and what it
// runs as root.
type Method struct {
	m *behavior.Method
}

func (m *Method) option() behavior.Option {
	return m.m
}

// Read declares a method that reads the host, such as get or list. fn is the
// method: it takes the provider P, the input In of the call, and returns its
// output Out.
func Read[P, In, Out any](
	name string,
	fn func(ctx context.Context, p P, in In) (Out, error),
) *Method {
	return &Method{m: behavior.Read(name, fn)}
}

// Write declares a method that changes the host, such as update or delete.
// Its output reports whether anything changed, in a bool field Changed with
// the JSON name changed, and a second call with the same input changes
// nothing.
func Write[P, In, Out any](
	name string,
	fn func(ctx context.Context, p P, in In) (Out, error),
) *Method {
	return &Method{m: behavior.Write(name, fn)}
}

// Describe is what the method does, in one line, such as "Get the timezone of
// the host". The CLI, the spec and the docs show it.
func (m *Method) Describe(
	doc string,
) *Method {
	m.m.Describe(doc)

	return m
}

// Explain is the longer text of the method: how it does what Describe says,
// and what it does not do.
func (m *Method) Explain(
	long string,
) *Method {
	m.m.Explain(long)

	return m
}

// AdminOnly gives the method only to the admin role, such as a write that
// changes the identity of a host.
func (m *Method) AdminOnly() *Method {
	m.m.AdminOnly()

	return m
}

// Runs declares the programs that the method runs as the agent. The agent
// warns at its start when one is not installed, and the policy of the agent
// lets it run them.
func (m *Method) Runs(
	programs ...string,
) *Method {
	m.m.Runs(programs...)

	return m
}

// Root declares a program that the method runs as root, and the exact shape
// of its arguments: each one a string, a Segment or an Arg. The root broker
// of the agent runs the program only with arguments of that shape:
//
//	Root("timedatectl", "set-timezone", behavior.Arg(
//		behavior.Class("[A-Za-z0-9_+]", 1), behavior.Class("[A-Za-z0-9_+/-]", 0, 31)))
func (m *Method) Root(
	program string,
	args ...any,
) *Method {
	in := make([]any, 0, len(args))
	for _, a := range args {
		switch v := a.(type) {
		case Segment:
			in = append(in, v.s)
		case RootArg:
			in = append(in, v.a)
		default:
			in = append(in, a)
		}
	}
	m.m.Root(program, in...)

	return m
}

// Example is an input of the method and the output that it gives, on a host
// that opts set up. The tests run each example on a fake host, and the docs
// show it. opts also say what the example changes on the host.
func (m *Method) Example(
	doc string,
	input any,
	output any,
	opts ...ExampleOption,
) *Method {
	m.m.Example(doc, input, output, hostOptions(opts)...)

	return m
}

// Fails is an input that the method refuses, with a part of the text of its
// error. The tests check that the method refuses it, and changes nothing.
func (m *Method) Fails(
	doc string,
	input any,
	errorText string,
	opts ...ExampleOption,
) *Method {
	m.m.Fails(doc, input, errorText, hostOptions(opts)...)

	return m
}

// Segment is a part of an argument of a program that runs as root.
type Segment struct {
	s behavior.Segment
}

// RootArg is one argument of a program that runs as root, made of segments.
type RootArg struct {
	a behavior.RootArg
}

// Lit is a literal segment. A string argument of Root is one Lit.
func Lit(
	s string,
) Segment {
	return Segment{s: behavior.Lit(s)}
}

// OneOf is a segment that is one of values.
func OneOf(
	values ...string,
) Segment {
	return Segment{s: behavior.OneOf(values...)}
}

// Class is n characters of a bracket class, such as "[0-9a-f]", or from n
// to m of them.
func Class(
	set string,
	n int,
	m ...int,
) Segment {
	return Segment{s: behavior.Class(set, n, m...)}
}

// Arg is one argument made of segments in sequence, such as a unit name with
// a fixed prefix and suffix.
func Arg(
	segments ...Segment,
) RootArg {
	in := make([]behavior.Segment, 0, len(segments))
	for _, s := range segments {
		in = append(in, s.s)
	}

	return RootArg{a: behavior.Arg(in...)}
}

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
	"github.com/osapi-io/osapi/pkg/sdk/types"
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

// Action declares a write named for what it does to the host, such as
// restart or reboot, which no create, update or delete says. Its
// permission is <name>:execute, and its route is POST on the path of the
// method with its name after it.
func Action[P, In, Out any](
	name string,
	fn func(ctx context.Context, p P, in In) (Out, error),
) *Method {
	return &Method{m: behavior.Action(name, fn)}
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
// of its arguments: each one a string, a Segment or an Arg. The call writes
// no file itself; RootCall takes a call that writes. The root broker of the
// agent runs the program only with arguments of that shape:
//
//	Root("timedatectl", "set-timezone", behavior.Arg(
//		behavior.Class("[A-Za-z0-9_+]", 1), behavior.Class("[A-Za-z0-9_+/-]", 0, 31)))
func (m *Method) Root(
	program string,
	args ...any,
) *Method {
	m.m.Root(program, rootArgs(args)...)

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

// Key names the input field, by its JSON name, that the path addresses,
// such as name in /user/{name}.
func (m *Method) Key(
	field string,
) *Method {
	m.m.Key(field)

	return m
}

// Match names the string field of an item, by its JSON name, that the match
// of a list reads, such as key for sysctl. A list whose items have a name
// reads it with no Match.
func (m *Method) Match(
	field string,
) *Method {
	m.m.Match(field)

	return m
}

// On limits the method to platforms. On each other platform the method
// reports skipped.
func (m *Method) On(
	platforms ...PlatformName,
) *Method {
	m.m.On(platformNames(platforms)...)

	return m
}

// Always marks a method that changes the host each time that it runs, such
// as restart. It reports changed: true on each run.
func (m *Method) Always() *Method {
	m.m.Always()

	return m
}

// Disrupts marks a method that takes the host down, such as a reboot, and
// says why. The integration test never runs it on a live host.
func (m *Method) Disrupts(
	why string,
) *Method {
	m.m.Disrupts(why)

	return m
}

// NotAFact marks a read that runs a command outside gohai, and says why:
// what it reads is not a fact of the host, such as the updates that the
// package index has.
func (m *Method) NotAFact(
	why string,
) *Method {
	m.m.NotAFact(why)

	return m
}

// ReadsNothing says why no read of the behavior shows what the write
// changes, for a write whose result is its own output, such as the output
// of a command that it runs.
func (m *Method) ReadsNothing(
	why string,
) *Method {
	m.m.ReadsNothing(why)

	return m
}

// PermitAs makes the permission of an action <name>:<verb>, not
// <name>:execute, such as docker:exec. The verb is one that only the admin
// role gets: types.VerbShell or types.VerbExec.
func (m *Method) PermitAs(
	verb types.Verb,
) *Method {
	m.m.PermitAs(verb)

	return m
}

// Shell makes the permission of an action <name>:shell: the action runs a
// shell command line. It is PermitAs(types.VerbShell).
func (m *Method) Shell() *Method {
	m.m.Shell()

	return m
}

// Before gives the method a step on the controller: fn runs in the route
// before osapi sends the job, as func(ctx context.Context, in In) (In,
// error). It changes the input that the caller sent into the input that the
// agent gets, such as a password into its hash.
func (m *Method) Before(
	fn any,
) *Method {
	m.m.Before(fn)

	return m
}

// RootCall gives c, a call that Root makes, to this method only.
func (m *Method) RootCall(
	c *RootCall,
) *Method {
	m.m.RootCall(c.c)

	return m
}

// platformNames are the internal names of platforms.
func platformNames(
	platforms []PlatformName,
) []behavior.PlatformName {
	out := make([]behavior.PlatformName, 0, len(platforms))
	for _, p := range platforms {
		out = append(out, behavior.PlatformName(p))
	}

	return out
}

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

// Lookup is the behavior that a package of the binary registers with
// name. An extension names a built-in behavior that it requires, or a
// behavior of a different extension, in this way:
//
//	behavior.Requires(behavior.Lookup("managedfile"))
//
// The package of name can register it after the package that looks it up,
// so the start of osapi resolves the name, after each package registered
// its behaviors. A name that no package registers stops the start, with an
// error that names the two behaviors.
func Lookup(
	name string,
) *Behavior {
	return &Behavior{def: behavior.Ref(name)}
}

// Requires declares the behaviors that this one is built on. The agent
// builds the provider of each one first, and the builder of this behavior
// reads it with Require. The provider then runs a method of a required
// behavior with Call, on the same host, in the same job.
func Requires(
	behaviors ...*Behavior,
) Option {
	return option{behavior.Requires(defs(behaviors)...)}
}

// Of puts the items of the behavior under an item of parent: Of on sshkey
// with user as parent gives /api/node/{hostname}/user/{name}/sshkey. Each
// input has the key of parent, and the permissions are those of parent.
func Of(
	parent *Behavior,
) Option {
	return option{behavior.Of(definition(parent))}
}

// Under puts the behavior under the collection of parent, with no key of
// parent, such as the sources of the log at /api/node/{hostname}/log/source.
// The permissions are those of parent.
func Under(
	parent *Behavior,
) Option {
	return option{behavior.Under(definition(parent))}
}

// UsesSteps declares the write steps of b, a required behavior, that the
// provider runs. To enable this behavior grants its own steps, the read
// steps of each behavior that it requires, and only these write steps.
func UsesSteps(
	b *Behavior,
	steps ...string,
) Option {
	return option{behavior.UsesSteps(definition(b), steps...)}
}

// UsesCalls declares the calls as root of b, a required behavior, that the
// provider runs, by the names that Named gives them. To enable this
// behavior grants its own calls and only these calls of b.
func UsesCalls(
	b *Behavior,
	calls ...string,
) Option {
	return option{behavior.UsesCalls(definition(b), calls...)}
}

// Call runs fn, a method of b, with p, the provider of b, in the span and
// the metrics of that method, as the agent runs a method. Call checks in
// against the validate tags of the method first: an input that breaks one
// is an error, and fn does not run. A direct call of fn has no span, and
// extensiontest.Check fails it.
//
//	out, err := behavior.Call(ctx, managedfile, managedfile.Update, d.files, in)
func Call[P, In, Out any](
	ctx context.Context,
	b *Behavior,
	fn func(ctx context.Context, p P, in In) (Out, error),
	p P,
	in In,
) (Out, error) {
	return behavior.Call(ctx, definition(b).Resolved(), fn, p, in)
}

// Require is the provider of b, a behavior that Requires declares, built
// for the same host. It is the zero P when the host has no provider of b,
// such as on a platform that b does not serve.
func Require[P any](
	h Host,
	b *Behavior,
) P {
	p, _ := h.Required[b.Name()].(P)

	return p
}

// unregistered is the name of the definition of a nil Behavior.
const unregistered = "<nil>"

// definition is the internal definition of b. A nil b, such as the Lookup of
// a name that osapi does not have, is a definition that is not registered.
// Thus osapi dsl behavior validate reports it, and nothing panics.
func definition(
	b *Behavior,
) *behavior.Behavior {
	if b == nil {
		return &behavior.Behavior{Name: unregistered}
	}

	return b.def
}

// defs are the internal definitions of behaviors.
func defs(
	behaviors []*Behavior,
) []*behavior.Behavior {
	out := make([]*behavior.Behavior, 0, len(behaviors))
	for _, b := range behaviors {
		out = append(out, definition(b))
	}

	return out
}

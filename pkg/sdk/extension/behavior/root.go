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
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
)

// RootCall is a program that a provider runs as root, with the exact shape
// of its arguments. Root makes one. As an Option of Define, each method of
// the behavior can run it. Method.RootCall gives it to one method.
type RootCall struct {
	c *behavior.RootCall
}

func (c *RootCall) option() behavior.Option {
	return c.c
}

// Root declares a program that the providers of the behavior run as root,
// and the exact shape of its arguments: each one a string, a Segment or an
// Arg. The root broker of the agent runs the program only with arguments
// of that shape:
//
//	behavior.Root("systemctl", "start", behavior.Arg(behavior.Lit("osapi-"),
//		behavior.Class("[a-z]", 1, 8), behavior.Lit(".service")))
func Root(
	program string,
	args ...any,
) *RootCall {
	return &RootCall{c: behavior.Root(program, rootArgs(args)...)}
}

// RootOnPlatform is Root for the provider of platform only, such as
// update-ca-certificates on debian.
func RootOnPlatform(
	platform PlatformName,
	program string,
	args ...any,
) *RootCall {
	return &RootCall{c: behavior.RootOnPlatform(
		behavior.PlatformName(platform), program, rootArgs(args)...)}
}

// Named gives the call a name, which UsesCalls of another behavior names.
func (c *RootCall) Named(
	name string,
) *RootCall {
	c.c.Named(name)

	return c
}

// As runs the program as user, not as root, with no capability, such as
// chronyc as the user of chrony.
func (c *RootCall) As(
	user string,
) *RootCall {
	c.c.As(user)

	return c
}

// Reads declares the paths that the program reads as input. The agent
// cannot write them, because a path that it writes lets it choose what
// root does.
func (c *RootCall) Reads(
	paths ...string,
) *RootCall {
	c.c.Reads(paths...)

	return c
}

// Writes declares the files that the program writes itself, such as
// /etc/passwd for useradd. The unit of the call keeps each other path
// read-only, also for root.
func (c *RootCall) Writes(
	paths ...string,
) *RootCall {
	c.c.Writes(paths...)

	return c
}

// WritesNothing declares that the program writes no file itself, such as
// systemctl, which asks systemd to write. Each call declares Writes,
// WritesNothing or Relaxes(ProtectSystem): the domain of the call on the
// host lets it write only what it declares.
func (c *RootCall) WritesNothing() *RootCall {
	c.c.WritesNothing()

	return c
}

// Needs declares the capabilities that the call needs as root, such as
// CAP_KILL.
func (c *RootCall) Needs(
	caps ...string,
) *RootCall {
	c.c.Needs(caps...)

	return c
}

// MaxRuntime is the longest time that the call runs. The broker stops it
// after that.
func (c *RootCall) MaxRuntime(
	d time.Duration,
) *RootCall {
	c.c.MaxRuntime(d)

	return c
}

// Stdin marks a call that reads data on its standard input, such as a file
// that a program loads. The broker gives standard input to no other call.
func (c *RootCall) Stdin() *RootCall {
	c.c.Stdin()

	return c
}

// Relaxes declares the settings of the sandbox that the unit of the call
// turns off, in addition to those of its behavior.
func (c *RootCall) Relaxes(
	settings ...Relax,
) *RootCall {
	c.c.Relaxes(relaxes(settings)...)

	return c
}

// RootEquivalent marks a call that no shape of its arguments makes safe,
// such as docker. The docs page of the behavior says so.
func (c *RootCall) RootEquivalent() *RootCall {
	c.c.RootEquivalent()

	return c
}

// rootArgs are the internal arguments of args: a Segment or an Arg of the
// kit becomes the internal one, and a string stays a string.
func rootArgs(
	args []any,
) []any {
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

	return in
}

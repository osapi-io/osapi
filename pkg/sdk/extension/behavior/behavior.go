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
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Behavior is a defined behavior. Define makes one, and Register adds it to
// osapi.
type Behavior struct {
	def *behavior.Behavior
}

// Name is the name of the behavior: the path of its route, its CLI command
// and the prefix of its permission.
func (b *Behavior) Name() string {
	return definition(b).Name
}

// Permission is the permission of the behavior for verb, such as
// install:write. A reconciler that fixes the behavior Allows it.
func (b *Behavior) Permission(
	verb types.Verb,
) types.Permission {
	return definition(b).Permission(verb)
}

// Define makes a behavior with its name, a sentence that says what it is,
// and its options: where it runs, its area, its platforms and its methods.
func Define(
	name string,
	doc string,
	opts ...Option,
) *Behavior {
	in := make([]behavior.Option, 0, len(opts))
	for _, o := range opts {
		in = append(in, o.option())
	}

	return &Behavior{def: behavior.Define(name, doc, in...)}
}

// Register adds b to osapi and returns it, so that a package defines and
// registers its behavior in one statement, in init:
//
//	var Behavior = behavior.Register(behavior.Define(...))
//
// A second behavior with the same name stops the start of osapi with an
// error that names the two packages.
func Register(
	b *Behavior,
) *Behavior {
	behavior.RegisterBy(b.def, wiring.Caller())

	return b
}

// Option is a part of the definition of a behavior: a placement, an area,
// the settings, a platform or a method.
type Option interface {
	option() behavior.Option
}

// option is an Option of the internal DSL.
type option struct {
	o behavior.Option
}

func (o option) option() behavior.Option {
	return o.o
}

// The placements and the surfaces of a behavior.
var (
	// Node runs the behavior on the agent of each host that a call targets.
	Node Option = option{behavior.Node}
	// API serves the methods of the behavior on the API of the controller.
	API Option = option{behavior.API}
	// CLI gives the behavior a command under osapi client node.
	CLI Option = option{behavior.CLI}
)

// Area puts the behavior in an area of osapi, which groups it in the UI and
// in the docs.
func Area(
	area types.Area,
) Option {
	return option{behavior.Area(area)}
}

// Config declares the settings of the behavior: defaults is a struct with
// the default of each setting. The config of osapi sets them under
// behaviors.<name>, and Settings reads them in a provider.
func Config(
	defaults any,
) Option {
	return option{behavior.Config(defaults)}
}

// Writes declares the paths that the providers of the behavior write. The
// policy of the agent lets the agent write them, and nothing more.
func Writes(
	paths ...string,
) Option {
	return option{behavior.Writes(paths...)}
}

// PlatformName is a platform that a provider runs on, as gohai names the
// family of a host.
type PlatformName string

// The platforms that a behavior can name.
const (
	// PlatformLinux is each Linux host whose family the behavior does not
	// name. A behavior that works the same on each distribution, such as one
	// that reads /proc, names only it.
	PlatformLinux PlatformName = "linux"
	// PlatformDebian is the Debian family: Debian, Ubuntu and the others.
	PlatformDebian PlatformName = "debian"
	// PlatformSUSE is the SUSE family: openSUSE, SLES and the others.
	PlatformSUSE PlatformName = "suse"
)

// Platform declares the provider of the behavior on a platform: build makes
// it from the host, one time, when the agent starts. P is the type that the
// methods of the behavior take, usually an interface.
func Platform[P any](
	name PlatformName,
	build func(h Host) (P, error),
) Option {
	return option{behavior.Platform(
		behavior.PlatformName(name),
		func(h any) (P, error) {
			kh, err := hostFrom(h)
			if err != nil {
				var zero P

				return zero, err
			}

			return build(kh)
		},
	)}
}

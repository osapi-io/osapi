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
	"fmt"
	"strings"
	"time"
)

// RootCall is one program that a behavior runs as root, and the exact shape
// of its arguments. The root broker runs a request only when it matches,
// privileges get prints it, and the fake host of the tests checks each
// command line against it. Declare it with Root, RootOnPlatform or
// Method.Root.
type RootCall struct {
	// Platform is the platform whose provider runs the call. Empty is each
	// platform of the behavior.
	Platform PlatformName
	// Program is the name of the program. PathOf gives its absolute path on
	// a platform.
	Program string
	// Args are the arguments, in order. Nil is a call that declares no
	// shape, which behavior validate refuses.
	Args []RootArg
	// ReadPaths are the paths that the root program reads as input, such as
	// the hooks of update-ca-certificates. The agent must not write them.
	ReadPaths []string
	// WritePaths are the files that the root program writes itself, not
	// through a daemon, set with Writes. The transient unit of the call
	// opens their directories in its read-only view of the host.
	WritePaths []string
	// NoWrites marks a call that writes no file itself, set with
	// WritesNothing, such as systemctl, which asks systemd to write.
	NoWrites bool
	// Caps are the capabilities that the root program needs, set with
	// Needs. They are the bounding set of the transient unit of the call.
	Caps []string
	// ReadsStdin marks a call that reads data on its standard input, set
	// with Stdin. The broker refuses standard input to each other call.
	ReadsStdin bool
	// RootEq marks a call that no shape makes safe, such as docker.
	RootEq bool
	// Name names the call, set with Named, so that a behavior that requires
	// this one can name it with UsesCalls. Empty is a call that only its
	// own behavior runs.
	Name string
	// Runtime is the longest that the call runs, set with MaxRuntime. Zero
	// is agent.broker.runtime. The transient unit of the call stops after
	// it.
	Runtime time.Duration
	// Method is the method that declared the call with Method.Root. Empty
	// is a call of each method of the behavior.
	Method string
	// Relaxed are the settings of the sandbox that the unit of this call
	// turns off, set with Relaxes, in addition to those of its behavior.
	Relaxed []Relax
	// User is the user that the transient unit of the call runs the
	// program as, set with As. Empty is root.
	User string
	// badArgs are the arguments that are not a string, a Segment or a
	// RootArg. Behavior validate refuses the call for each of them.
	badArgs []string
}

// RootArg is one argument of a declared call: a sequence of segments, the
// empty argument list of NoArgs, or a regular expression.
type RootArg struct {
	// Segments are the parts of the argument, in sequence.
	Segments []Segment
	// None marks NoArgs: the program runs with no argument.
	None bool
}

// Segment is one part of an argument: a literal, one of a list of values,
// or a bracket class repeated to a length.
type Segment struct {
	// Literal is the text of a literal segment.
	Literal string
	// Values are the values of a OneOf segment.
	Values []string
	// Class is the bracket class of a Class segment, such as [0-9a-f].
	Class string
	// Min and Max are the lengths of a Class segment.
	Min, Max int
}

// AccountFiles are the files that the account tools of shadow-utils, such
// as useradd, groupadd and chpasswd, write: each account file, with its
// lock and its backup, in /etc.
var AccountFiles = []string{
	"/etc/passwd", "/etc/shadow", "/etc/group", "/etc/gshadow", "/etc/subuid", "/etc/subgid",
}

// AccountCaps are the capabilities that the account tools need as root:
// /etc/shadow has mode 0000 on the RHEL family, and the tools set the owner
// and the mode of each file that they write.
var AccountCaps = []string{"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER"}

// NoArgs is the argument list of a call that runs its program with no
// argument and with nothing else.
var NoArgs = RootArg{None: true}

// Lit is a literal segment. A plain string argument is one Lit.
func Lit(
	s string,
) Segment {
	return Segment{Literal: s}
}

// OneOf is a segment that is one of values.
func OneOf(
	values ...string,
) Segment {
	return Segment{Values: append([]string{}, values...)}
}

// Class is n characters of a bracket class, such as "[0-9a-f]", or from n
// to m of them.
func Class(
	set string,
	n int,
	m ...int,
) Segment {
	maxLen := n
	if len(m) > 0 {
		maxLen = m[0]
	}

	return Segment{Class: set, Min: n, Max: maxLen}
}

// Arg is one argument made of segments in sequence, such as a unit name
// with a fixed prefix and suffix.
func Arg(
	segments ...Segment,
) RootArg {
	return RootArg{Segments: segments}
}

// newRootCall makes the call of program with args, each a string, a
// Segment or a RootArg.
func newRootCall(
	platform PlatformName,
	program string,
	args []any,
) *RootCall {
	c := &RootCall{Platform: platform, Program: program, Args: []RootArg{}}
	if len(args) == 0 {
		c.Args = nil
	}
	for i, a := range args {
		switch v := a.(type) {
		case string:
			c.Args = append(c.Args, Arg(Lit(v)))
		case Segment:
			c.Args = append(c.Args, Arg(v))
		case RootArg:
			c.Args = append(c.Args, v)
		default:
			c.badArgs = append(c.badArgs, fmt.Sprintf("argument %d is not a string, a "+
				"Segment or a RootArg, but %T", i+1, a))
		}
	}

	return c
}

// Root declares a program that each provider of the behavior runs as root,
// and the exact shape of its arguments:
//
//	behavior.Root("netplan", "apply")
//	behavior.Root("systemctl", "start", behavior.Arg(behavior.Lit("osapi-"),
//		behavior.Class("[a-z]", 1, 8), behavior.Lit(".service")))
//
// The root broker runs the program only with arguments that match the
// shape. A program with no argument takes NoArgs.
func Root(
	program string,
	args ...any,
) *RootCall {
	return newRootCall("", program, args)
}

// RootOnPlatform is Root for the provider declared for platform only, such
// as update-ca-certificates on debian and update-ca-trust on linux. It
// holds on each host that this provider serves: linux holds on a Debian
// host only when the behavior declares no provider for debian.
func RootOnPlatform(
	platform PlatformName,
	program string,
	args ...any,
) *RootCall {
	return newRootCall(platform, program, args)
}

// apply adds the call to the behavior.
func (c *RootCall) apply(
	b *Behavior,
) {
	b.RootCalls = append(b.RootCalls, c)
}

// Reads declares the paths that the root program reads as input. The agent
// must not write them, because a path that it writes lets it choose what
// root does. A path under /etc needs its SELinux type in the etcLabels of
// internal/securitypolicy, or go generate fails: the SELinux module of osapi
// lets systemd bind it into the unit of the call.
func (c *RootCall) Reads(
	paths ...string,
) *RootCall {
	c.ReadPaths = append(c.ReadPaths, paths...)

	return c
}

// Writes declares the files that the root program writes itself, such as
// /etc/passwd for useradd. A program that asks a daemon to write, as
// systemctl and hostnamectl do, writes nothing here. The transient unit of
// the call keeps each other path read-only, also for root.
func (c *RootCall) Writes(
	paths ...string,
) *RootCall {
	c.WritePaths = append(c.WritePaths, paths...)

	return c
}

// WritesNothing declares that the root program writes no file itself, such
// as systemctl, which asks systemd to write. Each call declares what it
// writes: Writes, WritesNothing, or Relaxes(ProtectSystem), which lets it
// write each file. The domain of the call lets it write only these files.
func (c *RootCall) WritesNothing() *RootCall {
	c.NoWrites = true

	return c
}

// Named names the call, such as "apply" for netplan apply. A behavior that
// requires this one runs the call only when it names it with UsesCalls.
func (c *RootCall) Named(
	name string,
) *RootCall {
	c.Name = name

	return c
}

// Needs declares the capabilities that the root program needs, such as
// CAP_CHOWN for useradd, which gives the new home to the user. The
// transient unit of the call gives root only these capabilities.
func (c *RootCall) Needs(
	caps ...string,
) *RootCall {
	c.Caps = append(c.Caps, caps...)

	return c
}

// MaxRuntime sets the longest that the call runs. The transient unit of
// the call stops after it.
func (c *RootCall) MaxRuntime(
	d time.Duration,
) *RootCall {
	c.Runtime = d

	return c
}

// Stdin marks a call that reads data on its standard input, such as a
// file that a program loads. The broker gives standard input to no other
// call.
func (c *RootCall) Stdin() *RootCall {
	c.ReadsStdin = true

	return c
}

// Relaxes turns off settings of the sandbox of the transient unit of this
// call only. Only a RootEquivalent call may relax ProtectSystem or
// NoNewPrivileges.
func (c *RootCall) Relaxes(
	settings ...Relax,
) *RootCall {
	c.Relaxed = append(c.Relaxed, settings...)

	return c
}

// As runs the program as user, not as root, such as chronyc as the user of
// chrony, which may send commands to chronyd. The broker starts the call,
// and its transient unit runs the program as user with no capability.
// Prefer it to a capability that opens each file of root.
func (c *RootCall) As(
	user string,
) *RootCall {
	c.User = user

	return c
}

// RootEquivalent marks a call that no argument shape makes safe, such as
// docker. The docs page of the behavior says so.
func (c *RootCall) RootEquivalent() *RootCall {
	c.RootEq = true

	return c
}

// String is the call as a person reads it: the program and the shape of its
// arguments.
func (c *RootCall) String() string {
	if c.Args == nil {
		return c.Program + " (no shape)"
	}
	parts := []string{c.Program}
	for _, a := range c.Args {
		if t := a.shape(); t != "" {
			parts = append(parts, t)
		}
	}

	return strings.Join(parts, " ")
}

// shape is a as a person reads it: a literal as it is, OneOf as (a|b), a
// class with its lengths.
func (a RootArg) shape() string {
	switch {
	case a.None:
		return `""`
	}
	var sb strings.Builder
	for _, sg := range a.Segments {
		switch {
		case sg.Values != nil:
			sb.WriteString("(" + strings.Join(sg.Values, "|") + ")")
		case sg.Class != "" && sg.Min == sg.Max:
			fmt.Fprintf(&sb, "%s{%d}", sg.Class, sg.Min)
		case sg.Class != "":
			fmt.Fprintf(&sb, "%s{%d,%d}", sg.Class, sg.Min, sg.Max)
		default:
			sb.WriteString(sg.Literal)
		}
	}

	return sb.String()
}

// EachRootCall are the calls of the behavior on each platform: its own,
// the calls of each provider, and the calls of each method.
func (b *Behavior) EachRootCall() []*RootCall {
	return b.RootCallsOn(EveryPlatform)
}

// RootCallsOn are the calls that run on platform: the behavior's own, the
// calls of its provider for platform, and the calls of each method that
// runs there. An empty platform is each call.
func (b *Behavior) RootCallsOn(
	platform PlatformName,
) []*RootCall {
	if platform != "" && len(b.Platforms) > 0 && b.resolve(platform) == nil {
		return nil
	}
	var out []*RootCall
	for _, c := range b.RootCalls {
		if c.on(b, platform) {
			out = append(out, c)
		}
	}
	for _, m := range b.Methods {
		if platform != "" && !m.RunsOn(platform) {
			continue
		}
		for _, c := range m.RootCalls {
			if c.on(b, platform) {
				out = append(out, c)
			}
		}
	}

	return out
}

// on reports whether c holds on a host of platform.
func (c *RootCall) on(
	b *Behavior,
	platform PlatformName,
) bool {
	return b.holds(c.Platform, platform)
}

// holds reports whether a declaration for the provider of declared holds on
// a host of platform: the host gets that provider. An empty declared or
// platform holds on each.
func (b *Behavior) holds(
	declared PlatformName,
	platform PlatformName,
) bool {
	if platform == "" || declared == "" {
		return true
	}
	if pp := b.resolve(platform); pp != nil {
		return pp == b.platform(declared)
	}

	return covers(declared, platform)
}

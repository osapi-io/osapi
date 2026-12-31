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
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
)

// PrivilegedStep is a typed function of a behavior that runs as root and
// checks its own input there. Privileged makes one, and it is an Option of
// Define. A provider runs it with Escalate.
type PrivilegedStep struct {
	s *behavior.PrivilegedStep
}

func (s *PrivilegedStep) option() behavior.Option {
	return s.s
}

// Privileged declares a privileged step of the behavior. fn runs as root,
// with the host of the step, on the input after its checks pass. Its
// output goes back to the provider that runs Escalate.
func Privileged[In, Out any](
	name string,
	fn func(ctx context.Context, h Host, in In) (Out, error),
) *PrivilegedStep {
	return &PrivilegedStep{s: behavior.Privileged(name,
		func(ctx context.Context, h any, in In) (Out, error) {
			kh, err := hostFrom(h)
			if err != nil {
				var zero Out

				return zero, err
			}

			return fn(ctx, kh, in)
		})}
}

// Describe says what the step does.
func (s *PrivilegedStep) Describe(
	text string,
) *PrivilegedStep {
	s.s.Describe(text)

	return s
}

// Arg declares the check of the input field name, by its JSON name: its
// value, as text, matches the whole of pattern. Each field of the input has
// one. A value never starts with - and never holds .., whatever the
// pattern.
func (s *PrivilegedStep) Arg(
	name string,
	pattern string,
) *PrivilegedStep {
	s.s.Arg(name, pattern)

	return s
}

// Data declares the input field name as data, such as the content of a
// file: it is never an argument of a program, so only its length is
// checked, at most maxBytes. The record of the step has its length and its
// SHA-256, not its value.
func (s *PrivilegedStep) Data(
	name string,
	maxBytes int,
) *PrivilegedStep {
	s.s.Data(name, maxBytes)

	return s
}

// Secret marks the field of the last Arg as a secret. The record of the
// step has its name and its length, never its value.
func (s *PrivilegedStep) Secret() *PrivilegedStep {
	s.s.Secret()

	return s
}

// Refuses declares path.Match patterns that no argument can match, such as
// the kernel parameters that run a program as root.
func (s *PrivilegedStep) Refuses(
	patterns ...string,
) *PrivilegedStep {
	s.s.Refuses(patterns...)

	return s
}

// Writes declares the paths that the step writes, as path.Match patterns.
// The filesystem of the step refuses each other path.
func (s *PrivilegedStep) Writes(
	paths ...string,
) *PrivilegedStep {
	s.s.Writes(paths...)

	return s
}

// WritesNothing declares that the step writes no file, such as a signal of
// a process. Each step that is not a read step declares Writes,
// WritesNothing or Relaxes(ProtectSystem).
func (s *PrivilegedStep) WritesNothing() *PrivilegedStep {
	s.s.WritesNothing()

	return s
}

// Runs declares the programs that the step runs as root.
func (s *PrivilegedStep) Runs(
	programs ...string,
) *PrivilegedStep {
	s.s.Runs(programs...)

	return s
}

// Bus declares the services of the system bus of D-Bus that the code of the
// step calls, such as org.freedesktop.NetworkManager. A program that the
// step runs brings the services that it calls.
func (s *PrivilegedStep) Bus(
	names ...string,
) *PrivilegedStep {
	s.s.Bus(names...)

	return s
}

// Needs declares the capabilities that the step needs as root, such as
// CAP_KILL.
func (s *PrivilegedStep) Needs(
	caps ...string,
) *PrivilegedStep {
	s.s.Needs(caps...)

	return s
}

// Relaxes turns off settings of the sandbox of the unit of this step only.
// The other steps of the behavior keep them.
func (s *PrivilegedStep) Relaxes(
	settings ...Relax,
) *PrivilegedStep {
	s.s.Relaxes(relaxes(settings)...)

	return s
}

// RootEquivalent marks a step that no check makes safe, such as sysctl.
// The docs page of the behavior says so.
func (s *PrivilegedStep) RootEquivalent() *PrivilegedStep {
	s.s.RootEquivalent()

	return s
}

// MaxRuntime is the longest time that the step runs. The unit of the step
// stops after it.
func (s *PrivilegedStep) MaxRuntime(
	d time.Duration,
) *PrivilegedStep {
	s.s.MaxRuntime(d)

	return s
}

// Read marks a read step: a read of a file that only root can read. It
// writes nothing, and its output has only fixed fields that hold no
// secret. A read method can run it.
func (s *PrivilegedStep) Read() *PrivilegedStep {
	s.s.Read()

	return s
}

// Escalate runs the privileged step step of the behavior behaviorName as
// root, with in as its input, and decodes its output. The root broker of
// the agent runs the step in a transient unit. A host with no Escalator,
// such as the host of a step, gives ErrNoEscalator.
func Escalate[Out any](
	ctx context.Context,
	h Host,
	behaviorName string,
	step string,
	in any,
) (Out, error) {
	return host.Escalate[Out](ctx, h.internal(), behaviorName, step, in)
}

// PrivilegedArgs are the arguments of osapi that run the step of the
// behavior as root, in the transient unit that the broker starts. An
// example of a method that runs the step names them with Ran.
func PrivilegedArgs(
	behaviorName string,
	step string,
) []string {
	return behavior.PrivilegedArgs(behaviorName, step)
}

// FileMode is the mode of a file in the input of a privileged step, as
// chmod takes it: the permission bits and the special bits, such as 0o644.
// Its record is octal with four digits, such as 0644.
type FileMode uint32

// String is the mode in octal with four digits, such as 0644.
func (m FileMode) String() string {
	return fmt.Sprintf("%04o", uint32(m))
}

// OctalMode is mode in octal with four digits, as MadeDir takes it: its
// permission bits, and 2000 for its setgid bit.
func OctalMode(
	mode fs.FileMode,
) string {
	return behavior.OctalMode(mode)
}

// RootOnly reports whether only root can read p, a clean absolute path,
// such as /etc/shadow or a path under /root. The agent reads such a path
// only in a read step.
func RootOnly(
	p string,
) bool {
	return behavior.RootOnly(p)
}

// RootGroup reports whether group gives root to its members, such as sudo
// or wheel.
func RootGroup(
	group string,
) bool {
	return behavior.RootGroup(group)
}

// RootGroups are the groups that give root, which the agent is in none of.
// It is a copy.
func RootGroups() []string {
	return behavior.RootGroups()
}

// AccountCaps are the capabilities that the account tools need as root:
// /etc/shadow has mode 0000 on the RHEL family, and the tools set the owner
// and the mode of each file that they write. It is a copy.
func AccountCaps() []string {
	return slices.Clone(behavior.AccountCaps)
}

// AccountFiles are the files that the account tools of shadow-utils, such
// as useradd and chpasswd, write in /etc. It is a copy.
func AccountFiles() []string {
	return slices.Clone(behavior.AccountFiles)
}

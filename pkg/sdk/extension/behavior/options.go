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
	"github.com/osapi-io/osapi/internal/validation/rule"
)

// AnyProgram is the program name that Runs takes for each program: a
// behavior that runs the program that its caller names, such as command.
const AnyProgram = "*"

// Internal marks a behavior that only other behaviors use. It gets no route,
// no command, no spec and no permission. osapi dsl behavior list and get
// show it, with the behaviors that use it.
var Internal Option = option{behavior.Internal}

// KeepsState declares that the providers of the behavior keep a record in
// the file-state bucket, through Host.FileState. Each read and write of it
// is a span. A behavior that requires one that keeps state gets it from
// there.
var KeepsState Option = option{behavior.KeepsState}

// Title gives the behavior the title that a person reads, when the name
// with a capital letter does not read well: an initialism such as DNS, two
// words such as Container image, or a child such as User SSH key.
func Title(
	title string,
) Option {
	return option{behavior.Title(title)}
}

// Options is opts as one Option, such as the steps that a package declares
// for each behavior that uses it.
func Options(
	opts ...Option,
) Option {
	return option{behavior.Options(internalOptions(opts)...)}
}

// Groups declares the groups that the agent joins for the behavior, such as
// systemd-journal to read the logs. A group that gives root is refused.
func Groups(
	names ...string,
) Option {
	return option{behavior.Groups(names...)}
}

// ReadsFiles declares the files and the directories that the code of the
// providers reads as the agent, past what they write and what gohai reads,
// such as the other files that sysctl --system reads. The SELinux and the
// AppArmor policy of the agent let it read them, and nothing more.
func ReadsFiles(
	paths ...string,
) Option {
	return option{behavior.ReadsFiles(paths...)}
}

// Runs declares the programs that the providers of the behavior run as the
// agent, such as ip. The agent warns when one is not installed, and the
// docs page lists them. A program that Root declares is not declared again.
func Runs(
	programs ...string,
) Option {
	return option{behavior.Runs(programs...)}
}

// RunsIfPresent declares the programs that the providers run only when the
// host has them, such as zfs. The agent and the integration test do not
// require them.
func RunsIfPresent(
	programs ...string,
) Option {
	return option{behavior.RunsIfPresent(programs...)}
}

// RunsOnPlatform declares the programs that the providers run as the agent
// on platform only, such as a program that only the Debian family has.
func RunsOnPlatform(
	platform PlatformName,
	programs ...string,
) Option {
	return option{behavior.RunsOnPlatform(behavior.PlatformName(platform), programs...)}
}

// Relax is a setting of the sandbox of the agent that a behavior turns off
// for each of its calls and steps. The privileges page names the cost of
// each.
type Relax string

// The settings of the sandbox that a behavior can turn off.
const (
	// ProtectKernelTunables lets root write /proc/sys and /sys, as sysctl
	// does.
	ProtectKernelTunables Relax = "ProtectKernelTunables"
	// ProtectHome lets root read and write the home of each user.
	ProtectHome Relax = "ProtectHome"
	// ProtectKernelModules lets root load and remove a kernel module.
	ProtectKernelModules Relax = "ProtectKernelModules"
	// ProtectClock lets root set the clock of the host.
	ProtectClock Relax = "ProtectClock"
	// PrivateDevices lets root read and write each device node.
	PrivateDevices Relax = "PrivateDevices"
	// ProtectSystem lets root write each file of the host, as a package
	// manager does. It is for a root-equivalent behavior only.
	ProtectSystem Relax = "ProtectSystem"
	// NoNewPrivileges lets a program change its SELinux domain when it runs,
	// as the docker command does. It is for a root-equivalent behavior only.
	NoNewPrivileges Relax = "NoNewPrivileges"
)

// Relaxes declares the settings of the sandbox of the agent that the
// behavior turns off, such as ProtectKernelTunables for sysctl.
func Relaxes(
	settings ...Relax,
) Option {
	return option{behavior.Relaxes(relaxes(settings)...)}
}

// relaxes are the internal settings of settings.
func relaxes(
	settings []Relax,
) []behavior.Relax {
	out := make([]behavior.Relax, 0, len(settings))
	for _, r := range settings {
		out = append(out, behavior.Relax(r))
	}

	return out
}

// Target is the schema of an input field that a validate tag constrains.
type Target interface {
	// Enum sets the values that the field can have.
	Enum(values []string)
	// Pattern sets the regular expression that the value matches.
	Pattern(re string)
	// Format sets the JSON Schema format of the value.
	Format(format string)
	// Bound sets min, max or len: the length of a string, the items of an
	// array, or the value of a number.
	Bound(rule string, n float64)
	// Describe adds a sentence to the description of the value, for what the
	// rule checks and its pattern cannot say.
	Describe(text string)
}

// Validator declares the validate tag tag for the input fields of the
// behavior. check tells if a value is valid, schema puts the rule in the
// spec, and a value that fails reads "<value> <message>". The server checks
// it before it sends a job.
func Validator(
	tag string,
	check func(value string) bool,
	schema func(t Target),
	message string,
) Option {
	return option{behavior.Validator(tag, check, func(t rule.Target) { schema(t) }, message)}
}

// RequestValidator declares a validate tag as Validator does, which holds
// only a request: a call of the method in the same process, through Call,
// passes.
func RequestValidator(
	tag string,
	check func(value string) bool,
	schema func(t Target),
	message string,
) Option {
	return option{
		behavior.RequestValidator(tag, check, func(t rule.Target) { schema(t) }, message),
	}
}

// internalOptions are the internal options of opts.
func internalOptions(
	opts []Option,
) []behavior.Option {
	in := make([]behavior.Option, 0, len(opts))
	for _, o := range opts {
		in = append(in, o.option())
	}

	return in
}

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
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ExampleOption is a part of an example: what the host has before the
// example runs, or what the example changes on it. The fake host of the
// tests sets up each one, and checks each change.
type ExampleOption interface {
	example() behavior.HostOption
}

// exampleOption is an ExampleOption of the internal DSL.
type exampleOption struct {
	o behavior.HostOption
}

func (o exampleOption) example() behavior.HostOption {
	return o.o
}

// hostOptions are the internal options of opts.
func hostOptions(
	opts []ExampleOption,
) []behavior.HostOption {
	in := make([]behavior.HostOption, 0, len(opts))
	for _, o := range opts {
		in = append(in, o.example())
	}

	return in
}

// After runs another method of the behavior with input before the example:
// the method whose input type input is. Use it for the state that the
// example needs, such as a value that an update set.
func After(
	input any,
) ExampleOption {
	return exampleOption{behavior.After(input)}
}

// Exists gives the host a file at path that holds content before the
// example runs.
func Exists(
	path string,
	content string,
) ExampleOption {
	return exampleOption{behavior.Exists(path, content)}
}

// ExistsAfter gives the host a file at path that holds content after the
// command line after runs: a file that a program changes, such as
// /etc/timezone after timedatectl set-timezone. Give the file before with
// Exists.
func ExistsAfter(
	after string,
	path string,
	content string,
) ExampleOption {
	return exampleOption{behavior.ExistsAfter(after, path, content)}
}

// Links gives the host a symbolic link at path to target before the
// example runs, such as /etc/localtime to the zone file of the timezone.
func Links(
	path string,
	target string,
) ExampleOption {
	return exampleOption{behavior.Links(path, target)}
}

// Wrote says that the example leaves path holding exactly content.
func Wrote(
	path string,
	content string,
) ExampleOption {
	return exampleOption{behavior.Wrote(path, content)}
}

// Ran says that the example runs the program name with args, as root or as
// the agent.
func Ran(
	name string,
	args ...string,
) ExampleOption {
	return exampleOption{behavior.Ran(name, args...)}
}

// Reads says what a read of the behavior answers after a write example: the
// read whose input type input is, run with input, answers want. fields names
// the fields of want to compare; with none, each field of want that is not
// its zero value. The integration test runs it on a live host, so a write
// that reports changed but does nothing fails.
func Reads(
	input any,
	want any,
	fields ...string,
) ExampleOption {
	return exampleOption{behavior.Reads(input, want, fields...)}
}

// Prints gives the host a command that prints output when it runs.
func Prints(
	command string,
	output string,
) ExampleOption {
	return exampleOption{behavior.Prints(command, output)}
}

// PrintsAfter gives the host a command that prints output after another
// command line, after, runs: state that a program keeps, not a file. Give
// the first answer with Prints.
func PrintsAfter(
	after string,
	command string,
	output string,
) ExampleOption {
	return exampleOption{behavior.PrintsAfter(after, command, output)}
}

// Exits gives the host a command that exits with code when it runs. A
// command with no Exits exits 0.
func Exits(
	command string,
	code int,
) ExampleOption {
	return exampleOption{behavior.Exits(command, code)}
}

// Stored gives the object store of the fleet the object name, with content
// and its content type, raw or template, as osapi client file upload
// stores it.
func Stored(
	name string,
	content string,
	contentType types.ContentType,
) ExampleOption {
	return exampleOption{behavior.Stored(name, content, contentType)}
}

// MadeDir says that the example leaves path a directory with mode, in
// octal with four digits, such as 2750.
func MadeDir(
	path string,
	mode string,
) ExampleOption {
	return exampleOption{behavior.MadeDir(path, mode)}
}

// Removed says that the example leaves path absent.
func Removed(
	path string,
) ExampleOption {
	return exampleOption{behavior.Removed(path)}
}

// ReadsNone says that after a write example no row of the read whose input
// type input is answers want, or the read reports the item not found: the
// example removed it. fields names the fields of want to compare.
func ReadsNone(
	input any,
	want any,
	fields ...string,
) ExampleOption {
	return exampleOption{behavior.ReadsNone(input, want, fields...)}
}

// NoReadBack says why no read of the behavior shows what a write example
// changed, such as the run of a command, whose output is its result.
func NoReadBack(
	why string,
) ExampleOption {
	return exampleOption{behavior.NoReadBack(why)}
}

// NotLive keeps a write example off the live host of the integration test,
// and says why, for a state that the methods of the behavior cannot give a
// real host. The tests still run it on the fake host.
func NotLive(
	why string,
) ExampleOption {
	return exampleOption{behavior.NotLive(why)}
}

// OnPlatform limits the example to platforms, for a read whose answer is
// the platform's own, such as the name of the operating system.
func OnPlatform(
	platforms ...PlatformName,
) ExampleOption {
	return exampleOption{behavior.OnPlatform(platformNames(platforms)...)}
}

// Fact is a value of the live host of the integration test that the input
// of an example takes, in place of the value that it names for the fake
// host.
type Fact string

// The facts that Live can give.
const (
	// FactInterface is the primary network interface of the host, such as
	// enp0s1, as agent get reports it.
	FactInterface Fact = "interface"
	// FactAdminGroup is the group of the administrator: root.
	FactAdminGroup Fact = "admin_group"
	// FactUser is a user that each host has: root.
	FactUser Fact = "user"
	// FactPID is a process that each host runs: 1, the init process.
	FactPID Fact = "pid"
	// FactSSHService is the service of the SSH server: ssh on the Debian
	// family, sshd on the others.
	FactSSHService Fact = "ssh_service"
	// FactSSHUnit is the systemd unit of FactSSHService, such as
	// ssh.service.
	FactSSHUnit Fact = "ssh_unit"
)

// Live says that on the live host of the integration test, the input field
// field, by its JSON name, takes fact in place of the value of the example,
// such as an interface that the host has. The provider tests keep the
// value of the example.
func Live(
	field string,
	fact Fact,
) ExampleOption {
	return exampleOption{behavior.Live(field, behavior.Fact(fact))}
}

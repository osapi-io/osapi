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

// Package hostname is the hostname behavior: the name of the host, and
// setting it.
//
//nolint:goconst // the example data of the definition
package hostname

import (
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Behavior is the hostname definition.
var Behavior = behavior.Register(behavior.Define(
	Name, "Get or set the hostname of target hosts",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaConfig),
	behavior.CLI,
	// gohai reads the name from hostname.
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.Runs("hostname"),
	// Root sets the name, through this step.
	step(),
	behavior.Read("get", Get).
		Describe("Get the hostname of the host").
		Explain("Reads the host's name as the hostname command prints it. It makes no "+
			"DNS lookup.").
		Example("A host named web-01", GetInput{}, Entry{Name: "web-01"},
			behavior.Prints("hostname", "web-01\n"),
			behavior.Prints("hostname -s", "web-01\n"),
		),
	behavior.Write("update", Update).AdminOnly().
		Describe("Set the hostname of the host").
		Explain("Sets the static hostname with hostnamectl set-hostname, as root in the "+
			"privileged step set, which keeps it "+
			"after a reboot. A host that already has the name does not change and "+
			"reports changed: false. In a container the runtime owns the hostname, so "+
			"there it reports skipped. A name is for one host: the controller refuses a "+
			"name that is the hostname or the machine ID of a different admitted machine, "+
			"online or offline, and a target of more than one host. A host that a person "+
			"renamed to such a name is renamed back by its machine ID.").
		// Each example names its host with After, as a live host can run it:
		// the integration test runs these on CI's runner and puts its name
		// back. Prints and PrintsAfter are the fake host's hostname.
		Example("Rename a host", UpdateInput{Name: "web-02"},
			Result{Name: "web-02", Changed: true},
			append(
				named("web-01"),
				behavior.PrintsAfter("hostnamectl set-hostname web-02", "hostname", "web-02\n"),
				behavior.PrintsAfter("hostnamectl set-hostname web-02", "hostname -s", "web-02\n"),
				behavior.Ran("hostnamectl", "set-hostname", "web-02"),
				behavior.Reads(GetInput{}, Entry{Name: "web-02"}),
			)...,
		).
		Example("A host that already has the name", UpdateInput{Name: "web-01"},
			Result{Name: "web-01"},
			append(named("web-01"),
				behavior.Reads(GetInput{}, Entry{Name: "web-01"}),
			)...,
		).
		Fails("A name that is not a hostname", UpdateInput{Name: "web 01;reboot"},
			"dns_name").
		Fails("A name longer than 253 characters", UpdateInput{Name: strings.Repeat("a", 254)},
			"max").
		Fails("No name", UpdateInput{}, "required").
		Fails("A label of 64 characters", UpdateInput{Name: strings.Repeat("a", 64) + ".example.com"},
			"dns_name"),
))

// named is a host that an earlier update named name: hostname prints
// localhost until hostnamectl set-hostname name runs, and name after it.
// The update compares with the name that gohai reads, through hostname.
func named(
	name string,
) []behavior.ExampleOption {
	return []behavior.ExampleOption{
		behavior.Prints("hostname", "localhost\n"),
		behavior.Prints("hostname -s", "localhost\n"),
		behavior.PrintsAfter("hostnamectl set-hostname "+name, "hostname", name+"\n"),
		behavior.PrintsAfter("hostnamectl set-hostname "+name, "hostname -s", name+"\n"),
		behavior.After(UpdateInput{Name: name}),
	}
}

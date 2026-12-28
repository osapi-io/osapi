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

// Package collectors lists gohai's collectors in the behavior spec, from
// gohai's own description of them: the output of gohai collector list
// --json, which osapi mounts as osapi agent collector, and of gohai
// extension get --json for each gohai extension of the binary. A provider reads the
// host through a collector, built with h.Sources(), and an example's fake
// host gives each file and command the collector reads. A fact that no
// collector has is a change to gohai first.
package collectors

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/cmd"
	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/extensiontest"
	"github.com/osapi-io/gohai/pkg/gohai/family"
	"github.com/spf13/cobra"

	"github.com/osapi-io/osapi/internal/guide"
)

// Kind is the kind of the spec's collector terms.
const Kind = "collector"

// CommandPath is where osapi mounts gohai's collector command.
const CommandPath = "osapi agent collector"

// ExtensionCommandPath is the command that gohai's extension command stands
// for: osapi extension, which lists and checks the gohai extensions with the
// parts of osapi. The errors of gohai's command name it.
const ExtensionCommandPath = "osapi extension"

// listFn is List, which a test replaces.
var listFn = List

// newCommandFn is NewCommand, which a test replaces.
var newCommandFn = NewCommand

// NewCommand is gohai's collector command, mounted at CommandPath. The agent
// command and List both use it, so the two print the same collectors.
func NewCommand() *cobra.Command {
	return cmd.NewCollectorCommand(CommandPath)
}

// newExtensionCommandFn is NewExtensionCommand, which a test replaces.
var newExtensionCommandFn = NewExtensionCommand

// NewExtensionCommand is gohai's extension command, at
// ExtensionCommandPath. Extensions, ExtensionItems and Create run it for the
// gohai extensions.
func NewExtensionCommand() *cobra.Command {
	return cmd.NewExtensionCommand(ExtensionCommandPath)
}

// Extensions is each gohai extension of the binary, as gohai's extension
// command prints it with get --json, in the order of gohai.Extensions.
func Extensions() ([]Spec, error) {
	specs := []Spec{}
	for _, e := range gohai.Extensions() {
		var spec Spec
		err := run(ExtensionCommandPath, newExtensionCommandFn(), &spec, "get", "--name", e.Name())
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}

	return specs, nil
}

// ExtensionItems is each gohai extension of the binary, with its module and
// its module version, as gohai's extension command prints it with list
// --json. osapi version prints them.
func ExtensionItems() ([]Item, error) {
	var list struct {
		Items []Item `json:"items"`
	}
	if err := run(ExtensionCommandPath, newExtensionCommandFn(), &list, "list"); err != nil {
		return nil, err
	}

	return list.Items, nil
}

// extensionsFn is gohai.Extensions, which a test replaces.
var extensionsFn = gohai.Extensions

// ExtensionProblems are the rules that the gohai extensions of the binary
// break, as gohai extension validate checks them.
func ExtensionProblems() []extensiontest.Problem {
	return extensiontest.Problems(extensionsFn()...)
}

// Create writes the module of the gohai extension name in dir, with the
// module path module, with gohai's extension create, and gives the path in
// the module of each file that it wrote or kept. gohai's create runs go mod
// tidy and go tool gohai skill install in the module.
func Create(
	name string,
	dir string,
	module string,
) ([]string, error) {
	var created struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	err := run(ExtensionCommandPath, newExtensionCommandFn(), &created,
		"create", "--name", name, "--dir", dir, "--module", module)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(created.Files))
	for _, f := range created.Files {
		paths = append(paths, strings.TrimPrefix(f.Path, dir+"/"))
	}

	return paths, nil
}

// ExtensionNames are the names of the gohai extensions of the binary, in
// the order of gohai.Extensions.
func ExtensionNames() []string {
	exts := gohai.Extensions()
	names := make([]string, 0, len(exts))
	for _, e := range exts {
		names = append(names, e.Name())
	}

	return names
}

// List is each collector of the binary, the built-ins of gohai and then its
// gohai extensions, as gohai's commands print them with --json: collector
// list, and extension get for each extension. gohai keeps the description
// of its collectors out of its SDK, so a program reads it from the commands.
func List() ([]Spec, error) {
	var list struct {
		Items []Spec `json:"items"`
	}
	if err := run(CommandPath, newCommandFn(), &list, "list"); err != nil {
		return nil, err
	}
	exts, err := Extensions()
	if err != nil {
		return nil, err
	}

	return append(list.Items, exts...), nil
}

// run runs args with --json on c, and decodes what it prints into v. c
// runs under a root with the persistent json flag of osapi, because gohai's
// commands read the flag of the root that mounts them.
func run(
	path string,
	c *cobra.Command,
	v any,
	args ...string,
) error {
	what := path + " " + strings.Join(args, " ")
	var out bytes.Buffer
	root := &cobra.Command{Use: "osapi"}
	root.PersistentFlags().BoolP("json", "j", false, "")
	root.AddCommand(c)
	root.SetOut(&out)
	root.SetErr(io.Discard)
	root.SetArgs(append(append([]string{c.Name()}, args...), "--json"))
	if err := root.Execute(); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if err := json.Unmarshal(out.Bytes(), v); err != nil {
		return fmt.Errorf("decode %s: %w", what, err)
	}

	return nil
}

// Append is s with a section of gohai's collectors at the end. When the
// list fails, the section has one term with the error, so the spec still
// prints and the reader sees why the collectors are missing.
func Append(
	s guide.Spec,
) guide.Spec {
	s.Kinds = append(
		append([]guide.Kind(nil), s.Kinds...),
		guide.Kind{Kind: Kind, Title: "gohai collectors"},
	)
	s.Terms = append([]guide.Term(nil), s.Terms...)
	specs, err := listFn()
	if err != nil {
		s.Terms = append(s.Terms, guide.Term{
			Kind: Kind,
			Name: "gohai collectors",
			Does: "The list of the collectors failed: " + err.Error() + ".",
			When: "Run " + CommandPath + " list to see them.",
		})

		return s
	}
	s.Terms = append(s.Terms, Terms(specs)...)

	return s
}

// Terms are cs as terms of the spec: what each returns and how a provider
// reads it, and what it reads on each platform.
func Terms(
	cs []Spec,
) []guide.Term {
	out := make([]guide.Term, 0, len(cs))
	for _, c := range cs {
		fields := make([]string, 0, len(c.Fields))
		for _, f := range c.Fields {
			fields = append(fields, f.Name)
		}
		does := "Returns " + list(fields, "no fields") + ". Read it with " + collect(c) + "."
		out = append(out, guide.Term{Kind: Kind, Name: c.Name, Does: does, When: reads(c)})
	}

	return out
}

// collect is how a provider reads the fact of c, typed, with the Collect
// of its key: with the host's sources, or, for a collector that reads the
// network, with its own.
func collect(
	c Spec,
) string {
	key := strings.TrimSuffix(c.Constructor, ".NewWith(src)")
	if c.Network != "" {
		return key + ".Collect(ctx, src, nil); it reads " + c.Network + ", not the host"
	}

	return key + ".Collect(ctx, h.Sources(), nil)"
}

// reads is what c reads on each Linux platform, for the examples of a
// behavior whose provider uses it. gohai also reads macOS, which the agent
// does not run on, so its reads there are left out.
func reads(
	c Spec,
) string {
	if c.Network != "" {
		return "Not on a host: an example cannot give it."
	}
	var parts []string
	for _, r := range c.Reads {
		if r.Platform == family.Darwin {
			continue
		}
		var what []string
		// A file in the home of each user, ~/, is not a path of the host.
		files := slices.DeleteFunc(slices.Clone(r.Files), func(f string) bool {
			return strings.HasPrefix(f, "~/")
		})
		if len(files) > 0 {
			what = append(what, "Exists for "+strings.Join(files, ", "))
		}
		if len(r.Commands) > 0 {
			what = append(what, "Prints for "+strings.Join(r.Commands, "; "))
		}
		parts = append(parts, r.Platform+": "+list(what, "nothing"))
	}
	if len(parts) == 0 {
		return "It reads nothing on Linux: an example cannot give it."
	}

	// The name of a gohai extension has a dot, and that of a built-in has none.
	show := CommandPath
	if strings.Contains(c.Name, ".") {
		show = ExtensionCommandPath
	}

	return "An example's fake host gives, on " + strings.Join(parts, ". On ") +
		". With content, it reads more under those paths. " + show + " get --name " +
		c.Name + " shows it in full; " + path.Base(c.Package) + " is its package."
}

// list is items joined, or none when there are none.
func list(
	items []string,
	none string,
) string {
	if len(items) == 0 {
		return none
	}

	return strings.Join(items, ", ")
}

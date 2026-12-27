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

package commanddsl

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/behaviordsl"
	"github.com/osapi-io/osapi/internal/guide/sdktypes"
)

// The layers that make a command.
const (
	LayerCommand     = "command"
	LayerEndpoint    = "endpoint"
	LayerBehavior    = "behavior"
	LayerHandWritten = "hand-written"
)

// List is each command of the binary that runs, and the layer that made it.
func List(
	_ context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	out := ListOutput{Items: []Summary{}}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Hidden || c.Name() == "help" || c.Name() == "completion" {
			return
		}
		if c.Runnable() && len(c.Commands()) == 0 {
			layer, group := layerOf(c, d.IsBehavior)
			out.Items = append(out.Items, Summary{
				Command: c.CommandPath(), Layer: layer, Group: group, Doc: c.Short,
			})
			switch layer {
			case LayerCommand:
				out.Command++
			case LayerEndpoint:
				out.Endpoint++
			case LayerBehavior:
				out.Behavior++
			default:
				out.HandWritten++
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(d.Root)

	return out, nil
}

// layerOf is the layer that made c, and its group's command path.
func layerOf(
	c *cobra.Command,
	isBehavior func(string) bool,
) (string, string) {
	g, ok := command.Origin(c)
	if !ok {
		return LayerHandWritten, ""
	}
	if lg, ok := g.(*command.LocalGroup); ok {
		return LayerCommand, lg.Path()
	}
	group := strings.Join(g.CommandPath(), " ")
	if isBehavior(g.GroupName()) {
		return LayerBehavior, group
	}

	return LayerEndpoint, group
}

// Get is the group with the command path, and each of its commands.
func Get(
	_ context.Context,
	_ Deps,
	in GetInput,
) (GetOutput, error) {
	g, err := find(in.Name)
	if err != nil {
		return GetOutput{}, err
	}
	name := strings.Join(g.CommandPath(), " ")
	if lg, ok := g.(*command.LocalGroup); ok {
		name = lg.Path()
	}
	out := GetOutput{Name: name, Doc: g.GroupDoc(), Commands: []Command{}}
	for _, c := range g.Commands() {
		out.Commands = append(out.Commands, describe(g, c))
	}

	return out, nil
}

// find is the group with the command path: a local group by its path, or a
// group by its command path. A flat local group has the command path of its
// parent, such as controller for the group controller controller. A group
// of the API comes first, then a local group, and two local groups with the
// command path are refused, with the path of each. Thus the answer does not
// depend on the order in which the groups registered.
func find(
	path string,
) (command.Group, error) {
	if g := command.Lookup(path); g != nil {
		return g, nil
	}
	var locals []string
	var local command.Group
	for _, g := range command.Groups() {
		if strings.Join(g.CommandPath(), " ") != path {
			continue
		}
		lg, ok := g.(*command.LocalGroup)
		if !ok {
			return g, nil
		}
		locals = append(locals, lg.Path())
		local = g
	}
	switch len(locals) {
	case 0:
		// A command of the root, such as osapi version, has no words
		// before its method: its group is found by its name.
		var roots []string
		for _, g := range command.All() {
			if g.Flat && len(g.Parents) == 0 {
				roots = append(roots, g.Name)
			}
		}

		return nil, fmt.Errorf(
			"no group named %q: give the words of a command of osapi dsl command list "+
				"before its method, with no osapi client, or, for a command of the root, "+
				"the name of its group: %s", path, strings.Join(roots, ", "))
	case 1:
		return local, nil
	}
	slices.Sort(locals)

	return nil, fmt.Errorf("%q is the command path of %d local groups: give the name of one: %s",
		path, len(locals), strings.Join(locals, ", "))
}

// describe is c of g: its whole command, and the flags and refusals of a
// local command.
func describe(
	g command.Group,
	c command.Command,
) Command {
	root := "osapi client"
	_, local := g.(*command.LocalGroup)
	if local {
		root = "osapi"
	}
	full := strings.Join(
		[]string{root, strings.Join(g.CommandPath(), " "), c.SubPath(), c.CommandName()}, " ",
	)
	out := Command{
		Command: strings.Join(strings.Fields(full), " "),
		Method:  c.MethodName(),
		Short:   c.CommandShort(),
	}
	// Only a local command has flags from its input: an API command's come
	// from its request.
	if !local {
		return out
	}
	m, _ := c.(*command.LocalMethod)
	for f := range m.In.Fields() {
		if !f.IsExported() {
			continue
		}
		// A named type of a closed set is a string flag.
		typ := f.Type.String()
		if command.NamedString(f.Type) {
			typ = "string"
		}
		out.Flags = append(out.Flags, Flag{
			Flag: "--" + command.FlagName(f), Short: f.Tag.Get("short"),
			Type: typ, Validate: f.Tag.Get("validate"), Doc: f.Tag.Get("doc"),
		})
	}
	for _, r := range m.Refusals() {
		out.Fails = append(out.Fails, r.Doc)
	}

	return out
}

// MethodGet is one method of a local group in full: its command, flags,
// output, examples and refusals. The group of an endpoint or a behavior has
// its own method get.
func MethodGet(
	_ context.Context,
	_ Deps,
	in MethodInput,
) (MethodOutput, error) {
	g, err := find(in.Name)
	if err != nil {
		return MethodOutput{}, err
	}
	lg, ok := g.(*command.LocalGroup)
	if !ok {
		return MethodOutput{}, fmt.Errorf(
			"%s is the group of an endpoint or a behavior: osapi dsl endpoint method get "+
				"or osapi dsl behavior method get shows its methods",
			in.Name,
		)
	}
	var m *command.LocalMethod
	for _, c := range lg.Methods {
		if c.MethodName() == in.Method {
			m = c
		}
	}
	if m == nil {
		return MethodOutput{}, fmt.Errorf(
			"group %s has no method %q: osapi dsl command get --name %s shows them",
			in.Name, in.Method, in.Name,
		)
	}
	c := describe(g, m)
	out := MethodOutput{
		Command: c.Command, Method: m.MethodName(), Doc: m.CommandShort(),
		Long: m.CommandLong(), Process: m.IsProcess(), Flags: c.Flags,
		ConfigKeys: m.ConfigKeys(), Results: []Result{}, Says: m.Saying(),
		Examples: []Example{}, Refuses: c.Fails,
	}
	if out.Flags == nil {
		out.Flags = []Flag{}
	}
	if t := m.Output(); t != nil {
		schema, err := behavior.SchemaFor(t)
		if err != nil {
			return MethodOutput{}, fmt.Errorf("%s %s output: %w", in.Name, in.Method, err)
		}
		out.OutputType, out.Results, out.Output = behavior.TypeName(
			t,
		), behaviordsl.Results(
			schema,
		), schema
	}
	for _, e := range m.Examples() {
		out.Examples = append(out.Examples, Example{Flags: e.Flags, Doc: e.Doc})
	}

	return out, nil
}

// Create writes a new local group in the checkout, and is its files and the
// steps after it.
func Create(
	ctx context.Context,
	d Deps,
	in CreateInput,
) (CreateOutput, error) {
	files, err := command.Scaffold(ctx, d.Dir, in.Name, in.Description, in.Under)
	if err != nil {
		return CreateOutput{}, err
	}
	out := CreateOutput{Name: in.Name}
	for _, f := range files {
		out.Files = append(out.Files, File{Path: f})
	}
	steps := []string{
		"go generate ./internal/cli/commands/all",
		"go test ./internal/cli/commands/" + in.Name + "/...",
		"go run . dsl command validate",
		"mise exec -- just cli-docs-generate",
	}
	// A user runs each group but those under dsl, so a skill that a user
	// installs names it. The dsl groups are for authors.
	if in.Under != command.ParentDSL {
		steps = append(steps, "name osapi "+string(in.Under)+" "+in.Name+
			" in a reference of osapi-operations or osapi, "+
			"under internal/skills/resources/skills, then go test ./cmd/")
	}
	for _, step := range steps {
		out.Next = append(out.Next, Step{Command: step})
	}

	return out, nil
}

// Spec is each part of the command DSL, by kind.
func Spec(
	_ context.Context,
	_ Deps,
	_ SpecInput,
) (SpecOutput, error) {
	return SpecOutput{Kinds: sdktypes.Append(command.Spec).Sections()}, nil
}

// Validate checks each local group, and the output of each group. When a
// rule fails, it is the report with command.Fail: the report prints, then
// the command exits 1.
func Validate(
	_ context.Context,
	_ Deps,
	_ ValidateInput,
) (ValidateOutput, error) {
	out := ValidateOutput{Local: len(command.All()), Groups: len(command.Groups())}
	for _, g := range command.All() {
		out.Problems = append(out.Problems, command.Validate(g)...)
	}
	out.Problems = append(out.Problems, command.ValidateOutput()...)
	out.Valid = len(out.Problems) == 0
	if out.Valid {
		return out, nil
	}
	out.Fixes = map[string]any{}
	for _, p := range out.Problems {
		if p.Fix != "" {
			out.Fixes[p.Rule] = p.Fix
		}
	}

	return out, command.Fail()
}

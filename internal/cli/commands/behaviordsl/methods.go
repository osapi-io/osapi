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

package behaviordsl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/family"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
)

// List is each behavior, with the names of its methods.
func List(
	_ context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	out := ListOutput{Items: []Summary{}}
	sources := extensions.Sources()
	for _, b := range d.Behaviors() {
		names := make([]string, 0, len(b.Methods))
		for _, m := range b.Methods {
			names = append(names, m.Name)
		}
		out.Items = append(out.Items, Summary{
			Name: b.Name, Under: underName(b), Of: parentName(b), Area: b.Area, Methods: names,
			Doc: b.Doc, Internal: b.Internal, Source: sources[b.Name],
		})
	}

	return out, nil
}

// parentName is the name of the behavior that Of nests b under, such as
// user for sshkey, or empty.
func parentName(
	b *behavior.Behavior,
) string {
	if b.Parent == nil || b.UnderCollection {
		return ""
	}

	return b.Parent.Name
}

// underName is the name of the parent whose collection b is under, set
// with Under, or "".
func underName(
	b *behavior.Behavior,
) string {
	if b.Parent == nil || !b.UnderCollection {
		return ""
	}

	return b.Parent.Name
}

// find is the behavior with the name, or an error that says to list them.
func find(
	d Deps,
	name string,
) (*behavior.Behavior, error) {
	for _, b := range d.Behaviors() {
		if b.Name == name {
			return b, nil
		}
	}

	return nil, fmt.Errorf("no behavior named %q: osapi dsl behavior list shows them", name)
}

// Get is the behavior with the name.
func Get(
	_ context.Context,
	d Deps,
	in GetInput,
) (GetOutput, error) {
	b, err := find(d, in.Name)
	if err != nil {
		return GetOutput{}, err
	}
	out := GetOutput{
		Name: b.Name, Doc: b.Doc, Placement: b.Placement, Under: underName(b), Of: parentName(b),
		Area:     b.Area,
		Internal: b.Internal, API: b.API, CLI: b.CLI,
		Platforms:  platformNames(b),
		Root:       rootOf(b),
		Privileged: stepNames(b),
		RootEq:     b.IsRootEquivalent(),
		Runs:       append([]string{}, b.Runs...),
		Writes:     append([]string{}, b.Writes...),
		KeepsState: b.KeepsState,
		Uses:       names(b.Requires),
		UsedBy:     names(behavior.RequiredBy(b)),
		Methods:    []Method{},
		Types:      []Type{},
		Settings:   []Setting{},
		Telemetry: Telemetry{
			Span:       "behavior." + b.Name + ".<method>",
			ChildSpans: append([]string{}, behavior.ChildSpans(b)...),
			Metrics: []string{
				instruments.BehaviorCalls.Exported(),
				instruments.BehaviorDuration.Exported(),
				instruments.BehaviorChanges.Exported(),
			},
			Attributes: []string{
				string(
					behavior.AttrBehavior,
				),
				string(behavior.AttrMethod),
				string(behavior.AttrVerb),
				string(behavior.AttrOutcome),
				string(behavior.AttrChanged),
			},
			Inputs: map[string][]string{},
		},
	}
	for _, m := range b.Methods {
		in, err := behavior.SchemaFor(m.In)
		if err != nil {
			return GetOutput{}, fmt.Errorf("%s %s input: %w", b.Name, m.Name, err)
		}
		res, err := behavior.SchemaFor(m.Out)
		if err != nil {
			return GetOutput{}, fmt.Errorf("%s %s output: %w", b.Name, m.Name, err)
		}
		if recorded := m.SpanInputs(); len(recorded) > 0 {
			out.Telemetry.Inputs[m.Name] = recorded
		}
		row := Method{
			Name: m.Name, Verb: m.Verb, Doc: m.Doc, AdminOnly: m.AdminRole(),
			NotAdmin: m.NotAdmin,
		}
		if b.API {
			row.HTTPMethod, row.Route, row.Permission = m.HTTPMethod(), b.Path(
				m,
			), string(b.Permission(
				m.PermissionVerb(),
			))
		}
		if b.CLI {
			row.Command = b.Command(m)
		}
		out.Methods = append(out.Methods, row)
		out.Types = append(out.Types, Type{
			Name:   m.Name,
			Input:  behavior.Shape(m.In, in, true),
			Output: behavior.Shape(m.Out, res, false),
		})
	}
	out.Telemetry.Recorded = recordedInputs(out.Telemetry.Inputs, b.Methods)
	for _, k := range d.Keys() {
		if k.Behavior != b.Name {
			continue
		}
		def := ""
		if k.Default != nil {
			def = fmt.Sprint(k.Default)
		}
		out.Settings = append(
			out.Settings,
			Setting{Key: k.Name, Flag: k.Flag, Type: k.Type, Default: def},
		)
	}

	return out, nil
}

// MethodGet is one method of the behavior in full.
func MethodGet(
	_ context.Context,
	d Deps,
	in MethodInput,
) (MethodOutput, error) {
	b, err := find(d, in.Name)
	if err != nil {
		return MethodOutput{}, err
	}
	m := b.Method(in.Method)
	if m == nil {
		return MethodOutput{}, fmt.Errorf(
			"behavior %s has no method %q: osapi dsl behavior get --name %s shows them",
			b.Name,
			in.Method,
			b.Name,
		)
	}
	input, err := behavior.SchemaFor(m.In)
	if err != nil {
		return MethodOutput{}, fmt.Errorf("%s %s input: %w", b.Name, m.Name, err)
	}
	output, err := behavior.SchemaFor(m.Out)
	if err != nil {
		return MethodOutput{}, fmt.Errorf("%s %s output: %w", b.Name, m.Name, err)
	}
	out := MethodOutput{
		Name: m.Name, Verb: m.Verb, Doc: m.Doc, Long: m.Long,
		InputType: behavior.TypeName(m.In), OutputType: behavior.TypeName(m.Out),
		Fields: Fields(input), Results: Results(output), Examples: []ExampleRow{},
		Input: input, Output: output, Calls: m.Examples, Refusals: m.Refusals,
	}
	if b.API {
		out.HTTPMethod, out.Route, out.Permission = m.HTTPMethod(), b.Path(
			m,
		), string(
			b.Permission(m.PermissionVerb()),
		)
	}
	if b.CLI {
		out.Command = b.Command(m)
	}
	for _, ex := range m.Examples {
		in, errIn := pairs(ex.Input)
		got, errOut := pairs(ex.Output)
		if err := errors.Join(errIn, errOut); err != nil {
			return MethodOutput{}, fmt.Errorf("%s %s example %q: %w", b.Name, m.Name, ex.Doc, err)
		}
		out.Examples = append(out.Examples, ExampleRow{
			Example: ex.Doc, Input: in, Output: got, NotLive: ex.NotLive,
		})
	}

	return out, nil
}

// Create writes a new behavior's layout in the checkout, and is its files
// and the steps after it.
func Create(
	ctx context.Context,
	_ Deps,
	in CreateInput,
) (CreateOutput, error) {
	root := in.Path
	if root == "" {
		root = "."
	}
	files, err := behavior.Scaffold(
		ctx, root, in.Name, in.Package, in.Description, in.Requires)
	if err != nil {
		return CreateOutput{}, err
	}
	dir := in.Package
	if dir == "" {
		dir = in.Name
	}
	path := dir
	out := CreateOutput{Name: in.Name}
	for _, f := range files {
		out.Files = append(out.Files, File{Path: f})
	}
	steps := []string{
		"go generate ./internal/behaviors/" + path + "/mocks ./internal/behaviors/all",
		"change the types, the provider and the examples in internal/behaviors/" + path,
	}
	if len(in.Requires) > 0 {
		// The scaffold wires each required behavior; the calls are the
		// author's, and the tests fail until an example makes one.
		steps = append(steps, "call "+strings.Join(in.Requires, " and ")+
			" with behavior.Call in internal/behaviors/"+path+"/linux.go, from an example:"+
			" until then, go test fails the rule used")
	}
	steps = append(steps,
		"go generate ./internal/behaviors/all",
		"osapi dsl behavior validate",
		"just test",
	)
	for _, step := range steps {
		out.Next = append(out.Next, Step{Step: step})
	}

	return out, nil
}

// Spec is each part of the behavior DSL, by kind.
func Spec(
	_ context.Context,
	d Deps,
	_ SpecInput,
) (SpecOutput, error) {
	return SpecOutput{Kinds: d.Spec().Sections()}, nil
}

// Validate checks each behavior. When a rule fails, it is the report with
// command.Fail: the report prints, then the command exits 1.
func Validate(
	_ context.Context,
	d Deps,
	_ ValidateInput,
) (ValidateOutput, error) {
	out := ValidateOutput{Behaviors: len(d.Behaviors()), Problems: d.Validate()}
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

// Fields are the fields of an input schema in declared order, with their
// constraints. The method get of the endpoint and the command DSLs uses it
// too, so the three show a method the same way.
func Fields(
	s *behavior.Schema,
) []Field {
	out := make([]Field, 0, len(s.Order))
	for _, name := range s.Order {
		f := s.Properties[name]
		out = append(out, Field{
			Field: name, Type: f.Type, Required: slices.Contains(s.Required, name),
			Constraints: constraints(f), Description: f.Description,
		})
	}

	return out
}

// Results are the fields of an output schema in declared order. A list is
// described by its element, since each element is one result row. The method
// get of the endpoint and the command DSLs uses it too.
func Results(
	s *behavior.Schema,
) []Result {
	if s.Items != nil {
		s = s.Items
	}
	out := make([]Result, 0, len(s.Order))
	for _, name := range s.Order {
		f := s.Properties[name]
		out = append(out, Result{Field: name, Type: f.Type, Description: f.Description})
	}

	return out
}

// constraints is a field's validation in one cell.
func constraints(
	f *behavior.Schema,
) string {
	var parts []string
	if f.Pattern != "" {
		parts = append(parts, "pattern "+f.Pattern)
	}
	if f.Format != "" {
		parts = append(parts, "format "+f.Format)
	}
	if len(f.Enum) > 0 {
		parts = append(parts, "one of "+strings.Join(f.Enum, " "))
	}
	if f.MinLength != nil {
		parts = append(parts, fmt.Sprintf("min length %d", *f.MinLength))
	}
	if f.MaxLength != nil {
		parts = append(parts, fmt.Sprintf("max length %d", *f.MaxLength))
	}
	if f.Minimum != nil {
		parts = append(parts, "min "+strconv.FormatFloat(*f.Minimum, 'f', -1, 64))
	}
	if f.Maximum != nil {
		parts = append(parts, "max "+strconv.FormatFloat(*f.Maximum, 'f', -1, 64))
	}

	return strings.Join(parts, ", ")
}

// pairs is a value as its fields, key=value, in the order JSON gives them:
// key=vm.swappiness, value=10. A list is each element in brackets.
func pairs(
	v any,
) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var errs []error
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			var x any
			d := json.NewDecoder(strings.NewReader(string(item)))
			d.UseNumber()
			errs = append(errs, d.Decode(&x))
			p, err := pairs(x)
			errs = append(errs, err)
			parts = append(parts, "["+p+"]")
		}

		return strings.Join(parts, " "), errors.Join(errs...)
	}
	// A number is decoded as json.Number, so it prints as JSON writes it,
	// 4294967295, and not as a float64, 4.294967295e+09.
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return string(raw), nil
	}
	var parts []string
	for dec.More() {
		key, err := dec.Token()
		var val any
		errs = append(errs, err, dec.Decode(&val))
		parts = append(parts, fmt.Sprintf("%v=%v", key, val))
	}
	if len(parts) == 0 {
		return "(none)", nil
	}

	return strings.Join(parts, ", "), errors.Join(errs...)
}

// recordedInputs is each input field that the methods record on their
// spans, and the methods that record it: key (get, create, update, delete).
func recordedInputs(
	inputs map[string][]string,
	methods []*behavior.Method,
) string {
	byField := map[string][]string{}
	var order []string
	for _, m := range methods {
		for _, f := range inputs[m.Name] {
			if _, ok := byField[f]; !ok {
				order = append(order, f)
			}
			byField[f] = append(byField[f], m.Name)
		}
	}
	parts := make([]string, 0, len(order))
	for _, f := range order {
		parts = append(parts, f+" ("+strings.Join(byField[f], ", ")+")")
	}

	return strings.Join(parts, ", ")
}

// platformNames are the platforms b has a provider for, in declared order.
func platformNames(
	b *behavior.Behavior,
) []string {
	out := make([]string, 0, len(b.Platforms))
	for _, p := range b.Platforms {
		out = append(out, string(p.Name))
	}

	return out
}

// names are the behaviors' names, in order, never nil.
func names(
	bs []*behavior.Behavior,
) []string {
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, b.Name)
	}

	return out
}

// OpenAPIGet is the served behavior's part of the OpenAPI spec, as YAML: the
// part that go generate writes to its gen/api.yaml and puts in the full spec
// of the API.
func OpenAPIGet(
	_ context.Context,
	d Deps,
	in GetInput,
) (OpenAPIOutput, error) {
	b, err := find(d, in.Name)
	if err != nil {
		return OpenAPIOutput{}, err
	}
	if !b.API {
		return OpenAPIOutput{}, fmt.Errorf(
			"behavior %s serves no route: it has no behavior.API, so it has no part of the spec",
			b.Name,
		)
	}
	doc, err := d.OpenAPI(b)
	if err != nil {
		return OpenAPIOutput{}, fmt.Errorf("the spec of %s does not build: %w", b.Name, err)
	}
	// The spec goes through JSON, so its keys are its json names.
	raw, err := json.Marshal(doc)
	var tree any
	if err == nil {
		err = json.Unmarshal(raw, &tree)
	}
	var out strings.Builder
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err == nil {
		err = enc.Encode(tree)
	}
	if err != nil {
		return OpenAPIOutput{}, fmt.Errorf("the spec of %s does not encode: %w", b.Name, err)
	}

	return OpenAPIOutput{Name: b.Name, YAML: out.String()}, nil
}

// rootOf is each program b runs as root on every platform, then each that
// one platform's provider runs with it, once each: the providers of several
// platforms can run the same program, such as update-ca-certificates on
// debian and suse.
func stepNames(
	b *behavior.Behavior,
) []string {
	out := make([]string, 0, len(b.Steps))
	for _, s := range b.Steps {
		out = append(out, s.Name)
	}

	return out
}

// platformOf is the platform that in names, or the platform of this host.
// The agent runs only on Linux, so on a Mac it is PlatformLinux: darwin gets
// no provider.
func platformOf(
	d Deps,
	in string,
) behavior.PlatformName {
	if in != "" {
		return behavior.PlatformName(in)
	}
	if p := d.Platform(); p != family.Darwin {
		return p
	}

	return behavior.PlatformLinux
}

// PrivilegesGet is what enabling the behavior grants on the platform.
func PrivilegesGet(
	_ context.Context,
	d Deps,
	in PrivilegesInput,
) (PrivilegesOutput, error) {
	b, err := find(d, in.Name)
	if err != nil {
		return PrivilegesOutput{}, err
	}
	platform := platformOf(d, in.Platform)
	out := PrivilegesOutput{
		Name: b.Name, Platform: string(platform), RootEquivalent: b.IsRootEquivalent(),
		Calls: []PrivilegedCall{}, Steps: []PrivilegedStep{},
		Groups: append([]string{}, b.GrantedGroups()...), Relaxes: []string{},
	}
	for _, g := range b.GrantedCalls(platform) {
		out.Calls = append(out.Calls, PrivilegedCall{
			Call: g.Call.String(), Behavior: g.Owner, Method: g.Call.Method,
			Reads:          append([]string{}, g.Call.ReadPaths...),
			Writes:         append([]string{}, g.Call.WritePaths...),
			Needs:          append([]string{}, g.Call.Caps...),
			Unit:           g.From.CallUnit(g.Call, nil),
			RootEquivalent: g.Call.RootEq,
		})
	}
	for _, g := range b.GrantedSteps(platform) {
		s := g.Step
		step := PrivilegedStep{
			Name:           g.Owner + " " + s.Name,
			Doc:            s.Description,
			Writes:         append([]string{}, s.AllWrites()...),
			Runs:           append([]string{}, s.RunsPrograms...),
			Needs:          append([]string{}, s.Caps...),
			Refuses:        append([]string{}, s.Refused...),
			Unit:           g.From.StepUnit(s),
			Read:           s.ReadOnly,
			RootEquivalent: s.RootEq,
			Args:           []string{},
		}
		if g.Owner != b.Name && !s.ReadOnly {
			step.Declare = fmt.Sprintf("behavior.UsesSteps(%s.Behavior, %q)", g.Owner, s.Name)
		}
		for _, a := range s.Args {
			step.Args = append(step.Args, argText(a))
		}
		out.Steps = append(out.Steps, step)
	}
	for _, r := range b.Relaxed {
		out.Relaxes = append(out.Relaxes, string(r)+"=no")
	}
	return out, nil
}

// argText is a field of a step as a person reads it: its name and what
// root checks of it.
func argText(
	a *behavior.PrivilegedArg,
) string {
	switch {
	case a.Data:
		return fmt.Sprintf("%s: data, at most %d bytes", a.Name, a.Max)
	case a.Secret:
		return fmt.Sprintf("%s: secret, %s", a.Name, a.Pattern)
	default:
		return a.Name + ": " + a.Pattern
	}
}

func rootOf(
	b *behavior.Behavior,
) []string {
	var out []string
	for _, c := range b.EachRootCall() {
		if !slices.Contains(out, c.Program) {
			out = append(out, c.Program)
		}
	}

	return out
}

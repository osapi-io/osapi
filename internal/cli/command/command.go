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

// Package command is the command layer of the CLI, and the DSL of its local
// commands. A group's gen/cli.go makes one cobra command for each method and
// registers it here: Attach puts the commands of the endpoint groups and the
// behaviors under osapi client, and AttachLocal puts the commands of the
// local groups under osapi. A local group, which Define makes, runs in the
// CLI and calls no API: Run checks its input and calls its handler. The
// layer that sends an endpoint command's request gives the answer to Output,
// as Run gives a local method's output, and Output prints it: as JSON for
// --json, or from the method's output type, by the output style of the CLI.
// No command writes its own output.
package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"

	"github.com/avfs/avfs"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/area"
	"github.com/osapi-io/osapi/internal/cli/reference"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Group is a group of commands, osapi client <group>, with one command for
// each of its methods. An endpoint group is one.
type Group interface {
	// GroupName is the group's command.
	GroupName() string
	// GroupDoc says what the group is, in one line: its command's help.
	GroupDoc() string
	// GroupNotes is the Notes section of the page of the group's command,
	// or "".
	GroupNotes() string
	// GroupLong is the rest of the help of the group's command, or "".
	GroupLong() string
	// SubDoc is the one line of help of the command that a Sub segment
	// makes, such as trace, or "".
	SubDoc(segment string) string
	// CommandPath is the words of the group's command under osapi client,
	// such as next node sysctl.
	CommandPath() []string
	// Commands are the group's methods, in the order they were declared.
	Commands() []Command
	// CommandPermission is the permission the command of method m needs, or
	// "" for one that needs none.
	CommandPermission(m Command) types.Permission
}

// Command is one method of a group: one command.
type Command interface {
	// MethodName is the method's name in its group.
	MethodName() string
	// Input is the type of the method's input: a flag for each field.
	Input() reflect.Type
	// CommandName is the command's name.
	CommandName() string
	// SubPath is the command the command goes under in its group, or "".
	SubPath() string
	// CommandShort is the command's one line of help.
	CommandShort() string
	// CommandLong is the rest of the command's help, or "".
	CommandLong() string
	// Examples are the command's examples.
	Examples() []Example
	// PageNotes is the Notes section of the command's page, or "".
	PageNotes() string
	// PageResult is the Result section of the command's page, or "".
	PageResult() string
	// Output is the type of the method's output, which the output prints
	// from.
	Output() reflect.Type
	// KeyField is the json name of the input field that names what the
	// command acts on, such as machine_id, or "".
	KeyField() string
	// Saying is what the one line of a method with no body says, which Says
	// set, or "" for the past tense of the method.
	Saying() string
}

// Example is an example of a CLI command: its flags, and what it shows,
// which the help writes as a # line above it.
type Example struct {
	Flags string
	Doc   string
	// Output is what the API answers for the example, a value of the
	// method's output type, which Prints sets. The docs page of the command
	// shows it as the CLI prints it. Nil shows no output.
	Output any
	// Logs are the lines that a process writes when it starts, which Logs
	// sets. The docs page of the command shows them as its log handler
	// writes them.
	Logs []LogLine
	// Checks are the reads that show what the example changed, which Check
	// and CheckFails add. The integration suite runs each after the example
	// and asserts its fields.
	Checks []ReadBack
}

// ReadBack is a read that shows the result of an example: a command, its
// flags, and the fields of its --json output with the values that they
// must have, or the text of the error that the read must fail with, for a
// thing that the example removed.
//
// The integration suite fills the flags and the values of a check as it
// fills the example's own: a name that the example uses, such as web-01 or
// app.conf, becomes the suite's. {out.<path>} is the field at path of the
// example's own --json output, such as {out.id} for the ID that a create
// answers.
type ReadBack struct {
	// Command is the words of the read after the binary, such as client
	// agent config get.
	Command string
	// Flags are the read's flags, such as --hostname web-01.
	Flags string
	// Fields are the fields of the read's --json output to assert.
	Fields []Field
	// Fails is the text that the read's error contains, in place of
	// Fields: the example removed the thing that it reads.
	Fails string
}

// Field is one field of a ReadBack: the path of the field in the --json
// output, and the value that it must have.
//
// A path is the JSON names of the fields, joined with a dot, such as
// labels.group. A segment [name=value] selects the first element of a list
// whose field name has value, such as items.[id=1a2b3c4d].revoked. Want is
// compared as JSON: 4 matches 4 and "4" does not. Absent is a field, or a
// selected element, that is not there, and OneOf is a field that may have
// any of its values.
type Field struct {
	Path string
	Want any
}

// absent is the type of Absent.
type absent struct{}

// Absent is the Want of a Field that must not be in the output, such as
// the value of a secret, which a read never shows.
var Absent any = absent{}

// WithCheck adds c to the last of examples, and reports false when there
// is no example for it to check: the Check of a method came before its
// Example, which validate refuses.
func WithCheck(
	examples []Example,
	c ReadBack,
) bool {
	if len(examples) == 0 {
		return false
	}
	last := &examples[len(examples)-1]
	last.Checks = append(last.Checks, c)

	return true
}

// Choice is the Want of a Field that may have any of its values, as OneOf
// makes it.
type Choice []any

// OneOf is the Want of a Field that may have any of values, for a state
// that moves on its own, such as Draining, which becomes Cordoned when the
// agent's last job ends.
func OneOf(
	values ...any,
) Choice {
	return Choice(values)
}

// Fields pairs paths and wants, such as Fields("max_jobs", 4,
// "log_level", "debug"). An odd count or a path that is not a string is a
// wrong definition: Fields reports it to wiring and leaves the pair out.
func Fields(
	pathsAndWants ...any,
) []Field {
	if len(pathsAndWants)%2 != 0 {
		wiring.Report(errors.New("command.Fields: an odd count of paths and wants"))
		pathsAndWants = pathsAndWants[:len(pathsAndWants)-1]
	}
	out := make([]Field, 0, len(pathsAndWants)/2)
	for i := 0; i < len(pathsAndWants); i += 2 {
		path, ok := pathsAndWants[i].(string)
		if !ok {
			wiring.Report(fmt.Errorf("command.Fields: path %v is not a string", pathsAndWants[i]))

			continue
		}
		out = append(out, Field{Path: path, Want: pathsAndWants[i+1]})
	}

	return out
}

// LogLine is a line that a process writes to its log: its level, its
// message, and its attributes in order, such as component=nats.
type LogLine struct {
	Level slog.Level
	Msg   string
	Attrs []slog.Attr
}

// Deps is what the commands need from the CLI.
type Deps struct {
	// JSON reports whether --json was given.
	JSON func() bool
	// Error reports a failed call.
	Error func(err error)
	// PrintJSON prints an answer as it came, for --json.
	PrintJSON func(body []byte)
	// Print is what the output of a method prints through: the CLI's
	// headings, blocks, tables and formats.
	Print Printer
}

type entry struct {
	group Group
	cmds  []*cobra.Command
}

var (
	registered []entry
	deps       Deps
	// printers print the answers of a kind of group, such as the result
	// table of each behavior. PrintsGroups adds one.
	printers []GroupPrinter
)

// SubKey is the annotation of a generated command that goes under a
// command of its own: the Sub segment of its method, such as trace in
// osapi client telemetry trace get.
const SubKey = "osapi.endpoint.sub"

// AddCommands adds a group's generated commands. Each gen/cli.go calls it
// from init. The commands of an endpoint group find it by its name, and a
// name that nothing registered is a mistake in the build: the start stops
// with it.
func AddCommands(
	g Group,
	cmds ...*cobra.Command,
) {
	if v := reflect.ValueOf(g); !v.IsValid() || v.Kind() == reflect.Pointer && v.IsNil() {
		names := make([]string, 0, len(cmds))
		for _, c := range cmds {
			names = append(names, c.Name())
		}
		wiring.Report(fmt.Errorf("commands %s: their group is not registered",
			strings.Join(names, ", ")))

		return
	}
	registered = append(registered, entry{group: g, cmds: cmds})
}

// annotate sets the annotation key of cmd to value, when value is not "".
func annotate(
	cmd *cobra.Command,
	key string,
	value string,
) {
	if value == "" {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[key] = value
}

// permissionOf is the permission that each command of g under the Sub
// segment needs, or each command of g for "", when they all need the same
// one. It is "" when they need different ones, or none: the page of a
// parent names a permission only when one covers each command under it.
func permissionOf(
	g Group,
	sub string,
) types.Permission {
	var perm types.Permission
	for _, c := range g.Commands() {
		if sub != "" && c.SubPath() != sub {
			continue
		}
		p := g.CommandPermission(c)
		if p == "" || perm != "" && p != perm {
			return ""
		}
		perm = p
	}

	return perm
}

// Attach adds every registered group's commands under parent, osapi client,
// and keeps d for the commands to call through. A group goes under the
// commands of its command path: next node sysctl is under next, then node,
// which Attach adds when parent does not have them. A group or a command
// that is among groups, by name, is that one, so the generated commands
// join a hand-written command of the same name, such as agent with key and
// status. A local group is not attached here: AttachLocal puts it under the
// root.
func Attach(
	parent *cobra.Command,
	d Deps,
	groups ...*cobra.Command,
) error {
	return attach(parent, d, false, groups)
}

// AttachLocal adds the commands of every registered local group under root,
// osapi, as Attach does for the groups under osapi client: a group goes
// under the commands that Under names, such as controller.
func AttachLocal(
	root *cobra.Command,
	d Deps,
	groups ...*cobra.Command,
) error {
	return attach(root, d, true, groups)
}

func attach(
	parent *cobra.Command,
	d Deps,
	local bool,
	groups []*cobra.Command,
) error {
	deps = d
	for _, e := range registered {
		if _, ok := e.group.(*LocalGroup); ok != local {
			continue
		}
		name := e.group.GroupName()
		words := e.group.CommandPath()
		// A flat group adds no word: its path is its parents, and each of
		// its commands is under them, such as osapi version under the root.
		lg, isLocal := e.group.(*LocalGroup)
		flat := isLocal && lg.Flat
		parents := words
		if !flat {
			parents = words[:len(words)-1]
		}
		into := parent
		for _, w := range parents {
			next := child(into, w)
			// A named command that is not under into yet is added by the
			// code that wrote it.
			for _, g := range groups {
				if next == nil && g.Name() == w {
					next = g
				}
			}
			if next == nil {
				next = &cobra.Command{Use: w, Short: reference.Capitalize(w) + " commands"}
				into.AddCommand(next)
				// A child's group can come before its parent's, as
				// password comes before user: the parent's group fills
				// this command in when it comes.
				placeholders[next] = true
			}
			into = next
		}
		if flat {
			for _, c := range e.cmds {
				if child(into, c.Name()) != nil {
					return fmt.Errorf(
						"%s %s is made twice, by hand or by two groups: keep one",
						prefix(local), strings.Join(append(parents, c.Name()), " "))
				}
				into.AddCommand(c)
				origins[c] = e.group
			}

			continue
		}
		group := child(into, name)
		for _, g := range groups {
			if g.Name() == name {
				group = g
			}
		}
		if group == nil {
			group = &cobra.Command{Use: name}
			into.AddCommand(group)
			placeholders[group] = true
		}
		if placeholders[group] {
			delete(placeholders, group)
			group.Short = e.group.GroupDoc()
			group.Long = e.group.GroupLong()
			annotate(group, reference.Notes, e.group.GroupNotes())
			if ag, ok := e.group.(areaGroup); ok && ag.GroupArea() != "" {
				areas[group] = ag.GroupArea()
			}
			annotate(group, reference.Permission, string(permissionOf(e.group, "")))
		}
		for _, c := range e.cmds {
			parent := group
			if sub := c.Annotations[SubKey]; sub != "" {
				parent = child(group, sub)
				for _, g := range groups {
					if g.Name() == sub && g != group {
						parent = g
					}
				}
				if parent == nil {
					short := e.group.SubDoc(sub)
					if short == "" {
						short = reference.Capitalize(sub) + " commands"
					}
					parent = &cobra.Command{Use: sub, Short: short}
					annotate(parent, reference.Permission, string(permissionOf(e.group, sub)))
					group.AddCommand(parent)
				}
			}
			if child(parent, c.Name()) != nil {
				return fmt.Errorf(
					"%s %s %s is both a hand-written command and the %s group's: "+
						"delete the hand-written one from cmd/",
					prefix(local), strings.Join(words, " "), c.Name(), name)
			}
			parent.AddCommand(c)
			origins[c] = e.group
		}
	}

	return nil
}

// prefix is the command that a group's command path is under: osapi for a
// local group, and osapi client for the others.
func prefix(
	local bool,
) string {
	if local {
		return "osapi"
	}

	return "osapi client"
}

// origins is the group that made each attached command.
var origins = map[*cobra.Command]Group{}

// areaGroup is a group whose operations are in an area, one of area.All,
// as each endpoint group is.
type areaGroup interface {
	GroupArea() types.Area
}

// areas is the area of each group's command that Attach made.
var areas = map[*cobra.Command]types.Area{}

// placeholders are the commands that Attach made for a word of a command
// path whose group it has not attached yet.
var placeholders = map[*cobra.Command]bool{}

// GroupByArea puts each command under cmd that Attach made for a group in a
// cobra command group of the group's area, so the help of cmd lists them
// under the label of each area, in the order of area.All: osapi client node
// --help lists dns and interface under Networking. A command of no area
// stays under Additional Commands. Call it after Attach.
func GroupByArea(
	cmd *cobra.Command,
) {
	used := map[types.Area]bool{}
	for _, c := range cmd.Commands() {
		if a, ok := areas[c]; ok {
			c.GroupID = string(a)
			used[a] = true
		}
	}
	for _, a := range area.All {
		if used[a.Name] && !cmd.ContainsGroup(string(a.Name)) {
			cmd.AddGroup(&cobra.Group{ID: string(a.Name), Title: a.Label + ":"})
		}
	}
}

// Origin is the group whose definition made c, a command that Attach or
// AttachLocal added, and false for a command that a person wrote.
func Origin(
	c *cobra.Command,
) (Group, bool) {
	g, ok := origins[c]

	return g, ok
}

// CheckAttached is an error that names each command that AddCommands
// added and that no attach put in a tree, or nil. An init that adds a
// command after the attach of its kind ran loses the command with no
// error: the binary checks it with wiring.Check, so osapi does not start.
func CheckAttached() error {
	var lost []string
	for _, e := range registered {
		_, local := e.group.(*LocalGroup)
		for _, c := range e.cmds {
			if _, ok := origins[c]; ok {
				continue
			}
			words := append([]string{prefix(local)}, e.group.CommandPath()...)
			if sub := c.Annotations[SubKey]; sub != "" {
				words = append(words, sub)
			}
			lost = append(lost, strings.Join(append(words, c.Name()), " "))
		}
	}
	if len(lost) == 0 {
		return nil
	}

	return fmt.Errorf("%s: added after the attach, so in no tree: add each before it",
		strings.Join(lost, ", "))
}

func child(
	parent *cobra.Command,
	name string,
) *cobra.Command {
	for _, c := range parent.Commands() {
		if c.Name() == name {
			return c
		}
	}

	return nil
}

// GroupPrinter prints the answer of method of group g, and is true, or is
// false for a group that it does not print.
type GroupPrinter func(g Group, method string, answer []byte) bool

// PrintsGroups adds p, which prints a kind of group. The behavior runtime
// adds the result table of each behavior.
func PrintsGroups(
	p GroupPrinter,
) {
	printers = append(printers, p)
}

// Groups are the registered groups: each endpoint group, behavior and
// local group whose commands AddCommands added, in the order they were
// added.
func Groups() []Group {
	out := make([]Group, 0, len(registered))
	for _, e := range registered {
		out = append(out, e.group)
	}

	return out
}

// lookup is the command of the method of the registered group g, and its
// group, or nil. Two groups can have one name, such as the controller's
// file endpoints and the file behavior under node, so a group that is a
// pointer is found by its identity, and another by its name.
func lookup(
	group Group,
	name string,
) (Group, Command) {
	for _, g := range Groups() {
		if !same(g, group) {
			continue
		}
		for _, c := range g.Commands() {
			if c.MethodName() == name {
				return g, c
			}
		}
	}

	return nil, nil
}

// same reports whether a and b are one group: the same pointer, or, for a
// group that is not a pointer, the same name.
func same(
	a Group,
	b Group,
) bool {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Kind() == reflect.Pointer && vb.Kind() == reflect.Pointer {
		return va.Pointer() == vb.Pointer()
	}

	return a.GroupName() == b.GroupName()
}

// Output prints the answer of method of group, to the input in. With --json
// it prints the body as it came, or, for a method that answered with no
// body, its key and what it did. Without it, a group that a GroupPrinter
// prints, such as a behavior, prints its way, and each other method prints
// from its output type.
func Output(
	group Group,
	method string,
	in any,
	answer []byte,
) {
	if deps.JSON() {
		if len(answer) > 0 {
			deps.PrintJSON(answer)

			return
		}
		// A method that answers with no body still says what occurred, so
		// a script reads it as it reads any answer.
		if g, m := lookup(group, method); g != nil {
			done, _ := json.Marshal(
				map[string]string{keyName(m): keyOf(g, m, in), "result": said(m)},
			)
			deps.PrintJSON(done)
		}

		return
	}
	for _, p := range printers {
		if p(group, method, answer) {
			return
		}
	}
	derived(group, method, in, answer)
}

// derived prints the answer from the output type of the method, or as it
// came for a method that is not registered.
func derived(
	group Group,
	name string,
	in any,
	answer []byte,
) {
	g, m := lookup(group, name)
	if m == nil {
		deps.PrintJSON(answer)

		return
	}
	if err := derive(deps.Print, g, m, in, answer); err != nil {
		deps.Error(err)
	}
}

// Report reports a failed call of the running command, through the Error
// that Attach got.
func Report(
	err error,
) {
	deps.Error(err)
}

// Values is pairs, the flag of a map[string]any field such as the keys of a
// config, with each value read as YAML: 8 is a number, true a bool, [a, b]
// a list, and other text a text. A value that is not YAML is its text.
func Values(
	pairs map[string]string,
) map[string]any {
	if len(pairs) == 0 {
		return nil
	}
	out := make(map[string]any, len(pairs))
	for k, text := range pairs {
		var v any
		if yaml.Unmarshal([]byte(text), &v) != nil {
			v = text
		}
		out[k] = v
	}

	return out
}

// Strings is values as a list of T, for a flag of a []T field whose T is a
// named string type, such as []types.Role.
func Strings[T ~string](
	values []string,
) []T {
	out := make([]T, 0, len(values))
	for _, v := range values {
		out = append(out, T(v))
	}

	return out
}

// List is the items of the list flag name of flags, for a flag of a
// []string field. GetStringSlice reads the items back through their text,
// in which one empty item is no item, so --privileged '""' would send none.
func List(
	flags *pflag.FlagSet,
	name string,
) []string {
	if f := flags.Lookup(name); f != nil {
		if list, ok := f.Value.(pflag.SliceValue); ok {
			return append([]string{}, list.GetSlice()...)
		}
	}

	return []string{}
}

// ReadFile is the content of the local file at path, for a flag of a []byte
// field. A file that it cannot read is reported, and ok is false.
func ReadFile(
	path string,
) ([]byte, bool) {
	data, err := avfs.ReadFile(hostFS, path)
	if err != nil {
		deps.Error(fmt.Errorf("read %s: %w", path, err))

		return nil, false
	}

	return data, true
}

// OpenFile is the local file at path, open to read, for a flag of an
// io.Reader field: the command streams it, and the client hashes it first,
// because it can seek. A file that it cannot open is reported, and ok is
// false.
func OpenFile(
	path string,
) (avfs.File, bool) {
	f, err := hostFS.Open(path)
	if err != nil {
		deps.Error(fmt.Errorf("read %s: %w", path, err))

		return nil, false
	}

	return f, true
}

// traceID is the trace of the call the running command made last. A
// command runs one call, so its printer reads it with TraceID.
var traceID string

// SetTraceID keeps the trace of the call the running command made, for
// TraceID. The layer that sends the call sets it before Output.
func SetTraceID(
	id string,
) {
	traceID = id
}

// TraceID is the trace of the call that the running command made, from the
// controller's traceresponse header, for a printer that prints it, as each
// behavior's result table does. It is "" when the answer had none.
func TraceID() string {
	return traceID
}

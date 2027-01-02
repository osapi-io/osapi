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

// Package commandgen writes the cobra commands of a group of the command
// layer, gen/cli.go: one command for each method, with its help, its flags
// and its examples, for the local generator, the endpoint generator and the
// behavior generator alike. A local group's command runs its method in the
// CLI with command.Run; an endpoint group's sends a request with the
// endpoint layer's Run.
package commandgen

import (
	"fmt"
	"go/token"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dave/jennifer/jen"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/validation/rule"
	"github.com/osapi-io/osapi/internal/wiring"
)

const (
	// commandPath is the command layer, which registers the generated
	// commands, reads their files and names their annotations.
	commandPath = "github.com/osapi-io/osapi/pkg/sdk/extension/runtime/command"
	// runPath is the endpoint layer's runner: its Run sends a command's
	// request. A local group's command calls the command layer's Run.
	runPath   = "github.com/osapi-io/osapi/pkg/sdk/extension/runtime/apicommand"
	cobraPath = "github.com/spf13/cobra"
)

// Commands writes gen/cli.go: one cobra command for each method, with its help,
// its permission, its examples and a flag for each input field, and the
// init that registers them under osapi client <group>, or under osapi for a
// local group. group is the code that names g, such as its variable.
func Commands(
	f *jen.File,
	g command.Group,
	group jen.Code,
) {
	_, isLocal := g.(*command.LocalGroup)
	f.ImportName(commandPath, "command")
	// A named string type of the command layer, such as command.Parent, is
	// an input of a local group of osapi.
	f.ImportAlias("github.com/osapi-io/osapi/internal/cli/command", "clicommand")
	if !isLocal {
		f.ImportName(runPath, "apicommand")
	}
	f.ImportName(cobraPath, "cobra")

	var inits []jen.Code
	methods := g.Commands()
	names := make([]jen.Code, 0, len(methods))
	for _, m := range methods {
		// The command's variable has each word of the method, such as
		// tokenRolesListCmd for roles list. The dot of an extension's
		// <vendor>.<name> is not in a Go name: acme.hello get is
		// acmeHelloGetCmd.
		vendor, rest, _ := strings.Cut(g.GroupName(), ".")
		name := vendor
		for _, w := range append(strings.Fields(rest), strings.Fields(m.MethodName())...) {
			name += upperFirst(w)
		}
		name += "Cmd"
		names = append(names, jen.Id(name))

		var reads []jen.Code
		// flagFor reads fld from its flag, and declares the flag: named for
		// the field's json name with _ as -, or its flag tag, with the
		// shorthand of its short tag.
		var flagFor func(fld reflect.StructField, parent string) jen.Code
		flagFor = func(fld reflect.StructField, parent string) jen.Code {
			flag := strings.ReplaceAll(jsontag.Name(fld), "_", "-")
			if f := fld.Tag.Get("flag"); f != "" {
				flag = f
			}
			// A struct of flags, such as limits, is a flag for each of its
			// fields, such as --limits-memory, and the command builds the
			// struct from them.
			if fld.Type.Kind() == reflect.Struct && command.Flattened(fld.Type) {
				fields := jsontag.Fields(fld.Type)
				inner := make([]jen.Code, 0, len(fields))
				for _, bf := range fields {
					inner = append(inner, flagFor(bf, parent+flag+"-"))
				}

				return jen.Id(fld.Name).
					Op(":").
					Qual(fld.Type.PkgPath(), fld.Type.Name()).
					Values(inner...)
			}
			flag = parent + flag
			kind, zero := flagKind(fld.Type, fld.Tag)
			local := lowerFirst(fld.Name)
			if parent != "" {
				// The local of --limits-memory is limitsMemory.
				local = ""
				for i, w := range strings.Split(flag, "-") {
					if i > 0 {
						w = upperFirst(w)
					}
					local += w
				}
			}
			// A local that is a keyword, or the name of the group's package
			// or of a package that the file calls, would hide it.
			if token.IsKeyword(local) || local == g.GroupName() ||
				local == "command" || local == "apicommand" {
				local += "Flag"
			}
			read := jen.List(jen.Id(local), jen.Id("_")).Op(":=").
				Id("cmd").Dot("Flags").Call().Dot("Get" + kind).Call(jen.Lit(flag))
			if kind == "StringSlice" {
				read = jen.Id(local).Op(":=").Qual(commandPath, "List").
					Call(jen.Id("cmd").Dot("Flags").Call(), jen.Lit(flag))
			}
			reads = append(reads, read)
			// Flag help has no period at its end, as cobra's own has none.
			help := strings.TrimSuffix(fld.Tag.Get("doc"), ".")
			// A []byte is a file: its flag is the path of a local file, and
			// the command sends the file's content.
			if fld.Type == reflect.TypeFor[[]byte]() {
				path := local
				local += "Data"
				reads = append(reads,
					jen.List(jen.Id(local), jen.Id("ok")).Op(":=").
						Qual(commandPath, "ReadFile").Call(jen.Id(path)),
					jen.If(jen.Op("!").Id("ok")).Block(ret(isLocal)))
				help = "Path to the local file with " + lowerRune(help)
			}
			// An io.Reader is a file that the command streams: its flag is
			// the path of a local file, which the command opens, and the
			// client hashes and sends.
			if fld.Type == reflect.TypeFor[io.Reader]() {
				path := local
				local += "File"
				reads = append(reads,
					jen.List(jen.Id(local), jen.Id("ok")).Op(":=").
						Qual(commandPath, "OpenFile").Call(jen.Id(path)),
					jen.If(jen.Op("!").Id("ok")).Block(ret(isLocal)),
					jen.Defer().Func().Params().Block(
						jen.Id("_").Op("=").Id(local).Dot("Close").Call()).Call())
				help = "Path to the local file with " + lowerRune(help)
			}
			// A secret is a reference, or - for standard input: Secret and
			// Secrets refuse a literal value, which the shell history keeps.
			switch fld.Type {
			case reflect.TypeFor[secret.Value]():
				flagValue := local
				local += "Value"
				reads = append(reads,
					jen.List(jen.Id(local), jen.Id("ok")).Op(":=").
						Qual(commandPath, "Secret").
						Call(jen.Id("cmd"), jen.Lit(flag), jen.Id(flagValue)),
					jen.If(jen.Op("!").Id("ok")).Block(ret(isLocal)))
				help += command.SecretHelp
			case reflect.TypeFor[map[string]secret.Value]():
				flagValue := local
				local += "Value"
				reads = append(reads,
					jen.List(jen.Id(local), jen.Id("ok")).Op(":=").
						Qual(commandPath, "Secrets").
						Call(jen.Id("cmd"), jen.Lit(flag), jen.Id(flagValue)),
					jen.If(jen.Op("!").Id("ok")).Block(ret(isLocal)))
				help += command.SecretsHelp
			}
			if values := oneOf(fld); values != "" {
				help += " (" + values + ")"
			}
			usage := jen.Lit(help)
			declare := jen.Id(name).Dot("Flags").Call().Dot(kind).Call(jen.Lit(flag), zero, usage)
			if short := fld.Tag.Get("short"); short != "" {
				declare = jen.Id(name).Dot("Flags").Call().Dot(kind+"P").
					Call(jen.Lit(flag), jen.Lit(short), zero, usage)
			}
			inits = append(inits, declare)
			// A field with a default is never a required flag: the default
			// fills it. --target has none, so each command that runs on
			// hosts requires it.
			_, hasDefault := fld.Tag.Lookup("default")
			if (fld.Tag.Get("in") == "path" || validates(fld, "required")) && !hasDefault {
				inits = append(inits, jen.Id("_").Op("=").Id(name).Dot("MarkFlagRequired").
					Call(jen.Lit(flag)))
			}

			// A named string type, such as types.ContentType or
			// command.Parent, takes the flag's string through a conversion;
			// the validate tag checks the value.
			if command.NamedString(fld.Type) {
				return jen.Id(fld.Name).Op(":").
					Qual(fld.Type.PkgPath(), fld.Type.Name()).Call(jen.Id(local))
			}
			// A list of one, such as []types.Role, takes the flag's strings
			// through command.Strings.
			if fld.Type.Kind() == reflect.Slice && command.NamedString(fld.Type.Elem()) {
				return jen.Id(fld.Name).Op(":").Qual(commandPath, "Strings").
					Types(jen.Qual(fld.Type.Elem().PkgPath(), fld.Type.Elem().Name())).
					Call(jen.Id(local))
			}

			// A map of values, such as the keys of a config, takes the
			// flag's pairs through command.Values, each value as YAML.
			if fld.Type == reflect.TypeFor[map[string]any]() {
				return jen.Id(fld.Name).Op(":").Qual(commandPath, "Values").Call(jen.Id(local))
			}

			return jen.Id(fld.Name).Op(":").Id(local)
		}
		var fields []jen.Code
		for _, fld := range jsontag.Fields(m.Input()) {
			// The SHA-256 of a stream is no flag: the client hashes the file.
			if streamDigest(m.Input(), fld) {
				continue
			}
			if fld.Tag.Get("in") != "body" || fld.Type.Kind() != reflect.Struct {
				fields = append(fields, flagFor(fld, ""))

				continue
			}
			// A named body is a flag for each of its fields.
			var inner []jen.Code
			for _, bf := range jsontag.Fields(fld.Type) {
				inner = append(inner, flagFor(bf, ""))
			}
			fields = append(fields, jen.Id(fld.Name).Op(":").
				Qual(fld.Type.PkgPath(), fld.Type.Name()).Values(inner...))
		}
		in := jen.Qual(m.Input().PkgPath(), m.Input().Name())
		if len(fields) > 0 {
			in = in.Values(fields...)
		} else {
			in = in.Values()
		}
		// The flags are read first, then a blank line, then the call; a
		// method with no flags has only the call.
		run := reads
		if len(reads) > 0 {
			run = append(run, jen.Line())
		}
		call := jen.Qual(runPath, "Run").Call(
			jen.Id("cmd"), group, jen.Lit(m.MethodName()), in)
		if isLocal {
			call = jen.Return(jen.Qual(commandPath, "Run").Call(
				jen.Id("cmd"), group, jen.Lit(m.MethodName()), in))
		}
		// A process has no input: it runs until the command's context ends.
		if lm, ok := m.(*command.LocalMethod); ok && lm.IsProcess() {
			call = jen.Return(jen.Qual(commandPath, "Serve").Call(
				jen.Id("cmd"), group, jen.Lit(m.MethodName())))
			// Each key that Flag names is a flag that sets it.
			if keys := lm.ConfigKeys(); len(keys) > 0 {
				args := []jen.Code{jen.Id(name).Dot("Flags").Call()}
				for _, k := range keys {
					args = append(args, jen.Lit(k))
				}
				inits = append(inits, jen.Qual(commandPath, "BindFlags").Call(args...))
			}
		}
		run = append(run, call)

		examples := make([]string, 0, len(m.Examples()))
		group := strings.Join(g.CommandPath(), " ")
		under := "osapi client "
		if isLocal {
			under = "osapi "
		}
		path := strings.TrimSpace(group + " " + m.CommandName())
		if sub := m.SubPath(); sub != "" && sub != m.CommandName() {
			path = strings.TrimSpace(group + " " + sub + " " + m.CommandName())
		}
		// An example with a doc has it as a # line above, and a blank line
		// between examples; examples with none are one to a line.
		sep := "\n"
		for _, e := range m.Examples() {
			line := strings.TrimRight("  "+under+path+" "+e.Flags, " ")
			if e.Doc != "" {
				line = "  # " + e.Doc + "\n" + line
				sep = "\n\n"
			}
			examples = append(examples, line)
		}

		dict := jen.Dict{
			jen.Id("Use"):   jen.Lit(m.CommandName()),
			jen.Id("Short"): jen.Lit(m.CommandShort()),
			jen.Id("Args"):  jen.Qual(cobraPath, "NoArgs"),
			jen.Id("Run"): jen.Func().Params(
				jen.Id("cmd").Op("*").Qual(cobraPath, "Command"),
				jen.Id("_").Index().String(),
			).Block(run...),
		}
		if isLocal {
			dict = jen.Dict{
				jen.Id("Use"):   jen.Lit(m.CommandName()),
				jen.Id("Short"): jen.Lit(m.CommandShort()),
				jen.Id("Args"):  jen.Qual(cobraPath, "NoArgs"),
				jen.Id("RunE"): jen.Func().Params(
					jen.Id("cmd").Op("*").Qual(cobraPath, "Command"),
					jen.Id("_").Index().String(),
				).Error().Block(run...),
			}
		}
		if long := m.CommandLong(); long != "" {
			dict[jen.Id("Long")] = jen.Lit(long)
		}
		if lm, ok := m.(*command.LocalMethod); ok && lm.CommandDeprecated() != "" {
			dict[jen.Id("Deprecated")] = jen.Lit(lm.CommandDeprecated())
		}
		if len(examples) > 0 {
			dict[jen.Id("Example")] = jen.Lit(strings.Join(examples, sep))
		}
		notes := jen.Dict{}
		if perm := g.CommandPermission(m); perm != "" {
			notes[jen.Qual(commandPath, "Permission")] = jen.Lit(string(perm))
		}
		if n := m.PageNotes(); n != "" {
			notes[jen.Qual(commandPath, "Notes")] = jen.Lit(n)
		}
		result := Outputs(g, m, strings.TrimSpace(under+path))
		if r := m.PageResult(); r != "" {
			result = strings.TrimSpace(result + "\n\n" + r)
		}
		if result != "" {
			notes[jen.Qual(commandPath, "Result")] = jen.Lit(result)
		}
		if sub := m.SubPath(); sub != "" && sub != m.CommandName() {
			notes[jen.Qual(commandPath, "SubKey")] = jen.Lit(sub)
		}
		if len(notes) > 0 {
			dict[jen.Id("Annotations")] = jen.Map(jen.String()).String().Values(notes)
		}
		f.Var().Id(name).Op("=").Op("&").Qual(cobraPath, "Command").Values(dict)
		f.Line()
	}

	inits = append(inits, jen.Qual(commandPath, "AddCommands").Call(
		append([]jen.Code{group}, names...)...))
	f.Func().Id("init").Params().Block(inits...)
}

// ret is the return of a generated command that stops early: a local
// command's RunE returns nil, as the failure is reported already.
func ret(
	local bool,
) jen.Code {
	if local {
		return jen.Return(jen.Nil())
	}

	return jen.Return()
}

// flagKind is the pflag kind of a field's type, such as String, and its
// value when the caller gives none: the field's default tag, or the zero
// value.
func flagKind(
	t reflect.Type,
	tag reflect.StructTag,
) (string, jen.Code) {
	d, ok := tag.Lookup("default")
	switch t.Kind() {
	case reflect.Map:
		// A map[string]string is key=value pairs, a flag given once each.
		return "StringToString", jen.Nil()
	case reflect.Slice:
		if t.Elem().Kind() == reflect.String {
			// A []string is a flag given once for each value, or with the
			// values joined with commas.
			return "StringSlice", jen.Nil()
		}

		return "String", jen.Lit(d)
	case reflect.Bool:
		return "Bool", jen.Lit(ok && d == "true")
	case reflect.Int:
		if !ok {
			return "Int", jen.Lit(0)
		}
		n, err := strconv.Atoi(d)
		if err != nil {
			wiring.Report(fmt.Errorf("command: the default %q of an int flag: %w", d, err))
		}

		return "Int", jen.Lit(n)
	default:
		return "String", jen.Lit(d)
	}
}

// streamDigest is whether fld is the query field StreamDigest of in, an
// input whose body is a stream.
func streamDigest(
	in reflect.Type,
	fld reflect.StructField,
) bool {
	if jsontag.Name(fld) != endpoint.StreamDigest || fld.Tag.Get("in") != "query" {
		return false
	}

	return slices.ContainsFunc(jsontag.Fields(in), endpoint.IsStream)
}

func validates(
	f reflect.StructField,
	rule string,
) bool {
	for _, r := range strings.Split(f.Tag.Get("validate"), ",") {
		// The rules after dive check each element, not the field.
		if r == "dive" {
			return false
		}
		if r == rule {
			return true
		}
	}

	return false
}

func upperFirst(
	s string,
) string {
	r, n := utf8.DecodeRuneInString(s)

	return string(unicode.ToUpper(r)) + s[n:]
}

func lowerFirst(
	s string,
) string {
	// An initialism, such as ID, is lower case whole.
	if s == strings.ToUpper(s) {
		return strings.ToLower(s)
	}

	return lowerRune(s)
}

// lowerRune is s with its first letter in lower case. It works on the rune,
// not the byte, so a first letter such as É stays whole.
func lowerRune(
	s string,
) string {
	r, n := utf8.DecodeRuneInString(s)

	return string(unicode.ToLower(r)) + s[n:]
}

// oneOf is the values that a field may have, as the spec's enum has them,
// joined with ", ", or "".
func oneOf(
	f reflect.StructField,
) string {
	return strings.Join(rule.Options(f.Tag.Get("validate"), f.Type), ", ")
}

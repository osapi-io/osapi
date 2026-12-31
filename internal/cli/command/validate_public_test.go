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

package command_test

import (
	"context"
	"log/slog"
	"reflect"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/secret"
)

// roleIn has a rule after dive, which breaks on an item.

// letter is a role of a test, a closed set for the enum rule.
type letter string

func (letter) Values() []letter { return []letter{"a", "b"} }

func (v letter) Valid() bool { return v == "a" || v == "b" }

type roleIn struct {
	Roles []letter `json:"roles" validate:"required,dive,enum" doc:"The roles"`
}

type roleOut struct{}

type shortIn struct {
	Name string `json:"name" short:"n" validate:"omitempty" doc:"The name"`
}

func handleRoles(
	_ context.Context,
	_ localDeps,
	_ roleIn,
) (roleOut, error) {
	return roleOut{}, nil
}

func handleAuditedRoles(
	_ context.Context,
	_ auditDeps,
	_ roleIn,
) (roleOut, error) {
	return roleOut{}, nil
}

// badFlags has a field for each way a field is not a flag.
type badFlags struct {
	NoJSON  string `validate:"omitempty" doc:"No json name"`
	Renamed string `validate:"omitempty" doc:"Renamed"      json:"renamed"   flag:"other"`
	Same    string `validate:"omitempty" doc:"Same"         json:"same_name" flag:"same-name"`
	Routed  string `validate:"omitempty" doc:"Routed"       json:"routed"                     in:"path"`
	Wide    int64  `validate:"omitempty" doc:"Wide"         json:"wide"`
	Bare    string `                                        json:"bare"`
	Skipped string `                                        json:"-"`
	hidden  string
}

// A badFlags with hidden set: an unexported field is a field of the code
// that no flag names.
var _ = badFlags{hidden: "x"}

// badTags breaks each rule of the output's tags.
type badTags struct {
	_    struct{} `title:"Bad"`
	Size int      `             json:"size" render:"nope"`
	Name string   `title:"Name" json:"name" render:"short=0" empty:"None."`
	Kind string   `             json:"kind"                                table:"rows"`
	Text string   `             json:"text"                                table:"blocks"`
	Note string   `             json:"note"                                               lable:"The \"note\""`
}

type ValidatePublicTestSuite struct {
	suite.Suite
}

// SetupTest gives the registries their first state, so that the tests can
// run again in one process.
func (s *ValidatePublicTestSuite) SetupTest() {
	command.ResetRegistry()
}

func (s *ValidatePublicTestSuite) TestValidate() {
	tests := []struct {
		name  string
		group *command.LocalGroup
		want  []string
	}{
		{
			name: "when the group is valid",
			group: command.Define("zzvalid", "Valid",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[roleIn, roleOut]("list").
					Short("List roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Handle(handleRoles),
			),
		},
		{
			name: "when a method that changes something declares how it audits",
			group: command.Define("zzaudited", "Audited",
				command.Under(command.ParentDSL),
				command.Uses[auditDeps](),
				command.Method[roleIn, roleOut]("create").
					Short("Create roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Audits("role.create").
					Handle(handleAuditedRoles),
				command.Method[roleIn, roleOut]("delete").
					Short("Delete roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					NoAudit("removes nothing that osapi keeps").
					Handle(handleAuditedRoles),
			),
		},
		{
			name: "when the Deps of a group that audits is not a struct",
			group: command.Define("zzauditint", "Audit",
				command.Under(command.ParentDSL),
				command.Uses[int](),
				command.Method[roleIn, roleOut]("create").
					Short("Create roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Audits("role.create").
					Handle(func(context.Context, int, roleIn) (roleOut, error) {
						return roleOut{}, nil
					}),
			),
			want: []string{
				"the method declares Audits, and the group's Deps has no Audit field of the type audit.Recorder.",
			},
		},
		{
			name: "when the audit declarations break the rule",
			group: command.Define("zzaudit", "Audit",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[roleIn, roleOut]("create").
					Short("Create roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Handle(handleRoles),
				command.Method[roleIn, roleOut]("update").
					Short("Update roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Audits("role.update").
					NoAudit("a reason").
					Handle(handleRoles),
				command.Method[roleIn, roleOut]("delete").
					Short("Delete roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Audits("").
					Handle(handleRoles),
				command.Method[roleIn, roleOut]("list").
					Short("List roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Audits("role.list").
					Handle(handleRoles),
				command.Method[roleIn, roleOut]("get").
					Short("Get roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					NoAudit("a reason").
					Handle(handleRoles),
			),
			want: []string{
				`"create" changes something and declares neither Audits nor NoAudit.`,
				"the method declares both Audits and NoAudit.",
				"the method declares Audits, and the group's Deps has no Audit field of the type audit.Recorder.",
				"Audits names an empty action.",
				"a read or a process changes nothing, so it declares neither Audits nor NoAudit.",
				"a read or a process changes nothing, so it declares neither Audits nor NoAudit.",
			},
		},
		{
			name: "when an example names a flag that the command does not have",
			group: command.Define("zzexflag", "Example flags",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[shortIn, roleOut]("get").
					Short("Get a role").
					Example("-n a - --name=b").
					Handle(func(context.Context, localDeps, shortIn) (roleOut, error) {
						return roleOut{}, nil
					}),
				command.Method[roleIn, roleOut]("list").
					Short("List roles").
					Example("--rols a --json -j=true \\\n    -d --roles=b").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Handle(handleRoles),
			),
			want: []string{
				`the example "--rols a --json -j=true \\\n    -d --roles=b" names --rols, which the command does not have.`,
			},
		},
		{
			name: "when the group is Under a word that is not one of KnownParents",
			group: command.Define("zzunder", "Under", command.Under("contoller"),
				command.Uses[localDeps](),
				command.Method[roleIn, roleOut]("list").
					Short("List roles").
					Example("--roles a").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Handle(handleRoles),
			),
			want: []string{
				`the group is Under "contoller", which is not one of KnownParents; use a command.Parent constant.`,
				`"contoller" is not a group of RootGroups.`,
			},
		},
		{
			name:  "when the group has a bad word, no methods and no Uses",
			group: command.Define("Bad", "Bad", command.Under(command.ParentDSL, "Up")),
			want: []string{
				`the word "Up" is not lowercase letters and digits.`,
				`the word "Bad" is not lowercase letters and digits.`,
				"the group has no methods.",
				"the group Uses no type.",
			},
		},
		{
			name: "when the methods break the rules of names, verbs and help",
			group: command.Define(
				"zznames",
				"Names",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[struct{}, greetOut](
					"List",
				).Sub("Bad").
					Short("X").
					Example("").
					Prints(greetOut{}).
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
				command.Method[roleIn, roleOut]("frob").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Handle(handleRoles),
				command.Method[roleIn, roleOut]("frob").Short("X").Example("").
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Handle(handleRoles),
			),
			want: []string{
				`"List" is not lowercase letters and digits.`,
				`"Bad" is not lowercase letters and digits.`,
				`"List" is not a verb or an action.`,
				`the Sub segment "Bad" has no SubDoc.`,
				`"frob" is not a verb or an action.`,
				"the method has no Short.",
				"the method has input and no Example.",
				"two methods are frob.",
				`"frob" is not a verb or an action.`,
			},
		},
		{
			name: "when a flat group's command is at the root, it is a leaf of RootGroups",
			group: command.Define(
				"zzflatv",
				"Flat",
				command.Uses[localDeps](),
				command.Flat(),
				command.Method[struct{}, greetOut](
					"version",
				).Short("X").
					Example("").
					Prints(greetOut{}).
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
				command.Method[struct{}, greetOut](
					"frob",
				).Short("X").
					Example("").
					Prints(greetOut{}).
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
			),
			want: []string{
				`"frob" is not a command of the root; only the leaves of RootGroups are.`,
			},
		},
		{
			name: "when a group is at the root, its name is a group of RootGroups",
			group: command.Define("zzroot", "Root",
				command.Uses[localDeps](),
				command.Method[roleIn, roleOut]("list").
					Short("List roles").
					Example("--roles a").
					Prints(roleOut{}).
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Handle(handleRoles),
			),
			want: []string{`"zzroot" is not a group of RootGroups.`},
		},
		{
			name: "when a group is under a leaf of RootGroups, it is refused",
			group: command.Define("zzleaf", "Leaf", command.Under("version"),
				command.Uses[localDeps](),
				command.Method[roleIn, roleOut]("list").
					Short("List roles").
					Example("--roles a").
					Prints(roleOut{}).
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Handle(handleRoles),
			),
			want: []string{
				`the group is Under "version", which is not one of KnownParents; use a command.Parent constant.`,
				`"version" is not a group of RootGroups.`,
			},
		},
		{
			name: "when a local group is under client, it is refused",
			group: command.Define("zzclient", "Client", command.Under("client"),
				command.Uses[localDeps](),
				command.Method[roleIn, roleOut]("list").
					Short("List roles").
					Example("--roles a").
					Prints(roleOut{}).
					Fails("no roles", roleIn{}).
					Fails("an unknown role", roleIn{Roles: []letter{"c"}}).
					Handle(handleRoles),
			),
			want: []string{
				`the group is Under "client", which is not one of KnownParents; use a command.Parent constant.`,
				"a local group calls no API, so it is not under client.",
			},
		},
		{
			name: "when a flat group is under a parent, its words are verbs or actions",
			group: command.Define(
				"zzflatu",
				"Flat",
				command.Uses[localDeps](),
				command.Flat(),
				command.Under(command.ParentDSL),
				command.Method[struct{}, greetOut](
					"version",
				).Short("X").
					Example("").
					Prints(greetOut{}).
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
			),
			want: []string{`"version" is not a verb or an action.`},
		},
		{
			name: "when the input breaks the rules of flags, docs and tags",
			group: command.Define(
				"zzflags",
				"Flags",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[string, greetOut](
					"get",
				).Short("X").
					Example("").
					Prints(greetOut{}).
					Handle(greet),
				command.Method[badFlags, greetOut](
					"list",
				).Short("X").
					Example("").
					Prints(greetOut{}),
			),
			want: []string{
				"the input is string, not a struct.",
				"the handler is func(context.Context, command_test.localDeps, command_test.greetIn) (command_test.greetOut, error); " +
					"it must be func(context.Context, command_test.localDeps, string) (command_test.greetOut, error).",
				"input field NoJSON has no json name.",
				"input field Renamed has the flag tag other: its flag is its json name.",
				"input field Routed has the in tag path: a local command has no route.",
				"input field Wide is int64, which no flag holds.",
				"input field bare has no doc.",
				"input field bare has no validate tag.",
				"the method has no handler.",
			},
		},
		{
			name: "when a process is valid",
			group: command.Define("zzproc", "Process",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Process("start").Short("Start it").
					Example("").
					Logs(command.LogLine{Level: slog.LevelInfo, Msg: "started"}).
					Setup(func(context.Context, localDeps) (command.Running, error) {
						return command.Running{}, nil
					}),
			),
		},
		{
			name: "when a process logs before an Example, or logs nothing",
			group: command.Define("zzproc", "Process",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Process("start").Short("Start it").
					Logs(command.LogLine{Level: slog.LevelInfo, Msg: "started"}).
					Example("").
					Setup(func(context.Context, localDeps) (command.Running, error) {
						return command.Running{}, nil
					}),
			),
			want: []string{
				"Logs comes before any Example; it gives the last Example its log.",
				"no Example has a log: add .Logs(lines...) after one.",
			},
		},
		{
			name: "when a method Logs, which only a process does",
			group: command.Define("zzlogs", "Logs",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[struct{}, greetOut]("get").Short("X").Example("").Prints(greetOut{}).
					Logs(command.LogLine{Level: slog.LevelInfo, Msg: "started"}).
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
			),
			want: []string{"Logs is for a process: give this method's output with Prints."},
		},
		{
			name: "when a method has a Flag, which only a process has",
			group: command.Define("zzflag", "Flag",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[struct{}, greetOut]("get").Short("X").Example("").Prints(greetOut{}).
					Flag("agent.max_jobs").
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
			),
			want: []string{"a method's flags are its input, so it has no Flag."},
		},
		{
			name: "when a process's Setup is not its signature, and it Fails",
			group: command.Define("zzproc", "Process",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Process("start").Short("Start it").
					Example("").
					Logs(command.LogLine{Level: slog.LevelInfo, Msg: "started"}).
					Fails("an input", struct{}{}).
					Setup(greet),
			),
			want: []string{
				"a process has no input, so nothing Fails.",
				"the Setup is func(context.Context, command_test.localDeps, command_test.greetIn) (command_test.greetOut, error); " +
					"it must be func(context.Context, command_test.localDeps) (command.Running, error).",
			},
		},
		{
			name: "when a rule has no Fails, or a Fails is not the input",
			group: command.Define("zzfails", "Fails",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[greetIn, greetOut]("get").Short("X").Example("--name a").
					Prints(greetOut{}).
					Fails("not the input", "x").
					Handle(greet),
			),
			want: []string{
				"input field Inner is command_test.inner, which no flag holds.",
				"input field inner has no doc.",
				"input field inner has no validate tag.",
				`the .Fails input "not the input" is string, not command_test.greetIn.`,
				"no .Fails input breaks required on Name.",
				"no .Fails input breaks max=5 on Name.",
				"no .Fails input breaks enum on Tone.",
				"no .Fails input breaks zzlocal on Tags.",
			},
		},
		{
			name: "when a secret is recorded on a span",
			group: command.Define("zzsecret", "Secret",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[spanSecretIn, greetOut]("get").Short("X").Example("--token -").
					Prints(greetOut{}).
					Handle(func(context.Context, localDeps, spanSecretIn) (greetOut, error) {
						return greetOut{}, nil
					}),
			),
			want: []string{
				`input field token is a secret and tagged telemetry:"attr"; a secret is never recorded on a span.`,
			},
		},
		{
			name: "when Prints comes first, gives another type, or no example prints",
			group: command.Define("zzprints", "Prints",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[struct{}, greetOut]("get").Short("X").
					Prints(greetOut{}).
					Example("").Prints("x").
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
				command.Method[struct{}, greetOut]("list").Short("X").Example("").
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
			),
			want: []string{
				"Prints comes before any Example; it gives the last Example its output.",
				`Prints gives the example "" a string, not a command_test.greetOut.`,
				"no Example has an output: add .Prints(sample) after one.",
			},
		},
		{
			name: "when Check or CheckFails comes before any Example",
			group: command.Define("zzcheck", "Check",
				command.Under(command.ParentDSL),
				command.Uses[localDeps](),
				command.Method[struct{}, greetOut]("get").Short("X").
					Check("zzcheck get", "", "name", "x").
					CheckFails("zzcheck get", "", "not found").
					Example("").Prints(greetOut{}).
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
			),
			want: []string{"Check comes before any Example; it gives the last Example its read."},
		},
		{
			name: "when a method has a handler and the group Uses no type",
			group: command.Define("zzhandler", "Handler",
				command.Under(command.ParentDSL),
				command.Method[struct{}, greetOut]("get").Short("X").Example("").Prints(greetOut{}).
					Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
						return greetOut{}, nil
					}),
			),
			want: []string{"the group Uses no type."},
		},
	}

	seen := map[string]bool{}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, p := range command.Validate(tc.group) {
				got = append(got, p.Message)
				seen[p.Rule] = true
				s.Equal(command.Checks.Fix(p.Rule), p.Fix)
				s.NotEmpty(p.Fix)
				s.Equal(p.Message+" Fix: "+p.Fix, p.String())
				s.Equal(tc.group.Path(), p.Group)
			}

			s.Equal(tc.want, got)
		})
	}

	// The rules of the output apply to the registered groups: a tag the
	// output does not know, and a method that answers nothing with no past
	// tense.
	out := command.Define("zzshape", "Output",
		command.Uses[localDeps](),
		command.Method[struct{}, greetOut]("list").Short("X").
			Handle(func(context.Context, localDeps, struct{}) (greetOut, error) {
				return greetOut{}, nil
			}),
		command.Method[struct{}, badTags]("get").Short("X").
			Handle(func(context.Context, localDeps, struct{}) (badTags, error) {
				return badTags{}, nil
			}),
		command.Method[struct{}, struct{}]("frob").Short("X").
			Handle(func(context.Context, localDeps, struct{}) (struct{}, error) {
				return struct{}{}, nil
			}),
	)
	command.AddCommands(out)
	var got []string
	for _, p := range command.ValidateOutput() {
		if p.Group != "zzshape" {
			continue
		}
		got = append(got, p.Message)
		seen[p.Rule] = true
		s.Equal(command.Checks.Fix(p.Rule), p.Fix)
	}
	s.Equal([]string{
		`badTags.Size has render:"nope", which the output does not know.`,
		`badTags.Name has render:"short=0", which the output does not know.`,
		"badTags.Name has an empty tag and is not a list.",
		"badTags.Name has a title tag: it goes on the field _ struct{}.",
		`badTags.Kind has table:"rows", which the output does not know.`,
		`badTags.Text has table:"blocks" and is not a list of objects.`,
		`badTags.Note has the tag key "lable", which nothing reads.`,
		`"frob" has no past tense.`,
	}, got)

	// Each check is a rule that Validate applies, and each rule has a
	// check: the cases above trigger every one.
	checked := make([]string, 0, len(command.Checks))
	for _, c := range command.Checks {
		checked = append(checked, c.Rule)
		s.NotEmpty(c.Requires)
	}
	triggered := make([]string, 0, len(seen))
	for r := range seen {
		triggered = append(triggered, r)
	}
	s.ElementsMatch(
		checked,
		triggered,
	)
}

func (s *ValidatePublicTestSuite) TestGlobalFlag() {
	tests := []struct {
		name string
		flag string
		want bool
	}{
		{name: "when the root command adds the flag", flag: "json", want: true},
		{name: "when the flag is its short letter", flag: "j", want: true},
		{name: "when a command adds the flag", flag: "target", want: false},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, command.GlobalFlag(tc.flag))
		})
	}
}

// TestRoot holds the root to its closed list: each word once, with a
// purpose, and DescribeRoot gives each command of the root its purpose.
func (s *ValidatePublicTestSuite) TestRoot() {
	seen := map[string]bool{}
	for _, r := range command.RootGroups {
		s.False(seen[r.Name])
		seen[r.Name] = true
		s.NotEmpty(r.Purpose)
		got, ok := command.Root(r.Name)
		s.True(ok)
		s.Equal(r, got)
	}
	_, ok := command.Root("token")
	s.False(ok)

	root := &cobra.Command{Use: "osapi"}
	version := &cobra.Command{Use: "version", Short: "x"}
	other := &cobra.Command{Use: "help", Short: "Help about any command"}
	root.AddCommand(version, other)
	command.DescribeRoot(root)
	want, _ := command.Root("version")
	s.Equal(want.Purpose, version.Short)
	s.Equal("Help about any command", other.Short)
}

// spanSecretIn records its secret on a span, which the secret rule refuses.
type spanSecretIn struct {
	Token secret.Value `json:"token" validate:"omitempty" doc:"The token" telemetry:"attr"`
}

// ValidatePublicTestSuite covers the checks the CLI owns and the behavior DSL
// asks of it (osapi #973, #981): which types a flag holds, and which
// output tags the output knows.

func (s *ValidatePublicTestSuite) TestFlaggable() {
	for t, want := range map[reflect.Type]bool{
		reflect.TypeFor[string]():            true,
		reflect.TypeFor[bool]():              true,
		reflect.TypeFor[int]():               true,
		reflect.TypeFor[[]string]():          true,
		reflect.TypeFor[map[string]string](): true,
		reflect.TypeFor[[]byte]():            true,
		reflect.TypeFor[command.Parent]():    true,
		reflect.TypeFor[int64]():             false,
		reflect.TypeFor[float64]():           false,
		reflect.TypeFor[[]int]():             false,
		// A struct of flags is a flag for each of its fields; a struct with
		// a field that no flag holds, a struct in it, or no field, is not.
		reflect.TypeFor[struct {
			Memory string `json:"memory"`
		}](): true,
		reflect.TypeFor[struct {
			Ratio float64 `json:"ratio"`
		}](): false,
		reflect.TypeFor[struct {
			Inner struct {
				Memory string `json:"memory"`
			} `json:"inner"`
		}](): false,
		reflect.TypeFor[struct{}](): false,
	} {
		s.Equal(want, command.Flaggable(t))
	}
}

func (s *ValidatePublicTestSuite) TestNamedString() {
	for t, want := range map[reflect.Type]bool{
		reflect.TypeFor[command.Parent](): true,
		reflect.TypeFor[string]():         false,
		reflect.TypeFor[secret.Value]():   false,
		reflect.TypeFor[int]():            false,
	} {
		s.Equal(want, command.NamedString(t))
	}
}

func (s *ValidatePublicTestSuite) TestTagProblems() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a render tag is not known, it is a problem",
			validateFunc: func() {
				type out struct {
					Size int `json:"size" render:"bytes"`
					Odd  int `json:"odd"  render:"furlongs"`
				}
				got := command.TagProblems(reflect.TypeFor[out]())
				s.Len(got, 1)
				s.Contains(got[0], `render:"furlongs"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ValidatePublicTestSuite) TestTagKeys() {
	tests := []struct {
		name string
		tag  reflect.StructTag
		want []string
	}{
		{
			name: "when the tag has keys, each in order",
			tag:  `json:"a" doc:"The \"a\""`,
			want: []string{"json", "doc"},
		},
		{
			name: "when the tag ends in a space, it stops there",
			tag:  `json:"a" `,
			want: []string{"json"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, command.TagKeys(tc.tag))
		})
	}
}

func (s *ValidatePublicTestSuite) TestCommandFlags() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the flags are the flag and short tags, the JSON names and the fields of the body",
			validateFunc: func() {
				type body struct {
					Reason string `json:"reason"`
				}
				type in struct {
					Hostname string `json:"hostname" flag:"target" short:"T"`
					MaxJobs  int    `json:"max_jobs"`
					Body     body   `                                        in:"body"`
					Hidden   string `json:"-"`
					Dashed   string `json:"-x"`
				}
				s.Equal(
					map[string]bool{
						"target":   true,
						"T":        true,
						"max-jobs": true,
						"reason":   true,
						"-x":       true,
					},
					command.InputFlags(reflect.TypeFor[in]()),
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestValidatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ValidatePublicTestSuite))
}

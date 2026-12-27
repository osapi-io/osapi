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

package commanddsl_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/commanddsl"
	"github.com/osapi-io/osapi/internal/guide/sdktypes"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

type widgetIn struct {
	_    struct{}
	Name string `json:"name" validate:"required" doc:"The widget" short:"n"`
}

type widgetOut struct {
	Name string `json:"name"`
}

func widgetGet(context.Context, struct{}, widgetIn) (widgetOut, error) {
	return widgetOut{}, nil
}

func widgetList(context.Context, struct{}, struct{}) ([]widgetOut, error) {
	return nil, nil
}

// apiGroup is a group of the endpoint or the behavior layer: its commands
// call the API.
type apiGroup struct {
	name string
}

func (g apiGroup) GroupName() string                                  { return g.name }
func (g apiGroup) GroupDoc() string                                   { return "Remote " + g.name }
func (g apiGroup) GroupNotes() string                                 { return "" }
func (g apiGroup) GroupLong() string                                  { return "" }
func (g apiGroup) SubDoc(string) string                               { return "" }
func (g apiGroup) CommandPath() []string                              { return []string{g.name} }
func (g apiGroup) CommandPermission(command.Command) types.Permission { return "" }
func (g apiGroup) Commands() []command.Command {
	return []command.Command{command.Method[struct{}, widgetOut]("get").Short("Get it")}
}

// The groups of the suite are defined here, and SetupSuite registers them,
// so that TearDownSuite can remove them and a second run, such as go test
// -count=2, registers them again.
var (
	widget = command.Define("zzwidget", "Widgets",
		command.Under(command.ParentDSL),
		command.Uses[struct{}](),
		command.Method[widgetIn, widgetOut]("get").Short("Get a widget").
			Example("--name a").Prints(widgetOut{}).Fails("no name", widgetIn{}).Handle(widgetGet),
		command.Method[struct{}, []widgetOut]("list").Short("List widgets").
			Example("").Prints([]widgetOut{}).Handle(widgetList),
	)
	root *cobra.Command

	// flat is a local group that is flat under parent: its command is
	// osapi <parent> <method>, and its command path is parent.
	flat = func(name string, parent command.Parent, method string) *command.LocalGroup {
		return command.Define(name, "Run it",
			command.Flat(),
			command.Under(parent),
			command.Uses[struct{}](),
			command.Method[struct{}, widgetOut](method).Short("Get it").Example("").
				Prints(widgetOut{}).
				Handle(func(context.Context, struct{}, struct{}) (widgetOut, error) { return widgetOut{}, nil }),
		)
	}

	// zzctl is the one local group with the command path controller, and
	// zznatsa and zznatsb share the command path nats.
	zzctl   = flat("zzctl", command.ParentController, "get")
	zznatsa = flat("zznatsa", command.ParentNATS, "get")
	zznatsb = flat("zznatsb", command.ParentNATS, "list")

	// zzroot is flat under the root, so its command, osapi version, has no
	// words before its method.
	zzroot = command.Define("zzroot", "Run it",
		command.Flat(),
		command.Uses[struct{}](),
		command.Method[struct{}, widgetOut]("version").Short("Get it").Example("").
			Prints(widgetOut{}).
			Handle(func(context.Context, struct{}, struct{}) (widgetOut, error) { return widgetOut{}, nil }),
	)

	// zzrun is flat under agent, so its command path is agent, the command
	// path of the group of the API agent too.
	zzrun = command.Define("zzrun", "Run it",
		command.Flat(),
		command.Under(command.ParentAgent),
		command.Uses[struct{}](),
		command.Method[struct{}, widgetOut]("get").Short("Get it").Example("").
			Prints(widgetOut{}).
			Handle(func(context.Context, struct{}, struct{}) (widgetOut, error) { return widgetOut{}, nil }),
	)

	// zzmore has a process, a method that says a state, and one under a Sub.
	zzmore = command.Define("zzmore", "More",
		command.Under(command.ParentDSL),
		command.Uses[struct{}](),
		command.SubDoc("keys", "The keys"),
		command.Process("start").Short("Start it").Flag("controller.api.port").
			Example("").Logs(command.LogLine{Level: slog.LevelInfo, Msg: "started"}).
			Setup(func(context.Context, struct{}) (command.Running, error) { return command.Running{}, nil }),
		command.Method[widgetIn, struct{}]("drain").Short("Drain it").Says("draining").
			Example("--name a").
			Fails("no name", widgetIn{}).NoAudit("a group of the test, which changes nothing").
			Handle(func(context.Context, struct{}, widgetIn) (struct{}, error) { return struct{}{}, nil }),
		command.Method[struct{}, widgetOut]("get").Sub("keys").Short("Get a key").Example("").
			Prints(widgetOut{}).
			Handle(func(context.Context, struct{}, struct{}) (widgetOut, error) { return widgetOut{}, nil }),
	)

	// apis are the groups of the endpoint or the behavior layer.
	apis = []apiGroup{{name: "zzremote"}, {name: "zzbehave"}, {name: "agent"}}
)

func (s *MethodsPublicTestSuite) SetupSuite() {
	root = &cobra.Command{Use: "osapi"}
	// zznatsb comes before zznatsa, so the refusal of the command path nats
	// names them in order only when find sorts them.
	for _, g := range []*command.LocalGroup{widget, zzctl, zznatsb, zznatsa, zzroot, zzrun, zzmore} {
		command.Register(g)
	}
	command.AddCommands(widget, &cobra.Command{Use: "get", Run: func(*cobra.Command, []string) {}},
		&cobra.Command{Use: "list", Run: func(*cobra.Command, []string) {}})
	// The local group with the command path agent adds its commands before
	// the group of the API agent, as when the init of agentcmd/gen runs
	// first.
	command.AddCommands(zzrun, &cobra.Command{Use: "get", Run: func(*cobra.Command, []string) {}})
	for _, g := range []*command.LocalGroup{zzctl, zznatsb, zznatsa} {
		use := g.Commands()[0].CommandName()
		command.AddCommands(g, &cobra.Command{Use: use, Run: func(*cobra.Command, []string) {}})
	}
	s.Require().NoError(command.AttachLocal(root, command.Deps{}))
	client := &cobra.Command{Use: "client"}
	root.AddCommand(client)
	for _, g := range apis {
		command.AddCommands(g, &cobra.Command{Use: "get", Run: func(*cobra.Command, []string) {}})
	}
	s.Require().NoError(command.Attach(client, command.Deps{}))
	root.AddCommand(
		&cobra.Command{Use: "hand", Run: func(*cobra.Command, []string) {}},
		&cobra.Command{Use: "hidden", Hidden: true, Run: func(*cobra.Command, []string) {}},
		&cobra.Command{Use: "help", Run: func(*cobra.Command, []string) {}},
	)
}

// TearDownSuite removes each group that SetupSuite registered.
func (s *MethodsPublicTestSuite) TearDownSuite() {
	for _, g := range []*command.LocalGroup{widget, zzctl, zznatsb, zznatsa, zzroot, zzrun, zzmore} {
		command.Unregister(g)
	}
	for _, g := range apis {
		command.Unregister(g)
	}
}

func (s *MethodsPublicTestSuite) deps() commanddsl.Deps {
	return commanddsl.Deps{
		Root:       root,
		IsBehavior: func(name string) bool { return name == "zzbehave" },
	}
}

func (s *MethodsPublicTestSuite) TestMethodGet() {
	tests := []struct {
		name         string
		in           commanddsl.MethodInput
		validateFunc func(commanddsl.MethodOutput, error)
	}{
		{
			name: "when the method has flags, each has its check, with the output and examples",
			in:   commanddsl.MethodInput{Name: "dsl zzwidget", Method: "get"},
			validateFunc: func(got commanddsl.MethodOutput, err error) {
				s.Require().NoError(err)
				s.Equal("osapi dsl zzwidget get", got.Command)
				s.Equal("Get a widget", got.Doc)
				s.Equal("--name", got.Flags[0].Flag)
				s.Equal("required", got.Flags[0].Validate)
				s.Equal("widgetOut", got.OutputType)
				s.Equal("name", got.Results[0].Field)
				s.Equal([]commanddsl.Example{{Flags: "--name a"}}, got.Examples)
				s.Equal([]string{"no name"}, got.Refuses)
				s.NotNil(got.Output)
			},
		},
		{
			name: "when a flag is a named type of a closed set, its type is string",
			in:   commanddsl.MethodInput{Name: "dsl command", Method: "create"},
			validateFunc: func(got commanddsl.MethodOutput, err error) {
				s.Require().NoError(err)
				s.Equal("--under", got.Flags[2].Flag)
				s.Equal("string", got.Flags[2].Type)
			},
		},
		{
			name: "when the method is a process, it has its config keys and no output",
			in:   commanddsl.MethodInput{Name: "dsl zzmore", Method: "start"},
			validateFunc: func(got commanddsl.MethodOutput, err error) {
				s.Require().NoError(err)
				s.True(got.Process)
				s.Equal([]string{"controller.api.port"}, got.ConfigKeys)
				s.Empty(got.OutputType)
				s.Equal([]commanddsl.Flag{}, got.Flags)
			},
		},
		{
			name: "when the method says a state, and is under a Sub, both show",
			in:   commanddsl.MethodInput{Name: "dsl zzmore", Method: "keys get"},
			validateFunc: func(got commanddsl.MethodOutput, err error) {
				s.Require().NoError(err)
				s.Equal("osapi dsl zzmore keys get", got.Command)
			},
		},
		{
			name: "when the method says a state, it is its line",
			in:   commanddsl.MethodInput{Name: "dsl zzmore", Method: "drain"},
			validateFunc: func(got commanddsl.MethodOutput, err error) {
				s.Require().NoError(err)
				s.Equal("draining", got.Says)
			},
		},
		{
			name: "when the group calls the API, it points at its own method get",
			in:   commanddsl.MethodInput{Name: "zzremote", Method: "get"},
			validateFunc: func(_ commanddsl.MethodOutput, err error) {
				s.ErrorContains(err, "osapi dsl endpoint method get")
			},
		},
		{
			name: "when the group has no such method, it says how to list them",
			in:   commanddsl.MethodInput{Name: "dsl zzwidget", Method: "nope"},
			validateFunc: func(_ commanddsl.MethodOutput, err error) {
				s.ErrorContains(err, "osapi dsl command get --name dsl zzwidget")
			},
		},
		{
			name: "when there is no such group, it says how to list them",
			in:   commanddsl.MethodInput{Name: "nope", Method: "get"},
			validateFunc: func(_ commanddsl.MethodOutput, err error) {
				s.ErrorContains(err, "osapi dsl command list")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(commanddsl.MethodGet(context.Background(), s.deps(), tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	got, err := commanddsl.List(context.Background(), s.deps(), commanddsl.ListInput{})
	s.Require().NoError(err)

	layers := map[string]string{}
	for _, it := range got.Items {
		layers[it.Command] = it.Layer
	}
	s.Equal(commanddsl.LayerCommand, layers["osapi dsl zzwidget get"])
	s.Equal(commanddsl.LayerEndpoint, layers["osapi client zzremote get"])
	s.Equal(commanddsl.LayerBehavior, layers["osapi client zzbehave get"])
	s.Equal(commanddsl.LayerHandWritten, layers["osapi hand"])
	s.NotContains(layers, "osapi hidden")
	s.NotContains(layers, "osapi help")
	s.Equal(6, got.Command)
	s.Equal(2, got.Endpoint)
	s.Equal(1, got.Behavior)
	s.Equal(1, got.HandWritten)
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		in           commanddsl.GetInput
		validateFunc func(commanddsl.GetOutput, error)
	}{
		{
			name: "when the group is local, each command has its flags and refusals",
			in:   commanddsl.GetInput{Name: "dsl zzwidget"},
			validateFunc: func(got commanddsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal("dsl zzwidget", got.Name)
				s.Require().Len(got.Commands, 2)
				s.Equal("osapi dsl zzwidget get", got.Commands[0].Command)
				s.Equal([]string{"no name"}, got.Commands[0].Fails)
				s.Equal([]commanddsl.Flag{
					{
						Flag:     "--name",
						Short:    "n",
						Type:     "string",
						Validate: "required",
						Doc:      "The widget",
					},
				}, got.Commands[0].Flags)
			},
		},
		{
			name: "when the group calls the API, its commands are under osapi client",
			in:   commanddsl.GetInput{Name: "zzremote"},
			validateFunc: func(got commanddsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal("osapi client zzremote get", got.Commands[0].Command)
				s.Empty(got.Commands[0].Flags)
			},
		},
		{
			name: "when a flat local group has the command path of a group of the API, the name is the group of the API",
			in:   commanddsl.GetInput{Name: "agent"},
			validateFunc: func(got commanddsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal("Remote agent", got.Doc)
				s.Equal("osapi client agent get", got.Commands[0].Command)
			},
		},
		{
			name: "when one flat local group has the command path, the name is that group",
			in:   commanddsl.GetInput{Name: "controller"},
			validateFunc: func(got commanddsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal("controller zzctl", got.Name)
			},
		},
		{
			name: "when two flat local groups have the command path, it names each path",
			in:   commanddsl.GetInput{Name: "nats"},
			validateFunc: func(_ commanddsl.GetOutput, err error) {
				s.EqualError(err, `"nats" is the command path of 2 local groups: `+
					"give the name of one: nats zznatsa, nats zznatsb")
			},
		},
		{
			name: "when no group has the name, it says to list them, and names each group of the root",
			in:   commanddsl.GetInput{Name: "nosuch"},
			validateFunc: func(_ commanddsl.GetOutput, err error) {
				s.EqualError(err, `no group named "nosuch": give the words of a command of `+
					"osapi dsl command list before its method, with no osapi client, or, for a "+
					"command of the root, the name of its group: zzroot")
			},
		},
		{
			name: "when the group is at the root, the name of the group finds it",
			in:   commanddsl.GetInput{Name: "zzroot"},
			validateFunc: func(got commanddsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal("osapi version", got.Commands[0].Command)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(commanddsl.Get(context.Background(), s.deps(), tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestCreate() {
	dir := s.T().TempDir()
	s.Require().NoError(os.WriteFile(filepath.Join(dir, "go.mod"),
		[]byte("module github.com/osapi-io/osapi\n\ngo 1.25\n"), 0o644))
	all := filepath.Join(dir, "internal", "cli", "commands", "all")
	s.Require().NoError(os.MkdirAll(all, 0o755))
	s.Require().NoError(os.WriteFile(filepath.Join(all, "all.go"),
		[]byte("// Package all registers every local group.\npackage all\n\nimport (\n)\n"), 0o644))
	d := s.deps()
	d.Dir = dir

	tests := []struct {
		name         string
		in           commanddsl.CreateInput
		validateFunc func(commanddsl.CreateOutput, error)
	}{
		{
			name: "when the group is under controller, the last step names it in a user skill",
			in:   commanddsl.CreateInput{Name: "gizmo", Description: "Gizmos", Under: "controller"},
			validateFunc: func(got commanddsl.CreateOutput, err error) {
				s.Require().NoError(err)
				s.Equal("gizmo", got.Name)
				s.NotEmpty(got.Files)
				s.Contains(got.Next,
					commanddsl.Step{Command: "go test ./internal/cli/commands/gizmo/..."})
				s.Equal("name osapi controller gizmo in a reference of osapi-operations or osapi, "+
					"under internal/skills/resources/skills, then go test ./cmd/",
					got.Next[len(got.Next)-1].Command)
			},
		},
		{
			name: "when the group is under dsl, no user skill names it",
			in:   commanddsl.CreateInput{Name: "gadget", Description: "Gadgets", Under: "dsl"},
			validateFunc: func(got commanddsl.CreateOutput, err error) {
				s.Require().NoError(err)
				s.Equal("mise exec -- just cli-docs-generate", got.Next[len(got.Next)-1].Command)
			},
		},
		{
			name: "when the name is not valid, it is the error",
			in:   commanddsl.CreateInput{Name: "Bad", Description: "x", Under: "controller"},
			validateFunc: func(_ commanddsl.CreateOutput, err error) {
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(commanddsl.Create(context.Background(), d, tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestSpec() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it is the sections of a command",
			validateFunc: func() {
				got, err := commanddsl.Spec(context.Background(), s.deps(), commanddsl.SpecInput{})
				s.Require().NoError(err)
				s.Equal(
					sdktypes.Append(command.Spec).Sections(),
					got.Kinds,
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestValidate() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when each group keeps the rules, it is valid",
			validateFunc: func() {
				got, err := commanddsl.Validate(
					context.Background(),
					s.deps(),
					commanddsl.ValidateInput{},
				)
				s.Require().NoError(err)
				s.True(got.Valid)
				s.Positive(got.Local)
			},
		},
		{
			name: "when a group breaks a rule, it fails with the problems and the fix of the rule",
			validateFunc: func() {
				broken := command.Register(
					command.Define("zzbroken", "Broken", command.Uses[struct{}](),
						command.Method[struct{}, widgetOut]("frob").Short("X").
							Handle(func(context.Context, struct{}, struct{}) (widgetOut, error) {
								return widgetOut{}, nil
							})),
				)
				defer command.Unregister(broken)
				got, err := commanddsl.Validate(
					context.Background(),
					s.deps(),
					commanddsl.ValidateInput{},
				)
				s.ErrorIs(err, command.FailedError{})
				s.False(got.Valid)
				s.NotEmpty(got.Problems)
				s.Contains(got.Fixes, command.RuleVerb)
			},
		},
		{
			// A method whose output has no schema breaks a rule, and method get
			// says so too.
			name: "when the output of a method has no schema, method get says so",
			validateFunc: func() {
				badOut := command.Register(
					command.Define("zzbadout", "Bad output", command.Uses[struct{}](),
						command.Method[struct{}, chan int]("list").Short("List them")),
				)
				defer command.Unregister(badOut)
				_, err := commanddsl.MethodGet(context.Background(), s.deps(),
					commanddsl.MethodInput{Name: "zzbadout", Method: "list"})
				s.ErrorContains(err, "zzbadout list output")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

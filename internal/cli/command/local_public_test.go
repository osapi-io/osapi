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
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/settings"
	"github.com/osapi-io/osapi/internal/validation/rule"
	"github.com/osapi-io/osapi/internal/wiring"
)

// localDeps is what the methods of a test group use.

// tone is how to greet, a closed set for the enum rule.
type tone string

func (tone) Values() []tone { return []tone{"dry", "warm"} }

func (v tone) Valid() bool { return v == "dry" || v == "warm" }

type localDeps struct {
	Prefix string
}

// greetIn is the input of greet: each field is a flag.
type greetIn struct {
	Name  string   `json:"name"  validate:"required,max=5"         doc:"Who to greet"`
	Tone  tone     `json:"tone"  validate:"omitempty,enum"         doc:"How to greet"`
	Tags  []string `json:"tags"  validate:"omitempty,dive,zzlocal" doc:"Tags of the greeting"`
	Inner inner    `json:"inner"`
}

// inner is a struct that no flag holds: a float has no flag.
type inner struct {
	Code  string  `json:"code"            validate:"omitempty,len=2"`
	Ratio float64 `json:"ratio,omitempty"`
}

type greetOut struct {
	Text string `json:"text"`
}

// badOut is an output that JSON cannot encode.
type badOut struct {
	C chan int `json:"c"`
}

func greet(
	_ context.Context,
	d localDeps,
	in greetIn,
) (greetOut, error) {
	if in.Name == "fail" {
		return greetOut{}, errors.New("greet failed")
	}
	if in.Name == "bad" {
		return greetOut{Text: d.Prefix + in.Name}, command.Fail()
	}

	return greetOut{Text: d.Prefix + in.Name}, nil
}

func greetBad(
	_ context.Context,
	_ localDeps,
	_ greetIn,
) (badOut, error) {
	return badOut{}, nil
}

func greetEmpty(
	_ context.Context,
	_ struct{},
	in greetIn,
) (greetOut, error) {
	return greetOut{Text: in.Name}, nil
}

func greetInt(
	_ context.Context,
	n int,
	in greetIn,
) (greetOut, error) {
	return greetOut{Text: strings.Repeat(in.Name, n+1)}, nil
}

type LocalPublicTestSuite struct {
	suite.Suite
}

// SetupTest gives the registries their first state, so that the tests can
// run again in one process.
func (s *LocalPublicTestSuite) SetupTest() {
	command.ResetRegistry()
}

func (s *LocalPublicTestSuite) SetupSuite() {
	rule.Declare(rule.Custom{
		Tag:     "zzlocal",
		Check:   func(v string) bool { return v != "bad" },
		Schema:  rule.None,
		Message: "is not a good tag",
	})
}

func (s *LocalPublicTestSuite) TestParentValues() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the values are the known parents",
			validateFunc: func() {
				s.Equal(command.KnownParents(), command.ParentAgent.Values())
			},
		},
		{
			name:         "when the parent is known, it is valid",
			validateFunc: func() { s.True(command.ParentNATS.Valid()) },
		},
		{
			name:         "when the parent is not known, it is not valid",
			validateFunc: func() { s.False(command.Parent("node").Valid()) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *LocalPublicTestSuite) TestDefine() {
	m := command.Method[greetIn, greetOut]("get").
		Short("Greet someone").
		Long("It greets.").
		Deprecated("removed in v0.6.0; use osapi zzparent hello").
		Example("--name ann", "Greet Ann").
		Sub("hello").
		Fails("no name", greetIn{}).
		Handle(greet)
	g := command.Define("zzdefine", "Greetings",
		command.Uses[localDeps](),
		command.Under("zzparent", "zzchild"),
		m,
	)

	s.Equal("zzdefine", g.GroupName())
	s.Equal("Greetings", g.GroupDoc())
	s.Empty(g.GroupNotes())
	s.Empty(g.GroupLong())
	s.Empty(g.SubDoc("roles"))
	documented := command.Define("zzdoc", "Doc",
		command.Long("More."),
		command.SubDoc("roles", "Read the roles"),
		command.SubDoc("keys", "Read the keys"),
	)
	s.Equal("Read the roles", documented.SubDoc("roles"))
	s.Equal("More.", documented.GroupLong())
	s.Equal("Read the keys", documented.SubDoc("keys"))
	s.Equal([]string{"zzparent", "zzchild", "zzdefine"}, g.CommandPath())
	s.Equal(
		[]command.Parent{"zzparent", "zzchild"},
		g.Parents,
	)
	s.Equal(reflect.TypeFor[localDeps](), g.Deps)
	s.Equal([]command.Command{m}, g.Commands())
	s.Empty(g.CommandPermission(m))
	s.Same(m, g.Method("hello get"))
	s.Nil(g.Method("get"))
	s.Nil(g.Method("nosuch"))

	s.Equal("hello get", m.MethodName())
	s.Equal("removed in v0.6.0; use osapi zzparent hello", m.CommandDeprecated())
	s.Equal("get", m.CommandName())
	s.Equal(reflect.TypeFor[greetIn](), m.Input())
	s.Equal("hello", m.SubPath())
	s.Equal("Greet someone", m.CommandShort())
	s.Equal("It greets.", m.CommandLong())
	s.Equal([]command.Example{{Flags: "--name ann", Doc: "Greet Ann"}}, m.Examples())
	s.Empty(m.PageNotes())
	s.Empty(m.PageResult())
	s.Equal([]command.Refusal{{Doc: "no name", Input: greetIn{}}}, m.Refusals())
	s.NotNil(m.Handler())
}

func (s *LocalPublicTestSuite) TestConfig() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the section is a setting of its group, with its defaults",
			validateFunc: func() {
				type section struct{ Port int }
				g := command.Register(
					command.Define("zzowner", "O", command.Config("zzsection", section{Port: 1})),
				)
				defer command.Unregister(g)

				got, ok := settings.Of("zzsection")
				s.Require().True(ok)
				s.Equal("zzowner", got.By)
				s.Equal(section{Port: 1}, got.Defaults)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *LocalPublicTestSuite) TestRegistry() {
	const pkg = "github.com/osapi-io/osapi/internal/cli/command_test"
	a := command.Register(command.Define("zzregb", "B"))
	b := command.Register(command.Define("zzrega", "A", command.Under("zzup")))

	s.Same(a, command.Lookup("zzregb"))
	s.Same(b, command.Lookup("zzup zzrega"))
	s.Nil(command.Lookup("zzrega"))
	all := command.All()
	ia, ib := -1, -1
	for i, g := range all {
		switch g {
		case a:
			ia = i
		case b:
			ib = i
		}
	}
	s.Less(ia, ib)
	// Two flat groups under one parent have one command path: their path
	// orders them.
	y := command.Register(command.Define("zzflaty", "Y", command.Flat(), command.Under("zzflat")))
	x := command.Register(command.Define("zzflatx", "X", command.Flat(), command.Under("zzflat")))
	ix, iy := -1, -1
	for i, g := range command.All() {
		switch g {
		case x:
			ix = i
		case y:
			iy = i
		}
	}
	s.Less(ix, iy)
	s.Require().NoError(wiring.Take())
	command.Register(command.Define("zzregb", "B again"))
	s.EqualError(
		wiring.Take(),
		`command group "zzregb" is registered by `+pkg+" and again by "+pkg+": rename one of them",
	)
}

func (s *LocalPublicTestSuite) TestUnregister() {
	// names are the names of the groups whose commands AddCommands added.
	names := func() []string {
		groups := command.Groups()
		out := make([]string, 0, len(groups))
		for _, g := range groups {
			out = append(out, g.GroupName())
		}

		return out
	}
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the group is local, it and its commands are gone",
			validateFunc: func() {
				g := command.Register(command.Define("zzunlocal", "U"))
				command.AddCommands(g, &cobra.Command{Use: "get"})
				command.Unregister(g)
				s.Nil(command.Lookup("zzunlocal"))
				s.NotContains(names(), "zzunlocal")
			},
		},
		{
			name: "when the group calls the API, its commands are gone",
			validateFunc: func() {
				command.AddCommands(group{name: "zzunapi"}, &cobra.Command{Use: "get"})
				command.Unregister(group{name: "zzunapi"})
				s.NotContains(names(), "zzunapi")
			},
		},
		{
			name: "when the group owns a config section, the section is free again",
			validateFunc: func() {
				g := command.Register(
					command.Define("zzunconfig", "C", command.Config("zzunsection", struct{}{})),
				)
				command.Unregister(g)
				_, ok := settings.Of("zzunsection")
				s.False(ok)
			},
		},
		{
			name: "when a different group has its path, that group stays",
			validateFunc: func() {
				kept := command.Register(command.Define("zzunkept", "K"))
				command.Unregister(command.Define("zzunkept", "Another"))
				s.Same(kept, command.Lookup("zzunkept"))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *LocalPublicTestSuite) TestProvide() {
	g := command.Define("zzprovide", "Provided", command.Uses[localDeps]())

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the provider gives a different type, it is a wiring error",
			validateFunc: func() {
				command.Provide(g, func() int { return 1 })
				s.EqualError(
					wiring.Take(),
					"command: zzprovide uses command_test.localDeps, and Provide gives int",
				)
			},
		},
		{
			name: "when the provider gives the type of the group, it is no error",
			validateFunc: func() {
				command.Provide(g, func() localDeps { return localDeps{} })
				s.NoError(wiring.Take())
			},
		},
	}

	for _, tc := range tests {
		s.Require().NoError(wiring.Take())
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *LocalPublicTestSuite) TestRun() {
	var printed string
	s.Require().NoError(command.AttachLocal(&cobra.Command{Use: "osapi"}, command.Deps{
		JSON:      func() bool { return false },
		PrintJSON: func(body []byte) { printed = string(body) },
	}))

	provided := command.Define("zzrun", "Run",
		command.Uses[localDeps](),
		command.Method[greetIn, greetOut]("get").Handle(greet),
		command.Method[greetIn, badOut]("bad").Handle(greetBad),
	)
	command.Provide(provided, func() localDeps { return localDeps{Prefix: "hi "} })
	notGiven := command.Define("zzrun", "Run",
		command.Uses[localDeps](),
		command.Method[greetIn, greetOut]("get").Handle(greet),
	)
	empty := command.Define("zzrun", "Run",
		command.Uses[struct{}](),
		command.Method[greetIn, greetOut]("get").Handle(greetEmpty),
	)
	notStruct := command.Define("zzrun", "Run",
		command.Uses[int](),
		command.Method[greetIn, greetOut]("get").Handle(greetInt),
	)
	noUses := command.Define("zzrun", "Run",
		command.Method[greetIn, greetOut]("get").Handle(greetEmpty),
	)
	secretGroup := command.Define("zzrun", "Run",
		command.Uses[struct{}](),
		command.Method[secretIn, greetOut]("get").
			Handle(func(context.Context, struct{}, secretIn) (greetOut, error) {
				return greetOut{}, nil
			}),
	)

	tests := []struct {
		name    string
		group   *command.LocalGroup
		method  string
		in      any
		ctx     context.Context
		want    string
		wantErr string
		usage   bool
		// check, when set, is the whole check of the row.
		check func()
	}{
		{
			name:   "when the input is valid, the output prints",
			group:  provided,
			method: "get",
			in:     greetIn{Name: "ann"},
			want:   `{"text":"hi ann"}`,
		},
		{
			name:   "when the command has a context, the handler gets it",
			group:  provided,
			method: "get",
			in:     greetIn{Name: "bob"},
			ctx:    context.Background(),
			want:   `{"text":"hi bob"}`,
		},
		{
			name:   "when the Deps has no field, its zero value is given",
			group:  empty,
			method: "get",
			in:     greetIn{Name: "cy"},
			want:   `{"text":"cy"}`,
		},
		{
			name:   "when the Deps is not a struct, its zero value is given",
			group:  notStruct,
			method: "get",
			in:     greetIn{Name: "cy"},
			want:   `{"text":"cy"}`,
		},
		{
			name:    "when a secret is a reference, no vault resolves it",
			group:   secretGroup,
			method:  "get",
			in:      secretIn{Token: "secret://default/token"},
			wantErr: `secret://default/token: the vault "default" does not exist`,
		},
		{
			name:    "when the method is not in the group",
			group:   provided,
			method:  "nosuch",
			in:      greetIn{Name: "ann"},
			wantErr: "the zzrun group has no method nosuch",
		},
		{
			name:    "when a required flag is empty, it is a usage error",
			group:   provided,
			method:  "get",
			in:      greetIn{},
			wantErr: "--name is required",
			usage:   true,
		},
		{
			name:    "when a value is not one of a list, it says the list",
			group:   provided,
			method:  "get",
			in:      greetIn{Name: "ann", Tone: "loud"},
			wantErr: `--tone: "loud" is not one of dry, warm`,
			usage:   true,
		},
		{
			name:    "when a value breaks a custom rule, it has the rule's message",
			group:   provided,
			method:  "get",
			in:      greetIn{Name: "ann", Tags: []string{"ok", "bad"}},
			wantErr: `--tags: "bad" is not a good tag`,
			usage:   true,
		},
		{
			name:    "when values break two rules, it names both",
			group:   provided,
			method:  "get",
			in:      greetIn{Name: "annabel", Inner: inner{Code: "x"}},
			wantErr: `--name: "annabel" breaks max=5; --Inner.Code: "x" breaks len=2`,
			usage:   true,
		},
		{
			name:    "when the input is not a struct, it is an error",
			group:   provided,
			method:  "get",
			in:      "ann",
			wantErr: "validator: (nil string)",
		},
		{
			name:    "when the Deps has fields and nothing gives it",
			group:   notGiven,
			method:  "get",
			in:      greetIn{Name: "ann"},
			wantErr: "the zzrun group's command_test.localDeps is not given",
		},
		{
			name:    "when the group Uses no type",
			group:   noUses,
			method:  "get",
			in:      greetIn{Name: "ann"},
			wantErr: "the zzrun group Uses no type",
		},
		{
			name:    "when the handler fails, its error is the command's",
			group:   provided,
			method:  "get",
			in:      greetIn{Name: "fail"},
			wantErr: "greet failed",
		},
		{
			name:    "when the handler fails its output, the output prints and the command fails",
			group:   provided,
			method:  "get",
			in:      greetIn{Name: "bad"},
			want:    `{"text":"hi bad"}`,
			wantErr: "the command failed: its output says why",
		},
		{
			name:    "when the output does not encode",
			group:   provided,
			method:  "bad",
			in:      greetIn{Name: "ann"},
			wantErr: "encode zzrun bad",
		},
		{
			name: "when a method declares Audits, the handler gets an Audit and its actions are checked",
			check: func() {
				s.Require().NoError(command.AttachLocal(&cobra.Command{Use: "osapi"}, command.Deps{
					JSON:      func() bool { return false },
					PrintJSON: func([]byte) {},
				}))
				var written []string
				record := func(_ context.Context, e audit.Entry) error {
					written = append(written, e.Action)

					return nil
				}
				recording := func(_ context.Context, d auditDeps, in greetIn) (greetOut, error) {
					audit.RecordLocal(context.Background(), d.Audit, in.Name, "", "")

					return greetOut{Text: in.Name}, nil
				}
				audited := command.Define("zzaudit", "Audit",
					command.Uses[auditDeps](),
					command.Method[greetIn, greetOut]("create").Audits("a.mk").Handle(recording),
				)
				command.Provide(audited, func() auditDeps { return auditDeps{Audit: record} })
				unset := command.Define("zzaudit", "Audit",
					command.Uses[auditDeps](),
					command.Method[greetIn, greetOut]("create").Audits("a.mk").Handle(recording),
				)
				command.Provide(unset, func() auditDeps { return auditDeps{} })
				noField := command.Define("zzaudit", "Audit",
					command.Uses[localDeps](),
					command.Method[greetIn, greetOut]("create").Audits("a.mk").Handle(greet),
				)
				command.Provide(noField, func() localDeps { return localDeps{} })
				plain := command.Define(
					"zzaudit",
					"Audit",
					command.Uses[localDeps](),
					command.Method[greetIn, greetOut](
						"create",
					).NoAudit("changes nothing that osapi keeps").
						Handle(greet),
				)
				command.Provide(plain, func() localDeps { return localDeps{} })
				other := command.Define("zzaudit", "Audit",
					command.Uses[otherAuditDeps](),
					command.Method[greetIn, greetOut]("create").
						Handle(func(_ context.Context, d otherAuditDeps, in greetIn) (greetOut, error) {
							return greetOut{}, d.Audit(in.Name)
						}),
				)
				command.Provide(other, func() otherAuditDeps {
					return otherAuditDeps{Audit: func(string) error { return nil }}
				})

				tests := []struct {
					name        string
					group       *command.LocalGroup
					in          greetIn
					wantErr     string
					wantWritten []string
				}{
					{
						name:        "when the handler records a declared action, it is written",
						group:       audited,
						in:          greetIn{Name: "a.mk"},
						wantWritten: []string{"a.mk"},
					},
					{
						name:        "when the handler records an undeclared action, it is written and the command fails",
						group:       audited,
						in:          greetIn{Name: "a.rm"},
						wantErr:     "zzaudit create recorded the audit action a.rm, which it does not declare",
						wantWritten: []string{"a.rm"},
					},
					{
						name:    "when the method declares Audits and the Audit field is nil, the command fails",
						group:   unset,
						in:      greetIn{Name: "a.mk"},
						wantErr: "zzaudit create: the method declares Audits, and its Deps has no Audit recorder",
					},
					{
						name:    "when the method declares Audits and the Deps has no Audit field, the command fails",
						group:   noField,
						in:      greetIn{Name: "a.mk"},
						wantErr: "zzaudit create: the method declares Audits, and its Deps has no Audit recorder",
					},
					{
						name:  "when the method declares no Audits and the Deps has no Audit field, it runs",
						group: plain,
						in:    greetIn{Name: "a.mk"},
					},
					{
						name:  "when the Audit field is not a recorder, it is not checked",
						group: other,
						in:    greetIn{Name: "a.rm"},
					},
				}

				for _, tc := range tests {
					s.Run(tc.name, func() {
						written = nil

						err := command.Run(&cobra.Command{}, tc.group, "create", tc.in)

						if tc.wantErr != "" {
							s.Require().Error(err)
							s.Contains(err.Error(), tc.wantErr)
						} else {
							s.Require().NoError(err)
						}
						s.Equal(tc.wantWritten, written)
					})
				}
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.check != nil {
				tc.check()

				return
			}
			printed = ""
			cmd := &cobra.Command{}
			if tc.ctx != nil {
				cmd.SetContext(tc.ctx)
			}

			err := command.Run(cmd, tc.group, tc.method, tc.in)

			if tc.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tc.wantErr)
				var ue *command.UsageError
				s.Equal(tc.usage, errors.As(err, &ue))
				s.Equal(tc.want, printed)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, printed)
		})
	}
}

// auditDeps has an Audit field, as the Deps of a group that audits has.
type auditDeps struct {
	Audit func(ctx context.Context, e audit.Entry) error
}

// otherAuditDeps has an Audit field that is not an audit.Recorder.
type otherAuditDeps struct {
	Audit func(action string) error
}

// TestAudits: Audits and NoAudit set what a method declares, and IsRead
// is true only for a read verb.
func (s *LocalPublicTestSuite) TestAudits() {
	m := command.Method[greetIn, greetOut]("rotate").Audits("a.rotate", "a.next")
	s.Equal([]string{"a.rotate", "a.next"}, m.AuditActions())
	s.Empty(m.Unaudited())
	s.False(m.IsRead())

	n := command.Method[greetIn, greetOut]("get").NoAudit("a reason")
	s.Equal("a reason", n.Unaudited())
	s.Empty(n.AuditActions())
	s.True(n.IsRead())
}

func (s *LocalPublicTestSuite) TestCheck() {
	tests := []struct {
		name    string
		in      greetIn
		wantErr string
	}{
		{name: "when each required flag is set, it passes", in: greetIn{Name: "ann"}},
		{name: "when a required flag is missing, it names the flag", wantErr: "--name is required"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := command.Check(context.Background(), tc.in)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *LocalPublicTestSuite) TestReadBack() {
	m := command.Method[struct{}, greetOut]("set").
		Example("--name ann").
		Check("greet get", "--name ann", "name", "ann", "count", command.OneOf(1, 2)).
		CheckFails("greet get", "--name bob", "not found").
		Example("--name bob").
		NoCheck("a reason that is long enough to say why no read shows it")
	s.Equal([]command.ReadBack{
		{Command: "greet get", Flags: "--name ann", Fields: []command.Field{
			{Path: "name", Want: "ann"}, {Path: "count", Want: command.Choice{1, 2}},
		}},
		{Command: "greet get", Flags: "--name bob", Fails: "not found"},
	}, m.Examples()[0].Checks)
	s.Empty(m.Examples()[1].Checks)
	s.Equal("a reason that is long enough to say why no read shows it", m.Unchecked())

	tests := []struct {
		name  string
		pairs []any
		want  []command.Field
		err   string
	}{
		{
			name:  "an odd count leaves the last path out",
			pairs: []any{"name", "ann", "count"},
			want:  []command.Field{{Path: "name", Want: "ann"}},
			err:   "command.Fields: an odd count of paths and wants",
		},
		{
			name:  "a path that is not a string leaves its pair out",
			pairs: []any{1, "x", "name", "ann"},
			want:  []command.Field{{Path: "name", Want: "ann"}},
			err:   "command.Fields: path 1 is not a string",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().NoError(wiring.Take())
			s.Equal(tt.want, command.Fields(tt.pairs...))
			s.EqualError(wiring.Take(), tt.err)
		})
	}
	s.False(command.WithCheck(nil, command.ReadBack{}))
}

func (s *LocalPublicTestSuite) TestFlagName() {
	type in struct {
		SigningKey string `json:"signing_key,omitempty"`
		Plain      string
		Hidden     string `json:"-"`
	}
	tests := []struct {
		name         string
		field        string
		validateFunc func(got string)
	}{
		{
			name:         "when the json name has an underscore, it is a dash",
			field:        "SigningKey",
			validateFunc: func(got string) { s.Equal("signing-key", got) },
		},
		{
			name:         "when the field has no json name, it is the Go name",
			field:        "Plain",
			validateFunc: func(got string) { s.Equal("Plain", got) },
		},
		{
			name:         "when JSON leaves the field out, it has no flag",
			field:        "Hidden",
			validateFunc: func(got string) { s.Empty(got) },
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			f, _ := reflect.TypeFor[in]().FieldByName(tt.field)
			tt.validateFunc(command.FlagName(f))
		})
	}
}

func TestLocalPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LocalPublicTestSuite))
}

// secretIn is an input with a secret, which a command resolves itself.
type secretIn struct {
	Token secret.Value `json:"token" validate:"omitempty" doc:"The token"`
}

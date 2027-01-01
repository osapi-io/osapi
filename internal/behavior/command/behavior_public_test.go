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
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/command"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/cli"
	clicommand "github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/reference"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type provider struct{}

type input struct {
	Key     string   `json:"key"   validate:"required" doc:"The key"`
	Force   bool     `json:"force"                     doc:"Force it"`
	Count   int      `json:"count"`
	Ratio   float32  `json:"ratio"`
	Tags    []string `json:"tags"`
	Big     int64    `json:"big"`
	NoJSON  string
	Skipped string `json:"-"`
}

type entry struct {
	Key   string  `json:"key"`
	Size  int     `json:"size"  render:"bytes"`
	Age   int     `json:"age"   render:"age"`
	Ratio float64 `json:"ratio"`
	Note  string  `json:"note"  render:"-"`
	Extra string  `json:"extra"`
}

type result struct {
	Key     string `json:"key"`
	Changed bool   `json:"changed"`
}

func read(_ context.Context, _ provider, _ input) ([]entry, error)     { return nil, nil }
func write(_ context.Context, _ provider, _ input) (result, error)     { return result{}, nil }
func writeEntry(_ context.Context, _ provider, _ input) (entry, error) { return entry{}, nil }
func readText(_ context.Context, _ provider, _ input) (string, error)  { return "", nil }

type BehaviorcmdPublicTestSuite struct {
	suite.Suite
}

// streamIn is the input of an upload: its SHA-256 is the client's.
type streamIn struct {
	Name   string    `json:"name"   doc:"The name"`
	Sha256 string    `json:"sha256" doc:"The SHA-256" in:"query"`
	File   io.Reader `json:"file"                     in:"body"`
}

// stepSetIn has a field that the step before the method sets.
type stepSetIn struct {
	Password secret.Value `json:"password" doc:"The password"`
	Hash     string       `json:"hash"     doc:"The hash"     before:"set"`
}

func (s *BehaviorcmdPublicTestSuite) TestFlags() {
	tests := []struct {
		name string
		t    reflect.Type
		want []command.Flag
	}{
		{
			name: "when the step before the method sets a field, it has no flag",
			t:    reflect.TypeFor[stepSetIn](),
			want: []command.Flag{{
				Name: "password",
				JSON: "password",
				Kind: reflect.String,
				Usage: "The password (a secret: secret://<vault>/<key>, " +
					"or - to read it from standard input)",
				Index: []int{0},
			}},
		},
		{
			name: "when the body is a stream, its SHA-256 and the stream have no flag",
			t:    reflect.TypeFor[streamIn](),
			want: []command.Flag{{
				Name:  "name",
				JSON:  "name",
				Kind:  reflect.String,
				Usage: "The name",
				Index: []int{0},
			}},
		},
		{
			name: "when the input has every kind of field",
			t:    reflect.TypeFor[input](),
			want: []command.Flag{
				{
					Name:     "key",
					JSON:     "key",
					Kind:     reflect.String,
					Usage:    "The key",
					Required: true,
					Index:    []int{0},
				},
				{
					Name:  "force",
					JSON:  "force",
					Kind:  reflect.Bool,
					Usage: "Force it",
					Index: []int{1},
				},
				{Name: "count", JSON: "count", Kind: reflect.Int, Index: []int{2}},
				{Name: "tags", JSON: "tags", Kind: reflect.Slice, Index: []int{4}},
			},
		},
		{
			name: "when a field is a map of strings, it is a key=value flag",
			t: reflect.TypeFor[struct {
				Vars map[string]string `json:"vars" doc:"Template vars"`
				Nums map[string]int    `json:"nums"`
			}](),
			want: []command.Flag{
				{
					Name:  "vars",
					JSON:  "vars",
					Kind:  reflect.Map,
					Usage: "Template vars",
					Index: []int{0},
				},
			},
		},
		{
			name: "when a field is secret, its help says so",
			t: reflect.TypeFor[struct {
				Token secret.Value `json:"token" doc:"The token"`
			}](),
			want: []command.Flag{{
				Name:  "token",
				JSON:  "token",
				Kind:  reflect.String,
				Usage: "The token" + clicommand.SecretHelp,
				Index: []int{0},
			}},
		},
		{
			name: "when a field is a map of secrets, its help says so",
			t: reflect.TypeFor[struct {
				Env map[string]secret.Value `json:"env" doc:"The env"`
			}](),
			want: []command.Flag{{
				Name:  "env",
				JSON:  "env",
				Kind:  reflect.Map,
				Usage: "The env" + clicommand.SecretsHelp,
				Index: []int{0},
			}},
		},
		{
			name: "when a field is a struct of flags, it is a flag for each of its fields",
			t:    reflect.TypeFor[limitsIn](),
			want: []command.Flag{
				{Name: "name", JSON: "name", Kind: reflect.String, Index: []int{0}},
				{
					Name:  "limits-memory",
					JSON:  "limits.memory",
					Kind:  reflect.String,
					Usage: "The most memory",
					Index: []int{1, 0},
				},
				{Name: "limits-tasks", JSON: "limits.tasks", Kind: reflect.Int, Index: []int{1, 1}},
			},
		},
		{name: "when the input is not a struct", t: reflect.TypeFor[string]()},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, command.Flags(tc.t))
		})
	}
}

// limitsIn has a struct of flags.
type limitsIn struct {
	Name   string `json:"name"`
	Limits struct {
		Memory string `json:"memory,omitempty" doc:"The most memory"`
		Tasks  int    `json:"tasks,omitempty"`
	} `json:"limits,omitempty"`
}

// secretsIn has a secret value, a secret reference and a map of secrets.
type secretsIn struct {
	Password secret.Value            `json:"password"`
	Token    secret.Value            `json:"token"`
	Env      map[string]secret.Value `json:"env"`
}

func (s *BehaviorcmdPublicTestSuite) TestArgs() {
	type tool string
	// tagsRead is the items that a --tags StringSlice reads from args.
	tagsRead := func(args []string) []string {
		flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
		flags.StringSlice("tags", nil, "")
		s.Require().NoError(flags.Parse(args))

		return clicommand.List(flags, "tags")
	}
	tests := []struct {
		name         string
		in           any
		validateFunc func(args []string)
	}{
		{
			name:         "when there is no input, there are no arguments",
			validateFunc: func(args []string) { s.Nil(args) },
		},
		{
			name: "when a struct of flags has fields, each is its flag, and a zero one is left out",
			in: func() limitsIn {
				in := limitsIn{Name: "web"}
				in.Limits.Memory = "512M"

				return in
			}(),
			validateFunc: func(args []string) {
				s.Equal([]string{"--name", "web", "--limits-memory", "512M"}, args)
			},
		},
		{
			name: "when a list is of a named string type, it is the flag once each",
			in: struct {
				Tags []tool `json:"tags"`
			}{Tags: []tool{"claude", "codex"}},
			validateFunc: func(args []string) {
				s.Equal([]string{"--tags", "claude", "--tags", "codex"}, args)
			},
		},
		{
			name: "when fields are zero or no flag holds them, they are left out, and a list is the flag once each",
			in:   input{Key: "k", Count: 2, Tags: []string{"a", "b"}, Ratio: 0.5, Big: 9},
			validateFunc: func(args []string) {
				s.Equal([]string{"--key", "k", "--count", "2", "--tags", "a", "--tags", "b"}, args)
			},
		},
		{
			name: "when an item of a list is empty or has a comma, a quote or a line break, it is in quotes, as the flag reads one item",
			in:   input{Tags: []string{"", "a,b", `say "hi"`, "a\nb"}},
			validateFunc: func(args []string) {
				s.Equal([]string{
					"--tags", `""`, "--tags", `"a,b"`,
					"--tags", `"say ""hi"""`, "--tags", "\"a\nb\"",
				}, args)
				s.Equal([]string{"", "a,b", `say "hi"`, "a\nb"}, tagsRead(args))
			},
		},
		{
			name: "when the one item of a list is empty, it is in quotes, as the flag reads one empty item",
			in:   input{Tags: []string{""}},
			validateFunc: func(args []string) {
				s.Equal([]string{"--tags", `""`}, args)
				s.Equal([]string{""}, tagsRead(args))
			},
		},
		{
			name: "when a field is a map, it is one flag for each key, in order",
			in: struct {
				Vars map[string]string `json:"vars"`
			}{Vars: map[string]string{"b": "2", "a": "1"}},
			validateFunc: func(args []string) {
				s.Equal([]string{"--vars", "a=1", "--vars", "b=2"}, args)
			},
		},
		{
			name: "when a field is a secret, it is its reference, or - for a value, which standard input gives",
			in: secretsIn{
				Password: "hunter2",
				Token:    "secret://default/token",
				Env:      map[string]secret.Value{"B": "b", "A": "secret://default/a"},
			},
			validateFunc: func(args []string) {
				s.Equal([]string{
					"--password", "-", "--token", "secret://default/token",
					"--env", "A=secret://default/a", "--env", "B=-",
				}, args)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(command.Args(tc.in))
		})
	}
}

func (s *BehaviorcmdPublicTestSuite) TestStdin() {
	tests := []struct {
		name string
		in   any
		want string
	}{
		{
			name: "when a secret is a value, standard input gives the first one",
			in: secretsIn{
				Password: "hunter2",
				Token:    "secret://default/token",
				Env:      map[string]secret.Value{"B": "b", "A": "secret://default/a"},
			},
			want: "hunter2",
		},
		{
			name: "when each secret is a reference, it reads nothing",
			in:   secretsIn{Token: "secret://default/token"},
		},
		{name: "when there is no input, it reads nothing"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, command.Stdin(tc.in))
		})
	}
}

func (s *BehaviorcmdPublicTestSuite) TestColumns() {
	tests := []struct {
		name string
		t    reflect.Type
		want []string
	}{
		{
			name: "when a list hides render:- and changed",
			t:    reflect.TypeFor[[]entry](),
			want: []string{"key", "size", "age", "ratio", "extra"},
		},
		{name: "when a pointer", t: reflect.TypeFor[*result](), want: []string{"key"}},
		{name: "when not a struct", t: reflect.TypeFor[string]()},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, c := range command.Columns(tc.t) {
				got = append(got, c.JSON)
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *BehaviorcmdPublicTestSuite) TestTable() {
	list := behavior.Read("list", read)
	create := behavior.Write("create", write)
	tests := []struct {
		name         string
		m            *behavior.Method
		r            command.Result
		validateFunc func(sec cli.Section)
	}{
		{
			name: "when a read renders every column by its render tag",
			m:    list,
			r: command.Result{Results: []map[string]any{
				{
					"hostname": "web-01",
					"status":   "ok",
					"key":      "k",
					"size":     float64(2048),
					"age":      float64(90),
					"ratio":    0.5,
					"extra":    nil,
				},
				{"hostname": "web-02", "status": "skipped", "error": "unsupported"},
				{"hostname": "web-03", "status": "ok", "ratio": float64(2)},
			}},
			validateFunc: func(sec cli.Section) {
				s.Equal(
					[]string{"HOSTNAME", "STATUS", "KEY", "SIZE", "AGE", "RATIO", "EXTRA"},
					sec.Headers,
				)
				s.Equal([]string{"web-01", "ok", "k", "2.0 KB", "1m", "0.50", ""}, sec.Rows[0])
				// A float prints with two decimals.
				s.Equal("2.00", sec.Rows[1][5])
				s.Len(sec.Errors, 1)
			},
		},
		{
			name: "when a host cut its list, a line under the table says it and how to see the rest",
			m:    behavior.Read("list", read).Match("key"),
			r: command.Result{Results: []map[string]any{
				{"hostname": "web-02", "status": "ok", "key": "a", "truncated": true},
				{"hostname": "web-02", "status": "ok", "key": "b", "truncated": true},
				{"hostname": "web-01", "status": "ok", "key": "c"},
			}},
			validateFunc: func(sec cli.Section) {
				s.Len(sec.Rows, 3)
				s.Equal([]cli.ErrorEntry{{
					Hostname: "web-02",
					Message:  "it has more items: give a --match, or a --limit up to 1000",
					Status:   cli.StatusTruncated,
				}}, sec.Errors)
			},
		},
		{
			name: "when a list that takes no match is cut, the line names only the limit",
			m:    list,
			r: command.Result{Results: []map[string]any{
				{"hostname": "web-01", "status": "ok", "key": "a", "truncated": true},
			}},
			validateFunc: func(sec cli.Section) {
				s.Require().Len(sec.Errors, 1)
				s.Equal("it has more items: give a --limit up to 1000", sec.Errors[0].Message)
			},
		},
		{
			name: "when a write folds changed into the status",
			m:    create,
			r: command.Result{Results: []map[string]any{
				{"hostname": "web-01", "status": "ok", "key": "k", "changed": true},
			}},
			validateFunc: func(sec cli.Section) {
				s.Equal("changed", sec.Rows[0][1])
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(command.Table(tc.m, tc.r))
		})
	}
}

func (s *BehaviorcmdPublicTestSuite) TestDocs() {
	b := behavior.Define(
		"kv",
		"Key values",
		behavior.Node,
		behavior.API,
		behavior.CLI,
		behavior.Read("list", read).Describe("List <them>").Explain("All of {them}.").
			Example("Every key", input{Key: "k", Force: true, Count: 2}, []entry{{Key: "k"}}).
			Example("No keys", input{Key: "none"}, []entry{}),
		behavior.Platform(
			"debian",
			func(host.Host) (provider, error) { return provider{}, nil },
		),
		behavior.Root("kvctl", "sync").RootEquivalent(),
		behavior.Runs("kvstat"),
		behavior.RunsOnPlatform(behavior.PlatformSUSE, "zypper"),
		behavior.RunsIfPresent("zfs"),
		behavior.Write("create", write).Describe("Create one").On("debian").
			Root("kvsync").Runs("kvcheck").
			Example("One key", input{Key: "k"}, result{Key: "k"},
				behavior.Wrote("/var/kv/k", "v\n"),
				behavior.Removed("/var/kv/old"),
				behavior.MadeDir("/var/kv/d", "2750"),
				behavior.Ran("kvctl", "sync")).
			Example("A | B", input{Key: "p"}, result{Key: "p"},
				behavior.Wrote("/var/kv/p", "a\nb\n")).
			Example("A backtick", input{Key: "q"}, result{Key: "q"},
				behavior.Wrote("/var/kv/q", "a`b\n")).
			Fails("A key that is taken", input{Key: "k"}, "already exists").
			Fails("No key", input{}, "key must not be empty").
			Fails("A key on two lines", input{Key: "a\nb"}, "line breaks").
			Fails("A key with a command in it", input{Key: "$(id)"}, "not a key").
			Fails("A key with a quote", input{Key: "it's"}, "not a key").
			Fails("A key with escapes", input{Key: "a\tb'\\c\r\x01"}, "not a key"),
	)
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a read shows its permission, its output on each host and its JSON",
			validateFunc: func() {
				list := command.Annotations(b, b.Method("list"))
				s.Equal("kv:read", list[reference.Permission])
				out := list[reference.Result]
				s.True(strings.HasPrefix(
					out,
					"Every key, on one host:\n\n```ansi\n$ osapi client node kv list --target web-01 --key k --force --count 2\n",
				))
				s.Contains(out, "On each host, where one cannot run it:\n\n```ansi\n"+
					"$ osapi client node kv list --target _all --key k --force --count 2\n")
				s.Contains(out, "web-02")
				s.Contains(out, "arch-01")
				s.Contains(out, "skipped")
				s.Contains(out, "operation not supported on this OS family")
				s.Contains(out, "With `--json`, the API's response:\n\n```json\n{\n  \"job_id\"")
				// The output keeps the colors of the CLI.
				s.Contains(out, "\x1b[")
				s.Contains(out, "web-01")
				s.Contains(out, "job 550e8400-e29b-41d4-a716-446655440000")
				s.Contains(out, "trace 26e448c9dbe1c4a8d216a98c675079c9")
				// An empty list still shows its output.
				s.Contains(out, "No keys, on one host:\n\n```ansi\n")
			},
		},
		{
			name: "a write shows its permission and a row for each example and refusal",
			validateFunc: func() {
				create := command.Annotations(b, b.Method("create"))
				s.Equal("kv:write", create[reference.Permission])
				result := create[reference.Result]
				s.Contains(
					result,
					"| One key | writes `/var/kv/k`: `v`; removes `/var/kv/old`; makes the directory `/var/kv/d` with mode `2750`; runs `kvctl sync` |",
				)
				s.Contains(result, "| A key that is taken | `--key k` | already exists |")
				s.Contains(result, "| No key |  | key must not be empty |")
				// A newline is quoted, not printed into the table row.
				s.Contains(
					result,
					`| A key on two lines | `+"`"+`--key $'a\nb'`+"`"+` | line breaks |`,
				)
				s.Contains(result, "| A key with a command in it | `--key '$(id)'` | not a key |")
				s.Contains(
					result,
					`| A key with a quote | `+"`"+`--key 'it'\''s'`+"`"+` | not a key |`,
				)
				s.Contains(
					result,
					`| A key with escapes | `+"`"+`--key $'a\tb\'\\c\r\x01'`+"`"+` | not a key |`)
				s.Contains(result, "| A backtick | writes `/var/kv/q`: `` a`b `` |")
				// A pipe and a newline stay in their cell.
				s.Contains(
					result,
					`| A \| B | writes `+"`"+`/var/kv/p`+"`"+`: `+"`"+`a\nb`+"`"+` |`,
				)
			},
		},
		{
			name: "a refusal that does not run on a live host says why, in a column of its own",
			validateFunc: func() {
				del := behavior.Write("delete", write).Describe("Delete one").
					Fails("A key that is gone", input{Key: "k"}, "not found").
					Fails("A key that is busy", input{Key: "b"}, "busy",
						behavior.NotLive("no key is busy on a live host"))

				result := command.Annotations(b, del)[reference.Result]

				s.Contains(
					result,
					"| Call | Flags | Fails with | Not live |\n| --- | --- | --- | --- |\n",
				)
				s.Contains(result, "| A key that is gone | `--key k` | not found |  |")
				s.Contains(
					result,
					"| A key that is busy | `--key b` | busy | no key is busy on a live host |",
				)
			},
		},
		{
			name: "a behavior that the API does not serve needs no permission, and a bare example runs the command bare",
			validateFunc: func() {
				// A behavior that is not served by the API needs no permission, and an
				// example with no input runs the command bare.
				b.API = false
				bare := behavior.Write("apply", writeEntry).
					Describe("Apply").
					Example("Apply all", nil, entry{Key: "k"})
				s.NotContains(command.Annotations(b, bare), reference.Permission)
				// The row of a write has changed.
				s.Contains(command.Annotations(b, bare)[reference.Result], "changed")
			},
		},
		{
			name: "an output that is not an object has no table",
			validateFunc: func() {
				// An output that is not an object, such as text, has no table to show.
				text := behavior.Read("text", readText).Example("Some text", nil, "hello")
				s.Empty(command.Output(b, text))
				b.API = true
			},
		},
		{
			name: "the group links the page of the behavior",
			validateFunc: func() {
				s.Equal(
					map[string]string{
						reference.Notes: "The [kv behavior](../../../../../reference/behaviors/internal/kv/kv.md) page tells " +
							"where the behavior runs, what it is built on and its settings.",
					},
					command.GroupAnnotations(b),
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *BehaviorcmdPublicTestSuite) TestReferencePage() {
	parent := behavior.Define("person", "People", behavior.Node, behavior.Area(types.AreaSecurity),
		behavior.Read("get", read))
	tests := []struct {
		name   string
		b      *behavior.Behavior
		want   string
		wantUp string
	}{
		{
			name: "when the behavior has an area",
			b: behavior.Define("disk", "Disks", behavior.Node, behavior.Area(types.AreaHardware),
				behavior.Read("get", read)),
			want:   "hardware/disk/disk.md",
			wantUp: "../../",
		},
		{
			name: "when the behavior is internal and has no area",
			b: behavior.Define("object", "Objects", behavior.Node, behavior.Internal,
				behavior.Read("get", read)),
			want:   command.InternalFolder + "/object/object.md",
			wantUp: "../../",
		},
		{
			name: "when Of nests the behavior, its folder is in its parent's",
			b: behavior.Define("key", "Keys", behavior.Node, behavior.Area(types.AreaSecurity),
				behavior.Of(parent), behavior.Read("get", read)),
			want:   "security/person/key/key.md",
			wantUp: "../../../",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, command.ReferencePage(tt.b))
			s.Equal(tt.wantUp, command.ReferenceUp(tt.b))
		})
	}
}

// TestScreen renders the osapi:output marker of a page that a person wrote:
// one host, the fleet with hosts that skip and fail, the --json body, and a
// value that is the example's host becomes each host's own.
func (s *BehaviorcmdPublicTestSuite) TestScreen() {
	behavior.Register(behavior.Define("zzscreen", "Screens", behavior.Node, behavior.API,
		behavior.Read("list", read).Example("Every key", input{Key: "k"}, []entry{{Key: "web-01"}}),
		behavior.Read("bare", read),
	))

	tests := []struct {
		name     string
		args     []string
		contains []string
		missing  []string
	}{
		{
			name:     "when the marker names too little",
			args:     []string{"zzscreen", "list"},
			contains: []string{"osapi:output needs a behavior, a method and a host"},
		},
		{
			name:     "when no behavior has the name",
			args:     []string{"nope", "list", "web-01"},
			contains: []string{"no behavior nope with a method list and an example"},
		},
		{
			name:     "when the method has no example",
			args:     []string{"zzscreen", "bare", "web-01"},
			contains: []string{"no behavior zzscreen with a method bare"},
		},
		{
			name: "when one host answers",
			args: []string{"zzscreen", "list", "web-01"},
			contains: []string{
				"```ansi\n$ osapi client node zzscreen list --target web-01 --key k\n",
				"\x1b[",
			},
		},
		{
			name: "when the fleet answers, with a host that skips and one that fails",
			args: []string{"zzscreen", "list", "db-01", "arch-01:skipped", "web-02:failed"},
			contains: []string{
				"--target _all --key k",
				"db-01", "operation not supported on this OS family", "permission denied",
			},
			missing: []string{"web-01"},
		},
		{
			name: "when the marker asks for the JSON body",
			args: []string{"zzscreen", "list", "web-01", "--json"},
			contains: []string{
				"$ osapi client node zzscreen list --target web-01 --key k --json\n{\"job_id\":",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := command.Screen(tc.args)
			for _, c := range tc.contains {
				s.Contains(got, c)
			}
			for _, m := range tc.missing {
				// A value that is the example's host is each host's own.
				s.NotContains(got, m)
			}
		})
	}
}

// TestPrint writes a method's answer as the job, the trace and the table,
// which the endpoint command runtime calls as each behavior method's
// renderer.
func (s *BehaviorcmdPublicTestSuite) TestPrint() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a print shows the job, the trace and each host",
			validateFunc: func() {
				b := behavior.Define("kv", "Key values", behavior.Node, behavior.Read("list", read))
				out := map[string]any{
					"job_id":  "job-1",
					"results": []map[string]any{{"hostname": "web-01", "status": "ok", "key": "k"}},
				}

				got := cli.Capture(
					func() { command.Print(b, "list", out, "4bf92f3577b34da6a3ce929d0e0e4736") },
				)

				s.Contains(got, "job-1")
				s.Contains(got, "4bf92f3577b34da6a3ce929d0e0e4736")
				s.Contains(got, "web-01")
			},
		},
		{
			name: "a print of a body that is not a Result shows no job",
			validateFunc: func() {
				b := behavior.Define("kv", "Key values", behavior.Node, behavior.Read("list", read))
				out := map[string]any{"job_id": "job-1", "results": "not a list"}

				got := cli.Capture(
					func() { command.Print(b, "list", out, "4bf92f3577b34da6a3ce929d0e0e4736") },
				)

				s.NotContains(got, "osapi client job get")
			},
		},
		{
			name: "a print of a request that did not wait shows the job and how to read it",
			validateFunc: func() {
				b := behavior.Define("kv", "Key values", behavior.Node, behavior.Read("list", read))
				out := map[string]any{"job_id": "job-1", "results": []map[string]any{}}

				got := cli.Capture(
					func() { command.Print(b, "list", out, "4bf92f3577b34da6a3ce929d0e0e4736") },
				)

				s.Contains(got, "osapi client job get --id job-1")
				s.Contains(got, "4bf92f3577b34da6a3ce929d0e0e4736")
				s.NotContains(got, "Results")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestPrintResults prints a behavior's answer as its result table through
// the command layer, which registers no renderer for it.
func (s *BehaviorcmdPublicTestSuite) TestPrintResults() {
	behavior.Reset()
	defer behavior.Reset()
	behavior.Register(
		behavior.Define("kv", "Key values", behavior.Node, behavior.Read("list", read)),
	)
	printed := ""
	s.Require().NoError(clicommand.Attach(&cobra.Command{Use: "client"}, clicommand.Deps{
		JSON:      func() bool { return false },
		PrintJSON: func(body []byte) { printed = string(body) },
	}))
	answer := []byte(`{"job_id":"job-1","results":[{"hostname":"web-01","status":"ok","key":"k"}]}`)

	tests := []struct {
		name   string
		group  string
		method string
		want   string
	}{
		{"when the group is a behavior, its result table prints", "kv", "list", "web-01"},
		{"when the behavior has no such method, the answer prints as JSON", "kv", "get", ""},
		{"when the group is not a behavior, the answer prints as JSON", "zzother", "list", ""},
		{
			"when an endpoint group has the behavior's name, the answer prints as JSON",
			"endpoint",
			"list",
			"",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			printed = ""
			got := cli.Capture(func() {
				var g clicommand.Group = clicommand.Define(tc.group, "A group")
				if tc.group == "endpoint" {
					g = endpoint.Define("kv", "Key values")
				}
				clicommand.Output(g, tc.method, struct{}{}, answer)
			})

			if tc.want != "" {
				s.Contains(got, tc.want)
				s.Empty(printed)

				return
			}
			s.Equal(string(answer), printed)
		})
	}
}

// kvSettings is a behavior's settings, one of each kind of flag.
type kvSettings struct {
	Dir     string   `mapstructure:"dir"     doc:"Where it writes."`
	Level   int      `mapstructure:"level"   doc:"How much it says."`
	Verbose bool     `mapstructure:"verbose" doc:"Say everything."`
	Ratio   float64  `mapstructure:"ratio"   doc:"How much."`
	Tags    []string `mapstructure:"tags"    doc:"Labels."`
}

func (s *BehaviorcmdPublicTestSuite) TestSettingFlags() {
	behavior.Reset()
	defer behavior.Reset()
	b := behavior.Register(behavior.Define("kv", "Key values", behavior.Node,
		behavior.Config(kvSettings{Dir: "/var/kv", Level: 1, Ratio: 0.5, Tags: []string{"a"}})))

	fs := pflag.NewFlagSet("agent", pflag.ContinueOnError)
	v := viper.New()
	command.SettingFlags(fs, v)

	for _, name := range []string{"kv-dir", "kv-level", "kv-verbose", "kv-ratio", "kv-tags"} {
		s.NotNil(fs.Lookup(name))
	}
	s.Equal("/var/kv", fs.Lookup("kv-dir").DefValue)

	s.Require().
		NoError(fs.Parse([]string{"--kv-dir", "/srv/kv", "--kv-level", "4", "--kv-verbose"}))
	var c config.Config
	_, err := config.Read(v, filepath.Join(s.T().TempDir(), "missing.yaml"), &c)
	s.Require().NoError(err)

	got := behavior.Settings[kvSettings](b)
	// A flag wins over the default.
	s.Equal("/srv/kv", got.Dir)
	s.Equal(4, got.Level)
	s.True(got.Verbose)
	s.Equal(0.5, got.Ratio)
	s.Equal([]string{"a"}, got.Tags)
}

func (s *BehaviorcmdPublicTestSuite) TestExampleFlags() {
	tests := []struct {
		name string
		in   input
		want string
	}{
		{name: "an input with no field set has the target only", want: "--target web-01"},
		{
			name: "a field that is set is its flag",
			in:   input{Key: "k"},
			want: "--target web-01 --key k",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, command.ExampleFlags(tc.in))
		})
	}
}

func TestBehaviorcmdPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorcmdPublicTestSuite))
}

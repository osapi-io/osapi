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

package behavior_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	_ "github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// item is the type of a fact with a pointer, a method, an interface and a
// map, for the check of the fields that a template reads on a fact.
type item struct {
	Inner *inner
	Any   any
	Map   map[string]inner
}

// inner is a struct that item holds.
type inner struct {
	Name string
}

// Label is a method that a template can read on an item.
func (item) Label() string {
	return "label"
}

// typedIn holds content that is a template only when its content_type is
// template.
type typedIn struct {
	Content     string            `json:"content"      validate:"template=vars"`
	ContentType types.ContentType `json:"content_type"`
	Vars        map[string]string `json:"vars"`
}

// uploadIn holds a file to upload, whose vars a later deploy gives.
type uploadIn struct {
	File []byte `json:"file" validate:"template"`
}

// deployIn holds a template and its vars.
type deployIn struct {
	Content string            `json:"content" validate:"template=vars"`
	Vars    map[string]string `json:"vars"`
}

// noVarsIn names a vars field that it does not have.
type noVarsIn struct {
	Content string `json:"content" validate:"template=vars"`
}

// notTextIn tags a field that is not a string.
type notTextIn struct {
	Content int               `json:"content" validate:"template=vars"`
	Vars    map[string]string `json:"vars"`
}

// wrongVarsIn has vars of the wrong type.
type wrongVarsIn struct {
	Content string         `json:"content" validate:"template=vars"`
	Vars    map[string]int `json:"vars"`
}

func deploy(context.Context, testProvider, deployIn) (result, error) {
	return result{}, nil
}

func deployNoVars(context.Context, testProvider, noVarsIn) (result, error) {
	return result{}, nil
}

func deployNotText(context.Context, testProvider, notTextIn) (result, error) {
	return result{}, nil
}

func deployWrongVars(context.Context, testProvider, wrongVarsIn) (result, error) {
	return result{}, nil
}

type TemplatePublicTestSuite struct {
	suite.Suite
}

func (s *TemplatePublicTestSuite) TestRender() {
	data := behavior.TemplateData{
		Facts: &facts.Registration{
			Architecture:     "arm64",
			PrimaryInterface: "eth0",
			Containerized:    true,
			CPUCount:         4,
			Interfaces: []facts.NetworkInterface{
				{Name: "eth0", IPv4: "192.0.2.5"},
				{Name: "eth1", IPv4: "192.0.2.6"},
			},
			Routes: []facts.Route{
				{Destination: "0.0.0.0", Gateway: "192.0.2.1", Interface: "eth0"},
			},
			Facts: map[string]any{"test.raid": map[string]any{"disks": []any{"sda"}}},
		},
		Vars:     map[string]string{"region": "west"},
		Hostname: "web-01",
	}

	tests := []struct {
		name    string
		text    string
		data    *behavior.TemplateData
		want    string
		wantErr string
	}{
		{
			name: "when the template reads a fact, a var and the hostname",
			text: `{{.Hostname}} {{.Fact "arch"}} {{.Vars.region}}`,
			want: "web-01 arm64 west",
		},
		{
			name: "when the template reads a scalar fact, it has its type",
			text: `{{.Fact "cpu.count"}} {{if eq (.Fact "cpu.count") 4}}four{{end}} {{if .Fact "containerized"}}in a container{{end}}`,
			want: "4 four in a container",
		},
		{
			name: "when the template ranges over the interfaces, it reads the field of each",
			text: `{{range .Fact "interfaces"}}{{.Name}}={{.IPv4}};{{end}}`,
			want: "eth0=192.0.2.5;eth1=192.0.2.6;",
		},
		{
			name: "when the template ranges over the routes, it reads the field of each",
			text: `{{range $r := .Fact "routes"}}{{$r.Destination}} via {{$r.Gateway}} dev {{$r.Interface}}{{end}}`,
			want: "0.0.0.0 via 192.0.2.1 dev eth0",
		},
		{
			name: "when the template reads a field of an item, it has its value",
			text: `{{(index (.Fact "interfaces") 1).Name}}`,
			want: "eth1",
		},
		{
			name: "when the template reads the fact of a gohai extension by its key",
			text: `{{range .Fact "test.raid.disks"}}{{.}}{{end}} {{(.Fact "test.raid").Disks}}`,
			want: "sda [sda]",
		},
		{
			name: "when the template reads a built-in fact by its key",
			text: `{{.Fact "hostname"}} {{.Fact "interface.primary"}} {{.Fact "arch"}} {{.Fact "containerized"}}`,
			want: "web-01 eth0 arm64 true",
		},
		{
			name:    "when the host does not have a built-in fact",
			text:    `{{.Fact "kernel"}}`,
			wantErr: `the host has no fact "kernel"`,
		},
		{
			name:    "when the agent has not collected its facts",
			text:    `{{range .Fact "routes"}}{{.Gateway}}{{end}}`,
			data:    &behavior.TemplateData{Hostname: "web-01"},
			wantErr: `the host has no fact "routes"`,
		},
		{
			name:    "when the template reads a field that the item does not have",
			text:    `{{range .Fact "interfaces"}}{{.Nmae}}{{end}}`,
			wantErr: "can't evaluate field Nmae",
		},
		{
			name:    "when the template reads the facts as a whole",
			text:    "{{.Facts.architecture}}",
			wantErr: "can't evaluate field Facts",
		},
		{
			name:    "when the template reads a fact key that no gohai extension has",
			text:    `{{.Fact "acme.raid"}}`,
			wantErr: `unknown fact key "acme.raid"`,
		},
		{name: "when the template does not parse", text: "{{.Vars", wantErr: "parse template"},
		{name: "when a var is missing", text: "{{.Vars.zone}}", wantErr: "render template"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := data
			if tc.data != nil {
				d = *tc.data
			}
			got, err := behavior.Render(tc.text, d)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *TemplatePublicTestSuite) TestMissingField() {
	tests := []struct {
		name string
		path []string
		want string
	}{
		{
			name: "when a field is a pointer to a struct, it reads its field",
			path: []string{"Inner", "Name"},
		},
		{name: "when the name is a method, it is read", path: []string{"Label"}},
		{
			name: "when a field is an interface, its fields are not checked",
			path: []string{"Any", "X"},
		},
		{name: "when a field is a map, it reads a key", path: []string{"Map", "k", "Name"}},
		{
			name: "when the value of a map has no field of the name",
			path: []string{"Map", "k", "Nope"},
			want: "reads .Map.k.Nope on behavior_test.inner, which has no field Nope",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, behavior.ExportMissingField(reflect.TypeFor[item](), tc.path))
		})
	}
}

func (s *TemplatePublicTestSuite) TestTemplateFields() {
	tests := []struct {
		name string
		t    reflect.Type
		want []string
	}{
		{
			name: "when a field is tagged",
			t:    reflect.TypeFor[deployIn](),
			want: []string{"content=vars"},
		},
		{
			name: "when given a pointer",
			t:    reflect.TypeFor[*deployIn](),
			want: []string{"content=vars"},
		},
		{name: "when no field is tagged", t: reflect.TypeFor[getIn](), want: nil},
		{name: "when not a struct", t: reflect.TypeFor[string](), want: nil},
		{name: "when there is no type", t: nil, want: nil},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var got []string
			for _, f := range behavior.TemplateFields(tc.t) {
				got = append(got, f.Field+"="+f.Vars)
			}
			s.Equal(tc.want, got)
		})
	}
}

func (s *TemplatePublicTestSuite) TestCheck() {
	tests := []struct {
		name    string
		m       *behavior.Method
		body    string
		wantErr string
	}{
		{
			name:    "a template that reads a variable it does not have is refused",
			m:       behavior.Write("deploy", deploy),
			body:    `{"content":"{{.Vars.missing}}"}`,
			wantErr: "missing",
		},
		{
			name: "a template that has its variables passes",
			m:    behavior.Write("deploy", deploy),
			body: `{"content":"{{.Vars.port}}","vars":{"port":"80"}}`,
		},
		{
			name:    "an input that breaks a validate rule is refused",
			m:       top().Method("get"),
			body:    `{"key":""}`,
			wantErr: "required",
		},
		{
			name:    "an input that does not decode is refused",
			m:       top().Method("get"),
			body:    `{`,
			wantErr: "decode input",
		},
		{name: "an input that keeps the rules passes", m: top().Method("get"), body: `{"key":"k"}`},
		{name: "no input is the zero input", m: top().Method("get"), wantErr: "required"},
		{
			name: "an input that is not a struct has no tags to check",
			m:    behavior.Read("status", readBare),
			body: `"x"`,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			err := tc.m.Check(context.Background(), []byte(tc.body))
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *TemplatePublicTestSuite) TestCheckTemplate() {
	vars := map[string]string{"region": "west"}

	tests := []struct {
		name    string
		in      any
		wantMsg string
	}{
		{
			name: "when the template reads its data it passes",
			in: deployIn{
				Content: `{{.Hostname}} {{.Fact "fqdn"}} {{.Vars.region}} {{printf "%s" .Vars.region}}`,
				Vars:    vars,
			},
		},
		{
			name: "when an if reads a var it is checked",
			in: deployIn{
				Content: "{{if .Vars.zone}}x{{else}}{{.Vars.region}}{{end}}",
				Vars:    vars,
			},
			wantMsg: "content: reads .Vars.zone, which vars does not have",
		},
		{
			name: "when range and with change the dot their bodies are not read",
			in: deployIn{
				Content: "{{range .Vars}}{{.Name}}{{end}}" +
					"{{with .Vars.region}}{{.}}{{else}}{{.Hostname}}{{end}}",
				Vars: vars,
			},
		},
		{
			name:    "when index reads a var that is not given",
			in:      deployIn{Content: `{{index .Vars "zone"}}`, Vars: vars},
			wantMsg: "content: reads .Vars.zone, which vars does not have",
		},
		{
			name: "when index reads a var that is given, or reads by a variable",
			in: deployIn{
				Content: `{{index .Vars "region"}}{{$k := "a"}}{{index .Vars $k}}`,
				Vars:    vars,
			},
		},
		{
			name:    "when $ reads a var that is not given",
			in:      deployIn{Content: "{{$.Vars.zone}}", Vars: vars},
			wantMsg: "content: reads .Vars.zone, which vars does not have",
		},
		{
			name: "when $ reads a var inside range, it is checked",
			in: deployIn{
				Content: "{{range .Vars}}{{$.Vars.zone}}{{end}}",
				Vars:    vars,
			},
			wantMsg: "content: reads .Vars.zone, which vars does not have",
		},
		{
			name:    "when index reads a var through $ that is not given",
			in:      deployIn{Content: `{{index $.Vars "zone"}}`, Vars: vars},
			wantMsg: "content: reads .Vars.zone, which vars does not have",
		},
		{
			name: "when a range over a fact reads a field that its items have it passes",
			in: deployIn{
				Content: `{{range .Fact "interfaces"}}{{.Name}} {{.IPv4}}{{end}}` +
					`{{range .Fact "routes"}}{{.Gateway}}{{else}}{{.Hostname}}{{end}}` +
					`{{with .Fact "test.raid"}}{{.Disks}}{{end}}{{range .Fact "test.raid.disks"}}{{.}}{{end}}`,
			},
		},
		{
			name: "when a with is over a pipe of more than one command, its body is not checked",
			in: deployIn{
				Content: `{{with .Fact "interfaces" | len}}{{.Nmae}}{{end}}`,
			},
		},
		{
			name:    "when a range over a fact reads a field that its items do not have",
			in:      deployIn{Content: `{{range .Fact "interfaces"}}{{.Nmae}}{{end}}`},
			wantMsg: "content: reads .Nmae on facts.NetworkInterface, which has no field Nmae",
		},
		{
			name: "when a range over a fact reads a field by its JSON name, it names the field",
			in:   deployIn{Content: `{{range .Fact "interfaces"}}{{.ipv4}}{{end}}`},
			wantMsg: "content: reads .ipv4 on facts.NetworkInterface, which has no field ipv4: " +
				"the field of the JSON name ipv4 is .IPv4",
		},
		{
			name: "when a chain reads a field that the fact has it passes",
			in: deployIn{
				Content: `{{ (.Fact "test.raid").Disks }}{{ (index (.Fact "interfaces") 0).Name }}`,
			},
		},
		{
			name:    "when a chain reads a field that the fact does not have",
			in:      deployIn{Content: `{{ (.Fact "test.raid").Dsks }}`},
			wantMsg: "content: reads .Dsks on collectorstest.Raid, which has no field Dsks",
		},
		{
			name: "when a chain reads a field of the fact by its JSON name",
			in:   deployIn{Content: `{{ (.Fact "test.raid").disks }}`},
			wantMsg: "content: reads .disks on collectorstest.Raid, which has no field disks: " +
				"the field of the JSON name disks is .Disks",
		},
		{
			name: "when a chain reads a key that is not a fact key",
			in:   deployIn{Content: `{{ (.Fact "nope.key").X }}`},
			wantMsg: `content: reads .Fact "nope.key", which is not a fact key: ` +
				"osapi client agent facts list shows the keys",
		},
		{
			name:    "when a chain reads a field that an item of a list fact does not have",
			in:      deployIn{Content: `{{ (index (.Fact "interfaces") 0).Nmae }}`},
			wantMsg: "content: reads .Nmae on facts.NetworkInterface, which has no field Nmae",
		},
		{
			name: "when a chain is on a value whose type is not known, it is not checked",
			in: deployIn{
				Content: `{{ (index .Vars "region").X }}{{ (len "ab").Y }}{{ (len "ab" | printf "%d").Z }}`,
				Vars:    map[string]string{"region": "west"},
			},
		},
		{
			name:    "when a with over a fact reads a field of a field that is not a struct",
			in:      deployIn{Content: `{{with .Fact "interface.primary"}}{{.Name}}{{end}}`},
			wantMsg: "content: reads .Name on string, which has no field Name",
		},
		{
			name:    "when the body of a range over a fact reads .Fact, the item has no such field",
			in:      deployIn{Content: `{{range .Fact "routes"}}{{.Fact "arch"}}{{end}}`},
			wantMsg: "content: reads .Fact on facts.Route, which has no field Fact",
		},
		{
			name: "when a range is over a fact key that is not known, its body is not checked",
			in:   deployIn{Content: `{{range .Fact "custom.x"}}{{.Nmae}}{{end}}`},
			wantMsg: `content: reads .Fact "custom.x", which is not a fact key: ` +
				"osapi client agent facts list shows the keys",
		},
		{
			name: "when the text of a template refers to a list fact, the fix is .Fact",
			in:   deployIn{Content: "dev @fact.interfaces up"},
			wantMsg: "content: @fact.interfaces is []facts.NetworkInterface, not one value: " +
				`read it with {{ .Fact "interfaces" }} in the template`,
		},
		{
			name: "when the text of a template refers to a fact of one value it passes",
			in:   deployIn{Content: "host @fact.hostname"},
		},
		{
			name:    "when the template reads the facts by their JSON names",
			in:      deployIn{Content: "{{.Facts.cpu_count}}"},
			wantMsg: "content: reads .Facts.cpu_count; a template reads only .Fact, .Vars and .Hostname",
		},
		{
			name:    "when $ reads another field",
			in:      deployIn{Content: "{{$.Secret}}"},
			wantMsg: "content: reads .Secret; a template reads only .Fact, .Vars and .Hostname",
		},
		{
			name: "when $ reads the data it has, or a declared variable is read",
			in: deployIn{
				Content: `{{$.Vars.region}}{{$.Hostname}}{{$x := .Vars.region}}{{$x}}{{range $i, $v := .Vars}}{{$i}}{{$v}}{{end}}`,
				Vars:    vars,
			},
		},
		{name: "when the template is empty it passes", in: deployIn{}},
		{
			name: "when the template only defines others it passes",
			in:   deployIn{Content: `{{define "x"}}y{{end}}`},
		},
		{
			name:    "when the template does not parse",
			in:      deployIn{Content: "{{.Vars"},
			wantMsg: "content: is not a template: template: content:1: unclosed action",
		},
		{
			name: "when .Fact reads a key of a gohai extension it passes",
			in: deployIn{
				Content: `{{.Fact "test.raid.disks"}} {{.Fact .Vars.region}}`,
				Vars:    vars,
			},
		},
		{
			name: "when .Fact reads a built-in key it passes",
			in:   deployIn{Content: `{{.Fact "hostname"}} {{.Fact "interface.primary"}}`},
		},
		{
			name:    "when .Fact reads a key that is not a fact key",
			in:      deployIn{Content: `{{.Fact "custom.gateway"}}`},
			wantMsg: `content: reads .Fact "custom.gateway", which is not a fact key: osapi client agent facts list shows the keys`,
		},
		{
			name:    "when the template reads another field",
			in:      deployIn{Content: "{{.Secret}}"},
			wantMsg: "content: reads .Secret; a template reads only .Fact, .Vars and .Hostname",
		},
		{
			name:    "when the template reads a var that is not given",
			in:      &deployIn{Content: "{{.Vars.zone}}", Vars: vars},
			wantMsg: "content: reads .Vars.zone, which vars does not have",
		},
		{
			name:    "when the input has no vars field every var is missing",
			in:      noVarsIn{Content: "{{.Vars.zone}}"},
			wantMsg: "content: reads .Vars.zone, which vars does not have",
		},
		{
			name: "when the content type is raw, the content is not a template",
			in:   typedIn{Content: "{{ .Facts.cpu_count }}", ContentType: types.ContentRaw},
		},
		{
			name:    "when the content type is template, the content is checked",
			in:      typedIn{Content: "{{ .Facts.cpu_count }}", ContentType: types.ContentTemplate},
			wantMsg: "content: reads .Facts.cpu_count; a template reads only .Fact, .Vars and .Hostname",
		},
		{
			name: "when a file to upload reads a var, the deploy gives it later",
			in:   uploadIn{File: []byte(`{{ .Vars.port }} {{ .Fact "arch" }}`)},
		},
		{
			name:    "when a file to upload reads the facts as a whole",
			in:      uploadIn{File: []byte("{{ .Facts.cpu_count }}")},
			wantMsg: "file: reads .Facts.cpu_count; a template reads only .Fact, .Vars and .Hostname",
		},
		{
			name:    "when the field is not a string",
			in:      notTextIn{Content: 1},
			wantMsg: "content: is not a template (rule template)",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			msg, ok := validation.Struct(context.Background(), tc.in)
			if tc.wantMsg == "" {
				s.True(ok)

				return
			}
			s.False(ok)
			s.Contains(msg, tc.wantMsg)
		})
	}
}

func (s *TemplatePublicTestSuite) TestTemplateRule() {
	tests := []struct {
		name    string
		m       *behavior.Method
		wantMsg string
		// surface is set when an input is a type that no flag can hold.
		surface bool
	}{
		{name: "when the template and its vars are right", m: behavior.Write("create", deploy)},
		{
			name:    "when the vars field is missing",
			m:       behavior.Write("create", deployNoVars),
			wantMsg: `names "vars" for its vars, which the input does not have`,
		},
		{
			name:    "when the template field is not a string",
			m:       behavior.Write("create", deployNotText),
			wantMsg: "has the rule template but is int, not a string",
		},
		{
			name:    "when the vars are not map[string]string",
			m:       behavior.Write("create", deployWrongVars),
			wantMsg: "is the vars of content but is map[string]int, not map[string]string",
			surface: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			b := behavior.Define(
				"files",
				"Files",
				behavior.Node,
				onLinux,
				behavior.API,
				behavior.Area("config"),
				behavior.CLI,
				tc.m.Describe("Create").Example("One", nil, nil),
			)
			var msgs []string
			for _, p := range behavior.ValidateBehavior(b) {
				if p.Rule == behavior.RuleTemplate {
					msgs = append(msgs, p.Message)
				}
				if !tc.surface {
					s.NotEqual(behavior.RuleSurface, p.Rule)
				}
			}
			if tc.wantMsg == "" {
				s.Empty(msgs)

				return
			}
			s.Require().Len(msgs, 1)
			s.Contains(msgs[0], tc.wantMsg)
		})
	}
}

func TestTemplatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(TemplatePublicTestSuite))
}

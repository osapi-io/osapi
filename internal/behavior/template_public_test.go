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
	"github.com/osapi-io/osapi/internal/validation"
)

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
		Facts: map[string]any{
			"architecture":      "arm64",
			"primary_interface": "eth0",
			"containerized":     true,
			"cpu_count":         4.0,
			"interfaces":        []any{map[string]any{"name": "eth0"}},
			"facts":             map[string]any{"test.raid": map[string]any{"disks": []any{"sda"}}},
		},
		Vars:     map[string]string{"region": "west"},
		Hostname: "web-01",
	}

	tests := []struct {
		name    string
		text    string
		want    string
		wantErr string
	}{
		{
			name: "when the template reads a fact, a var and the hostname",
			text: `{{.Hostname}} {{.Fact "arch"}} {{.Vars.region}}`,
			want: "web-01 arm64 west",
		},
		{
			name: "when the template reads a built-in fact that is a number or a list",
			text: `{{.Fact "cpu.count"}} {{.Fact "interfaces"}}`,
			want: `4 [{"name":"eth0"}]`,
		},
		{
			name:    "when the template reads the facts by their JSON names",
			text:    "{{.Facts.architecture}}",
			wantErr: "can't evaluate field Facts",
		},
		{
			name: "when the template reads the fact of a gohai extension by its key",
			text: `{{.Fact "test.raid.disks"}} {{.Fact "test.raid"}}`,
			want: `["sda"] {"disks":["sda"]}`,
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
			name:    "when the template reads a fact key that no gohai extension has",
			text:    `{{.Fact "acme.raid"}}`,
			wantErr: `unknown fact key "acme.raid"`,
		},
		{name: "when the template does not parse", text: "{{.Vars", wantErr: "parse template"},
		{name: "when a var is missing", text: "{{.Vars.zone}}", wantErr: "render template"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := behavior.Render(tc.text, data)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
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

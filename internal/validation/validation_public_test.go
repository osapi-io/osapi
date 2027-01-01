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

package validation_test

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	_ "github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/internal/validation/rule"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// motdIn uses a validate tag a behavior declares, which the validator learns
// when the behavior is defined, after it started.
type motdIn struct {
	Text string `json:"text" validate:"motd_text"`
}

var _ = behavior.Define("motd", "Message of the day",
	behavior.Validator("motd_text",
		func(v string) bool { return !strings.Contains(v, "\x1b") },
		rule.Pattern("^[^\\x1b]*$"),
		"is not a valid message: it has an escape sequence"),
)

type ValidationPublicTestSuite struct {
	suite.Suite
}

func (s *ValidationPublicTestSuite) TearDownSubTest() {
	validation.ResetFIPSOnly()
}

type breaksBody struct {
	Target string `validate:"omitempty,max=3"`
}

type breaksInput struct {
	Name string     `validate:"required,max=3"`
	Body breaksBody `validate:"omitempty"`
}

type breaksOr struct {
	URL string `validate:"omitempty,startswith=nats://|startswith=tls://"`
}

type breaksItems struct {
	Names []string          `validate:"omitempty,dive,max=3"`
	Vars  map[string]string `validate:"omitempty,dive,no_linebreak"`
}

type breaksKeys struct {
	Vars  map[string]string   `validate:"omitempty,dive,keys,no_linebreak,endkeys,no_linebreak"`
	Lists map[string][]string `validate:"omitempty,dive,keys,max=3,endkeys,dive,max=1"`
}

type breaksKeysBody struct {
	Body *breaksKeys
}

type breaksUnknown struct {
	Name string `validate:"breaks_not_registered"`
}

// TestBreaks names the field and the rule that each input breaks, so a
// method's .Fails inputs can be held to its rules.
func (s *ValidationPublicTestSuite) TestBreaks() {
	tests := []struct {
		name string
		in   any
		want []string
	}{
		{
			name: "when the input is valid, it breaks nothing",
			in:   breaksInput{Name: "abc"},
			want: nil,
		},
		{
			name: "when fields break rules, each is named with its Go path",
			in:   breaksInput{Name: "abcd", Body: breaksBody{Target: "abcd"}},
			want: []string{"Name:max", "Body.Target:max"},
		},
		{
			name: "when a field breaks an OR of rules with a parameter, its first rule is named",
			in:   breaksOr{URL: "https://nats.example.com"},
			want: []string{"URL:startswith"},
		},
		{
			name: "when an item of a list or a map breaks a rule, the rule of the field is named",
			in: breaksItems{
				Names: []string{"abcd"},
				Vars:  map[string]string{"target": "a\nb"},
			},
			want: []string{"Names:max", "Vars:no_linebreak"},
		},
		{
			name: "when a key of a map breaks a rule of the keys, the rule of the keys is named",
			in:   breaksKeysBody{Body: &breaksKeys{Vars: map[string]string{"a\nb": "v"}}},
			want: []string{"Body.Vars:keys:no_linebreak"},
		},
		{
			name: "when a value of a map breaks a rule that the keys have too, the value's is named",
			in:   breaksKeys{Vars: map[string]string{"k": "a\nb"}},
			want: []string{"Vars:no_linebreak"},
		},
		{
			name: "when a key and its value break the same rule, each is named",
			in:   breaksKeys{Vars: map[string]string{"a\nb": "a\nb"}},
			want: []string{"Vars:keys:no_linebreak", "Vars:no_linebreak"},
		},
		{
			name: "when a key and an item of its list each break a rule, each is named",
			in:   breaksKeys{Lists: map[string][]string{"abcd": {"ab"}}},
			want: []string{"Lists:keys:max", "Lists:max"},
		},
		{
			name: "when the input is not a struct, it breaks nothing",
			in:   "x",
			want: nil,
		},
		{
			name: "when a tag has no validator, it breaks nothing",
			in:   breaksUnknown{Name: "x"},
			want: nil,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, validation.Breaks(tc.in))
		})
	}
}

func (s *ValidationPublicTestSuite) TestStruct() {
	type testStruct struct {
		Name  string `validate:"required"`
		Email string `validate:"required,email"`
	}
	type item struct {
		Port int `json:"port" validate:"min=1"`
	}
	type body struct {
		ObjectName string   `json:"object_name"       validate:"required_without=Content,excluded_with=Content"`
		Content    string   `json:"content,omitempty"`
		Tags       []string `json:"tags"              validate:"max=1"`
		Mode       string   `json:"mode"              validate:"omitempty,oneof=a b"`
		Code       string   `json:"code"              validate:"omitempty,len=2"`
		Count      int      `json:"count"             validate:"max=3"`
		Items      []item   `json:"items"             validate:"dive"`
		Note       string   `json:"-"                 validate:"omitempty,max=1"`
		Host       string   `json:"host"              validate:"omitempty,dns_name"`
		Other      string   `json:"other"             validate:"required_without=Nope"`
		Alt        string   `                         validate:"omitempty,excluded_with=Plain"`
		Plain      string
		Blob       string `json:"blob"`
		Digest     string `json:"digest"            validate:"required_with=Blob"`
	}
	type update struct {
		Body *body `json:"body"`
	}
	type inner struct {
		Port int `json:"port" validate:"min=1"`
	}
	type ZTags []string
	type tagged struct {
		ZTags `validate:"dive,min=2"`
	}
	type shapes struct {
		inner
		Labels map[string]item `json:"labels" validate:"dive"`
		Extra  any             `json:"extra"`
		List   any             `json:"list"   validate:"omitempty,dive"`
	}

	tests := []struct {
		name         string
		input        any
		validateFunc func(string, bool)
	}{
		{
			name: "when valid struct",
			input: testStruct{
				Name:  "test",
				Email: "test@example.com",
			},
			validateFunc: func(_ string, ok bool) {
				s.Equal(true, ok)
			},
		},
		{
			name: "when missing required field",
			input: testStruct{
				Email: "test@example.com",
			},
			validateFunc: func(errMsg string, ok bool) {
				s.Equal(false, ok)
				s.Contains(errMsg, "Name")
				s.Contains(errMsg, "required")
			},
		},
		{
			name:  "when a value passes a rule a behavior declares",
			input: motdIn{Text: "Back at 5pm."},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a value fails it, the message is the behavior's",
			input: motdIn{Text: "\x1b[31mred"},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Contains(errMsg, "is not a valid message: it has an escape sequence")
			},
		},
		{
			name:  "when two fields exclude each other, the message names both by their JSON names",
			input: update{Body: &body{ObjectName: "a", Content: "b", Other: "c"}},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal(
					"body.object_name: give body.object_name or content, not both (rule excluded_with)",
					errMsg,
				)
			},
		},
		{
			name:  "when a field that another needs is given alone, the message names the other",
			input: update{Body: &body{Content: "b", Other: "c", Blob: "x"}},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal(
					"body.digest: is required when blob is given (rule required_with)",
					errMsg,
				)
			},
		},
		{
			name:  "when neither of two fields is given, the message says which",
			input: update{Body: &body{}},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal(
					"body.object_name: is required when content is not given (rule required_without); "+
						"body.other: is required when Nope is not given (rule required_without)",
					errMsg,
				)
			},
		},
		{
			name: "when values break limits, each message says the limit in its unit",
			input: update{Body: &body{
				Content: "b",
				Other:   "c",
				Tags:    []string{"a", "b"},
				Mode:    "c",
				Code:    "abc",
				Count:   4,
				Items:   []item{{Port: 1}, {Port: 0}},
				Note:    "ab",
				Host:    "-x",
				Alt:     "x",
				Plain:   "y",
			}},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal(
					"body.tags: has more than 1 items (rule max); "+
						"body.mode: is not one of: a b (rule oneof); "+
						"body.code: has not 2 characters (rule len); "+
						"body.count: is more than 3 (rule max); "+
						"body.items[1].port: is less than 1 (rule min); "+
						"body.Note: has more than 1 characters (rule max); "+
						`body.host: "-x" is not a valid hostname: labels of 1 to 63 letters, `+
						"digits and dashes, not starting or ending with a dash (rule dns_name); "+
						"body.Alt: give body.Alt or Plain, not both (rule excluded_with)",
					errMsg,
				)
			},
		},
		{
			name: "when a map key has a dot, the path keeps the key whole",
			input: shapes{
				inner:  inner{Port: 1},
				Labels: map[string]item{"a.b": {Port: 0}},
			},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("labels[a.b].port: is less than 1 (rule min)", errMsg)
			},
		},
		{
			name:  "when an any field holds a struct, the path keeps the names of the struct",
			input: shapes{inner: inner{Port: 1}, Extra: item{Port: 0}},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("extra.Port: is less than 1 (rule min)", errMsg)
			},
		},
		{
			name:  "when an any field holds a list, the path keeps the index and the names of its items",
			input: shapes{inner: inner{Port: 1}, List: []item{{Port: 0}}},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("list[0].Port: is less than 1 (rule min)", errMsg)
			},
		},
		{
			name:  "when an embedded type is not a struct, it keeps its name, as in JSON",
			input: tagged{ZTags: ZTags{"a"}},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("ZTags[0]: has fewer than 2 characters (rule min)", errMsg)
			},
		},
		{
			name:  "when a struct is embedded, its fields have no name of their own, as in JSON",
			input: shapes{},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("port: is less than 1 (rule min)", errMsg)
			},
		},
		{
			name:  "when the input is nil, it is refused, not a panic",
			input: nil,
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Contains(errMsg, "validator: (nil)")
			},
		},
		{
			name:  "when the input is not a struct, it is refused, not a panic",
			input: 5,
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Contains(errMsg, "validator: (nil int)")
			},
		},
		{
			name: "when invalid email",
			input: testStruct{
				Name:  "test",
				Email: "not-an-email",
			},
			validateFunc: func(errMsg string, ok bool) {
				s.Equal(false, ok)
				s.Contains(errMsg, "Email")
				s.Contains(errMsg, "email")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Struct(context.Background(), tt.input))
		})
	}
}

func (s *ValidationPublicTestSuite) TestVar() {
	tests := []struct {
		name         string
		field        any
		tag          string
		validateFunc func(string, bool)
	}{
		{
			name:  "when valid field",
			field: "hello",
			tag:   "required",
			validateFunc: func(_ string, ok bool) {
				s.Equal(true, ok)
			},
		},
		{
			name:  "when empty required field",
			field: "",
			tag:   "required",
			validateFunc: func(errMsg string, ok bool) {
				s.Equal(false, ok)
				s.Contains(errMsg, "required")
			},
		},
		{
			name:  "when invalid email",
			field: "not-an-email",
			tag:   "email",
			validateFunc: func(errMsg string, ok bool) {
				s.Equal(false, ok)
				s.Contains(errMsg, "email")
			},
		},
		{
			name:  "when a value is too short, the message is a sentence with no field",
			field: "a",
			tag:   "min=2",
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("the value has fewer than 2 characters (rule min)", errMsg)
			},
		},
		{
			name:  "when a rule names a field and there is no struct, the message names it as given",
			field: "",
			tag:   "required_without=Content",
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal(
					"the value is required when Content is not given (rule required_without)",
					errMsg,
				)
			},
		},
		{
			name:  "when a rule has no sentence of its own, the message names the rule",
			field: "x",
			tag:   "email",
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("the value is not valid (rule email)", errMsg)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Var(context.Background(), tt.field, tt.tag))
		})
	}
}

// TestEnum: the enum rule is the Valid of the field's type, and a value it
// refuses names each value of the type.
func (s *ValidationPublicTestSuite) TestEnum() {
	type deploy struct {
		ContentType types.ContentType   `validate:"required,enum"`
		Others      []types.ContentType `validate:"omitempty,dive,enum"`
	}
	tests := []struct {
		name         string
		field        any
		tag          string
		validateFunc func(string, bool)
	}{
		{
			name:  "when the value is one of its type",
			field: deploy{ContentType: types.ContentTemplate, Others: []types.ContentType{"raw"}},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when the value is not one of its type",
			field: deploy{ContentType: "zip"},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Contains(errMsg, `"zip" is not one of raw, template`)
			},
		},
		{
			name:  "when an item is not one of its type",
			field: deploy{ContentType: types.ContentRaw, Others: []types.ContentType{"zip"}},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Contains(errMsg, "Others[0]")
			},
		},
		{
			name:  "when the type is not a closed set",
			field: "raw",
			tag:   "enum",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.tag != "" {
				tt.validateFunc(validation.Var(context.Background(), tt.field, tt.tag))

				return
			}
			tt.validateFunc(validation.Struct(context.Background(), tt.field))
		})
	}
}

// pair is a list whose type says what is wrong with it.
type pair []string

// Problem is why p is not a pair, or "".
func (p pair) Problem() string {
	if len(p) != 2 {
		return "it is not a pair"
	}

	return ""
}

// TestNoProblem: the no_problem rule is the Problem of the field's type, and
// the error has its text.
func (s *ValidationPublicTestSuite) TestNoProblem() {
	tests := []struct {
		name         string
		field        any
		validateFunc func(msg string, ok bool)
	}{
		{
			name:         "when the type finds no problem, it is taken",
			field:        pair{"a", "b"},
			validateFunc: func(_ string, ok bool) { s.True(ok) },
		},
		{
			name:  "when the type finds a problem, the error has it",
			field: pair{"a"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "it is not a pair (rule no_problem)")
			},
		},
		{
			name:  "when the type has no Problem, it is refused",
			field: []string{"a", "b"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "its type has no Problem")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(validation.Var(s.T().Context(), tc.field, "no_problem"))
		})
	}
}

func (s *ValidationPublicTestSuite) TestAlphanumOrFact() {
	tests := []struct {
		name         string
		field        string
		validateFunc func(bool)
	}{
		{
			name:  "when alphanumeric value",
			field: "eth0",
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name:  "when fact reference",
			field: "@fact.interface.primary",
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name:  "when a list field of a gohai extension",
			field: "@fact.test.raid.disks",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when non-alphanum non-fact value",
			field: "eth-0!",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when empty value",
			field: "",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when partial fact prefix",
			field: "@fact",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when at-sign without fact",
			field: "@notfact.x",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when unknown fact key",
			field: "@fact.primary_interface",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when custom.mykey, a fact key that no gohai extension has",
			field: "@fact.custom.mykey",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "required,alphanum_or_fact")
			tt.validateFunc(ok)
		})
	}
}

func (s *ValidationPublicTestSuite) TestInterfaceName() {
	tests := []struct {
		name  string
		field string
		want  bool
	}{
		{name: "when a plain name", field: "eth0", want: true},
		{name: "when a name with a dash", field: "br-lan", want: true},
		{name: "when a VLAN name with a dot", field: "eth0.100", want: true},
		{name: "when 15 characters", field: "abcdefghijklmno", want: true},
		{name: "when a known fact", field: "@fact.interface.primary", want: true},
		{name: "when 16 characters", field: "abcdefghijklmnop"},
		{name: "when it starts with a dot", field: ".eth0"},
		{name: "when it starts with a dash", field: "-eth0"},
		{name: "when it has a slash", field: "../shadow"},
		{name: "when it has a semicolon", field: "eth0;reboot"},
		{name: "when an unknown fact", field: "@fact.nonexistent"},
		{name: "when dns- is in it but not first", field: "eth-dns-0", want: true},
		{name: "when -routes is in it but not last", field: "a-routes0", want: true},
		{name: "when it starts with dns-, the name of a DNS file", field: "dns-eth0"},
		{name: "when it ends with -routes, the name of a routes file", field: "eth0-routes"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "required,interface_name")
			s.Equal(tt.want, ok)
		})
	}
}

func (s *ValidationPublicTestSuite) TestIpOrFact() {
	tests := []struct {
		name         string
		field        string
		validateFunc func(bool)
	}{
		{
			name:  "when valid IPv4",
			field: "1.1.1.1",
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name:  "when valid IPv6",
			field: "::1",
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name:  "when fact reference",
			field: "@fact.fqdn",
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name:  "when the whole fact of a gohai extension, an object",
			field: "@fact.test.raid",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when fact interface primary",
			field: "@fact.interface.primary",
			validateFunc: func(got bool) {
				s.Equal(true, got)
			},
		},
		{
			name:  "when invalid address",
			field: "not-an-ip",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when empty value",
			field: "",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when partial fact prefix",
			field: "@fact",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when at-sign without fact",
			field: "@notfact.x",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when unknown fact key",
			field: "@fact.primary_interface",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
		{
			name:  "when custom.mykey, a fact key that no gohai extension has",
			field: "@fact.custom.mykey",
			validateFunc: func(got bool) {
				s.Equal(false, got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "required,ip_or_fact")
			tt.validateFunc(ok)
		})
	}
}

func (s *ValidationPublicTestSuite) TestCalendar() {
	tests := []struct {
		name         string
		field        string
		contains     []string
		validateFunc func(string, bool)
	}{
		{
			name:  "when daily at 2am",
			field: "*-*-* 02:00:00",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when weekdays at 8am",
			field: "Mon..Fri 08:00",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a shorthand",
			field: "daily",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when every 15 minutes",
			field: "*:0/15",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a time zone",
			field: "*-*-* 02:00 UTC",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a time zone has an underscore",
			field: "Mon..Fri 08:00 America/Los_Angeles",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when empty",
			field: "",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when it starts with a dash",
			field: "--help",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when it has a line break",
			field: "daily\nExecStart=/bin/x",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when it has a character a calendar does not have",
			field: "daily; rm",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when it is over 255 characters",
			field: strings.Repeat("a", 256),
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when invalid shows hint in struct validation",
			field: "-1",
			contains: []string{
				"calendar",
				"is not a valid calendar",
			},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Contains(errMsg, "calendar")
				s.Contains(errMsg, "is not a valid calendar")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if len(tt.contains) > 0 {
				// Test through Struct() to verify hint formatting.
				type calendarReq struct {
					Schedule string `validate:"required,calendar"`
				}

				tt.validateFunc(
					validation.Struct(context.Background(), calendarReq{Schedule: tt.field}),
				)
			} else {
				tt.validateFunc(validation.Var(context.Background(), tt.field, "calendar"))
			}
		})
	}
}

func (s *ValidationPublicTestSuite) TestAPIHTTPS() {
	type install struct {
		URL            string
		TLSCredentials []string `validate:"omitempty,api_https"`
	}
	type noURL struct {
		TLSCredentials []string `validate:"omitempty,api_https"`
	}
	tests := []struct {
		name         string
		in           any
		validateFunc func(string, bool)
	}{
		{
			name: "when api has an https URL, it passes",
			in:   install{URL: "https://ops.example.com", TLSCredentials: []string{"api", "nats"}},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name: "when the servers have no api, an http URL passes",
			in:   install{URL: "http://ops.example.com", TLSCredentials: []string{"nats"}},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name: "when api has an http URL, it is an api_https error",
			in:   install{URL: "http://ops.example.com", TLSCredentials: []string{"api"}},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "api needs an https URL")
			},
		},
		{
			name: "when api has no URL field, it is an api_https error",
			in:   noURL{TLSCredentials: []string{"api"}},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "api needs an https URL")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Struct(context.Background(), tt.in))
		})
	}
}

func (s *ValidationPublicTestSuite) TestLimits() {
	type limits struct {
		Memory            string `validate:"omitempty,limit_size"`
		MemoryReservation string `validate:"omitempty,limit_size,limit_reserve"`
		CPUs              string `validate:"omitempty,limit_cpus"`
	}
	tests := []struct {
		name         string
		in           limits
		validateFunc func(string, bool)
	}{
		{
			name: "when each limit is in its form, it passes",
			in:   limits{Memory: "1G", MemoryReservation: "512M", CPUs: "0.25"},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name: "when the reservation is the memory, it passes",
			in:   limits{Memory: "1024M", MemoryReservation: "1G", CPUs: "2"},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name: "when a reservation has no memory, it passes",
			in:   limits{MemoryReservation: "64T"},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name: "when a size has a unit that is not one, it is a size error",
			in:   limits{Memory: "512MB"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"512MB" is not a size`)
			},
		},
		{
			name: "when a size is 0, it is a size error",
			in:   limits{Memory: "0"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "is not a size")
			},
		},
		{
			name: "when the reservation is over the memory, it is a reserve error",
			in:   limits{Memory: "512M", MemoryReservation: "1G"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"1G" is more than the memory of the limits`)
			},
		},
		{
			name: "when the memory is too large for bytes, it is a size error",
			in:   limits{Memory: "99999999T"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"99999999T" is not a size`)
			},
		},
		{
			name: "when the memory is 2^63 bytes, it is a size error",
			in:   limits{Memory: "8388608T"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"8388608T" is not a size`)
			},
		},
		{
			name: "when the memory is under 2^63 bytes, it passes",
			in:   limits{Memory: "8388607T"},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name: "when the memory is not a size, it counts as 0 for the reservation",
			in:   limits{Memory: "1X", MemoryReservation: "1K"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "is more than the memory")
			},
		},
		{
			name: "when the CPUs have three decimals, it is a CPUs error",
			in:   limits{CPUs: "1.125"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"1.125" is not a count of CPUs`)
			},
		},
		{
			name: "when the CPUs are 0, it is a CPUs error",
			in:   limits{CPUs: "0.00"},
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "is not a count of CPUs")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Struct(context.Background(), tt.in))
		})
	}
}

func (s *ValidationPublicTestSuite) TestGoDuration() {
	tests := []struct {
		name         string
		field        string
		contains     []string
		validateFunc func(string, bool)
	}{
		{
			name:  "when valid duration 30s passes",
			field: "30s",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when valid duration 5m passes",
			field: "5m",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when valid duration 1h passes",
			field: "1h",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when valid duration 720h passes",
			field: "720h",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when invalid duration 7d fails",
			field: "7d",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when a negative duration -1h fails",
			field: "-1h",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when a zero duration 0s passes",
			field: "0s",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when invalid duration abc fails",
			field: "abc",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when empty string passes with omitempty",
			field: "",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when invalid duration shows hint in struct validation",
			field: "7d",
			contains: []string{
				"go_duration",
				"is not a valid Go duration",
			},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Contains(errMsg, "go_duration")
				s.Contains(errMsg, "is not a valid Go duration")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if len(tt.contains) > 0 {
				// Test through Struct() to verify hint formatting.
				type durationReq struct {
					MaxAge string `validate:"required,go_duration"`
				}

				tt.validateFunc(
					validation.Struct(context.Background(), durationReq{MaxAge: tt.field}),
				)
			} else if tt.field == "" {
				// Test empty string with omitempty. Validation should pass.
				tt.validateFunc(
					validation.Var(context.Background(), tt.field, "omitempty,go_duration"),
				)
			} else {
				tt.validateFunc(validation.Var(context.Background(), tt.field, "go_duration"))
			}
		})
	}
}

func (s *ValidationPublicTestSuite) TestPositiveDuration() {
	const hint = "is not a duration of more than zero, such as 1h"
	tests := []struct {
		name         string
		field        string
		validateFunc func(msg string, ok bool)
	}{
		{
			name:  "when a duration above zero passes",
			field: "30s",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a zero duration fails",
			field: "0s",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, hint)
			},
		},
		{
			name:  "when a negative duration fails",
			field: "-1m",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, hint)
			},
		},
		{
			name:  "when an empty duration fails",
			field: "",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "positive_duration")
			},
		},
		{
			name:  "when text that is no duration fails",
			field: "7d",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, hint)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			type durationReq struct {
				Wait string `validate:"positive_duration"`
			}

			tt.validateFunc(validation.Struct(context.Background(), durationReq{Wait: tt.field}))
		})
	}
}

func (s *ValidationPublicTestSuite) TestMinDuration() {
	tests := []struct {
		name         string
		field        string
		tag          string
		validateFunc func(msg string, ok bool)
	}{
		{
			name:  "when a duration of the bound passes",
			field: "1m",
			tag:   "min_duration=1m",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a duration above the bound passes",
			field: "10m",
			tag:   "min_duration=1m",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a duration under the bound fails",
			field: "1s",
			tag:   "min_duration=1m",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"1s" is not a duration of 1m or more`)
			},
		},
		{
			name:  "when text that is no duration fails",
			field: "7d",
			tag:   "min_duration=1m",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"7d" is not a duration of 1m or more`)
			},
		},
		{
			name:  "when the bound is no duration, each value fails",
			field: "10m",
			tag:   "min_duration=x",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"10m" is not a duration of x or more`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Var(context.Background(), tt.field, tt.tag))
		})
	}
}

func (s *ValidationPublicTestSuite) TestPackageVersion() {
	for version, want := range map[string]bool{
		"8.5.0-2ubuntu10":  true,
		"1:2.3+dfsg-1~bpo": true,
		"-1":               false,
		"1 2":              false,
		"1;reboot":         false,
		"":                 false,
	} {
		s.Run(version, func() {
			_, ok := validation.Var(context.Background(), version, "package_version")
			s.Equal(want, ok)
		})
	}

	type req struct {
		Version string `validate:"omitempty,package_version"`
	}
	errMsg, ok := validation.Struct(context.Background(), req{Version: "-x"})
	s.False(ok)
	s.Contains(errMsg, "not a valid package version")
}

func (s *ValidationPublicTestSuite) TestTimezoneName() {
	for name, want := range map[string]bool{
		"UTC":                            true,
		"America/Argentina/Buenos_Aires": true,
		"Etc/GMT+5":                      true,
		"America/Port-au-Prince":         true,
		"../../etc/passwd":               false,
		"-UTC":                           false,
		"/UTC":                           false,
		"America//New_York":              false,
		"UTC;reboot":                     false,
		"":                               false,
	} {
		s.Run(name, func() {
			_, ok := validation.Var(context.Background(), name, "timezone_name")
			s.Equal(want, ok)
		})
	}

	type tzReq struct {
		Timezone string `validate:"required,timezone_name"`
	}
	errMsg, ok := validation.Struct(context.Background(), tzReq{Timezone: "a b"})
	s.False(ok)
	s.Contains(errMsg, "not a valid timezone name")
}

func (s *ValidationPublicTestSuite) TestResourceName() {
	tests := []struct {
		name  string
		field string
		valid bool
	}{
		{name: "when alphanumeric", field: "backup", valid: true},
		{name: "when it has hyphens and underscores", field: "nightly_db-backup", valid: true},
		{name: "when it has digits", field: "backup2", valid: true},
		{name: "when it is a traversal", field: "../../etc/passwd", valid: false},
		{name: "when it has a slash", field: "a/b", valid: false},
		{name: "when it has a dot", field: "backup.sh", valid: false},
		{name: "when it has a space", field: "my backup", valid: false},
		{name: "when empty", field: "", valid: false},
		// A leading hyphen is accepted, matching the providers' own validName.
		// The name only ever becomes a path segment, never a command argument,
		// so there is no option to be mistaken for.
		{name: "when it starts with a hyphen", field: "-rf", valid: true},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "resource_name")
			s.Equal(tt.valid, ok)
		})
	}

	s.Run("invalid name shows hint through struct validation", func() {
		type nameReq struct {
			Name string `validate:"required,resource_name"`
		}

		errMsg, ok := validation.Struct(context.Background(), nameReq{Name: "../etc/passwd"})
		s.False(ok)
		s.Contains(errMsg, "resource_name")
		s.Contains(errMsg, "not a valid name")
	})
}

// TestExtensionName checks the rule extension_name: <vendor>.<name>.
func (s *ValidationPublicTestSuite) TestExtensionName() {
	type nameReq struct {
		Name string `validate:"required,extension_name"`
	}
	tests := []struct {
		name         string
		field        string
		validateFunc func(msg string, ok bool)
	}{
		{
			name:  "when the name is two words with a dot, it is valid",
			field: "acme.backup2",
			validateFunc: func(msg string, ok bool) {
				s.True(ok)
				s.Empty(msg)
			},
		},
		{
			name:  "when the name has no dot, it is the name of a built-in, and it is refused",
			field: "sysctl",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"sysctl" is not the name of an extension, <vendor>.<name>`)
			},
		},
		{
			name:  "when the name has two dots, it is refused",
			field: "acme.backup.v2",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when the name has a capital letter, it is refused",
			field: "Acme.backup",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when the vendor has a hyphen, it is a gohai collector, and it is valid",
			field: "acme-corp.raid",
			validateFunc: func(msg string, ok bool) {
				s.True(ok)
				s.Empty(msg)
			},
		},
		{
			name:  "when the name has an underscore, it is a gohai collector, and it is valid",
			field: "acme.raid_health",
			validateFunc: func(msg string, ok bool) {
				s.True(ok)
				s.Empty(msg)
			},
		},
		{
			name:  "when a word starts with a digit, it is a gohai collector, and it is valid",
			field: "acme.2backup",
			validateFunc: func(msg string, ok bool) {
				s.True(ok)
				s.Empty(msg)
			},
		},
		{
			name:  "when the name ends in a hyphen, it is a reconciler, and it is valid",
			field: "acme.backup-",
			validateFunc: func(msg string, ok bool) {
				s.True(ok)
				s.Empty(msg)
			},
		},
		{
			name:  "when the vendor has an underscore, it is refused",
			field: "acme_corp.raid",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when a word starts with a hyphen, it is refused",
			field: "acme.-backup",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(validation.Struct(context.Background(), nameReq{Name: tc.field}))
		})
	}
}

// TestInputRules runs the rules that a behavior's input takes so that the
// API, not the host, refuses a value that needs no host to refuse:
// no_option, dir_mode, clean_path and env_name.
func (s *ValidationPublicTestSuite) TestInputRules() {
	tests := []struct {
		name         string
		tag          string
		field        string
		validateFunc func(msg string, ok bool)
	}{
		{
			name:  "when a name does not start with a dash, no_option takes it",
			tag:   "no_option",
			field: "backup",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a name starts with a dash, no_option refuses it",
			tag:   "no_option",
			field: "--now",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"--now" starts with a dash`)
			},
		},
		{
			name:  "when a mode has the setgid bit, dir_mode takes it",
			tag:   "dir_mode",
			field: "2770",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a mode has three digits, dir_mode takes it",
			tag:   "dir_mode",
			field: "755",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a mode has the setuid bit, dir_mode refuses it",
			tag:   "dir_mode",
			field: "4755",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "a directory takes only setgid")
			},
		},
		{
			name:  "when a mode has the sticky bit, dir_mode refuses it",
			tag:   "dir_mode",
			field: "1777",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when a path is absolute and clean, clean_path takes it",
			tag:   "clean_path",
			field: "/var/lib/app",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a path has a .. part, clean_path refuses it",
			tag:   "clean_path",
			field: "/var/lib/../app",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "is not an absolute, clean path")
			},
		},
		{
			name:  "when a path ends with a slash, clean_path refuses it",
			tag:   "clean_path",
			field: "/var/lib/",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when a path is relative, clean_path refuses it",
			tag:   "clean_path",
			field: "var/lib",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "when a name is letters, digits and _, env_name takes it",
			tag:   "env_name",
			field: "APP_PORT2",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a pattern has a star, name_pattern takes it",
			tag:   "name_pattern",
			field: "nginx*",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a pattern has an open class, name_pattern refuses it",
			tag:   "name_pattern",
			field: "[",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"[" is not a pattern`)
			},
		},
		{
			name:  "when a name starts with a digit, env_name refuses it",
			tag:   "env_name",
			field: "1X",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"1X" is not an environment variable name`)
			},
		},
		{
			name:  "when a SHA-256 is 64 lowercase hex digits, sha256_hex takes it",
			tag:   "sha256_hex",
			field: strings.Repeat("9b", 32),
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a SHA-256 is in capitals, sha256_hex refuses it, and says why",
			tag:   "sha256_hex",
			field: strings.Repeat("9B", 32),
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, "is not a SHA-256: 64 digits and lowercase letters from a to f")
			},
		},
		{
			name:  "when a name is a built-in, behavior_name takes it",
			tag:   "behavior_name",
			field: "sysctl",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a name is an extension, behavior_name takes it",
			tag:   "behavior_name",
			field: "acme.hello",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when a name is a path, behavior_name refuses it, and says why",
			tag:   "behavior_name",
			field: "../hello",
			validateFunc: func(msg string, ok bool) {
				s.False(ok)
				s.Contains(msg, `"../hello" is not the name of a behavior: a built-in`)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Var(context.Background(), tt.field, tt.tag))
		})
	}
}

func (s *ValidationPublicTestSuite) TestNATSName() {
	tests := []struct {
		name  string
		field string
		valid bool
	}{
		{
			name:  "when it has letters, digits, hyphens and underscores",
			field: "agent-registry_2",
			valid: true,
		},
		{name: "when it has a dot", field: "agent.registry", valid: false},
		{name: "when it has a space", field: "agent registry", valid: false},
		{name: "when it has a wildcard", field: "agent-*", valid: false},
		{name: "when it has a slash", field: "agent/registry", valid: false},
		{name: "when empty", field: "", valid: false},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "nats_name")
			s.Equal(tt.valid, ok)
		})
	}

	s.Run("an invalid name shows the hint", func() {
		errMsg, ok := validation.Var(context.Background(), "bad name", "nats_name")
		s.False(ok)
		s.Contains(errMsg, "not a valid NATS bucket name")
	})
}

// TestPathNames holds the rules of what a hand-written route's path names:
// a service, a systemd unit, an SSH key.
func (s *ValidationPublicTestSuite) TestPathNames() {
	tests := []struct {
		name  string
		tag   string
		field string
		valid bool
		hint  string
	}{
		{name: "when a service name is plain", tag: "service_name", field: "nginx", valid: true},
		{
			name:  "when a service name has an instance",
			tag:   "service_name",
			field: "getty@tty1",
			valid: true,
		},
		{
			name:  "when a service name has a space",
			tag:   "service_name",
			field: "nginx reboot",
			hint:  "not a valid service name",
		},
		{
			name:  "when a service name has a slash",
			tag:   "service_name",
			field: "../nginx",
			hint:  "not a valid service name",
		},
		{
			name:  "when a unit name has its type",
			tag:   "unit_name",
			field: "nginx.service",
			valid: true,
		},
		{
			name:  "when a unit name is a user's",
			tag:   "unit_name",
			field: "user@1000.service",
			valid: true,
		},
		{
			name:  "when a unit name has a semicolon",
			tag:   "unit_name",
			field: "nginx;reboot",
			hint:  "not a valid systemd unit name",
		},
		{
			name:  "when a fingerprint is SHA256",
			tag:   "ssh_fingerprint",
			field: "SHA256:fs7cRe+Lieb9g9TQ7a4HbYTDyVWnO8tXg6D9H2cAWIY",
			valid: true,
		},
		{
			name:  "when a certificate fingerprint is the hex of a SHA-256",
			tag:   "cert_fingerprint",
			field: "SHA256:" + strings.Repeat("0a", 32),
			valid: true,
		},
		{
			name:  "when a certificate fingerprint has no SHA256:",
			tag:   "cert_fingerprint",
			field: strings.Repeat("0a", 32),
			hint:  "not a valid certificate fingerprint",
		},
		{
			name:  "when a certificate fingerprint is too short",
			tag:   "cert_fingerprint",
			field: "SHA256:0a",
			hint:  "not a valid certificate fingerprint",
		},
		{
			name:  "when a fingerprint is MD5",
			tag:   "ssh_fingerprint",
			field: "MD5:ab:cd",
			hint:  "not a valid SSH key fingerprint",
		},
		{name: "when an image is a reference", tag: "image_ref", field: "alpine:3.20", valid: true},
		{
			name:  "when an image is an option",
			tag:   "image_ref",
			field: "--all-tags",
			hint:  "--all-tags",
		},
		{
			name:  "when a port maps host to container",
			tag:   "port_mapping",
			field: "8080:80",
			valid: true,
		},
		{name: "when a port has no host", tag: "port_mapping", field: "80", hint: "80"},
		{
			name:  "when a bind mount is two absolute paths",
			tag:   "volume_mapping",
			field: "/a:/b",
			valid: true,
		},
		{
			name:  "when a bind mount is a named volume",
			tag:   "volume_mapping",
			field: "data:/b",
			hint:  "data:/b",
		},
		{name: "when a hostname is a name", tag: "dns_name", field: "box.example", valid: true},
		{
			name:  "when a hostname is an option",
			tag:   "dns_name",
			field: "-x",
			hint:  "not a valid hostname",
		},
		{
			name:  "when a port is above 65535",
			tag:   "port_mapping",
			field: "70000:80",
			hint:  "1 to 65535",
		},
		{name: "when a port is 0", tag: "port_mapping", field: "0:0", hint: "1 to 65535"},
		{
			name:  "when a port mapping is the highest ports",
			tag:   "port_mapping",
			field: "65535:1",
			valid: true,
		},
		{
			name:  "when a hostname has an empty label",
			tag:   "dns_name",
			field: "a..b",
			hint:  "not a valid hostname",
		},
		{
			name:  "when a label ends with a dash",
			tag:   "dns_name",
			field: "a-.b",
			hint:  "not a valid hostname",
		},
		{
			name:  "when a hostname ends with a dash",
			tag:   "dns_name",
			field: "box-",
			hint:  "not a valid hostname",
		},
		{
			name:  "when a label is longer than 63 characters",
			tag:   "dns_name",
			field: strings.Repeat("a", 64) + ".example",
			hint:  "not a valid hostname",
		},
		{
			name:  "when a hostname has labels of 63 characters",
			tag:   "dns_name",
			field: strings.Repeat("a", 63) + ".example",
			valid: true,
		},
		{
			name:  "when a service name is an option",
			tag:   "service_name",
			field: "--now",
			hint:  "not a valid service name",
		},
		{
			name:  "when a unit name is an option",
			tag:   "unit_name",
			field: "-H",
			hint:  "not a valid systemd unit name",
		},
		{
			name:  "when a unit name is the root mount",
			tag:   "unit_name",
			field: "-.mount",
			valid: true,
		},
		{
			name:  "when a bind mount climbs with ..",
			tag:   "volume_mapping",
			field: "/..:/x",
			hint:  "/..:/x",
		},
		{
			name:  "when a bind mount has .. in a path",
			tag:   "volume_mapping",
			field: "/srv/../etc:/x",
			hint:  "/srv/../etc:/x",
		},
		{
			name:  "when a bind mount has a newline",
			tag:   "volume_mapping",
			field: "/a\n:/b",
			hint:  "not a bind mount",
		},
		{
			name:  "when a bind mount path has dots in a name",
			tag:   "volume_mapping",
			field: "/srv/a..b:/x",
			valid: true,
		},
		{
			name:  "when a fingerprint has no digest",
			tag:   "ssh_fingerprint",
			field: "SHA256:",
			hint:  "not a valid SSH key fingerprint",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			msg, ok := validation.Var(context.Background(), tt.field, tt.tag)
			s.Equal(tt.valid, ok)
			if !tt.valid {
				s.Contains(msg, tt.hint)
			}
		})
	}
}

func (s *ValidationPublicTestSuite) TestPackageName() {
	tests := []struct {
		name  string
		field string
		valid bool
	}{
		{name: "when a plain name", field: "nginx", valid: true},
		{name: "when a name with a plus and a dot", field: "libstdc++6.0", valid: true},
		{name: "when a name with an architecture", field: "nginx:amd64", valid: true},
		{name: "when a name with a version", field: "nginx=1.24.0-1~deb12u1", valid: true},
		{
			name:  "when it starts with a hyphen, which reads as an option",
			field: "-oDpkg::Pre-Invoke::=x",
			valid: false,
		},
		{name: "when it starts with a dot", field: ".hidden", valid: false},
		{name: "when it has a space", field: "nginx curl", valid: false},
		{name: "when it has a slash", field: "../nginx", valid: false},
		{name: "when empty", field: "", valid: false},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "package_name")
			s.Equal(tt.valid, ok)
		})
	}

	s.Run("an invalid name shows its hint through struct validation", func() {
		type pkgReq struct {
			Name string `validate:"required,package_name"`
		}

		errMsg, ok := validation.Struct(context.Background(), pkgReq{Name: "-y"})
		s.False(ok)
		s.Contains(errMsg, "not a valid package name")
	})
}

func (s *ValidationPublicTestSuite) TestContainerID() {
	tests := []struct {
		name  string
		field string
		valid bool
	}{
		{name: "when a short id", field: "a1b2c3d4e5f6", valid: true},
		{name: "when a name with a dot", field: "web.1", valid: true},
		{name: "when a name with a hyphen", field: "web-01", valid: true},
		{name: "when it starts with a hyphen", field: "-f", valid: false},
		{name: "when it starts with a dot", field: ".hidden", valid: false},
		{name: "when it has a slash", field: "a/b", valid: false},
		{name: "when empty", field: "", valid: false},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "container_id")
			s.Equal(tt.valid, ok)
		})
	}

	s.Run("invalid id shows hint through struct validation", func() {
		type idReq struct {
			ID string `validate:"required,container_id"`
		}

		errMsg, ok := validation.Struct(context.Background(), idReq{ID: "-f"})
		s.False(ok)
		s.Contains(errMsg, "container_id")
		s.Contains(errMsg, "not a valid container name or ID")
	})
}

func (s *ValidationPublicTestSuite) TestNoLinebreak() {
	tests := []struct {
		name         string
		field        string
		validateFunc func(bool)
	}{
		{
			name:  "when simple value",
			field: "1",
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name:  "when value contains newline",
			field: "1\nkernel.modprobe = /tmp/evil",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name:  "when value contains carriage return",
			field: "1\r\nkernel.modprobe = /tmp/evil",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "no_linebreak")
			tt.validateFunc(ok)
		})
	}

	s.Run("invalid value shows hint through struct validation", func() {
		type valueReq struct {
			Value string `validate:"required,no_linebreak"`
		}

		errMsg, ok := validation.Struct(
			context.Background(),
			valueReq{Value: "1\nkernel.modprobe = /tmp/evil"},
		)
		s.False(ok)
		s.Contains(errMsg, "no_linebreak")
		s.Contains(errMsg, "must not contain line breaks")
	})
}

func (s *ValidationPublicTestSuite) TestSigningKey() {
	tests := []struct {
		name         string
		field        string
		validateFunc func(bool)
	}{
		{
			name:  "when exactly the minimum length",
			field: strings.Repeat("a", validation.MinSigningKeyLen),
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name:  "when one character under the minimum",
			field: strings.Repeat("a", validation.MinSigningKeyLen-1),
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name:  "when empty",
			field: "",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "signing_key")
			tt.validateFunc(ok)
		})
	}

	s.Run("short key shows hint through struct validation", func() {
		type keyReq struct {
			SigningKey string `validate:"required,signing_key"`
		}

		errMsg, ok := validation.Struct(context.Background(), keyReq{SigningKey: "too-short"})
		s.False(ok)
		s.Contains(errMsg, "signing_key")
		s.Contains(errMsg, "openssl rand -hex 32")
	})
}

func (s *ValidationPublicTestSuite) TestSuiteProblem() {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	enc, err := pki.GenerateEncryptionKey()
	s.Require().NoError(err)
	encPub, err := enc.Public()
	s.Require().NoError(err)
	b64 := base64.StdEncoding.EncodeToString
	sig := pki.Sign(priv, []byte("x"))

	type join struct {
		PublicKey     string `validate:"required,suite_signing_key"`
		EncryptionKey string `validate:"required,suite_encryption_key"`
		Signature     string `validate:"required,suite_signature"`
	}
	valid := join{PublicKey: b64(pub), EncryptionKey: encPub, Signature: b64(sig)}

	tests := []struct {
		name         string
		change       func(j *join)
		wantContains []string
	}{
		{name: "keys and a signature of the hybrid suite pass", change: func(*join) {}},
		{
			name:   "a signing key of the size of an Ed25519 key is refused",
			change: func(j *join) { j.PublicKey = b64(make([]byte, 32)) },
			wantContains: []string{
				"(rule suite_signing_key)", "public key: unknown suite ID 0",
			},
		},
		{
			name:         "a signing key that is not base64 is refused",
			change:       func(j *join) { j.PublicKey = "!" },
			wantContains: []string{"it is not base64"},
		},
		{
			name:   "a signing key with one part cut is refused",
			change: func(j *join) { j.PublicKey = b64(pub[:33]) },
			wantContains: []string{
				"public key: 33 bytes, suite hybrid has 1985",
			},
		},
		{
			name: "an encryption key of a suite that the table does not have is refused",
			change: func(j *join) {
				raw, err := pki.EncryptionKeyEncoding.DecodeString(encPub)
				s.Require().NoError(err)
				j.EncryptionKey = pki.EncryptionKeyEncoding.EncodeToString(
					append([]byte{7}, raw[1:]...),
				)
			},
			wantContains: []string{
				"(rule suite_encryption_key)", "encryption key: unknown suite ID 7",
			},
		},
		{
			name:   "a signature with its ML-DSA-65 part cut is refused",
			change: func(j *join) { j.Signature = b64(sig[:65]) },
			wantContains: []string{
				"(rule suite_signature)", "signature: 65 bytes, suite hybrid has 3374",
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			j := valid
			tt.change(&j)
			errMsg, ok := validation.Struct(context.Background(), j)
			s.Equal(len(tt.wantContains) == 0, ok)
			for _, want := range tt.wantContains {
				s.Contains(errMsg, want)
			}
		})
	}
}

func (s *ValidationPublicTestSuite) TestNoFIPSOnly() {
	type jetStream struct {
		KeyFile string `validate:"omitempty,no_fips_only"`
	}

	tests := []struct {
		name         string
		fipsOnly     bool
		keyFile      string
		wantContains []string
	}{
		{name: "a key file outside FIPS 140-3 only mode passes", keyFile: "/var/lib/osapi/js.key"},
		{name: "no key file in FIPS 140-3 only mode passes", fipsOnly: true},
		{
			name:     "a key file in FIPS 140-3 only mode is refused, with what to do",
			fipsOnly: true,
			keyFile:  "/var/lib/osapi/js.key",
			wantContains: []string{
				"(rule no_fips_only)",
				"FIPS 140-3 only mode cannot encrypt the JetStream store",
				"Remove key_file, remove the store in store_dir, and join each agent again.",
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			validation.SetFIPSOnly(tt.fipsOnly)
			errMsg, ok := validation.Struct(context.Background(), jetStream{KeyFile: tt.keyFile})
			s.Equal(len(tt.wantContains) == 0, ok)
			for _, want := range tt.wantContains {
				s.Contains(errMsg, want)
			}
		})
	}
}

func (s *ValidationPublicTestSuite) TestSuite() {
	tests := []struct {
		name         string
		suite        string
		wantContains string
	}{
		{name: "the hybrid suite passes", suite: "hybrid"},
		{
			name:         "a suite that the table does not have is refused",
			suite:        "rsa",
			wantContains: `unknown suite "rsa"`,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			type crypto struct {
				Suite string `validate:"omitempty,suite"`
			}
			errMsg, ok := validation.Struct(context.Background(), crypto{Suite: tt.suite})
			s.Equal(tt.wantContains == "", ok)
			s.Contains(errMsg, tt.wantContains)
		})
	}
}

func (s *ValidationPublicTestSuite) TestAccountName() {
	tests := []struct {
		name         string
		field        string
		validateFunc func(bool)
	}{
		{
			name:  "when simple lowercase name",
			field: "john",
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name:  "when name with digits hyphen and underscore",
			field: "j0hn-doe_2",
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name:  "when machine account with trailing dollar sign",
			field: "host$",
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name:  "when exactly the maximum length",
			field: strings.Repeat("a", 32),
			validateFunc: func(got bool) {
				s.True(got)
			},
		},
		{
			name:  "when one character over the maximum length",
			field: strings.Repeat("a", 33),
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name:  "when name contains an uppercase letter",
			field: "John",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name:  "when name starts with a digit",
			field: "1john",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name:  "when name starts with a hyphen",
			field: "-john",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name:  "when name contains a slash",
			field: "jo/hn",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name:  "when name contains a space",
			field: "jo hn",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
		{
			name:  "when empty string",
			field: "",
			validateFunc: func(got bool) {
				s.False(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, ok := validation.Var(context.Background(), tt.field, "account_name")
			tt.validateFunc(ok)
		})
	}

	s.Run("invalid name shows hint through struct validation", func() {
		type nameReq struct {
			Name string `validate:"required,account_name"`
		}

		errMsg, ok := validation.Struct(context.Background(), nameReq{Name: "-bad"})
		s.False(ok)
		s.Contains(errMsg, "account_name")
		s.Contains(errMsg, "not a valid account name")
		s.Contains(errMsg, "max 32 characters")
	})
}

func (s *ValidationPublicTestSuite) TestAtLeastOneField() {
	type allPointers struct {
		Shell  *string
		Home   *string
		Groups *[]string
	}

	type withNonPointer struct {
		Name    string
		Shell   *string
		Enabled bool
	}

	type withSlice struct {
		Items []string
		Shell *string
	}

	type withMap struct {
		Labels map[string]string
		Shell  *string
	}

	type unexportedOnly struct {
		_ *string
	}

	str := "bash"
	groups := []string{"admin"}

	tests := []struct {
		name         string
		input        any
		validateFunc func(string, bool)
	}{
		{
			name:  "when one pointer field is non-nil",
			input: allPointers{Shell: &str},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when slice pointer field is non-nil",
			input: allPointers{Groups: &groups},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when all pointer fields are nil",
			input: allPointers{},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("at least one field must be provided", errMsg)
			},
		},
		{
			name:  "when non-pointer field is non-zero",
			input: withNonPointer{Name: "test"},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when bool field is true",
			input: withNonPointer{Enabled: true},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when all fields are zero",
			input: withNonPointer{},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("at least one field must be provided", errMsg)
			},
		},
		{
			name:  "when slice field is non-nil",
			input: withSlice{Items: []string{"a"}},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when slice field is nil",
			input: withSlice{},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("at least one field must be provided", errMsg)
			},
		},
		{
			name:  "when map field is non-nil",
			input: withMap{Labels: map[string]string{"env": "dev"}},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when map field is nil",
			input: withMap{},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("at least one field must be provided", errMsg)
			},
		},
		{
			name:  "when only unexported fields",
			input: unexportedOnly{},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("at least one field must be provided", errMsg)
			},
		},
		{
			name:  "when pointer to struct is passed",
			input: &allPointers{Shell: &str},
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "when non-struct is passed",
			input: "not a struct",
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Equal("expected struct", errMsg)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.AtLeastOneField(tt.input))
		})
	}
}

func (s *ValidationPublicTestSuite) TestInstance() {
	tests := []struct {
		name         string
		validateFunc func(*validator.Validate)
	}{
		{
			name: "when returns shared validator instance",
			validateFunc: func(v *validator.Validate) {
				s.NotNil(v)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Instance())
		})
	}
}

func (s *ValidationPublicTestSuite) TestRegister() {
	tests := []struct {
		name    string
		err     error
		wantErr string
	}{
		{name: "when the registration works it reports nothing"},
		{
			name:    "when the registration fails wiring reports it",
			err:     errors.New("function cannot be empty"),
			wantErr: "register a validator: function cannot be empty",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().NoError(wiring.Take())
			validation.ExportRegister(tt.err)
			err := wiring.Take()
			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *ValidationPublicTestSuite) TestFactReference() {
	const listFix = "@fact.interfaces is []types.NetworkInterface, not one value: " +
		"use a key of one value, such as interface.primary"
	tests := []struct {
		name    string
		tag     string
		value   string
		wantMsg string
	}{
		{
			name:    "when ip_or_fact takes a list key, it is refused with the fix",
			tag:     "ip_or_fact",
			value:   "@fact.interfaces",
			wantMsg: listFix + " (rule ip_or_fact)",
		},
		{
			name:    "when interface_name takes a list key, it is refused with the fix",
			tag:     "interface_name",
			value:   "@fact.interfaces",
			wantMsg: listFix + " (rule interface_name)",
		},
		{
			name:    "when alphanum_or_fact takes a list key, it is refused with the fix",
			tag:     "alphanum_or_fact",
			value:   "@fact.interfaces",
			wantMsg: listFix + " (rule alphanum_or_fact)",
		},
		{
			name:    "when fact_refs takes a list key in text, it is refused with the fix",
			tag:     "fact_refs",
			value:   "dev @fact.interfaces up",
			wantMsg: listFix + " (rule fact_refs)",
		},
		{
			name:  "when fact_refs takes a list field of a gohai extension, it is refused",
			tag:   "fact_refs",
			value: "@fact.test.raid.disks",
			wantMsg: "@fact.test.raid.disks is []string, not one value: " +
				"use a key of one value, such as interface.primary (rule fact_refs)",
		},
		{name: "when ip_or_fact takes a key of one value", tag: "ip_or_fact", value: "@fact.fqdn"},
		{
			name:  "when interface_name takes a key of one value",
			tag:   "interface_name",
			value: "@fact.interface.primary",
		},
		{
			name:  "when fact_refs takes keys of one value",
			tag:   "fact_refs",
			value: "@fact.hostname @fact.cpu.count",
		},
		{
			name:    "when a value that is not a reference is refused, the rule says why",
			tag:     "ip_or_fact",
			value:   "not-an-ip",
			wantMsg: `ip_or_fact`,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			msg, ok := validation.Var(context.Background(), tt.value, tt.tag)
			if tt.wantMsg == "" {
				s.True(ok)

				return
			}
			s.False(ok)
			s.Contains(msg, tt.wantMsg)
		})
	}
}

func TestValidationPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ValidationPublicTestSuite))
}

// TestFileMode covers the mode a provider can actually apply. An unparsable one
// used to become 0644 further down, granting more than was asked for.
func (s *ValidationPublicTestSuite) TestJSONMax() {
	tests := []struct {
		name         string
		field        any
		tag          string
		validateFunc func(errMsg string, ok bool)
	}{
		{
			name:  "a value whose JSON fits passes",
			field: []string{"-la", "/tmp"},
			tag:   "jsonmax=16",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "each < is 6 bytes of JSON, so 3 of them are over 16",
			field: "<<<",
			tag:   "jsonmax=16",
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Contains(errMsg, "its JSON is over 16 bytes")
			},
		},
		{
			name:  "a limit that is not a number refuses the value",
			field: "a",
			tag:   "jsonmax=lots",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "a value that has no JSON is refused",
			field: map[string]any{"f": func() {}},
			tag:   "jsonmax=16",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(validation.Var(context.Background(), tt.field, tt.tag))
		})
	}
}

func (s *ValidationPublicTestSuite) TestFileMode() {
	tests := []struct {
		name         string
		field        string
		contains     []string
		validateFunc func(string, bool)
	}{
		{
			name:  "four octal digits",
			field: "0644",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "three octal digits",
			field: "755",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "a digit that is not octal",
			field: "0999",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "not a number at all",
			field: "rwxr-xr-x",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "too short to be a mode",
			field: "64",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "too long to be a mode",
			field: "06440",
			validateFunc: func(_ string, ok bool) {
				s.False(ok)
			},
		},
		{
			name:  "empty passes with omitempty",
			field: "",
			validateFunc: func(_ string, ok bool) {
				s.True(ok)
			},
		},
		{
			name:  "an invalid mode explains itself",
			field: "rwx",
			contains: []string{
				"file_mode",
				"three or four octal digits",
			},
			validateFunc: func(errMsg string, ok bool) {
				s.False(ok)
				s.Contains(errMsg, "file_mode")
				s.Contains(errMsg, "three or four octal digits")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			switch {
			case len(tt.contains) > 0:
				type modeReq struct {
					Mode string `validate:"required,file_mode"`
				}

				tt.validateFunc(validation.Struct(context.Background(), modeReq{Mode: tt.field}))
			case tt.field == "":
				tt.validateFunc(
					validation.Var(context.Background(), tt.field, "omitempty,file_mode"),
				)
			default:
				tt.validateFunc(validation.Var(context.Background(), tt.field, "file_mode"))
			}
		})
	}
}

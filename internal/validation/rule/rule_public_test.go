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
package rule_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/validation/rule"
)

// got records what a validate tag set.
type got struct {
	enum    []string
	pattern string
	format  string
	text    string
	bounds  map[string]float64
	items   *got
	keys    *got
}

func (g *got) Enum(values []string)      { g.enum = values }
func (g *got) Pattern(re string)         { g.pattern = re }
func (g *got) Format(format string)      { g.format = format }
func (g *got) Bound(r string, n float64) { g.bounds[r] = n }
func (g *got) Describe(text string)      { g.text += text }
func newGot() *got                       { return &got{bounds: map[string]float64{}} }

func (g *got) Items() rule.Target {
	if g.items == nil {
		g.items = newGot()
	}

	return g.items
}

func (g *got) Keys() rule.Target {
	if g.keys == nil {
		g.keys = newGot()
	}

	return g.keys
}

// shade is a closed set, as an enum of pkg/sdk/types is.
type shade string

func (shade) Values() []shade { return []shade{"light", "dark"} }

func (c shade) Valid() bool { return c == "light" || c == "dark" }

// listed has Values but no Valid, so it is not a closed set.
type listed string

func (listed) Values() []listed { return []listed{"a"} }

// strange has Values and Valid, but its Values are not of its type.
type strange string

func (strange) Values() []string { return []string{"a"} }

func (strange) Valid() bool { return true }

type RulePublicTestSuite struct {
	suite.Suite
}

func (s *RulePublicTestSuite) SetupSuite() {
	rule.Register("test_pattern", rule.Pattern("^x+$"))
	rule.Register("test_format", rule.Format("hostname"))
	rule.Register("test_none", rule.None)
	rule.Register("test_described", rule.All(
		rule.Pattern("^y+$"),
		rule.Describe("Each y is lowercase."),
	))
}

func (s *RulePublicTestSuite) TestApply() {
	tests := []struct {
		name         string
		tag          string
		typ          reflect.Type
		validateFunc func(*got, bool, error)
	}{
		{
			name: "when the tag is empty, nothing is set and the field is optional",
			tag:  "",
			validateFunc: func(g *got, required bool, err error) {
				s.NoError(err)
				s.False(required)
				s.Empty(g.bounds)
			},
		},
		{
			name: "when the tag has the standard rules, each is set",
			tag:  "required,min=1,max=255,len=3,startswith=/etc,omitempty,dive",
			typ:  reflect.TypeFor[[]string](),
			validateFunc: func(g *got, required bool, err error) {
				s.Require().NoError(err)
				s.True(required)
				s.Equal(map[string]float64{"min": 1, "max": 255, "len": 3}, g.bounds)
				s.Equal(`^/etc`, g.pattern)
			},
		},
		{
			name: "when the tag has dive, the rules after it are each item's",
			tag:  "required,max=10,dive,max=255,enum",
			typ:  reflect.TypeFor[[]shade](),
			validateFunc: func(g *got, required bool, err error) {
				s.Require().NoError(err)
				s.True(required)
				s.Equal(map[string]float64{"max": 10}, g.bounds, "the array has at most 10 items")
				s.Empty(g.enum)
				s.Require().NotNil(g.items)
				s.Equal(map[string]float64{"max": 255}, g.items.bounds, "each item is at most 255")
				s.Equal([]string{"light", "dark"}, g.items.enum)
			},
		},
		{
			name: "when a map has keys after dive, the rules up to endkeys are each key's",
			tag:  "omitempty,max=4,dive,keys,enum,max=9,endkeys,test_format",
			typ:  reflect.TypeFor[map[shade]string](),
			validateFunc: func(g *got, _ bool, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]float64{"max": 4}, g.bounds)
				s.Require().NotNil(g.keys)
				s.Equal([]string{"light", "dark"}, g.keys.enum)
				s.Equal(map[string]float64{"max": 9}, g.keys.bounds)
				s.Empty(g.keys.format)
				s.Require().NotNil(g.items)
				s.Equal("hostname", g.items.format)
				s.Empty(g.items.enum)
			},
		},
		{
			name: "when keys does not follow dive on a map, it is an error",
			tag:  "dive,keys,max=9,endkeys",
			typ:  reflect.TypeFor[[]string](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate keys on string: it must follow dive on a map")
			},
		},
		{
			name: "when a key is a list, endkeys goes back to the map that keys went into",
			tag:  "dive,keys,dive,max=3,endkeys,max=9",
			typ:  reflect.TypeFor[map[[2]string]string](),
			validateFunc: func(g *got, _ bool, err error) {
				s.Require().NoError(err)
				s.Require().NotNil(g.keys)
				s.Require().NotNil(g.keys.items)
				s.Equal(map[string]float64{"max": 3}, g.keys.items.bounds)
				s.Require().NotNil(g.items)
				s.Equal(map[string]float64{"max": 9}, g.items.bounds)
			},
		},
		{
			name: "when endkeys has no keys before it, it is an error",
			tag:  "dive,endkeys,max=9",
			typ:  reflect.TypeFor[map[string]string](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate endkeys on string: it must follow keys")
			},
		},
		{
			name: "when keys is not just after dive on a map, it is an error",
			tag:  "dive,max=3,keys,max=9,endkeys",
			typ:  reflect.TypeFor[map[string]string](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate keys on string: it must follow dive on a map")
			},
		},
		{
			name: "when the tag has a standard format, it is the format",
			tag:  "url",
			validateFunc: func(g *got, _ bool, err error) {
				s.NoError(err)
				s.Equal("uri", g.format)
			},
		},
		{
			name: "when a registered rule has all of a pattern and a description, each is set",
			tag:  "test_described",
			validateFunc: func(g *got, _ bool, err error) {
				s.NoError(err)
				s.Equal("^y+$", g.pattern)
				s.Equal("Each y is lowercase.", g.text)
			},
		},
		{
			name: "when the tag has registered rules, their schemas are set",
			tag:  "test_pattern,test_format,test_none",
			validateFunc: func(g *got, _ bool, err error) {
				s.NoError(err)
				s.Equal("^x+$", g.pattern)
				s.Equal("hostname", g.format)
			},
		},
		{
			name: "when a rule has no schema, it is an error",
			tag:  "required,nosuchrule",
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err,
					`validate tag "nosuchrule" has no schema; register one with rule.Register`)
			},
		},
		{
			name: "when the tag has startsnotwith, the first character is any other",
			tag:  "startsnotwith=-",
			validateFunc: func(g *got, _ bool, err error) {
				s.NoError(err)
				s.Equal(`^[^-]`, g.pattern)
			},
		},
		{
			name: "when startsnotwith has more than one character, it is an error",
			tag:  "startsnotwith=--",
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate startsnotwith=--: the spec shows one character only")
			},
		},
		{
			name: "when a bound is not a number, it is an error",
			tag:  "max=lots",
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate max=lots: not a number")
			},
		},
		{
			name: "when the type is a closed set, enum gives its values",
			tag:  "required,enum",
			typ:  reflect.TypeFor[*shade](),
			validateFunc: func(g *got, required bool, err error) {
				s.Require().NoError(err)
				s.True(required)
				s.Equal([]string{"light", "dark"}, g.enum)
			},
		},
		{
			name: "when a list holds a closed set, enum after dive gives each item's values",
			tag:  "omitempty,dive,enum",
			typ:  reflect.TypeFor[*[]shade](),
			validateFunc: func(g *got, _ bool, err error) {
				s.Require().NoError(err)
				s.Empty(g.enum)
				s.Require().NotNil(g.items)
				s.Equal([]string{"light", "dark"}, g.items.enum)
			},
		},
		{
			name: "when the type is not a closed set, enum is an error",
			tag:  "enum",
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate enum on string: the type has no Values and Valid")
			},
		},
		{
			name: "when a bound is on a value of any type, it is an error",
			tag:  "omitempty,dive,max=9",
			typ:  reflect.TypeFor[map[string]any](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate max on interface {}: "+
					"it must be on a string, a number, a slice, an array or a map")
			},
		},
		{
			name: "when a bound is on a pointer to any, it is an error",
			tag:  "max=9",
			typ:  reflect.TypeFor[*any](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate max on *interface {}: "+
					"it must be on a string, a number, a slice, an array or a map")
			},
		},
		{
			name: "when a bound is on an item that is a pointer to any, it is an error",
			tag:  "dive,max=9",
			typ:  reflect.TypeFor[[]*any](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate max on *interface {}: "+
					"it must be on a string, a number, a slice, an array or a map")
			},
		},
		{
			name: "when a bound is on a bool, it is an error",
			tag:  "max=1",
			typ:  reflect.TypeFor[bool](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate max on bool: "+
					"it must be on a string, a number, a slice, an array or a map")
			},
		},
		{
			name: "when a bound is on a struct, it is an error",
			tag:  "min=1",
			typ:  reflect.TypeFor[retry](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err, "validate min on rule_test.retry: "+
					"it must be on a string, a number, a slice, an array or a map")
			},
		},
		{
			name: "when a bound is on a pointer to a number, it is set",
			tag:  "omitempty,min=1,max=9",
			typ:  reflect.TypeFor[*int](),
			validateFunc: func(g *got, _ bool, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]float64{"min": 1, "max": 9}, g.bounds)
			},
		},
		{
			name: "when dive is on a type with no items, it is an error",
			tag:  "dive,max=3",
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(
					err,
					"validate dive on string: it must be on a slice, an array or a map",
				)
			},
		},
		{
			name: "when the type is a closed set, oneof is an error",
			tag:  "oneof=light dark",
			typ:  reflect.TypeFor[shade](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.EqualError(err,
					"validate oneof on rule_test.shade: the type has Values; use validate enum")
			},
		},
		{
			name: "when a string has oneof, it is an error that names the fix",
			tag:  "oneof=light dark",
			typ:  reflect.TypeFor[string](),
			validateFunc: func(_ *got, _ bool, err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "declare a named type with Values and Valid")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			g := newGot()
			typ := tc.typ
			if typ == nil {
				typ = reflect.TypeFor[string]()
			}
			required, err := rule.Apply(tc.tag, typ, g)
			tc.validateFunc(g, required, err)
		})
	}
}

func (s *RulePublicTestSuite) TestSentence() {
	tests := []struct {
		name string
		desc string
		want string
	}{
		{
			name: "when the description is empty, the text is all of it",
			want: "Each y is lowercase.",
		},
		{
			name: "when the description has no period, one goes before the text",
			desc: "A word",
			want: "A word. Each y is lowercase.",
		},
		{
			name: "when the description ends with a period, a space goes before the text",
			desc: "A word. ",
			want: "A word. Each y is lowercase.",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, rule.Sentence(tc.desc, "Each y is lowercase."))
		})
	}
}

func (s *RulePublicTestSuite) TestHas() {
	tests := []struct {
		name string
		tag  string
		want bool
	}{
		{name: "when the tag has the rule, it is true", tag: "omitempty", want: true},
		{name: "when the tag has the rule only with a value, it is false", tag: "min"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, rule.Has("omitempty,min=1", tc.tag))
		})
	}
}

type retry struct {
	Target string `json:"target" validate:"omitempty"`
	Reason string `json:"reason"`
}

type input struct {
	ID      string `json:"id"             in:"path" validate:"uuid"`
	Note    string `json:"note,omitempty"`
	Plain   string
	Skipped string `json:"-"`
	hidden  string //nolint:unused
	Body    retry  `                      in:"body"`
}

func (s *RulePublicTestSuite) TestUntagged() {
	tests := []struct {
		name string
		t    reflect.Type
		want []string
	}{
		{
			name: "when fields have no validate tag, each is named, with the body's",
			t:    reflect.TypeFor[*input](),
			want: []string{"note", "Plain", "Body", "Body.reason"},
		},
		{
			name: "when the input is not a struct, there is nothing to tag",
			t:    reflect.TypeFor[string](),
			want: nil,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, rule.Untagged(tc.t))
		})
	}
}

type needsBody struct {
	Target string `json:"target" validate:"omitempty,min=1,max=3"`
}

type needsInput struct {
	Key    string            `json:"key"   in:"path" validate:"required,min=1,max=255"`
	Name   string            `json:"name"            validate:"required,min=1,uuid"`
	Note   string            `json:"note"            validate:"min=1"`
	Count  int               `json:"count"           validate:"omitempty,min=1"`
	Tags   []string          `json:"tags"            validate:"required,min=1,dive"`
	Vars   map[string]string `json:"vars"            validate:"omitempty,dive,keys,max=9,endkeys,min=2"`
	Pairs  map[[2]string]int `json:"pairs"           validate:"omitempty,dive,keys,dive,max=3,endkeys"`
	Bad    string            `json:"bad"             validate:"min=x"`
	Skip   string            `json:"-"               validate:"max=1"`
	Dashed string            `json:"-x"              validate:"max=1"`
	Free   string            `json:"free"`
	Asks   string            `json:"asks"            validate:"rule_test_lookup,max=5"`
	hidden string            //nolint:unused
	Body   needsBody         `             in:"body" validate:"required"`
}

// TestNeeds names each rule that needs a bad input, and leaves out what a
// left-out field tests, a min whose only bad value is empty, and a rule that
// asks the controller.
func (s *RulePublicTestSuite) TestNeeds() {
	rule.RegisterLookup("rule_test_lookup", rule.None)
	got := rule.Needs(reflect.TypeFor[*needsInput](), false)
	keys := make([]string, 0, len(got))
	for _, n := range got {
		keys = append(keys, n.Key())
	}

	s.Equal([]string{
		"Key:max", "Name:uuid", "Note:min", "Count:min", "Tags:min", "Vars:keys:max", "Vars:min",
		"Pairs:keys:max", "Bad:min", "Dashed:max", "Asks:max", "Body.Target:max",
	}, keys)
	s.Equal(rule.Need{Field: "Key", Rule: "max=255"}, got[0])
	s.Equal(rule.Need{Field: "Vars", Rule: "keys:max=9"}, got[5])
	s.Nil(rule.Needs(reflect.TypeFor[string](), false))

	required := []string{}
	for _, n := range rule.Needs(reflect.TypeFor[needsInput](), true) {
		if strings.HasSuffix(n.Key(), ":required") {
			required = append(required, n.Key())
		}
	}
	s.Equal([]string{"Name:required", "Tags:required"}, required,
		"with required, each required field but a path field or a struct value needs one")
}

func (s *RulePublicTestSuite) TestDeclare() {
	var seen []string
	rule.Declare(rule.Custom{Tag: "rule_test_before", Schema: rule.Pattern("^b$")})
	rule.OnDeclare(func(c rule.Custom) { seen = append(seen, c.Tag) })

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a rule is declared before OnDeclare, it is replayed",
			validateFunc: func() {
				s.Contains(seen, "rule_test_before")
			},
		},
		{
			name: "when a rule is declared after OnDeclare, it is passed on",
			validateFunc: func() {
				rule.Declare(rule.Custom{Tag: "rule_test_after", Schema: rule.None})
				s.Contains(seen, "rule_test_after")
			},
		},
		{
			name: "a declared rule has its schema",
			validateFunc: func() {
				g := newGot()
				_, err := rule.Apply("rule_test_before", reflect.TypeFor[string](), g)
				s.NoError(err)
				s.Equal("^b$", g.pattern)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *RulePublicTestSuite) TestValues() {
	tests := []struct {
		name string
		typ  reflect.Type
		want []string
		ok   bool
	}{
		{
			name: "when the type is a closed set, they are its values",
			typ:  reflect.TypeFor[*shade](),
			want: []string{"light", "dark"},
			ok:   true,
		},
		{name: "when the type is a string, there are none", typ: reflect.TypeFor[string]()},
		{name: "when the type has no Valid, there are none", typ: reflect.TypeFor[listed]()},
		{
			name: "when Values is not of the type, there are none",
			typ:  reflect.TypeFor[strange](),
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := rule.Values(tc.typ)
			s.Equal(tc.ok, ok)
			s.Equal(tc.want, got)
		})
	}
}

func (s *RulePublicTestSuite) TestOptions() {
	tests := []struct {
		name string
		tag  string
		typ  reflect.Type
		want []string
	}{
		{
			name: "when the field has enum, they are the values of its type",
			tag:  "omitempty,enum",
			typ:  reflect.TypeFor[shade](),
			want: []string{"light", "dark"},
		},
		{
			name: "when a list has enum after dive, they are each item's values",
			tag:  "omitempty,max=3,dive,enum",
			typ:  reflect.TypeFor[[]shade](),
			want: []string{"light", "dark"},
		},
		{
			name: "when a map has enum after endkeys, they are each value's values",
			tag:  "omitempty,dive,keys,max=9,endkeys,enum",
			typ:  reflect.TypeFor[map[string]shade](),
			want: []string{"light", "dark"},
		},
		{
			name: "when a map has enum on its keys only, there are none",
			tag:  "omitempty,dive,keys,enum,endkeys",
			typ:  reflect.TypeFor[map[shade]string](),
		},
		{
			name: "when the field has neither, there are none",
			tag:  "required,min=1,startswith=/,email",
			typ:  reflect.TypeFor[string](),
		},
		{
			name: "when Apply refuses the tag, there are none",
			tag:  "enum",
			typ:  reflect.TypeFor[string](),
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, rule.Options(tc.tag, tc.typ))
		})
	}
}

func TestRulePublicTestSuite(t *testing.T) {
	suite.Run(t, new(RulePublicTestSuite))
}

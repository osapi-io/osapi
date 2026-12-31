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

// Package rule is what a validate tag means in a spec. The endpoint DSL and
// the behavior DSL both read a field's validate tag through it, so each one
// puts the same constraints in its spec, and each refuses a rule that the
// spec cannot show.
package rule

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/osapi-io/osapi/internal/jsontag"
)

// The rules of a validate tag that the reads of rule look at, and the
// format of a URI.
const (
	tagRequired = "required"
	tagDive     = "dive"
	tagKeys     = "keys"
	tagEndKeys  = "endkeys"
	tagMin      = "min"
	formatURI   = "uri"
)

// Extension is the OpenAPI extension that carries a field's whole validate
// tag. oapi-codegen copies it onto the generated field, so a Go client made
// from the spec validates as the server does.
const Extension = "x-oapi-codegen-extra-tags"

// Target is a schema that takes the constraints of a validate tag.
type Target interface {
	// Enum sets the values the field may have.
	Enum(values []string)
	// Pattern sets the regular expression the value matches.
	Pattern(re string)
	// Format sets the JSON Schema format of the value.
	Format(format string)
	// Bound sets min, max or len: the length of a string, the items of an
	// array, or the value of a number.
	Bound(rule string, n float64)
	// Describe adds a sentence to the description of the value, for what a
	// rule checks that its pattern cannot say.
	Describe(text string)
	// Items is the target of each item of an array, which the rules after
	// dive apply to.
	Items() Target
	// Keys is the target of each key of a map, which the rules between keys
	// and endkeys apply to.
	Keys() Target
}

var (
	mu      sync.RWMutex
	schemas = map[string]func(t Target){}
	// lookups are the tags of RegisterLookup.
	lookups = map[string]bool{}
)

// Register declares what a custom validate tag means in a spec. A custom
// validator is a Go function, and nothing can read a schema out of it, so its
// schema is registered beside it:
//
//	rule.Register("resource_name", rule.Pattern(`^[a-zA-Z0-9_-]+$`))
//
// A rule that the spec cannot show more of than its type registers
// rule.None. Apply refuses a tag that is neither standard nor registered.
func Register(
	tag string,
	apply func(t Target),
) {
	mu.Lock()
	defer mu.Unlock()

	schemas[tag] = apply
}

// RegisterLookup is Register for a rule that the controller checks against
// what it knows, such as the names of the admitted machines. No input breaks
// it without that, so Needs asks for no bad input.
func RegisterLookup(
	tag string,
	apply func(t Target),
) {
	Register(tag, apply)

	mu.Lock()
	defer mu.Unlock()

	lookups[tag] = true
}

// lookup reports whether RegisterLookup declared tag.
func lookup(
	tag string,
) bool {
	mu.RLock()
	defer mu.RUnlock()

	return lookups[tag]
}

// Pattern is a schema that sets a regular expression.
func Pattern(
	re string,
) func(t Target) {
	return func(t Target) { t.Pattern(re) }
}

// Format is a schema that sets a JSON Schema format.
func Format(
	format string,
) func(t Target) {
	return func(t Target) { t.Format(format) }
}

// Describe is a schema that adds a sentence to the description, for what a
// rule checks in a function that a pattern cannot say, such as the range of
// a port.
func Describe(
	text string,
) func(t Target) {
	return func(t Target) { t.Describe(text) }
}

// Sentence is desc with text added as a sentence of its own. A doc tag
// often has no period at its end, so one goes between them.
func Sentence(
	desc string,
	text string,
) string {
	desc = strings.TrimSpace(desc)
	switch {
	case desc == "":
		return text
	case strings.HasSuffix(desc, "."):
		return desc + " " + text
	default:
		return desc + ". " + text
	}
}

// All is a schema that applies each of applies in order, such as a pattern
// and the description of what the pattern cannot say.
func All(
	applies ...func(t Target),
) func(t Target) {
	return func(t Target) {
		for _, apply := range applies {
			apply(t)
		}
	}
}

// None is the schema of a rule that the spec cannot show more of than the
// field's type, such as a target that the controller resolves.
func None(
	Target,
) {
}

// flags change how validation runs, not what a value may be.
var flags = map[string]bool{
	"omitempty": true,
	// omitnil skips only an absent value: a list that is given is checked,
	// also when it is empty.
	"omitnil":   true,
	tagRequired: true,
}

// formats maps the standard validate tags to JSON Schema formats.
var formats = map[string]string{
	"ip":       "ip",
	"ipv4":     "ipv4",
	"ipv6":     "ipv6",
	"url":      formatURI,
	formatURI:  formatURI,
	"email":    "email",
	"hostname": "hostname",
	"uuid":     "uuid",
	"cidr":     "cidr",
}

// Enum is the validate rule of a field whose type is a closed set: a
// defined string type with Values and Valid, such as types.ContentType. The
// server calls Valid, and the spec has the values of Values as the enum.
const Enum = "enum"

// Values are the values of typ, a closed set, as strings: a defined string
// type with a method Values that gives each value of the type and a method
// Valid. ok is false for each other type.
func Values(
	typ reflect.Type,
) ([]string, bool) {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	values, ok := typ.MethodByName("Values")
	_, valid := typ.MethodByName("Valid")
	if !ok || !valid || typ.Kind() != reflect.String ||
		values.Type.NumIn() != 1 || values.Type.NumOut() != 1 ||
		values.Type.Out(0) != reflect.SliceOf(typ) {
		return nil, false
	}

	all := values.Func.Call([]reflect.Value{reflect.Zero(typ)})[0]
	out := make([]string, 0, all.Len())
	for i := range all.Len() {
		out = append(out, all.Index(i).String())
	}

	return out, true
}

// Apply sets the constraints of a validate tag on t, the schema of a field
// of type typ, and reports whether the field is required. A rule with no
// schema is an error, so the spec never checks less than the server does.
// enum is the rule of a type with Values, and oneof of a field with no such
// type, so a closed set has one list: the type's.
func Apply(
	tag string,
	typ reflect.Type,
	t Target,
) (bool, error) {
	if tag == "" {
		return false, nil
	}

	// m is the map of the last dive, and km the map that keys went into,
	// whose values follow endkeys. The validator panics on dive on a type
	// with no items, on keys that is not just after dive, and on endkeys
	// with no keys before it, so each is refused here.
	var (
		m, km       Target
		mtyp, kmtyp reflect.Type
		prev        string
		keyed       bool
	)
	for _, r := range strings.Split(tag, ",") {
		name, param, _ := strings.Cut(r, "=")
		values, closed := Values(typ)
		switch {
		case name == tagDive:
			// The rules after dive are each item's, not the array's.
			for typ.Kind() == reflect.Pointer {
				typ = typ.Elem()
			}
			if k := typ.Kind(); k != reflect.Slice && k != reflect.Array && k != reflect.Map {
				return false, fmt.Errorf(
					"validate dive on %s: it must be on a slice, an array or a map", typ)
			}
			m, mtyp = nil, nil
			if typ.Kind() == reflect.Map {
				m, mtyp = t, typ
			}
			t, typ = t.Items(), typ.Elem()
		case name == tagKeys && (m == nil || prev != tagDive):
			return false, fmt.Errorf("validate keys on %s: it must follow dive on a map", typ)
		case name == tagKeys:
			t, typ, keyed, km, kmtyp = m.Keys(), mtyp.Key(), true, m, mtyp
		case name == tagEndKeys && !keyed:
			return false, fmt.Errorf("validate endkeys on %s: it must follow keys", typ)
		case name == tagEndKeys:
			t, typ, keyed = km.Items(), kmtyp.Elem(), false
		case name == Enum && !closed:
			return false, fmt.Errorf(
				"validate enum on %s: the type has no Values and Valid", typ)
		case name == Enum:
			t.Enum(values)
		case name == "oneof" && closed:
			return false, fmt.Errorf(
				"validate oneof on %s: the type has Values; use validate enum", typ)
		case flags[name]:
		case (name == tagMin || name == "max" || name == "len") && !bounded(typ):
			return false, fmt.Errorf(
				"validate %s on %s: it must be on a string, a number, a slice, an array or a map",
				name, typ)
		case name == tagMin || name == "max" || name == "len":
			n, err := strconv.ParseFloat(param, 64)
			if err != nil {
				return false, fmt.Errorf("validate %s=%s: not a number", name, param)
			}
			t.Bound(name, n)
		case name == "oneof":
			// A closed set is a named type with Values and Valid, so that
			// each place that uses it has one list, and a caller has
			// constants to use.
			return false, fmt.Errorf(
				"validate oneof=%s on %s: declare a named type with Values and Valid, "+
					"in pkg/sdk/types when a caller of the API sees it, and use validate enum",
				param, typ)
		case name == "startswith":
			t.Pattern("^" + regexp.QuoteMeta(param))
		case name == "startsnotwith":
			// A pattern without lookahead, which not each regex engine has,
			// holds only one character.
			if len([]rune(param)) != 1 {
				return false, fmt.Errorf(
					"validate startsnotwith=%s: the spec shows one character only",
					param,
				)
			}
			t.Pattern("^[^" + regexp.QuoteMeta(param) + "]")
		case formats[name] != "":
			t.Format(formats[name])
		default:
			mu.RLock()
			apply, ok := schemas[name]
			mu.RUnlock()
			if !ok {
				return false, fmt.Errorf(
					"validate tag %q has no schema; register one with rule.Register", name)
			}
			apply(t)
		}
		prev = name
	}

	return Has(tag, tagRequired), nil
}

// bounded reports whether the validator can check min, max and len on a
// value of typ, through each pointer: the length of a string, a slice, an
// array or a map, or the value of a number. It panics on each other kind,
// such as a bool, or an interface that holds one.
func bounded(
	typ reflect.Type,
) bool {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.String, reflect.Slice, reflect.Array, reflect.Map,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return true
	default:
		return false
	}
}

// Options are the values that a field of type typ with the validate tag
// may have, as the spec's enum has them: the Values of a closed set with
// enum, or the values of oneof. They are nil for a field with neither, or
// with a tag that Apply refuses. The rules after dive are the items', so a
// list's options are those of each item.
func Options(
	tag string,
	typ reflect.Type,
) []string {
	o := &options{}
	if _, err := Apply(tag, typ, o); err != nil {
		return nil
	}

	return o.values
}

// options is a Target that keeps only the enum.
type options struct{ values []string }

// Enum sets the values that the target allows.
func (o *options) Enum(
	values []string,
) {
	o.values = values
}

// Pattern sets the pattern that the target matches.
func (*options) Pattern(
	string,
) {
}

// Format sets the format of the target.
func (*options) Format(
	string,
) {
}

// Bound sets a limit of the target.
func (*options) Bound(
	string,
	float64,
) {
}

// Describe adds to the description of the target.
func (*options) Describe(
	string,
) {
}

// Items is the target of each item of a list.
func (o *options) Items() Target { return o }

// Keys is the target of each key of a map, whose values are not the
// options of the field.
func (*options) Keys() Target { return &options{} }

// Has reports whether the validate tag has the rule.
func Has(
	tag string,
	name string,
) bool {
	return slices.Contains(strings.Split(tag, ","), name)
}

// Requires and Fix are the check that each DSL runs on its inputs, in the
// same words, so endpoints and behaviors hold the same rule.
const (
	Requires = "Each input field has a validate tag: its rules, or omitempty for an optional field with none. " +
		"The spec carries the whole tag, and the server answers 400 to a value that breaks it."
	Fix = `Add validate:"..." to the field, such as validate:"required,min=1,max=255", ` +
		`or validate:"omitempty" for an optional field with no other rule.`
)

// Untagged is the name of each input field of t that has no validate tag: an
// exported field that JSON reads, and each field of a struct that is the
// whole body (in:"body").
func Untagged(
	t reflect.Type,
) []string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}

	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		name := jsontag.Name(f)
		if !f.IsExported() || name == "" {
			continue
		}
		if _, ok := f.Tag.Lookup("validate"); !ok {
			out = append(out, name)
		}
		if f.Tag.Get("in") == "body" {
			for _, inner := range Untagged(f.Type) {
				out = append(out, name+"."+inner)
			}
		}
	}

	return out
}

// The words of the validate tag and of Register in the spec of each DSL,
// osapi dsl endpoint spec get and osapi dsl behavior spec get, so an author of
// either reads the same rule.
const (
	TagName = `validate:"..."`
	TagDoes = "The rules the server checks before the method runs: a value that breaks one is a 400 " +
		`with {"error": "..."}. required makes the field required, enum gives the enum of a type ` +
		"with Values and Valid, such as types.ContentType, oneof an enum on a field with no such " +
		"type, min, max and " +
		"len the length of a string, the items of an array or the bounds of a number, startswith a " +
		"pattern, and uuid, email, hostname, ip, ipv4, ipv6, cidr, url and uri a format. The spec " +
		"carries these, and the whole tag in x-oapi-codegen-extra-tags. A custom rule, such as " +
		"resource_name, needs its schema from rule.Register; a rule with none fails the spec."
	TagWhen = `On each input field. A field with no limit is validate:"omitempty"; validate refuses ` +
		"an input field with no tag."

	FailsRequires = "Each rule of an input field has a .Fails input that breaks it, which the API " +
		"refuses with 400. An endpoint's required needs one, with the field empty; a behavior's " +
		"needs none, as its generated tests leave the field out. A path field's required, and a min " +
		"of 1 on a string that is required, optional or in the path, need none: their only bad " +
		"value is empty."
	FailsWhen = "For each rule of each input field, as validate requires, and for each input " +
		"that the method refuses for another reason."
	FailsFix = `Add .Fails("<what is wrong>", <Input>{...}) to the method, with the other fields valid ` +
		`and the field's value breaking the rule that the message names, such as a name of 256 ` +
		`characters for max=255.`

	RegisterName = `rule.Register("tag", rule.Pattern(re))`
	RegisterDoes = "Declares what a custom validate rule means in the spec: rule.Pattern(re), " +
		"rule.Format(f), or rule.None for a rule that the spec cannot show, such as a target the " +
		"controller resolves. rule.RegisterLookup declares a rule that the controller checks against " +
		"what it knows, such as free_hostname: no input breaks it alone, so it needs no .Fails."
	RegisterWhen = "Beside the validator of a new custom rule, in internal/validation."
)

// Custom is a validate tag that an author declares: the check the server
// runs, what the tag means in the spec, and what a caller is told when a
// value fails it.
type Custom struct {
	// Tag is the name used in validate tags, such as resource_name.
	Tag string
	// Check reports whether a field's value, as a string, passes.
	Check func(value string) bool
	// Schema is what the tag means in the spec.
	Schema func(t Target)
	// Message follows the failing value in the error, such as "is not a
	// valid sysctl key".
	Message string
	// RequestOnly is a rule that holds only a request, such as a path that
	// a request writes: it passes with validation.InProcess, as the install
	// writes the paths of osapi through the same behaviors.
	RequestOnly bool
}

var (
	customs  []Custom
	onCustom func(c Custom)
)

// Declare registers a custom rule: its schema here, and its check with the
// validator through OnDeclare.
func Declare(
	c Custom,
) {
	Register(c.Tag, c.Schema)

	mu.Lock()
	customs = append(customs, c)
	hook := onCustom
	mu.Unlock()

	if hook != nil {
		hook(c)
	}
}

// OnDeclare has fn called for every custom rule: those declared already,
// then each one after. The validation package calls it once, to register
// each rule with the validator the server uses, so a rule can be declared
// before or after that package starts.
func OnDeclare(
	fn func(c Custom),
) {
	mu.Lock()
	onCustom = fn
	declared := append([]Custom(nil), customs...)
	mu.Unlock()

	for _, c := range declared {
		fn(c)
	}
}

// Need is a rule of an input field that a method must show it refuses, with
// an input that breaks it.
type Need struct {
	// Field is the Go path of the field below the input, such as "Name" or
	// "Body.Target".
	Field string
	// Rule is the rule as the tag has it, such as "max=255". A rule on the
	// keys of a map, between keys and endkeys, has keys: before it, such as
	// "keys:no_linebreak": the same rule on the values is a different need.
	Rule string
}

// Key is the need as validation.Breaks reports a broken rule.
func (n Need) Key() string {
	name, _, _ := strings.Cut(n.Rule, "=")

	return n.Field + ":" + name
}

// Needs is each rule of t's input fields that needs a bad input: each rule
// but omitempty, dive, keys, endkeys and those of RegisterLookup. A rule
// between keys and endkeys is
// a need of the keys, apart from the same rule on the values, so that each
// has its own bad input. A min of 1 or less on a string that
// is optional, in the path or required is not one: its only bad value is
// empty, which the tag lets through, the route cannot carry, or required
// refuses first. A path field's required is not one either: the route cannot
// carry an empty key. Required is one only when withRequired: the behavior
// DSL's generated tests leave each required field out, and the endpoint DSL
// has no such tests.
func Needs(
	t reflect.Type,
	withRequired bool,
) []Need {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}

	var out []Need
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() || jsontag.Name(f) == "" {
			continue
		}
		tag := f.Tag.Get("validate")
		keyed := false
		for _, r := range strings.Split(tag, ",") {
			name, param, _ := strings.Cut(r, "=")
			switch {
			case name == tagKeys, name == tagEndKeys:
				keyed = name == tagKeys
				continue
			case r == "", name == "omitempty", name == "omitnil", name == tagDive,
				lookup(name), emptyOnly(f, tag, name, param):
				continue
			case keyed:
				out = append(out, Need{Field: f.Name, Rule: "keys:" + r})
				continue
			case name == tagRequired && (!withRequired || f.Tag.Get("in") == "path"):
				continue
			// The validator does not check required on a struct value; the
			// rules of its fields are what refuse an empty body.
			case name == tagRequired && f.Type.Kind() == reflect.Struct:
				continue
			}
			out = append(out, Need{Field: f.Name, Rule: r})
		}
		if f.Tag.Get("in") == "body" {
			for _, n := range Needs(f.Type, withRequired) {
				n.Field = f.Name + "." + n.Field
				out = append(out, n)
			}
		}
	}

	return out
}

// emptyOnly reports whether the rule's only bad value is an empty string
// that cannot reach it: a min of 1 or less on a string that is optional, in
// the path, or required, where an empty value breaks required first.
func emptyOnly(
	f reflect.StructField,
	tag string,
	name string,
	param string,
) bool {
	if name != tagMin || f.Type.Kind() != reflect.String {
		return false
	}
	n, err := strconv.ParseFloat(param, 64)

	return err == nil && n <= 1 &&
		(Has(tag, "omitempty") || Has(tag, tagRequired) || f.Tag.Get("in") == "path")
}

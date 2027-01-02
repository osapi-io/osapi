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

// Package apicontract reduces an OpenAPI document and a command tree to their
// contract: one line for each tag, operation and schema property, or for each
// command and flag, sorted. Two documents with the same lines accept the same
// requests and give the same responses, whatever their prose, their order or
// where a parameter is declared. The tests that hold a generated spec to a
// hand-written one, and the full spec to its golden copy, compare these lines.
// The tests that hold the API and the commands to the last release compare
// their facts with Broken.
package apicontract

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/mod/semver"

	"github.com/osapi-io/osapi/internal/pattern"
)

// Lines is the contract of doc, an OpenAPI document read into maps, such as
// by yaml.Unmarshal.
func Lines(
	doc map[string]any,
) []string {
	var out []string
	for _, t := range list(doc["tags"]) {
		out = append(out, "tag "+str(obj(t)["name"]))
	}
	for path, item := range obj(doc["paths"]) {
		for verb, raw := range obj(item) {
			op := obj(raw)
			if op["responses"] == nil {
				continue
			}
			out = append(out, operation(doc, strings.ToUpper(verb), path, op))
		}
	}
	for name, raw := range obj(obj(doc["components"])["schemas"]) {
		// A schema that is only a $ref to a schema of its own name, in
		// another file, declares nothing: a spec puts it there so its
		// responses can say #/components/schemas/<name>, and the file it
		// refers to defines it.
		if refName(str(obj(raw)["$ref"])) == name {
			continue
		}
		out = append(out, schema(name, obj(raw))...)
	}
	sort.Strings(out)

	return out
}

// Facts is the contract of doc as facts: a fact for each tag, the head of
// each operation (its operationId, tags and auth), each parameter, body and
// response, and each property of a schema. A schema in place gives a fact
// for each of its properties, items and values, also for each value of an
// enum and each alternative of an anyOf. Thus a parameter, a response, a
// field or a value that a change adds is a new fact, and each fact of the
// release stays.
func Facts(
	doc map[string]any,
) []string {
	var out []string
	for _, t := range list(doc["tags"]) {
		out = append(out, "tag "+str(obj(t)["name"]))
	}
	for path, item := range obj(doc["paths"]) {
		for verb, raw := range obj(item) {
			op := obj(raw)
			if op["responses"] == nil {
				continue
			}
			at := "op " + strings.ToUpper(verb) + " " + path
			mark := removedIn(op)
			out = append(out, fmt.Sprintf("%s id=%s tags=%v auth=%s%s",
				at, str(op["operationId"]), sortedTags(op), auth(op), mark))
			for _, raw := range list(op["parameters"]) {
				out = append(out, parameterFacts(doc, at+" param ", obj(raw), mark)...)
			}
			if rb := obj(op["requestBody"]); rb != nil {
				required := ""
				if rb["required"] == true {
					required = "!"
				}
				out = append(out, contentFacts(at+" body"+required, obj(rb["content"]), mark)...)
			}
			for code, r := range obj(op["responses"]) {
				out = append(
					out,
					contentFacts(at+" response "+code, obj(obj(r)["content"]), mark)...)
			}
		}
	}
	for name, raw := range obj(obj(doc["components"])["schemas"]) {
		s := obj(raw)
		if refName(str(s["$ref"])) == name {
			continue
		}
		mark := removedIn(s)
		props := obj(s["properties"])
		if str(s["$ref"]) != "" || len(props) == 0 {
			out = append(out, schemaFacts("schema "+name, s, "")...)

			continue
		}
		out = append(out, propertyFacts("schema "+name+".", s, mark)...)
	}
	sort.Strings(out)

	return out
}

// parameterFacts is the facts of a parameter: its place, its name, ! when it
// is required, and its schema, with a $ref to components/parameters resolved.
func parameterFacts(
	doc map[string]any,
	at string,
	p map[string]any,
	mark string,
) []string {
	if r := str(p["$ref"]); r != "" {
		resolved := obj(obj(obj(doc["components"])["parameters"])[refName(r)])
		if resolved == nil {
			return []string{at + "ref:" + refName(r) + mark}
		}
		p = resolved
	}
	required := ""
	if p["required"] == true {
		required = "!"
	}

	return schemaFacts(
		at+str(p["in"])+":"+str(p["name"])+required,
		obj(p["schema"]),
		mark+removedIn(p),
	)
}

// contentFacts is the facts of a body or a response: each media type with
// its schema, or - when it has none.
func contentFacts(
	at string,
	c map[string]any,
	mark string,
) []string {
	if len(c) == 0 {
		return []string{at + " = -" + mark}
	}
	var out []string
	for media, raw := range c {
		out = append(out, schemaFacts(at+" "+media, obj(obj(raw)["schema"]), mark)...)
	}

	return out
}

// schemaFacts is the facts of a schema at a key: its shape, then a fact for
// each property, the items of an array, the values of a map, each value of
// an enum and each alternative of an anyOf.
func schemaFacts(
	key string,
	s map[string]any,
	mark string,
) []string {
	mark += removedIn(s)
	if r := str(s["$ref"]); r != "" {
		return []string{key + " = " + refName(r) + mark}
	}
	out := []string{key + " = " + shape(s) + mark}
	switch {
	case str(s["type"]) == typeArray:
		out = append(out, schemaFacts(key+"[]", obj(s["items"]), mark)...)
	case obj(s["additionalProperties"]) != nil:
		out = append(out, schemaFacts(key+"{}", obj(s["additionalProperties"]), mark)...)
	case len(obj(s["properties"])) > 0:
		out = append(out, propertyFacts(key+".", s, mark)...)
	}
	for _, v := range list(s["enum"]) {
		out = append(out, fmt.Sprintf("%s value %v%s", key, v, mark))
	}
	for _, a := range list(s["anyOf"]) {
		out = append(out, schemaFacts(key+" anyOf", obj(a), mark)...)
	}

	return out
}

// propertyFacts is the facts of each property of an object, with ! on what
// is required.
func propertyFacts(
	at string,
	s map[string]any,
	mark string,
) []string {
	required := map[string]bool{}
	for _, r := range list(s["required"]) {
		required[str(r)] = true
	}
	out := make([]string, 0, len(obj(s["properties"])))
	for prop, raw := range obj(s["properties"]) {
		key := at + prop
		if required[prop] {
			key += "!"
		}
		out = append(out, schemaFacts(key, obj(raw), mark)...)
	}

	return out
}

// shape is the kind of a schema with no parts: array, map, map[any] or
// object, or its type with its format after a slash and |null when it is
// nullable.
func shape(
	s map[string]any,
) string {
	switch {
	case str(s["type"]) == typeArray:
		return typeArray
	case obj(s["additionalProperties"]) != nil:
		return "map"
	case s["additionalProperties"] == true:
		return "map[any]"
	}
	out := str(s["type"])
	if f := str(s["format"]); f != "" {
		out += "/" + f
	}
	if s["nullable"] == true {
		out += "|null"
	}

	return out
}

// Commands is the contract of a command tree: a line for each command and
// each alias, and for each flag with its shorthand, ! when it is required,
// and its type. A hidden command or flag is not in the contract, and help
// and completion are cobra's own. A command or a flag that cobra marks
// Deprecated carries the release that its message names, and a command
// gives its mark to each line under it.
func Commands(
	root *cobra.Command,
) []string {
	var out []string
	var walk func(c *cobra.Command, mark string)
	walk = func(c *cobra.Command, mark string) {
		if c.Hidden || c.Name() == "help" || c.Name() == "completion" {
			return
		}
		mark += releaseOf(c.Deprecated)
		path := c.CommandPath()
		out = append(out, "cmd "+path+mark)
		for _, a := range c.Aliases {
			out = append(out, "alias "+path+" "+a+mark)
		}
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			// MarkDeprecated hides a flag too, and it stays in the contract.
			if f.Name == "help" || (f.Hidden && f.Deprecated == "") {
				return
			}
			name := "--" + f.Name
			if f.Shorthand != "" {
				name += "/-" + f.Shorthand
			}
			if _, ok := f.Annotations[cobra.BashCompOneRequiredFlag]; ok {
				name += "!"
			}
			out = append(out, fmt.Sprintf("flag %s %s:%s%s%s",
				path, name, f.Value.Type(), mark, releaseOf(f.Deprecated)))
		})
		for _, sub := range c.Commands() {
			walk(sub, mark)
		}
	}
	walk(root, "")
	sort.Strings(out)

	return out
}

// typeArray is the type of an array schema.
const typeArray = "array"

var (
	// removal is the release that removes a fact, in a line: ~v0.6.0.
	removal = pattern.New(`~(v[0-9]+\.[0-9]+\.[0-9]+)`)
	// release is a release that a Deprecated message of cobra names.
	release = pattern.New(`v[0-9]+\.[0-9]+\.[0-9]+`)
)

// Broken is each fact of a release that current breaks: a fact that is not
// in current, with or without a mark, and that the release did not mark for
// removal by the next minor release. A form that a release removes or
// renames keeps working, with a warning, for one minor release, and then
// goes (ADR 0082).
func Broken(
	facts []string,
	version string,
	current []string,
) ([]string, error) {
	next, err := nextMinor(version)
	if err != nil {
		return nil, err
	}
	have := make(map[string]bool, len(current))
	for _, f := range current {
		have[removal.ReplaceAllString(f, "")] = true
	}

	var out []string
	for _, f := range facts {
		if have[removal.ReplaceAllString(f, "")] {
			continue
		}
		removable := false
		for _, m := range removal.FindAllStringSubmatchIndex(f, -1) {
			if semver.Compare(f[m[2]:m[3]], next) <= 0 {
				removable = true
			}
		}
		if !removable {
			out = append(out, f)
		}
	}

	return out, nil
}

// ParseRelease reads a golden file of a release: its first line is
// "release <version>", and each other line is a fact.
func ParseRelease(
	data []byte,
) (string, []string) {
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")

	return strings.TrimPrefix(lines[0], "release "), lines[1:]
}

// FormatRelease is the golden file of a release that ParseRelease reads.
func FormatRelease(
	version string,
	facts []string,
) []byte {
	return []byte("release " + version + "\n" + strings.Join(facts, "\n") + "\n")
}

// nextMinor is the first release of the minor after version: v0.5.0 for
// v0.4.1.
func nextMinor(
	version string,
) (string, error) {
	var major, minor int
	if _, err := fmt.Sscanf(version, "v%d.%d.", &major, &minor); err != nil {
		return "", fmt.Errorf("the release %q is not a version vX.Y.Z: %w", version, err)
	}

	return fmt.Sprintf("v%d.%d.0", major, minor+1), nil
}

// removedIn is the mark of the release that removes an operation, a
// parameter, a schema or a property: its x-osapi-removed-in.
func removedIn(
	m map[string]any,
) string {
	if v := str(m["x-osapi-removed-in"]); v != "" {
		return "~" + v
	}

	return ""
}

// releaseOf is the mark of the release that a Deprecated message of cobra
// names, or nothing.
func releaseOf(
	msg string,
) string {
	if m := release.FindStringSubmatch(msg); m != nil {
		return "~" + m[0]
	}

	return ""
}

// sortedTags is the tags of an operation, sorted.
func sortedTags(
	op map[string]any,
) []string {
	tags := make([]string, 0, len(list(op["tags"])))
	for _, t := range list(op["tags"]) {
		tags = append(tags, str(t))
	}
	sort.Strings(tags)

	return tags
}

// operation is one line: the verb, the path, the operationId, the tags, the
// auth, each parameter, the request body and each response.
func operation(
	doc map[string]any,
	verb string,
	path string,
	op map[string]any,
) string {
	tags := sortedTags(op)

	params := make([]string, 0, len(list(op["parameters"])))
	for _, raw := range list(op["parameters"]) {
		params = append(params, parameter(doc, obj(raw)))
	}
	sort.Strings(params)

	body := ""
	if rb := obj(op["requestBody"]); rb != nil {
		body = content(obj(rb["content"]))
		if rb["required"] == true {
			body += "!"
		}
	}

	responses := make([]string, 0, len(obj(op["responses"])))
	for code, raw := range obj(op["responses"]) {
		responses = append(responses, code+"="+content(obj(obj(raw)["content"])))
	}
	sort.Strings(responses)

	return fmt.Sprintf("op %s %s id=%s tags=%v auth=%s params=%v body=%s responses=%v%s",
		verb, path, str(op["operationId"]), tags, auth(op), params, body, responses, removedIn(op))
}

// auth is the scopes an operation needs, or public when it has none.
func auth(
	op map[string]any,
) string {
	var scopes []string
	for _, req := range list(op["security"]) {
		for scheme, raw := range obj(req) {
			for _, sc := range list(raw) {
				scopes = append(scopes, scheme+":"+str(sc))
			}
		}
	}
	if len(scopes) == 0 {
		return "public"
	}
	sort.Strings(scopes)

	return strings.Join(scopes, ",")
}

// parameter is a parameter's name, place, whether it is required and its
// schema, with a $ref to components/parameters resolved, so a parameter
// declared in place and one declared in components read the same.
func parameter(
	doc map[string]any,
	p map[string]any,
) string {
	if r := str(p["$ref"]); r != "" {
		resolved := obj(obj(obj(doc["components"])["parameters"])[refName(r)])
		if resolved == nil {
			return "ref:" + refName(r)
		}
		p = resolved
	}
	required := ""
	if p["required"] == true {
		required = "!"
	}

	return fmt.Sprintf("%s:%s%s:%s%s",
		str(p["in"]), str(p["name"]), required, sig(obj(p["schema"])), removedIn(p))
}

// content is each media type of a body with its schema.
func content(
	c map[string]any,
) string {
	if len(c) == 0 {
		return "-"
	}
	var parts []string
	for media, raw := range c {
		parts = append(parts, media+":"+sig(obj(obj(raw)["schema"])))
	}
	sort.Strings(parts)

	return strings.Join(parts, "|")
}

// schema is one line for each property of a component schema, or one line
// for a schema that is a $ref or not an object.
func schema(
	name string,
	s map[string]any,
) []string {
	props := obj(s["properties"])
	if str(s["$ref"]) != "" || len(props) == 0 {
		return []string{"schema " + name + " = " + sig(s) + removedIn(s)}
	}
	required := map[string]bool{}
	for _, r := range list(s["required"]) {
		required[str(r)] = true
	}
	out := make([]string, 0, len(props))
	for prop, raw := range props {
		mark := ""
		if required[prop] {
			mark = "!"
		}
		out = append(out, fmt.Sprintf("schema %s.%s%s = %s%s",
			name, prop, mark, sig(obj(raw)), removedIn(s)+removedIn(obj(raw))))
	}

	return out
}

// sig is a schema in short form: a $ref by its name; an array as [items]; a
// map as map[values], or map[any] when its values are free; an object in place as {name:sig, ...}, with ! on what
// is required; anything else as its type, its format after a slash, its
// enum in parentheses and |null when it is nullable, then the schemas of its
// anyOf.
func sig(
	s map[string]any,
) string {
	if r := str(s["$ref"]); r != "" {
		return refName(r)
	}
	switch str(s["type"]) {
	case typeArray:
		return "[" + sig(obj(s["items"])) + "]"
	case "object":
		if ap := obj(s["additionalProperties"]); ap != nil {
			return "map[" + sig(ap) + "]"
		}
		if s["additionalProperties"] == true {
			return "map[any]"
		}
		required := map[string]bool{}
		for _, r := range list(s["required"]) {
			required[str(r)] = true
		}
		var fields []string
		for prop, raw := range obj(s["properties"]) {
			mark := ""
			if required[prop] {
				mark = "!"
			}
			fields = append(fields, prop+mark+":"+sig(obj(raw)))
		}
		sort.Strings(fields)

		return "{" + strings.Join(fields, ",") + "}"
	}
	out := str(s["type"])
	if f := str(s["format"]); f != "" {
		out += "/" + f
	}
	if enum := list(s["enum"]); len(enum) > 0 {
		values := make([]string, 0, len(enum))
		for _, v := range enum {
			values = append(values, fmt.Sprint(v))
		}
		out += "(" + strings.Join(values, "|") + ")"
	}
	if s["nullable"] == true {
		out += "|null"
	}
	// A set that an extension adds to, such as the permissions, has its
	// values in an anyOf.
	if alts := list(s["anyOf"]); len(alts) > 0 {
		parts := make([]string, 0, len(alts))
		for _, a := range alts {
			parts = append(parts, sig(obj(a)))
		}
		out += " anyOf(" + strings.Join(parts, ", ") + ")"
	}

	return out
}

// refName is the last part of a $ref, the name it points at, whichever file
// it is in.
func refName(
	ref string,
) string {
	return ref[strings.LastIndex(ref, "/")+1:]
}

func obj(
	v any,
) map[string]any {
	m, _ := v.(map[string]any)

	return m
}

func list(
	v any,
) []any {
	l, _ := v.([]any)

	return l
}

func str(
	v any,
) string {
	s, _ := v.(string)

	return s
}

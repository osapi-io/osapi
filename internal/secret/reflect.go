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

package secret

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// valueType is the type of a secret.
var valueType = reflect.TypeFor[Value]()

// Is reports whether a field of type t holds a secret: a Value, or a
// pointer, a slice, an array or a map of them, such as
// map[string]secret.Value.
func Is(
	t reflect.Type,
) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return Is(t.Elem())
	default:
		return t == valueType
	}
}

// Fields are the JSON names of the fields of t, a struct or a pointer to
// one, that hold a secret, at each depth: the names that the audit redacts.
func Fields(
	t reflect.Type,
) []string {
	var names []string
	fields(t, map[reflect.Type]bool{}, &names)
	slices.Sort(names)

	return slices.Compact(names)
}

func fields(
	t reflect.Type,
	seen map[reflect.Type]bool,
	names *[]string,
) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice ||
		t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return
	}
	seen[t] = true
	for f := range t.Fields() {
		name := jsonName(f)
		// JSON reads the fields of an embedded struct, also of one whose
		// type is not exported.
		if (!f.IsExported() && !f.Anonymous) || name == "-" {
			continue
		}
		if Is(f.Type) {
			*names = append(*names, name)

			continue
		}
		fields(f.Type, seen, names)
	}
}

// jsonName is the name of f in JSON: its json tag's, or the field's.
func jsonName(
	f reflect.StructField,
) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "" {
		return f.Name
	}

	return name
}

// ErrInAny is the error of Map and Resolve when x holds a Value that is not
// empty in a field of type any. Map cannot write a value back through an
// interface, so the agent would open a reference. A field that holds a
// secret has the type Value.
var ErrInAny = errors.New(
	"a secret is in a field of type any: give the field the type secret.Value",
)

// References are the references in x, at each depth, in the order of its
// fields, with the keys of a map in order.
func References(
	x any,
) []string {
	var refs []string
	walk(reflect.ValueOf(x), func(v Value) {
		if v.IsReference() {
			refs = append(refs, string(v))
		}
	})

	return refs
}

// Resolve replaces each reference in *x, at each depth, with the value
// that fn gives for it. x is a pointer. The first error of fn stops it, and
// is its error.
func Resolve(
	x any,
	fn func(ref string) (string, error),
) error {
	return Map(x, func(v Value) (Value, error) {
		if !v.IsReference() {
			return v, nil
		}
		value, err := fn(string(v))

		return Value(value), err
	})
}

// Map replaces each Value in *x that is not empty, at each depth, with the
// Value that fn gives for it: the agent opens each sealed value with it.
// x is a pointer. The first error of fn stops it, and is its error, and
// the Value that failed stays as it was.
func Map(
	x any,
	fn func(v Value) (Value, error),
) error {
	if inAny(reflect.ValueOf(x), false) {
		return ErrInAny
	}
	var err error
	set(reflect.ValueOf(x), func(v Value) Value {
		if err != nil || v.IsZero() {
			return v
		}
		out, e := fn(v)
		if e != nil {
			err = e

			return v
		}

		return out
	})

	return err
}

// set replaces each Value in v, at each depth, with what fn gives for it.
// v is settable, or holds a pointer, a slice or a map, whose elements are.
func set(
	v reflect.Value,
	fn func(Value) Value,
) {
	if !v.IsValid() {
		return
	}
	if v.Type() == valueType {
		if v.CanSet() {
			v.SetString(string(fn(Value(v.String()))))
		}

		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		set(v.Elem(), fn)
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() || f.Anonymous {
				set(v.Field(i), fn)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			set(v.Index(i), fn)
		}
	case reflect.Map:
		// The element of a map is not settable, so a copy changes and
		// goes back in.
		iter := v.MapRange()
		for iter.Next() {
			e := reflect.New(v.Type().Elem()).Elem()
			e.Set(iter.Value())
			set(e, fn)
			v.SetMapIndex(iter.Key(), e)
		}
	}
}

// inAny reports whether v holds a Value that is not empty under an
// interface: under is true below one.
func inAny(
	v reflect.Value,
	under bool,
) bool {
	found := false
	visit(v, under, func(val Value, under bool) {
		found = found || (under && !val.IsZero())
	})

	return found
}

// Has reports whether x holds a Value that is not empty, at each depth.
func Has(
	x any,
) bool {
	has := false
	walk(reflect.ValueOf(x), func(v Value) {
		has = has || !v.IsZero()
	})

	return has
}

// walk calls fn with each Value in v, at each depth.
func walk(
	v reflect.Value,
	fn func(Value),
) {
	visit(v, false, func(val Value, _ bool) { fn(val) })
}

// visit calls fn with each Value in v, at each depth, and whether an
// interface is above it.
func visit(
	v reflect.Value,
	under bool,
	fn func(Value, bool),
) {
	if !v.IsValid() {
		return
	}
	if v.Type() == valueType {
		fn(Value(v.String()), under)

		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		visit(v.Elem(), under, fn)
	case reflect.Interface:
		visit(v.Elem(), true, fn)
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() || f.Anonymous {
				visit(v.Field(i), under, fn)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			visit(v.Index(i), under, fn)
		}
	case reflect.Map:
		keys := v.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int {
			return strings.Compare(a.String(), b.String())
		})
		for _, k := range keys {
			visit(v.MapIndex(k), under, fn)
		}
	}
}

// Plain is a copy of x in which each Value is a string, so it marshals its
// value: the CLI sends the request with it, and the dispatch of a behavior
// queues the job with it. Each other marshal of x gives the reference, or
// Redacted. A struct that holds a secret becomes a struct of the same
// fields and tags, so JSON reads it as it reads x. x is as it is when it
// holds no secret.
func Plain(
	x any,
) any {
	return PlainFunc(x, func(v Value) string { return string(v) })
}

// PlainFunc is Plain, with each Value that is not empty as fn gives it:
// the job client seals each value of a job with it. An empty Value stays
// empty.
func PlainFunc(
	x any,
	fn func(v Value) string,
) any {
	if x == nil {
		return nil
	}
	v := reflect.ValueOf(x)
	t := plainType(v.Type())
	if t == v.Type() {
		return x
	}

	return convert(v, t, fn).Interface()
}

// plainTypes are the plain types that plainType made, by the type that
// each is made from.
var plainTypes sync.Map

// plainType is t with each Value a string. A type that holds no secret is
// t.
func plainType(
	t reflect.Type,
) reflect.Type {
	if p, ok := plainTypes.Load(t); ok {
		return p.(reflect.Type)
	}
	p := makePlainType(t)
	plainTypes.Store(t, p)

	return p
}

func makePlainType(
	t reflect.Type,
) reflect.Type {
	if t == valueType {
		return reflect.TypeFor[string]()
	}
	switch t.Kind() {
	case reflect.Pointer:
		if e := plainType(t.Elem()); e != t.Elem() {
			return reflect.PointerTo(e)
		}
	case reflect.Slice:
		if e := plainType(t.Elem()); e != t.Elem() {
			return reflect.SliceOf(e)
		}
	case reflect.Array:
		if e := plainType(t.Elem()); e != t.Elem() {
			return reflect.ArrayOf(t.Len(), e)
		}
	case reflect.Map:
		if e := plainType(t.Elem()); e != t.Elem() {
			return reflect.MapOf(t.Key(), e)
		}
	case reflect.Struct:
		return plainStruct(t)
	}

	return t
}

// plainStruct is t with its exported fields, each with its plain type and
// its tags, when one of them holds a secret, or t. JSON reads only the
// exported fields, so the copy has no other. The fields of an embedded
// struct whose type is not exported are fields of the copy, as JSON reads
// them.
func plainStruct(
	t reflect.Type,
) reflect.Type {
	out, changed := plainFields(t)
	if !changed {
		return t
	}

	return reflect.StructOf(out)
}

// plainFields are the fields of plainStruct, and whether one of them holds
// a secret. A field that an embedded struct promotes follows the rule of
// encoding/json, by JSON name: the shallowest field of a name is kept; at
// one depth, the one field with a JSON name in its tag is kept, and else
// the name is left out. A field with the tag "-" takes no part. The copy
// cannot have a Go name two times, so of two such fields the shallower is
// kept.
func plainFields(
	t reflect.Type,
) ([]reflect.StructField, bool) {
	all, changed := depthFields(t, 0)
	keep := make([]bool, len(all))
	byName := map[string][]int{}
	for i, f := range all {
		name, ok := jsonKey(f.StructField)
		if !ok {
			keep[i] = true

			continue
		}
		byName[name] = append(byName[name], i)
	}
	for _, idx := range byName {
		if i, ok := dominant(all, idx); ok {
			keep[i] = true
		}
	}
	goDepth := map[string]int{}
	for i, f := range all {
		if d, ok := goDepth[f.Name]; keep[i] && (!ok || f.depth < d) {
			goDepth[f.Name] = f.depth
		}
	}
	out := make([]reflect.StructField, 0, len(all))
	seen := map[string]bool{}
	for i, f := range all {
		if !keep[i] || f.depth != goDepth[f.Name] || seen[f.Name] {
			continue
		}
		seen[f.Name] = true
		out = append(out, f.StructField)
	}

	return out, changed
}

// jsonKey is the JSON name of f: its tag name, or its Go name. It is false
// for a field with the tag "-", which JSON leaves out.
func jsonKey(
	f reflect.StructField,
) (string, bool) {
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", false
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" {
		return f.Name, true
	}

	return name, true
}

// dominant is the field of idx, the fields of one JSON name, that JSON
// keeps: the one shallowest field, or of the shallowest, the one with a JSON
// name in its tag.
func dominant(
	all []depthField,
	idx []int,
) (int, bool) {
	least := all[idx[0]].depth
	for _, i := range idx {
		least = min(least, all[i].depth)
	}
	var at, tagged []int
	for _, i := range idx {
		if all[i].depth != least {
			continue
		}
		at = append(at, i)
		if name, _, _ := strings.Cut(all[i].Tag.Get("json"), ","); name != "" {
			tagged = append(tagged, i)
		}
	}
	switch {
	case len(at) == 1:
		return at[0], true
	case len(tagged) == 1:
		return tagged[0], true
	}

	return 0, false
}

// depthField is a field of plainFields at the depth of embedding where it is.
type depthField struct {
	reflect.StructField
	depth int
}

// depthFields are the fields of t, each embedded struct with no JSON name
// flattened into them, and whether one of them holds a secret.
func depthFields(
	t reflect.Type,
	depth int,
) ([]depthField, bool) {
	var out []depthField
	changed := false
	for f := range t.Fields() {
		embedded := f.Anonymous && f.Type.Kind() == reflect.Struct
		tagName, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		// JSON promotes the fields of an embedded struct with no JSON
		// name, so the copy has them as its own fields. reflect.StructOf
		// cannot embed a type with methods, which an exported one can have.
		if embedded && tagName == "" {
			inner, c := depthFields(f.Type, depth+1)
			out = append(out, inner...)
			changed = changed || c

			continue
		}
		if !f.IsExported() {
			continue
		}
		p := plainType(f.Type)
		changed = changed || p != f.Type
		// An embedded struct with a JSON name is a field of that name to
		// JSON, so the copy names it and does not embed it.
		out = append(out, depthField{reflect.StructField{
			Name: f.Name, Type: p, Tag: f.Tag, Anonymous: f.Anonymous && !embedded,
		}, depth})
	}

	return out, changed
}

// convert is v as a value of t, its plain type.
func convert(
	v reflect.Value,
	t reflect.Type,
	fn func(Value) string,
) reflect.Value {
	if v.Type() == t {
		return v
	}
	out := reflect.New(t).Elem()
	switch v.Kind() {
	case reflect.String:
		if v.String() != "" {
			out.SetString(fn(Value(v.String())))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			out.Set(reflect.New(t.Elem()))
			out.Elem().Set(convert(v.Elem(), t.Elem(), fn))
		}
	case reflect.Slice:
		if !v.IsNil() {
			out.Set(reflect.MakeSlice(t, v.Len(), v.Len()))
			for i := range v.Len() {
				out.Index(i).Set(convert(v.Index(i), t.Elem(), fn))
			}
		}
	case reflect.Array:
		for i := range v.Len() {
			out.Index(i).Set(convert(v.Index(i), t.Elem(), fn))
		}
	case reflect.Map:
		if !v.IsNil() {
			out.Set(reflect.MakeMapWithSize(t, v.Len()))
			iter := v.MapRange()
			for iter.Next() {
				out.SetMapIndex(iter.Key(), convert(iter.Value(), t.Elem(), fn))
			}
		}
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			out.Field(i).Set(convert(v.FieldByName(f.Name), f.Type, fn))
		}
	}

	return out
}

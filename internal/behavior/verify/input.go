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

package verify

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strconv"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/jsontag"
)

// ownObjects is ex with each object that it stores renamed to a name of
// this run: in the Given that stores it, and in each object field of its
// input, of its other Given calls and of its read backs. With one name, the
// remove of a run deletes an object that a different run deploys
// (osapi-io/osapi#1950).
func (r Runner) ownObjects(
	ex behavior.Example,
) behavior.Example {
	names := map[string]string{}
	for _, g := range ex.Given {
		if g.Kind == behavior.GivenObject {
			names[g.Path] = r.Prefix + g.Path
		}
	}
	if len(names) == 0 {
		return ex
	}
	ex.Input = renameObjects(ex.Input, names)
	ex.Given = slices.Clone(ex.Given)
	for i, g := range ex.Given {
		if g.Kind == behavior.GivenObject {
			ex.Given[i].Path = names[g.Path]
		} else {
			ex.Given[i].Input = renameObjects(g.Input, names)
		}
	}
	ex.ReadBacks = slices.Clone(ex.ReadBacks)
	for i, rb := range ex.ReadBacks {
		ex.ReadBacks[i].Input = renameObjects(rb.Input, names)
		ex.ReadBacks[i].Want = renameObjects(rb.Want, names)
	}

	return ex
}

// renameObjects is a copy of v, a struct, with each string field whose JSON
// name is object or object_name, and whose value names has, renamed to the
// value of names. The other fields keep their values: a unit or a CA has a
// name of its own, apart from its object.
func renameObjects(
	v any,
	names map[string]string,
) any {
	return copyStruct(v, func(c reflect.Value) {
		for i := range c.NumField() {
			f := c.Type().Field(i)
			name := jsontag.Name(f)
			if f.Type.Kind() != reflect.String || (name != "object" && name != "object_name") {
				continue
			}
			if to, ok := names[c.Field(i).String()]; ok {
				c.Field(i).SetString(to)
			}
		}
	})
}

// ownNames is ex, an example of hostname, with the prefix of this run on
// each name: of its input, its Given calls and its read backs. The
// controller gives no work to a host that takes the name of another, and
// runs on two hosts at the same time rename both.
func (r Runner) ownNames(
	ex behavior.Example,
) behavior.Example {
	own := func(v any) any {
		return copyStruct(v, func(c reflect.Value) {
			if f := c.FieldByName("Name"); f.IsValid() && f.Kind() == reflect.String &&
				f.Len() > 0 {
				f.SetString(r.Prefix + f.String())
			}
		})
	}
	ex.Input = own(ex.Input)
	ex.Given = slices.Clone(ex.Given)
	for i := range ex.Given {
		ex.Given[i].Input = own(ex.Given[i].Input)
	}
	ex.ReadBacks = slices.Clone(ex.ReadBacks)
	for i := range ex.ReadBacks {
		ex.ReadBacks[i].Input = own(ex.ReadBacks[i].Input)
		ex.ReadBacks[i].Want = own(ex.ReadBacks[i].Want)
	}

	return ex
}

// copyStruct is a copy of v that change changed, when v is a struct, or v.
func copyStruct(
	v any,
	change func(c reflect.Value),
) any {
	if v == nil || reflect.TypeOf(v).Kind() != reflect.Struct {
		return v
	}
	c := reflect.New(reflect.TypeOf(v)).Elem()
	c.Set(reflect.ValueOf(v))
	change(c)

	return c.Interface()
}

// liveInput is the input of ex with each field that ex marks Live set to
// the fact of the target (osapi-io/osapi#1541).
func (r Runner) liveInput(
	ctx context.Context,
	ex behavior.Example,
) (any, error) {
	if len(ex.Live) == 0 {
		return ex.Input, nil
	}
	v := reflect.New(reflect.TypeOf(ex.Input)).Elem()
	v.Set(reflect.ValueOf(ex.Input))
	for _, l := range ex.Live {
		f, ok := liveField(v, l.Field)
		if !ok {
			return nil, fmt.Errorf("%T has no field %s", ex.Input, l.Field)
		}
		value, err := r.fact(ctx, l.Fact)
		if err != nil {
			return nil, err
		}
		switch f.Kind() {
		case reflect.String:
			f.SetString(value)
		case reflect.Int, reflect.Int32, reflect.Int64:
			n, err := strconv.Atoi(value)
			if err != nil {
				return nil, fmt.Errorf("the fact %s is not a number: %w", l.Fact, err)
			}
			f.SetInt(int64(n))
		default:
			return nil, fmt.Errorf("the live field %s of %T is not a string or an int",
				l.Field, ex.Input)
		}
	}

	return v.Interface(), nil
}

// liveField is the field of the struct v whose JSON name is name.
func liveField(
	v reflect.Value,
	name string,
) (reflect.Value, bool) {
	for i := range v.NumField() {
		if jsontag.Tagged(v.Type().Field(i)) == name {
			return v.Field(i), true
		}
	}

	return reflect.Value{}, false
}

// fact is the value of fact on the target.
func (r Runner) fact(
	ctx context.Context,
	fact behavior.Fact,
) (string, error) {
	switch fact {
	case behavior.FactInterface:
		a, err := r.Agent(ctx, r.Target)
		if err != nil {
			return "", err
		}
		if a.PrimaryInterface == "" {
			return "", fmt.Errorf("the agent %s reports no primary interface", a.Hostname)
		}

		return a.PrimaryInterface, nil
	case behavior.FactAdminGroup, behavior.FactUser:
		return "root", nil
	case behavior.FactPID:
		return "1", nil
	case behavior.FactSSHService:
		return r.sshService(), nil
	case behavior.FactSSHUnit:
		return r.sshService() + ".service", nil
	}

	return "", fmt.Errorf("no value for the fact %s", fact)
}

// sshService is the name of the service of SSH on the platform of the
// target.
func (r Runner) sshService() string {
	if r.Platform == behavior.PlatformDebian {
		return "ssh"
	}

	return "sshd"
}

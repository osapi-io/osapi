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
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/jsontag"
)

// hostFS is the file system of the files that an upload of an object
// reads, which a test replaces.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// MethodFor is the method whose input type is the type of input, and its
// behavior: one of b, or of the parent of b, as After can name.
func MethodFor(
	b *behavior.Behavior,
	input any,
) (*behavior.Behavior, *behavior.Method) {
	for _, on := range []*behavior.Behavior{b, b.Parent} {
		if on == nil {
			continue
		}
		for _, m := range on.Methods {
			if m.In == reflect.TypeOf(input) {
				return on, m
			}
		}
	}

	return nil, nil
}

// Item is an input that names an item, and the behavior whose delete
// removes it.
type Item struct {
	Behavior *behavior.Behavior
	Input    any
}

// Made is what a write example can leave on the target: the items that its
// input and its Given calls name, which the delete of their behavior
// removes, and the objects that it uploaded. The item of the example itself
// is first, so a key goes before the user that it is under.
type Made struct {
	Items   []Item
	Objects []string
}

// MadeBy is what ex, an example of b, can leave.
func MadeBy(
	b *behavior.Behavior,
	ex behavior.Example,
) Made {
	m := Made{Items: []Item{{b, ex.Input}}}
	for _, g := range ex.Given {
		switch g.Kind {
		case behavior.GivenCall:
			on, _ := MethodFor(b, g.Input)
			if on == nil {
				on = b
			}
			m.Items = append(m.Items, Item{on, g.Input})
		case behavior.GivenObject:
			m.Objects = append(m.Objects, g.Path)
		}
	}

	return m
}

// remove deletes what m names: each item, with the delete of its behavior,
// and each object, with osapi client file delete, also after ctx ends. An
// object that is not there is not an error.
func (r Runner) remove(
	ctx context.Context,
	f *Finding,
	m Made,
) {
	ctx, cancel := cleanup(ctx)
	defer cancel()
	for _, it := range m.Items {
		r.Delete(ctx, f, it.Behavior, it.Input)
	}
	for _, name := range m.Objects {
		_, stderr, code := r.Run(ctx, "", "client", "file", "delete", "--name", name)
		if code != 0 && !strings.Contains(stderr, "not found") {
			f.fail("client file delete --name %s: exit %d: %s", name, code,
				strings.TrimSpace(stderr))
		}
	}
}

// reset runs the delete of b with the fields of input before an example,
// also after ctx ends: the example starts with its item absent.
func (r Runner) reset(
	ctx context.Context,
	f *Finding,
	b *behavior.Behavior,
	input any,
) {
	ctx, cancel := cleanup(ctx)
	defer cancel()
	r.Delete(ctx, f, b, input)
}

// Delete runs the delete of b with the fields of input that it takes, and
// returns its rows. It runs nothing, and returns none, when b has no delete
// or input cannot name the item. A write example starts from the state of
// the fake host, with its item absent: an earlier example can leave the
// item managed, and the example then changes nothing.
func (r Runner) Delete(
	ctx context.Context,
	f *Finding,
	b *behavior.Behavior,
	input any,
) []map[string]any {
	del := b.Method("delete")
	if del == nil {
		return nil
	}
	in, ok, err := deleteInput(del, input)
	if err != nil {
		f.fail("the input of %s delete from %T: %v", b.Name, input, err)

		return nil
	}
	if !ok {
		return nil
	}
	rows, _, _ := r.rows(ctx, f, CommandLine(b, del, r.Target, in))

	return rows
}

// deleteInput is the input of del with the fields of input that it takes:
// its key, the key of a parent, or the destination of a route. It is not ok
// when input does not give a required field. A delete with no field, such
// as that of ntp, removes the one item of the host.
func deleteInput(
	del *behavior.Method,
	input any,
) (any, bool, error) {
	// The input of an example is JSON data, which marshals and unmarshals
	// again.
	//nolint:errcheck // see above
	data, _ := json.Marshal(input)
	var fields map[string]any
	//nolint:errcheck // see above
	_ = json.Unmarshal(data, &fields)
	keep := map[string]any{}
	for i := range del.In.NumField() {
		name := jsontag.Name(del.In.Field(i))
		v, ok := fields[name]
		if !ok || v == nil || v == "" {
			if strings.Contains(del.In.Field(i).Tag.Get("validate"), "required") {
				return nil, false, nil
			}

			continue
		}
		keep[name] = v
	}
	if len(keep) == 0 && del.In.NumField() > 0 {
		return nil, false, nil
	}
	//nolint:errcheck // keep is the JSON of input
	key, _ := json.Marshal(keep)
	in := reflect.New(del.In)
	if err := json.Unmarshal(key, in.Interface()); err != nil {
		return nil, false, err
	}

	return in.Elem().Interface(), true, nil
}

// store uploads each object that the example stores with behavior.Stored,
// with osapi client file upload, as a person does before a deploy. An
// object that has the content already is unchanged. It reports whether
// each one uploaded.
func (r Runner) store(
	ctx context.Context,
	f *Finding,
	given []behavior.Given,
) bool {
	for _, g := range given {
		if g.Kind != behavior.GivenObject {
			continue
		}
		file, err := hostFS.CreateTemp(r.Dir, "osapi-verify-")
		if err != nil {
			f.fail("store %s: %v", g.Path, err)

			return false
		}
		name := file.Name()
		//nolint:errcheck // the upload read the file, or failed
		defer func() { _ = hostFS.Remove(name) }()
		// CreateTemp made the file of this run only, and WriteFile fills it.
		err = errors.Join(file.Close(), hostFS.WriteFile(name, []byte(g.Content), 0o600))
		if err != nil {
			f.fail("store %s: %v", g.Path, err)

			return false
		}
		_, stderr, code := r.Run(ctx, "", "client", "file", "upload", "--name", g.Path,
			"--file", name, "--content-type", string(g.ContentType))
		if code != 0 {
			f.fail("client file upload --name %s: exit %d: %s", g.Path, code,
				strings.TrimSpace(stderr))

			return false
		}
	}

	return true
}

// restore reads the item of a behavior that has no delete, such as the name
// of the host, and returns a func that writes it back with update and
// reads it again, also after ctx ends. Thus a write example on a live host,
// which renames it, leaves it as it found it. A behavior with a delete is
// reset with it.
func (r Runner) restore(
	ctx context.Context,
	f *Finding,
	b *behavior.Behavior,
) func() {
	var get, update *behavior.Method
	for _, m := range b.Methods {
		switch {
		case m.Name == "delete":
			return func() {}
		case m.Name == "get" && m.KeyField == "":
			get = m
		case m.Name == "update" && m.KeyField == "":
			update = m
		}
	}
	if get == nil || update == nil {
		return func() {}
	}

	// read is the item of each host, as the input that would write it back.
	read := func(ctx context.Context) []any {
		var inputs []any
		rows, _, _ := r.rows(ctx, f, CommandLine(b, get, r.Target, nil))
		for _, row := range rows {
			if row["status"] != "ok" {
				continue
			}
			// A row is JSON data, which marshals again.
			//nolint:errcheck // see above
			data, _ := json.Marshal(row)
			in := reflect.New(update.In)
			if err := json.Unmarshal(data, in.Interface()); err != nil {
				f.fail("%s get: a row is not an input of update: %v", b.Name, err)

				continue
			}
			inputs = append(inputs, in.Elem().Interface())
		}

		return inputs
	}
	before := read(ctx)

	return func() {
		ctx, cancel := cleanup(ctx)
		defer cancel()
		for _, in := range before {
			r.rows(ctx, f, CommandLine(b, update, r.Target, in))
		}
		if after := read(ctx); !reflect.DeepEqual(before, after) {
			f.fail("%s is not back as the example found it: %v, then %v", b.Name, before, after)
		}
	}
}

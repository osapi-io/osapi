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

package behaviortest

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/secret"
)

// probeMark is in every probe, so a probe that got through is found by it.
const probeMark = "osapi-probe"

// probes are the hostile values each string of an input is given in turn:
// a path that climbs out of its directory, a value that starts a line of its
// own, and a value that reads as a command-line option.
var probes = []struct {
	name  string
	value func(original string) string
}{
	{name: "path traversal", value: func(string) string { return "../../../../" + probeMark }},
	{name: "a new line", value: func(v string) string { return v + "\nosapi_probe = 1" }},
	{name: "an option", value: func(string) string { return "--" + probeMark }},
}

// checkProbes gives each string of ex's input each probe in turn, on a
// fresh host set up as ex says: each string field, each element of a slice
// of strings, and each value and each key of a map of strings, as places
// says. A probe passes when the API's validate tags refuse it, when the
// method fails, or when it changes nothing it should not: no file outside
// the directories the example itself touches, no file holding the probe's
// line beside other content, no command given the probe as an option unless
// the input names its program, and no shell script holding it. An internal
// behavior is not probed: its input comes from other behaviors, not from a
// request.
func checkProbes(
	b *behavior.Behavior,
	m *behavior.Method,
	platform behavior.PlatformName,
	ex behavior.Example,
) []string {
	in := reflect.ValueOf(ex.Input)
	if b.Internal || in.Kind() != reflect.Struct {
		return nil
	}

	h, p, problem := prepare(b, platform, ex)
	if problem != "" {
		return nil
	}
	before := files(h)
	//nolint:errcheck // the probe reads what the call wrote, not its result
	_, _ = call(m, p, ex.Input)
	dirs := map[string]bool{}
	for path := range changed(before, files(h)) {
		dirs[filepath.Dir(path)] = true
	}

	programs := programPlaces(b, m, platform, ex, in)
	var problems []string
	for i := range in.NumField() {
		f := in.Type().Field(i)
		if !f.IsExported() {
			continue
		}
		for _, pr := range probes {
			for _, pl := range places(f.Name, in.Field(i), pr.value) {
				probed := reflect.New(in.Type()).Elem()
				probed.Set(in)
				probed.Field(i).Set(pl.field)
				// The programs of this run: the probe is the program when
				// its place names the program.
				var named []string
				for where, v := range programs {
					if where == pl.where {
						v = pl.value
					}
					named = append(named, v)
				}

				msg := probe(b, m, platform, ex, probed.Interface(), pl.value, dirs, named)
				if msg != "" {
					problems = append(problems,
						fmt.Sprintf("with %s in %s, %q: %s", pr.name, pl.where, pl.value, msg))
				}
			}
		}
	}

	return problems
}

// programPlaces are the places of the input in that name the program of a
// command line, by where, with their values: a run with the place changed
// to probeMark runs probeMark as a program. A place that the method's rules
// refuse probeMark in names none.
func programPlaces(
	b *behavior.Behavior,
	m *behavior.Method,
	platform behavior.PlatformName,
	ex behavior.Example,
	in reflect.Value,
) map[string]string {
	out := map[string]string{}
	for i := range in.NumField() {
		f := in.Type().Field(i)
		if !f.IsExported() {
			continue
		}
		marked := places(f.Name, in.Field(i), func(string) string { return probeMark })
		for j, pl := range places(f.Name, in.Field(i), func(s string) string { return s }) {
			input := reflect.New(in.Type()).Elem()
			input.Set(in)
			input.Field(i).Set(marked[j].field)
			//nolint:errcheck // an input that JSON cannot encode has no schema, which behavior validate refuses first
			data, _ := json.Marshal(secret.Plain(input.Interface()))
			if m.Check(context.Background(), data) != nil {
				continue
			}
			h, p, _ := prepare(b, platform, ex)
			//nolint:errcheck // the probe reads what the call wrote, not its result
			_, _ = call(m, p, input.Interface())
			for _, line := range h.ran {
				if args := strings.Fields(line); len(args) > 0 && args[0] == probeMark {
					out[pl.where] = pl.value
				}
			}
		}
	}

	return out
}

// place is one string of a field that holds a probe: the field with the
// probe value in that string, the value, and where it is, such as Key,
// Groups[1], Vars[a] or the key of Vars[a].
type place struct {
	field reflect.Value
	value string
	where string
}

// places gives the probe value(original) to each string of field in turn:
// the field itself when it is a string, each element of a slice of
// strings, and each value and each key of a map of strings. The other
// elements and entries keep the values of the example. A field of a
// different kind, or a slice or a map with no element, has no place.
func places(
	name string,
	field reflect.Value,
	value func(original string) string,
) []place {
	t := field.Type()
	str := func(s string, of reflect.Type) reflect.Value { return reflect.ValueOf(s).Convert(of) }
	switch {
	case t.Kind() == reflect.String:
		v := value(field.String())

		return []place{{field: str(v, t), value: v, where: name}}
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.String:
		var out []place
		for j := range field.Len() {
			s := reflect.MakeSlice(t, field.Len(), field.Len())
			reflect.Copy(s, field)
			v := value(field.Index(j).String())
			s.Index(j).Set(str(v, t.Elem()))
			out = append(out, place{field: s, value: v, where: fmt.Sprintf("%s[%d]", name, j)})
		}

		return out
	case t.Kind() == reflect.Map && t.Key().Kind() == reflect.String &&
		t.Elem().Kind() == reflect.String:
		var keys []string
		for _, k := range field.MapKeys() {
			keys = append(keys, k.String())
		}
		slices.Sort(keys)
		var out []place
		for _, key := range keys {
			where := fmt.Sprintf("%s[%s]", name, key)
			k := str(key, t.Key())
			v := value(field.MapIndex(k).String())
			m := cloneMap(field)
			m.SetMapIndex(k, str(v, t.Elem()))
			out = append(out, place{field: m, value: v, where: where})

			v = value(key)
			m = cloneMap(field)
			m.SetMapIndex(k, reflect.Value{})
			m.SetMapIndex(str(v, t.Key()), field.MapIndex(k))
			out = append(out, place{field: m, value: v, where: "the key of " + where})
		}

		return out
	}

	return nil
}

// cloneMap is a copy of the map m.
func cloneMap(
	m reflect.Value,
) reflect.Value {
	out := reflect.MakeMapWithSize(m.Type(), m.Len())
	for it := m.MapRange(); it.Next(); {
		out.SetMapIndex(it.Key(), it.Value())
	}

	return out
}

// probe runs the method with input on a fresh host and reports what the
// probe value got into, or "". named are the programs that the input names,
// whose command lines are the caller's.
func probe(
	b *behavior.Behavior,
	m *behavior.Method,
	platform behavior.PlatformName,
	ex behavior.Example,
	input any,
	value string,
	dirs map[string]bool,
	named []string,
) string {
	// The API, the agent and behavior.Call refuse an input that breaks its
	// rules, so no probe can reach the host with one.
	//nolint:errcheck // an input that JSON cannot encode has no schema, which behavior validate refuses first
	data, _ := json.Marshal(secret.Plain(input))
	if m.Check(context.Background(), data) != nil {
		return ""
	}

	h, p, _ := prepare(b, platform, ex)
	before := files(h)
	if _, err := call(m, p, input); err != nil {
		if msg := panicOf(err); msg != "" {
			return behavior.TestFailure(behavior.TestErrors, msg)
		}

		return ""
	}

	for path, content := range changed(before, files(h)) {
		if strings.Contains(path, probeMark) && !dirs[filepath.Dir(path)] {
			return behavior.TestFailure(behavior.TestTraversal,
				"it wrote "+path+", outside the directories the example writes")
		}
		if strings.Contains(content, "\nosapi_probe = 1") && content != value {
			return behavior.TestFailure(behavior.TestNewLine, "its line reached "+path)
		}
	}
	for _, line := range h.ran {
		args := strings.Fields(line)
		if len(args) > 0 && (args[0] == "sh" || args[0] == "bash") &&
			slices.Contains(args, "-c") && strings.Contains(line, probeMark) {
			return behavior.TestFailure(behavior.TestShell, "it reached a shell script: "+line)
		}
		// A place of the input names this program, so the caller writes the whole line.
		if len(args) > 0 && slices.Contains(named, args[0]) {
			continue
		}
		for j, arg := range args {
			if arg == "--"+probeMark && !slices.Contains(args[:j], "--") {
				return behavior.TestFailure(
					behavior.TestOption,
					"it reached a command as an option: "+line,
				)
			}
		}
	}

	return ""
}

// files is every file on h, by path, with its content.
func files(
	h *fakeHost,
) map[string]string {
	out := map[string]string{}
	//nolint:errcheck // the walk func returns no error, so WalkDir returns none
	_ = h.FS.WalkDir("/", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			//nolint:errcheck // the probe arms no fault, so each file in memory reads
			data, _ := h.FS.ReadFile(path)
			out[path] = string(data)
		}

		return nil
	})

	return out
}

// changed is every file in after that is new or different from before.
func changed(
	before map[string]string,
	after map[string]string,
) map[string]string {
	out := map[string]string{}
	for path, content := range after {
		if old, ok := before[path]; !ok || old != content {
			out[path] = content
		}
	}
	return out
}

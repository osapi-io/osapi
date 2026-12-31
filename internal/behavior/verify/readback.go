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
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/jsontag"
)

// readBack runs each read back of ex on the target after ex ran there, and
// fails f unless a row answers its want, or for ReadsNone unless none does.
// A read can lag the write, as the state of a container does, so it runs
// again until the wait of r ends, or ctx ends: then the cleanup starts at
// once.
func (r Runner) readBack(
	ctx context.Context,
	f *Finding,
	b *behavior.Behavior,
	ex behavior.Example,
) {
	for _, rb := range ex.ReadBacks {
		on, read := behavior.ReadMethod(b, rb.Input)
		if read == nil {
			f.fail("no read of %s takes %T", b.Name, rb.Input)

			continue
		}
		c := CommandLine(on, read, r.Target, rb.Input)
		want, err := readBackWant(rb)
		if err != nil {
			f.fail("%s: the want of the read: %v", c, err)

			continue
		}
		var problem string
		for deadline := time.Now().Add(r.wait(15 * time.Second)); ; r.pause() {
			problem = r.readBackProblem(ctx, c, rb, want)
			if problem == "" || time.Now().After(deadline) || ctx.Err() != nil {
				break
			}
		}
		if problem != "" {
			f.fail("%s: the read of the result of the example: %s", c, problem)
		}
	}
}

// readBackProblem is why the rows of c do not show rb, or "".
func (r Runner) readBackProblem(
	ctx context.Context,
	c Call,
	rb behavior.ReadBack,
	want map[string]any,
) string {
	stdout, stderr, code := r.Run(ctx, c.Stdin, c.Args...)
	switch {
	case code != 0 && rb.None && strings.Contains(stderr+stdout, "not_found"):
		return ""
	case code != 0:
		return "the read failed: " + strings.TrimSpace(stderr+stdout)
	}
	var body struct {
		Results []map[string]any `json:"results"`
	}
	if err := parse(stdout, &body); err != nil {
		return "no JSON: " + strings.TrimSpace(stdout)
	}
	matched := false
	for _, row := range body.Results {
		switch {
		case row["status"] == "ok" && rowHas(row, want):
			matched = true
		case row["status"] == "ok", row["status"] == "skipped":
		case rb.None && strings.Contains(fmt.Sprint(row["error"]), "not found"):
		default:
			return fmt.Sprintf("a row failed: %v", row)
		}
	}
	switch {
	case rb.None && matched:
		return fmt.Sprintf("a row still has %v: %s", want, strings.TrimSpace(stdout))
	case !rb.None && !matched:
		return fmt.Sprintf("no row has %v: %s", want, strings.TrimSpace(stdout))
	}

	return ""
}

// readBackWant is the fields of the want of rb to compare, by JSON name, as
// JSON decodes them: the fields that rb names, or each that is not zero.
func readBackWant(
	rb behavior.ReadBack,
) (map[string]any, error) {
	raw, err := json.Marshal(rb.Want)
	var all map[string]any
	if err == nil {
		err = json.Unmarshal(raw, &all)
	}
	if err != nil {
		return nil, err
	}
	names := rb.Fields
	if len(names) == 0 {
		v := reflect.ValueOf(rb.Want)
		for i := range v.NumField() {
			if !v.Field(i).IsZero() {
				names = append(names, jsontag.Name(v.Type().Field(i)))
			}
		}
	}
	want := make(map[string]any, len(names))
	for _, n := range names {
		want[n] = all[n]
	}

	return want, nil
}

// rowHas reports whether row has each field of want, compared as JSON: a
// field that the row leaves out matches the zero value of its want, and a
// list matches a list that has each of its values, as the addresses of an
// interface have its link-local address too.
func rowHas(
	row map[string]any,
	want map[string]any,
) bool {
	for name, w := range want {
		got, ok := row[name]
		if !ok && (w == nil || w == false || w == "" || w == float64(0)) {
			continue
		}
		if list, isList := w.([]any); isList {
			if !hasEach(got, list) {
				return false
			}

			continue
		}
		if !reflect.DeepEqual(got, w) {
			return false
		}
	}

	return true
}

// hasEach reports whether got is a list that has each value of want.
func hasEach(
	got any,
	want []any,
) bool {
	have, ok := got.([]any)
	if !ok {
		return len(want) == 0
	}
	for _, w := range want {
		found := false
		for _, h := range have {
			found = found || reflect.DeepEqual(h, w)
		}
		if !found {
			return false
		}
	}

	return true
}

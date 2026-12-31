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

// Package migrationtest is the test helper of a migration: Run runs its
// plan, its apply and its apply again on a host, and Check holds the
// migrations of a package to the rules of osapi dsl migration validate.
package migrationtest

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// T is the part of testing.TB that the helpers use.
type T interface {
	Helper()
	Errorf(format string, args ...any)
}

// file is the name of the file of a migration: its number, an underscore,
// and its name with underscores.
var file = pattern.New(`^([0-9]{4})_([a-z0-9_]+)\.go$`)

// Run runs the plan of m on h, then its apply, then its apply again, and
// gives the changes of the plan and of the first apply. It fails when a
// step fails, when the plan and the apply differ, and when the second apply
// changes something: a migration does nothing when its work is done.
func Run(
	t T,
	m *migration.Migration,
	h migration.Host,
) (plan []migration.Change, applied []migration.Change) {
	t.Helper()
	ctx := context.Background()
	plan, err := m.Plan(ctx, h)
	if err != nil {
		t.Errorf("the plan of %s: %v", m.Name, err)

		return plan, nil
	}
	applied, err = m.Apply(ctx, h)
	if err != nil {
		t.Errorf("the apply of %s: %v", m.Name, err)

		return plan, applied
	}
	if fmt.Sprint(plan) != fmt.Sprint(applied) {
		t.Errorf("the plan of %s is %v, and its apply made %v", m.Name, plan, applied)
	}
	again, err := m.Apply(ctx, h)
	switch {
	case err != nil:
		t.Errorf("the second apply of %s: %v", m.Name, err)
	case len(again) > 0:
		t.Errorf("the second apply of %s changed %v: a migration does nothing when its work "+
			"is done", m.Name, again)
	}

	return plan, applied
}

// Check fails on each rule of osapi dsl migration validate that a
// registered migration breaks, and on each file of a migration in dir on
// vfs, such as 0005_move_audit_log.go, that has no test beside it or that no
// registered migration has the number and the name of.
func Check(
	t T,
	vfs avfs.VFS,
	dir string,
) {
	t.Helper()
	for _, p := range migration.Problems(migration.All(), migration.Retired()) {
		t.Errorf("%s: %s: %s", p.Migration, p.Rule, p.Message)
	}
	entries, err := avfs.ReadDir(vfs, dir)
	if err != nil {
		t.Errorf("read %s: %v", dir, err)

		return
	}
	have := map[string]bool{}
	for _, e := range entries {
		have[e.Name()] = true
	}
	for _, e := range entries {
		m := file.FindStringSubmatch(e.Name())
		if m == nil || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		test := strings.TrimSuffix(e.Name(), ".go") + "_test.go"
		if !have[test] {
			t.Errorf("%s: %s: the migration has no test %s", filepath.Join(dir, e.Name()),
				migration.RuleTest, test)
		}
		number, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		if !registered(number, m[2]) {
			t.Errorf("%s: %s: no registered migration has the number %d and the name %s",
				filepath.Join(dir, e.Name()), migration.RuleNumber, number, m[2])
		}
	}
}

// registered is whether a registered migration has number and a name that
// is name with hyphens, after the vendor of an extension.
func registered(
	number int,
	name string,
) bool {
	for _, m := range migration.All() {
		_, short, found := strings.Cut(m.Name, ".")
		if !found {
			short = m.Name
		}
		if m.Number == number && strings.ReplaceAll(short, "-", "_") == name {
			return true
		}
	}

	return false
}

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

// Package migration is the kit of a migration of a release: a numbered step
// that moves a state of a host, such as a file of a component, from where
// one build keeps it to where the next build keeps it. osapi install runs
// each pending migration one time, in order, as root, before it starts the
// services. A migration goes forward only, and does nothing when its work is
// done.
//
// The migrations of osapi and the migrations of an extension are written
// with this package in the same way:
//
//	var plan, apply = migration.Move(migration.File{
//		From: "/var/lib/osapi/audit.log", To: "/var/lib/osapi/audit/audit.log",
//		Owner: "osapi-controller", Group: "osapi-controller", Mode: 0o600,
//	})
//
//	var Migration = migration.Register(migration.Define(
//		5, "move-audit-log", "v0.7.0",
//		"Move the audit log of the controller to its own directory",
//		plan, apply,
//		migration.Stops("osapi-controller"),
//		migration.Reads("/var/lib/osapi/audit.log"),
//		migration.Writes("/var/lib/osapi/audit/*"),
//	))
//
// The number gives the order of a migration in its Go module, and a number
// is never used again: Retire keeps the number and the name of a migration
// that a change deleted. The name of a migration of osapi has no dot. The
// name of a migration of an extension is <vendor>.<name>. plan tells what
// the migration changes on the host, and changes nothing. apply makes the
// change. migrationtest.Run runs plan, apply and apply again, and fails
// when the second apply changes something.
package migration

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/wiring"
)

// Change is one change that a migration makes on a host, or that its plan
// says that it would make.
type Change struct {
	// Path is the file or the unit that the change is to.
	Path string `json:"path"`
	// Does is what the change does, such as "move to /var/lib/osapi/audit".
	Does string `json:"does"`
}

// Host is what a migration reads and changes. It runs as root.
type Host struct {
	// FS is the file system of the host, with its users and groups.
	FS avfs.VFS
}

// Func is the plan or the apply of a migration: each change that it makes,
// or that it would make.
type Func func(ctx context.Context, h Host) ([]Change, error)

// Migration is one defined migration. Define makes one, and Register adds
// it to the migrations of the build.
type Migration struct {
	// Number is the order of the migration in its module.
	Number int `json:"number"`
	// Name identifies the migration in the ledger, the span, the audit
	// entry and the commands.
	Name string `json:"name"`
	// Since is the release that adds the migration, such as v0.7.0.
	Since string `json:"since"`
	// Doc says what the migration does, in one sentence.
	Doc string `json:"doc"`
	// Stops are the units whose state the migration moves. The install
	// stops each one that is active before the migration runs, and a unit
	// does not start while the migration is pending.
	Stops []string `json:"stops,omitempty"`
	// Reads are the files that the migration reads. A move removes the old
	// file, so the unit of a migration of an extension can write them too.
	Reads []string `json:"reads,omitempty"`
	// Writes are the paths that the migration writes, as path.Match
	// patterns.
	Writes []string `json:"writes,omitempty"`
	// By is the package that registered the migration.
	By string `json:"-"`

	plan  Func
	apply Func
}

// Option is a declaration of a migration.
type Option func(m *Migration)

// Stops declares the units whose state the migration moves, such as
// osapi-controller.
func Stops(
	units ...string,
) Option {
	return func(m *Migration) { m.Stops = append(m.Stops, units...) }
}

// Reads declares the files that the migration reads.
func Reads(
	paths ...string,
) Option {
	return func(m *Migration) { m.Reads = append(m.Reads, paths...) }
}

// Writes declares the paths that the migration writes, as path.Match
// patterns, such as /var/lib/osapi/audit/*.
func Writes(
	patterns ...string,
) Option {
	return func(m *Migration) { m.Writes = append(m.Writes, patterns...) }
}

// Define makes a migration with its number, its name, the release that adds
// it, a sentence that says what it does, plan and apply.
func Define(
	number int,
	name string,
	since string,
	doc string,
	plan Func,
	apply Func,
	opts ...Option,
) *Migration {
	m := &Migration{Number: number, Name: name, Since: since, Doc: doc, plan: plan, apply: apply}
	for _, o := range opts {
		o(m)
	}

	return m
}

// Plan is each change that m would make on h. It changes nothing.
func (m *Migration) Plan(
	ctx context.Context,
	h Host,
) ([]Change, error) {
	if m.plan == nil {
		return nil, fmt.Errorf("the migration %s has no plan", m.Name)
	}

	return m.plan(ctx, h)
}

// Apply makes the change of m on h, and gives each change that it made.
func (m *Migration) Apply(
	ctx context.Context,
	h Host,
) ([]Change, error) {
	if m.apply == nil {
		return nil, fmt.Errorf("the migration %s has no apply", m.Name)
	}

	return m.apply(ctx, h)
}

// Retirement is the number and the name of a migration that a change
// deleted. A new migration of its module uses neither again.
type Retirement struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
	// By is the package that retired the migration.
	By string `json:"-"`
}

var (
	mu         sync.RWMutex
	registered []*Migration
	retired    []Retirement
)

// Register adds m to the migrations of the build and returns it, so that a
// package defines and registers a migration in one statement:
//
//	var Migration = migration.Register(migration.Define(...))
//
// A second migration with the same name stops the start of osapi with an
// error that names the two packages.
func Register(
	m *Migration,
) *Migration {
	return register(m, wiring.Caller())
}

// register adds m, as registered by the package by.
func register(
	m *Migration,
	by string,
) *Migration {
	mu.Lock()
	defer mu.Unlock()
	if i := slices.IndexFunc(
		registered,
		func(r *Migration) bool { return r.Name == m.Name },
	); i >= 0 {
		wiring.Duplicate("migration", m.Name, registered[i].By, by)

		return m
	}
	m.By = by
	registered = append(registered, m)

	return m
}

// Retire keeps number and name as a migration of the module of the caller
// that a change deleted, in the list of retired migrations:
//
//	var _ = migration.Retire(3, "move-store")
//
// It gives the retirement.
func Retire(
	number int,
	name string,
) Retirement {
	r := Retirement{Number: number, Name: name, By: wiring.Caller()}
	mu.Lock()
	defer mu.Unlock()
	retired = append(retired, r)

	return r
}

// Unregister removes the migration name and each retirement of it. A test
// that registers a migration removes it with this.
func Unregister(
	name string,
) {
	mu.Lock()
	defer mu.Unlock()
	registered = slices.DeleteFunc(registered, func(m *Migration) bool { return m.Name == name })
	retired = slices.DeleteFunc(retired, func(r Retirement) bool { return r.Name == name })
}

// All is each registered migration, in the order that the install runs
// them: the migrations of osapi first, then those of each extension, by the
// name of its module, each module by number.
func All() []*Migration {
	mu.RLock()
	defer mu.RUnlock()
	out := slices.Clone(registered)
	slices.SortStableFunc(out, func(a, b *Migration) int {
		ma, mb := a.Module(), b.Module()

		return cmp.Or(
			cmp.Compare(rank(ma), rank(mb)),
			cmp.Compare(ma, mb),
			cmp.Compare(a.Number, b.Number),
		)
	})

	return out
}

// Retired is each retired migration.
func Retired() []Retirement {
	mu.RLock()
	defer mu.RUnlock()

	return slices.Clone(retired)
}

// Lookup is the registered migration name.
func Lookup(
	name string,
) (*Migration, bool) {
	for _, m := range All() {
		if m.Name == name {
			return m, true
		}
	}

	return nil, false
}

// rank puts the module of osapi before each other module.
func rank(
	module string,
) int {
	if module == Module {
		return 0
	}

	return 1
}

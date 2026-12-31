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

package migrationdsl

import (
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// The kinds of the terms of Spec.
const (
	KindDefinition = "definition"
	KindDeclare    = "declare"
	KindRun        = "run"
	KindCheck      = "check"
)

// DSL is each part of the migration DSL, which osapi dsl migration spec
// get prints.
var DSL = guide.Spec{
	Kinds: []guide.Kind{
		{Kind: KindDefinition, Title: "Definition"},
		{Kind: KindDeclare, Title: "What a migration declares"},
		{Kind: KindRun, Title: "How the install runs it"},
		{Kind: KindCheck, Title: "What holds a migration to its spec"},
		guide.NotYet,
	},
	Terms: []guide.Term{
		{
			Kind: KindDefinition,
			Name: "Register(Define(number, name, since, doc, plan, apply, options...))",
			Does: "Declares a migration of a release: a numbered step that moves a state of a " +
				"host from where one build keeps it to where the next build keeps it.",
			When: "One time, in the file of the migration, named by its number, such as " +
				"0005_move_audit_log.go: var Migration = migration.Register(migration.Define(...)) " +
				"of pkg/sdk/extension/migration.",
		},
		{
			Kind: KindDefinition,
			Name: "plan, apply func(ctx, migration.Host) ([]migration.Change, error)",
			Does: "plan tells each change that the migration would make on the host, and " +
				"changes nothing. apply makes the change, and gives each change that it made. A " +
				"second apply changes nothing.",
			When: "For each migration. osapi install --dry-run shows the plan of each pending " +
				"migration.",
		},
		{
			Kind: KindDefinition,
			Name: "Move(migration.File{From, To, Owner, Group, Mode})",
			Does: "Is the plan and the apply of a move of a file: a copy to a temporary file in " +
				"the new directory, a sync, a rename into place, the owner and the group, then " +
				"the removal of the old file. Two files with a different content stop it, and it " +
				"changes neither.",
			When: "To move a file of a state to a new place. A rename across directories can " +
				"fail across a mount, so the move copies.",
		},
		{
			Kind: KindDefinition,
			Name: "Retire(number, name)",
			Does: "Keeps the number and the name of a migration that a change deleted, so no " +
				"new migration of the module uses them again.",
			When: "In the change that deletes a migration, two minor releases after the one " +
				"that added it.",
		},
		{
			Kind: KindDeclare,
			Name: "Stops(units...)",
			Does: "Names the units whose state the migration moves. The install stops each " +
				"active one before the migration runs. A unit does not start while a migration " +
				"that names it is pending.",
			When: "For each unit that reads or writes the state, such as osapi-controller.",
		},
		{
			Kind: KindDeclare,
			Name: "Reads(paths...), Writes(patterns...)",
			Does: "Name the files that the migration reads and the paths that it writes. Each " +
				"one is an absolute path, or \"*\" for all paths. The approval of an " +
				"extension names them, and its migration runs in a domain that lets it write " +
				"only these paths. A move removes the old file that it reads. Thus the " +
				"approval, the domain and the unit name each file of `Reads` as a write too. " +
				"The install makes each new directory that the migration writes.",
			When: "For each file of the move.",
		},
		{
			Kind: KindRun,
			Name: "the ledger, " + migration.LedgerFile,
			Does: "Has a row of each run of a migration on the host: its name, its number, its " +
				"module, the time, the build and the result. A migration is pending when the " +
				"ledger has no row of it with the result ok.",
			When: "osapi install runs each pending migration one time, as root, before it " +
				"starts the services: the migrations of osapi first, then those of each " +
				"extension, by the name of its module, each module by number.",
		},
		{
			Kind: KindCheck,
			Name: "migrationtest.Run(t, m, h), migrationtest.Check(t, vfs, dir)",
			Does: "Run runs plan, apply and apply again, and fails when the second apply " +
				"changes something. Check fails on each rule of osapi dsl migration validate, " +
				"and on a migration file with no test beside it.",
			When: "In the test of the package of the migrations.",
		},
		{
			Kind: guide.KindNotYet,
			Name: "a down step",
			Does: "A migration goes forward only. A host goes back only to a release with the " +
				"same migrations.",
			When: guide.StopWhen,
		},
	},
}

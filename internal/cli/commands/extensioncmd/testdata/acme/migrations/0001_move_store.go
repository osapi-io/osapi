// Copyright (c) 2027 John Dewey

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

// Package migrations holds the migrations of the extension acme, one file
// for each, named by its number, with its test beside it. osapi install runs
// each pending one, in a unit of its own domain.
package migrations

import "github.com/osapi-io/osapi/pkg/sdk/extension/migration"

// plan1 and apply1 move the store of acme to its own directory. With no
// owner and no group, root owns it, and the move looks up no user.
var plan1, apply1 = migration.Move(migration.File{
	From: "/var/lib/acme/old.db", To: "/var/lib/acme/store/db", Mode: 0o600,
})

// Migration1 is the migration acme.move-store.
var Migration1 = migration.Register(migration.Define(
	1, "acme.move-store", "v0.1.0",
	"Move the store of acme to its own directory",
	plan1, apply1,
	migration.Reads("/var/lib/acme/old.db"),
	migration.Writes("/var/lib/acme/store/*"),
))

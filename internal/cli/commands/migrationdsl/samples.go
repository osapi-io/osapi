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

import "github.com/osapi-io/osapi/pkg/sdk/extension/migration"

// sampleDoes is what the migration of the samples does.
const sampleDoes = "Move the audit log of the controller to its own directory"

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them. osapi has no migration yet: the samples show
// the one of ADR 0068.
var (
	sampleList = ListOutput{Items: []Summary{
		{
			Number: 5,
			Name:   "move-audit-log",
			Module: migration.Module,
			Since:  "v0.7.0",
			Does:   sampleDoes,
		},
		{
			Number: 1, Name: "acme.move-store", Module: "github.com/acme/osapi-store",
			Since: "v1.2.0", Does: "Move the store of Acme to its own directory",
		},
	}}

	sampleGet = GetOutput{
		Number: 5, Name: "move-audit-log", Module: migration.Module, Since: "v0.7.0",
		Does: sampleDoes, Stops: []string{"osapi-controller"},
		Reads:  []string{"/var/lib/osapi/audit.log"},
		Writes: []string{"/var/lib/osapi/audit/*"},
	}

	// sampleSpec is the first part of the spec that spec get prints.
	sampleSpec = SpecOutput{Kinds: DSL.Sections()[:1]}

	sampleValidate = ValidateOutput{Migrations: 2, Valid: true}
)

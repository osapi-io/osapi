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

package migration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
)

// LedgerFile is the ledger of the migrations of a host: a file of root that
// each user can read, as the limits of a component are.
const LedgerFile = "/var/lib/osapi/migrations.json"

// ResultOK is the result of a row of a migration that completed.
const ResultOK = "ok"

// Row is one run of one migration on a host.
type Row struct {
	Name   string    `json:"name"`
	Number int       `json:"number"`
	Module string    `json:"module"`
	Time   time.Time `json:"time"`
	// Build is the version of the build that ran the migration.
	Build string `json:"build"`
	// Result is ok, or the error of the run.
	Result string `json:"result"`
}

// Ledger is each run of each migration on a host, oldest first. A migration
// is pending when the ledger has no row of it with the result ok.
type Ledger struct {
	Rows []Row `json:"rows"`
}

// ReadLedger is the ledger at path on vfs. A host with no ledger has run no
// migration.
func ReadLedger(
	vfs avfs.VFS,
	path string,
) (Ledger, error) {
	b, err := avfs.ReadFile(vfs, path)
	if errors.Is(err, fs.ErrNotExist) {
		return Ledger{Rows: []Row{}}, nil
	}
	if err != nil {
		return Ledger{}, fmt.Errorf("read the ledger of the migrations: %w", err)
	}
	var l Ledger
	if err := json.Unmarshal(b, &l); err != nil {
		return Ledger{}, fmt.Errorf("read the ledger of the migrations %s: %w", path, err)
	}
	if l.Rows == nil {
		l.Rows = []Row{}
	}

	return l, nil
}

// WriteLedger writes l at path on vfs, with the mode 0644.
func WriteLedger(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
	l Ledger,
) error {
	//nolint:errcheck // a ledger always marshals
	b, _ := json.MarshalIndent(l, "", "  ")

	return atomicfile.Write(ctx, vfs, path, append(b, '\n'), 0o644)
}

// Done is whether the ledger has a row of the migration name with the
// result ok.
func (l Ledger) Done(
	name string,
) bool {
	return slices.ContainsFunc(l.Rows, func(r Row) bool {
		return r.Name == name && r.Result == ResultOK
	})
}

// Last is the last row of the migration name.
func (l Ledger) Last(
	name string,
) (Row, bool) {
	for i := len(l.Rows) - 1; i >= 0; i-- {
		if l.Rows[i].Name == name {
			return l.Rows[i], true
		}
	}

	return Row{}, false
}

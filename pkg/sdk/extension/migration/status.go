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
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/avfs/avfs"
)

// ErrPending is a unit that starts while a migration that names it is
// pending: its build did not move its state yet.
var ErrPending = errors.New("a migration of this build that moves the state of the unit " +
	"is pending: run osapi install, which runs it")

// State is the state of a migration on a host.
type State string

// The states of a migration.
const (
	// StateRan is a migration that the ledger has a row ok of.
	StateRan State = "ran"
	// StatePending is a migration that did not run yet.
	StatePending State = "pending"
	// StateFailed is a migration whose last run failed. The install stopped
	// there, and the next run continues from it.
	StateFailed State = "failed"
)

// Status is one declared migration of the build on a host, with its state.
type Status struct {
	Number int      `json:"number"`
	Name   string   `json:"name"`
	Module string   `json:"module"`
	Doc    string   `json:"doc"             table:"-"`
	Stops  []string `json:"stops,omitempty"           none:"none"`
	State  State    `json:"state"`
	// Time and Build are of the row of the run: the one that ran it, or the
	// one that failed.
	Time  *time.Time `json:"time,omitempty"  none:"never"`
	Build string     `json:"build,omitempty" none:"none"  table:"-"`
	// Why is why a migration did not run: the error of its last run, or the
	// migration that failed before it.
	Why string `json:"why,omitempty" none:"none"`
	// Changes are what a pending migration would change on the host, from
	// its plan, or what a run changed.
	Changes []Change `json:"changes,omitempty" table:"-"`
}

// Done is whether s ran.
func (s Status) Done() bool {
	return s.State == StateRan
}

// StatusOf is each migration of ms, in order, with its state in l: ran,
// failed with its error, or pending. A pending migration after a failed one
// waits for it.
func StatusOf(
	ms []*Migration,
	l Ledger,
) []Status {
	out := make([]Status, 0, len(ms))
	var failed string
	for _, m := range ms {
		s := Status{
			Number: m.Number, Name: m.Name, Module: m.Module(), Doc: m.Doc,
			Stops: m.Stops, State: StatePending,
		}
		last, ran := l.Last(m.Name)
		switch {
		case l.Done(m.Name):
			s.State = StateRan
			for _, r := range l.Rows {
				if r.Name == m.Name && r.Result == ResultOK {
					s.Time, s.Build = &r.Time, r.Build

					break
				}
			}
		case ran:
			s.State, s.Time, s.Build, s.Why = StateFailed, &last.Time, last.Build, last.Result
			if failed == "" {
				failed = fmt.Sprintf("%04d %s", m.Number, m.Name)
			}
		case failed != "":
			s.Why = "waits for " + failed + ", which failed"
		default:
			s.Why = "the install did not run it yet"
		}
		out = append(out, s)
	}

	return out
}

// Blocks is each migration of ms that names unit and that l does not have a
// row ok of.
func Blocks(
	ms []*Migration,
	l Ledger,
	unit string,
) []*Migration {
	var out []*Migration
	for _, m := range ms {
		if !l.Done(m.Name) && slices.Contains(m.Stops, unit) {
			out = append(out, m)
		}
	}

	return out
}

// Gate is ErrPending, with the name of each migration, when a migration of
// the build that names unit is pending in the ledger of vfs. Each component
// checks it when it starts, so no unit runs on a state that its build did
// not move yet.
func Gate(
	vfs avfs.VFS,
	unit string,
) error {
	ms := All()
	if len(ms) == 0 {
		return nil
	}
	l, err := ReadLedger(vfs, LedgerFile)
	if err != nil {
		return err
	}
	blocks := Blocks(ms, l, unit)
	if len(blocks) == 0 {
		return nil
	}
	names := make([]string, 0, len(blocks))
	for _, m := range blocks {
		names = append(names, m.Name)
	}

	return fmt.Errorf("%s: %w: %s", unit, ErrPending, strings.Join(names, ", "))
}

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

package migration_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

type StatusPublicTestSuite struct {
	suite.Suite
}

func TestStatusPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StatusPublicTestSuite))
}

// five are the migrations 001 to 005 of osapi, each of which stops the
// controller.
func five() []*migration.Migration {
	out := make([]*migration.Migration, 0, 5)
	for i := 1; i <= 5; i++ {
		out = append(out, migration.Define(i, fmt.Sprintf("move-%d", i), "v0.4.0", "Move",
			nil, nil, migration.Stops("osapi-controller")))
	}

	return out
}

func (s *StatusPublicTestSuite) TestStatusOf() {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	row := func(n int, result string) migration.Row {
		return migration.Row{
			Name: fmt.Sprintf("move-%d", n), Number: n, Time: at, Build: "v0.4.0", Result: result,
		}
	}
	tests := []struct {
		name     string
		rows     []migration.Row
		want     []migration.State
		wantWhy  map[int]string
		wantTime map[int]bool
	}{
		{
			name:    "when the host ran none each one is pending",
			want:    []migration.State{"pending", "pending", "pending", "pending", "pending"},
			wantWhy: map[int]string{0: "the install did not run it yet"},
		},
		{
			name: "when 001 to 004 ran and 005 failed the status has where it stopped and why",
			rows: []migration.Row{
				row(1, "ok"), row(2, "ok"), row(3, "ok"), row(4, "ok"),
				row(5, "move /a to /b: both files are there with a different content"),
			},
			want: []migration.State{"ran", "ran", "ran", "ran", "failed"},
			wantWhy: map[int]string{
				0: "",
				4: "move /a to /b: both files are there with a different content",
			},
			wantTime: map[int]bool{0: true, 4: true},
		},
		{
			name: "when 003 failed the ones after it wait for it",
			rows: []migration.Row{row(1, "ok"), row(2, "ok"), row(3, "no disk")},
			want: []migration.State{"ran", "ran", "failed", "pending", "pending"},
			wantWhy: map[int]string{
				2: "no disk", 3: "waits for 0003 move-3, which failed",
				4: "waits for 0003 move-3, which failed",
			},
		},
		{
			name: "when a migration failed and then ran it is ran",
			rows: []migration.Row{row(1, "no disk"), row(1, "ok")},
			want: []migration.State{"ran", "pending", "pending", "pending", "pending"},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := migration.StatusOf(five(), migration.Ledger{Rows: tt.rows})
			states := make([]migration.State, 0, len(got))
			for _, st := range got {
				states = append(states, st.State)
				s.Equal([]string{"osapi-controller"}, st.Stops)
			}
			s.Equal(tt.want, states)
			for i, why := range tt.wantWhy {
				s.Equal(why, got[i].Why, i)
			}
			for i := range tt.wantTime {
				s.Equal(at, *got[i].Time)
				s.Equal("v0.4.0", got[i].Build)
			}
			s.Equal(tt.want[0] == migration.StateRan, got[0].Done())
		})
	}
}

func (s *StatusPublicTestSuite) TestGate() {
	tests := []struct {
		name     string
		register bool
		ledger   string
		unit     string
		wantErr  string
	}{
		{
			name: "when the build has no migration the unit starts",
			unit: "osapi-controller",
		},
		{
			name:     "when a migration that names the unit is pending the unit does not start",
			register: true,
			unit:     "osapi-controller",
			wantErr: "osapi-controller: a migration of this build that moves the state of the " +
				"unit is pending: run osapi install, which runs it: move-store",
		},
		{
			name:     "when the migration that names the unit ran the unit starts",
			register: true,
			ledger:   `{"rows":[{"name":"move-store","result":"ok"}]}`,
			unit:     "osapi-controller",
		},
		{
			name:     "when a pending migration names another unit the unit starts",
			register: true,
			unit:     "osapi-agent",
		},
		{
			name:     "when the ledger does not read the unit does not start",
			register: true,
			ledger:   `{`,
			unit:     "osapi-agent",
			wantErr:  "read the ledger of the migrations",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.register {
				migration.Register(migration.Define(1, "move-store", "v0.4.0", "Move", nil, nil,
					migration.Stops("osapi-controller")))
				defer migration.Unregister("move-store")
			}
			vfs := memfs.New()
			s.Require().NoError(vfs.MkdirAll("/var/lib/osapi", 0o755))
			if tt.ledger != "" {
				s.Require().
					NoError(avfs.WriteFile(vfs, migration.LedgerFile, []byte(tt.ledger), 0o644))
			}
			err := migration.Gate(vfs, tt.unit)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
				if tt.ledger == "" {
					s.ErrorIs(err, migration.ErrPending)
				}

				return
			}
			s.NoError(err)
		})
	}
}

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
	// states are the states of got, and each stops the controller.
	states := func(got []migration.Status) []migration.State {
		out := make([]migration.State, 0, len(got))
		for _, st := range got {
			out = append(out, st.State)
			s.Equal([]string{"osapi-controller"}, st.Stops)
		}

		return out
	}
	tests := []struct {
		name         string
		rows         []migration.Row
		validateFunc func(got []migration.Status)
	}{
		{
			name: "when the host ran none each one is pending",
			validateFunc: func(got []migration.Status) {
				s.Equal([]migration.State{"pending", "pending", "pending", "pending", "pending"},
					states(got))
				s.Equal("the install did not run it yet", got[0].Why)
				s.False(got[0].Done())
				s.Nil(got[0].Time)
			},
		},
		{
			name: "when 001 to 004 ran and 005 failed the status has where it stopped and why",
			rows: []migration.Row{
				row(1, "ok"), row(2, "ok"), row(3, "ok"), row(4, "ok"),
				row(5, "move /a to /b: both files are there with a different content"),
			},
			validateFunc: func(got []migration.Status) {
				s.Equal([]migration.State{"ran", "ran", "ran", "ran", "failed"}, states(got))
				s.Empty(got[0].Why)
				s.Equal("move /a to /b: both files are there with a different content", got[4].Why)
				for _, i := range []int{0, 4} {
					s.Equal(at, *got[i].Time)
					s.Equal("v0.4.0", got[i].Build)
				}
				s.True(got[0].Done())
			},
		},
		{
			name: "when 003 failed the ones after it wait for it",
			rows: []migration.Row{row(1, "ok"), row(2, "ok"), row(3, "no disk")},
			validateFunc: func(got []migration.Status) {
				s.Equal(
					[]migration.State{"ran", "ran", "failed", "pending", "pending"},
					states(got),
				)
				s.Equal("no disk", got[2].Why)
				s.Equal("waits for 0003 move-3, which failed", got[3].Why)
				s.Equal("waits for 0003 move-3, which failed", got[4].Why)
			},
		},
		{
			name: "when a migration failed and then ran it is ran",
			rows: []migration.Row{row(1, "no disk"), row(1, "ok")},
			validateFunc: func(got []migration.Status) {
				s.Equal([]migration.State{"ran", "pending", "pending", "pending", "pending"},
					states(got))
				s.True(got[0].Done())
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(migration.StatusOf(five(), migration.Ledger{Rows: tt.rows}))
		})
	}
}

func (s *StatusPublicTestSuite) TestGate() {
	tests := []struct {
		name         string
		register     bool
		ledger       string
		unit         string
		validateFunc func(err error)
	}{
		{
			name: "when the build has no migration the unit starts",
			unit: "osapi-controller",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "when a migration that names the unit is pending the unit does not start",
			register: true,
			unit:     "osapi-controller",
			validateFunc: func(err error) {
				s.ErrorIs(err, migration.ErrPending)
				s.ErrorContains(err, "osapi-controller: a migration of this build that moves "+
					"the state of the unit is pending: run osapi install, which runs it: move-store")
			},
		},
		{
			name:     "when the migration that names the unit ran the unit starts",
			register: true,
			ledger:   `{"rows":[{"name":"move-store","result":"ok"}]}`,
			unit:     "osapi-controller",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "when a pending migration names another unit the unit starts",
			register: true,
			unit:     "osapi-agent",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "when the ledger does not read the unit does not start",
			register: true,
			ledger:   `{`,
			unit:     "osapi-agent",
			validateFunc: func(err error) {
				s.ErrorContains(err, "read the ledger of the migrations")
			},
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
			tt.validateFunc(migration.Gate(vfs, tt.unit))
		})
	}
}

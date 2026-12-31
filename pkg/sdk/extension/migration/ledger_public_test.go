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
	"context"
	"io/fs"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

type LedgerPublicTestSuite struct {
	suite.Suite
}

func TestLedgerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LedgerPublicTestSuite))
}

func (s *LedgerPublicTestSuite) TestReadLedger() {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		body     string
		want     migration.Ledger
		wantDone map[string]bool
		wantLast string
		wantErr  string
	}{
		{
			name:     "when the host has no ledger it ran no migration",
			want:     migration.Ledger{Rows: []migration.Row{}},
			wantDone: map[string]bool{"move-store": false},
		},
		{
			name: "when the ledger has a failed row and then an ok row the migration is done",
			body: `{"rows":[{"name":"move-store","number":1,"module":"m","time":"2026-12-30T10:00:00Z",` +
				`"build":"v0.4.0","result":"no disk"},{"name":"move-store","number":1,"module":"m",` +
				`"time":"2026-12-30T10:00:00Z","build":"v0.4.0","result":"ok"}]}`,
			want: migration.Ledger{Rows: []migration.Row{
				{
					Name:   "move-store",
					Number: 1,
					Module: "m",
					Time:   at,
					Build:  "v0.4.0",
					Result: "no disk",
				},
				{
					Name:   "move-store",
					Number: 1,
					Module: "m",
					Time:   at,
					Build:  "v0.4.0",
					Result: "ok",
				},
			}},
			wantDone: map[string]bool{"move-store": true, "move-keys": false},
			wantLast: "ok",
		},
		{
			name: "when the ledger has no rows it is empty",
			body: `{}`,
			want: migration.Ledger{Rows: []migration.Row{}},
		},
		{
			name:    "when the ledger does not parse it is an error",
			body:    `{`,
			wantErr: "read the ledger of the migrations " + migration.LedgerFile,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			s.Require().NoError(vfs.MkdirAll("/var/lib/osapi", 0o755))
			if tt.body != "" {
				s.Require().
					NoError(avfs.WriteFile(vfs, migration.LedgerFile, []byte(tt.body), 0o644))
			}
			got, err := migration.ReadLedger(vfs, migration.LedgerFile)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.want, got)
			for name, done := range tt.wantDone {
				s.Equal(done, got.Done(name), name)
			}
			last, ok := got.Last("move-store")
			s.Equal(tt.wantLast != "", ok)
			s.Equal(tt.wantLast, last.Result)
		})
	}
}

func (s *LedgerPublicTestSuite) TestWriteLedger() {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		dir     bool
		wantErr bool
	}{
		{name: "when the directory is there it writes the ledger with the mode 0644", dir: true},
		{name: "when the directory is not there it is an error", wantErr: true},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			if tt.dir {
				s.Require().NoError(vfs.MkdirAll("/var/lib/osapi", 0o755))
			}
			l := migration.Ledger{Rows: []migration.Row{
				{
					Name:   "move-store",
					Number: 1,
					Time:   at,
					Build:  "v0.4.0",
					Result: migration.ResultOK,
				},
			}}
			err := migration.WriteLedger(context.Background(), vfs, migration.LedgerFile, l)
			if tt.wantErr {
				s.Error(err)

				return
			}
			s.Require().NoError(err)
			info, err := vfs.Stat(migration.LedgerFile)
			s.Require().NoError(err)
			s.Equal(fs.FileMode(0o644), info.Mode().Perm())
			got, err := migration.ReadLedger(vfs, migration.LedgerFile)
			s.Require().NoError(err)
			s.Equal(l, got)
		})
	}
}

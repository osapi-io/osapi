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
		name string
		body string
		// dir is a ledger that is a directory, which does not read.
		dir          bool
		validateFunc func(got migration.Ledger, err error)
	}{
		{
			name: "when the host has no ledger it ran no migration",
			validateFunc: func(got migration.Ledger, err error) {
				s.Require().NoError(err)
				s.Equal(migration.Ledger{Rows: []migration.Row{}}, got)
				s.False(got.Done("move-store"))
				_, ok := got.Last("move-store")
				s.False(ok)
			},
		},
		{
			name: "when the ledger has a failed row and then an ok row the migration is done",
			body: `{"rows":[{"name":"move-store","number":1,"module":"m","time":"2026-12-30T10:00:00Z",` +
				`"build":"v0.4.0","result":"no disk"},{"name":"move-store","number":1,"module":"m",` +
				`"time":"2026-12-30T10:00:00Z","build":"v0.4.0","result":"ok"}]}`,
			validateFunc: func(got migration.Ledger, err error) {
				s.Require().NoError(err)
				s.Equal(migration.Ledger{Rows: []migration.Row{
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
				}}, got)
				s.True(got.Done("move-store"))
				s.False(got.Done("move-keys"))
				last, ok := got.Last("move-store")
				s.True(ok)
				s.Equal("ok", last.Result)
			},
		},
		{
			name: "when the ledger has no rows it is empty",
			body: `{}`,
			validateFunc: func(got migration.Ledger, err error) {
				s.Require().NoError(err)
				s.Equal(migration.Ledger{Rows: []migration.Row{}}, got)
			},
		},
		{
			name: "when the ledger does not parse it is an error",
			body: `{`,
			validateFunc: func(_ migration.Ledger, err error) {
				s.ErrorContains(err, "read the ledger of the migrations "+migration.LedgerFile)
			},
		},
		{
			name: "when the ledger does not read it is an error",
			dir:  true,
			validateFunc: func(_ migration.Ledger, err error) {
				s.ErrorContains(err, "read the ledger of the migrations: ")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			s.Require().NoError(vfs.MkdirAll("/var/lib/osapi", 0o755))
			if tt.dir {
				s.Require().NoError(vfs.Mkdir(migration.LedgerFile, 0o755))
			}
			if tt.body != "" {
				s.Require().
					NoError(avfs.WriteFile(vfs, migration.LedgerFile, []byte(tt.body), 0o644))
			}
			tt.validateFunc(migration.ReadLedger(vfs, migration.LedgerFile))
		})
	}
}

func (s *LedgerPublicTestSuite) TestWriteLedger() {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	l := migration.Ledger{Rows: []migration.Row{
		{
			Name:   "move-store",
			Number: 1,
			Time:   at,
			Build:  "v0.4.0",
			Result: migration.ResultOK,
		},
	}}
	tests := []struct {
		name         string
		dir          bool
		validateFunc func(vfs avfs.VFS, err error)
	}{
		{
			name: "when the directory is there it writes the ledger with the mode 0644",
			dir:  true,
			validateFunc: func(vfs avfs.VFS, err error) {
				s.Require().NoError(err)
				info, err := vfs.Stat(migration.LedgerFile)
				s.Require().NoError(err)
				s.Equal(fs.FileMode(0o644), info.Mode().Perm())
				got, err := migration.ReadLedger(vfs, migration.LedgerFile)
				s.Require().NoError(err)
				s.Equal(l, got)
			},
		},
		{
			name: "when the directory is not there it is an error",
			validateFunc: func(_ avfs.VFS, err error) {
				s.Error(err)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			if tt.dir {
				s.Require().NoError(vfs.MkdirAll("/var/lib/osapi", 0o755))
			}
			tt.validateFunc(vfs,
				migration.WriteLedger(context.Background(), vfs, migration.LedgerFile, l))
		})
	}
}

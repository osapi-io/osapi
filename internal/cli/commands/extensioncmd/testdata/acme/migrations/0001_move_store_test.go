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

package migrations_test

import (
	"testing"

	"example.com/acme/migrations"
	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration/migrationtest"
)

type MigrationsPublicTestSuite struct {
	suite.Suite
}

func TestMigrationsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MigrationsPublicTestSuite))
}

func (s *MigrationsPublicTestSuite) TestMigration1() {
	tests := []struct {
		name         string
		files        map[string]string
		validateFunc func(plan []migration.Change, vfs avfs.VFS)
	}{
		{
			name: "when the host has no store, it changes nothing",
			validateFunc: func(plan []migration.Change, _ avfs.VFS) {
				s.Empty(plan)
			},
		},
		{
			name:  "when the host has the old store, it moves it, and a second run changes nothing",
			files: map[string]string{"/var/lib/acme/old.db": "store"},
			validateFunc: func(plan []migration.Change, vfs avfs.VFS) {
				s.Len(plan, 1)
				data, err := avfs.ReadFile(vfs, "/var/lib/acme/store/db")
				s.Require().NoError(err)
				s.Equal("store", string(data))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			s.Require().NoError(vfs.MkdirAll("/var/lib/acme", 0o755))
			for path, body := range tt.files {
				s.Require().NoError(avfs.WriteFile(vfs, path, []byte(body), 0o600))
			}
			plan, _ := migrationtest.Run(s.T(), migrations.Migration1, migration.Host{FS: vfs})
			tt.validateFunc(plan, vfs)
		})
	}
}

func (s *MigrationsPublicTestSuite) TestCheck() {
	tests := []struct {
		name         string
		dir          string
		validateFunc func(dir string)
	}{
		{
			name: "when the migrations of acme keep the rules each one has its number, its test and its doc",
			dir:  ".",
			validateFunc: func(dir string) {
				// Check fails the test on each rule that a migration breaks.
				migrationtest.Check(s.T(), osfs.NewWithNoIdm(), dir)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(tt.dir)
		})
	}
}

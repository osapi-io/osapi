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

package migrationtest_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration/migrationtest"
)

// recorder is a migrationtest.T that keeps each error.
type recorder struct {
	errs []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(
	format string,
	args ...any,
) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

type MigrationtestPublicTestSuite struct {
	suite.Suite
}

func TestMigrationtestPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MigrationtestPublicTestSuite))
}

// once is a func that gives c the first n times, then nothing.
func once(
	c []migration.Change,
	n int,
	err error,
) migration.Func {
	calls := 0

	return func(context.Context, migration.Host) ([]migration.Change, error) {
		calls++
		if calls > n {
			return nil, nil
		}

		return c, err
	}
}

func (s *MigrationtestPublicTestSuite) TestRun() {
	moved := []migration.Change{{Path: "/a", Does: "move to /b"}}
	tests := []struct {
		name         string
		plan         migration.Func
		apply        migration.Func
		validateFunc func(errs []string)
	}{
		{
			name:  "when the second apply changes nothing it passes",
			plan:  once(moved, 1, nil),
			apply: once(moved, 1, nil),
			validateFunc: func(errs []string) {
				s.Empty(errs)
			},
		},
		{
			name:  "when the second apply changes something it fails",
			plan:  once(moved, 1, nil),
			apply: once(moved, 2, nil),
			validateFunc: func(errs []string) {
				s.Equal([]string{"the second apply of move-store changed [{/a move to /b}]: a " +
					"migration does nothing when its work is done"}, errs)
			},
		},
		{
			name:  "when the plan and the apply differ it fails",
			plan:  once(nil, 1, nil),
			apply: once(moved, 1, nil),
			validateFunc: func(errs []string) {
				s.Equal(
					[]string{"the plan of move-store is [], and its apply made [{/a move to /b}]"},
					errs,
				)
			},
		},
		{
			name:  "when the plan fails it fails",
			plan:  once(nil, 1, errors.New("no disk")),
			apply: once(moved, 1, nil),
			validateFunc: func(errs []string) {
				s.Equal([]string{"the plan of move-store: no disk"}, errs)
			},
		},
		{
			name:  "when the apply fails it fails",
			plan:  once(moved, 1, nil),
			apply: once(nil, 1, errors.New("no disk")),
			validateFunc: func(errs []string) {
				s.Equal([]string{"the apply of move-store: no disk"}, errs)
			},
		},
		{
			name: "when the second apply fails it fails",
			plan: once(moved, 1, nil),
			apply: func() migration.Func {
				calls := 0

				return func(context.Context, migration.Host) ([]migration.Change, error) {
					calls++
					if calls > 1 {
						return nil, errors.New("no disk")
					}

					return moved, nil
				}
			}(),
			validateFunc: func(errs []string) {
				s.Equal([]string{"the second apply of move-store: no disk"}, errs)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			r := &recorder{}
			m := migration.Define(1, "move-store", "v0.4.0", "Move", tt.plan, tt.apply)
			migrationtest.Run(r, m, migration.Host{FS: memfs.New()})
			tt.validateFunc(r.errs)
		})
	}
}

func (s *MigrationtestPublicTestSuite) TestCheck() {
	noop := once(nil, 0, nil)
	tests := []struct {
		name         string
		files        []string
		register     *migration.Migration
		noDir        bool
		validateFunc func(errs []string)
	}{
		{
			name:     "when each migration file has its test and its migration it passes",
			files:    []string{"0001_move_store.go", "0001_move_store_test.go", "doc.go"},
			register: migration.Define(1, "move-store", "v0.4.0", "Move", noop, noop),
			validateFunc: func(errs []string) {
				s.Empty(errs)
			},
		},
		{
			name:     "when a migration file has no test it fails",
			files:    []string{"0001_move_store.go"},
			register: migration.Define(1, "move-store", "v0.4.0", "Move", noop, noop),
			validateFunc: func(errs []string) {
				s.Require().Len(errs, 1)
				s.Contains(errs[0],
					"0001_move_store.go: test: the migration has no test 0001_move_store_test.go")
			},
		},
		{
			name:  "when no registered migration has the file it fails",
			files: []string{"0002_move_keys.go", "0002_move_keys_test.go"},
			validateFunc: func(errs []string) {
				s.Require().Len(errs, 1)
				s.Contains(errs[0], "0002_move_keys.go: number: no registered migration has the "+
					"number 2 and the name move_keys")
			},
		},
		{
			name:     "when a registered migration breaks a rule it fails",
			register: migration.Define(1, "move-store", "", "Move", noop, noop),
			validateFunc: func(errs []string) {
				s.Require().Len(errs, 1)
				s.Contains(errs[0], `move-store: since: since is "", not a release such as v0.7.0`)
			},
		},
		{
			name:  "when the directory is not there it fails",
			noDir: true,
			validateFunc: func(errs []string) {
				s.Require().Len(errs, 1)
				s.Contains(errs[0], "read")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			vfs := memfs.New()
			dir := "/src/migrations"
			s.Require().NoError(vfs.MkdirAll(dir, 0o755))
			for _, f := range tt.files {
				s.Require().NoError(avfs.WriteFile(vfs, filepath.Join(dir, f), nil, 0o600))
			}
			if tt.register != nil {
				migration.Register(tt.register)
				defer migration.Unregister(tt.register.Name)
			}
			if tt.noDir {
				dir = filepath.Join(dir, "none")
			}
			r := &recorder{}
			migrationtest.Check(r, vfs, dir)
			tt.validateFunc(r.errs)
		})
	}
}

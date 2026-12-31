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
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// pkg is the package of the tests, which registers their migrations.
const pkg = "github.com/osapi-io/osapi/pkg/sdk/extension/migration_test"

type MigrationPublicTestSuite struct {
	suite.Suite
}

func TestMigrationPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MigrationPublicTestSuite))
}

func (s *MigrationPublicTestSuite) TearDownSubTest() {
	for _, name := range []string{"move-store", "move-keys", "acme.move-store", "zeta.move"} {
		migration.Unregister(name)
	}
	//nolint:errcheck // a test that reports no mistake clears the others
	_ = wiring.Take()
}

// changes is a plan or an apply that gives c, or err.
func changes(
	c []migration.Change,
	err error,
) migration.Func {
	return func(context.Context, migration.Host) ([]migration.Change, error) { return c, err }
}

func (s *MigrationPublicTestSuite) TestDefine() {
	moved := []migration.Change{{Path: "/var/lib/osapi/store", Does: "move to /var/lib/osapi/x"}}
	tests := []struct {
		name         string
		m            *migration.Migration
		validateFunc func(m *migration.Migration, plan, apply []migration.Change, perr, aerr error)
	}{
		{
			name: "when a migration has its declarations it keeps them and runs plan and apply",
			m: migration.Define(1, "move-store", "v0.4.0", "Move the store", changes(moved, nil),
				changes(moved, nil), migration.Stops("osapi-controller"),
				migration.Reads("/var/lib/osapi/store"), migration.Writes("/var/lib/osapi/x/*")),
			validateFunc: func(m *migration.Migration, plan, apply []migration.Change, perr, aerr error) {
				s.NoError(perr)
				s.NoError(aerr)
				s.Equal(moved, plan)
				s.Equal(moved, apply)
				s.Equal([]string{"osapi-controller"}, m.Stops)
				s.Equal([]string{"/var/lib/osapi/store"}, m.Reads)
				s.Equal([]string{"/var/lib/osapi/x/*"}, m.Writes)
			},
		},
		{
			name: "when a migration has no plan and no apply they are errors",
			m:    migration.Define(1, "move-store", "v0.4.0", "Move the store", nil, nil),
			validateFunc: func(_ *migration.Migration, _, _ []migration.Change, perr, aerr error) {
				s.EqualError(perr, "the migration move-store has no plan")
				s.EqualError(aerr, "the migration move-store has no apply")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			plan, perr := tt.m.Plan(context.Background(), migration.Host{FS: memfs.New()})
			apply, aerr := tt.m.Apply(context.Background(), migration.Host{FS: memfs.New()})
			tt.validateFunc(tt.m, plan, apply, perr, aerr)
		})
	}
}

func (s *MigrationPublicTestSuite) TestRegister() {
	define := func(number int, name string) *migration.Migration {
		return migration.Define(number, name, "v0.4.0", "Move", changes(nil, nil),
			changes(nil, nil))
	}
	tests := []struct {
		name         string
		register     func()
		validateFunc func(names, retired []string, wiringErr error)
	}{
		{
			name: "when migrations register All has them by number and Lookup finds one",
			register: func() {
				migration.Register(define(2, "move-keys"))
				migration.Register(define(1, "move-store"))
			},
			validateFunc: func(names, retired []string, wiringErr error) {
				s.Equal([]string{"move-store", "move-keys"}, names)
				s.Empty(retired)
				s.NoError(wiringErr)
			},
		},
		{
			name: "when two migrations have one name the second is a mistake of the wiring",
			register: func() {
				migration.Register(define(1, "move-store"))
				migration.Register(define(2, "move-store"))
			},
			validateFunc: func(names, retired []string, wiringErr error) {
				s.Equal([]string{"move-store"}, names)
				s.Empty(retired)
				s.ErrorContains(wiringErr,
					`migration "move-store" is registered by `+pkg+" and again by "+pkg)
			},
		},
		{
			name: "when a migration is retired Retired has it",
			register: func() {
				migration.Retire(3, "move-keys")
			},
			validateFunc: func(names, retired []string, wiringErr error) {
				s.Empty(names)
				s.Equal([]string{"move-keys"}, retired)
				s.NoError(wiringErr)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.register()
			all := migration.All()
			names := make([]string, 0, len(all))
			for _, m := range all {
				names = append(names, m.Name)
				s.Equal(pkg, m.By)
				got, ok := migration.Lookup(m.Name)
				s.True(ok)
				s.Equal(m, got)
			}
			retired := make([]string, 0, len(migration.Retired()))
			for _, r := range migration.Retired() {
				retired = append(retired, r.Name)
				s.Equal(migration.Module, r.Module())
			}
			_, ok := migration.Lookup("no-such")
			s.False(ok)
			tt.validateFunc(names, retired, wiring.Take())
		})
	}
}

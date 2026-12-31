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

package migrationdsl_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/migrationdsl"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

type MethodsPublicTestSuite struct {
	suite.Suite
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

// noop is a plan or an apply that changes nothing.
func noop(
	context.Context,
	migration.Host,
) ([]migration.Change, error) {
	return nil, nil
}

// moveLog is the migration of the tests, which the package of the tests
// registers, so it is of the module of osapi.
var moveLog = migration.Register(migration.Define(5, "move-audit-log", "v0.7.0",
	"Move the audit log", noop, noop, migration.Stops("osapi-controller"),
	migration.Reads("/var/lib/osapi/audit.log"), migration.Writes("/var/lib/osapi/audit/*")))

// deps are the deps of the commands, with ms and retired.
func deps(
	ms []*migration.Migration,
	retired []migration.Retirement,
) migrationdsl.Deps {
	return migrationdsl.Deps{
		Migrations: func() []*migration.Migration { return ms },
		Retired:    func() []migration.Retirement { return retired },
		Sources:    func() map[string]string { return map[string]string{} },
		Spec:       func() guide.Spec { return migrationdsl.DSL },
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		ms           []*migration.Migration
		validateFunc func(got migrationdsl.ListOutput, err error)
	}{
		{
			name: "when the build has no migration, the list is empty",
			validateFunc: func(got migrationdsl.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]migrationdsl.Summary{}, got.Items)
			},
		},
		{
			name: "when the build has a migration, it is an item with what it does",
			ms:   []*migration.Migration{moveLog},
			validateFunc: func(got migrationdsl.ListOutput, err error) {
				s.Require().NoError(err)
				s.Equal([]migrationdsl.Summary{
					{
						Number: 5,
						Name:   "move-audit-log",
						Module: migration.Module,
						Since:  "v0.7.0",
						Does:   "Move the audit log",
					},
				}, got.Items)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(migrationdsl.List(context.Background(), deps(tt.ms, nil),
				migrationdsl.ListInput{}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		in           migrationdsl.GetInput
		validateFunc func(got migrationdsl.GetOutput, err error)
	}{
		{
			name: "when the name is of a migration, it has its units and its files",
			in:   migrationdsl.GetInput{Name: "move-audit-log"},
			validateFunc: func(got migrationdsl.GetOutput, err error) {
				s.Require().NoError(err)
				s.Equal(migrationdsl.GetOutput{
					Number: 5,
					Name:   "move-audit-log",
					Module: migration.Module,
					Since:  "v0.7.0",
					Does:   "Move the audit log",
					Stops:  []string{"osapi-controller"},
					Reads:  []string{"/var/lib/osapi/audit.log"},
					Writes: []string{"/var/lib/osapi/audit/*"},
				}, got)
			},
		},
		{
			name: "when no migration has the name, it is ErrNotFound",
			in:   migrationdsl.GetInput{Name: "no-such"},
			validateFunc: func(_ migrationdsl.GetOutput, err error) {
				s.ErrorIs(err, migrationdsl.ErrNotFound)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(migrationdsl.Get(context.Background(),
				deps([]*migration.Migration{moveLog}, nil), tt.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestSpec() {
	tests := []struct {
		name         string
		validateFunc func(got migrationdsl.SpecOutput, err error)
	}{
		{
			name: "when the spec is read, each kind is a section and the last is not yet",
			validateFunc: func(got migrationdsl.SpecOutput, err error) {
				s.Require().NoError(err)
				s.Equal("definition", got.Kinds[0].Kind)
				s.Equal(guide.KindNotYet, got.Kinds[len(got.Kinds)-1].Kind)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(migrationdsl.Spec(context.Background(), deps(nil, nil),
				migrationdsl.SpecInput{}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestValidate() {
	tests := []struct {
		name         string
		ms           []*migration.Migration
		retired      []migration.Retirement
		validateFunc func(got migrationdsl.ValidateOutput, err error)
	}{
		{
			name:    "when each migration keeps the rules, it is valid",
			ms:      []*migration.Migration{moveLog},
			retired: []migration.Retirement{{Number: 3, Name: "move-store"}},
			validateFunc: func(got migrationdsl.ValidateOutput, err error) {
				s.Require().NoError(err)
				s.True(got.Valid)
				s.Equal(1, got.Migrations)
				s.Equal(1, got.Retired)
				s.Empty(got.Fixes)
			},
		},
		{
			name: "when a migration breaks a rule, it fails with the problem and its fix",
			ms: []*migration.Migration{
				migration.Define(0, "Move", "", "", nil, nil),
			},
			validateFunc: func(got migrationdsl.ValidateOutput, err error) {
				s.ErrorIs(err, command.Fail())
				s.False(got.Valid)
				s.Equal(1, got.Migrations)
				s.Zero(got.Retired)
				rules := make([]string, 0, len(got.Problems))
				for _, p := range got.Problems {
					rules = append(rules, p.Rule)
					s.Equal(p.Fix, got.Fixes[p.Rule])
				}
				s.Equal([]string{"number", "name", "since", "doc", "funcs"}, rules)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(migrationdsl.Validate(context.Background(),
				deps(tt.ms, tt.retired), migrationdsl.ValidateInput{}))
		})
	}
}

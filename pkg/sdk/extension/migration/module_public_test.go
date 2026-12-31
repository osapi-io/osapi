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
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

type ModulePublicTestSuite struct {
	suite.Suite
}

func TestModulePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ModulePublicTestSuite))
}

func (s *ModulePublicTestSuite) TestModuleOf() {
	info := &debug.BuildInfo{
		Main: debug.Module{Path: "github.com/acme/osapi-build"},
		Deps: []*debug.Module{
			{Path: "github.com/acme/osapi-store"},
			{Path: "github.com/acme/osapi-store/v2"},
			{Path: "github.com/zeta/osapi-move"},
		},
	}
	tests := []struct {
		name         string
		pkg          string
		info         *debug.BuildInfo
		validateFunc func(pkg string)
	}{
		{
			name: "when the package is of osapi it is the module of osapi",
			pkg:  "github.com/osapi-io/osapi/internal/behaviors/install/migrations",
			validateFunc: func(pkg string) {
				s.Equal(migration.Module, migration.ModuleOf(pkg))
			},
		},
		{
			name: "when the package is of an extension it is the longest module that has it",
			pkg:  "github.com/acme/osapi-store/v2/migrations",
			info: info,
			validateFunc: func(pkg string) {
				s.Equal("github.com/acme/osapi-store/v2", migration.ModuleOf(pkg))
			},
		},
		{
			name: "when no module of the build has the package it is the package",
			pkg:  "example.com/other",
			info: info,
			validateFunc: func(pkg string) {
				s.Equal("example.com/other", migration.ModuleOf(pkg))
			},
		},
		{
			name: "when the build has no build info it is the package",
			pkg:  "github.com/acme/osapi-store/migrations",
			validateFunc: func(pkg string) {
				s.Equal("github.com/acme/osapi-store/migrations", migration.ModuleOf(pkg))
			},
		},
		{
			name: "when migrations of three modules register osapi runs first, then by module",
			info: info,
			validateFunc: func(string) {
				names := []string{"zeta.move", "acme.move-store", "move-store"}
				for i, by := range []string{
					"github.com/zeta/osapi-move", "github.com/acme/osapi-store/migrations",
					migration.Module + "/internal/behaviors/install/migrations",
				} {
					migration.RegisterBy(
						migration.Define(1, names[i], "v0.4.0", "Move", nil, nil),
						by,
					)
					defer migration.Unregister(names[i])
				}
				all := migration.All()
				got := make([]string, 0, len(all))
				for _, m := range all {
					got = append(got, m.Name)
				}
				s.Equal([]string{"move-store", "acme.move-store", "zeta.move"}, got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			migration.SetReadBuildInfo(func() (*debug.BuildInfo, bool) {
				return tt.info, tt.info != nil
			})
			tt.validateFunc(tt.pkg)
		})
	}
}

func (s *ModulePublicTestSuite) TearDownSubTest() {
	migration.ResetReadBuildInfo()
}

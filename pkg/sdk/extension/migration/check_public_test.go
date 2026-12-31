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

type CheckPublicTestSuite struct {
	suite.Suite
}

func TestCheckPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CheckPublicTestSuite))
}

func (s *CheckPublicTestSuite) TestProblems() {
	noop := changes(nil, nil)
	osapi := migration.Module + "/internal/behaviors/install/migrations"
	acme := "github.com/acme/osapi-store/migrations"
	tests := []struct {
		name         string
		ms           func() []*migration.Migration
		retired      []migration.Retirement
		validateFunc func(rules []string)
	}{
		{
			name: "when each migration keeps the rules there is no problem",
			ms: func() []*migration.Migration {
				return []*migration.Migration{
					migration.RegisterBy(
						migration.Define(1, "move-store", "v0.4.0", "Move", noop, noop),
						osapi,
					),
					migration.RegisterBy(
						migration.Define(1, "acme.move-store", "v0.4.0", "Move", noop, noop,
							migration.Reads("/var/lib/acme/old.db"),
							migration.Writes("/var/lib/acme/store/*", "*")),
						acme,
					),
				}
			},
			validateFunc: func(rules []string) {
				s.Empty(rules)
			},
		},
		{
			name: "when a migration breaks each rule each one is a problem",
			ms: func() []*migration.Migration {
				return []*migration.Migration{
					migration.RegisterBy(
						migration.Define(0, "acme.move", "0.4", " ", nil, noop,
							migration.Writes("var/lib/acme")),
						osapi,
					),
				}
			},
			validateFunc: func(rules []string) {
				s.Equal([]string{"number", "name", "since", "doc", "funcs", "paths"}, rules)
			},
		},
		{
			name: "when a path of Reads is relative or a path of Writes is not a pattern, " +
				"each one is a problem",
			ms: func() []*migration.Migration {
				return []*migration.Migration{
					migration.RegisterBy(
						migration.Define(1, "acme.move-store", "v0.4.0", "Move", noop, noop,
							migration.Reads("old.db"), migration.Writes("/var/lib/[")),
						acme,
					),
				}
			},
			validateFunc: func(rules []string) {
				s.Equal([]string{"paths", "paths"}, rules)
			},
		},
		{
			name: "when an extension has a name with no vendor it is a problem",
			ms: func() []*migration.Migration {
				return []*migration.Migration{
					migration.RegisterBy(
						migration.Define(1, "move-store", "v0.4.0", "Move", noop, noop),
						acme,
					),
				}
			},
			validateFunc: func(rules []string) {
				s.Equal([]string{"name"}, rules)
			},
		},
		{
			name: "when two migrations of a module have one number it is a problem",
			ms: func() []*migration.Migration {
				return []*migration.Migration{
					migration.RegisterBy(
						migration.Define(1, "move-store", "v0.4.0", "Move", noop, noop),
						osapi,
					),
					migration.RegisterBy(
						migration.Define(1, "move-keys", "v0.4.0", "Move", noop, noop),
						osapi,
					),
				}
			},
			validateFunc: func(rules []string) {
				s.Equal([]string{"number"}, rules)
			},
		},
		{
			name: "when a migration has the number or the name of a retired one it is a problem",
			ms: func() []*migration.Migration {
				return []*migration.Migration{
					migration.RegisterBy(
						migration.Define(3, "move-store", "v0.4.0", "Move", noop, noop),
						osapi,
					),
				}
			},
			retired: []migration.Retirement{{Number: 3, Name: "move-store", By: osapi}},
			validateFunc: func(rules []string) {
				s.Equal([]string{"number", "name"}, rules)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			migration.SetReadBuildInfo(func() (*debug.BuildInfo, bool) {
				return &debug.BuildInfo{
					Deps: []*debug.Module{{Path: "github.com/acme/osapi-store"}},
				}, true
			})
			ms := tt.ms()
			for _, m := range ms {
				defer migration.Unregister(m.Name)
			}
			var rules []string
			for _, p := range migration.Problems(ms, tt.retired) {
				rules = append(rules, p.Rule)
				s.NotEmpty(p.Fix)
				s.NotEmpty(p.Message)
			}
			tt.validateFunc(rules)
		})
	}
}

func (s *CheckPublicTestSuite) TestFixOf() {
	tests := []struct {
		name         string
		rule         string
		validateFunc func(fix string)
	}{
		{
			name: "when the rule is one of Rules it is its fix",
			rule: migration.RuleNumber,
			validateFunc: func(fix string) {
				s.Equal(migration.Rules[0].Fix, fix)
			},
		},
		{
			name: "when the rule is not one of Rules it has no fix",
			rule: "no-such-rule",
			validateFunc: func(fix string) {
				s.Empty(fix)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(migration.FixOf(tt.rule))
		})
	}
}

func (s *CheckPublicTestSuite) TearDownSubTest() {
	migration.ResetReadBuildInfo()
}

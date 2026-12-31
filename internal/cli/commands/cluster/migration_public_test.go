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

package cluster_test

import (
	"context"
	"strings"

	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/internal/sshexec"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// moveLog is the migration of this build in the tests of the migrations.
var moveLog = migration.Define(5, "move-audit-log", "v0.7.0", "Move the audit log",
	func(context.Context, migration.Host) ([]migration.Change, error) { return nil, nil },
	func(context.Context, migration.Host) ([]migration.Change, error) { return nil, nil },
	migration.Stops("osapi-controller"))

func (s *MethodsPublicTestSuite) TestMigrationStatus() {
	tests := []struct {
		name         string
		hosts        map[string]*fakeHost
		validateFunc func(cluster.MigrationStatusOutput, error)
	}{
		{
			name: "when one host ran the migration and the other did not, each host has its state",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: map[string]sshexec.Result{
					"cat " + migration.LedgerFile: {
						Stdout: []byte(`{"rows":[{"name":"move-audit-log",` +
							`"number":5,"time":"2026-12-30T10:00:00Z","build":"v0.7.0","result":"ok"}]}`),
					},
				}},
				"192.0.2.11": {answers: map[string]sshexec.Result{
					"cat " + migration.LedgerFile: {Code: 1, Stderr: []byte("No such file")},
				}},
			},
			validateFunc: func(out cluster.MigrationStatusOutput, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 2)
				s.Equal("192.0.2.10", out.Hosts[0].Address)
				s.Equal("ran", out.Hosts[0].Migrations[0].State)
				s.Equal("2026-12-30T10:00:00Z", out.Hosts[0].Migrations[0].Time)
				s.Equal("pending", out.Hosts[1].Migrations[0].State)
				s.Equal("the install did not run it yet", out.Hosts[1].Migrations[0].Why)
			},
		},
		{
			name: "when the migration failed on a host, its state has the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: map[string]sshexec.Result{
					"cat " + migration.LedgerFile: {
						Stdout: []byte(`{"rows":[{"name":"move-audit-log",` +
							`"number":5,"result":"both files are there"}]}`),
					},
				}},
			},
			validateFunc: func(out cluster.MigrationStatusOutput, err error) {
				s.Require().NoError(err)
				s.Equal("failed", out.Hosts[0].Migrations[0].State)
				s.Equal("both files are there", out.Hosts[0].Migrations[0].Why)
			},
		},
		{
			name: "when the ledger of a host does not parse, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: map[string]sshexec.Result{
					"cat " + migration.LedgerFile: {Stdout: []byte("{")},
				}},
			},
			validateFunc: func(_ cluster.MigrationStatusOutput, err error) {
				s.ErrorContains(err, "on 192.0.2.10, the ledger of the migrations")
			},
		},
		{
			name: "when a host does not answer, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.11": {fail: map[string]error{"cat ": errBoom}},
			},
			validateFunc: func(_ cluster.MigrationStatusOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			hosts := map[string]*fakeHost{"192.0.2.10": {}, "192.0.2.11": {}}
			for addr, h := range tc.hosts {
				hosts[addr] = h
			}
			d := s.deps(hosts, "")
			d.Migrations = func() []*migration.Migration { return []*migration.Migration{moveLog} }
			out, err := cluster.MigrationStatus(s.T().Context(), d,
				cluster.MigrationStatusInput{File: "/home/alice/cluster.yaml"})
			tc.validateFunc(out, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestMigrationGet() {
	tests := []struct {
		name         string
		in           cluster.MigrationGetInput
		hosts        map[string]*fakeHost
		validateFunc func(cluster.MigrationGetOutput, map[string]*fakeHost, error)
	}{
		{
			name: "when the migration is pending on one host, that host has what it changes",
			in:   cluster.MigrationGetInput{Name: "move-audit-log", AllowUnsigned: true},
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: planned(true)},
				"192.0.2.11": {answers: planned(false)},
			},
			validateFunc: func(
				out cluster.MigrationGetOutput,
				hosts map[string]*fakeHost,
				err error,
			) {
				s.Require().NoError(err)
				s.Equal("move-audit-log", out.Name)
				s.Len(out.Hosts[0].Migrations, 1)
				s.Empty(out.Hosts[1].Migrations)
				for _, h := range hosts {
					s.Contains(strings.Join(h.got, "\n"), "sudo -n rm -rf /run/osapi-plan")
				}
			},
		},
		{
			name: "when no migration of this build has the name, it is the error",
			in:   cluster.MigrationGetInput{Name: "no-such"},
			validateFunc: func(_ cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "no migration of this build has the name: "+
					"osapi dsl migration list has each one: no-such")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			hosts := map[string]*fakeHost{"192.0.2.10": {}, "192.0.2.11": {}}
			for addr, h := range tc.hosts {
				hosts[addr] = h
			}
			d := s.deps(hosts, "")
			d.Migrations = func() []*migration.Migration { return []*migration.Migration{moveLog} }
			tc.in.File = "/home/alice/cluster.yaml"
			out, err := cluster.MigrationGet(s.T().Context(), d, tc.in)
			tc.validateFunc(out, hosts, err)
		})
	}
}

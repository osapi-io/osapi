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
	"maps"
	"slices"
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
		file         string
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
		{
			name: "when a host leaves, it has no state",
			file: leavingFile(""),
			validateFunc: func(out cluster.MigrationStatusOutput, err error) {
				s.Require().NoError(err)
				s.Len(out.Hosts, 2)
			},
		},
		{
			name: "when the cluster file is not valid, it is the error",
			file: "url: https://ops.example.com\n",
			validateFunc: func(_ cluster.MigrationStatusOutput, err error) {
				s.ErrorContains(err, "/home/alice/cluster.yaml: ")
			},
		},
		{
			name: "when the private key cannot be read, it is the error",
			file: strings.Replace(clusterFile, "~/.ssh/id_ed25519", "/no/such/key", 1),
			validateFunc: func(_ cluster.MigrationStatusOutput, err error) {
				s.ErrorContains(err, "read the private key")
			},
		},
		{
			name: "when a host has no sudo with no password, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"sudo -n true": {Code: 1},
			}}},
			validateFunc: func(_ cluster.MigrationStatusOutput, err error) {
				s.ErrorContains(err, "the user of the file needs sudo with no password")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			hosts := map[string]*fakeHost{"192.0.2.10": {}, "192.0.2.11": {}}
			for addr, h := range tc.hosts {
				hosts[addr] = h
			}
			d := s.deps(hosts, tc.file)
			d.Migrations = func() []*migration.Migration { return []*migration.Migration{moveLog} }
			out, err := cluster.MigrationStatus(s.T().Context(), d,
				cluster.MigrationStatusInput{File: "/home/alice/cluster.yaml"})
			tc.validateFunc(out, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestMigrationGet() {
	pending := cluster.MigrationGetInput{Name: "move-audit-log", AllowUnsigned: true}
	tests := []struct {
		name         string
		file         string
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
		{
			name: "when the cluster splits NATS and the controller, each host plans with its " +
				"flags",
			file: strings.Replace(splitFile, "{address: 192.0.2.12, roles: [agent]}",
				"{address: 192.0.2.12, roles: [agent], privileged: [sysctl]}", 1),
			in: pending,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: planned(false)},
				"192.0.2.11": {answers: planned(false)},
				"192.0.2.12": {answers: planned(false)},
			},
			validateFunc: func(
				_ cluster.MigrationGetOutput,
				hosts map[string]*fakeHost,
				err error,
			) {
				s.Require().NoError(err)
				dry := "sudo -n /run/osapi-plan/osapi install --json --dry-run "
				s.Contains(strings.Join(hosts["192.0.2.10"].got, "\n"), dry+"--nats --nats-url ")
				s.Contains(strings.Join(hosts["192.0.2.11"].got, "\n"),
					dry+"--controller --url https://ops.example.com --nats-url ")
				s.Contains(slices.Collect(maps.Values(hosts["192.0.2.11"].stdin)), "{}")
				s.Contains(strings.Join(hosts["192.0.2.12"].got, "\n"),
					dry+"--agent --privileged install,sysctl")
			},
		},
		{
			name: "when a host leaves, it has no plan",
			file: leavingFile(""),
			in:   pending,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: planned(true)},
				"192.0.2.11": {answers: planned(false)},
			},
			validateFunc: func(out cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Len(out.Hosts, 2)
			},
		},
		{
			name: "when the cluster file is not valid, it is the error",
			file: "url: https://ops.example.com\n",
			in:   pending,
			validateFunc: func(_ cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "/home/alice/cluster.yaml: ")
			},
		},
		{
			name: "when the private key cannot be read, it is the error",
			file: strings.Replace(clusterFile, "~/.ssh/id_ed25519", "/no/such/key", 1),
			in:   pending,
			validateFunc: func(_ cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the private key")
			},
		},
		{
			name: "when the release binary of a host does not match its checksum, it is the error",
			in:   pending,
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux s390x\n")},
			}}},
			validateFunc: func(_ cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the host 192.0.2.10, linux/s390x: ")
			},
		},
		{
			name: "when uname -sm does not answer, it is the error",
			in:   pending,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(true), fail: map[string]error{"uname -sm": errBoom},
			}},
			validateFunc: func(_ cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when sha256sum /usr/local/bin/osapi does not answer, it is the error",
			in:   pending,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(
					true,
				),
				fail: map[string]error{"sha256sum /usr/local/bin/osapi": errBoom},
			}},
			validateFunc: func(_ cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when umask 077 does not answer, it is the error",
			in:   pending,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(true), fail: map[string]error{"umask 077": errBoom},
			}},
			validateFunc: func(_ cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when sha256sum /run/osapi-plan/osapi does not answer, it is the error",
			in:   pending,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(
					true,
				),
				fail: map[string]error{"sha256sum /run/osapi-plan/osapi": errBoom},
			}},
			validateFunc: func(_ cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when /run/osapi-plan/osapi install does not answer, it is the error",
			in:   pending,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(
					true,
				),
				fail: map[string]error{"/run/osapi-plan/osapi install": errBoom},
			}},
			validateFunc: func(_ cluster.MigrationGetOutput, _ map[string]*fakeHost, err error) {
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
			d := s.deps(hosts, tc.file)
			d.Migrations = func() []*migration.Migration { return []*migration.Migration{moveLog} }
			tc.in.File = "/home/alice/cluster.yaml"
			out, err := cluster.MigrationGet(s.T().Context(), d, tc.in)
			tc.validateFunc(out, hosts, err)
		})
	}
}

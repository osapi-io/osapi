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

package cluster_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// movePlan is the migration of the deprecated commands on the host where
// it is pending, as the API gives it, and moved is the same migration in
// the shape of the commands.
var (
	movePlan = client.InstallMigration{
		Number: 5, Name: "move-audit-log", Module: "github.com/osapi-io/osapi",
		Doc: "Move the audit log", Stops: []string{"osapi-controller"}, State: "pending",
		Time: "2026-12-30T10:00:00Z", Build: "v0.7.0", Why: "the install did not run it yet",
		Changes: []string{"/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log"},
	}
	moved = install.Migration{
		Number: 5, Name: "move-audit-log", Module: "github.com/osapi-io/osapi",
		Doc: "Move the audit log", Stops: []string{"osapi-controller"}, State: "pending",
		Time: "2026-12-30T10:00:00Z", Build: "v0.7.0", Why: "the install did not run it yet",
		Changes: []string{"/var/lib/osapi/audit.log: move to /var/lib/osapi/audit/audit.log"},
	}
)

type DeprecatedPublicTestSuite struct {
	suite.Suite

	previous trace.TracerProvider
	recorder *tracetest.SpanRecorder
}

func TestDeprecatedPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DeprecatedPublicTestSuite))
}

func (s *DeprecatedPublicTestSuite) SetupSubTest() {
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
}

func (s *DeprecatedPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// deps are the Deps of a controller that answers with answer, or with the
// code and the error of fail when it is not 0.
func (s *DeprecatedPublicTestSuite) deps(
	answer any,
	fail int,
) (cluster.Deps, func()) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if fail != 0 {
			w.WriteHeader(fail)
			_, _ = w.Write([]byte(`{"error":"the config names no bucket for the spec"}`))

			return
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))

	return cluster.Deps{
		Controller: func(context.Context) (*client.Client, error) {
			return client.New(srv.URL, "token"), nil
		},
		Tracer: func(context.Context, string) (func(context.Context) error, error) {
			return func(context.Context) error { return nil }, nil
		},
	}, srv.Close
}

// spanNamed reports whether the sub-test ended a span with name.
func (s *DeprecatedPublicTestSuite) spanNamed(
	name string,
) bool {
	for _, sp := range s.recorder.Ended() {
		if sp.Name() == name {
			return true
		}
	}

	return false
}

func (s *DeprecatedPublicTestSuite) TestMigrationStatus() {
	list := client.ClusterMigrationList{TotalItems: 2, Items: []client.ClusterMigrationHost{
		{
			Host: "web-01", Address: "192.0.2.11", Agent: true,
			Migrations: []client.InstallMigration{movePlan},
		},
		{Host: "lab-01", Agent: true, Note: "the agent sends no row of the ledger"},
		{Host: "192.0.2.12", Address: "192.0.2.12"},
	}}
	tests := []struct {
		name         string
		fail         int
		edit         func(d *cluster.Deps)
		validateFunc func(cluster.MigrationStatusOutput, error)
	}{
		{
			name: "when the controller answers, it gives each host in the shape of the " +
				"command",
			validateFunc: func(out cluster.MigrationStatusOutput, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 3)
				s.Equal("192.0.2.11", out.Hosts[0].Address)
				s.Equal([]install.Migration{moved}, out.Hosts[0].Migrations)
				s.Equal([]string{"lab-01", "lab-01", "the agent sends no row of the ledger"},
					[]string{out.Hosts[1].Address, out.Hosts[1].Host, out.Hosts[1].Note})
				s.Equal([]string{"192.0.2.12", "no agent of the host is in the registry"},
					[]string{out.Hosts[2].Address, out.Hosts[2].Note})
				s.Empty(out.Hosts[2].Migrations)
				s.True(s.spanNamed("cluster.migration.status"))
			},
		},
		{
			name: "when the controller refuses the read, it is the error",
			fail: http.StatusServiceUnavailable,
			validateFunc: func(_ cluster.MigrationStatusOutput, err error) {
				s.ErrorContains(err, "the config names no bucket for the spec")
			},
		},
		{
			name: "when the config of the CLI has no controller, it is the error",
			edit: func(d *cluster.Deps) {
				d.Controller = func(context.Context) (*client.Client, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.MigrationStatusOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the tracer does not start, it is the error",
			edit: func(d *cluster.Deps) {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.MigrationStatusOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d, stop := s.deps(list, tc.fail)
			defer stop()
			if tc.edit != nil {
				tc.edit(&d)
			}
			out, err := cluster.MigrationStatus(s.T().Context(), d,
				cluster.MigrationStatusInput{File: "osapi-cluster.yaml"})
			tc.validateFunc(out, err)
		})
	}
}

func (s *DeprecatedPublicTestSuite) TestMigrationGet() {
	plan := client.ClusterMigrationPlan{
		Name: "move-audit-log",
		Hosts: []client.ClusterMigrationHost{{
			Host: "web-01", Address: "192.0.2.11", Agent: true,
			Migrations: []client.InstallMigration{movePlan},
		}},
	}
	tests := []struct {
		name         string
		fail         int
		edit         func(d *cluster.Deps)
		validateFunc func(cluster.MigrationGetOutput, error)
	}{
		{
			name: "when the controller answers, it gives the plan in the shape of the " +
				"command",
			validateFunc: func(out cluster.MigrationGetOutput, err error) {
				s.Require().NoError(err)
				s.Equal("move-audit-log", out.Name)
				s.Require().Len(out.Hosts, 1)
				s.Equal([]install.Migration{moved}, out.Hosts[0].Migrations)
				s.True(s.spanNamed("cluster.migration.get"))
			},
		},
		{
			name: "when the controller refuses the read, it is the error",
			fail: http.StatusNotFound,
			validateFunc: func(_ cluster.MigrationGetOutput, err error) {
				s.Error(err)
			},
		},
		{
			name: "when the config of the CLI has no controller, it is the error",
			edit: func(d *cluster.Deps) {
				d.Controller = func(context.Context) (*client.Client, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.MigrationGetOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the tracer does not start, it is the error",
			edit: func(d *cluster.Deps) {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.MigrationGetOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d, stop := s.deps(plan, tc.fail)
			defer stop()
			if tc.edit != nil {
				tc.edit(&d)
			}
			out, err := cluster.MigrationGet(s.T().Context(), d, cluster.MigrationGetInput{
				Name: "move-audit-log", File: "osapi-cluster.yaml", AllowUnsigned: true,
			})
			tc.validateFunc(out, err)
		})
	}
}

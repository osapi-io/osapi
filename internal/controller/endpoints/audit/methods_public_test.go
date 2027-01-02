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
package audit_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	auditstore "github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/audit"
	"github.com/osapi-io/osapi/internal/controller/endpoints/audit/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/audit/mocks"
	"github.com/osapi-io/osapi/internal/sinks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	entryID = "550e8400-e29b-41d4-a716-446655440000"
)

// signingKey signs every token a case sends.
var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-audit-group"}

var when = time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)

// full is an entry with each field set, and bare one with only those the
// store always has.
var (
	full = auditstore.Entry{
		ID: entryID, Timestamp: when, User: "ops@example.com",
		Roles: []types.Role{types.RoleAdmin}, Method: "POST", Path: "/api/node/web-01/command/exec",
		OperationID: "PostNodeCommandExec", SourceIP: "192.0.2.100",
		ResponseCode: 202, DurationMs: 42, TraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
		JobID: "7c9e6679-7425-40de-944b-e07fc1f90ae7", RequestSummary: `{"command":"uptime"}`,
		Steps: []auditstore.HostSteps{{
			Hostname: "web-01",
			Steps:    []types.Step{{Behavior: "managedfile", Method: "update", Error: "denied"}},
		}},
		Hosts: map[string]int{"failed": 1, "unchanged": 2999},
	}
	bare = auditstore.Entry{
		ID: entryID, Timestamp: when, User: "ops@example.com", Roles: []types.Role{types.RoleRead},
		Method: "GET", Path: "/api/agent", SourceIP: "192.0.2.1", ResponseCode: 200,
	}
)

// scope is a target scope, and web, all and short are entries of requests
// to a target in it, to _all, and to the bare path of a node.
var (
	scope = []string{"group:web"}
	web   = auditstore.Entry{
		ID: "web", Method: "GET", Path: "/api/node/group:web.dev/hostname",
	}
	all = auditstore.Entry{
		ID: "all", Method: "GET", Path: "/api/node/_all/hostname",
	}
	short = auditstore.Entry{ID: "short", Method: "GET", Path: "/api/node/group:web"}
)

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl  *gomock.Controller
	store *mocks.MockStore
	sinks *mocks.MockSinkStatus
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.store = mocks.NewMockStore(s.ctrl)
	s.sinks = mocks.NewMockSinkStatus(s.ctrl)
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *MethodsPublicTestSuite) deps(
	configured bool,
) audit.Deps {
	if !configured {
		return audit.Deps{}
	}

	return audit.Deps{
		Store: s.store,
		Sinks: s.sinks,
		Hostnames: func(context.Context) map[string]string {
			return map[string]string{"d530664edc1c431e": "web-01"}
		},
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		in           audit.ListInput
		scope        []string
		noStore      bool
		setup        func()
		validateFunc func(audit.ListAuditResponse, error)
		// wantAttrs are on the span of the request.
		wantAttrs []attribute.KeyValue
	}{
		{
			name: "when the caller gives no limit, it keeps a page of 20 and maps each field",
			setup: func() {
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(append([]auditstore.Entry{full, bare}, many(148)...), nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(150, got.TotalItems)
				s.Require().Len(got.Items, 20)
				s.Equal(audit.Entry{
					ID:             entryID,
					Timestamp:      when,
					User:           "ops@example.com",
					Actor:          "user",
					What:           "Post node command exec",
					Roles:          []types.Role{types.RoleAdmin},
					Method:         "POST",
					Path:           "/api/node/web-01/command/exec",
					OperationID:    "PostNodeCommandExec",
					SourceIP:       "192.0.2.100",
					ResponseCode:   202,
					Result:         "ok",
					DurationMs:     42,
					TraceID:        "4bf92f3577b34da6a3ce929d0e0e4736",
					JobID:          "7c9e6679-7425-40de-944b-e07fc1f90ae7",
					RequestSummary: `{"command":"uptime"}`,
					Steps: []audit.HostSteps{{
						Hostname: "web-01",
						Steps: []types.Step{
							{Behavior: "managedfile", Method: "update", Error: "denied"},
						},
					}},
					Chain: []string{"web-01: managedfile update (failed)"},
					Hosts: map[string]int{"failed": 1, "unchanged": 2999},
				}, got.Items[0])
				s.Empty(got.Items[1].Steps)
				s.Empty(got.Items[1].Chain)
				s.Empty(got.Items[1].OperationID)
				s.Empty(got.Items[1].TraceID)
				s.Empty(got.Items[1].JobID)
				s.Empty(got.Items[1].RequestSummary)
				s.Equal("Read", got.Items[1].What)
			},
		},
		{
			name: "when the caller gives a limit and an offset, it keeps that page",
			in:   audit.ListInput{Limit: 10, Offset: 20},
			setup: func() {
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(many(35), nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(35, got.TotalItems)
				s.Require().Len(got.Items, 10)
				s.Equal("e-20", got.Items[0].ID)
				s.Equal("e-29", got.Items[9].ID)
			},
		},
		{
			name: "when the log is empty, the counts are zero and the page is empty",
			setup: func() {
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(nil, nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(audit.ListAuditResponse{
					ResultCounts: map[string]int{"ok": 0, "refused": 0, "rejected": 0, "failed": 0},
					Items:        []audit.Entry{},
				}, got)
			},
		},
		{
			name: "when no filter is set, it counts the writes, the reads and each result",
			setup: func() {
				refused, rejected, failed := full, full, bare
				refused.ResponseCode, rejected.ResponseCode = 403, 400
				failed.ResponseCode = 503
				unauthorized := bare
				unauthorized.ResponseCode = 401
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf([]auditstore.Entry{
						full, bare, refused, rejected, failed, unauthorized,
					}, nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(6, got.TotalItems)
				s.Equal(3, got.Writes)
				s.Equal(3, got.Reads)
				s.Equal(map[string]int{"ok": 2, "refused": 2, "rejected": 1, "failed": 1},
					got.ResultCounts)
			},
		},
		{
			name: "when a filter is set, it reads the whole log and pages the entries that match",
			in:   audit.ListInput{Writes: true, Limit: 1},
			setup: func() {
				other := full
				other.ID = "other"
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf([]auditstore.Entry{bare, full, other}, nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems, "the GET is not a write")
				s.Require().Len(got.Items, 1)
				s.Equal(entryID, got.Items[0].ID)
				s.Equal(2, got.Writes)
				s.Equal(1, got.Reads)
				s.Equal(map[string]int{"ok": 2, "refused": 0, "rejected": 0, "failed": 0},
					got.ResultCounts)
			},
		},
		{
			name: "when each filter is set, an entry must match each",
			in: audit.ListInput{
				User: "ops@example.com", Operation: "EXEC", Status: 202, Offset: 0,
			},
			setup: func() {
				otherUser, otherStatus, otherPath := full, full, full
				otherUser.User = "dev@example.com"
				otherStatus.ResponseCode = 403
				otherPath.OperationID, otherPath.Path = "GetNodeHostname", "/api/node/web-01/hostname"
				byPath := full
				byPath.OperationID = ""
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf([]auditstore.Entry{full, otherUser, otherStatus, otherPath, byPath}, nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems, "the operation ID or the path, in any case")
			},
			wantAttrs: []attribute.KeyValue{
				attribute.Bool("osapi.audit.writes", false),
				attribute.String("osapi.audit.user", "ops@example.com"),
				attribute.String("osapi.audit.operation", "EXEC"),
				attribute.Int("osapi.audit.status", 202),
				attribute.String("osapi.audit.target", ""),
			},
		},
		{
			name: "when the target is set, only the entries with exactly that target match",
			in:   audit.ListInput{Target: "api"},
			setup: func() {
				cert := auditstore.Entry{ID: "cert", Action: "cert.create", Target: "api"}
				longer := auditstore.Entry{ID: "longer", Action: "cert.create", Target: "api-old"}
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf([]auditstore.Entry{cert, longer, full}, nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(1, got.TotalItems)
				s.Require().Len(got.Items, 1)
				s.Equal("cert", got.Items[0].ID)
			},
			wantAttrs: []attribute.KeyValue{
				attribute.String("osapi.audit.target", "api"),
			},
		},
		{
			name: "when the offset is past the entries that match, the page is empty",
			in:   audit.ListInput{Status: 500, Offset: 5},
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf([]auditstore.Entry{full}, nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Zero(got.TotalItems)
				s.Empty(got.Items)
			},
		},
		{
			name: "when a filter is set and the store fails, the caller gets a message without the store's error",
			in:   audit.ListInput{User: "x"},
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(nil, errors.New("nats: timeout")))
			},
			validateFunc: func(_ audit.ListAuditResponse, err error) {
				s.EqualError(err, "failed to list audit entries")
			},
		},
		{
			name:    "when the audit log is not configured, it is ErrNotConfigured and names the setting",
			noStore: true,
			setup:   func() {},
			validateFunc: func(_ audit.ListAuditResponse, err error) {
				s.ErrorIs(err, audit.ErrNotConfigured)
				s.ErrorContains(err, "nats.audit.stream")
			},
		},
		{
			name: "when the store fails, the caller gets a message without the store's error",
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(nil, errors.New("nats: timeout")))
			},
			validateFunc: func(_ audit.ListAuditResponse, err error) {
				s.EqualError(err, "failed to list audit entries")
				s.ErrorContains(errors.Unwrap(err), "nats: timeout")
			},
		},
		{
			name:  "when the token is scoped, it reads the whole log and counts only the entries in its scope",
			in:    audit.ListInput{Limit: 1},
			scope: scope,
			setup: func() {
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf([]auditstore.Entry{full, web, bare, all, short}, nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems, "only the entries for group:web and its children")
				s.Require().Len(got.Items, 1)
				s.Equal("web", got.Items[0].ID)
			},
		},
		{
			name:  "when the token is scoped and the caller filters, both apply",
			in:    audit.ListInput{Operation: "hostname"},
			scope: scope,
			setup: func() {
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf([]auditstore.Entry{web, all, short}, nil))
			},
			validateFunc: func(got audit.ListAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(1, got.TotalItems)
				s.Equal("web", got.Items[0].ID)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			recorder := tracetest.NewSpanRecorder()
			ctx, request := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)).
				Tracer("test").
				Start(authtoken.WithTargets(context.Background(), tc.scope), "GET /api/audit")
			// The input as the route decodes it, with the default of each field.
			_, ok := server.Defaults(&tc.in)
			s.Require().True(ok)
			got, err := audit.List(ctx, s.deps(!tc.noStore), tc.in)
			request.End()

			tc.validateFunc(got, err)
			s.Subset(recorder.Ended()[0].Attributes(), tc.wantAttrs)
		})
	}
}

func (s *MethodsPublicTestSuite) TestExport() {
	// seq gives copies of entries the stream sequences n, n-1, ... newest
	// first, as the store reads them.
	seq := func(n uint64, entries ...auditstore.Entry) []auditstore.Entry {
		out := make([]auditstore.Entry, len(entries))
		for i, e := range entries {
			e.Seq = n - uint64(i)
			out[i] = e
		}

		return out
	}
	tests := []struct {
		name         string
		in           audit.ExportInput
		scope        []string
		noStore      bool
		setup        func()
		validateFunc func(audit.ExportAuditResponse, error)
	}{
		{
			name: "when the log fits in a page, it answers each entry and no next",
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(seq(2, full, bare), nil))
			},
			validateFunc: func(got audit.ExportAuditResponse, err error) {
				s.Require().NoError(err)
				s.Len(got.Items, 2)
				s.Equal("PostNodeCommandExec", got.Items[0].OperationID)
				s.Empty(got.Next)
			},
		},
		{
			name: "when the log is larger than the limit, next is the sequence of the last entry",
			in:   audit.ExportInput{Limit: 2},
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(seq(9, full, bare, web), nil))
			},
			validateFunc: func(got audit.ExportAuditResponse, err error) {
				s.Require().NoError(err)
				s.Len(got.Items, 2)
				s.Equal("8", got.Next)
			},
		},
		{
			name:  "when after is past the largest sequence, it is the error",
			in:    audit.ExportInput{After: "99999999999999999999", Limit: 2},
			setup: func() {},
			validateFunc: func(_ audit.ExportAuditResponse, err error) {
				s.EqualError(err, "failed to read the after of the page")
				s.ErrorIs(err, strconv.ErrRange)
			},
		},
		{
			name: "when after is set, it reads the entries older than it",
			in:   audit.ExportInput{After: "8", Limit: 2},
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(8), gomock.Any()).
					DoAndReturn(scanOf(seq(7, web), nil))
			},
			validateFunc: func(got audit.ExportAuditResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal("web", got.Items[0].ID)
				s.Empty(got.Next)
			},
		},
		{
			name: "when the log is exactly the limit, there is no next",
			in:   audit.ExportInput{Limit: 2},
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(seq(2, full, bare), nil))
			},
			validateFunc: func(got audit.ExportAuditResponse, err error) {
				s.Require().NoError(err)
				s.Len(got.Items, 2)
				s.Empty(got.Next)
			},
		},
		{
			name: "when the store is empty, it answers an empty page",
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(nil, nil))
			},
			validateFunc: func(got audit.ExportAuditResponse, err error) {
				s.Require().NoError(err)
				s.Equal(audit.ExportAuditResponse{Items: []audit.Entry{}}, got)
			},
		},
		{
			name:    "when the audit log is not configured, it is ErrNotConfigured",
			noStore: true,
			setup:   func() {},
			validateFunc: func(_ audit.ExportAuditResponse, err error) {
				s.ErrorIs(err, audit.ErrNotConfigured)
			},
		},
		{
			name: "when the store fails, the caller gets a message without the store's error",
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(nil, errors.New("nats: timeout")))
			},
			validateFunc: func(_ audit.ExportAuditResponse, err error) {
				s.EqualError(err, "failed to list all audit entries")
			},
		},
		{
			name:  "when the token is scoped, a page holds only the entries in its scope",
			in:    audit.ExportInput{Limit: 1},
			scope: scope,
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(seq(5, full, web, bare, all, short), nil))
			},
			validateFunc: func(got audit.ExportAuditResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal("web", got.Items[0].ID)
				s.Equal("4", got.Next)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			// The input as the route decodes it, with the default of each field.
			_, ok := server.Defaults(&tc.in)
			s.Require().True(ok)
			tc.validateFunc(audit.Export(ctx, s.deps(!tc.noStore), tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		scope        []string
		noStore      bool
		setup        func()
		validateFunc func(audit.EntryResponse, error)
	}{
		{
			name: "when the store has the entry, it answers it",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(&full, nil)
			},
			validateFunc: func(got audit.EntryResponse, err error) {
				s.Require().NoError(err)
				s.Equal(entryID, got.Entry.ID)
				s.Equal("7c9e6679-7425-40de-944b-e07fc1f90ae7", got.Entry.JobID)
				s.Equal([]string{"web-01: managedfile update (failed)"}, got.Entry.Chain)
				s.Equal("user", got.Entry.Actor)
				s.Equal("ok", got.Entry.Result)
			},
		},
		{
			name: "when the request was refused, the entry has the result refused",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(&auditstore.Entry{
					ID: entryID, User: "ops@example.com", Method: "GET", ResponseCode: 403,
				}, nil)
			},
			validateFunc: func(got audit.EntryResponse, err error) {
				s.Require().NoError(err)
				s.Equal("refused", got.Entry.Result)
			},
		},
		{
			name: "when the entry names a machine by its machine ID, it has its hostname",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(&auditstore.Entry{
					ID: entryID, User: "ops@example.com", Action: "admission.admit",
					Target: "d530664edc1c431e",
				}, nil)
			},
			validateFunc: func(got audit.EntryResponse, err error) {
				s.Require().NoError(err)
				s.Equal("web-01", got.Entry.Hostname)
			},
		},
		{
			name: "when an agent made the entry, the hostname is of its user",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(&auditstore.Entry{
					ID: entryID, Actor: auditstore.ActorAgent, User: "d530664edc1c431e",
					Action: "enrollment.request", Target: "web-01.example.com",
				}, nil)
			},
			validateFunc: func(got audit.EntryResponse, err error) {
				s.Require().NoError(err)
				s.Equal("web-01", got.Entry.Hostname)
			},
		},
		{
			name: "when the entry has no roles, it answers an empty list, never null",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(&auditstore.Entry{
					ID:     entryID,
					Actor:  auditstore.ActorLocal,
					User:   "ops",
					Action: "jointoken.create",
				}, nil)
			},
			validateFunc: func(got audit.EntryResponse, err error) {
				s.Require().NoError(err)
				s.NotNil(got.Entry.Roles)
				s.Empty(got.Entry.Roles)
				s.Equal("local", got.Entry.Actor)
			},
		},
		{
			name: "when the store does not have the entry, it is ErrNotFound and names the ID",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(nil, auditstore.ErrNotFound)
			},
			validateFunc: func(_ audit.EntryResponse, err error) {
				s.ErrorIs(err, audit.ErrNotFound)
				s.ErrorContains(err, entryID)
			},
		},
		{
			name:    "when the audit log is not configured, it is ErrNotConfigured",
			noStore: true,
			setup:   func() {},
			validateFunc: func(_ audit.EntryResponse, err error) {
				s.ErrorIs(err, audit.ErrNotConfigured)
			},
		},
		{
			name: "when the store fails, the caller gets a message without the store's error",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ audit.EntryResponse, err error) {
				s.EqualError(err, "failed to get audit entry")
			},
		},
		{
			name:  "when a scoped token gets an entry in its scope, it answers it",
			scope: scope,
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(&web, nil)
			},
			validateFunc: func(got audit.EntryResponse, err error) {
				s.Require().NoError(err)
				s.Equal("web", got.Entry.ID)
			},
		},
		{
			name:  "when a scoped token gets an entry for _all, it is ErrNotFound",
			scope: scope,
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(&all, nil)
			},
			validateFunc: func(_ audit.EntryResponse, err error) {
				s.ErrorIs(err, audit.ErrNotFound)
			},
		},
		{
			name:  "when a scoped token gets an entry with no target, it is ErrNotFound",
			scope: scope,
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(&bare, nil)
			},
			validateFunc: func(_ audit.EntryResponse, err error) {
				s.ErrorIs(err, audit.ErrNotFound)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			tc.validateFunc(
				audit.Get(ctx, s.deps(!tc.noStore), audit.GetInput{ID: entryID}),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestSinks() {
	delivered := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name         string
		noStore      bool
		setup        func()
		validateFunc func(audit.SinksResponse, error)
	}{
		{
			name: "when the controller has sinks, it answers each with its state, in order",
			setup: func() {
				s.sinks.EXPECT().Status(gomock.Any()).Return([]sinks.Status{
					{
						Name:        "siem",
						Type:        "acme.relay",
						Destination: "https://siem.example.com/osapi",
						Reconciler:  "audit-sink-siem",
						Position:    12,
						DeliveredAt: delivered,
					},
					{
						Name:        "logs",
						Type:        "syslog",
						Destination: "syslog.example.com:6514",
						Backlog:     7,
						Error:       "connect to syslog.example.com:6514: refused",
						ErrorAt:     delivered,
					},
				}, nil)
			},
			validateFunc: func(got audit.SinksResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Equal(audit.Sink{
					Name:        "siem",
					Type:        "acme.relay",
					Destination: "https://siem.example.com/osapi",
					Reconciler:  "audit-sink-siem",
					Position:    12,
					DeliveredAt: delivered,
				}, got.Items[0])
				s.Equal("syslog", got.Items[1].Type)
				s.Equal(uint64(7), got.Items[1].Backlog)
				s.Equal("connect to syslog.example.com:6514: refused", got.Items[1].Error)
				s.Equal(delivered, got.Items[1].ErrorAt)
			},
		},
		{
			name: "when the controller has no sink, it answers an empty list",
			setup: func() {
				s.sinks.EXPECT().Status(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(got audit.SinksResponse, err error) {
				s.Require().NoError(err)
				s.Equal(audit.SinksResponse{Items: []audit.Sink{}}, got)
			},
		},
		{
			name: "when a consumer does not read, it is the error",
			setup: func() {
				s.sinks.EXPECT().Status(gomock.Any()).Return(nil, errors.New("read the consumer"))
			},
			validateFunc: func(_ audit.SinksResponse, err error) {
				s.EqualError(err, "read the consumer")
			},
		},
		{
			name:    "when the controller keeps no audit log, it is ErrNotConfigured",
			noStore: true,
			setup:   func() {},
			validateFunc: func(_ audit.SinksResponse, err error) {
				s.ErrorIs(err, audit.ErrNotConfigured)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(
				audit.Sinks(context.Background(), s.deps(!tc.noStore), audit.SinksInput{}),
			)
		})
	}
}

func token(
	perms ...string,
) string {
	t, _ := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, nil)

	return t
}

func (s *MethodsPublicTestSuite) TestLocal() {
	when := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	in := audit.LocalInput{Body: audit.LocalEntry{
		ID: entryID, Timestamp: when, User: "ops", Action: types.LocalActionClusterApply,
		Target: "https://controller.example.com:8080", ResponseCode: http.StatusOK,
		Summary: "machine=laptop version=v1.0.0 hosts=controller.example.com",
	}}
	id := audit.LocalID("admin@example.com", entryID)
	tests := []struct {
		name    string
		noStore bool
		// trace is a request in a trace.
		trace        bool
		setup        func()
		validateFunc func(error)
	}{
		{
			name: "the server sets the user, the time and the ID, and the run's go in their own fields",
			setup: func() {
				before := time.Now()
				s.store.EXPECT().Get(gomock.Any(), id).Return(nil, auditstore.ErrNotFound)
				s.store.EXPECT().Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, e auditstore.Entry) error {
						s.WithinRange(e.Timestamp, before, time.Now())
						e.Timestamp = time.Time{}
						s.Equal(auditstore.Entry{
							ID: id, User: "admin@example.com", RunUser: "ops", OccurredAt: when,
							Actor:  auditstore.ActorLocal,
							Action: "cluster.apply", Target: "https://controller.example.com:8080",
							ResponseCode: http.StatusOK,
							RequestSummary: "machine=laptop version=v1.0.0 " +
								"hosts=controller.example.com",
						}, e)

						return nil
					})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:  "when the request has a trace, the entry has its trace ID",
			trace: true,
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), id).Return(nil, auditstore.ErrNotFound)
				s.store.EXPECT().Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, e auditstore.Entry) error {
						s.Equal("4bf92f3577b34da6a3ce929d0e0e4736", e.TraceID)

						return nil
					})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the log has the entry, it writes nothing",
			setup: func() {
				s.store.EXPECT().
					Get(gomock.Any(), id).
					Return(&auditstore.Entry{ID: id}, nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the log does not read, it is an internal error",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), id).Return(nil, errors.New("timeout"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "failed to read the audit log")
			},
		},
		{
			name: "when the write fails, it is an internal error",
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), id).Return(nil, auditstore.ErrNotFound)
				s.store.EXPECT().Write(gomock.Any(), gomock.Any()).Return(errors.New("timeout"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "failed to write the audit entry")
			},
		},
		{
			name:    "when the controller keeps no audit log, it is ErrNotConfigured",
			noStore: true,
			setup:   func() {},
			validateFunc: func(err error) {
				s.ErrorIs(err, audit.ErrNotConfigured)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx := authtoken.WithSubject(context.Background(), "admin@example.com")
			if tc.trace {
				tid, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
				s.Require().NoError(err)
				sid, err := trace.SpanIDFromHex("00f067aa0ba902b7")
				s.Require().NoError(err)
				ctx = trace.ContextWithSpanContext(
					ctx,
					trace.NewSpanContext(trace.SpanContextConfig{
						TraceID: tid, SpanID: sid,
					}),
				)
			}
			_, err := audit.Local(ctx, s.deps(!tc.noStore), in)
			tc.validateFunc(err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestLocalID() {
	tests := []struct {
		name  string
		a, b  [2]string
		equal bool
	}{
		{
			name:  "a second send of a run ID with the same subject is the same ID",
			a:     [2]string{"admin@example.com", entryID},
			b:     [2]string{"admin@example.com", entryID},
			equal: true,
		},
		{
			name: "the run ID of another subject is another ID",
			a:    [2]string{"admin@example.com", entryID},
			b:    [2]string{"other@example.com", entryID},
		},
		{
			name: "another run ID of the same subject is another ID",
			a:    [2]string{"admin@example.com", entryID},
			b:    [2]string{"admin@example.com", "7c9e6679-7425-40de-944b-e07fc1f90ae7"},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			a, b := audit.LocalID(tc.a[0], tc.a[1]), audit.LocalID(tc.b[0], tc.b[1])
			s.Require().NoError(uuid.Validate(a))
			s.Equal(tc.equal, a == b)
		})
	}
}

// TestRoutes runs requests through the generated routes, with the auth, the
// decoding, the validation and the status mapping of the endpoint runtime.
func (s *MethodsPublicTestSuite) TestRoutes() {
	local := `{"id":"` + entryID + `","timestamp":"2026-12-30T09:00:00Z","user":"ops",` +
		`"action":"cluster.apply","target":"https://controller.example.com:8080",` +
		`"response_code":200,"summary":"machine=laptop"}`
	tests := []struct {
		name string
		// method is the method of the request; "" is GET.
		method   string
		body     string
		path     string
		token    string
		noStore  bool
		setup    func()
		wantCode int
		wantBody string
	}{
		{
			name:   "when the token has audit:write, a local entry is a 204",
			method: http.MethodPost,
			path:   "/api/audit/local",
			body:   local,
			token:  token("audit:write"),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), audit.LocalID("test", entryID)).
					Return(nil, auditstore.ErrNotFound)
				s.store.EXPECT().Write(gomock.Any(), gomock.Any()).Return(nil)
			},
			wantCode: http.StatusNoContent,
		},
		{
			name:   "when the entry is of a migration that an install ran, a local entry is a 204",
			method: http.MethodPost,
			path:   "/api/audit/local",
			body:   strings.Replace(local, "cluster.apply", "install.migrate", 1),
			token:  token("audit:write"),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), audit.LocalID("test", entryID)).
					Return(nil, auditstore.ErrNotFound)
				s.store.EXPECT().Write(gomock.Any(), gomock.Any()).Return(nil)
			},
			wantCode: http.StatusNoContent,
		},
		{
			name:     "when the token has only audit:read, a local entry is a 403",
			method:   http.MethodPost,
			path:     "/api/audit/local",
			body:     local,
			token:    token("audit:read"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:     "when the action is of no run of osapi cluster, a local entry is a 400",
			method:   http.MethodPost,
			path:     "/api/audit/local",
			body:     strings.Replace(local, "cluster.apply", "token.generate", 1),
			token:    token("audit:write"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:  "when the token has audit:read, list is a 200",
			path:  "/api/audit",
			token: token("audit:read"),
			setup: func() {
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(nil, nil))
			},
			wantCode: http.StatusOK,
			wantBody: `{"total_items":0,"writes":0,"reads":0,` +
				`"result_counts":{"failed":0,"ok":0,"refused":0,"rejected":0},"items":[]}`,
		},
		{
			name:  "when the caller gives a limit and an offset, list keeps that page",
			path:  "/api/audit?limit=10&offset=20",
			token: token("audit:read"),
			setup: func() {
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(nil, nil))
			},
			wantCode: http.StatusOK,
		},
		{
			name:  "when the caller gives a target, list leaves out the entries of another target",
			path:  "/api/audit?target=api",
			token: token("audit:read"),
			setup: func() {
				s.store.EXPECT().Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf([]auditstore.Entry{{ID: "web", Target: "web"}}, nil))
			},
			wantCode: http.StatusOK,
			wantBody: `{"total_items":0,"writes":0,"reads":0,` +
				`"result_counts":{"failed":0,"ok":0,"refused":0,"rejected":0},"items":[]}`,
		},
		{
			name:     "when the limit is 0, list is a 400",
			path:     "/api/audit?limit=0",
			token:    token("audit:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the limit is 0, export is a 400",
			path:     "/api/audit/export?limit=0",
			token:    token("audit:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the limit is over 100, it is a 400",
			path:     "/api/audit?limit=101",
			token:    token("audit:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when the offset is negative, it is a 400",
			path:     "/api/audit?offset=-1",
			token:    token("audit:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when there is no token, it is a 401",
			path:     "/api/audit",
			setup:    func() {},
			wantCode: http.StatusUnauthorized,
		},
		{
			name:     "when the token lacks audit:read, it is a 403",
			path:     "/api/audit/export",
			token:    token("agent:read"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:  "when the token has audit:read, sinks is a 200",
			path:  "/api/audit/sinks",
			token: token("audit:read"),
			setup: func() {
				s.sinks.EXPECT().Status(gomock.Any()).Return([]sinks.Status{
					{
						Name:        "logs",
						Type:        "syslog",
						Destination: "syslog.example.com:6514",
						Reconciler:  "audit-sink-logs",
						Position:    3,
					},
				}, nil)
			},
			wantCode: http.StatusOK,
			wantBody: `{"total_items":1,"items":[{"name":"logs","type":"syslog",` +
				`"destination":"syslog.example.com:6514","reconciler":"audit-sink-logs",` +
				`"position":3,"backlog":0}]}`,
		},
		{
			name:     "when the token lacks audit:read, sinks is a 403",
			path:     "/api/audit/sinks",
			token:    token("agent:read"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:     "when the controller keeps no audit log, sinks is a 503",
			path:     "/api/audit/sinks",
			token:    token("audit:read"),
			noStore:  true,
			setup:    func() {},
			wantCode: http.StatusServiceUnavailable,
		},
		{
			name:  "when the token has audit:read, export is a 200",
			path:  "/api/audit/export",
			token: token("audit:read"),
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf([]auditstore.Entry{bare}, nil))
			},
			wantCode: http.StatusOK,
		},
		{
			name:  "when the entry is there, get is a 200",
			path:  "/api/audit/" + entryID,
			token: token("audit:read"),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(&bare, nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:     "when the ID is not a UUID, it is a 400",
			path:     "/api/audit/not-a-uuid",
			token:    token("audit:read"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:  "when the entry is not there, it is a 404",
			path:  "/api/audit/" + entryID,
			token: token("audit:read"),
			setup: func() {
				s.store.EXPECT().Get(gomock.Any(), entryID).Return(nil, auditstore.ErrNotFound)
			},
			wantCode: http.StatusNotFound,
		},
		{
			name:     "when the audit log is not configured, it is a 503",
			path:     "/api/audit",
			token:    token("audit:read"),
			noStore:  true,
			setup:    func() {},
			wantCode: http.StatusServiceUnavailable,
		},
		{
			name:  "when the store fails, it is a 500 that does not name the store's error",
			path:  "/api/audit/export",
			token: token("audit:read"),
			setup: func() {
				s.store.EXPECT().
					Scan(gomock.Any(), uint64(0), gomock.Any()).
					DoAndReturn(scanOf(nil, errors.New("nats: timeout")))
			},
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"failed to list all audit entries","reason":"server_error"}`,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			srv := server.New(slog.Default(), authtoken.Keys{signingKey}, nil, s.deps(!tc.noStore))
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))
			method := cmp.Or(tc.method, http.MethodGet)
			req := httptest.NewRequest(method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			s.Equal(tc.wantCode, rec.Code, rec.Body.String())
			if tc.wantBody != "" {
				s.JSONEq(tc.wantBody, rec.Body.String())
			}
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

// many is n entries of reads, newest first, with the IDs e-0 to e-<n-1>.
func many(
	n int,
) []auditstore.Entry {
	out := make([]auditstore.Entry, n)
	for i := range out {
		out[i] = bare
		out[i].ID = fmt.Sprintf("e-%d", i)
	}

	return out
}

// scanOf is a Scan of the store that gives each of entries, in order, then
// returns err.
func scanOf(
	entries []auditstore.Entry,
	err error,
) func(context.Context, uint64, func(auditstore.Entry) bool) error {
	return func(_ context.Context, _ uint64, fn func(auditstore.Entry) bool) error {
		for _, e := range entries {
			if !fn(e) {
				break
			}
		}

		return err
	}
}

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

package api_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/mocks"
	_ "github.com/osapi-io/osapi/internal/behaviors/command"
	_ "github.com/osapi-io/osapi/internal/behaviors/container/docker"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type AuditMiddlewarePublicTestSuite struct {
	suite.Suite
}

func (s *AuditMiddlewarePublicTestSuite) TestAuditMiddleware() {
	tests := []struct {
		name string
		// route is the route of the handler, as echo names it; "" is path.
		route       string
		path        string
		method      string
		body        string
		contentType string
		jobID       string
		steps       map[string][]types.Step
		subject     string
		roles       []types.Role
		targets     []string
		// operationID is the operationId that the route sets, as Mount does.
		operationID string
		storeErr    error
		wantWrite   bool
		setupReq    func(req *http.Request) *http.Request
		// respond is the handler's answer; nil writes 200 "ok".
		respond func(c *echo.Context) error
		// wantCode is the code the client gets; 0 is 200.
		wantCode int
		// validateResponse checks the answer and the log, when it is set.
		validateResponse func(body string, log string)
		validateFunc     func(entry audit.Entry)
		validateBody     func(seen string)
		// waiting keeps the entry of an earlier write, which the store
		// refuses, before the request.
		waiting bool
		// stored checks that the store took the entry before the answer.
		stored bool
		// validateWriter checks the writer and its metrics after the request.
		validateWriter func(w *api.AuditWriter, metrics map[string]float64)
	}{
		{
			name:      "authenticated request is logged",
			path:      "/api/node/hostname",
			subject:   "user@example.com",
			roles:     []types.Role{types.RoleAdmin},
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal("user@example.com", entry.User)
				s.Equal("GET", entry.Method)
				s.Equal("/api/node/hostname", entry.Path)
				s.Equal(http.StatusOK, entry.ResponseCode)
				s.Equal([]types.Role{types.RoleAdmin}, entry.Roles)
				s.Empty(entry.Targets)
			},
		},
		{
			name:      "the target scope of the token is recorded",
			path:      "/api/node/web-01/hostname",
			subject:   "team-web",
			roles:     []types.Role{types.RoleOperator},
			targets:   []string{"group:web"},
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal([]string{"group:web"}, entry.Targets)
			},
		},
		{
			name:        "the operationId of the route is recorded",
			path:        "/api/node/web-01/hostname",
			subject:     "alice",
			operationID: "GetNodeHostname",
			wantWrite:   true,
			validateFunc: func(entry audit.Entry) {
				s.Equal("GetNodeHostname", entry.OperationID)
			},
		},
		{
			name:        "the arguments of command exec are their length and their SHA-256",
			route:       "/api/node/:hostname/command/exec",
			path:        "/api/node/web-01/command/exec",
			method:      http.MethodPost,
			body:        `{"command":"curl","args":["-H","Authorization: Bearer marker"]}`,
			contentType: "application/json",
			subject:     "user@example.com",
			roles:       []types.Role{types.RoleAdmin},
			wantWrite:   true,
			validateFunc: func(entry audit.Entry) {
				s.NotContains(entry.RequestSummary, "marker")
				s.Contains(entry.RequestSummary, `"command":"curl"`)
				s.Contains(entry.RequestSummary, "sha256")
			},
		},
		{
			name:        "the command line of command shell is its length and its SHA-256",
			route:       "/api/node/:hostname/command/shell",
			path:        "/api/node/web-01/command/shell",
			method:      http.MethodPost,
			body:        `{"command":"curl -H 'Authorization: Bearer marker'","cwd":"/tmp"}`,
			contentType: "application/json",
			subject:     "user@example.com",
			roles:       []types.Role{types.RoleAdmin},
			wantWrite:   true,
			validateFunc: func(entry audit.Entry) {
				s.NotContains(entry.RequestSummary, "marker")
				s.Contains(entry.RequestSummary, `"cwd":"/tmp"`)
			},
		},
		{
			name:        "the command of docker exec is the length and the SHA-256 of its JSON",
			route:       "/api/node/:hostname/docker/:name/exec",
			path:        "/api/node/web-01/docker/web/exec",
			method:      http.MethodPost,
			body:        `{"command":["sh","-c","echo marker"],"working_dir":"/srv"}`,
			contentType: "application/json",
			subject:     "user@example.com",
			roles:       []types.Role{types.RoleAdmin},
			wantWrite:   true,
			validateFunc: func(entry audit.Entry) {
				s.NotContains(entry.RequestSummary, "marker")
				s.Contains(entry.RequestSummary, `"working_dir":"/srv"`)
				s.Contains(entry.RequestSummary, "sha256")
			},
		},
		{
			name:        "the command of docker create is the length and the SHA-256 of its JSON",
			route:       "/api/node/:hostname/docker",
			path:        "/api/node/web-01/docker",
			method:      http.MethodPost,
			body:        `{"name":"web","image":"alpine:3.20","command":["echo","marker"]}`,
			contentType: "application/json",
			subject:     "user@example.com",
			roles:       []types.Role{types.RoleAdmin},
			wantWrite:   true,
			validateFunc: func(entry audit.Entry) {
				s.NotContains(entry.RequestSummary, "marker")
				s.Contains(entry.RequestSummary, `"image":"alpine:3.20"`)
				s.Contains(entry.RequestSummary, "sha256")
			},
		},
		{
			name:    "unauthenticated request is skipped",
			path:    "/api/node/hostname",
			subject: "",
		},
		{
			name:    "health path is excluded",
			path:    "/api/health",
			subject: "user@example.com",
		},
		{
			name:    "health ready path is excluded",
			path:    "/api/health/ready",
			subject: "user@example.com",
		},
		{
			name:    "metrics path is excluded",
			path:    "/metrics",
			subject: "user@example.com",
		},
		{
			name:    "the MCP path is excluded",
			path:    "/mcp",
			subject: "user@example.com",
		},
		{
			name:      "authenticated request with trace context captures trace ID",
			path:      "/api/node/hostname",
			subject:   "user@example.com",
			roles:     []types.Role{types.RoleAdmin},
			wantWrite: true,
			setupReq: func(req *http.Request) *http.Request {
				traceID, err := trace.TraceIDFromHex(
					"4bf92f3577b34da6a3ce929d0e0e4736",
				)
				s.Require().NoError(err)
				spanCtx := trace.NewSpanContext(trace.SpanContextConfig{
					TraceID:    traceID,
					SpanID:     trace.SpanID{1},
					TraceFlags: trace.FlagsSampled,
				})
				ctx := trace.ContextWithSpanContext(
					req.Context(), spanCtx,
				)
				return req.WithContext(ctx)
			},
			validateFunc: func(entry audit.Entry) {
				s.Equal(
					"4bf92f3577b34da6a3ce929d0e0e4736",
					entry.TraceID,
				)
			},
		},
		{
			name:      "store error is handled gracefully",
			path:      "/api/node/hostname",
			subject:   "user@example.com",
			roles:     []types.Role{types.RoleAdmin},
			storeErr:  fmt.Errorf("write failed"),
			wantWrite: true,
			validateWriter: func(w *api.AuditWriter, metrics map[string]float64) {
				// The entry of a read is not kept.
				s.True(w.Available())
				s.Equal(1.0, metrics["audit_writes_total/failed"])
			},
		},
		{
			name:      "a write gets its answer after the store took its entry",
			path:      "/api/node/hostname",
			method:    http.MethodPost,
			subject:   "user@example.com",
			roles:     []types.Role{types.RoleAdmin},
			wantWrite: true,
			stored:    true,
			validateWriter: func(w *api.AuditWriter, metrics map[string]float64) {
				s.True(w.Available())
				s.Equal(1.0, metrics["audit_writes_total/stored"])
				s.Equal(1.0, metrics["audit_write_seconds"])
			},
		},
		{
			name:      "a write whose entry the store refuses gets the answer of its handler, and its entry waits",
			path:      "/api/node/hostname",
			method:    http.MethodPost,
			subject:   "user@example.com",
			roles:     []types.Role{types.RoleAdmin},
			storeErr:  fmt.Errorf("write failed"),
			wantWrite: true,
			stored:    true,
			validateWriter: func(w *api.AuditWriter, metrics map[string]float64) {
				s.False(w.Available())
				s.Equal(1.0, metrics["audit_waiting"])
			},
		},
		{
			name:     "a write while the entry of a write waits is refused with 503, and its handler does not run",
			path:     "/api/node/hostname",
			method:   http.MethodPost,
			body:     `{"hostname":"web-02"}`,
			subject:  "user@example.com",
			roles:    []types.Role{types.RoleAdmin},
			waiting:  true,
			wantCode: http.StatusServiceUnavailable,
			validateResponse: func(body string, _ string) {
				s.Contains(body, api.ExportAuditUnavailable)
			},
			validateBody: func(seen string) {
				s.Empty(seen)
			},
			validateWriter: func(_ *api.AuditWriter, metrics map[string]float64) {
				s.Equal(1.0, metrics["audit_refused_total"])
			},
		},
		{
			name:      "a read while the entry of a write waits is answered",
			path:      "/api/node/hostname",
			subject:   "user@example.com",
			roles:     []types.Role{types.RoleAdmin},
			waiting:   true,
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal(http.MethodGet, entry.Method)
				s.Equal(http.StatusOK, entry.ResponseCode)
			},
		},
		{
			name:        "a mutating request records what it asked for",
			path:        "/api/node/command/shell",
			method:      http.MethodPost,
			body:        `{"command":"systemctl restart nginx","password":"hunter2"}`,
			contentType: "application/json",
			jobID:       "7c9e6679-7425-40de-944b-e07fc1f90ae7",
			subject:     "user@example.com",
			roles:       []types.Role{types.RoleAdmin},
			wantWrite:   true,
			validateFunc: func(entry audit.Entry) {
				s.Contains(entry.RequestSummary, "systemctl restart nginx")
				s.NotContains(entry.RequestSummary, "hunter2")
				s.Equal("7c9e6679-7425-40de-944b-e07fc1f90ae7", entry.JobID)
				s.Empty(entry.Steps)
			},
			validateBody: func(seen string) {
				// The handler still gets the body the middleware read.
				s.Contains(seen, "systemctl restart nginx")
			},
		},
		{
			name:        "a request whose job made calls records the steps of each host, the failed first, with the counts",
			path:        "/api/node/_all/sysctl/net.ipv4.ip_forward",
			method:      http.MethodPost,
			body:        `{"value":"1"}`,
			contentType: "application/json",
			jobID:       "7c9e6679-7425-40de-944b-e07fc1f90ae7",
			steps: map[string][]types.Step{
				"web-01": {{Behavior: "managedfile", Method: "update"}},
				"web-02": {{Behavior: "managedfile", Method: "update", Error: "denied"}},
			},
			subject:   "user@example.com",
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal([]audit.HostSteps{
					{
						Hostname: "web-02",
						Steps: []types.Step{
							{Behavior: "managedfile", Method: "update", Error: "denied"},
						},
					},
					{
						Hostname: "web-01",
						Steps:    []types.Step{{Behavior: "managedfile", Method: "update"}},
					},
				}, entry.Steps)
				s.Equal(map[string]int{"unchanged": 1, "failed": 1}, entry.Hosts)
			},
		},
		{
			name:        "a request that does not wait records the 202 and its job, with no steps",
			path:        "/api/node/web-01/sysctl/net.ipv4.ip_forward?no_wait=true",
			route:       "/api/node/web-01/sysctl/net.ipv4.ip_forward",
			method:      http.MethodPost,
			body:        `{"value":"1"}`,
			contentType: "application/json",
			jobID:       "7c9e6679-7425-40de-944b-e07fc1f90ae7",
			subject:     "user@example.com",
			wantWrite:   true,
			respond: func(c *echo.Context) error {
				return c.JSON(http.StatusAccepted, map[string]any{
					"job_id": "7c9e6679-7425-40de-944b-e07fc1f90ae7", "results": []any{},
				})
			},
			wantCode: http.StatusAccepted,
			validateFunc: func(entry audit.Entry) {
				s.Equal(http.StatusAccepted, entry.ResponseCode)
				s.Equal("7c9e6679-7425-40de-944b-e07fc1f90ae7", entry.JobID)
				s.Empty(entry.Steps)
			},
		},
		{
			name:        "a request that creates no job records none",
			path:        "/api/node/command/shell",
			method:      http.MethodPost,
			body:        `{"command":"ls"}`,
			contentType: "application/json",
			subject:     "user@example.com",
			wantWrite:   true,
			validateFunc: func(entry audit.Entry) {
				s.Empty(entry.JobID)
				s.Contains(entry.RequestSummary, "ls")
			},
		},
		{
			name:      "a read records no summary at all",
			path:      "/api/node/hostname",
			subject:   "user@example.com",
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Empty(entry.RequestSummary)
			},
		},
		{
			name:        "a stream is not read: the summary is its type and its size",
			path:        "/api/file/app.conf",
			method:      http.MethodPost,
			contentType: "application/octet-stream",
			subject:     "user@example.com",
			wantWrite:   true,
			setupReq: func(req *http.Request) *http.Request {
				// A read of the body fails, so a summary that read it says
				// [body unreadable].
				req.Body = io.NopCloser(failingReader{})
				req.ContentLength = 4

				return req
			},
			validateFunc: func(entry audit.Entry) {
				s.Equal("[application/octet-stream, 4 bytes]", entry.RequestSummary)
			},
		},
		{
			name:        "a body that cannot be read says so",
			path:        "/api/node/command/shell",
			method:      http.MethodPost,
			contentType: "application/json",
			subject:     "user@example.com",
			wantWrite:   true,
			setupReq: func(req *http.Request) *http.Request {
				req.Body = io.NopCloser(failingReader{})

				return req
			},
			validateFunc: func(entry audit.Entry) {
				// An entry that says nothing about what was asked reads the same
				// as one where nothing was asked, so it says this instead.
				s.Equal("[body unreadable]", entry.RequestSummary)
			},
		},
		{
			name:        "a request with no body at all",
			path:        "/api/node/command/shell",
			method:      http.MethodPost,
			contentType: "application/json",
			subject:     "user@example.com",
			wantWrite:   true,
			setupReq: func(req *http.Request) *http.Request {
				req.Body = nil

				return req
			},
			validateFunc: func(entry audit.Entry) {
				s.Empty(entry.RequestSummary)
			},
		},
		{
			name:        "a body too large to record is described instead",
			path:        "/api/node/command/shell",
			method:      http.MethodPost,
			body:        `{"note":"` + strings.Repeat("x", 70*1024) + `"}`,
			contentType: "application/json",
			subject:     "user@example.com",
			wantWrite:   true,
			validateFunc: func(entry audit.Entry) {
				s.Contains(entry.RequestSummary, "not recorded")
			},
			validateBody: func(seen string) {
				// The handler still gets all of it.
				s.Greater(len(seen), 70*1024)
			},
		},
		{
			name:    "a handler that writes its response records that status",
			method:  http.MethodPost,
			path:    "/api/file/f",
			subject: "ops@example.com",
			respond: func(c *echo.Context) error {
				return c.String(http.StatusCreated, "made")
			},
			wantCode:  http.StatusCreated,
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal(http.StatusCreated, entry.ResponseCode)
			},
		},
		{
			name:    "a handler that writes nothing records the default status",
			method:  http.MethodPost,
			path:    "/api/file/f",
			subject: "ops@example.com",
			respond: func(*echo.Context) error {
				return nil
			},
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal(http.StatusOK, entry.ResponseCode)
			},
		},
		{
			name:    "a handler that returns an HTTP error records its status",
			method:  http.MethodPost,
			path:    "/api/file/f",
			subject: "ops@example.com",
			respond: func(*echo.Context) error {
				return echo.NewHTTPError(http.StatusNotFound, "no such file")
			},
			wantCode:  http.StatusNotFound,
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal(http.StatusNotFound, entry.ResponseCode)
			},
		},
		{
			name:    "a handler that returns a plain error records 500",
			method:  http.MethodPost,
			path:    "/api/file/f",
			subject: "ops@example.com",
			respond: func(*echo.Context) error {
				return errors.New("store down")
			},
			wantCode:  http.StatusInternalServerError,
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal(http.StatusInternalServerError, entry.ResponseCode)
			},
		},
		{
			name:    "a handler that panics records 500, logs the panic and its stack, and answers with no panic text",
			method:  http.MethodPost,
			path:    "/api/file/f",
			subject: "ops@example.com",
			respond: func(*echo.Context) error {
				panic("half done")
			},
			wantCode:  http.StatusInternalServerError,
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal(http.StatusInternalServerError, entry.ResponseCode)
			},
			validateResponse: func(body string, log string) {
				s.NotContains(body, "half done")
				s.Contains(log, "level=ERROR")
				s.Contains(log, "handler panicked")
				s.Contains(log, "half done")
				s.Contains(log, "goroutine")
			},
		},
		{
			name:    "a handler that swaps the response writer records no status",
			method:  http.MethodPost,
			path:    "/api/file/f",
			subject: "ops@example.com",
			respond: func(c *echo.Context) error {
				c.SetResponse(httptest.NewRecorder())

				return nil
			},
			// The client's recorder gets nothing, which httptest reads as 200.
			wantWrite: true,
			validateFunc: func(entry audit.Entry) {
				s.Equal(0, entry.ResponseCode)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			store := mocks.NewMockStore(ctrl)

			// The middleware writes from a goroutine it does not join. The mock
			// closes this channel from the write, so the test waits on the call
			// itself rather than on a duration.
			written := make(chan struct{})
			var got audit.Entry
			var once sync.Once

			if tt.waiting {
				store.EXPECT().
					Write(gomock.Any(), gomock.Cond(func(e audit.Entry) bool { return e.ID == "held" })).
					Return(errors.New("the store is down")).
					AnyTimes()
			}
			if tt.wantWrite {
				// A kept entry is tried again, so the first write is the one
				// that the row checks.
				store.EXPECT().
					Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, entry audit.Entry) error {
						once.Do(func() {
							got = entry
							close(written)
						})
						return tt.storeErr
					}).
					MinTimes(1)
			} else {
				// Excluded and unauthenticated paths return before the
				// goroutine is started, so any write is a regression.
				store.EXPECT().Write(gomock.Any(), gomock.Any()).Times(0)
			}

			logs := &lockedBuffer{}
			logger := slog.New(slog.NewTextHandler(logs, nil))

			e := echo.New()
			// The order of the server: Recover outside the audit middleware.
			e.Use(middleware.Recover())
			reader := sdkmetric.NewManualReader()
			meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("osapi")
			mw, w, err := api.ExportAuditMiddleware(store, logger, time.Second, meter)
			s.Require().NoError(err)
			defer w.Close(context.Background())
			if tt.waiting {
				w.Save(audit.Entry{ID: "held"})
			}
			e.Use(mw)

			method := tt.method
			if method == "" {
				method = http.MethodGet
			}

			seenBody := ""

			handler := func(c *echo.Context) error {
				// Simulate scopeMiddleware setting context values.
				if tt.subject != "" {
					c.Set(api.ContextKeySubject, tt.subject)
					c.Set(api.ContextKeyRoles, tt.roles)
					c.Set(api.ContextKeyTargets, tt.targets)
				}
				if tt.operationID != "" {
					c.Set(api.ContextKeyOperationID, tt.operationID)
				}

				if c.Request().Body != nil {
					// A row's body fails its read on purpose: the handler
					// sees what it read.
					read, _ := io.ReadAll(c.Request().Body)
					seenBody = string(read)
				}

				// Stand in for a handler dispatching a job, which is what the
				// job client does inside a real one.
				if tt.jobID != "" {
					audit.RecordJobID(c.Request().Context(), tt.jobID)
				}
				for hostname, steps := range tt.steps {
					audit.RecordSteps(c.Request().Context(), tt.jobID, hostname, steps)
				}

				if tt.respond != nil {
					return tt.respond(c)
				}

				return c.String(http.StatusOK, "ok")
			}

			route := tt.route
			if route == "" {
				route = tt.path
			}
			switch method {
			case http.MethodPost:
				e.POST(route, handler)
			default:
				e.GET(route, handler)
			}

			var reqBody io.Reader
			if tt.body != "" {
				reqBody = strings.NewReader(tt.body)
			}

			req := httptest.NewRequest(method, tt.path, reqBody)
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}

			if tt.setupReq != nil {
				req = tt.setupReq(req)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			wantCode := tt.wantCode
			if wantCode == 0 {
				wantCode = http.StatusOK
			}
			s.Equal(wantCode, rec.Code)
			if tt.validateResponse != nil {
				tt.validateResponse(rec.Body.String(), logs.String())
			}

			if tt.stored {
				select {
				case <-written:
				default:
					s.Fail("the answer came before the store took the entry")
				}
			}
			if tt.wantWrite {
				<-written

				if tt.validateFunc != nil {
					tt.validateFunc(got)
				}
			}

			if tt.validateBody != nil {
				tt.validateBody(seenBody)
			}
			if tt.validateWriter != nil {
				// The drain ends the writes of the queue, so their metrics are in.
				w.Close(context.Background())
				tt.validateWriter(w, auditMetrics(s, reader))
			}
		})
	}
}

// failingMeter is a meter that does not make the instrument named fail.
type failingMeter struct {
	noop.Meter
	fail string
}

func (m failingMeter) Int64Counter(
	name string,
	opts ...metric.Int64CounterOption,
) (metric.Int64Counter, error) {
	if name == m.fail {
		return nil, errors.New("no counter")
	}

	return m.Meter.Int64Counter(name, opts...)
}

func (m failingMeter) Float64Histogram(
	name string,
	opts ...metric.Float64HistogramOption,
) (metric.Float64Histogram, error) {
	if name == m.fail {
		return nil, errors.New("no histogram")
	}

	return m.Meter.Float64Histogram(name, opts...)
}

func (m failingMeter) Int64ObservableGauge(
	name string,
	opts ...metric.Int64ObservableGaugeOption,
) (metric.Int64ObservableGauge, error) {
	if name == m.fail {
		return nil, errors.New("no gauge")
	}

	return m.Meter.Int64ObservableGauge(name, opts...)
}

func (s *AuditMiddlewarePublicTestSuite) TestNewAuditWriter() {
	tests := []struct {
		name    string
		fail    string
		wantErr string
	}{
		{
			name: "when each instrument is made starts the writer",
		},
		{
			name:    "when a counter is not made returns the error",
			fail:    instruments.AuditRefused.Name,
			wantErr: "the instrument " + instruments.AuditRefused.Name + ": no counter",
		},
		{
			name:    "when the histogram is not made returns the error",
			fail:    instruments.AuditWrite.Name,
			wantErr: "the instrument " + instruments.AuditWrite.Name + ": no histogram",
		},
		{
			name:    "when the gauge is not made returns the error",
			fail:    instruments.AuditWaiting.Name,
			wantErr: "the instrument " + instruments.AuditWaiting.Name + ": no gauge",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			store := mocks.NewMockStore(gomock.NewController(s.T()))
			w, err := api.ExportNewAuditWriter(
				context.Background(),
				store, slog.Default(), time.Second, failingMeter{fail: tt.fail})

			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)
				s.Nil(w)

				return
			}
			s.Require().NoError(err)
			w.Close(context.Background())
		})
	}
}

func (s *AuditMiddlewarePublicTestSuite) TestAuditWriterEnqueue() {
	tests := []struct {
		name string
		// entries is how many to enqueue.
		entries int
		// held makes the store hold each write until the entries are in.
		held bool
		// closed drains the writer before the entries go in.
		closed       bool
		validateFunc func(written int, metrics map[string]float64)
	}{
		{
			name:    "an entry goes to the store through the queue",
			entries: 1,
			validateFunc: func(written int, metrics map[string]float64) {
				s.Equal(1, written)
				s.Equal(1.0, metrics["audit_writes_total/stored"])
			},
		},
		{
			name:    "after a drain, a request writes its entry before enqueue returns",
			entries: 1,
			closed:  true,
			validateFunc: func(written int, _ map[string]float64) {
				s.Equal(1, written)
			},
		},
		{
			// One entry is in the store's held write, the queue holds the
			// rest, and the last one finds no room.
			name:    "a full queue drops the entry after a wait, and the API goes on",
			entries: api.ExportAuditQueueSize + 2,
			held:    true,
			validateFunc: func(written int, metrics map[string]float64) {
				s.Equal(api.ExportAuditQueueSize+1, written)
				s.Equal(1.0, metrics["audit_dropped_total"])
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			store := mocks.NewMockStore(ctrl)

			release := make(chan struct{})
			if !tt.held {
				close(release)
			}
			var mu sync.Mutex
			written := 0
			store.EXPECT().
				Write(gomock.Any(), gomock.Any()).
				DoAndReturn(func(context.Context, audit.Entry) error {
					<-release
					mu.Lock()
					written++
					mu.Unlock()

					return nil
				}).
				AnyTimes()

			reader := sdkmetric.NewManualReader()
			meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("osapi")
			w, err := api.ExportNewAuditWriter(
				context.Background(),
				store,
				slog.Default(),
				time.Second,
				meter,
			)
			s.Require().NoError(err)
			if tt.closed {
				w.Close(context.Background())
			}
			for i := range tt.entries {
				w.Enqueue(audit.Entry{ID: fmt.Sprintf("e%d", i)})
			}
			if tt.held {
				close(release)
			}
			w.Close(context.Background())

			mu.Lock()
			defer mu.Unlock()
			tt.validateFunc(written, auditMetrics(s, reader))
		})
	}
}

func (s *AuditMiddlewarePublicTestSuite) TestAuditWriterSave() {
	down := errors.New("the store is down")
	tests := []struct {
		name string
		// write is the answer of the store to each write, by its count from 1.
		write func(ctx context.Context, n int) error
		// closed drains the writer before the save.
		closed bool
		// saves is how many writes save an entry, one after the other; 0
		// is one.
		saves        int
		validateFunc func(w *api.AuditWriter, log string)
	}{
		{
			name:  "an entry that the store takes keeps nothing, and the condition is false",
			write: func(context.Context, int) error { return nil },
			validateFunc: func(w *api.AuditWriter, _ string) {
				s.True(w.Available())
				got := w.Conditions(context.Background())
				s.Require().Len(got, 1)
				s.Equal(types.ConditionAuditBehind, got[0].Type)
				s.False(got[0].Status)
			},
		},
		{
			name:  "an entry that the store refuses waits, and sets the condition",
			write: func(context.Context, int) error { return down },
			validateFunc: func(w *api.AuditWriter, _ string) {
				s.False(w.Available())
				got := w.Conditions(context.Background())
				s.Require().Len(got, 1)
				s.True(got[0].Status)
				s.Contains(got[0].Reason, "entries of writes that wait for the audit log: 1")
				s.Contains(got[0].Reason, "the store is down")
			},
		},
		{
			name: "a slow store past the timeout keeps the entry",
			write: func(ctx context.Context, _ int) error {
				<-ctx.Done()

				return ctx.Err()
			},
			validateFunc: func(w *api.AuditWriter, _ string) {
				s.False(w.Available())
			},
		},
		{
			name: "a kept entry is written when the store takes it, and the condition ends",
			write: func(_ context.Context, n int) error {
				if n == 1 {
					return down
				}

				return nil
			},
			validateFunc: func(w *api.AuditWriter, _ string) {
				s.Eventually(w.Available, 2*time.Second, 10*time.Millisecond)
				got := w.Conditions(context.Background())
				s.Require().Len(got, 1)
				s.False(got[0].Status)
			},
		},
		{
			name: "a kept entry that the store refuses again is tried after the timeout",
			write: func(_ context.Context, n int) error {
				if n <= 2 {
					return down
				}

				return nil
			},
			validateFunc: func(w *api.AuditWriter, _ string) {
				s.Eventually(w.Available, 2*time.Second, 10*time.Millisecond)
			},
		},
		{
			name:  "the entries of three writes while the store is down all wait",
			write: func(context.Context, int) error { return down },
			saves: 3,
			validateFunc: func(w *api.AuditWriter, _ string) {
				s.False(w.Available())
				got := w.Conditions(context.Background())
				s.Require().Len(got, 1)
				s.Contains(got[0].Reason, "entries of writes that wait for the audit log: 3")
			},
		},
		{
			name: "an entry that the store refuses for good is logged, and no write waits",
			write: func(context.Context, int) error {
				return fmt.Errorf("publish audit entry: %w", audit.ErrPermanent)
			},
			validateFunc: func(w *api.AuditWriter, log string) {
				s.True(w.Available())
				s.Contains(log, "audit entry of a write not stored")
				got := w.Conditions(context.Background())
				s.Require().Len(got, 1)
				s.True(got[0].Status)
				s.Contains(got[0].Reason, "refuses the entry for good")
				s.NotContains(got[0].Reason, "wait")
			},
		},
		{
			name: "a kept entry that the store then refuses for good is dropped",
			write: func(_ context.Context, n int) error {
				if n == 1 {
					return down
				}

				return audit.ErrPermanent
			},
			validateFunc: func(w *api.AuditWriter, _ string) {
				s.Eventually(w.Available, 2*time.Second, 10*time.Millisecond)
			},
		},
		{
			name:   "after a drain, an entry that the store refuses is logged",
			write:  func(context.Context, int) error { return down },
			closed: true,
			validateFunc: func(w *api.AuditWriter, log string) {
				s.True(w.Available())
				s.Contains(log, "audit entry of a write not stored")
				s.Contains(log, "entry_id=e1")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			store := mocks.NewMockStore(ctrl)
			var mu sync.Mutex
			n := 0
			store.EXPECT().
				Write(gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, _ audit.Entry) error {
					mu.Lock()
					n++
					count := n
					mu.Unlock()

					return tt.write(ctx, count)
				}).
				MinTimes(1)

			logs := &lockedBuffer{}
			logger := slog.New(slog.NewTextHandler(logs, nil))
			w, err := api.ExportNewAuditWriter(
				context.Background(),
				store,
				logger,
				20*time.Millisecond,
				nil,
			)
			s.Require().NoError(err)
			defer w.Close(context.Background())
			if tt.closed {
				w.Close(context.Background())
			}
			for i := range max(tt.saves, 1) {
				w.Save(audit.Entry{
					ID: fmt.Sprintf("e%d", i+1), User: "user@example.com", Method: http.MethodPost,
				})
			}

			tt.validateFunc(w, logs.String())
		})
	}
}

// TestAuditWriterContext: the writer keeps the values of the ctx of the
// server and outlives its end, so an entry that the queue has when the
// server stops is still written.
func (s *AuditMiddlewarePublicTestSuite) TestAuditWriterContext() {
	type key struct{}
	tests := []struct {
		name         string
		validateFunc func(err error, value any)
	}{
		{
			name: "when the ctx of the server ends, the write still runs with its values",
			validateFunc: func(err error, value any) {
				s.NoError(err)
				s.Equal("the server", value)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			store := mocks.NewMockStore(ctrl)
			var writeErr error
			var value any
			wrote := make(chan struct{})
			store.EXPECT().
				Write(gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, _ audit.Entry) error {
					writeErr, value = ctx.Err(), ctx.Value(key{})
					close(wrote)

					return nil
				})

			ctx, cancel := context.WithCancel(
				context.WithValue(context.Background(), key{}, "the server"),
			)
			w, err := api.ExportNewAuditWriter(ctx, store, slog.Default(), time.Second, nil)
			s.Require().NoError(err)
			cancel()
			w.Enqueue(audit.Entry{ID: "after the end"})
			w.Close(context.Background())
			<-wrote

			tt.validateFunc(writeErr, value)
		})
	}
}

func (s *AuditMiddlewarePublicTestSuite) TestAuditWriterClose() {
	tests := []struct {
		name string
		// entries is how many are queued, behind a held write, when the
		// drain starts.
		entries int
		// deadline ends the drain's context; 0 is no deadline.
		deadline time.Duration
		// kept is an entry of a write that waits when the drain starts,
		// which the store refuses.
		kept         bool
		validateFunc func(written int, took time.Duration, log string)
	}{
		{
			name:    "a drain writes each queued entry before it returns",
			entries: 50,
			validateFunc: func(written int, _ time.Duration, _ string) {
				s.Equal(50, written)
			},
		},
		{
			name:    "a drain tries each kept entry, and logs one that the store refuses",
			entries: 1,
			kept:    true,
			validateFunc: func(written int, _ time.Duration, log string) {
				s.Equal(1, written)
				s.Contains(log, "audit entry of a write not stored")
				s.Contains(log, "entry_id=kept")
			},
		},
		{
			name:     "a drain gives up when its context ends, before the held write finishes",
			entries:  2,
			deadline: 20 * time.Millisecond,
			validateFunc: func(written int, took time.Duration, _ string) {
				s.Less(took, 2*time.Second)
				s.Less(written, 2)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			store := mocks.NewMockStore(ctrl)

			release := make(chan struct{})
			var mu sync.Mutex
			written := 0
			store.EXPECT().
				Write(gomock.Any(), gomock.Cond(func(e audit.Entry) bool { return e.ID == "kept" })).
				Return(errors.New("the store is down")).
				AnyTimes()
			store.EXPECT().
				Write(gomock.Any(), gomock.Any()).
				DoAndReturn(func(context.Context, audit.Entry) error {
					<-release
					mu.Lock()
					written++
					mu.Unlock()

					return nil
				}).
				AnyTimes()

			logs := &lockedBuffer{}
			logger := slog.New(slog.NewTextHandler(logs, nil))
			w, err := api.ExportNewAuditWriter(
				context.Background(),
				store,
				logger,
				time.Second,
				nil,
			)
			s.Require().NoError(err)
			if tt.kept {
				w.Save(audit.Entry{ID: "kept"})
			}
			for i := range tt.entries {
				w.Enqueue(audit.Entry{ID: fmt.Sprintf("e%d", i)})
			}

			ctx := context.Background()
			if tt.deadline > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tt.deadline)
				defer cancel()
			} else {
				go func() { close(release) }()
			}
			start := time.Now()
			w.Close(ctx)
			took := time.Since(start)

			mu.Lock()
			got := written
			mu.Unlock()
			tt.validateFunc(got, took, logs.String())

			// A second drain does nothing.
			w.Close(context.Background())
			if tt.deadline > 0 {
				close(release)
			}
		})
	}
}

// auditMetrics are the values of the metrics that reader collects, by name,
// and by name and result for audit_writes_total. A histogram is its count.
func auditMetrics(
	s *AuditMiddlewarePublicTestSuite,
	reader *sdkmetric.ManualReader,
) map[string]float64 {
	var rm metricdata.ResourceMetrics
	s.Require().NoError(reader.Collect(context.Background(), &rm))
	out := map[string]float64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, dp := range d.DataPoints {
					name := m.Name
					if v, ok := dp.Attributes.Value("osapi_audit_result"); ok {
						name += "/" + v.AsString()
					}
					out[name] += float64(dp.Value)
				}
			case metricdata.Gauge[int64]:
				for _, dp := range d.DataPoints {
					out[m.Name] += float64(dp.Value)
				}
			case metricdata.Histogram[float64]:
				for _, dp := range d.DataPoints {
					out[m.Name] += float64(dp.Count)
				}
			}
		}
	}

	return out
}

func TestAuditMiddlewarePublicTestSuite(t *testing.T) {
	suite.Run(t, new(AuditMiddlewarePublicTestSuite))
}

// failingReader is a request body that cannot be read, which is what a client
// that disconnects mid-request leaves behind.
type failingReader struct{}

func (failingReader) Read(
	_ []byte,
) (int, error) {
	return 0, errors.New("connection reset")
}

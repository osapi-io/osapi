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
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/suite"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/controller/api/ui"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ServerPublicTestSuite struct {
	suite.Suite

	mockCtrl *gomock.Controller
}

func (s *ServerPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
}

func (s *ServerPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *ServerPublicTestSuite) TearDownSubTest() {
	api.ResetListenFn()
}

func (s *ServerPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		appConfig    config.Config
		opts         []api.Option
		validateFunc func(*api.Server)
	}{
		{
			name: "creates server with default config",
			appConfig: config.Config{
				Controller: config.Controller{
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: "test-key"}},
						},
					},
				},
			},
			validateFunc: func(server *api.Server) {
				s.NotNil(server)
				s.NotNil(server.Echo)
			},
		},
		{
			name: "creates server with custom roles",
			appConfig: config.Config{
				Controller: config.Controller{
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: "test-key"}},
							Roles: map[types.Role]config.CustomRole{
								"ops": {
									Permissions: []types.Permission{"status:read", "health:read"},
								},
							},
						},
					},
				},
			},
			validateFunc: func(server *api.Server) {
				s.NotNil(server)
				s.NotNil(server.Echo)
			},
		},
		{
			name: "creates server with audit store option",
			appConfig: config.Config{
				Controller: config.Controller{
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: "test-key"}},
						},
					},
					Audit: config.ControllerAudit{StoreTimeout: "5s"},
				},
			},
			opts: []api.Option{
				api.WithAuditStore(auditmocks.NewMockStore(s.mockCtrl)),
			},
			validateFunc: func(server *api.Server) {
				s.NotNil(server)
				s.NotNil(server.Echo)
				// The writer of the audit log gives AuditBehind, false.
				got := server.AuditConditions(context.Background())
				s.Require().Len(got, 1)
				s.Equal(types.ConditionAuditBehind, got[0].Type)
				s.False(got[0].Status)
			},
		},
		{
			name: "creates server with audit store and meter provider options",
			appConfig: config.Config{
				Controller: config.Controller{
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: "test-key"}},
						},
					},
					Audit: config.ControllerAudit{StoreTimeout: "5s"},
				},
			},
			opts: []api.Option{
				api.WithMeterProvider(sdkmetric.NewMeterProvider()),
				api.WithAuditStore(auditmocks.NewMockStore(s.mockCtrl)),
			},
			validateFunc: func(server *api.Server) {
				s.NotNil(server)
				s.Len(server.AuditConditions(context.Background()), 1)
			},
		},
		{
			name: "creates server with meter provider option",
			appConfig: config.Config{
				Controller: config.Controller{
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: "test-key"}},
						},
					},
				},
			},
			opts: []api.Option{
				api.WithMeterProvider(sdkmetric.NewMeterProvider()),
			},
			validateFunc: func(server *api.Server) {
				s.NotNil(server)
				s.NotNil(server.Echo)
				// A server with no audit store has no condition of it.
				s.Empty(server.AuditConditions(context.Background()))
			},
		},
		{
			name: "creates server with CORS origins",
			appConfig: config.Config{
				Controller: config.Controller{
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: "test-key"}},
							CORS: config.CORS{
								AllowOrigins: []string{
									"http://localhost:3000",
									"https://example.com",
								},
							},
						},
					},
				},
			},
			validateFunc: func(server *api.Server) {
				s.NotNil(server)
				s.Equal(
					"http://localhost:3000",
					s.corsHeaderFor(server),
					"a configured origin is answered",
				)
			},
		},
		{
			// The v4 default was "*", which this package no longer inherits:
			// v5 panics on an empty AllowOrigins and nothing here panics, so
			// the middleware is left off and the browser applies same-origin
			// policy. Statement coverage cannot see this, because the branch
			// that is skipped has no statements.
			name: "sends no CORS header when no origins are configured",
			appConfig: config.Config{
				Controller: config.Controller{
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: "test-key"}},
						},
					},
				},
			},
			validateFunc: func(server *api.Server) {
				s.NotNil(server)
				s.Empty(
					s.corsHeaderFor(server),
					"an unconfigured server allows no origin",
				)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(api.New(context.Background(), tt.appConfig, slog.Default(), tt.opts...))
		})
	}
}

// corsHeaderFor issues a cross-origin GET through the server and returns the
// Access-Control-Allow-Origin header it answered with, empty when absent.
func (s *ServerPublicTestSuite) corsHeaderFor(
	server *api.Server,
) string {
	s.T().Helper()

	server.Echo.GET("/cors-probe", func(c *echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/cors-probe", nil)
	req.Header.Set("Origin", "http://localhost:3000")

	rec := httptest.NewRecorder()
	server.Echo.ServeHTTP(rec, req)

	return rec.Header().Get("Access-Control-Allow-Origin")
}

func (s *ServerPublicTestSuite) TestStart() {
	// ln is the listener of the row's server, when the row listens
	// through listen.
	var ln net.Listener
	// listen makes the server listen on a free port of the loopback, and
	// keeps the listener in ln.
	listen := func() {
		api.SetListenFn(func(ctx context.Context, network, _ string) (net.Listener, error) {
			l, err := (&net.ListenConfig{}).Listen(ctx, network, "127.0.0.1:0")
			ln = l

			return l, err
		})
	}
	// logged waits for each of want in the log.
	logged := func(buf *lockedBuffer, want ...string) {
		for _, w := range want {
			s.Eventually(func() bool {
				return strings.Contains(buf.String(), w)
			}, 2*time.Second, 10*time.Millisecond)
		}
	}

	tests := []struct {
		name string
		// setup changes the config of the server, and returns its
		// options.
		setup        func(cfg *config.APIServer) []api.Option
		validateFunc func(err error, buf *lockedBuffer)
	}{
		{
			name: "when the audit store timeout does not parse returns the error of New",
			setup: func(*config.APIServer) []api.Option {
				return []api.Option{api.WithAuditStore(auditmocks.NewMockStore(s.mockCtrl))}
			},
			validateFunc: func(err error, _ *lockedBuffer) {
				s.EqualError(err, `the audit writer: time: invalid duration ""`)
			},
		},
		{
			name: "when the port is in use it is the error",
			setup: func(cfg *config.APIServer) []api.Option {
				l, err := net.Listen("tcp", ":0")
				s.Require().NoError(err)
				s.T().Cleanup(func() { _ = l.Close() })
				cfg.Port = l.Addr().(*net.TCPAddr).Port

				return nil
			},
			validateFunc: func(err error, _ *lockedBuffer) {
				s.ErrorContains(err, "listen on ")
			},
		},
		{
			name: "when it starts it logs through the logger of the server",
			setup: func(cfg *config.APIServer) []api.Option {
				cfg.Host = "127.0.0.1"

				return nil
			},
			validateFunc: func(err error, buf *lockedBuffer) {
				s.Require().NoError(err)
				logged(buf, "msg=\"http(s) server started\"", "subsystem=controller.api")
			},
		},
		{
			name: "when it has TLS it serves through a TLS listener",
			setup: func(*config.APIServer) []api.Option {
				listen()

				return []api.Option{api.WithTLS(&tls.Config{MinVersion: tls.VersionTLS12})}
			},
			validateFunc: func(err error, buf *lockedBuffer) {
				s.Require().NoError(err)
				logged(buf, "starting server")
			},
		},
		{
			name: "when the listener fails while it serves it is logged",
			setup: func(*config.APIServer) []api.Option {
				listen()

				return nil
			},
			validateFunc: func(err error, buf *lockedBuffer) {
				s.Require().NoError(err)
				_ = ln.Close()
				logged(buf, "starting server", "server stopped with an error")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			cfg := config.APIServer{
				Security: config.ServerSecurity{
					SigningKeys: []config.SigningKey{{ID: "test", Key: "test-key"}},
				},
			}
			opts := tt.setup(&cfg)
			buf := &lockedBuffer{}
			server := api.New(
				context.Background(),
				config.Config{Controller: config.Controller{API: cfg}},
				slog.New(slog.NewTextHandler(buf, nil)),
				opts...,
			)

			err := server.Start()
			s.T().Cleanup(func() { server.Stop(context.Background()) })

			tt.validateFunc(err, buf)
		})
	}
}

func (s *ServerPublicTestSuite) TestStop() {
	tests := []struct {
		name  string
		start bool
		opts  func() []api.Option
		// setup prepares the started server before it stops.
		setup func(server *api.Server, port int)
		// ctx is the ctx of Stop.
		ctx          func() context.Context
		validateFunc func(server *api.Server, ctx context.Context, buf *lockedBuffer)
	}{
		{
			name:  "when it started it stops gracefully",
			start: true,
		},
		{
			// Stop is reachable without Start when startup fails earlier in
			// the boot sequence. v5 cancels a context to shut down, so there
			// is nothing to cancel here and Stop must not panic.
			name:  "when it did not start it stops",
			start: false,
		},
		{
			name:  "when it has an audit store it stops and drains its audit writer",
			start: true,
			opts: func() []api.Option {
				return []api.Option{api.WithAuditStore(auditmocks.NewMockStore(s.mockCtrl))}
			},
		},
		{
			name:  "when the ctx has expired with a request in flight it stops",
			start: true,
			setup: func(server *api.Server, port int) {
				server.Echo.GET("/slow", func(c *echo.Context) error {
					time.Sleep(10 * time.Second)

					return c.String(http.StatusOK, "done")
				})
				go func() {
					// The server stops with the request in flight: its
					// answer does not matter.
					if resp, err := http.Get(
						fmt.Sprintf("http://localhost:%d/slow", port),
					); err == nil {
						_ = resp.Body.Close()
					}
				}()
				time.Sleep(50 * time.Millisecond)
			},
			ctx: func() context.Context {
				ctx, cancel := context.WithDeadline(
					context.Background(),
					time.Now().Add(-time.Second),
				)
				s.T().Cleanup(cancel)

				return ctx
			},
			validateFunc: func(_ *api.Server, _ context.Context, buf *lockedBuffer) {
				s.Contains(buf.String(), "stopping server")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			l, err := net.Listen("tcp", ":0")
			s.Require().NoError(err)
			port := l.Addr().(*net.TCPAddr).Port
			_ = l.Close()
			appConfig := config.Config{
				Controller: config.Controller{
					API: config.APIServer{
						Port: port,
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: "test-key"}},
						},
					},
					Audit: config.ControllerAudit{StoreTimeout: "5s"},
				},
			}
			var opts []api.Option
			if tt.opts != nil {
				opts = tt.opts()
			}
			buf := &lockedBuffer{}
			server := api.New(
				context.Background(),
				appConfig,
				slog.New(slog.NewTextHandler(buf, nil)),
				opts...)
			if tt.start {
				s.Require().NoError(server.Start())
				time.Sleep(50 * time.Millisecond)
			}
			if tt.setup != nil {
				tt.setup(server, port)
			}
			ctx := context.Background()
			if tt.ctx != nil {
				ctx = tt.ctx()
			}

			s.NotPanics(func() { server.Stop(ctx) })

			if tt.validateFunc != nil {
				tt.validateFunc(server, ctx, buf)
				return
			}
			// Stopping twice is idempotent: the second call takes the
			// nil-stop path the first one left behind.
			s.NotPanics(func() { server.Stop(ctx) })
		})
	}
}

func (s *ServerPublicTestSuite) TestUntraced() {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "when a job request is traced", path: "/api/node/web-01/package", want: false},
		{name: "when the agent list is traced", path: "/api/agent", want: false},
		{name: "when the health status poll is skipped", path: "/api/health/status", want: true},
		{name: "when the liveness probe is skipped", path: "/api/health", want: true},
		{name: "when the readiness probe is skipped", path: "/api/health/ready", want: true},
		{name: "when the health timeline is traced", path: "/api/health/timeline", want: false},
		{name: "when a file of the UI is skipped", path: "/assets/index.js", want: true},
		{name: "when a call of a tool on /mcp is traced", path: "/mcp", want: false},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)

			s.Equal(tc.want, api.ExportUntraced(e.NewContext(req, httptest.NewRecorder())))
		})
	}
}

func (s *ServerPublicTestSuite) TestTraceResponse() {
	traced := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(
		trace.SpanContextConfig{
			TraceID: trace.TraceID{
				0x26,
				0xe4,
				0x48,
				0xc9,
				1,
				2,
				3,
				4,
				5,
				6,
				7,
				8,
				9,
				10,
				11,
				12,
			},
			SpanID:     trace.SpanID{0x1a, 0x2b, 3, 4, 5, 6, 7, 8},
			TraceFlags: trace.FlagsSampled,
		},
	))
	tests := []struct {
		name string
		ctx  context.Context
		want string
	}{
		{
			name: "when the request has a span returns its trace",
			ctx:  traced,
			want: "00-26e448c90102030405060708090a0b0c-1a2b030405060708-01",
		},
		{
			name: "when the request has no span returns no header",
			ctx:  context.Background(),
			want: "",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/api/node/web-01", nil).WithContext(tc.ctx)
			rec := httptest.NewRecorder()
			called := false

			err := api.ExportTraceResponse(func(_ *echo.Context) error {
				called = true

				return nil
			})(e.NewContext(req, rec))

			s.Require().NoError(err)
			s.True(called)
			s.Equal(tc.want, rec.Header().Get("traceresponse"))
		})
	}
}

// lockedBuffer is a bytes.Buffer that the goroutine of the server and the
// test can use at the same time.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(
	p []byte,
) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// TestErrorBody holds each error that a route returns to the body of each
// error of the API, {"error": "..."}.
func (s *ServerPublicTestSuite) TestErrorBody() {
	tests := []struct {
		name     string
		method   string
		route    echo.HandlerFunc
		wantCode int
		wantBody string
	}{
		{
			name:   "when a parameter does not bind, the 400 says why in error",
			method: http.MethodGet,
			route: func(_ *echo.Context) error {
				return echo.NewHTTPError(
					http.StatusBadRequest,
					"query parameter 'path' is required",
				)
			},
			wantCode: http.StatusBadRequest,
			wantBody: `{"error":"query parameter 'path' is required","reason":"invalid_request"}`,
		},
		{
			name:     "when the route is not there, the 404 is in error",
			method:   http.MethodGet,
			wantCode: http.StatusNotFound,
			wantBody: `{"error":"Not Found","reason":"not_found"}`,
		},
		{
			name:   "when a route fails with a plain error, it is a 500 that tells no detail",
			method: http.MethodGet,
			route: func(_ *echo.Context) error {
				return errors.New("dial tcp 192.0.2.9:4222: refused")
			},
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"Internal Server Error","reason":"server_error"}`,
		},
		{
			name:   "when a 500 has a message, it still tells only its status",
			method: http.MethodGet,
			route: func(_ *echo.Context) error {
				return echo.NewHTTPError(http.StatusInternalServerError, "nats: timeout")
			},
			wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"Internal Server Error","reason":"server_error"}`,
		},
		{
			name:   "when the request is a HEAD, the error has no body",
			method: http.MethodHead,
			route: func(_ *echo.Context) error {
				return echo.NewHTTPError(http.StatusBadRequest, "bad")
			},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when the route already answered, the error changes nothing",
			method: http.MethodGet,
			route: func(c *echo.Context) error {
				s.Require().NoError(c.NoContent(http.StatusAccepted))

				return errors.New("after the answer")
			},
			wantCode: http.StatusAccepted,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv := api.New(context.Background(), config.Config{}, slog.Default())
			if tc.route != nil {
				srv.Echo.Add(tc.method, "/api/thing", tc.route)
			}
			path := "/api/thing"
			if tc.route == nil {
				path = "/api/nothing-here"
			}
			rec := httptest.NewRecorder()
			srv.Echo.ServeHTTP(rec, httptest.NewRequest(tc.method, path, nil))

			s.Equal(tc.wantCode, rec.Code)
			if tc.wantBody == "" {
				s.Empty(rec.Body.String())

				return
			}
			s.JSONEq(tc.wantBody, rec.Body.String())
		})
	}
}

// TestSecureHeaders holds each answer of the controller, of the UI and of
// the API, to its Content-Security-Policy and nosniff.
func (s *ServerPublicTestSuite) TestSecureHeaders() {
	dist := fstest.MapFS{
		"index.html":      {Data: []byte("<html>app</html>")},
		"assets/index.js": {Data: []byte("console.log('app')")},
	}
	tests := []struct {
		name     string
		distFS   fs.FS
		path     string
		wantCode int
	}{
		{
			name:     "when the UI serves an asset",
			distFS:   dist,
			path:     "/assets/index.js",
			wantCode: http.StatusOK,
		},
		{
			name:     "when the UI serves its index",
			distFS:   dist,
			path:     "/",
			wantCode: http.StatusOK,
		},
		{
			name:     "when the UI serves a client route",
			distFS:   dist,
			path:     "/plans/new",
			wantCode: http.StatusOK,
		},
		{
			name:     "when the build has no UI",
			distFS:   fstest.MapFS{},
			path:     "/",
			wantCode: http.StatusNotFound,
		},
		{
			name:     "when the API answers",
			distFS:   dist,
			path:     "/api/thing",
			wantCode: http.StatusOK,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			srv := api.New(context.Background(), config.Config{}, slog.Default())
			srv.Echo.GET("/api/thing", func(c *echo.Context) error {
				return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
			})
			ui.Register(srv.Echo, tc.distFS)
			rec := httptest.NewRecorder()
			srv.Echo.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))

			s.Equal(tc.wantCode, rec.Code)
			s.locked(rec)
		})
	}
}

// locked checks that an answer loads scripts and styles only from the
// controller, cannot be in a frame of another origin, and keeps its content
// type.
func (s *ServerPublicTestSuite) locked(
	rec *httptest.ResponseRecorder,
) {
	s.Equal("default-src 'self'; frame-ancestors 'none'",
		rec.Header().Get("Content-Security-Policy"))
	s.Equal("nosniff", rec.Header().Get("X-Content-Type-Options"))
}

func TestServerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ServerPublicTestSuite))
}

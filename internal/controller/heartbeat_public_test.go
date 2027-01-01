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

package controller_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
)

type HeartbeatPublicTestSuite struct {
	suite.Suite
}

// lockedLog is a log that the goroutines of a controller write. It is a
// double of io.Writer, the first exception of CONTRIBUTING's Test doubles.
type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(
	p []byte,
) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.buf.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.buf.String()
}

func TestHeartbeatPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HeartbeatPublicTestSuite))
}

func (s *HeartbeatPublicTestSuite) TearDownSubTest() {
	controller.ResetHostnameFn()
	controller.ResetExecutableFn()
	controller.ResetIdentityFn()
	controller.ResetReconcilerFns()
}

// TestNewHeartbeat runs a controller, whose controller-heartbeat reconciler
// writes the registration.
func (s *HeartbeatPublicTestSuite) TestNewHeartbeat() {
	tests := []struct {
		name        string
		hostname    func() (string, error)
		identityErr error
		wantKey     string
		wantMachine string
	}{
		{
			name:        "when the host has a name, the controller registers under it",
			hostname:    func() (string, error) { return "hub-01", nil },
			wantKey:     "controller.hub_01",
			wantMachine: "d530664edc1c431eb5ef1e9dfd6617a5",
		},
		{
			name:        "when the hostname fails, the controller registers as unknown",
			hostname:    func() (string, error) { return "", errors.New("no hostname") },
			wantKey:     "controller.unknown",
			wantMachine: "d530664edc1c431eb5ef1e9dfd6617a5",
		},
		{
			name:        "when the machine ID does not read, the controller registers with none",
			hostname:    func() (string, error) { return "hub-01", nil },
			identityErr: errors.New("no machine ID"),
			wantKey:     "controller.hub_01",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			controller.SetHostnameFn(tc.hostname)
			controller.SetIdentityFn(func(avfs.VFS, string) (*identity.Identity, error) {
				if tc.identityErr != nil {
					return nil, tc.identityErr
				}

				return &identity.Identity{MachineID: "d530664edc1c431eb5ef1e9dfd6617a5"}, nil
			})
			cfg := startServer(s.T())
			cfg.Controller.Reconcilers = config.Reconcilers{Resync: "7m", Workers: 3}
			nc, err := bus.Dial(context.Background(), slog.Default(), natsOptions(cfg))
			s.Require().NoError(err)
			defer nc.Close()
			bucket := job.ApplyNamespaceToInfraName("test", cfg.NATS.Registry.Bucket)
			// held is a loop that runs until the stop ends its ctx, and then
			// tells whether the registration is still there.
			running := make(chan struct{})
			var stillRegistered atomic.Bool
			held := reconciler.Define(
				"held",
				"Runs until the stop.",
				func(ctx context.Context, _ struct{}, _ reconciler.Request) (reconciler.Result, error) {
					close(running)
					<-ctx.Done()
					_, err := nc.KVGet(context.WithoutCancel(ctx), bucket, tc.wantKey)
					stillRegistered.Store(err == nil)

					return reconciler.Result{}, nil
				},
				reconciler.Each(),
				reconciler.Every(time.Hour),
			)
			var made reconciler.Config
			controller.SetNewManagerFn(func(c reconciler.Config) (*reconciler.Manager, error) {
				c.Definitions = append(c.Definitions, held)
				made = c

				return reconciler.New(c)
			})
			var log lockedLog
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c, err := controller.New(ctx, slog.New(slog.NewTextHandler(&log, nil)), cfg,
				controller.WithVersion("v1.2.3-test"))
			s.Require().NoError(err)
			s.Require().NoError(c.Start())

			var reg job.ComponentRegistration
			s.Require().Eventually(func() bool {
				entry, err := nc.KVGet(context.Background(), bucket, tc.wantKey)

				return err == nil && json.Unmarshal(entry.Value(), &reg) == nil
			}, 5*time.Second, 20*time.Millisecond)
			// The registration has the build version that WithVersion gave, the
			// crypto of the process and the state of the loops.
			s.Equal("v1.2.3-test", reg.Version)
			s.Equal(tc.wantMachine, reg.MachineID)
			s.Require().NotNil(reg.Crypto)
			s.NotEmpty(reg.Crypto.Go)
			s.Equal("API tokens", reg.Crypto.Algorithms[0].Name)
			s.Equal("ok", reg.SubComponents["controller.pki"].Status)
			s.Equal("ok", reg.SubComponents["controller.heartbeat"].Status)
			// The first read of the metrics can run before the heartbeat
			// writes, and leave out the key of the controller: only that key.
			for _, line := range strings.Split(log.String(), "\n") {
				if strings.Contains(line, "left a registry entry out of status") {
					s.Contains(line, "key="+tc.wantKey)
				}
			}

			<-running
			// The keys of the controller give each reconciler with no value
			// of its own its resync and its workers.
			s.Equal(7*time.Minute, made.Resync)
			s.Equal(3, made.Workers)

			c.Stop(context.Background())

			// The loops stop before the registration goes.
			s.True(stillRegistered.Load())
			// No late heartbeat writes the registration again.
			_, err = nc.KVGet(context.Background(), bucket, tc.wantKey)
			s.ErrorIs(err, jetstream.ErrKeyNotFound)
		})
	}
}

// TestBinarySHA256: the registration of the controller has the SHA-256 of
// its binary, which the API looks up in the signatures of the fleet.
func (s *HeartbeatPublicTestSuite) TestBinarySHA256() {
	tests := []struct {
		name         string
		executable   func() (string, error)
		validateFunc func(got string)
	}{
		{
			name:       "when the binary reads, it is the SHA-256 of the binary in hex",
			executable: os.Executable,
			validateFunc: func(got string) {
				s.Regexp("^[0-9a-f]{64}$", got)
			},
		},
		{
			name:       "when the path is not known, it is empty",
			executable: func() (string, error) { return "", errors.New("no path") },
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
		{
			name:       "when the binary does not read, it is empty",
			executable: func() (string, error) { return "/nonexistent/osapi", nil },
			validateFunc: func(got string) {
				s.Empty(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			controller.SetExecutableFn(tc.executable)

			tc.validateFunc(controller.ExportBinarySHA256())
		})
	}
}

func (s *HeartbeatPublicTestSuite) TestSubComponents() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when each part is on reports each one as ok",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.API.Port = 8080
				cfg.Controller.Metrics = config.MetricsServer{
					Enabled: true,
					Host:    "127.0.0.1",
					Port:    9090,
				}
				cfg.Controller.UI.Enabled = true
				cfg.Controller.Notifications.Enabled = true
				cfg.Telemetry.Tracing.Enabled = true

				got := controller.ExportSubComponents(cfg)

				s.Equal("http://0.0.0.0:8080", got["controller.api"].Address)
				s.Equal("http://127.0.0.1:9090", got["controller.metrics"].Address)
				for _, name := range []string{"controller.metrics", "controller.pki", "controller.notifier", "controller.tracing", "controller.ui"} {
					s.Equal("ok", got[name].Status, name)
				}
			},
		},
		{
			name: "when the API serves HTTPS reports an https address",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.API.Port = 8443
				cfg.Controller.API.TLS.Enabled = true

				s.Equal(
					"https://0.0.0.0:8443",
					controller.ExportSubComponents(cfg)["controller.api"].Address,
				)
			},
		},
		{
			name: "when url keys and an api host are set reports them",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.API = config.APIServer{
					Host: "127.0.0.1",
					Port: 8080,
					URL:  "https://hub.example.ts.net/",
				}
				cfg.Controller.UI.URL = "https://hub.example.ts.net/ui"
				cfg.Controller.Metrics = config.MetricsServer{
					Enabled: true,
					Host:    "127.0.0.1",
					Port:    9090,
					URL:     "http://hub.example.ts.net:9090/metrics",
				}
				cfg.Telemetry.Tracing = config.TracingConfig{
					Enabled: true,
					URL:     "http://hub.example.ts.net:16686/",
				}

				got := controller.ExportSubComponents(cfg)

				s.Equal("http://127.0.0.1:8080", got["controller.api"].Address)
				s.Equal("http://127.0.0.1:8080", got["controller.ui"].Address)
				s.Equal("https://hub.example.ts.net/", got["controller.api"].URL)
				s.Equal("https://hub.example.ts.net/ui", got["controller.ui"].URL)
				s.Equal("http://hub.example.ts.net:9090/metrics", got["controller.metrics"].URL)
				s.Equal("http://hub.example.ts.net:16686/", got["controller.tracing"].URL)
				s.Empty(got["controller.tracing"].Address)
				s.Empty(got["controller.pki"].URL)
			},
		},
		{
			name: "when converted for the health handler keeps the url",
			validateFunc: func() {
				got := controller.ExportConvertSubComponents(map[string]job.SubComponentInfo{
					"agent.metrics": {
						Status:  "ok",
						Address: "http://0.0.0.0:9091",
						URL:     "http://vm.example:9091/metrics",
						Error:   "agent-heartbeat: no bucket",
					},
				})

				s.Equal("ok", got["agent.metrics"].Status)
				s.Equal("http://0.0.0.0:9091", got["agent.metrics"].Address)
				s.Equal("http://vm.example:9091/metrics", got["agent.metrics"].URL)
				s.Equal("agent-heartbeat: no bucket", got["agent.metrics"].Error)
				s.Nil(controller.ExportConvertSubComponents(nil))
			},
		},
		{
			name: "when tracing exports over otlp reports the endpoint as its address",
			validateFunc: func() {
				var cfg config.Config
				cfg.Telemetry.Tracing = config.TracingConfig{
					Enabled:      true,
					Exporter:     "otlp",
					OTLPEndpoint: "127.0.0.1:4317",
				}

				got := controller.ExportSubComponents(cfg)

				s.Equal("grpc://127.0.0.1:4317", got["controller.tracing"].Address)
			},
		},
		{
			name: "when tracing exports over otlp with TLS reports grpcs://",
			validateFunc: func() {
				var cfg config.Config
				cfg.Telemetry.Tracing = config.TracingConfig{
					Enabled:      true,
					Exporter:     "otlp",
					OTLPEndpoint: "127.0.0.1:4317",
					TLS:          config.ClientTLS{Enabled: true},
				}

				got := controller.ExportSubComponents(cfg)

				s.Equal("grpcs://127.0.0.1:4317", got["controller.tracing"].Address)
			},
		},
		{
			name: "when tracing exports to stdout or is off reports no address",
			validateFunc: func() {
				for _, tc := range []config.TracingConfig{
					{Enabled: true, Exporter: "stdout"},
					{Enabled: false, Exporter: "otlp", OTLPEndpoint: "127.0.0.1:4317"},
					{Enabled: true, Exporter: "otlp"},
				} {
					var cfg config.Config
					cfg.Telemetry.Tracing = tc

					s.Empty(controller.ExportSubComponents(cfg)["controller.tracing"].Address, tc)
				}
			},
		},
		{
			name: "when the api host is IPv6 brackets it in the address",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.API = config.APIServer{Host: "::1", Port: 8080}

				got := controller.ExportSubComponents(cfg)

				s.Equal("http://[::1]:8080", got["controller.api"].Address)
			},
		},
		{
			name: "when the parts are off reports them as disabled",
			validateFunc: func() {
				var cfg config.Config

				got := controller.ExportSubComponents(cfg)

				for _, name := range []string{"controller.metrics", "controller.notifier", "controller.tracing", "controller.ui"} {
					s.Equal("disabled", got[name].Status, name)
				}
				s.Equal("ok", got["controller.pki"].Status, "PKI is always on")
			},
		},
		{
			name: "when a loop of the PKI fails, controller.pki is error with its name, and the heartbeat is ok",
			validateFunc: func() {
				got := controller.ExportSubComponents(config.Config{},
					job.Loop{Name: "health-metrics", LastErr: "not of the PKI"},
					job.Loop{Name: "join-requests", LastErr: "the subscription stopped"},
					job.Loop{Name: "rotate-requests", LastErr: "a later one"})

				s.Equal(job.SubComponentInfo{
					Status: "error", Error: "join-requests: the subscription stopped",
				}, got["controller.pki"])
				s.Equal(job.SubComponentInfo{Status: "ok"}, got["controller.heartbeat"])
			},
		},
		{
			name: "when the heartbeat fails, controller.heartbeat is error",
			validateFunc: func() {
				got := controller.ExportSubComponents(config.Config{},
					job.Loop{Name: "controller-heartbeat", LastErr: "no bucket"})

				s.Equal(job.SubComponentInfo{
					Status: "error", Error: "controller-heartbeat: no bucket",
				}, got["controller.heartbeat"])
				s.Equal(job.SubComponentInfo{Status: "ok"}, got["controller.pki"])
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *HeartbeatPublicTestSuite) TestTLSOptions() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when TLS is off there is no option",
			validateFunc: func() {
				opts, err := controller.ExportTLSOptions(config.Config{})
				s.Require().NoError(err)
				s.Empty(opts)
			},
		},
		{
			name: "when TLS is on the API gets the self-signed certificate",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.API.TLS.Enabled = true
				cfg.Controller.PKI.KeyDir = s.T().TempDir()
				opts, err := controller.ExportTLSOptions(cfg)
				s.Require().NoError(err)
				s.Len(opts, 1)
			},
		},
		{
			name: "when the certificate does not load it is an error",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.API.TLS = config.ServerTLS{
					Enabled:  true,
					CertFile: "/none.crt",
					KeyFile:  "/none.key",
				}
				_, err := controller.ExportTLSOptions(cfg)
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

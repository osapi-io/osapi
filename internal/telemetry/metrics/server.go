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

// Package metrics provides a lightweight HTTP server for per-component
// Prometheus metrics with isolated registries.
package metrics

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/avfs/avfs"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/attribute"
	prometheusExporter "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/telemetry/httplog"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
)

// prometheusNewFn is injectable for testing the exporter creation error path.
var prometheusNewFn = prometheusExporter.New

// New creates a new metrics server on the given port with an isolated
// Prometheus registry and OTEL MeterProvider. An exporter or an instrument
// that cannot be made is the error.
func New(
	host string,
	port int,
	logger *slog.Logger,
) (*Server, error) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector())
	reg.MustRegister(collectors.NewProcessCollector(
		collectors.ProcessCollectorOpts{},
	))

	exporter, err := prometheusNewFn(
		prometheusExporter.WithRegisterer(reg),
		prometheusExporter.WithNamespace(instruments.Namespace),
	)
	if err != nil {
		return nil, fmt.Errorf("metrics server: create the prometheus exporter: %w", err)
	}

	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(exporter))

	srv := &Server{
		addr:          fmt.Sprintf("%s:%d", host, port),
		logger:        logger.With(slog.String("subsystem", "metrics")),
		registry:      reg,
		meterProvider: mp,
	}

	meter := mp.Meter("osapi")
	_, err = meter.Float64ObservableGauge(
		instruments.ComponentUp.Name,
		metric.WithDescription(instruments.ComponentUp.Doc),
		metric.WithFloat64Callback(func(ctx context.Context, o metric.Float64Observer) error {
			if srv.readinessFunc == nil {
				o.Observe(0)
				return nil
			}
			if srv.readinessFunc(ctx) != nil {
				o.Observe(0)
				return nil
			}
			o.Observe(1)
			return nil
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("metrics server: the instrument %s: %w",
			instruments.ComponentUp.Name, err)
	}

	e := echo.New()
	// Echo writes its start and shutdown lines, and the errors of the HTTP
	// server, through e.Logger. Its default is a JSON handler on stdout,
	// past the handler of the process.
	e.Logger = srv.logger
	e.Use(httplog.New(logger))
	e.Use(middleware.Recover())

	e.GET("/metrics", echo.WrapHandler(
		promhttp.HandlerFor(reg, promhttp.HandlerOpts{Registry: reg}),
	))
	e.GET("/health", srv.handleHealth)
	e.GET("/health/ready", srv.handleReady)

	srv.echo = e

	return srv, nil
}

// SetReadinessFunc sets a function called by /health/ready to determine
// whether this component is ready to serve traffic. If fn returns an error
// the endpoint responds 503; if nil it responds 200.
func (s *Server) SetReadinessFunc(
	fn func(context.Context) error,
) {
	s.readinessFunc = fn
}

// SubsystemStatus holds a subsystem name and a function that returns its
// current status string (e.g., "ok", "disabled", "error").
type SubsystemStatus struct {
	Name     string
	StatusFn func() string
}

// RegisterSubsystems registers an osapi_subsystem_up gauge that reports
// 1 when each subsystem status function returns "ok" and 0 otherwise.
// All subsystems are emitted in a single callback with a "subsystem" attribute.
func (s *Server) RegisterSubsystems(
	subsystems []SubsystemStatus,
) {
	meter := s.meterProvider.Meter("osapi")
	_, err := meter.Float64ObservableGauge(
		instruments.SubsystemUp.Name,
		metric.WithDescription(instruments.SubsystemUp.Doc),
		metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
			for _, sub := range subsystems {
				val := float64(0)
				if sub.StatusFn() == "ok" {
					val = 1
				}
				o.Observe(val, metric.WithAttributes(
					attribute.String("subsystem", sub.Name),
				))
			}
			return nil
		}),
	)
	s.errs = append(s.errs, err)
}

// RegisterHeartbeatAge registers an osapi_heartbeat_age_seconds gauge that
// reports the time since the last successful heartbeat write. The timeFn
// should return the timestamp of the last heartbeat, or zero time if none.
func (s *Server) RegisterHeartbeatAge(
	timeFn func() time.Time,
) {
	meter := s.meterProvider.Meter("osapi")
	_, err := meter.Float64ObservableGauge(
		instruments.HeartbeatAge.Name,
		metric.WithDescription(instruments.HeartbeatAge.Doc),
		metric.WithUnit(instruments.HeartbeatAge.Unit),
		metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
			t := timeFn()
			if t.IsZero() {
				o.Observe(0)
				return nil
			}
			o.Observe(time.Since(t).Seconds())
			return nil
		}),
	)
	s.errs = append(s.errs, err)
}

// RegisterLimits registers an osapi_resource_limit gauge: each resource
// limit of the units of the component, from the file path of vfs, as the
// install read it back. A limit whose value is not a number has no point. A
// file that does not read is the error of the collection, and has no point.
func (s *Server) RegisterLimits(
	vfs avfs.VFS,
	path string,
) {
	meter := s.meterProvider.Meter("osapi")
	_, err := meter.Float64ObservableGauge(
		instruments.ResourceLimit.Name,
		metric.WithDescription(instruments.ResourceLimit.Doc),
		metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
			read, err := limits.Read(vfs, path)
			if err != nil {
				return err
			}
			for _, l := range read {
				if v, ok := limits.Value(l); ok {
					o.Observe(v, metric.WithAttributes(
						attribute.String("unit", l.Unit),
						attribute.String("directive", l.Directive),
					))
				}
			}

			return nil
		}),
	)
	s.errs = append(s.errs, err)
}

// RegisterCgroup registers the gauges of the use of each systemd slice under
// the root of the cgroups and of the pressure of the host, from read, the
// cgroup facts of the last facts of the agent. A host with no cgroups, and a
// value that the host does not give, have no point.
func (s *Server) RegisterCgroup(
	read func() *job.Cgroup,
) {
	meter := s.meterProvider.Meter("osapi")
	gauge := func(in instruments.Instrument, observe func(*job.Cgroup, metric.Float64Observer)) {
		_, err := meter.Float64ObservableGauge(
			in.Name,
			metric.WithDescription(in.Doc),
			metric.WithUnit(in.Unit),
			metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
				if cg := read(); cg != nil {
					observe(cg, o)
				}

				return nil
			}),
		)
		s.errs = append(s.errs, err)
	}
	point := func(o metric.Float64Observer, v float64, kv ...string) {
		attrs := make([]attribute.KeyValue, 0, len(kv)/2)
		for i := 0; i < len(kv); i += 2 {
			attrs = append(attrs, attribute.String(kv[i], kv[i+1]))
		}
		o.Observe(v, metric.WithAttributes(attrs...))
	}
	gauge(instruments.SliceMemory, func(cg *job.Cgroup, o metric.Float64Observer) {
		for name, sl := range cg.Slices {
			if sl.MemoryCurrent != nil {
				point(o, float64(*sl.MemoryCurrent), "slice", name, "kind", "current")
			}
			if sl.MemoryPeak != nil {
				point(o, float64(*sl.MemoryPeak), "slice", name, "kind", "peak")
			}
		}
	})
	gauge(instruments.SliceTasks, func(cg *job.Cgroup, o metric.Float64Observer) {
		for name, sl := range cg.Slices {
			if sl.PidsCurrent != nil {
				point(o, float64(*sl.PidsCurrent), "slice", name)
			}
		}
	})
	gauge(instruments.SliceCPU, func(cg *job.Cgroup, o metric.Float64Observer) {
		for name, sl := range cg.Slices {
			if sl.CPUUsageUsec != nil {
				point(o, float64(*sl.CPUUsageUsec)/1e6, "slice", name)
			}
		}
	})
	gauge(instruments.SliceIO, func(cg *job.Cgroup, o metric.Float64Observer) {
		for name, sl := range cg.Slices {
			if sl.IO == nil {
				continue
			}
			var read, wrote uint64
			for _, io := range sl.IO {
				read, wrote = read+io.RBytes, wrote+io.WBytes
			}
			point(o, float64(read), "slice", name, "direction", "read")
			point(o, float64(wrote), "slice", name, "direction", "write")
		}
	})
	gauge(instruments.HostPressure, func(cg *job.Cgroup, o metric.Float64Observer) {
		if cg.Pressure == nil {
			return
		}
		for resource, r := range map[string]*cgroup.PressureResource{
			"cpu": cg.Pressure.CPU, "memory": cg.Pressure.Memory, "io": cg.Pressure.IO,
		} {
			if r == nil {
				continue
			}
			for kind, st := range map[string]*cgroup.Stall{"some": r.Some, "full": r.Full} {
				if st == nil {
					continue
				}
				// The kernel gives a percent, and a ratio is from 0 to 1.
				for window, v := range map[string]float64{
					"avg10": st.Avg10, "avg60": st.Avg60, "avg300": st.Avg300,
				} {
					point(o, v/100, "resource", resource, "kind", kind, "window", window)
				}
			}
		}
	})
}

// MeterProvider returns the isolated OTEL MeterProvider for this server.
// Components use this to create instruments that appear on this server's
// /metrics endpoint.
func (s *Server) MeterProvider() *sdkmetric.MeterProvider {
	if s == nil {
		return nil
	}

	return s.meterProvider
}

// shutdownGracePeriod bounds how long Stop waits for in-flight requests.
const shutdownGracePeriod = 10 * time.Second

// Start listens on the server's address, then serves the metrics without
// blocking. An instrument that a Register method did not make, and a listen
// that fails, such as on a port in use, is the error.
func (s *Server) Start() error {
	if err := errors.Join(s.errs...); err != nil {
		return fmt.Errorf("metrics server: the instruments: %w", err)
	}
	ln, err := listenFn(context.Background(), "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("metrics server: listen on %s: %w", s.addr, err)
	}
	if s.tls != nil {
		ln = tls.NewListener(ln, s.tls)
	}

	// v5 drives the listener from a context rather than a Shutdown method,
	// so Stop cancels this one.
	ctx, cancel := context.WithCancel(context.Background())
	s.stop = cancel

	go func() {
		s.logger.Info(
			"metrics server started",
			slog.String("addr", s.addr),
		)

		sc := echo.StartConfig{
			Listener:        ln,
			HideBanner:      true,
			GracefulTimeout: shutdownGracePeriod,
		}
		if err := sc.Start(ctx, s.echo); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			s.logger.Error(
				"metrics server error",
				slog.String("error", err.Error()),
			)
		}
	}()

	return nil
}

// listenFn opens the metrics server's listener. A test replaces it.
var listenFn = func(
	ctx context.Context,
	network string,
	addr string,
) (net.Listener, error) {
	return (&net.ListenConfig{}).Listen(ctx, network, addr)
}

// Stop gracefully shuts down the HTTP server and meter provider.
func (s *Server) Stop(
	ctx context.Context,
) {
	if err := s.meterProvider.Shutdown(ctx); err != nil {
		s.logger.Error(
			"meter provider shutdown error",
			slog.String("error", err.Error()),
		)
	}

	// Cancelling is what asks v5 to drain. StartConfig.GracefulTimeout bounds
	// how long it waits, and the goroutine in Start reports any error.
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}

	s.logger.Info("metrics server stopped")
}

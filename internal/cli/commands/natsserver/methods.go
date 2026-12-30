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

package natsserver

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/avfs/avfs/vfs/osfs"

	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/telemetry/metrics"
	"github.com/osapi-io/osapi/internal/telemetry/profiling"
)

// Start warns of each key of the file that osapi does not have. Then it
// starts the tracer, sets the namespace of the job subjects and makes the
// components. The tracer stops after them, or when they cannot start, so that
// the spans of a start that failed, such as of a key that it made, are sent.
// When NATS serves, it tells systemd that it is ready.
func Start(
	ctx context.Context,
	d Deps,
) (command.Running, error) {
	n := d.Config.NATS
	d.Logger.Debug(
		"nats server configuration",
		slog.String("config_file", d.ConfigFile),
		slog.Bool("debug", d.Config.Debug),
		slog.String("nats.server.host", n.Server.Host),
		slog.Int("nats.server.port", n.Server.Port),
		slog.String("nats.server.store_dir", n.Server.StoreDir),
		slog.String("nats.server.namespace", n.Server.Namespace),
		slog.String("nats.server.auth.type", n.Server.Auth.Type),
		slog.String("nats.stream.name", n.Stream.Name),
		slog.String("nats.stream.subjects", n.Stream.Subjects),
		slog.String("nats.kv.bucket", n.KV.Bucket),
	)
	config.WarnUnknown(d.Logger, d.ConfigFile)

	stop, err := d.Tracer(ctx, "osapi-nats")
	if err != nil {
		return command.Running{}, fmt.Errorf("start the tracer: %w", err)
	}
	job.Init(n.Server.Namespace)

	r, err := Components(ctx, d)
	if err != nil {
		//nolint:errcheck // the start failed: a flush that fails loses only its spans
		_ = stop(ctx)

		return command.Running{}, err
	}

	// Its unit is Type=notify: systemd stops a process that never says that
	// it is ready.
	if err := d.Notify("READY=1"); err != nil {
		d.Logger.Warn("systemd does not know that NATS is ready",
			slog.String("error", err.Error()))
	}

	//nolint:errcheck // the process stops: a flush that fails loses only its spans
	return command.Then(r, func(ctx context.Context) { _ = stop(ctx) }), nil
}

// Components makes the NATS server, its metrics server when the config
// turns it on, and its pprof listener on 127.0.0.1 when the config turns it
// on. ctx is the command's
// context: the loops of the server run until it ends.
func Components(
	ctx context.Context,
	d Deps,
) (command.Running, error) {
	n := d.Config.NATS
	log := d.Logger.With("component", "nats")
	// The metrics server is made before the NATS connection, so that
	// nats-client records the calls of the bus on it.
	ms, err := metrics.FromConfig(
		ctx, n.Server.Metrics, n.Server.KeyDir, "nats.server.key_dir", "nats-metrics",
		server.Pending(n.Server, log),
	)
	if err != nil {
		return command.Running{}, err
	}
	s, err := d.NewServer(ctx, log, n, ms.MeterProvider())
	if err != nil {
		return command.Running{}, fmt.Errorf("start the NATS server: %w", err)
	}

	certs := pki.ReadCerts(osfs.NewWithNoIdm(), config.CertSourcesOf(d.Config, "nats"), time.Now())
	report := cryptoreport.NATS(n.Server, certs)
	if err := s.StartLoops(ctx, d.Version, d.Config.Agent.ProcessConditions, &report); err != nil {
		s.Stop(ctx)

		return command.Running{}, fmt.Errorf("start the NATS server: %w", err)
	}

	components := []command.Component{s}
	if ms != nil {
		ms.SetReadinessFunc(ready)
		ms.RegisterSubsystems(metrics.Subsystems(func() map[string]job.SubComponentInfo {
			return server.SubComponents(n.Server)
		}))
		ms.RegisterLimits(func() []job.Limit { return limits.Read(initsys.NATSLimits) })
		components = append(components, ms)
	}
	if n.Server.Pprof.Enabled {
		components = append(components, profiling.New(n.Server.Pprof.Port, log))
	}

	return command.Running{Components: components}, nil
}

// ready is the readiness of the NATS server: New returns it running, so it
// is ready while the process runs.
func ready(context.Context) error {
	return nil
}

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

package controller

import (
	"context"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/avfs/avfs/vfs/osfs"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/heartbeat"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/telemetry/process"
)

// componentController is the component of the controller, and its name.
const componentController = "controller"

// unknownHost is the name of a host that does not tell its name.
const unknownHost = "unknown"

// hostnameFn returns the name of the host (injectable for testing).
var hostnameFn = os.Hostname

// heartbeatHost is the name of the host that the controller registers
// under: unknown when the host has no name.
func heartbeatHost(
	log *slog.Logger,
) string {
	hostname, err := hostnameFn()
	if err != nil {
		log.Warn(
			"failed to resolve hostname for controller heartbeat, using 'unknown'",
			slog.String("error", err.Error()),
		)

		return unknownHost
	}

	return hostname
}

// startHeartbeat writes the registration of the controller on hostname to
// registryKV until ctx ends. Then the heartbeat removes it.
func startHeartbeat(
	ctx context.Context,
	log *slog.Logger,
	hostname string,
	registry heartbeat.RegistryStore,
	registryBucket string,
	version string,
	subs map[string]job.SubComponentInfo,
	conditions config.ProcessConditions,
	crypto *cryptoreport.Report,
) {
	hb := heartbeat.New(log, heartbeat.Options{
		KV:             registry,
		RegistryBucket: registryBucket,
		Hostname:       hostname,
		Version:        version,
		Component:      componentController,
		Process:        process.New(),
		Interval:       10 * time.Second,
		Thresholds: process.ConditionThresholds{
			MemoryPressureBytes: conditions.MemoryPressureBytes,
			HighCPUPercent:      conditions.HighCPUPercent,
		},
		SubComponents: subs,
		Crypto:        crypto,
	})
	go hb.Start(ctx)
}

// subComponents returns the parts of the controller that its heartbeat and
// its metrics server report.
func subComponents(
	cfg config.Config,
) map[string]job.SubComponentInfo {
	// An empty API host binds every interface, which is what 0.0.0.0 shows.
	apiHost := cfg.Controller.API.Host
	if apiHost == "" {
		apiHost = "0.0.0.0"
	}
	api := httpAddr(apiHost, cfg.Controller.API.Port)
	if cfg.Controller.API.TLS.Enabled {
		api = "https" + strings.TrimPrefix(api, "http")
	}

	return map[string]job.SubComponentInfo{
		"controller.api": {
			Status:  "ok",
			Address: api,
			URL:     cfg.Controller.API.URL,
		},
		"controller.heartbeat": {Status: "ok"},
		"controller.metrics": {
			Status:  enabledOrDisabled(cfg.Controller.Metrics.Enabled),
			Address: cfg.Controller.Metrics.Address(),
			URL:     cfg.Controller.Metrics.URL,
		},
		"controller.pki":      {Status: "ok"},
		"controller.notifier": {Status: enabledOrDisabled(cfg.Controller.Notifications.Enabled)},
		"controller.tracing": {
			Status:  enabledOrDisabled(cfg.Telemetry.Tracing.Enabled),
			Address: tracingAddr(cfg.Telemetry.Tracing),
			URL:     cfg.Telemetry.Tracing.URL,
		},
		"controller.ui": {
			Status:  enabledOrDisabled(cfg.Controller.UI.UIEnabled()),
			Address: api,
			URL:     cfg.Controller.UI.URL,
		},
	}
}

// tracingAddr is where the controller sends its spans, the OTLP gRPC
// endpoint. Tracing listens on nothing, so this is the one sub-component whose
// address is a destination, not a bind address, with grpcs:// when it
// connects with TLS. stdout exports nowhere.
func tracingAddr(
	tc config.TracingConfig,
) string {
	if !tc.Enabled || tc.Exporter != "otlp" || tc.OTLPEndpoint == "" {
		return ""
	}

	if tc.TLS.Enabled {
		return "grpcs://" + tc.OTLPEndpoint
	}

	return "grpc://" + tc.OTLPEndpoint
}

func httpAddr(
	host string,
	port int,
) string {
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}

func enabledOrDisabled(
	enabled bool,
) string {
	if enabled {
		return "ok"
	}

	return "disabled"
}

// controllerCrypto is the crypto report of the controller that cfg
// starts, with the certificates that it serves.
func controllerCrypto(
	cfg config.Config,
) *cryptoreport.Report {
	certs := pki.ReadCerts(
		osfs.NewWithNoIdm(),
		config.CertSourcesOf(cfg, componentController),
		time.Now(),
	)
	r := cryptoreport.Controller(cfg, certs)

	return &r
}

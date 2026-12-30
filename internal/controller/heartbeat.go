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
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/osapi-io/gohai/pkg/gohai"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/heartbeat"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/job"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/reconcilers/authcallout"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerheartbeat"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerkey"
	"github.com/osapi-io/osapi/internal/reconcilers/enrollmentrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/joinrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/renewrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/rotaterequests"
	"github.com/osapi-io/osapi/internal/telemetry/process"
)

// componentController is the component of the controller, and its name.
const componentController = "controller"

// unknownHost is the name of a host that does not tell its name.
const unknownHost = "unknown"

// hostnameFn returns the name of the host (injectable for testing).
var hostnameFn = os.Hostname

// identityFn reads the machine ID of the host (injectable for testing).
var identityFn = identity.GetIdentity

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

// newHeartbeat is the writer of the registration of the controller on hostname
// to the registry bucket of conn, with the state of its parts that subs gives
// and the conditions that conditions gives, and of the timeline of the
// controller to the state bucket. The
// controller-heartbeat reconciler calls its Write. A host whose machine ID does
// not read registers with none.
func newHeartbeat(
	log *slog.Logger,
	hostname string,
	conn *jobclient.Connection,
	version string,
	subs func() map[string]job.SubComponentInfo,
	conditions func(ctx context.Context) []job.Condition,
	cfg config.Config,
) *heartbeat.Heartbeat {
	machineID := ""
	if id, err := identityFn(osfs.NewWithNoIdm(), ""); err == nil {
		machineID = id.MachineID
	} else {
		log.Warn("the registration of the controller has no machine ID",
			slog.String("error", err.Error()))
	}

	return heartbeat.New(log, heartbeat.Options{
		KV:             conn.NATS,
		RegistryBucket: conn.RegistryBucket,
		StateBucket:    conn.StateBucket,
		Hostname:       hostname,
		MachineID:      machineID,
		Version:        version,
		Component:      componentController,
		Process:        process.New(),
		Thresholds: process.ConditionThresholds{
			MemoryPressureBytes: cfg.Agent.ProcessConditions.MemoryPressureBytes,
			HighCPUPercent:      cfg.Agent.ProcessConditions.HighCPUPercent,
		},
		SubComponents: subs,
		Conditions:    conditions,
		Crypto:        controllerCrypto(cfg),
		Extensions:    extensions.List(),
		GohaiVersion:  gohai.Version(),
		BinarySHA256:  binarySHA256(),
		Limits: func() ([]job.Limit, error) {
			return limits.Read(hostFS, initsys.ControllerLimits)
		},
		Unapplied: limits.Unapplied(runtime.GOOS, map[string]int{
			"controller.resources.systemd": len(cfg.Controller.Resources.Systemd),
		}),
		NearPercent: cfg.Controller.Resources.NearPercent,
	})
}

// binarySHA256 is the SHA-256 of the binary of the controller, which the API
// looks up in the signatures of the fleet, or "" when the binary does not
// read: the registration then leaves it out.
func binarySHA256() string {
	path, err := executableFn()
	if err != nil {
		return ""
	}
	build, err := cluster.BuildOf(hostFS, path)
	if err != nil {
		return ""
	}

	return build.SHA256
}

// pkiLoops are the loops that controller.pki is the state of: the request
// handlers of the agents, and the controller's key.
var pkiLoops = []string{
	authcallout.Reconciler.Name(),
	controllerkey.Reconciler.Name(),
	enrollmentrequests.Reconciler.Name(),
	joinrequests.Reconciler.Name(),
	renewrequests.Reconciler.Name(),
	rotaterequests.Reconciler.Name(),
}

// withLoops is parts with the state of controller.pki and of
// controller.heartbeat, from loops, the loops of this controller. Thus the
// health shows a handler that does not answer.
func withLoops(
	parts map[string]job.SubComponentInfo,
	loops []job.Loop,
) map[string]job.SubComponentInfo {
	parts["controller.pki"] = stateOf(loops, pkiLoops...)
	parts["controller.heartbeat"] = stateOf(loops, controllerheartbeat.Reconciler.Name())

	return parts
}

// stateOf is the state of the loops names of loops: ok, or error with the
// first one that has an error.
func stateOf(
	loops []job.Loop,
	names ...string,
) job.SubComponentInfo {
	for _, l := range loops {
		if l.LastErr != "" && slices.Contains(names, l.Name) {
			return job.SubComponentInfo{Status: statusError, Error: l.Name + ": " + l.LastErr}
		}
	}

	return job.SubComponentInfo{Status: statusOK}
}

// The states of a part of the controller.
const (
	statusOK       = "ok"
	statusError    = "error"
	statusDisabled = "disabled"
)

// subComponents returns the parts of the controller that its config gives.
// withLoops adds the parts whose state the loops give.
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
			Status:  statusOK,
			Address: api,
			URL:     cfg.Controller.API.URL,
		},
		"controller.metrics": {
			Status:  enabledOrDisabled(cfg.Controller.Metrics.Enabled),
			Address: cfg.Controller.Metrics.Address(),
			URL:     cfg.Controller.Metrics.URL,
		},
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
		return statusOK
	}

	return statusDisabled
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

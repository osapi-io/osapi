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
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/labstack/echo/v5"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/admission"
	uihandler "github.com/osapi-io/osapi/internal/controller/api/ui"
	"github.com/osapi-io/osapi/internal/controller/certrotation"
	endpointserver "github.com/osapi-io/osapi/internal/controller/endpoint/server"
	admissionEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/admission"
	"github.com/osapi-io/osapi/internal/controller/endpoints/agent"
	// Registers the routes of every endpoint group that is served.
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/all/gen"
	auditEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/audit"
	"github.com/osapi-io/osapi/internal/controller/endpoints/build"
	"github.com/osapi-io/osapi/internal/controller/endpoints/cluster"
	"github.com/osapi-io/osapi/internal/controller/endpoints/extension"
	healthEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/health"
	jobEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/job"
	pkiEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/pki"
	"github.com/osapi-io/osapi/internal/controller/endpoints/reconcilers"
	secretEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/secret"
	"github.com/osapi-io/osapi/internal/controller/endpoints/telemetry"
	"github.com/osapi-io/osapi/internal/controller/endpoints/timeline"
	"github.com/osapi-io/osapi/internal/controller/health"
	"github.com/osapi-io/osapi/internal/controller/keyrotation"
	"github.com/osapi-io/osapi/internal/extensions"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/telemetry/traces"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	uiassets "github.com/osapi-io/osapi/ui"
)

// handlerDeps is what the REST API handlers use.
type handlerDeps struct {
	log             *slog.Logger
	cfg             config.Config
	jobs            jobclient.JobClient
	checker         health.Checker
	metricsProvider health.MetricsProvider
	auditStore      audit.Store
	nats            fileBuckets
	objBucket       string
	fileStateBucket string
	admission       *admission.Watcher
	keyRotation     *keyrotation.Rotation
	certRotation    *certrotation.Rotation
	vaults          *vault.Set
	// version is the build version of the binary.
	version string
	// health answers the health endpoints. New makes it and starts its
	// metrics refresh, which Stop ends; with none, handlers makes one with
	// no refresh.
	health *health.Health
	// reconcilers reads and changes the state of the reconcilers.
	reconcilers *reconciler.Manager
	// cluster keeps the Cluster spec, or is nil when the config names no
	// bucket for it.
	cluster *clusterspec.Store
	// buildKey is the build key of this controller, and controllerKey the
	// controller key, which endorses a build key.
	buildKey      build.Key
	controllerKey build.Signer
	// sinks give the state of each sink of the audit log, or are nil when
	// the controller keeps no audit log.
	sinks auditEndpoint.SinkStatus
}

// handlers returns each REST API handler. The UI handler is only there
// when it is enabled.
func handlers(
	d handlerDeps,
) []func(e *echo.Echo) {
	startTime := time.Now()
	signingKeys := d.cfg.Controller.API.Security.Keys()

	// Build custom roles map from config.
	var customRoles authtoken.CustomRoles
	if cfgRoles := d.cfg.Controller.API.Security.Roles; len(cfgRoles) > 0 {
		customRoles = make(authtoken.CustomRoles, len(cfgRoles))
		for name, role := range cfgRoles {
			customRoles[name] = role.Permissions
		}
	}

	reporter := d.health
	if reporter == nil {
		reporter = health.New(d.log, d.checker, startTime, d.version, d.metricsProvider)
	}

	handlers := make([]func(e *echo.Echo), 0, 16)
	handlers = append(
		handlers,
		endpointserver.Handler(
			d.log,
			signingKeys,
			customRoles,
			agentDeps(d),
			admissionDeps(d),
			telemetry.Deps{Traces: traceReader(d.log, d.cfg.Telemetry.Tracing)},
			auditEndpoint.Deps{Store: d.auditStore, Hostnames: hostnames(d), Sinks: d.sinks},
			jobEndpoint.Deps{Jobs: d.jobs, Hostnames: hostnames(d)},
			healthEndpoint.Deps{
				Health: reporter, Timeline: d.jobs, Certs: expiring(pkiDeps(d)),
				Extensions: extensions.Binary{}, Denials: d.jobs, Builds: d.jobs,
			},
			// The routes of an extension that a person disabled are refused.
			endpointserver.Gate{Refusal: extensionRefusal(d.jobs)},
			extensionDeps(d),
			fileDeps(
				d.nats,
				d.objBucket,
				d.fileStateBucket,
				d.jobs,
				d.cfg.Controller.API.MaxUpload,
			),
			secretsDeps(d),
			secretDeps(d),
			pkiDeps(d),
			reconcilerDeps(d),
			timelineDeps(d),
			clusterDeps(d),
			buildDeps(d),
			// Each behavior's endpoint group, which the gen packages that
			// internal/behaviors/all/gen imports register.
			dispatch.Deps{JobClient: d.jobs},
		)...,
	)

	if d.cfg.Controller.UI.UIEnabled() {
		// The embedded assets are under dist/ in the ui package.
		distFS, _ := fs.Sub(uiassets.Assets, "dist")
		handlers = append(handlers, uihandler.Handler(distFS)...)
		d.log.Info("embedded UI enabled", slog.String("path", "/"))
	}

	return handlers
}

// traceReader reads traces from the backend at cfg.URL, the address where a
// person views the traces, which for Jaeger is also its query API, with the
// TLS of cfg.TLS. It is nil when no URL is set, or when its TLS does not
// load, which it logs; the trace route then answers 503.
func traceReader(
	log *slog.Logger,
	cfg config.TracingConfig,
) telemetry.TraceReader {
	if cfg.URL == "" {
		return nil
	}
	if cfg.TLS == (config.ClientTLS{}) {
		return traces.NewJaeger(cfg.URL, nil)
	}
	tlsConfig, err := cfg.TLS.Config()
	if err != nil {
		log.Error("read traces: telemetry.tracing.tls", slog.String("error", err.Error()))

		return nil
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = tlsConfig

	return traces.NewJaeger(cfg.URL, &http.Client{Timeout: 10 * time.Second, Transport: t})
}

// extensionDeps is what the extension group uses: the job client, and the
// extensions of the binary. With controller.extensions.separate_approver, it
// gives the rule separate_approver its lookup, which refuses an approval by
// the requester of the build; else the rule passes.
func extensionDeps(
	d handlerDeps,
) extension.Deps {
	deps := extension.Deps{Jobs: d.jobs, Extensions: extensions.Binary{}}
	if !d.cfg.Controller.Extensions.SeparateApprover {
		validation.RegisterLookup(validation.RuleSeparateApprover, nil)

		return deps
	}
	registerLookup(d.log, validation.RuleSeparateApprover, extension.RefuseRequester(deps))

	return deps
}

// agentDeps is what the agent group uses: the job client, the admission
// watcher as the joiner, and the store of the Cluster spec, the record of the
// owner of each label. A controller with no watcher gives no joiner, and one
// with no bucket for the spec no store, not an interface that holds a nil
// pointer.
func agentDeps(
	d handlerDeps,
) agent.Deps {
	deps := agent.Deps{
		Jobs: d.jobs, Extensions: extensions.Binary{},
		Migrations: migration.All, Build: install.BuildVersion(),
	}
	if d.admission != nil {
		deps.Joiner = d.admission
		deps.Admissions = d.admission
	}
	if d.cluster != nil {
		deps.Spec = d.cluster
		registerLookup(d.log, validation.RuleHandLabels, agent.RefuseFileLabels(deps))
	}

	return deps
}

// pkiDeps is what the pki group uses: the job client, whose agents
// report their certificates, and the certificates of the controller and
// the NATS server on this host, read from its files at each request. The
// host has the name that the controller's heartbeat writes, so the
// controller's section finds its certificates.
func pkiDeps(
	d handlerDeps,
) pkiEndpoint.Deps {
	host, err := hostnameFn()
	if err != nil {
		host = "unknown"
	}
	fsys := osfs.NewWithNoIdm()
	srcs := config.CertSourcesOf(d.cfg, "controller", "nats")

	return pkiEndpoint.Deps{
		Agents:   d.jobs,
		Hostname: host,
		Local:    func() []pki.Cert { return pki.ReadCerts(fsys, srcs, time.Now()) },
		Processes: func(ctx context.Context) ([]pkiEndpoint.Process, error) {
			return processes(ctx, d.jobs)
		},
		Rotation:     d.keyRotation,
		CertRotation: d.certRotation,
	}
}

// expiring are the certificates of the pki group that expire soon or that
// expired, of the hosts that the token sees, for the attention of the
// health status.
func expiring(
	p pkiEndpoint.Deps,
) func(context.Context) ([]healthEndpoint.Cert, error) {
	return func(ctx context.Context) ([]healthEndpoint.Cert, error) {
		all, err := pkiEndpoint.Certs(ctx, p)
		if err != nil {
			return nil, err
		}
		var out []healthEndpoint.Cert
		for _, c := range all {
			if c.Expiry != pkiEndpoint.ExpirySoon && c.Expiry != pkiEndpoint.ExpiryExpired ||
				!authtoken.Sees(ctx, c.Hostname) {
				continue
			}
			// An agent reports days_left; one that does not has none left.
			days := 0
			if c.DaysLeft != nil {
				days = *c.DaysLeft
			}
			out = append(out, healthEndpoint.Cert{
				Hostname: c.Hostname, Name: c.Name, DaysLeft: days,
				Expired: c.Expiry == pkiEndpoint.ExpiryExpired,
			})
		}

		return out, nil
	}
}

// processes are the controller and the NATS server of the registry, each
// with its crypto, for the TLS sections of the pki group. It reads only
// their registrations, not the whole health status.
func processes(
	ctx context.Context,
	jobs jobclient.JobClient,
) ([]pkiEndpoint.Process, error) {
	regs, err := jobs.ListComponents(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]pkiEndpoint.Process, 0, len(regs))
	for _, r := range regs {
		c := pkiEndpoint.Component(r.Type)
		if !c.Valid() || c == pkiEndpoint.ComponentAgent {
			continue
		}
		out = append(out, pkiEndpoint.Process{Component: c, Hostname: r.Hostname, Crypto: r.Crypto})
	}

	return out, nil
}

// admissionDeps is what the admission group's handlers use: the watcher of
// the enrollment, which keeps the records, and the job client.
func admissionDeps(
	d handlerDeps,
) admissionEndpoint.Deps {
	return admissionEndpoint.Deps{Store: d.admission, Jobs: d.jobs}
}

// secretsDeps is what each route resolves a reference with. A controller
// with no vault set gives no vaults, not an interface that holds a nil
// pointer, so a route answers that the vault does not exist.
func secretsDeps(
	d handlerDeps,
) endpointserver.Secrets {
	var deps endpointserver.Secrets
	if d.vaults != nil {
		deps.Vaults = d.vaults
	}

	return deps
}

// secretDeps is what the secret group's handlers use. A controller with no
// vault set gives a nil interface, not an interface that holds a nil
// pointer, so the group answers that the vault is not there.
func secretDeps(
	d handlerDeps,
) secretEndpoint.Deps {
	var deps secretEndpoint.Deps
	if d.vaults != nil {
		deps.Vaults = d.vaults
	}

	return deps
}

// timelineDeps is what the timeline group uses: the audit log, the job
// client, the reconciler manager and the hostnames. A controller with no
// manager gives no Reconcilers, not an interface that holds a nil pointer.
func timelineDeps(
	d handlerDeps,
) timeline.Deps {
	deps := timeline.Deps{Store: d.auditStore, Jobs: d.jobs, Hostnames: hostnames(d)}
	if d.reconcilers != nil {
		deps.Reconcilers = d.reconcilers
	}

	return deps
}

// reconcilerDeps is what the reconciler group uses: the manager. A
// controller with no manager gives no Reconcilers, not an interface that
// holds a nil pointer.
func reconcilerDeps(
	d handlerDeps,
) reconcilers.Deps {
	if d.reconcilers == nil {
		return reconcilers.Deps{}
	}

	return reconcilers.Deps{Reconcilers: d.reconcilers, Hostnames: hostnames(d)}
}

// hostnames is the hostname of each machine ID that the admission records and
// the agents of the registry know, read at each call. An agent's name wins:
// it is the name that the machine runs under now. A store that does not read
// names nothing.
func hostnames(
	d handlerDeps,
) func(ctx context.Context) map[string]string {
	return func(ctx context.Context) map[string]string {
		names := map[string]string{}
		if d.admission != nil {
			if records, err := d.admission.List(ctx); err == nil {
				for _, r := range records {
					names[r.MachineID] = r.Hostname
				}
			}
		}
		if d.jobs != nil {
			if agents, err := d.jobs.ListAgents(ctx); err == nil {
				for _, a := range agents {
					if a.MachineID != "" {
						names[a.MachineID] = a.Hostname
					}
				}
			}
		}

		return names
	}
}

// clusterDeps is what the cluster group uses: the store of the spec, and the
// machine ID of this host. A controller with no bucket for the spec gives no
// Store, not an interface that holds a nil pointer, so the group answers that it
// keeps no spec. With a store, it gives the rule cluster_servers its lookup.
func clusterDeps(
	d handlerDeps,
) cluster.Deps {
	if d.cluster == nil {
		return cluster.Deps{}
	}

	deps := cluster.Deps{
		Store: d.cluster, Components: d.jobs, Agents: d.jobs, Migrations: migration.All,
		Jobs: dispatch.Deps{JobClient: d.jobs},
	}
	if id, err := identityFn(hostFS, ""); err == nil {
		deps.MachineID = id.MachineID
	} else {
		d.log.Warn("the controller cannot compare a Cluster spec with its host",
			slog.String("error", err.Error()))
	}
	registerLookup(d.log, validation.RuleClusterServers, cluster.RefuseServers(deps))

	return deps
}

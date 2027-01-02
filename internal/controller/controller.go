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

// Package controller runs the controller process: the REST API, and the
// reconcilers, the watchers and the heartbeat that run beside it.
package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/api"
	auditEndpoint "github.com/osapi-io/osapi/internal/controller/endpoints/audit"
	"github.com/osapi-io/osapi/internal/controller/health"
	"github.com/osapi-io/osapi/internal/heartbeat"
	"github.com/osapi-io/osapi/internal/job"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/natsrevoke"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerheartbeat"
	"github.com/osapi-io/osapi/internal/reconcilers/deadletters"
	"github.com/osapi-io/osapi/internal/reconcilers/healthmetrics"
	"github.com/osapi-io/osapi/internal/reconcilers/jobindex"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/sinks"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Controller is the controller process.
type Controller struct {
	api           *api.Server
	conn          *jobclient.Connection
	checker       *health.NATSChecker
	subComponents func() map[string]job.SubComponentInfo
	vaults        *vault.Set
	reconcilers   *reconciler.Manager
	heartbeat     *heartbeat.Heartbeat
	// sinks push the audit log to controller.audit.sinks, or are nil when
	// the controller keeps no audit log.
	sinks *sinks.Runner
}

// Option changes how New makes the controller.
type Option func(*options)

type options struct {
	meterProvider *sdkmetric.MeterProvider
	version       string
}

// WithVersion is the build version of the binary, such as
// v0.2.1-0.20261119003517-f6bc5af55ceb. The heartbeat and the health status
// report it; the UI, which the controller serves, shows it.
func WithVersion(
	version string,
) Option {
	return func(o *options) {
		o.version = version
	}
}

// WithMeterProvider sends the HTTP metrics, the NATS metrics and the job
// metrics of the controller to mp.
func WithMeterProvider(
	mp *sdkmetric.MeterProvider,
) Option {
	return func(o *options) {
		o.meterProvider = mp
	}
}

// New connects to NATS as cfg.Controller.NATS tells, and makes the REST API
// with each handler. It starts the reconcilers, which run until ctx ends: each
// loop of the controller, such as its heartbeat, is one. Start serves the API.
func New(
	ctx context.Context,
	log *slog.Logger,
	cfg config.Config,
	opts ...Option,
) (*Controller, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}

	namespace := cfg.Controller.NATS.Namespace
	d, err := parseDurations(cfg)
	if err != nil {
		return nil, err
	}

	conn, err := jobclient.Connect(
		ctx,
		log,
		cfg.Controller.NATS,
		bus.RoleController,
		cfg.NATS,
		d.jobTimeout,
		validation.ResolveTarget,
		o.meterProvider,
	)
	if err != nil {
		return nil, err
	}

	c, err := newController(ctx, log, cfg, d, o, conn, namespace)
	if err != nil {
		bus.Close(conn.NATS)

		return nil, err
	}

	return c, nil
}

func newController(
	ctx context.Context,
	log *slog.Logger,
	cfg config.Config,
	d durations,
	o options,
	conn *jobclient.Connection,
	namespace string,
) (*Controller, error) {
	if o.meterProvider != nil {
		mp := meterProviderFn(o.meterProvider)
		if err := conn.Jobs.SetMeterProvider(mp); err != nil {
			return nil, err
		}
		if err := registerJobStoreMetrics(
			mp.Meter("osapi"),
			conn.NATS,
			conn.JobsBucket,
		); err != nil {
			return nil, err
		}
	}
	registerTargetValidator(conn.Jobs)

	var apiOpts []api.Option
	if o.meterProvider != nil {
		apiOpts = append(apiOpts, api.WithMeterProvider(o.meterProvider))
	}
	p := Pending(cfg, log)
	tlsOpts, err := tlsOptions(ctx, p, cfg)
	if err != nil {
		return nil, err
	}
	apiOpts = append(apiOpts, tlsOpts...)

	auditStore, err := newAuditStore(ctx, log, conn.NATS, namespace, cfg.NATS.Audit)
	if err != nil {
		return nil, err
	}
	// A nil *StreamStore must be a nil Store, so a handler can tell that the
	// controller keeps no audit log.
	var auditLog audit.Store
	if auditStore != nil {
		auditLog = auditStore
		apiOpts = append(apiOpts, api.WithAuditStore(auditStore))
	}

	// The certificates that the controller made at its first start, before
	// it had its audit log.
	p.Send(ctx, auditLog)

	// A custom role that gives a privileged write is in the audit log.
	recordPrivilegedRoles(ctx, log, auditLog, cfg.Controller.API.Security.Roles)

	// The signer holds the controller key, the build key and the key of
	// each vault: the controller asks it for each use (ADR 0044).
	keys := newSigner(log, cfg, d, auditLog)

	// Each agent is admitted, and each job is signed: PKI is always on.
	enrolled, err := startEnrollment(ctx, log, conn, namespace, cfg, d, auditLog, keys)
	if err != nil {
		return nil, err
	}

	vaults, err := openVaults(ctx, log, conn, cfg, keys)
	if err != nil {
		return nil, err
	}
	// A secret of the API, such as a signing key, can be a reference,
	// secret://<vault>/<key>, which a vault of the config resolves now.
	if err := config.ResolveReferences(ctx, &cfg, "controller.api", vaults.Resolve); err != nil {
		return nil, fmt.Errorf("resolve the references of the config: %w", err)
	}
	// After the references: a key that a reference names wins, and with
	// none, the key in controller.pki.key_dir.
	if err := config.EnsureSigningKey(&cfg); err != nil {
		return nil, err
	}

	// The reconcilers, such as hostname: the record of a machine follows
	// its hostname, which the machine's signed registration reports after a
	// rename of the host. The revocation reconciler sends the revoked NATS
	// users to the NATS server each minute, and pending-confirm confirms
	// each change that an agent reports as pending, such as a netplan
	// change.
	// The Cluster reconciler reads the spec that the cluster group writes.
	clusterStore, err := openCluster(ctx, conn, namespace, cfg.NATS.Cluster)
	if err != nil {
		return nil, err
	}
	checker := newHealthChecker(conn.NATS, conn.JobsBucket)
	host := heartbeatHost(log)
	var meter metric.Meter
	if o.meterProvider != nil {
		meter = o.meterProvider.Meter("osapi")
	}
	sinks, err := newSinks(log, conn.NATS, namespace, conn.StateBucket, cfg, auditStore,
		vaults.Resolve, host, meter)
	if err != nil {
		return nil, err
	}
	metricsProvider := newMetricsProvider(
		conn.NATS,
		job.ApplyNamespaceToInfraName(namespace, cfg.NATS.Stream.Name),
		configuredKVBuckets(namespace, cfg.NATS),
		configuredObjectBuckets(namespace, cfg.NATS),
		conn.Jobs,
		conn.RegistryBucket,
		host,
		enrolled.watcher,
	)

	// The controller's sub-components come to the health answer with its
	// registry entry, from its heartbeat, which reads the state of the loops.
	reporter := health.New(log, checker, time.Now(), o.version, metricsProvider)
	// A controller with no bucket for the spec has no rollout, and no check or
	// gauge of it.
	if clusterStore != nil {
		reporter.Rollout = clusterStore
		if o.meterProvider != nil {
			err := registerRolloutMetrics(
				meterProviderFn(o.meterProvider).Meter("osapi"),
				clusterStore,
			)
			if err != nil {
				return nil, err
			}
		}
	}
	var reconcilers *reconciler.Manager
	subs := func() map[string]job.SubComponentInfo {
		return withLoops(subComponents(cfg), reconcilers.Loops())
	}
	// The server comes after the heartbeat, so the heartbeat reads the
	// conditions of its audit log once the server is made.
	var server atomic.Pointer[api.Server]
	hb := newHeartbeat(
		log,
		host,
		conn,
		o.version,
		subs,
		allConditions(auditConditions(&server, sinks), vaultConditions(vaults, d),
			revocationConditions(enrolled.revoker)),
		cfg,
	)
	steps := map[*reconciler.Definition]reconciler.Step{
		reconciler.Lookup(healthmetrics.Reconciler.Name()):       reporter.RefreshMetrics,
		reconciler.Lookup(jobindex.Reconciler.Name()):            conn.Jobs.FollowJobs,
		reconciler.Lookup(deadletters.Reconciler.Name()):         conn.Jobs.RecordDeadLetters,
		reconciler.Lookup(controllerheartbeat.Reconciler.Name()): hb.Write,
	}
	// Each sink of the audit log is a reconciler, audit-sink-<name>.
	if sinks != nil {
		maps.Copy(steps, sinks.Steps())
	}
	reconcilers, err = newReconcilers(
		ctx, log, host, conn, namespace, cfg, d, auditLog, enrolled, clusterStore, steps, hb.Event,
		meter,
	)
	if err != nil {
		return nil, err
	}

	// The health answer has one check for all the reconcilers.
	metricsProvider.ReconcilersFn = reconcilers.List

	// The reconcile bucket keeps the build keys of the fleet, so the build
	// key starts after the reconcilers made it.
	buildKey, err := startBuildKey(ctx, log, cfg, conn.Jobs, host, keys)
	if err != nil {
		return nil, err
	}

	objBucket, fileStateBucket := openFileBuckets(ctx, log, conn.NATS, namespace, cfg.NATS)
	registerLookups(log, conn.Jobs, conn.NATS, objBucket)

	// The audit writer of the server outlives ctx: it drains its queue at
	// shutdown. Each handler runs with the ctx of its request.
	srv := api.New(ctx, cfg, log, apiOpts...)
	server.Store(srv)
	srv.RegisterHandlers(handlers(handlerDeps{
		log:             log,
		cfg:             cfg,
		jobs:            conn.Jobs,
		checker:         checker,
		metricsProvider: metricsProvider,
		auditStore:      auditLog,
		nats:            conn.NATS,
		objBucket:       objBucket,
		fileStateBucket: fileStateBucket,
		admission:       enrolled.watcher,
		keyRotation:     enrolled.rotation,
		certRotation:    enrolled.certs,
		vaults:          vaults,
		version:         o.version,
		health:          reporter,
		reconcilers:     reconcilers,
		cluster:         clusterStore,
		buildKey:        buildKey,
		controllerKey:   enrolled.keys,
		sinks:           sinkStatus(sinks),
	}))
	// A route whose deps the controller did not give is reported when the
	// routes are made. The controller stops before it serves.
	if err := wiring.Take(); err != nil {
		return nil, fmt.Errorf("the controller's routes are wired wrong: %w", err)
	}

	// Each sink starts at its own position in the audit stream.
	if sinks != nil {
		if err := sinks.Start(ctx); err != nil {
			return nil, err
		}
	}

	// Last, so that a controller that cannot start registers nothing.
	reconcilers.Start(ctx)

	return &Controller{
		api:           srv,
		conn:          conn,
		checker:       checker,
		subComponents: subs,
		vaults:        vaults,
		reconcilers:   reconcilers,
		heartbeat:     hb,
		sinks:         sinks,
	}, nil
}

// sinkStatus is the state of sinks for the audit group, or nil when the
// controller keeps no audit log: a nil runner in the interface would not be
// nil.
func sinkStatus(
	sinks *sinks.Runner,
) auditEndpoint.SinkStatus {
	if sinks == nil {
		return nil
	}

	return sinks
}

// revocationConditions is RevocationsNear of revoker, or none for a
// controller with no revoker.
func revocationConditions(
	revoker *natsrevoke.Revoker,
) func(ctx context.Context) []job.Condition {
	if revoker == nil {
		return nil
	}

	return revoker.Conditions
}

// allConditions are the conditions of each func of from that is not nil,
// in its order.
func allConditions(
	from ...func(ctx context.Context) []job.Condition,
) func(ctx context.Context) []job.Condition {
	return func(ctx context.Context) []job.Condition {
		var out []job.Condition
		for _, f := range from {
			if f != nil {
				out = append(out, f(ctx)...)
			}
		}

		return out
	}
}

// Start serves the REST API without blocking. A listen that fails is the
// error.
func (c *Controller) Start() error {
	return c.api.Start()
}

// Stop stops the reconcilers and deletes the registration of the controller, so
// that no late heartbeat writes it again. Then it asks the REST API to stop,
// stops the sinks of the audit log, and closes the NATS connection: nothing
// reads NATS after it closes.
func (c *Controller) Stop(
	ctx context.Context,
) {
	c.reconcilers.Stop(ctx)
	c.heartbeat.Deregister(ctx)
	c.api.Stop(ctx)
	if c.sinks != nil {
		c.sinks.Stop()
	}
	bus.Close(c.conn.NATS)
}

// CheckHealth tells whether NATS and the jobs bucket answer.
func (c *Controller) CheckHealth(
	ctx context.Context,
) error {
	return c.checker.CheckHealth(ctx)
}

// SubComponents returns the parts of the controller that its heartbeat and
// its metrics server report, with their state now.
func (c *Controller) SubComponents() map[string]job.SubComponentInfo {
	return c.subComponents()
}

// Vaults are the vaults of controller.secrets.vaults, by name.
func (c *Controller) Vaults() *vault.Set {
	return c.vaults
}

// registerTargetValidator lets the validation of a target, and of a value that
// is for one host, look up the agents that the job client knows.
func registerTargetValidator(
	jobs jobclient.JobClient,
) {
	validation.RegisterTargetValidator(
		func(ctx context.Context) ([]validation.AgentTarget, error) {
			agents, err := jobs.ListAgents(ctx)
			if err != nil {
				return nil, err
			}
			targets := make([]validation.AgentTarget, 0, len(agents))
			for _, a := range agents {
				t := validation.AgentTarget{
					MachineID: a.MachineID,
					Hostname:  a.Hostname,
					State:     a.State,
					Labels:    a.Labels,
					Verified:  a.Verified,
					Signed:    a.Signed,
					HeldBy:    a.HostnameHeldBy,
				}
				// A job of _any goes only when an agent runs it on its
				// platform.
				if a.OSInfo != nil {
					t.Platform = a.OSInfo.Family
				}
				targets = append(targets, t)
			}
			return targets, nil
		},
	)
	validation.RegisterOneHostValidator(
		func(ctx context.Context, target string) (string, error) {
			return refuseManyHosts(ctx, jobs, target)
		},
	)
}

// refuseManyHosts says that target is more than one host, with their number,
// or nothing when it is one. _any is one host.
func refuseManyHosts(
	ctx context.Context,
	jobs jobclient.JobClient,
	target string,
) (string, error) {
	if !job.IsBroadcastTarget(target) {
		return "", nil
	}
	hosts, err := hostsOf(ctx, jobs, target)
	if err != nil || len(hosts) < 2 {
		return "", err
	}

	return fmt.Sprintf("the target %s is %d hosts, and the field is for one host",
		target, len(hosts)), nil
}

// hostsOf is each host that target names, also a drained or a cordoned one:
// its consumers stay, so it gets the job after its undrain.
func hostsOf(
	ctx context.Context,
	jobs jobclient.JobClient,
	target string,
) ([]job.AgentInfo, error) {
	agents, err := jobs.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the agents of the target: %w", err)
	}
	for i := range agents {
		if s := agents[i].State; s == types.AgentDraining || s == types.AgentCordoned {
			agents[i].State = types.AgentReady
		}
	}

	return job.Recipients(agents, target, validation.ResolveTarget(ctx, target)), nil
}

// registerHostnameValidator lets the validation of a new hostname look up the
// names of the admitted machines in keys, the store that a join, an admit and
// the follow of a rename check too.
func registerHostnameValidator(
	log *slog.Logger,
	jobs jobclient.JobClient,
	keys jobclient.AgentKeyStore,
) {
	validation.RegisterHostnameValidator(
		func(ctx context.Context, target string, name string) (string, error) {
			refusal, err := refuseHostname(ctx, jobs, keys, target, name)
			if err != nil {
				log.ErrorContext(ctx, "the names of the admitted machines were not read",
					slog.String("target", target), slog.String("error", err.Error()))
			}

			return refusal, err
		},
	)
}

// refuseHostname says why the hosts that target names cannot take the
// hostname name: it is one name for more than one host, or a different
// admitted machine has it. The host that has the name already can take it. A
// target of _any can be each host that takes jobs, so the name must be free
// for each of them.
func refuseHostname(
	ctx context.Context,
	jobs jobclient.JobClient,
	keys jobclient.AgentKeyStore,
	target string,
	name string,
) (string, error) {
	machines := []string{validation.ResolveTarget(ctx, target)}
	if target == job.AnyHost || job.IsBroadcastTarget(target) {
		hosts, err := hostsOf(ctx, jobs, target)
		if err != nil {
			return "", err
		}
		if len(hosts) > 1 && target != job.AnyHost {
			return fmt.Sprintf("the target %s is %d hosts, and a hostname names one host: "+
				"rename each host by its own name", target, len(hosts)), nil
		}
		machines = nil
		for _, h := range hosts {
			machines = append(machines, h.MachineID)
		}
		// With no host, the job waits for one that is not known now, so no
		// machine may have the name.
		if len(machines) == 0 {
			machines = []string{""}
		}
	}
	for _, id := range machines {
		err := keys.RefuseHeldHostname(ctx, id, name)
		if errors.Is(err, job.ErrHostnameHeld) {
			return err.Error(), nil
		}
		if err != nil {
			return "", err
		}
	}

	return "", nil
}

// tlsOptions are the options that make the API serve HTTPS, when
// controller.api.tls.enabled is on: the certificate that it names, or the
// self-signed one in controller.pki.key_dir.
func tlsOptions(
	ctx context.Context,
	p audit.Pending,
	cfg config.Config,
) ([]api.Option, error) {
	if !cfg.Controller.API.TLS.Enabled {
		return nil, nil
	}
	tlsConfig, err := api.TLSConfig(
		ctx, p, cfg.Controller.API.TLS, cfg.Controller.PKI.KeyDir,
		cfg.Controller.API.URL, cfg.Controller.UI.URL,
	)
	if err != nil {
		return nil, err
	}

	return []api.Option{api.WithTLS(tlsConfig)}, nil
}

// Pending is the audit entries of the controller of cfg that wait for its
// audit log, such as of the certificates that it makes at its first start:
// in controller.pki.key_dir, by the user controller. The metrics server of
// the controller makes its certificate through it too, and New sends the
// entries.
func Pending(
	cfg config.Config,
	log *slog.Logger,
) audit.Pending {
	return audit.Pending{Dir: cfg.Controller.PKI.KeyDir, User: "controller", Log: log}
}

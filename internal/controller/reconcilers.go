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
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/metric"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/agentcache"
	// Registers each reconciler.
	_ "github.com/osapi-io/osapi/internal/reconcilers/all"
	"github.com/osapi-io/osapi/internal/reconcilers/authcallout"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/reconcilers/conditions"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerkey"
	"github.com/osapi-io/osapi/internal/reconcilers/hostname"
	"github.com/osapi-io/osapi/internal/reconcilers/jobcut"
	"github.com/osapi-io/osapi/internal/reconcilers/jobevict"
	"github.com/osapi-io/osapi/internal/reconcilers/keycache"
	"github.com/osapi-io/osapi/internal/reconcilers/natscert"
	"github.com/osapi-io/osapi/internal/reconcilers/pendingconfirm"
	"github.com/osapi-io/osapi/internal/reconcilers/renewrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/revocation"
	"github.com/osapi-io/osapi/internal/reconcilers/stalemachine"
	"github.com/osapi-io/osapi/internal/validation"
)

// provideFn gives each reconciler its deps, and newManagerFn makes the
// manager. Tests swap them.
var (
	provideFn    = provide
	newManagerFn = reconciler.New
)

// provided has the deps of each reconciler of the controller.
type provided struct {
	Hostname      hostname.Deps
	Revocation    revocation.Deps
	StaleMachine  stalemachine.Deps
	ControllerKey controllerkey.Deps
	NATSCert      natscert.Deps
	Conditions    conditions.Deps
	Pending       pendingconfirm.Deps
	JobCut        jobcut.Deps
	JobEvict      jobevict.Deps
	KeyCache      keycache.Deps
	AgentCache    agentcache.Deps
	Cluster       cluster.Deps
	// Steps are the step of each reconciler whose work is one function of the
	// controller, by reconciler.
	Steps map[*reconciler.Definition]reconciler.Step
}

// provide gives each reconciler its deps.
func provide(
	d provided,
) error {
	err := errors.Join(
		reconciler.Provide(
			reconciler.Lookup(hostname.Reconciler.Name()),
			func() hostname.Deps { return d.Hostname },
		),
		reconciler.Provide(
			reconciler.Lookup(revocation.Reconciler.Name()),
			func() revocation.Deps { return d.Revocation },
		),
		reconciler.Provide(reconciler.Lookup(stalemachine.Reconciler.Name()),
			func() stalemachine.Deps { return d.StaleMachine }),
		reconciler.Provide(reconciler.Lookup(controllerkey.Reconciler.Name()),
			func() controllerkey.Deps { return d.ControllerKey }),
		reconciler.Provide(
			reconciler.Lookup(natscert.Reconciler.Name()),
			func() natscert.Deps { return d.NATSCert },
		),
		reconciler.Provide(
			reconciler.Lookup(conditions.Reconciler.Name()),
			func() conditions.Deps { return d.Conditions },
		),
		reconciler.Provide(reconciler.Lookup(pendingconfirm.Reconciler.Name()),
			func() pendingconfirm.Deps { return d.Pending }),
		reconciler.Provide(reconciler.Lookup(jobcut.Reconciler.Name()),
			func() jobcut.Deps { return d.JobCut }),
		reconciler.Provide(reconciler.Lookup(jobevict.Reconciler.Name()),
			func() jobevict.Deps { return d.JobEvict }),
		reconciler.Provide(reconciler.Lookup(agentcache.Reconciler.Name()),
			func() agentcache.Deps { return d.AgentCache }),
		reconciler.Provide(
			reconciler.Lookup(keycache.Reconciler.Name()),
			func() keycache.Deps { return d.KeyCache },
		),
		reconciler.Provide(
			reconciler.Lookup(cluster.Reconciler.Name()),
			func() cluster.Deps { return d.Cluster },
		),
	)
	for def, step := range d.Steps {
		err = errors.Join(err, reconciler.Provide(def, func() reconciler.Step { return step }))
	}

	return err
}

// newReconcilers makes the reconcile bucket, gives each reconciler its deps, or
// its step of steps, and makes the manager, which Start runs. event writes the
// lease that the controller takes or loses to its timeline. meter, or nil,
// records the upgrades of the Cluster reconciler.
// The controller does not start when the bucket does not open: the API's
// reconciler group reads it. With no store of the Cluster spec, the Cluster
// reconciler does not run.
func newReconcilers(
	ctx context.Context,
	log *slog.Logger,
	host string,
	conn *jobclient.Connection,
	namespace string,
	cfg config.Config,
	d durations,
	auditLog audit.Writer,
	enrolled enrollment,
	clusterStore *clusterspec.Store,
	steps map[*reconciler.Definition]reconciler.Step,
	event func(ctx context.Context, event string, message string),
	meter metric.Meter,
) (*reconciler.Manager, error) {
	kv := bus.ReconcileKV(namespace, cfg.NATS.Reconcile)
	if err := conn.NATS.KVCreateOrUpdate(ctx, kv); err != nil {
		return nil, fmt.Errorf("create the reconcile KV bucket: %w", err)
	}
	// A controller with no account JWT has no revoker, and the revocation
	// reconciler then sends nothing.
	revoke := revocation.Deps{}
	if enrolled.revoker != nil {
		revoke.Revoker = enrolled.revoker
	}
	// A machine that went away without a delete keeps its key until an
	// operator removes it, unless delete_after removes it. The record of a
	// name that no admitted machine has is freed after name_grace_period.
	stale := stalemachine.Deps{Seen: conn.Jobs, Names: enrolled.watcher, Grace: d.nameGrace}
	if after, err := time.ParseDuration(cfg.Controller.PKI.DeleteAfter); err == nil && after > 0 {
		stale.Admission, stale.After = enrolled.watcher, after
	}
	key := controllerkey.New(enrolled.rotation)
	// The NATS server's self-signed certificate rotates with no new join of
	// the agents, when it is on this host: the grace period is the overlap,
	// in which the agents trust both certificates.
	cert := natscert.Deps{Rotation: enrolled.certs}
	// The conditions reconciler keeps what it sent in the reconcile bucket,
	// so a new leader does not send it again.
	cond := conditions.Deps{Store: conn.NATS, Registry: conn.RegistryBucket, Records: kv.Bucket}
	cond.Notifier, cond.Renotify = notifier(log, cfg.Controller.Notifications)
	pending := pendingconfirm.Deps{Jobs: conn.Jobs}
	// The key cache of this controller follows the enrollment bucket, so a
	// change that another controller makes reaches it.
	keys := keycache.Deps{Keys: enrolled.watcher, Audit: auditLog}
	// The list of the agents of this controller follows the registry, so a
	// job to a name that moved does not go to the machine that had it.
	agents := agentcache.Deps{
		Registry: conn.NATS, Bucket: conn.RegistryBucket, Cache: validation.AgentCache{},
		Audit: auditLog,
	}
	// The Cluster reconciler runs install update on the agent of each host
	// of the spec, or install delete, through reconciler.Fix. It deletes the
	// admission record of a host that leaves, and runs the rollout of the
	// spec, with an audit entry for each start, each held host and each end.
	// It drains a host for the upgrade of its binary, and gives the jobs that
	// run controller.cluster.quiet_timeout.
	spec := cluster.Deps{
		Agents: conn.Jobs, Install: cluster.Install{}, Admission: enrolled.watcher, Audit: auditLog,
		Cordon: conn.Jobs, QuietTimeout: d.quietTimeout,
	}
	// With no meter, such as with no metrics server, it records nothing.
	if meter != nil {
		m, err := cluster.NewMetrics(meter)
		if err != nil {
			return nil, fmt.Errorf("the metrics of the Cluster reconciler: %w", err)
		}
		spec.Metrics = m
	}
	if clusterStore != nil {
		spec.Spec, spec.Build, spec.Rollout = clusterStore, runningBuild(log), clusterStore
	}

	for d, sub := range enrolled.requests {
		steps[d] = sub.Check
	}
	if err := provideFn(provided{
		Hostname:      hostname.Deps{Jobs: conn.Jobs},
		Revocation:    revoke,
		StaleMachine:  stale,
		ControllerKey: key,
		NATSCert:      cert,
		Conditions:    cond,
		Pending:       pending,
		JobCut:        jobcut.Deps{Jobs: conn.Jobs},
		JobEvict:      jobevict.Deps{Jobs: conn.Jobs, Bucket: conn.JobsBucket, Audit: auditLog},
		KeyCache:      keys,
		AgentCache:    agents,
		Cluster:       spec,
		Steps:         steps,
	}); err != nil {
		return nil, err
	}
	buckets := map[reconciler.Bucket]string{
		reconciler.BucketRegistry:   conn.RegistryBucket,
		reconciler.BucketState:      conn.StateBucket,
		reconciler.BucketJobs:       conn.JobsBucket,
		reconciler.BucketEnrollment: bus.EnrollmentKV(namespace, cfg.NATS.Enrollment).Bucket,
		reconciler.BucketReconcile:  kv.Bucket,
	}
	// A reconciler that the config turns off does not run, and no command
	// lists it.
	off := map[*reconciler.Definition]bool{}
	for _, name := range []string{
		renewrequests.Reconciler.Name(),
		authcallout.Reconciler.Name(),
	} {
		d := reconciler.Lookup(name)
		off[d] = enrolled.requests[d] == nil
	}
	if clusterStore == nil {
		off[reconciler.Lookup(cluster.Reconciler.Name())] = true
	} else {
		buckets[reconciler.BucketCluster] = bus.ClusterKV(namespace, cfg.NATS.Cluster).Bucket
	}
	defs := slices.DeleteFunc(reconciler.All(),
		func(d *reconciler.Definition) bool { return off[d] })
	// A reconciler that the config makes, such as the reconciler of each
	// audit sink, is not in the registry: it comes with its step.
	for d := range steps {
		if reconciler.Lookup(d.Name) != d {
			defs = append(defs, d)
		}
	}
	slices.SortFunc(
		defs,
		func(a, b *reconciler.Definition) int { return strings.Compare(a.Name, b.Name) },
	)
	return newManagerFn(reconciler.Config{
		Resync:      d.resync,
		Workers:     cfg.Controller.Reconcilers.Workers,
		Definitions: defs,
		KV:          conn.NATS,
		Bucket:      kv.Bucket,
		Buckets:     buckets,
		Jobs:        conn.Jobs,
		Audit:       auditLog,
		Log:         log,
		Host:        host,
		Loops:       conn.Jobs.ListLoops,
		Event:       event,
		Refusal:     extensionRefusal(conn.Jobs),
	})
}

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
	"time"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/reconciler"
	// Registers each reconciler.
	_ "github.com/osapi-io/osapi/internal/reconcilers/all"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/reconcilers/conditions"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerkey"
	"github.com/osapi-io/osapi/internal/reconcilers/hostname"
	"github.com/osapi-io/osapi/internal/reconcilers/keycache"
	"github.com/osapi-io/osapi/internal/reconcilers/natscert"
	"github.com/osapi-io/osapi/internal/reconcilers/pendingconfirm"
	"github.com/osapi-io/osapi/internal/reconcilers/revocation"
	"github.com/osapi-io/osapi/internal/reconcilers/stalemachine"
)

// provideFn gives each reconciler its deps, and newManagerFn makes the
// manager. Tests swap them.
var (
	provideFn    = provide
	newManagerFn = reconciler.New
)

// provide gives each reconciler its deps.
func provide(
	host hostname.Deps,
	revoke revocation.Deps,
	stale stalemachine.Deps,
	key controllerkey.Deps,
	cert natscert.Deps,
	cond conditions.Deps,
	pending pendingconfirm.Deps,
	keys keycache.Deps,
	spec cluster.Deps,
) error {
	return errors.Join(
		reconciler.Provide(hostname.Reconciler, func() hostname.Deps { return host }),
		reconciler.Provide(revocation.Reconciler, func() revocation.Deps { return revoke }),
		reconciler.Provide(stalemachine.Reconciler, func() stalemachine.Deps { return stale }),
		reconciler.Provide(controllerkey.Reconciler, func() controllerkey.Deps { return key }),
		reconciler.Provide(natscert.Reconciler, func() natscert.Deps { return cert }),
		reconciler.Provide(conditions.Reconciler, func() conditions.Deps { return cond }),
		reconciler.Provide(
			pendingconfirm.Reconciler,
			func() pendingconfirm.Deps { return pending },
		),
		reconciler.Provide(keycache.Reconciler, func() keycache.Deps { return keys }),
		reconciler.Provide(cluster.Reconciler, func() cluster.Deps { return spec }),
	)
}

// startReconcilers makes the reconcile bucket, gives each reconciler its
// deps, and starts the manager, which runs the reconcilers until ctx ends.
// The controller does not start when the bucket does not open: the API's
// reconciler group reads it. With no store of the Cluster spec, the Cluster
// reconciler does not run.
func startReconcilers(
	ctx context.Context,
	log *slog.Logger,
	conn *jobclient.Connection,
	namespace string,
	cfg config.Config,
	auditLog audit.Writer,
	enrolled enrollment,
	clusterStore *clusterspec.Store,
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
	// operator removes it, unless delete_after removes it.
	stale := stalemachine.Deps{Seen: conn.Jobs}
	if after, err := time.ParseDuration(cfg.Controller.PKI.DeleteAfter); err == nil && after > 0 {
		stale.Admission, stale.After = enrolled.watcher, after
	}
	key := controllerkey.Deps{Rotation: enrolled.rotation}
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
	// The Cluster reconciler runs install update on the agent of each host
	// of the spec, through reconciler.Fix.
	spec := cluster.Deps{Agents: conn.Jobs, Install: cluster.Install{}}
	if clusterStore != nil {
		spec.Spec = clusterStore
	}
	if err := provideFn(
		hostname.Deps{Jobs: conn.Jobs},
		revoke,
		stale,
		key,
		cert,
		cond,
		pending,
		keys,
		spec,
	); err != nil {
		return nil, err
	}
	host, err := hostnameFn()
	if err != nil {
		host = "unknown"
	}
	buckets := map[reconciler.Bucket]string{
		reconciler.BucketRegistry:   conn.RegistryBucket,
		reconciler.BucketState:      conn.StateBucket,
		reconciler.BucketJobs:       conn.JobsBucket,
		reconciler.BucketEnrollment: bus.EnrollmentKV(namespace, cfg.NATS.Enrollment).Bucket,
	}
	defs := reconciler.All()
	if clusterStore == nil {
		defs = slices.DeleteFunc(slices.Clone(defs), func(d *reconciler.Definition) bool {
			return d == cluster.Reconciler
		})
	} else {
		buckets[reconciler.BucketCluster] = bus.ClusterKV(namespace, cfg.NATS.Cluster).Bucket
	}
	m, err := newManagerFn(reconciler.Config{
		Definitions: defs,
		KV:          conn.NATS,
		Bucket:      kv.Bucket,
		Buckets:     buckets,
		Jobs:        conn.Jobs,
		Audit:       auditLog,
		Log:         log,
		Host:        host,
	})
	if err != nil {
		return nil, err
	}
	m.Start(ctx)

	return m, nil
}

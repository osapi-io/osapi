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
	"fmt"
	"log/slog"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/reconciler"
	// Registers each reconciler.
	_ "github.com/osapi-io/osapi/internal/reconcilers/all"
	"github.com/osapi-io/osapi/internal/reconcilers/hostname"
)

// provideHostnameFn gives the hostname reconciler its deps, and
// newManagerFn makes the manager. Tests swap them.
var (
	provideHostnameFn = provideHostname
	newManagerFn      = reconciler.New
)

// provideHostname gives the hostname reconciler deps.
func provideHostname(
	deps hostname.Deps,
) error {
	return reconciler.Provide(hostname.Reconciler, func() hostname.Deps { return deps })
}

// startReconcilers makes the reconcile bucket, gives each reconciler its
// deps, and starts the manager, which runs the reconcilers until ctx ends.
// The controller does not start when the bucket does not open: the API's
// reconciler group reads it.
func startReconcilers(
	ctx context.Context,
	log *slog.Logger,
	conn *jobclient.Connection,
	namespace string,
	cfg config.Config,
	auditLog audit.Writer,
) (*reconciler.Manager, error) {
	kv := bus.ReconcileKV(namespace, cfg.NATS.Reconcile)
	if err := conn.NATS.KVCreateOrUpdate(ctx, kv); err != nil {
		return nil, fmt.Errorf("create the reconcile KV bucket: %w", err)
	}
	if err := provideHostnameFn(hostname.Deps{Jobs: conn.Jobs}); err != nil {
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
	m, err := newManagerFn(reconciler.Config{
		KV:      conn.NATS,
		Bucket:  kv.Bucket,
		Buckets: buckets,
		Jobs:    conn.Jobs,
		Audit:   auditLog,
		Log:     log,
		Host:    host,
	})
	if err != nil {
		return nil, err
	}
	m.Start(ctx)

	return m, nil
}

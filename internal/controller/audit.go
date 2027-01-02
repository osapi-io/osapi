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
	"sync/atomic"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/metric"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/sinks"
)

// auditStreams is the part of a NATS client that the audit store uses.
type auditStreams interface {
	StreamCreateOrUpdate(ctx context.Context, config jetstream.StreamConfig) error
	audit.Stream
}

// newAuditStore makes the audit stream and a store on it. A cfg that names
// no stream is the error: the controller always keeps an audit log, so it
// does not start with no stream.
func newAuditStore(
	ctx context.Context,
	log *slog.Logger,
	nc auditStreams,
	namespace string,
	cfg config.NATSAudit,
) (*audit.StreamStore, error) {
	if cfg.Stream == "" {
		return nil, audit.ErrNoStream
	}

	stream, err := bus.AuditStream(namespace, cfg)
	if err != nil {
		return nil, err
	}
	if err := nc.StreamCreateOrUpdate(ctx, stream); err != nil {
		return nil, fmt.Errorf("create audit stream: %w", err)
	}

	return audit.NewStreamStore(
		log,
		nc,
		job.ApplyNamespaceToInfraName(namespace, cfg.Stream),
		job.ApplyNamespaceToSubjects(namespace, cfg.Subject),
	), nil
}

// newSinks is the runner of the sinks of controller.audit.sinks on the audit
// stream of store, which reads the secret of a webhook with resolve at each
// delivery. It returns nil when the controller keeps no audit log: there is
// no stream to push. With no sink, the runner still deletes the consumer of
// each sink that the config no longer names.
func newSinks(
	log *slog.Logger,
	nc sinks.NATS,
	namespace string,
	stateBucket string,
	cfg config.Config,
	store *audit.StreamStore,
	resolve config.Resolver,
	hostname string,
	meter metric.Meter,
) (*sinks.Runner, error) {
	if store == nil {
		return nil, nil
	}

	return sinks.New(sinks.Options{
		Logger:      log,
		NATS:        nc,
		Stream:      job.ApplyNamespaceToInfraName(namespace, cfg.NATS.Audit.Stream),
		Subject:     job.ApplyNamespaceToSubjects(namespace, cfg.NATS.Audit.Subject),
		StateBucket: stateBucket,
		Audit:       store,
		Resolve:     resolve,
		Hostname:    hostname,
		Config:      cfg.Controller.Audit,
		Meter:       meter,
	})
}

// auditConditions are the conditions of the audit log: AuditBehind of the
// writer of the API server, once server holds it, and AuditSinkBehind of
// sinks, when the controller has sinks.
func auditConditions(
	server *atomic.Pointer[api.Server],
	sinks *sinks.Runner,
) func(ctx context.Context) []job.Condition {
	return func(ctx context.Context) []job.Condition {
		var out []job.Condition
		if s := server.Load(); s != nil {
			out = s.AuditConditions(ctx)
		}
		if sinks != nil {
			out = append(out, sinks.Conditions(ctx)...)
		}

		return out
	}
}

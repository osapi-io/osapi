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

package bus

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
)

// Prepare connects to NATS with opts, creates each stream and bucket with
// Setup, then closes the connection.
func Prepare(
	ctx context.Context,
	log *slog.Logger,
	opts *natsclient.Options,
	namespace string,
	cfg config.NATS,
) error {
	nc, err := Dial(ctx, log, opts)
	if err != nil {
		return err
	}
	defer Close(nc)

	return Setup(ctx, nc, namespace, cfg)
}

// Dial connects to NATS with opts. The deadline of ctx bounds the dial.
func Dial(
	ctx context.Context,
	log *slog.Logger,
	opts *natsclient.Options,
) (*natsclient.Client, error) {
	nc := natsclient.New(log, opts)
	if err := nc.Connect(ctx); err != nil {
		return nil, fmt.Errorf("connect to NATS: %w", err)
	}

	return nc, nil
}

// Telemetry turns on the spans and the metrics of nats-client in opts. The
// spans use the global tracer provider, which tracing sets. The metrics go to
// mp, the meter provider of the component; nil sends them to the global
// meter provider, which records nothing unless a program sets one.
func Telemetry(
	opts *natsclient.Options,
	mp *sdkmetric.MeterProvider,
) *natsclient.Options {
	opts.Telemetry = true
	if mp != nil {
		opts.MeterProvider = mp
	}

	return opts
}

// JetStream is the access to NATS that Setup uses. A *natsclient.Client is
// one.
type JetStream interface {
	StreamCreateOrUpdate(ctx context.Context, config jetstream.StreamConfig) error
	StreamInfo(ctx context.Context, name string) (*jetstream.StreamInfo, error)
	KVCreateOrUpdate(ctx context.Context, config jetstream.KeyValueConfig) error
	ObjectStoreCreateOrUpdate(ctx context.Context, config jetstream.ObjectStoreConfig) error
}

// noRollup turns off the rollup of the stream name.
func noRollup(
	ctx context.Context,
	nc JetStream,
	name string,
) error {
	info, err := nc.StreamInfo(ctx, name)
	if err != nil {
		return fmt.Errorf("read stream %s: %w", name, err)
	}
	if !info.Config.AllowRollup {
		return nil
	}
	c := info.Config
	c.AllowRollup = false
	if err := nc.StreamCreateOrUpdate(ctx, c); err != nil {
		return fmt.Errorf("turn off the rollup of stream %s: %w", name, err)
	}

	return nil
}

// duration parses the duration of the config key name. An empty value is
// zero, which is no limit. Setup is exported, and a caller such as osapi nats
// setup can give it a config that was not validated.
func duration(
	name string,
	value string,
) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}

	return d, nil
}

// Setup creates or updates each stream and bucket that osapi uses, with the
// names in namespace. A second run with the same config changes nothing. A
// bucket with no name in cfg is not made.
func Setup(
	ctx context.Context,
	nc JetStream,
	namespace string,
	cfg config.NATS,
) error {
	// Each duration parses before anything is made.
	jobKV, err := JobKV(namespace, cfg.KV)
	if err != nil {
		return err
	}
	registryKV, err := RegistryKV(namespace, cfg.Registry)
	if err != nil {
		return err
	}
	factsKV, err := FactsKV(namespace, cfg.Facts)
	if err != nil {
		return err
	}
	audit, err := AuditStream(namespace, cfg.Audit)
	if err != nil {
		return err
	}
	dlqMaxAge, err := duration("nats.dlq.max_age", cfg.DLQ.MaxAge)
	if err != nil {
		return err
	}
	streamName := job.ApplyNamespaceToInfraName(namespace, cfg.Stream.Name)

	// An empty policy is new, as the default is: no queued job is dropped.
	discard := jetstream.DiscardNew
	if cfg.Stream.Discard == "old" {
		discard = jetstream.DiscardOld
	}

	if err := nc.StreamCreateOrUpdate(ctx, jetstream.StreamConfig{
		Name:     streamName,
		Subjects: []string{job.ApplyNamespaceToSubjects(namespace, cfg.Stream.Subjects)},
		// A message of the jobs stream lives as long as its job, so that no
		// agent gets a message whose job the bucket removed.
		MaxAge:  jobKV.TTL,
		MaxMsgs: cfg.Stream.MaxMsgs,
		// NATS gives a stream with no limit its own, 1000 consumers by
		// default: 499 agents.
		MaxConsumers: cfg.Stream.MaxConsumers,
		Storage:      StorageType(cfg.Stream.Storage),
		Replicas:     cfg.Stream.Replicas,
		Discard:      discard,
	}); err != nil {
		return fmt.Errorf("create JOBS stream: %w", err)
	}

	kvs := []jetstream.KeyValueConfig{
		jobKV,
	}
	if cfg.Registry.Bucket != "" {
		kvs = append(kvs, registryKV)
	}
	if cfg.Facts.Bucket != "" {
		kvs = append(kvs, factsKV)
	}
	if cfg.State.Bucket != "" {
		kvs = append(kvs, StateKV(namespace, cfg.State))
	}
	if cfg.FileState.Bucket != "" {
		kvs = append(kvs, FileStateKV(namespace, cfg.FileState))
	}
	if cfg.Secrets.Bucket != "" {
		kvs = append(kvs, SecretsKV(namespace, cfg.Secrets))
	}
	for _, kv := range kvs {
		if err := nc.KVCreateOrUpdate(ctx, kv); err != nil {
			return fmt.Errorf("create KV bucket %s: %w", kv.Bucket, err)
		}
		// A KV bucket takes a rollup, which removes each key of the bucket,
		// and each update of the bucket turns it on again. An agent can write
		// its own keys, so a rollup on one of them would remove the keys of
		// each host. osapi purges no key.
		if err := noRollup(ctx, nc, "KV_"+kv.Bucket); err != nil {
			return err
		}
	}

	if cfg.Audit.Stream != "" {
		if err := nc.StreamCreateOrUpdate(ctx, audit); err != nil {
			return fmt.Errorf("create audit stream %s: %w", audit.Name, err)
		}
	}

	if cfg.Objects.Bucket != "" {
		objects := ObjectStore(namespace, cfg.Objects)
		if err := nc.ObjectStoreCreateOrUpdate(ctx, objects); err != nil {
			return fmt.Errorf("create Object Store bucket %s: %w", objects.Bucket, err)
		}
	}

	if err := nc.StreamCreateOrUpdate(ctx, jetstream.StreamConfig{
		Name: streamName + "-DLQ",
		Subjects: []string{
			"$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES." + streamName + ".*",
		},
		Storage:  StorageType(cfg.DLQ.Storage),
		MaxAge:   dlqMaxAge,
		MaxMsgs:  cfg.DLQ.MaxMsgs,
		Replicas: cfg.DLQ.Replicas,
		Metadata: map[string]string{
			"dead_letter_queue": "true",
		},
	}); err != nil {
		return fmt.Errorf("create DLQ stream: %w", err)
	}

	return nil
}

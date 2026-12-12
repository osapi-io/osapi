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

// Package server runs the embedded NATS server that osapi starts for itself,
// and writes its heartbeat.
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	natsembedded "github.com/osapi-io/nats-server/pkg/server"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// hostFS is the filesystem of the host, which the package reads and
// writes.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// dialFn connects to NATS (injectable for testing).
var dialFn = bus.Dial

// Server is the embedded NATS server. It keeps one client connection to
// itself, for its heartbeat.
type Server struct {
	log    *slog.Logger
	cfg    config.NATSServer
	server *natsembedded.Server
	nc     *natsclient.Client
	// registryBucket is the KV bucket of the registry, or "" when the config
	// names none.
	registryBucket string
	// hbCancel stops the heartbeat, and hbDone closes when it has
	// deregistered. Both are nil while no heartbeat runs.
	hbCancel context.CancelFunc
	hbDone   chan struct{}
}

// New starts the embedded NATS server that cfg.Server describes, connects to
// it, and creates osapi's streams and buckets with bus.Setup. If a step fails,
// New stops the server and returns the error.
func New(
	ctx context.Context,
	log *slog.Logger,
	cfg config.NATS,
	mp *sdkmetric.MeterProvider,
) (*Server, error) {
	log = log.With(slog.String("subsystem", "nats.server"))
	sc := cfg.Server
	// In operator mode with no resolver_file, the server makes the
	// operator, the account and a credential for each role at its first
	// start, as osapi nats auth operator create does (osapi-io/osapi#1413).
	if sc.Auth.Type == "operator" && sc.Auth.ResolverFile == "" {
		auth, err := selfMadeOperator(ctx, cfg)
		if err != nil {
			return nil, fmt.Errorf("NATS server: %w", err)
		}
		sc.Auth = auth
	}

	opts, err := bus.ServerOptions(sc.Host, sc.Port, sc.StoreDir, sc.Auth, sc.TLS, sc.KeyDir)
	if err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
	}
	if err := bus.ApplyRoles(opts, sc.Auth, sc.Namespace, cfg); err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
	}
	// The server's own connection trusts its own certificate.
	selfTLS := config.SelfClient(opts.TLSConfig)
	madeKey, err := selfMadeJetStreamKey(ctx, sc)
	if err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
	}
	if madeKey {
		log.Info("made the JetStream key", slog.String("path", sc.JetStream.KeyFile))
	}
	opts.JetStreamKey, err = bus.JetStreamKey(sc.JetStream)
	if err != nil {
		return nil, err
	}

	// The server logs its debug lines when osapi logs at debug. It never
	// traces: a trace line is each protocol message, with its payload, such
	// as a sealed job or a credential.
	opts.Debug = log.Enabled(ctx, slog.LevelDebug)
	opts.Trace = false

	s := natsembedded.New(log, &natsembedded.Options{
		Options:      opts,
		ReadyTimeout: 5 * time.Second,
	})
	if err := s.Start(ctx); err != nil {
		return nil, fmt.Errorf("start embedded NATS server: %w", err)
	}

	nc, err := dialFn(ctx, log, bus.Telemetry(&natsclient.Options{
		Host: sc.Host,
		Port: sc.Port,
		Auth: bus.ServerClientAuth(sc.Auth),
		Name: "osapi-nats-server",
		TLS:  selfTLS,
	}, mp))
	if err != nil {
		s.Stop()

		return nil, err
	}

	if err := bus.Setup(ctx, nc, sc.Namespace, cfg); err != nil {
		bus.Close(nc)
		s.Stop()

		return nil, fmt.Errorf("set up JetStream: %w", err)
	}
	// The audit stream did not exist when the server made the key: the
	// store had no stream.
	if madeKey && cfg.Audit.Stream != "" {
		recordKey(ctx, log, audit.NewStreamStore(log, nc,
			job.ApplyNamespaceToInfraName(sc.Namespace, cfg.Audit.Stream),
			job.ApplyNamespaceToSubjects(sc.Namespace, cfg.Audit.Subject),
		), sc.JetStream.KeyFile)
	}

	log.Info(
		"embedded NATS server running",
		slog.String("addr", net.JoinHostPort(sc.Host, strconv.Itoa(sc.Port))),
		slog.String("store_dir", sc.StoreDir),
		slog.String("namespace", sc.Namespace),
		slog.String("auth.type", sc.Auth.Type),
	)

	return &Server{
		log:            log,
		cfg:            sc,
		server:         s,
		nc:             nc,
		registryBucket: registryBucket(sc.Namespace, cfg),
	}, nil
}

// Start does nothing. New starts the server, because bus.Setup needs it to
// run first.
func (s *Server) Start() error { return nil }

// Stop stops the heartbeat and waits for its deregister, then closes the
// connection of the server and stops the server. It returns when ctx ends,
// also when a step has not finished: the process exits then.
func (s *Server) Stop(
	ctx context.Context,
) {
	if s.hbCancel != nil {
		s.hbCancel()
		s.wait(ctx, s.hbDone, "the NATS heartbeat")
	}
	bus.Close(s.nc)

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		s.server.Stop()
	}()
	s.wait(ctx, stopped, "the embedded NATS server")
}

// wait returns when done closes or ctx ends. When ctx ends first, it logs
// that what did not stop.
func (s *Server) wait(
	ctx context.Context,
	done <-chan struct{},
	what string,
) {
	select {
	case <-done:
	case <-ctx.Done():
		s.log.Warn(what + " did not stop before the deadline")
	}
}

// registryBucket is the name of the registry KV bucket of cfg in namespace,
// or "" when cfg names none.
func registryBucket(
	namespace string,
	cfg config.NATS,
) string {
	if cfg.Registry.Bucket == "" {
		return ""
	}

	return bus.RegistryKV(namespace, cfg.Registry).Bucket
}

// selfMadeOperator is the operator auth of the credentials in
// config.NATSAuthDir, which it makes when they do not exist.
func selfMadeOperator(
	ctx context.Context,
	cfg config.NATS,
) (config.NATSServerAuth, error) {
	dir := config.NATSAuthDir(cfg.Server.KeyDir)
	resolver := filepath.Join(dir, "resolver.conf")
	if _, err := hostFS.Stat(resolver); err != nil {
		if err := hostFS.MkdirAll(dir, 0o700); err != nil {
			return config.NATSServerAuth{}, fmt.Errorf("make %s: %w", dir, err)
		}
		if _, err := natsauthOperator(
			ctx,
			hostFS,
			dir,
			cfg.Server.Namespace,
			cfg,
		); err != nil {
			return config.NATSServerAuth{}, fmt.Errorf("make the operator: %w", err)
		}
	} else if _, err := hostFS.Stat(filepath.Join(dir, natsauth.AccountJWTFile)); err != nil {
		// Credentials from before the revocation of an agent's NATS user get
		// its keys and files. The other keys stay, so no agent joins again.
		if _, err := natsauthUpdateOperator(
			ctx,
			hostFS,
			dir,
			cfg.Server.Namespace,
			cfg,
		); err != nil {
			return config.NATSServerAuth{}, fmt.Errorf(
				"add the revocation to the operator: %w",
				err,
			)
		}
	}

	return config.NATSServerAuth{
		Type:         "operator",
		ResolverFile: resolver,
		CredsFile:    filepath.Join(dir, "setup.creds"),
	}, nil
}

// natsauthOperator makes the operator credentials, and
// natsauthUpdateOperator signs them again with the keys that they have.
// Tests swap them.
var (
	natsauthOperator       = natsauth.Operator
	natsauthUpdateOperator = natsauth.UpdateOperator
)

// tracerName is the tracer of the spans of the server.
const tracerName = "osapi-nats-server"

// selfMadeJetStreamKey makes a random key in nats.server.jetstream.key_file
// at the first start of the server, with mode 0640, when the file does not
// exist, and reports whether it made one. The install's directory of the key
// gives it the admin group. It makes a key only for a store with no stream:
// a new key cannot read the streams of a store, so a lost key is an error,
// and never replaced in silence. Its span names the file, never the key.
func selfMadeJetStreamKey(
	ctx context.Context,
	sc config.NATSServer,
) (made bool, err error) {
	file := sc.JetStream.KeyFile
	if file == "" {
		return false, nil
	}
	// bus.JetStreamKey reads a file that is there, or says why it cannot.
	if _, err := hostFS.Stat(file); !errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	// nats-server keeps each stream in jetstream/<account>/streams/<stream>
	// of its store.
	streams, err := hostFS.Glob(filepath.Join(sc.StoreDir, "jetstream", "*", "streams", "*"))
	if err != nil {
		return false, fmt.Errorf("read the store %s: %w", sc.StoreDir, err)
	}
	if len(streams) > 0 {
		return false, fmt.Errorf("the JetStream key file %s does not exist, and the store in %s "+
			"has streams: NATS makes a key only for a store with no stream, so that a lost key "+
			"is not replaced; put the key of the store in the file", file, sc.StoreDir)
	}
	ctx, span := opspan.Root(ctx, tracerName, "nats.jetstream_key.create",
		attribute.String("osapi.path", file))
	defer func() { _ = opspan.End(span, err) }()
	raw := make([]byte, 32)
	// It returns no error: since Go 1.24, rand.Read stops the process instead.
	_, _ = rand.Read(raw)
	key := []byte(hex.EncodeToString(raw) + "\n")
	if err := atomicfile.Write(ctx, hostFS, file, key, 0o640); err != nil {
		return false, fmt.Errorf("make the JetStream key: %w", err)
	}

	return true, nil
}

// recordKey writes to w the audit entry of the JetStream key that the
// server made in file: its name and its file, never the key. The key is
// made, so an entry that is not written is a warning in the log.
func recordKey(
	ctx context.Context,
	log *slog.Logger,
	w audit.Writer,
	file string,
) {
	e := audit.Change(ctx, audit.ActorSystem, "nats", "key.create", "jetstream",
		http.StatusOK, "file="+file)
	if err := w.Write(ctx, e); err != nil {
		log.Warn("the JetStream key that NATS made is not in the audit log",
			slog.String("path", file),
			slog.String("error", err.Error()),
		)
	}
}

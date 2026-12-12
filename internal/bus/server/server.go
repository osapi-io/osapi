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
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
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
		auth, err := selfMadeOperator(ctx, log, cfg)
		if err != nil {
			return nil, fmt.Errorf("NATS server: %w", err)
		}
		sc.Auth = auth
	}

	if err := selfMadeCert(ctx, log, sc); err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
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
	if err := selfMadeJetStreamKey(ctx, log, sc); err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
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
	// The audit stream exists now, also on the first start.
	var w audit.Writer
	if cfg.Audit.Stream != "" {
		w = audit.NewStreamStore(log, nc,
			job.ApplyNamespaceToInfraName(sc.Namespace, cfg.Audit.Stream),
			job.ApplyNamespaceToSubjects(sc.Namespace, cfg.Audit.Subject),
		)
	}
	sendPending(ctx, log, w, sc.StoreDir)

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
// config.NATSAuthDir, which it makes when they do not exist, as a first-start
// write.
func selfMadeOperator(
	ctx context.Context,
	log *slog.Logger,
	cfg config.NATS,
) (config.NATSServerAuth, error) {
	dir := config.NATSAuthDir(cfg.Server.KeyDir)
	resolver := filepath.Join(dir, "resolver.conf")
	accountJWT := filepath.Join(dir, natsauth.AccountJWTFile)
	if _, err := hostFS.Stat(resolver); err != nil {
		if err := hostFS.MkdirAll(dir, 0o700); err != nil {
			return config.NATSServerAuth{}, fmt.Errorf("make %s: %w", dir, err)
		}
		if err := firstWrite(ctx, log, cfg.Server.StoreDir, "nats.operator.create", resolver,
			"natsauth.create", dir, "type=operator",
			func(ctx context.Context) error {
				_, err := natsauthOperator(ctx, hostFS, dir, cfg.Server.Namespace, cfg)
				return err
			},
		); err != nil {
			return config.NATSServerAuth{}, fmt.Errorf("make the operator: %w", err)
		}
	} else if _, err := hostFS.Stat(accountJWT); err != nil {
		// Credentials from before the revocation of an agent's NATS user get
		// its keys and files. The other keys stay, so no agent joins again.
		if err := firstWrite(ctx, log, cfg.Server.StoreDir, "nats.operator.update", accountJWT,
			"natsauth.update", dir, "type=operator",
			func(ctx context.Context) error {
				_, err := natsauthUpdateOperator(ctx, hostFS, dir, cfg.Server.Namespace, cfg)
				return err
			},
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
// exist, as a first-start write. The install's directory of the key gives it
// the admin group. It makes a key only for a store with no stream: a new key
// cannot read the streams of a store, so a lost key is an error, and never
// replaced in silence.
func selfMadeJetStreamKey(
	ctx context.Context,
	log *slog.Logger,
	sc config.NATSServer,
) error {
	file := sc.JetStream.KeyFile
	if file == "" {
		return nil
	}
	// bus.JetStreamKey reads a file that is there, or says why it cannot.
	if _, err := hostFS.Stat(file); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// nats-server keeps each stream in jetstream/<account>/streams/<stream>
	// of its store.
	streams, err := hostFS.Glob(filepath.Join(sc.StoreDir, "jetstream", "*", "streams", "*"))
	if err != nil {
		return fmt.Errorf("read the store %s: %w", sc.StoreDir, err)
	}
	if len(streams) > 0 {
		return fmt.Errorf("the JetStream key file %s does not exist, and the store in %s "+
			"has streams: NATS makes a key only for a store with no stream, so that a lost key "+
			"is not replaced; put the key of the store in the file", file, sc.StoreDir)
	}

	return firstWrite(ctx, log, sc.StoreDir, "nats.jetstream_key.create", file,
		"key.create", "jetstream", "file="+file,
		func(ctx context.Context) error {
			raw := make([]byte, 32)
			// It returns no error: since Go 1.24, rand.Read stops the process
			// instead.
			_, _ = rand.Read(raw)
			key := []byte(hex.EncodeToString(raw) + "\n")
			if err := atomicfile.Write(ctx, hostFS, file, key, 0o640); err != nil {
				return fmt.Errorf("make the JetStream key: %w", err)
			}

			return nil
		},
	)
}

// selfMadeCert makes the self-signed certificate of the server in the tls of
// its key directory, as a first-start write, when TLS is on with no
// cert_file and the certificate does not load: the case where
// bus.ServerOptions would make it.
func selfMadeCert(
	ctx context.Context,
	log *slog.Logger,
	sc config.NATSServer,
) error {
	if !sc.TLS.Enabled || sc.TLS.CertFile != "" {
		return nil
	}
	dir := config.NATSTLSDir(sc.KeyDir)
	certFile, keyFile := config.SelfSignedFiles(dir, "nats")
	if _, err := tls.LoadX509KeyPair(certFile, keyFile); err == nil {
		return nil
	}

	return firstWrite(ctx, log, sc.StoreDir, "nats.tls_cert.create", certFile,
		"cert.create", "nats", "file="+certFile,
		func(context.Context) error {
			_, err := sc.TLS.WithSelfSigned(dir, "nats")
			return err
		},
	)
}

// pendingEntry is the audit entry of a first-start write, and the file that
// the write makes.
type pendingEntry struct {
	Path  string      `json:"path"`
	Entry audit.Entry `json:"entry"`
}

// pendingFile is where the server keeps the audit entries of its first-start
// writes, in its store directory, until the audit stream has them. A start
// that fails after a write sends them at the next start.
func pendingFile(
	storeDir string,
) string {
	return filepath.Join(storeDir, "audit.pending")
}

// firstWrite runs write, a first-start write that makes path, in the span
// name, which names path and never a key or a credential. Before the write,
// it keeps the audit entry of action on target, by actor system and user
// nats, in the pending file: a stop between the two loses no entry, and
// sendPending sends an entry only when its file is there. An entry of path
// from a start that failed is not kept two times.
func firstWrite(
	ctx context.Context,
	log *slog.Logger,
	storeDir string,
	name string,
	path string,
	action string,
	target string,
	summary string,
	write func(ctx context.Context) error,
) (err error) {
	ctx, span := opspan.Root(ctx, tracerName, name, attribute.String("osapi.path", path))
	defer func() { _ = opspan.End(span, err) }()
	file := pendingFile(storeDir)
	entries, err := readPending(log, file)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(entries, func(p pendingEntry) bool { return p.Path == path }) {
		entries = append(entries, pendingEntry{
			Path: path,
			Entry: audit.Change(
				ctx,
				audit.ActorSystem,
				"nats",
				action,
				target,
				http.StatusOK,
				summary,
			),
		})
		_ = hostFS.MkdirAll(storeDir, 0o700)
		if err := writePending(ctx, file, entries); err != nil {
			return fmt.Errorf("keep the audit entry of %s: %w", path, err)
		}
	}
	if err := write(ctx); err != nil {
		return err
	}
	log.Info("made at the first start", slog.String("action", action), slog.String("path", path))

	return nil
}

// readPending is the entries in the pending file, or none when there is no
// file. A file that does not parse goes to file.bad, with a warning: it does
// not stop the next first-start write, and a person can read it.
func readPending(
	log *slog.Logger,
	file string,
) ([]pendingEntry, error) {
	b, err := avfs.ReadFile(hostFS, file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the pending audit entries %s: %w", file, err)
	}
	var entries []pendingEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		log.Warn("the pending audit entries of NATS do not parse: they go to "+file+".bad",
			slog.String("path", file),
			slog.String("error", err.Error()))
		// A file that does not move is written over by the next entry.
		_ = hostFS.Rename(file, file+".bad")

		return nil, nil
	}

	return entries, nil
}

// writePending writes entries to the pending file.
func writePending(
	ctx context.Context,
	file string,
	entries []pendingEntry,
) error {
	// A slice of entries marshals with no error.
	b, _ := json.Marshal(entries)

	return atomicfile.Write(ctx, hostFS, file, b, 0o600)
}

// sendPending writes to w each pending entry of storeDir whose file is
// there, then removes the pending file. An entry whose write did not make
// its file is dropped. When w is nil, the server keeps no audit log, and the
// entries are dropped. When an entry is not written, the file keeps it and
// the entries after it, for the next start, and the log has a warning: an
// entry that is written is not written again.
func sendPending(
	ctx context.Context,
	log *slog.Logger,
	w audit.Writer,
	storeDir string,
) {
	file := pendingFile(storeDir)
	entries, err := readPending(log, file)
	if err != nil {
		log.Warn("the first-start writes of NATS are not in the audit log",
			slog.String("error", err.Error()))

		return
	}
	if len(entries) == 0 {
		return
	}
	if w != nil {
		ctx, span := opspan.Root(ctx, tracerName, "nats.audit.pending",
			attribute.Int("osapi.audit.count", len(entries)))
		for i, p := range entries {
			if _, err := hostFS.Stat(p.Path); err != nil {
				continue
			}
			if err := w.Write(ctx, p.Entry); err != nil {
				// A file that is not written keeps each entry: the next start
				// writes the entries before i again.
				_ = writePending(ctx, file, entries[i:])
				_ = opspan.End(span, err)
				log.Warn("a first-start write of NATS is not in the audit log yet",
					slog.String("action", p.Entry.Action),
					slog.String("path", p.Path),
					slog.String("error", err.Error()))

				return
			}
		}
		span.End()
	}
	_ = hostFS.Remove(file)
}

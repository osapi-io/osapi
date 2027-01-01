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
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	natsserver "github.com/nats-io/nats-server/v2/server"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	natsembedded "github.com/osapi-io/nats-server/pkg/server"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/storekey"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controllerkey"
	"github.com/osapi-io/osapi/internal/heartbeat"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/reconciler"
)

// hostFS is the filesystem of the host, which the package reads and
// writes.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// dialFn connects to NATS (injectable for testing).
var dialFn = bus.Dial

// Server is the embedded NATS server. It keeps one client connection to
// itself, for its heartbeat.
type Server struct {
	log *slog.Logger
	cfg config.NATSServer
	// resources are the limits of the unit of the server.
	resources config.Resources
	server    *natsembedded.Server
	nc        *natsclient.Client
	// registryBucket is the KV bucket of the registry, or "" when the config
	// names none, and stateBucket the state bucket, which gets the timeline of
	// the server, or "" for none.
	registryBucket string
	stateBucket    string
	// loops runs the loops of the server, or is nil before StartLoops, and
	// heartbeat writes its registration, or is nil for none.
	loops     *reconciler.Manager
	heartbeat *heartbeat.Heartbeat
	// follower follows the rotation of the controller's key, and certs the
	// rotation of the server's certificate, when followKey is true.
	follower  controllerkey.Follower
	followKey bool
	// taker takes the key that a controller on a different host sends, when
	// followKey is true. keyMu keeps one
	// pass of the followers or one take at a time.
	taker controllerkey.Taker
	keyMu sync.Mutex
	certs CertFollower
}

// The URL schemes of a connection to NATS, without TLS and with it.
const (
	schemeNATS = "nats"
	schemeTLS  = "tls"
)

// componentNATS is the name of the NATS server as a component of osapi.
const componentNATS = "nats"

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
	p := Pending(sc, log)
	// In operator mode with no resolver_file, the server makes the
	// operator, the account and a credential for each role at its first
	// start, as osapi nats auth operator create does (osapi-io/osapi#1413).
	if sc.Auth.Type == "operator" && sc.Auth.ResolverFile == "" {
		auth, err := selfMadeOperator(ctx, p, cfg)
		if err != nil {
			return nil, fmt.Errorf("NATS server: %w", err)
		}
		sc.Auth = auth
	}

	if err := selfMadeCert(ctx, p, sc); err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
	}
	opts, err := bus.ServerOptions(
		sc.Host, sc.Port, sc.StoreDir, sc.Auth, sc.TLS, sc.KeyDir, sc.Name,
	)
	if err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
	}
	if err := bus.ApplyRoles(opts, sc.Auth, sc.Namespace, cfg); err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
	}
	// The server's own connection trusts its own certificate.
	selfTLS := config.SelfClient(opts.TLSConfig)
	if err := rotated(log, sc); err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
	}
	if err := selfMadeJetStreamKey(ctx, p, sc); err != nil {
		return nil, fmt.Errorf("NATS server: %w", err)
	}
	opts.JetStreamKey, err = bus.JetStreamKey(sc.JetStream)
	if err != nil {
		return nil, err
	}
	withCaps(opts, sc)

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

	scheme := schemeNATS
	if selfTLS != nil {
		scheme = schemeTLS
	}
	nc, err := dialFn(ctx, log, bus.Telemetry(&natsclient.Options{
		URLs: []string{scheme + "://" + net.JoinHostPort(sc.Host, strconv.Itoa(sc.Port))},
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
	p.Send(ctx, w)

	log.Info(
		"embedded NATS server running",
		slog.String("addr", net.JoinHostPort(sc.Host, strconv.Itoa(sc.Port))),
		slog.String("store_dir", sc.StoreDir),
		slog.String("namespace", sc.Namespace),
		slog.String("auth.type", sc.Auth.Type),
	)

	follower, keys, followKey := keyFollower(log, sc, cfg, nc, w)
	var certs CertFollower
	var taker controllerkey.Taker
	if followKey {
		taker = controllerkey.Taker{
			Log: log, Follower: follower, Namespace: sc.Namespace,
			UsedFile: filepath.Join(sc.KeyDir, "controller-key.used"),
		}
		// In operator mode the server's resolver holds the JWT of each
		// account; out of it the server has none, and takes no key.
		if opts.AccountResolver != nil {
			taker.Accounts = opts.AccountResolver
		}
		certs = CertFollower{
			Log: log, KV: nc, Bucket: bus.StateKV(sc.Namespace, cfg.State).Bucket,
			Verify: keys.VerifyWithGrace, TLS: sc.TLS,
			Dir: config.NATSTLSDir(sc.KeyDir), URL: sc.URL, Pending: p, Audit: w,
		}
	}

	return &Server{
		log:            log,
		cfg:            sc,
		resources:      cfg.Resources,
		server:         s,
		nc:             nc,
		registryBucket: registryBucket(sc.Namespace, cfg),
		stateBucket:    stateBucket(sc.Namespace, cfg),
		follower:       follower,
		followKey:      followKey,
		certs:          certs,
		taker:          taker,
	}, nil
}

// Start does nothing. New starts the server, because bus.Setup needs it to
// run first.
func (s *Server) Start() error { return nil }

// Stop stops the loops and deletes the registration of the server, then closes
// the connection of the server and stops the server. It returns when ctx ends,
// also when a step has not finished: the process exits then.
func (s *Server) Stop(
	ctx context.Context,
) {
	if s.loops != nil {
		s.loops.Stop(ctx)
	}
	// No loop writes the registration again after its delete.
	if s.heartbeat != nil {
		s.heartbeat.Deregister(ctx)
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

	return job.ApplyNamespaceToInfraName(namespace, cfg.Registry.Bucket)
}

// stateBucket is the state bucket of the config, or "" when it names none.
func stateBucket(
	namespace string,
	cfg config.NATS,
) string {
	if cfg.State.Bucket == "" {
		return ""
	}

	return bus.StateKV(namespace, cfg.State).Bucket
}

// selfMadeOperator is the operator auth of the credentials in
// config.NATSAuthDir, which it makes when they do not exist, as a first-start
// write of p. It signs them again with their keys when the account has no
// JWT, or when natsauth.Current finds that the templates of its scoped
// signing keys, or the users of its credentials files, are not the ones of
// this version.
func selfMadeOperator(
	ctx context.Context,
	p audit.Pending,
	cfg config.NATS,
) (config.NATSServerAuth, error) {
	dir := config.NATSAuthDir(cfg.Server.KeyDir)
	resolver := filepath.Join(dir, "resolver.conf")
	accountJWT := filepath.Join(dir, natsauth.AccountJWTFile)
	if _, err := hostFS.Stat(resolver); err != nil {
		if err := hostFS.MkdirAll(dir, 0o700); err != nil {
			return config.NATSServerAuth{}, fmt.Errorf("make %s: %w", dir, err)
		}
		if err := p.Make(ctx, "nats.operator.create", resolver,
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
		if err := p.Make(ctx, "nats.operator.update", accountJWT,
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
	} else if !natsauth.Current(hostFS, dir, cfg.Server.Namespace, cfg) {
		// The templates of the scoped signing keys or the users of the
		// credentials files changed, such as in an upgrade: the account is
		// signed again with the keys that it has, so each agent keeps its
		// user. The entry names the fingerprint of
		// the new account JWT, so a stop between the write and the mark
		// still sends it at the next start.
		if err := resign(ctx, p, dir, accountJWT, cfg); err != nil {
			return config.NATSServerAuth{}, fmt.Errorf(
				"sign the operator again with the templates of this version: %w",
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

// resign signs the operator credentials in dir again with their keys, in
// memory, and writes them as a write of p whose fingerprint is of the new
// account JWT at accountJWT.
func resign(
	ctx context.Context,
	p audit.Pending,
	dir string,
	accountJWT string,
	cfg config.NATS,
) error {
	signed, err := natsauthSignUpdate(hostFS, dir, cfg.Server.Namespace, cfg)
	if err != nil {
		return err
	}

	return p.Rewrite(ctx, "nats.operator.update", accountJWT,
		audit.Fingerprint(signed.AccountJWT()), "natsauth.update", dir, "type=operator templates",
		func(ctx context.Context) error {
			if _, err := signed.Write(ctx, hostFS, dir); err != nil {
				return err
			}
			resigned()

			return nil
		},
	)
}

// resigned runs after resign wrote the files, before the entry of the write
// is marked. Tests stop there.
var resigned = func() {}

// natsauthSignUpdate signs the operator credentials again in memory. Tests
// swap it.
var natsauthSignUpdate = natsauth.SignUpdate

// natsauthOperator makes the operator credentials, and
// natsauthUpdateOperator signs them again with the keys that they have.
// Tests swap them.
var (
	natsauthOperator       = natsauth.Operator
	natsauthUpdateOperator = natsauth.UpdateOperator
)

// Pending is the audit entries of the server of sc that wait for its audit
// log, such as of its first-start writes: in its store_dir, by the user
// nats. The metrics server of NATS makes its certificate through it too.
func Pending(
	sc config.NATSServer,
	log *slog.Logger,
) audit.Pending {
	return audit.Pending{Dir: sc.StoreDir, User: componentNATS, Log: log}
}

// rotated checks the record that a rotation of the JetStream key leaves in
// store_dir, before a key is made or read: a store that the rotation moved
// aside does not start with a key that is not its own. A rotation that left
// rotate/ with the new store complete is a warning.
func rotated(
	log *slog.Logger,
	sc config.NATSServer,
) error {
	key := ""
	if sc.JetStream.KeyFile != "" {
		// A key that cannot be read is the error of bus.JetStreamKey.
		if b, err := hostFS.ReadFile(sc.JetStream.KeyFile); err == nil {
			key = string(b)
		}
	}
	left, err := storekey.Check(hostFS, sc.StoreDir, key)
	if left {
		log.Warn("a rotation of the JetStream key did not remove its directory: remove it",
			slog.String("path", filepath.Join(sc.StoreDir, storekey.RotateDir)))
	}

	return err
}

// selfMadeJetStreamKey makes a random key in nats.server.jetstream.key_file
// at the first start of the server, with mode 0640, when the file does not
// exist, as a first-start write. The install's directory of the key gives it
// the admin group. It makes a key only for a store with no stream: a new key
// cannot read the streams of a store, so a lost key is an error, and never
// replaced in silence.
func selfMadeJetStreamKey(
	ctx context.Context,
	p audit.Pending,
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

	return p.Make(ctx, "nats.jetstream_key.create", file,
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
// its key directory, as a write of p, when bus.ServerOptions
// would make it. It first finishes a switch to the next certificate that
// stopped between its two renames: else the pair that does not load reads
// as no certificate, and a new one that no agent trusts replaces it.
func selfMadeCert(
	ctx context.Context,
	p audit.Pending,
	sc config.NATSServer,
) error {
	dir := config.NATSTLSDir(sc.KeyDir)
	if err := finishSwitch(dir); err != nil {
		return err
	}
	if !sc.TLS.NeedsSelfSigned(dir, "nats", false) {
		return nil
	}
	certFile, _ := config.SelfSignedFiles(dir, "nats")

	return p.Make(ctx, "nats.tls_cert.create", certFile,
		"cert.create", "nats", "file="+certFile,
		func(context.Context) error {
			_, err := sc.TLS.WithSelfSigned(dir, "nats", sc.URL)
			return err
		},
	)
}

// withCaps sets the caps of sc on opts (ADR 0050): the memory that the server
// keeps for each slow connection, and the bytes of the store on the disk. 0
// leaves the store to NATS: 75 percent of the free disk of store_dir.
func withCaps(
	opts *natsserver.Options,
	sc config.NATSServer,
) {
	opts.MaxPending = int64(sc.MaxPending)
	opts.JetStreamMaxStore = int64(sc.JetStream.MaxFileStore)
}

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

package server_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/natsauth"
)

type ServerPublicTestSuite struct {
	suite.Suite
}

func TestServerPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(ServerPublicTestSuite))
}

// freePort returns a port that nothing listens on now.
func freePort(
	t *testing.T,
) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = l.Close() }()

	return l.Addr().(*net.TCPAddr).Port
}

// serverNATS is a config for an embedded server on a free port, with each
// stream and bucket named.
func serverNATS(
	t *testing.T,
) config.NATS {
	return config.NATS{
		Server: config.NATSServer{
			Host:      "127.0.0.1",
			Port:      freePort(t),
			StoreDir:  t.TempDir(),
			Namespace: "test",
			Auth:      config.NATSServerAuth{Type: "none"},
		},
		Stream: config.NATSStream{
			Name:     "JOBS",
			Subjects: "jobs.>",
			MaxAge:   "1h",
			Storage:  "memory",
			Replicas: 1,
		},
		KV:        config.NATSKV{Bucket: "job-queue"},
		DLQ:       config.NATSDLQ{MaxAge: "24h", Storage: "memory", Replicas: 1},
		Audit:     config.NATSAudit{Stream: "AUDIT", Subject: "audit"},
		Registry:  config.NATSRegistry{Bucket: "agent-registry"},
		Facts:     config.NATSFacts{Bucket: "agent-facts"},
		State:     config.NATSState{Bucket: "agent-state"},
		Objects:   config.NATSObjects{Bucket: "file-objects"},
		FileState: config.NATSFileState{Bucket: "file-state"},
	}
}

// newResult is what a row of TestNew checks: the server and the error of
// New, the config and the directory of the row, and the log of the server.
type newResult struct {
	srv *server.Server
	err error
	cfg config.NATS
	dir string
	log *lockedBuffer
}

// operatorNATS is serverNATS in operator mode, with its keys in dir.
func operatorNATS(
	t *testing.T,
	dir string,
) config.NATS {
	c := serverNATS(t)
	c.Server.Auth = config.NATSServerAuth{Type: "operator"}
	c.Server.KeyDir = dir

	return c
}

// operatorFromBefore writes the operator credentials of a server with its
// keys in dir, as a server made them before the revocation of an agent's
// NATS user: with no account JWT, signing keys or system creds.
func (s *ServerPublicTestSuite) operatorFromBefore(
	dir string,
) {
	c := operatorNATS(s.T(), dir)
	auth := config.NATSAuthDir(dir)
	s.Require().NoError(os.MkdirAll(auth, 0o700))
	_, err := natsauth.Operator(context.Background(), osfs.New(), auth, c.Server.Namespace, c)
	s.Require().NoError(err)
	for _, f := range []string{
		natsauth.AccountJWTFile, natsauth.OperatorSigningKeyFile,
		natsauth.SystemSigningKeyFile, natsauth.SystemCredsFile,
	} {
		s.Require().NoError(os.Remove(filepath.Join(auth, f)))
	}
}

// jsKey writes a JetStream key in dir, and returns its path.
func (s *ServerPublicTestSuite) jsKey(
	dir string,
	name string,
	key string,
) string {
	path := filepath.Join(dir, name)
	s.Require().NoError(os.WriteFile(path, []byte(key+"\n"), 0o600))

	return path
}

// encrypted is fileNATS with its store in dir, and the JetStream key in
// keyFile, or no key when keyFile is "".
func encrypted(
	t *testing.T,
	dir string,
	keyFile string,
) config.NATS {
	c := fileNATS(t, filepath.Join(dir, "store"))
	c.Server.JetStream = config.NATSServerJetStream{KeyFile: keyFile}

	return c
}

// The two JetStream keys of the encryption rows.
const (
	jsKeyGood  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	jsKeyWrong = "cccccccccccccccccccccccccccccccc"
)

func (s *ServerPublicTestSuite) TearDownSubTest() {
	server.ResetDialFn()
	server.ResetNatsauthOperator()
	server.ResetNatsauthUpdateOperator()
}

func (s *ServerPublicTestSuite) TestNew() {
	// accountKey is the key of the account in the credentials of a row that
	// writes them before New, so that the row can compare it after.
	var accountKey []byte
	failingOperator := func(err error) func(
		context.Context, avfs.VFS, string, string, config.NATS,
	) (natsauth.Result, error) {
		return func(
			context.Context, avfs.VFS, string, string, config.NATS,
		) (natsauth.Result, error) {
			return natsauth.Result{}, err
		}
	}
	started := func(r newResult) {
		s.Require().NoError(r.err)
		s.Require().NoError(r.srv.Start())
	}

	tests := []struct {
		name string
		// before runs before New, with the directory of the row, such as
		// a server that leaves its store there.
		before         func(dir string)
		cfg            func(dir string) config.NATS
		level          slog.Level
		dial           func(context.Context, *slog.Logger, *natsclient.Options) (*natsclient.Client, error)
		operator       func(context.Context, avfs.VFS, string, string, config.NATS) (natsauth.Result, error)
		updateOperator func(context.Context, avfs.VFS, string, string, config.NATS) (natsauth.Result, error)
		validateFunc   func(r newResult)
	}{
		{
			name:         "when the server starts makes the streams and buckets",
			cfg:          func(string) config.NATS { return serverNATS(s.T()) },
			validateFunc: started,
		},
		{
			name: "when the auth is not valid returns the error",
			cfg: func(string) config.NATS {
				c := serverNATS(s.T())
				c.Server.Auth = config.NATSServerAuth{
					Type: "operator", ResolverFile: "/no/such/resolver.conf",
				}
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "NATS server: ")
				s.Nil(r.srv)
			},
		},
		{
			name: "when operator mode has no resolver_file, it makes the operator at its first start",
			cfg: func(dir string) config.NATS {
				return operatorNATS(s.T(), dir)
			},
			validateFunc: started,
		},
		{
			name: "when the key directory is a file, the operator cannot be made",
			cfg: func(dir string) config.NATS {
				blocked := filepath.Join(dir, "file")
				s.Require().NoError(os.WriteFile(blocked, nil, 0o600))
				return operatorNATS(s.T(), blocked)
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "NATS server: make")
				s.Nil(r.srv)
			},
		},
		{
			name: "when the operator cannot be made, the server does not start",
			cfg: func(dir string) config.NATS {
				return operatorNATS(s.T(), dir)
			},
			operator: failingOperator(errors.New("no entropy")),
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "make the operator: no entropy")
				s.Nil(r.srv)
			},
		},
		{
			name: "when the credentials are from before a revocation, they get its files with the same keys",
			before: func(dir string) {
				s.operatorFromBefore(dir)
				var err error
				accountKey, err = os.ReadFile(
					filepath.Join(config.NATSAuthDir(dir), "account.nk"),
				)
				s.Require().NoError(err)
			},
			cfg: func(dir string) config.NATS {
				return operatorNATS(s.T(), dir)
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				auth := config.NATSAuthDir(r.dir)
				s.FileExists(filepath.Join(auth, natsauth.AccountJWTFile))
				s.FileExists(filepath.Join(auth, natsauth.SystemCredsFile))
				after, err := os.ReadFile(filepath.Join(auth, "account.nk"))
				s.Require().NoError(err)
				s.Equal(accountKey, after)
			},
		},
		{
			name:   "when the credentials from before a revocation cannot be updated returns the error",
			before: s.operatorFromBefore,
			cfg: func(dir string) config.NATS {
				return operatorNATS(s.T(), dir)
			},
			updateOperator: failingOperator(errors.New("read only")),
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "add the revocation to the operator: read only")
				s.Nil(r.srv)
			},
		},
		{
			name: "when a user has a role that osapi does not have returns the error",
			cfg: func(string) config.NATS {
				c := serverNATS(s.T())
				c.Server.Auth = config.NATSServerAuth{
					Type:  "user_pass",
					Users: []config.NATSServerUser{{Username: "x", Password: "p", Role: "admin"}},
				}
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "NATS server: user x: no such role")
				s.Nil(r.srv)
			},
		},
		{
			name: "when TLS is on with no certificate, it makes nats.crt in key_dir and serves it",
			cfg: func(dir string) config.NATS {
				c := serverNATS(s.T())
				c.Server.TLS = config.ServerTLS{Enabled: true}
				c.Server.KeyDir = dir
				return c
			},
			validateFunc: started,
		},
		{
			name: "when TLS is on and key_dir cannot hold a certificate returns the error",
			cfg: func(dir string) config.NATS {
				c := serverNATS(s.T())
				blocked := filepath.Join(dir, "file")
				s.Require().NoError(os.WriteFile(blocked, nil, 0o600))
				c.Server.TLS = config.ServerTLS{Enabled: true}
				c.Server.KeyDir = filepath.Join(blocked, "pki")
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "make the key directory")
				s.Nil(r.srv)
			},
		},
		{
			name: "when TLS is on with a certificate, it sets itself up over TLS",
			cfg: func(string) config.NATS {
				c := serverNATS(s.T())
				cert, key := writeCert(s.T())
				c.Server.TLS = config.ServerTLS{Enabled: true, CertFile: cert, KeyFile: key}
				return c
			},
			validateFunc: started,
		},
		{
			name: "when TLS is on, a client that trusts the certificate connects",
			cfg: func(string) config.NATS {
				c := serverNATS(s.T())
				cert, key := writeCert(s.T())
				c.Server.TLS = config.ServerTLS{Enabled: true, CertFile: cert, KeyFile: key}
				return c
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				opts, err := bus.ConnectionOptions(config.NATSConnection{
					Host: "127.0.0.1",
					Port: r.cfg.Server.Port,
					Auth: config.NATSAuth{Type: "none"},
					TLS:  config.ClientTLS{Enabled: true, CAFile: r.cfg.Server.TLS.CertFile},
				}, "test")
				s.Require().NoError(err)
				nc, err := bus.Dial(context.Background(), slog.Default(), opts)
				s.Require().NoError(err)
				bus.Close(nc)
			},
		},
		{
			name: "when TLS is on, a client in plain text is refused",
			cfg: func(string) config.NATS {
				c := serverNATS(s.T())
				cert, key := writeCert(s.T())
				c.Server.TLS = config.ServerTLS{Enabled: true, CertFile: cert, KeyFile: key}
				return c
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				opts, err := bus.ConnectionOptions(config.NATSConnection{
					Host: "127.0.0.1",
					Port: r.cfg.Server.Port,
					Auth: config.NATSAuth{Type: "none"},
				}, "test")
				s.Require().NoError(err)
				_, err = bus.Dial(context.Background(), slog.Default(), opts)
				s.Error(err)
			},
		},
		{
			name: "when the port is in use returns the error",
			cfg: func(string) config.NATS {
				c := serverNATS(s.T())
				l, err := net.Listen("tcp", "127.0.0.1:0")
				s.Require().NoError(err)
				s.T().Cleanup(func() { _ = l.Close() })
				c.Server.Port = l.Addr().(*net.TCPAddr).Port
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "start embedded NATS server: ")
				s.Nil(r.srv)
			},
		},
		{
			name: "when the connection fails stops the server and returns the error",
			cfg:  func(string) config.NATS { return serverNATS(s.T()) },
			dial: func(context.Context, *slog.Logger, *natsclient.Options) (*natsclient.Client, error) {
				return nil, errors.New("connect to NATS: refused")
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "connect to NATS: refused")
				s.Nil(r.srv)
			},
		},
		{
			name: "when the key file cannot be read returns the error",
			cfg: func(dir string) config.NATS {
				c := serverNATS(s.T())
				c.Server.JetStream.KeyFile = filepath.Join(dir, "missing.key")
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "read the JetStream key")
				s.Nil(r.srv)
			},
		},
		{
			name: "when the setup fails stops the server and returns the error",
			cfg: func(string) config.NATS {
				c := serverNATS(s.T())
				c.Stream.Name = "bad name"
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "set up JetStream: ")
				s.Nil(r.srv)
			},
		},
		{
			name: "when there is no JetStream key, the store has the plain value",
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, "")
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				s.Equal("PLAIN-MARK-1", kvPutGet(s.T(), r.cfg, "plain", "PLAIN-MARK-1"))
				r.srv.Stop(context.Background())
				s.True(storeHas(s.T(), r.cfg.Server.StoreDir, "PLAIN-MARK-1"))
			},
		},
		{
			name: "when a key is set on a plain store, the store is encrypted and stays readable",
			before: func(dir string) {
				_, err := putAndGet(s.T(), encrypted(s.T(), dir, ""), "plain", "PLAIN-MARK-1")
				s.Require().NoError(err)
			},
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, s.jsKey(dir, "js.key", jsKeyGood))
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				s.Equal("PLAIN-MARK-1", kvPutGet(s.T(), r.cfg, "plain", ""))
				s.Equal("SECRET-MARK-2", kvPutGet(s.T(), r.cfg, "secret", "SECRET-MARK-2"))
				r.srv.Stop(context.Background())
				s.False(storeHas(s.T(), r.cfg.Server.StoreDir, "PLAIN-MARK-1"))
				s.False(storeHas(s.T(), r.cfg.Server.StoreDir, "SECRET-MARK-2"))
			},
		},
		{
			name: "when the key of an encrypted store is wrong, the server does not start",
			before: func(dir string) {
				c := encrypted(s.T(), dir, s.jsKey(dir, "js.key", jsKeyGood))
				_, err := putAndGet(s.T(), c, "secret", "SECRET-MARK-2")
				s.Require().NoError(err)
			},
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, s.jsKey(dir, "wrong.key", jsKeyWrong))
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "set up JetStream: ")
			},
		},
		{
			name: "when an encrypted store has no key, the server does not start",
			before: func(dir string) {
				c := encrypted(s.T(), dir, s.jsKey(dir, "js.key", jsKeyGood))
				_, err := putAndGet(s.T(), c, "secret", "SECRET-MARK-2")
				s.Require().NoError(err)
			},
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, "")
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "set up JetStream: ")
			},
		},
		{
			name: "when an encrypted store starts again with its key, it is readable",
			before: func(dir string) {
				c := encrypted(s.T(), dir, s.jsKey(dir, "js.key", jsKeyGood))
				_, err := putAndGet(s.T(), c, "secret", "SECRET-MARK-2")
				s.Require().NoError(err)
			},
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, filepath.Join(dir, "js.key"))
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				s.Equal("SECRET-MARK-2", kvPutGet(s.T(), r.cfg, "secret", ""))
			},
		},
		{
			// The server's own debug lines, such as the one of each client
			// connection, reach the log when osapi logs at debug.
			name:  "when osapi logs at debug, the server logs its debug lines",
			cfg:   func(string) config.NATS { return serverNATS(s.T()) },
			level: slog.LevelDebug,
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				s.Eventually(func() bool {
					return strings.Contains(r.log.String(), "Client connection created")
				}, 5*time.Second, 10*time.Millisecond)
			},
		},
		{
			name:  "when osapi logs at info, the server logs no debug line",
			cfg:   func(string) config.NATS { return serverNATS(s.T()) },
			level: slog.LevelInfo,
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				r.srv.Stop(context.Background())
				s.NotContains(r.log.String(), "Client connection created")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir := s.T().TempDir()
			if tc.before != nil {
				tc.before(dir)
			}
			if tc.dial != nil {
				server.SetDialFn(tc.dial)
			}
			if tc.operator != nil {
				server.SetNatsauthOperator(tc.operator)
			}
			if tc.updateOperator != nil {
				server.SetNatsauthUpdateOperator(tc.updateOperator)
			}
			cfg := tc.cfg(dir)
			// The server's goroutines write the log while the test reads
			// it, also as their connections close after Stop.
			var buf lockedBuffer
			log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: tc.level}))

			srv, err := server.New(context.Background(), log, cfg, nil)
			s.T().Cleanup(func() { stop(srv) })
			tc.validateFunc(newResult{srv: srv, err: err, cfg: cfg, dir: dir, log: &buf})
		})
	}
}

func (s *ServerPublicTestSuite) TestStop() {
	tests := []struct {
		name         string
		heartbeat    bool
		validateFunc func(logs string)
	}{
		{
			name:      "when a heartbeat runs it deregisters before the connection closes",
			heartbeat: true,
			validateFunc: func(logs string) {
				s.Contains(logs, "component deregistered")
				s.NotContains(logs, "failed to deregister component")
			},
		},
		{
			name: "when no heartbeat runs it stops the server",
			validateFunc: func(logs string) {
				s.NotContains(logs, "deregister")
				s.NotContains(logs, "did not stop before the deadline")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var buf lockedBuffer
			log := slog.New(slog.NewTextHandler(&buf, nil))
			cfg := serverNATS(s.T())
			srv, err := server.New(context.Background(), log, cfg, sdkmetric.NewMeterProvider())
			s.Require().NoError(err)
			if tt.heartbeat {
				srv.StartHeartbeat(
					context.Background(),
					"v1.2.3-test",
					config.ProcessConditions{},
					&cryptoreport.Report{Go: "go1.27.3"},
				)
				s.Eventually(func() bool {
					return strings.Contains(buf.String(), "registered in component registry")
				}, 5*time.Second, 20*time.Millisecond)
			}

			srv.Stop(context.Background())

			tt.validateFunc(buf.String())
		})
	}
}

func (s *ServerPublicTestSuite) TestWait() {
	closed := make(chan struct{})
	close(closed)
	expired, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name         string
		ctx          context.Context
		done         <-chan struct{}
		validateFunc func(logs string)
	}{
		{
			name: "when done closes it returns with no log",
			ctx:  context.Background(),
			done: closed,
			validateFunc: func(logs string) {
				s.Empty(logs)
			},
		},
		{
			name: "when ctx ends first it logs what did not stop",
			ctx:  expired,
			done: make(chan struct{}),
			validateFunc: func(logs string) {
				s.Contains(logs, "the part did not stop before the deadline")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var buf lockedBuffer
			server.ExportWait(tt.ctx, slog.New(slog.NewTextHandler(&buf, nil)), tt.done, "the part")

			tt.validateFunc(buf.String())
		})
	}
}

// stop stops srv, when New made one. Stop can run more than once.
func stop(
	srv *server.Server,
) {
	if srv != nil {
		srv.Stop(context.Background())
	}
}

// kvPutGet writes value to key in the registry bucket of the running server
// of cfg, when value is not "", then reads key back.
func kvPutGet(
	t *testing.T,
	cfg config.NATS,
	key string,
	value string,
) string {
	nc, err := bus.Dial(context.Background(), slog.Default(), &natsclient.Options{
		Host: cfg.Server.Host,
		Port: cfg.Server.Port,
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
		Name: "test",
	})
	require.NoError(t, err)
	defer nc.Close()
	bucket := bus.RegistryKV(cfg.Server.Namespace, cfg.Registry).Bucket
	if value != "" {
		_, err = nc.KVPut(context.Background(), bucket, key, []byte(value))
		require.NoError(t, err)
	}
	entry, err := nc.KVGet(context.Background(), bucket, key)
	require.NoError(t, err)

	return string(entry.Value())
}

// startServer runs an embedded server for one test.
func startServer(
	t *testing.T,
	cfg config.NATS,
) *server.Server {
	srv, err := server.New(context.Background(), slog.Default(), cfg, sdkmetric.NewMeterProvider())
	require.NoError(t, err)
	t.Cleanup(func() { srv.Stop(context.Background()) })

	return srv
}

// registryKeys returns a function that lists the keys in the registry bucket.
func registryKeys(
	t *testing.T,
	cfg config.NATS,
) func() []string {
	nc, err := bus.Dial(context.Background(), slog.Default(), &natsclient.Options{
		Host: cfg.Server.Host,
		Port: cfg.Server.Port,
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
		Name: "test",
	})
	require.NoError(t, err)
	t.Cleanup(nc.Close)
	bucket := bus.RegistryKV(cfg.Server.Namespace, cfg.Registry).Bucket

	return func() []string {
		keys, _ := nc.KVKeys(context.Background(), bucket)
		return keys
	}
}

// registryVersion is the version in the registration under key.
func registryVersion(
	t *testing.T,
	cfg config.NATS,
	key string,
) string {
	nc, err := bus.Dial(context.Background(), slog.Default(), &natsclient.Options{
		Host: cfg.Server.Host,
		Port: cfg.Server.Port,
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
		Name: "test",
	})
	require.NoError(t, err)
	defer nc.Close()
	entry, err := nc.KVGet(
		context.Background(),
		bus.RegistryKV(cfg.Server.Namespace, cfg.Registry).Bucket,
		key,
	)
	require.NoError(t, err)
	var reg struct {
		Version string `json:"version"`
	}
	require.NoError(t, json.Unmarshal(entry.Value(), &reg))

	return reg.Version
}

// fileNATS is serverNATS with each stream and bucket in file storage, in
// storeDir, so that the key applies to them.
func fileNATS(
	t *testing.T,
	storeDir string,
) config.NATS {
	c := serverNATS(t)
	c.Server.StoreDir = storeDir
	c.Stream.Storage = "file"
	c.DLQ.Storage = "file"

	return c
}

// putAndGet runs a server with cfg, writes value to key in its registry
// bucket when value is not "", then reads key back. The server stops at the
// end.
func putAndGet(
	t *testing.T,
	cfg config.NATS,
	key string,
	value string,
) (string, error) {
	srv, err := server.New(context.Background(), slog.Default(), cfg, nil)
	if err != nil {
		return "", err
	}
	defer srv.Stop(context.Background())

	return kvPutGet(t, cfg, key, value), nil
}

// storeHas reports whether a file under dir has text in it.
func storeHas(
	t *testing.T,
	dir string,
	text string,
) bool {
	found := false
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), text) {
			found = true
		}

		return nil
	})
	require.NoError(t, err)

	return found
}

// lockedBuffer is a bytes.Buffer that the server's goroutines and the test
// can use at the same time.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(
	p []byte,
) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// writeCert writes a self-signed certificate for localhost and its key, and
// returns their paths.
func writeCert(
	t *testing.T,
) (string, string) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
			x509.ExtKeyUsageClientAuth,
		},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, _ := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	dir := t.TempDir()
	cert, keyFile := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	if err := os.WriteFile(
		cert,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		keyFile,
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	return cert, keyFile
}

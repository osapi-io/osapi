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
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/jwt/v2"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/bus/storekey"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/natsfollow"
)

type ServerPublicTestSuite struct {
	suite.Suite
}

func TestServerPublicTestSuite(t *testing.T) {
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
			// The rule min_duration of the key refuses an empty resync.
			Reconcilers: config.Reconcilers{Resync: "1h"},
		},
		Stream: config.NATSStream{
			Name:     "JOBS",
			Subjects: "jobs.>",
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
// New, the config and the directory of the row, the log of the server, and
// the spans that New ended.
type newResult struct {
	srv   *server.Server
	err   error
	cfg   config.NATS
	dir   string
	log   *lockedBuffer
	spans *tracetest.SpanRecorder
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

// stopAfterResign runs a start of the server of cfg that stops after it
// signed its operator again, before it marks the audit entry of the write,
// as a crash stops it there.
func (s *ServerPublicTestSuite) stopAfterResign(
	cfg config.NATS,
) {
	stop := errors.New("stop")
	server.SetResigned(func() { panic(stop) })
	defer server.ResetResigned()
	defer func() { s.Equal(stop, recover()) }()
	_, err := server.New(context.Background(), slog.New(slog.DiscardHandler), cfg, nil)
	s.Require().NoError(err)
}

// operatorWithOldInbox writes the operator credentials of a server with its
// keys in dir, as an older version made them: the template of the agents'
// signing key gives them the inbox of nats.go.
func (s *ServerPublicTestSuite) operatorWithOldInbox(
	dir string,
) {
	c := operatorNATS(s.T(), dir)
	auth := config.NATSAuthDir(dir)
	s.Require().NoError(os.MkdirAll(auth, 0o700))
	_, err := natsauth.Operator(context.Background(), osfs.New(), auth, c.Server.Namespace, c)
	s.Require().NoError(err)
	path := filepath.Join(auth, natsauth.AccountJWTFile)
	ac, err := jwt.DecodeAccountClaims(fileText(s.T(), path))
	s.Require().NoError(err)
	for _, scope := range ac.SigningKeys {
		if us, ok := scope.(*jwt.UserScope); ok && us.Role == string(bus.RoleAgent) {
			us.Template.Sub.Allow = jwt.StringList{"_INBOX.>"}
		}
	}
	operator, err := nkeys.FromSeed([]byte(fileText(s.T(), filepath.Join(auth, "operator.nk"))))
	s.Require().NoError(err)
	token, err := ac.Encode(operator)
	s.Require().NoError(err)
	s.Require().NoError(os.WriteFile(path, []byte(token), 0o600))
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
	server.ResetNatsauthSignUpdate()
	server.ResetResigned()
	server.ResetNewManagerFn()
}

func (s *ServerPublicTestSuite) TestWithCaps() {
	tests := []struct {
		name         string
		sc           config.NATSServer
		validateFunc func(opts *natsserver.Options)
	}{
		{
			name: "when the config caps the pending bytes and the store, the server has the caps",
			sc: config.NATSServer{
				MaxPending: 16 << 20, JetStream: config.NATSServerJetStream{MaxFileStore: 2 << 30},
			},
			validateFunc: func(opts *natsserver.Options) {
				s.Equal(int64(16<<20), opts.MaxPending)
				s.Equal(int64(2<<30), opts.JetStreamMaxStore)
			},
		},
		{
			name: "when the store has no cap, NATS sizes it",
			sc:   config.NATSServer{MaxPending: 64 << 20},
			validateFunc: func(opts *natsserver.Options) {
				s.Zero(opts.JetStreamMaxStore)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			opts := &natsserver.Options{}
			server.ExportWithCaps(opts, tc.sc)
			tc.validateFunc(opts)
		})
	}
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
	// busy holds the port of a row where the server cannot listen.
	var busy net.Listener
	// before is the certificate that a start before made, and certBefore
	// its content.
	var before, certBefore string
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
		signUpdate     func(avfs.VFS, string, string, config.NATS) (natsauth.Signed, error)
		// stopAfterResign stops a first start after it signed the operator
		// again and before the mark of its audit entry, as at a crash. The
		// row checks the start after it.
		stopAfterResign bool
		validateFunc    func(r newResult)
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
			name: "when operator mode has no resolver_file, it makes the operator at its first start and audits it",
			cfg: func(dir string) config.NATS {
				return operatorNATS(s.T(), dir)
			},
			validateFunc: func(r newResult) {
				started(r)
				auth := config.NATSAuthDir(r.dir)
				s.firstStart(r, controllerConn(r.dir), "nats.operator.create",
					"natsauth.create", auth,
					fileText(s.T(), filepath.Join(auth, "operator.nk")),
					fileText(s.T(), filepath.Join(auth, "account.nk")),
					fileText(s.T(), filepath.Join(auth, "setup.creds")),
				)
			},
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
				s.firstStart(r, controllerConn(r.dir), "nats.operator.update",
					"natsauth.update", auth, strings.TrimSpace(string(after)))
			},
		},
		{
			name: "when the templates of the account are the ones of this version, it is not signed again",
			before: func(dir string) {
				c := operatorNATS(s.T(), dir)
				auth := config.NATSAuthDir(dir)
				s.Require().NoError(os.MkdirAll(auth, 0o700))
				_, err := natsauth.Operator(
					context.Background(),
					osfs.New(),
					auth,
					c.Server.Namespace,
					c,
				)
				s.Require().NoError(err)
			},
			cfg: func(dir string) config.NATS {
				return operatorNATS(s.T(), dir)
			},
			signUpdate: func(avfs.VFS, string, string, config.NATS) (natsauth.Signed, error) {
				return natsauth.Signed{}, errors.New("signed again")
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
			},
		},
		{
			name: "when the templates of the account are from an older version, it signs them again with the same keys",
			before: func(dir string) {
				s.operatorWithOldInbox(dir)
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
				s.True(natsauth.Current(osfs.New(), auth, r.cfg.Server.Namespace, r.cfg))
				after, err := os.ReadFile(filepath.Join(auth, "account.nk"))
				s.Require().NoError(err)
				s.Equal(accountKey, after)
				s.firstStart(r, controllerConn(r.dir), "nats.operator.update",
					"natsauth.update", auth, strings.TrimSpace(string(after)))
			},
		},
		{
			name:   "when the account of an older version cannot be signed again returns the error",
			before: s.operatorWithOldInbox,
			cfg: func(dir string) config.NATS {
				return operatorNATS(s.T(), dir)
			},
			signUpdate: func(avfs.VFS, string, string, config.NATS) (natsauth.Signed, error) {
				return natsauth.Signed{}, errors.New("no keys")
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(
					r.err,
					"sign the operator again with the templates of this version: no keys",
				)
				s.Nil(r.srv)
			},
		},
		{
			name: "when the account of an older version cannot be written again returns the error",
			before: func(dir string) {
				s.operatorWithOldInbox(dir)
				auth := config.NATSAuthDir(dir)
				s.Require().NoError(os.Chmod(auth, 0o500))
				s.T().Cleanup(func() { s.NoError(os.Chmod(auth, 0o700)) })
			},
			cfg: func(dir string) config.NATS {
				return operatorNATS(s.T(), dir)
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "sign the operator again with the templates of this version")
				s.Nil(r.srv)
			},
		},
		{
			name:   "when a start stops after it signed the account again, the next start sends its audit entry",
			before: s.operatorWithOldInbox,
			cfg: func(dir string) config.NATS {
				return operatorNATS(s.T(), dir)
			},
			stopAfterResign: true,
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				auth := config.NATSAuthDir(r.dir)
				s.True(natsauth.Current(osfs.New(), auth, r.cfg.Server.Namespace, r.cfg))
				// The first start made the span. This start sends the entry
				// that it did not mark, as the account has its fingerprint.
				entries := auditEntries(s.T(), r.cfg, controllerConn(r.dir))
				s.True(slices.ContainsFunc(entries, func(e audit.Entry) bool {
					return e.Action == "natsauth.update" && e.Target == auth &&
						e.Actor == audit.ActorSystem
				}))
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
			name: "when TLS is on with no certificate, it makes nats.crt in key_dir, serves it and audits it",
			cfg: func(dir string) config.NATS {
				c := serverNATS(s.T())
				c.Server.TLS = config.ServerTLS{Enabled: true}
				c.Server.KeyDir = dir
				c.Server.URL = "tls://192.0.2.10:4222"
				return c
			},
			validateFunc: func(r newResult) {
				started(r)
				certFile, keyFile := config.SelfSignedFiles(config.NATSTLSDir(r.dir), "nats")
				s.firstStart(r,
					config.NATSConnection{TLS: config.ClientTLS{Enabled: true, CAFile: certFile}},
					"nats.tls_cert.create", "cert.create", "nats", fileText(s.T(), keyFile))
				// An agent on another host checks the certificate for the host of
				// nats.server.url, which its join string has.
				block, _ := pem.Decode([]byte(fileText(s.T(), certFile)))
				leaf, err := x509.ParseCertificate(block.Bytes)
				s.Require().NoError(err)
				s.NoError(leaf.VerifyHostname("192.0.2.10"))
				// The next certificate of a rotation names that host too.
				s.Equal("tls://192.0.2.10:4222", server.ExportCerts(r.srv).URL)
			},
		},
		{
			name: "when TLS is on and nats.crt is there from a start before, it is not made again",
			before: func(dir string) {
				c := serverNATS(s.T())
				c.Server.TLS = config.ServerTLS{Enabled: true}
				c.Server.KeyDir = dir
				stop(startServer(s.T(), c))
				before, _ = config.SelfSignedFiles(config.NATSTLSDir(dir), "nats")
				certBefore = fileText(s.T(), before)
			},
			cfg: func(dir string) config.NATS {
				c := serverNATS(s.T())
				c.Server.TLS = config.ServerTLS{Enabled: true}
				c.Server.KeyDir = dir
				return c
			},
			validateFunc: func(r newResult) {
				started(r)
				s.Equal(certBefore, fileText(s.T(), before))
				s.False(slices.ContainsFunc(r.spans.Ended(), func(sp sdktrace.ReadOnlySpan) bool {
					return sp.Name() == "nats.tls_cert.create"
				}))
			},
		},
		{
			// A switch renames the key, then the certificate. The start
			// finishes one that stopped between the two: a new certificate
			// in place of the pair that does not load would cut each agent
			// off.
			name: "when a switch stopped between its renames, the start finishes it",
			before: func(dir string) {
				tls := config.NATSTLSDir(dir)
				s.Require().NoError(os.MkdirAll(tls, 0o700))
				old, _, err := config.NewSelfSigned()
				s.Require().NoError(err)
				next, nextKey, err := config.NewSelfSigned()
				s.Require().NoError(err)
				certBefore = strings.TrimSpace(string(next))
				s.Require().NoError(os.WriteFile(filepath.Join(tls, "nats.crt"), old, 0o644))
				s.Require().NoError(os.WriteFile(filepath.Join(tls, "nats.key"), nextKey, 0o600))
				s.Require().NoError(
					os.WriteFile(filepath.Join(tls, "nats.next.crt"), next, 0o644))
			},
			cfg: func(dir string) config.NATS {
				c := serverNATS(s.T())
				c.Server.TLS = config.ServerTLS{Enabled: true}
				c.Server.KeyDir = dir
				return c
			},
			validateFunc: func(r newResult) {
				started(r)
				tls := config.NATSTLSDir(r.dir)
				s.Equal(certBefore, fileText(s.T(), filepath.Join(tls, "nats.crt")))
				s.NoFileExists(filepath.Join(tls, "nats.next.crt"))
			},
		},
		{
			name: "when a stopped switch does not finish, the start returns the error",
			before: func(dir string) {
				tls := config.NATSTLSDir(dir)
				next, nextKey, err := config.NewSelfSigned()
				s.Require().NoError(err)
				// A directory with a file in it is where nats.crt goes.
				s.Require().NoError(os.MkdirAll(filepath.Join(tls, "nats.crt", "x"), 0o700))
				s.Require().NoError(os.WriteFile(filepath.Join(tls, "nats.key"), nextKey, 0o600))
				s.Require().NoError(
					os.WriteFile(filepath.Join(tls, "nats.next.crt"), next, 0o644))
			},
			cfg: func(dir string) config.NATS {
				c := serverNATS(s.T())
				c.Server.TLS = config.ServerTLS{Enabled: true}
				c.Server.KeyDir = dir
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "finish the switch to the next certificate")
				s.Nil(r.srv)
			},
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
					URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", r.cfg.Server.Port)},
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
					URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", r.cfg.Server.Port)},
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
				c.Server.JetStream.KeyFile = dir
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "read the JetStream key")
				s.Nil(r.srv)
			},
		},
		{
			name: "when a rotation moved the store aside and key_file has the old key, the server does not start",
			before: func(dir string) {
				rot := filepath.Join(dir, "store", storekey.RotateDir)
				s.Require().NoError(os.MkdirAll(filepath.Join(rot, storekey.StreamsDir), 0o750))
				s.Require().NoError(os.WriteFile(filepath.Join(rot, storekey.KeyIDFile),
					[]byte(storekey.ID(jsKeyWrong)+"\n"), 0o640))
			},
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, s.jsKey(dir, "js.key", jsKeyGood))
			},
			validateFunc: func(r newResult) {
				s.ErrorIs(r.err, storekey.ErrUnfinished)
				s.ErrorContains(r.err, "move "+filepath.Join(r.dir, "store", "rotate", "jetstream"))
				s.Nil(r.srv)
			},
		},
		{
			name: "when a rotation left its directory and key_file has the new key, the server starts with a warning",
			before: func(dir string) {
				rot := filepath.Join(dir, "store", storekey.RotateDir)
				s.Require().NoError(os.MkdirAll(filepath.Join(rot, storekey.StreamsDir), 0o750))
				s.Require().NoError(os.WriteFile(filepath.Join(rot, storekey.KeyIDFile),
					[]byte(storekey.ID(jsKeyGood)+"\n"), 0o640))
			},
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, s.jsKey(dir, "js.key", jsKeyGood))
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				s.Contains(
					r.log.String(),
					"a rotation of the JetStream key did not remove its directory",
				)
				r.srv.Stop(context.Background())
			},
		},
		{
			name: "when the key file does not exist and the store has no stream, it makes the key and audits it",
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, filepath.Join(dir, "js.key"))
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				file := r.cfg.Server.JetStream.KeyFile
				info, err := os.Stat(file)
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o640), info.Mode().Perm())
				b, err := os.ReadFile(file)
				s.Require().NoError(err)
				key := strings.TrimSpace(string(b))
				s.Len(key, 64)
				s.Equal("SECRET-MARK-2", kvPutGet(s.T(), r.cfg, "secret", "SECRET-MARK-2"))

				s.firstStart(r, config.NATSConnection{}, "nats.jetstream_key.create",
					"key.create", "jetstream", key)
				s.NoFileExists(server.Pending(r.cfg.Server, nil).File())

				r.srv.Stop(context.Background())
				s.False(storeHas(s.T(), r.cfg.Server.StoreDir, "SECRET-MARK-2"))
			},
		},
		{
			name: "when the key file does not exist and the store has streams, the server does not start",
			before: func(dir string) {
				_, err := putAndGet(s.T(), encrypted(s.T(), dir, ""), "plain", "PLAIN-MARK-1")
				s.Require().NoError(err)
			},
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, filepath.Join(dir, "js.key"))
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "has streams")
				s.Nil(r.srv)
				s.NoFileExists(r.cfg.Server.JetStream.KeyFile)
			},
		},
		{
			name: "when the store cannot be read for streams returns the error",
			cfg: func(dir string) config.NATS {
				c := encrypted(s.T(), dir, filepath.Join(dir, "js.key"))
				c.Server.StoreDir = filepath.Join(dir, "[")
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "read the store")
				s.Nil(r.srv)
				s.NoFileExists(r.cfg.Server.JetStream.KeyFile)
			},
		},
		{
			name: "when the key cannot be written, the server does not start and the span fails",
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, filepath.Join(dir, "missing", "js.key"))
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "make the JetStream key")
				s.Nil(r.srv)
				var made sdktrace.ReadOnlySpan
				for _, sp := range r.spans.Ended() {
					if sp.Name() == "nats.jetstream_key.create" {
						made = sp
					}
				}
				s.Require().NotNil(made)
				s.Equal(codes.Error, made.Status().Code)
			},
		},
		{
			name: "when the start fails after a first-start write, the next start writes its entry",
			cfg: func(dir string) config.NATS {
				c := encrypted(s.T(), dir, filepath.Join(dir, "js.key"))
				var err error
				busy, err = net.Listen("tcp", "127.0.0.1:0")
				s.Require().NoError(err)
				c.Server.Port = busy.Addr().(*net.TCPAddr).Port
				return c
			},
			validateFunc: func(r newResult) {
				s.ErrorContains(r.err, "start embedded NATS server: ")
				key := fileText(s.T(), r.cfg.Server.JetStream.KeyFile)
				s.FileExists(server.Pending(r.cfg.Server, nil).File())
				s.Require().NoError(busy.Close())

				srv, err := server.New(context.Background(), slog.Default(), r.cfg, nil)
				s.Require().NoError(err)
				defer stop(srv)
				s.firstStart(r, config.NATSConnection{}, "nats.jetstream_key.create",
					"key.create", "jetstream", key)
				s.NoFileExists(server.Pending(r.cfg.Server, nil).File())
			},
		},
		{
			name: "when a first-start write failed, the next start does not audit it",
			before: func(dir string) {
				c := encrypted(s.T(), dir, filepath.Join(dir, "missing", "js.key"))
				_, err := server.New(context.Background(), slog.Default(), c, nil)
				s.Require().ErrorContains(err, "make the JetStream key")
			},
			cfg: func(dir string) config.NATS {
				return encrypted(s.T(), dir, "")
			},
			validateFunc: func(r newResult) {
				s.Require().NoError(r.err)
				s.Empty(auditEntries(s.T(), r.cfg, config.NATSConnection{}))
				s.NoFileExists(server.Pending(r.cfg.Server, nil).File())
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
			if tc.signUpdate != nil {
				server.SetNatsauthSignUpdate(tc.signUpdate)
			}
			cfg := tc.cfg(dir)
			if tc.stopAfterResign {
				s.stopAfterResign(cfg)
			}
			// The server's goroutines write the log while the test reads
			// it, also as their connections close after Stop.
			var buf lockedBuffer
			log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: tc.level}))
			spans := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			defer otel.SetTracerProvider(previous)

			srv, err := server.New(context.Background(), log, cfg, nil)
			s.T().Cleanup(func() { stop(srv) })
			tc.validateFunc(
				newResult{srv: srv, err: err, cfg: cfg, dir: dir, log: &buf, spans: spans},
			)
		})
	}
}

// firstStart checks that the server of r wrote the audit entry of a
// first-start write, action on target, by the actor system and the user
// nats, and ended the span name, and that no entry and no span holds a part
// of a secret. It reads
// the audit stream as conn.
func (s *ServerPublicTestSuite) firstStart(
	r newResult,
	conn config.NATSConnection,
	span string,
	action string,
	target string,
	secrets ...string,
) {
	entries := auditEntries(s.T(), r.cfg, conn)
	i := slices.IndexFunc(entries, func(e audit.Entry) bool {
		return e.Action == action && e.Target == target
	})
	s.Require().GreaterOrEqual(i, 0)
	s.Equal(audit.ActorSystem, entries[i].Actor)
	s.Equal("nats", entries[i].User)
	s.True(slices.ContainsFunc(r.spans.Ended(), func(sp sdktrace.ReadOnlySpan) bool {
		return sp.Name() == span
	}))
	for _, secret := range secrets {
		s.Empty(audittest.Leaks(secret, entries, r.spans.Ended()))
	}
}

// fileText is the content of file, with no space at its ends.
func fileText(
	t *testing.T,
	file string,
) string {
	b, err := os.ReadFile(file)
	require.NoError(t, err)

	return strings.TrimSpace(string(b))
}

func (s *ServerPublicTestSuite) TestStop() {
	tests := []struct {
		name         string
		loops        bool
		validateFunc func(logs string)
	}{
		{
			name:  "when the loops run it stops them, then deregisters before the connection closes",
			loops: true,
			validateFunc: func(logs string) {
				before, after, stopped := strings.Cut(logs, "loop stopped")
				s.True(stopped)
				s.NotContains(before, "component deregistered")
				s.Contains(after, "component deregistered")
				s.NotContains(logs, "failed to deregister component")
			},
		},
		{
			name: "when no loop runs it stops the server",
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
			cfg.Server.Reconcilers = config.Reconcilers{Resync: "7m", Workers: 3}
			srv, err := server.New(context.Background(), log, cfg, sdkmetric.NewMeterProvider())
			s.Require().NoError(err)
			if tt.loops {
				var made reconciler.Config
				// nats-follow logs when the stop ends its ctx.
				server.SetNewManagerFn(func(
					cfg reconciler.Config, steps map[*reconciler.Definition]reconciler.Step,
				) (*reconciler.Manager, error) {
					made = cfg
					steps[reconciler.Lookup(natsfollow.Reconciler.Name())] = func(ctx context.Context) error {
						log.Info("loop runs")
						<-ctx.Done()
						log.Info("loop stopped")

						return nil
					}

					return reconciler.NewSteps(cfg, steps)
				})
				s.Require().NoError(srv.StartLoops(
					context.Background(),
					"v1.2.3-test",
					config.ProcessConditions{},
					&cryptoreport.Report{Go: "go1.27.3"},
				))
				s.Eventually(func() bool {
					return strings.Contains(buf.String(), "registered in component registry") &&
						strings.Contains(buf.String(), "loop runs")
				}, 5*time.Second, 20*time.Millisecond)
				// The keys of the server give each reconciler with no value of
				// its own its resync and its workers.
				s.Equal(7*time.Minute, made.Resync)
				s.Equal(3, made.Workers)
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
		URLs: []string{fmt.Sprintf("nats://%s:%d", cfg.Server.Host, cfg.Server.Port)},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
		Name: "test",
	})
	require.NoError(t, err)
	defer nc.Close()
	bucket := job.ApplyNamespaceToInfraName(cfg.Server.Namespace, cfg.Registry.Bucket)
	if value != "" {
		_, err = nc.KVPut(context.Background(), bucket, key, []byte(value))
		require.NoError(t, err)
	}
	entry, err := nc.KVGet(context.Background(), bucket, key)
	require.NoError(t, err)

	return string(entry.Value())
}

// controllerConn is the connection of the controller to a server in operator
// mode with its keys in keyDir: the controller reads the audit stream.
func controllerConn(
	keyDir string,
) config.NATSConnection {
	return config.NATSConnection{Auth: config.NATSAuth{
		Type:      "creds",
		CredsFile: filepath.Join(config.NATSAuthDir(keyDir), "controller.creds"),
	}}
}

// auditEntries are the entries of the audit stream of the running server
// of cfg, read as conn, with the host and the port of the server.
func auditEntries(
	t *testing.T,
	cfg config.NATS,
	conn config.NATSConnection,
) []audit.Entry {
	scheme := "nats"
	if conn.TLS.Enabled {
		scheme = "tls"
	}
	conn.URLs = []string{fmt.Sprintf("%s://%s:%d", scheme, cfg.Server.Host, cfg.Server.Port)}
	opts, err := bus.ConnectionOptions(conn, "test")
	require.NoError(t, err)
	nc, err := bus.Dial(context.Background(), slog.Default(), opts)
	require.NoError(t, err)
	defer nc.Close()
	ns := cfg.Server.Namespace
	store := audit.NewStreamStore(slog.Default(), nc,
		job.ApplyNamespaceToInfraName(ns, cfg.Audit.Stream), ns+"."+cfg.Audit.Subject)
	var entries []audit.Entry
	err = store.Scan(context.Background(), 0, func(e audit.Entry) bool {
		entries = append(entries, e)

		return len(entries) < 10
	})
	require.NoError(t, err)

	return entries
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
		URLs: []string{fmt.Sprintf("nats://%s:%d", cfg.Server.Host, cfg.Server.Port)},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
		Name: "test",
	})
	require.NoError(t, err)
	t.Cleanup(nc.Close)
	bucket := job.ApplyNamespaceToInfraName(cfg.Server.Namespace, cfg.Registry.Bucket)

	return func() []string {
		// An error reads as no keys, and the caller waits for them.
		keys, _ := nc.KVKeys(context.Background(), bucket)
		return keys
	}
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
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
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
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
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

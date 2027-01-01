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

package join_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	natsserver "github.com/nats-io/nats-server/v2/server"
	natstest "github.com/nats-io/nats-server/v2/test"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/cli/commands/join"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/controller/jointoken"
)

// entry is a value of the bucket.
type entry struct {
	jetstream.KeyValueEntry
	value []byte
}

func (e entry) Value() []byte    { return e.value }
func (e entry) Revision() uint64 { return 1 }

// bucket is the enrollment bucket in memory. It is the second exception of
// CONTRIBUTING's Test doubles: a double with a real implementation of the
// behavior under test, a key-value store, so a test checks what the store
// keeps rather than the calls it gets.
type bucket struct {
	data map[string][]byte
	err  error
}

func (b *bucket) KVGet(_ context.Context, _ string, key string) (jetstream.KeyValueEntry, error) {
	v, ok := b.data[key]
	if !ok {
		return nil, jetstream.ErrKeyNotFound
	}

	return entry{value: v}, nil
}

func (b *bucket) KVCreate(_ context.Context, _ string, key string, value []byte) (uint64, error) {
	b.data[key] = value

	return 1, b.err
}

func (b *bucket) KVUpdate(context.Context, string, string, []byte, uint64) (uint64, error) {
	return 2, nil
}

func (b *bucket) KVDelete(_ context.Context, _ string, key string) error {
	delete(b.data, key)

	return nil
}

func (b *bucket) KVKeys(context.Context, string, ...string) ([]string, error) {
	if b.err != nil {
		return nil, b.err
	}
	out := []string{}
	for k := range b.data {
		out = append(out, k)
	}

	return out, nil
}

type MethodsPublicTestSuite struct {
	suite.Suite

	kv      *bucket
	dialErr error
}

func (s *MethodsPublicTestSuite) SetupTest() {
	s.kv = &bucket{data: map[string][]byte{}}
	s.dialErr = nil
}

// deps is a controller that serves HTTPS with its self-signed certificate.
func (s *MethodsPublicTestSuite) deps() join.Deps {
	var cfg config.Config
	cfg.Controller.API.URL = "https://osapi.example.com:8080/"
	cfg.Controller.API.TLS.Enabled = true
	cfg.Controller.PKI.KeyDir = s.T().TempDir()
	_, err := api.TLSConfig(
		context.Background(),
		audit.Pending{Log: slog.New(slog.DiscardHandler)},
		cfg.Controller.API.TLS,
		cfg.Controller.PKI.KeyDir,
	)
	s.Require().NoError(err)
	cfg.NATS.Enrollment.Bucket = "enrollment"

	return join.Deps{
		Config: cfg,
		Now:    func() time.Time { return time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC) },
		Dial: func(context.Context) (jointoken.KV, func(), error) {
			if s.dialErr != nil {
				return nil, nil, s.dialErr
			}

			return s.kv, func() {}, nil
		},
	}
}

func (s *MethodsPublicTestSuite) TestCreate() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the expiry is not a duration, on https, it is the error",
			validateFunc: func() {
				_, err := join.Create(context.Background(), s.deps(),
					join.CreateInput{Expires: "soon", Uses: 1, Transport: "https"})
				s.ErrorContains(err, "parse the expiry")
			},
		},
		{
			name: "when the expiry is not a duration, on nats, it is the error",
			validateFunc: func() {
				_, err := join.Create(context.Background(), s.deps(),
					join.CreateInput{Expires: "soon", Uses: 1, Transport: "nats"})
				s.ErrorContains(err, "parse the expiry")
			},
		},
		{
			name: "a token is made with its expiry, uses, labels and transport",
			validateFunc: func() {
				ctx := context.Background()
				in := join.CreateInput{
					Expires:   "1h",
					Uses:      2,
					Labels:    map[string]string{"group": "web"},
					Transport: "https",
				}

				d := s.deps()
				got, err := join.Create(ctx, d, in)
				s.Require().NoError(err)
				s.True(strings.HasPrefix(got.Token, "osapi_jt_"+got.ID+"."))
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.Equal("osapi", u.Scheme)
				s.Equal("osapi.example.com:8080", u.Host)
				s.Equal(got.Token, u.Query().Get("token"))
				fp, err := api.CertFingerprint(
					d.Config.Controller.API.TLS,
					d.Config.Controller.PKI.KeyDir,
				)
				s.Require().NoError(err)
				s.Equal(fp, u.Query().Get("fp"))
				s.Equal(2, got.Uses)

				noTLS := s.deps()
				noTLS.Config.Controller.API.TLS.Enabled = false
				_, err = join.Create(ctx, noTLS, in)
				s.ErrorContains(err, "controller.api.tls.enabled")

				noURL := s.deps()
				noURL.Config.Controller.API.URL = ""
				_, err = join.Create(ctx, noURL, in)
				s.ErrorContains(err, "controller.api.url")

				noCert := s.deps()
				noCert.Config.Controller.PKI.KeyDir = s.T().TempDir()
				_, err = join.Create(ctx, noCert, in)
				s.ErrorContains(err, "read the API's certificate")

				s.dialErr = errors.New("no nats")
				_, err = join.Create(ctx, s.deps(), in)
				s.ErrorContains(err, "no nats")
				s.dialErr = nil

				s.kv.err = errors.New("kv down")
				_, err = join.Create(ctx, s.deps(), in)
				s.ErrorContains(err, "kv down")
			},
		},
		{
			name: "a nats:// server: the join user and the namespace, no fingerprint",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				got, err := join.Create(ctx, natsDeps("nats://hub:4222"), in)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.Equal("nats", u.Scheme)
				s.Equal("hub:4222", u.Host)
				s.Equal(got.Token, u.Query().Get("token"))
				s.Equal("join", u.Query().Get("user"))
				s.Equal("jp", u.Query().Get("pass"))
				s.Equal("osapi", u.Query().Get("ns"))
				s.Empty(u.Query().Get("fp"))
			},
		},
		{
			name: "a controller with no namespace: the string has an empty ns",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				d := natsDeps("nats://hub:4222")
				d.Config.Controller.NATS.Namespace = ""
				got, err := join.Create(ctx, d, in)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.True(
					u.Query().Has("ns"),
				)
				s.Empty(u.Query().Get("ns"))
			},
		},
		{
			name: "a tls:// server: the fingerprint of its certificate",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				join.SetNATSChain(
					func(_ context.Context, opts *natsclient.Options) ([]*x509.Certificate, error) {
						// The probe has no credentials.
						s.Equal(&natsclient.Options{
							URLs: []string{"tls://hub:4222"},
							Name: "osapi-join-token",
						}, opts)

						return []*x509.Certificate{leaf}, nil
					},
				)
				got, err := join.Create(ctx, natsDeps("tls://hub:4222"), in)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				sum := sha256.Sum256(leaf.Raw)
				s.Equal("SHA256:"+hex.EncodeToString(sum[:]), u.Query().Get("fp"))
			},
		},
		{
			name: "a chain of a CA of ca_file: the string carries the CA and no fingerprint",
			validateFunc: func() {
				s.SetupTest()
				caFile, ca, issued := caChain(s.T(), "hub")
				d := s.deps()
				d.Config.NATS.Server.URL = "tls://hub:4222"
				d.Config.Controller.NATS.TLS = config.ClientTLS{Enabled: true, CAFile: caFile}
				// The server sends its chain, with the CA.
				join.SetNATSChain(
					func(context.Context, *natsclient.Options) ([]*x509.Certificate, error) {
						return []*x509.Certificate{issued, ca}, nil
					},
				)
				got, err := join.Create(
					context.Background(),
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"},
				)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.Equal(base64.RawURLEncoding.EncodeToString(ca.Raw), u.Query().Get("ca"))
				s.False(u.Query().Has("fp"))
				s.False(u.Query().Has("sn"))
			},
		},
		{
			name: "no ca_file and a chain of a public root, dialed by address: the string has sn, no ca",
			validateFunc: func() {
				s.SetupTest()
				root, rootKey := newRoot(s.T())
				inter, issued := underRoot(s.T(), root, rootKey, "hub.example.ts.net")
				roots := x509.NewCertPool()
				roots.AddCert(root)
				join.SetNATSRoots(roots)
				d := s.deps()
				d.Config.NATS.Server.URL = "tls://192.0.2.1:4222"
				d.Config.Controller.NATS.TLS = config.ClientTLS{
					Enabled: true, ServerName: "hub.example.ts.net",
				}
				join.SetNATSChain(
					func(context.Context, *natsclient.Options) ([]*x509.Certificate, error) {
						return []*x509.Certificate{issued, inter}, nil
					},
				)
				got, err := join.Create(
					context.Background(),
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"},
				)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.Equal("hub.example.ts.net", u.Query().Get("sn"))
				// The string carries no intermediate.
				s.False(u.Query().Has("ca"))
				s.False(u.Query().Has("fp"))
			},
		},
		{
			name: "a server_name: the string carries it as sn",
			validateFunc: func() {
				s.SetupTest()
				caFile, _, issued := caChain(s.T(), "nats.example.com")
				d := s.deps()
				d.Config.Controller.Join.URLs = []string{
					"tls://192.0.2.1:4222",
					"tls://192.0.2.2:4222",
				}
				d.Config.Controller.NATS.TLS = config.ClientTLS{
					Enabled: true, CAFile: caFile, ServerName: "nats.example.com",
				}
				join.SetNATSChain(
					func(context.Context, *natsclient.Options) ([]*x509.Certificate, error) {
						return []*x509.Certificate{issued}, nil
					},
				)
				got, err := join.Create(
					context.Background(),
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"},
				)
				s.Require().NoError(err)
				_, _, q, _ := config.SplitNATSJoin(got.Join)
				s.Equal("nats.example.com", q.Get("sn"))
				s.False(q.Has("fp"))
			},
		},
		{
			name: "a self-signed leaf that ca_file holds, as the embedded server's: the string pins it",
			validateFunc: func() {
				s.SetupTest()
				d := s.deps()
				d.Config.NATS.Server.URL = "tls://localhost:4222"
				d.Config.Controller.NATS.TLS = config.ClientTLS{
					Enabled: true, CAFile: pemFile(s.T(), leaf),
				}
				join.SetNATSChain(
					func(context.Context, *natsclient.Options) ([]*x509.Certificate, error) {
						return []*x509.Certificate{leaf}, nil
					},
				)
				got, err := join.Create(
					context.Background(),
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"},
				)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.True(u.Query().Has("fp"))
				s.False(u.Query().Has("ca"))
			},
		},
		{
			name: "a server that shows no certificate, or a ca_file that is not there, makes no token",
			validateFunc: func() {
				s.SetupTest()
				d := s.deps()
				d.Config.NATS.Server.URL = "tls://hub:4222"
				chain := []*x509.Certificate{}
				join.SetNATSChain(
					func(context.Context, *natsclient.Options) ([]*x509.Certificate, error) {
						return chain, nil
					},
				)
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				_, err := join.Create(context.Background(), d, in)
				s.ErrorContains(err, "read the certificate of the NATS server")

				chain = []*x509.Certificate{leaf}
				d.Config.Controller.NATS.TLS = config.ClientTLS{
					Enabled: true,
					CAFile:  "/no/such/ca.crt",
				}
				_, err = join.Create(context.Background(), d, in)
				s.ErrorContains(err, "controller.nats.tls: read ca_file")
			},
		},
		{
			name: "a list of servers whose chain no CA issued makes no token",
			validateFunc: func() {
				s.SetupTest()
				d := s.deps()
				d.Config.Controller.Join.URLs = []string{
					"tls://nats-1.example.com:4222",
					"tls://nats-2.example.com:4222",
				}
				join.SetNATSChain(
					func(context.Context, *natsclient.Options) ([]*x509.Certificate, error) {
						return []*x509.Certificate{leaf}, nil
					},
				)
				_, err := join.Create(
					context.Background(),
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"},
				)
				s.ErrorContains(err, "set controller.nats.tls.ca_file to their CA")
			},
		},
		{
			name: "a tls:// server with no port: the probe and the string use the port of NATS",
			validateFunc: func() {
				s.SetupTest()
				d := s.deps()
				d.Config.NATS.Server.URL = "tls://[2001:db8::1]"
				join.SetNATSChain(
					func(_ context.Context, opts *natsclient.Options) ([]*x509.Certificate, error) {
						s.Equal([]string{"tls://[2001:db8::1]:4222"}, opts.URLs)

						return []*x509.Certificate{leaf}, nil
					},
				)
				got, err := join.Create(
					context.Background(),
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"},
				)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.Equal("[2001:db8::1]:4222", u.Host)
			},
		},
		{
			name: "a URL of the list with no host is the error",
			validateFunc: func() {
				s.SetupTest()
				d := s.deps()
				d.Config.Controller.Join.URLs = []string{
					"nats://nats-1.example.com:4222",
					"nats://",
				}
				_, err := join.Create(
					context.Background(),
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"},
				)
				s.ErrorContains(err, "controller.join.urls or nats.server.url")
			},
		},
		{
			name: "a list of servers: the string names each, with one scheme",
			validateFunc: func() {
				s.SetupTest()
				d := s.deps()
				d.Config.Controller.Join.URLs = []string{
					"nats://nats-1.example.com:4222",
					"nats://nats-2.example.com",
					"nats://[2001:db8::3]:4223",
				}
				got, err := join.Create(
					context.Background(),
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"},
				)
				s.Require().NoError(err)
				scheme, servers, _, ok := config.SplitNATSJoin(got.Join)
				s.Require().True(ok)
				s.Equal("nats", scheme)
				s.Equal(
					[]string{
						"nats-1.example.com:4222",
						"nats-2.example.com:4222",
						"[2001:db8::3]:4223",
					},
					servers,
				)
			},
		},
		{
			name: "a nats:// server with no port: the string names the port of NATS",
			validateFunc: func() {
				s.SetupTest()
				d := s.deps()
				d.Config.NATS.Server.URL = "nats://hub.example.com"
				got, err := join.Create(
					context.Background(),
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"},
				)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.Equal("hub.example.com:4222", u.Host)
			},
		},
		{
			name: "with auth callout: no user in the string, and no credentials in the probe",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				join.SetNATSChain(
					func(_ context.Context, opts *natsclient.Options) ([]*x509.Certificate, error) {
						s.Zero(opts.Auth)

						return []*x509.Certificate{leaf}, nil
					},
				)
				d := natsDeps("tls://hub:4222")
				d.Config.NATS.Server.Auth.Users = nil
				d.Config.Controller.Join.Callout = config.JoinCallout{
					IssuerKeyFile: "/etc/osapi/nats/issuer.nk",
					Auth: config.NATSAuth{
						Type:     "user_pass",
						Username: "callout",
						Password: "cp",
					},
				}
				got, err := join.Create(ctx, d, in)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.Empty(u.Query().Get("user"))
				s.Empty(u.Query().Get("pass"))
				s.Equal(got.Token, u.Query().Get("token"))
			},
		},
		{
			name: "a tls:// server that cannot be read makes no token",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				join.SetNATSChain(
					func(context.Context, *natsclient.Options) ([]*x509.Certificate, error) {
						return nil, errors.New("refused")
					},
				)
				before, err := join.List(ctx, s.deps(), join.ListInput{})
				s.Require().NoError(err)
				_, err = join.Create(ctx, natsDeps("tls://hub:4222"), in)
				s.ErrorContains(err, "refused")
				after, err := join.List(ctx, s.deps(), join.ListInput{})
				s.Require().NoError(err)
				s.Len(after.Items, len(before.Items))
			},
		},
		{
			name: "operator mode: a bootstrap user that expires with the token",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				d := natsDeps("nats://hub:4222")
				d.Config.Controller.Join.SigningKeyFile, d.Config.Controller.Join.Account = signingKey(
					s.T(),
				)
				got, err := join.Create(ctx, d, in)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.Empty(u.Query().Get("user"))
				creds, err := base64.RawURLEncoding.DecodeString(u.Query().Get("creds"))
				s.Require().NoError(err)
				userJWT, err := jwt.ParseDecoratedJWT(creds)
				s.Require().NoError(err)
				uc, err := jwt.DecodeUserClaims(userJWT)
				s.Require().NoError(err)
				s.Equal(jwt.StringList{"osapi.join.request"}, uc.Pub.Allow)
				s.Equal(got.ExpiresAt.Unix(), uc.Expires)
				_, err = jwt.ParseDecoratedNKey(creds)
				s.NoError(err)
			},
		},
		{
			name: "operator mode with scoped keys: the join key signs, and the JWT has no permissions",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				d := natsDeps("nats://hub:4222")
				agentFile, acct := signingKey(s.T())
				joinFile, _ := signingKey(s.T())
				d.Config.Controller.Join.SigningKeyFile = agentFile
				d.Config.Controller.Join.JoinSigningKeyFile = joinFile
				d.Config.Controller.Join.Account = acct
				d.Config.Controller.Join.Scoped = true
				got, err := join.Create(ctx, d, in)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				creds, err := base64.RawURLEncoding.DecodeString(u.Query().Get("creds"))
				s.Require().NoError(err)
				userJWT, err := jwt.ParseDecoratedJWT(creds)
				s.Require().NoError(err)
				uc, err := jwt.DecodeUserClaims(userJWT)
				s.Require().NoError(err)
				s.True(uc.HasEmptyPermissions())
				seed, err := os.ReadFile(joinFile)
				s.Require().NoError(err)
				kp, err := nkeys.FromSeed(seed)
				s.Require().NoError(err)
				joinPub, err := kp.PublicKey()
				s.Require().NoError(err)
				s.Equal(joinPub, uc.Issuer)
			},
		},
		{
			name: "operator mode with a signing key that does not load makes no token",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				d := natsDeps("nats://hub:4222")
				d.Config.Controller.Join.SigningKeyFile = "/no/such/key"
				_, err := join.Create(ctx, d, in)
				s.ErrorContains(err, "read the signing key")
			},
		},
		{
			name: "no address of NATS is the error",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				_, err := join.Create(ctx, natsDeps(""), in)
				s.ErrorContains(err, "controller.join.urls or nats.server.url")
			},
		},
		{
			name: "a real server that is not there is the error",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				_, err := join.Create(ctx, natsDeps("tls://127.0.0.1:1"), in)
				s.ErrorContains(err, "read the certificate of the NATS server")
			},
		},
		{
			name: "a real server: its certificate",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				natsDeps := func(url string) join.Deps {
					d := s.deps()
					d.Config.NATS.Server.URL = url
					d.Config.Controller.NATS.Namespace = "osapi"
					d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
						{Username: "join", Password: "jp", Role: "join"},
					}

					return d
				}
				srv := tlsServer(s.T(), nil)
				defer srv.Shutdown()
				d := natsDeps(strings.Replace(srv.ClientURL(), "nats://", "tls://", 1))
				d.Config.NATS.Server.Auth.Users = nil
				got, err := join.Create(ctx, d, in)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.True(strings.HasPrefix(u.Query().Get("fp"), "SHA256:"))
			},
		},
		{
			name: "a real server: the probe sends no CONNECT and no password",
			validateFunc: func() {
				s.SetupTest()
				ctx := context.Background()
				in := join.CreateInput{Expires: "1h", Uses: 1, Transport: "nats"}
				seen := &connects{}
				srv := tlsServer(s.T(), seen)
				defer srv.Shutdown()
				d := s.deps()
				d.Config.NATS.Server.URL = strings.Replace(srv.ClientURL(), "nats://", "tls://", 1)
				d.Config.NATS.Server.Auth.Users = []config.NATSServerUser{
					{Username: "join", Password: "jp", Role: "join"},
				}
				got, err := join.Create(ctx, d, in)
				s.Require().NoError(err)
				u, err := url.Parse(got.Join)
				s.Require().NoError(err)
				s.True(strings.HasPrefix(u.Query().Get("fp"), "SHA256:"))
				s.Zero(seen.n.Load())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestNATSChain() {
	tests := []struct {
		name         string
		live         bool
		down         int
		validateFunc func(chain []*x509.Certificate, err error)
	}{
		{
			name: "when the other servers of the list are down, it reads the one that answers",
			live: true,
			down: 3,
			validateFunc: func(chain []*x509.Certificate, err error) {
				s.Require().NoError(err)
				s.Len(chain, 1)
			},
		},
		{
			name: "when each server is down, it reads none",
			down: 2,
			validateFunc: func(chain []*x509.Certificate, err error) {
				s.ErrorContains(err, "read the certificate of the NATS server at tls://127.0.0.1:1")
				s.Nil(chain)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var urls []string
			if tc.live {
				srv := tlsServer(s.T(), nil)
				defer srv.Shutdown()
				urls = append(urls, strings.Replace(srv.ClientURL(), "nats://", "tls://", 1))
			}
			// nats.go tries the servers in a random order.
			for range tc.down {
				urls = append(urls, "tls://127.0.0.1:1")
			}

			tc.validateFunc(join.NATSChain(
				context.Background(),
				&natsclient.Options{URLs: urls, Name: "test"},
			))
		})
	}
}

// TestAudit: a token that a local command makes or revokes is audited, by
// its ID, with the user of the operating system as the actor.
func (s *MethodsPublicTestSuite) TestAudit() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a local command makes or revokes a token, it audits the token by its ID, with the user as the actor",
			validateFunc: func() {
				ctx := context.Background()
				var entries []audit.Entry
				d := s.deps()
				w := auditmocks.NewMockWriter(gomock.NewController(s.T()))
				capture := func(_ context.Context, e audit.Entry) error {
					entries = append(entries, e)

					return errors.New("the audit stream is down")
				}
				gomock.InOrder(
					w.EXPECT().
						Write(gomock.Any(), audittest.Action("jointoken.create")).
						DoAndReturn(capture),
					w.EXPECT().
						Write(gomock.Any(), audittest.Action("jointoken.revoke")).
						DoAndReturn(capture),
				)
				d.Audit = w.Write

				made, err := join.Create(
					ctx,
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "https"},
				)
				s.Require().NoError(err)
				_, err = join.Revoke(ctx, d, join.RevokeInput{ID: made.ID})
				s.Require().NoError(err)

				s.Require().Len(entries, 2)
				s.Equal(audit.ActorLocal, entries[0].Actor)
				s.Equal("jointoken.create", entries[0].Action)
				s.Equal(made.ID, entries[0].Target)
				s.NotContains(entries[0].RequestSummary, made.Token)
				s.Equal("jointoken.revoke", entries[1].Action)
				s.Equal(made.ID, entries[1].Target)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	ctx := context.Background()

	tests := []struct {
		name         string
		validateFunc func(d join.Deps)
	}{
		{
			name: "when no token is made, the list is empty",
			validateFunc: func(d join.Deps) {
				got, err := join.List(ctx, d, join.ListInput{})
				s.Require().NoError(err)
				s.Empty(got.Items)
			},
		},
		{
			name: "when a token is made, the list has it",
			validateFunc: func(d join.Deps) {
				made, err := join.Create(
					ctx,
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "https"},
				)
				s.Require().NoError(err)
				got, err := join.List(ctx, d, join.ListInput{})
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal(made.ID, got.Items[0].ID)
			},
		},
		{
			name: "when a token is revoked, a second revoke of it is not valid",
			validateFunc: func(d join.Deps) {
				made, err := join.Create(
					ctx,
					d,
					join.CreateInput{Expires: "1h", Uses: 1, Transport: "https"},
				)
				s.Require().NoError(err)
				r, err := join.Revoke(ctx, d, join.RevokeInput{ID: made.ID})
				s.Require().NoError(err)
				s.Equal(made.ID, r.ID)
				_, err = join.Revoke(ctx, d, join.RevokeInput{ID: made.ID})
				s.ErrorIs(err, jointoken.ErrInvalid)
			},
		},
		{
			name: "when NATS cannot be reached, the list and the revoke are the error",
			validateFunc: func(d join.Deps) {
				s.dialErr = errors.New("no nats")
				_, err := join.List(ctx, d, join.ListInput{})
				s.ErrorContains(err, "no nats")
				_, err = join.Revoke(ctx, d, join.RevokeInput{ID: "x"})
				s.ErrorContains(err, "no nats")
			},
		},
		{
			name: "when the KV cannot list, it is the error",
			validateFunc: func(d join.Deps) {
				s.kv.err = errors.New("kv down")
				_, err := join.List(ctx, d, join.ListInput{})
				s.ErrorContains(err, "list the join tokens")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			tc.validateFunc(s.deps())
		})
	}
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	join.ResetNATSChain()
	join.ResetNATSRoots()
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

// connects counts the CONNECTs that a NATS server gets, and refuses each.
type connects struct{ n atomic.Int32 }

func (c *connects) Check(
	natsserver.ClientAuthentication,
) bool {
	c.n.Add(1)

	return false
}

// tlsServer is a NATS server with TLS, on a free port, with a self-signed
// certificate. A non-nil auth checks each CONNECT.
func tlsServer(
	t *testing.T,
	auth natsserver.Authentication,
) *natsserver.Server {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	opts := natstest.DefaultTestOptions
	opts.Port = -1
	opts.TLS = true
	opts.TLSConfig = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	}
	opts.CustomClientAuthentication = auth

	return natstest.RunServer(&opts)
}

// signingKey is a file with a new account signing key seed, and the public
// key of its account.
func signingKey(
	t *testing.T,
) (string, string) {
	t.Helper()
	acct, err := nkeys.CreateAccount()
	require.NoError(t, err)
	pub, err := acct.PublicKey()
	require.NoError(t, err)
	seed, err := acct.Seed()
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "signing.nk")
	if err := os.WriteFile(file, seed, 0o600); err != nil {
		t.Fatal(err)
	}

	return file, pub
}

// leaf is a self-signed certificate, as the embedded NATS server's.
var leaf = func() *x509.Certificate {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"localhost"},
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	cert, _ := x509.ParseCertificate(der)

	return cert
}()

// caChain is a CA in a PEM file, the CA, and a leaf for name that it signed.
func caChain(
	t *testing.T,
	name string,
) (string, *x509.Certificate, *x509.Certificate) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(caDER)
	require.NoError(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{name},
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	issued, err := x509.ParseCertificate(der)
	require.NoError(t, err)

	return pemFile(t, ca), ca, issued
}

// pemFile is a file with cert in PEM.
func pemFile(
	t *testing.T,
	cert *x509.Certificate,
) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "ca.crt")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return file
}

// newRoot is a root CA and its key.
func newRoot(
	t *testing.T,
) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(10),
		Subject:               pkix.Name{CommonName: "root"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(der)
	require.NoError(t, err)

	return root, key
}

// underRoot is an intermediate CA that root signed, and a leaf for name
// that the intermediate issued, as a renewal from a new intermediate gives.
func underRoot(
	t *testing.T,
	root *x509.Certificate,
	rootKey *ecdsa.PrivateKey,
	name string,
) (*x509.Certificate, *x509.Certificate) {
	t.Helper()
	interKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	interTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: "intermediate"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	interDER, err := x509.CreateCertificate(
		rand.Reader,
		interTmpl,
		root,
		&interKey.PublicKey,
		rootKey,
	)
	if err != nil {
		t.Fatal(err)
	}
	inter, err := x509.ParseCertificate(interDER)
	require.NoError(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{name},
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, inter, &key.PublicKey, interKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	require.NoError(t, err)

	return inter, leaf
}

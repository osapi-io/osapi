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

package agent_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io/fs"
	"log/slog"
	"math/big"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/jwt/v2"
	natstest "github.com/nats-io/nats-server/v2/test"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/secret/seal"
)

type NATSJoinPublicTestSuite struct {
	suite.Suite
	fs  avfs.VFS
	cfg config.Config
}

func TestNATSJoinPublicTestSuite(t *testing.T) {
	suite.Run(t, new(NATSJoinPublicTestSuite))
}

func (s *NATSJoinPublicTestSuite) SetupSubTest() {
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll("/pki", 0o700))
	s.cfg = config.Config{}
	s.cfg.Agent.PKI.KeyDir = "/pki"
	s.cfg.Agent.NATS.Namespace = "osapi"
	s.cfg.Agent.Join = "nats://hub:4222?token=osapi_jt_t1.secret&user=join&pass=jp"
}

// id is a host with machine ID m-1.
func id(avfs.VFS, string) (*identity.Identity, error) {
	return &identity.Identity{MachineID: "m-1", Hostname: "web-01"}, nil
}

// reply is a request func that checks the request and answers r.
func (s *NATSJoinPublicTestSuite) reply(
	r pki.JoinReply,
	wantSubject string,
) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
	return func(_ context.Context, _ *slog.Logger, _ *natsclient.Options, subject string, data []byte) ([]byte, error) {
		s.Equal(wantSubject, subject)
		var req pki.JoinRequest
		s.Require().NoError(json.Unmarshal(data, &req))
		// The request is signed by its key.
		s.True(req.Verify())
		s.Equal("m-1", req.MachineID)

		return sealedReply(r, data)
	}
}

// sealedReply is r as JSON, with its password sealed to the encryption key
// of the join request in data, as the controller seals it.
func sealedReply(
	r pki.JoinReply,
	data []byte,
) ([]byte, error) {
	var req pki.JoinRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	if r.NATS.Password != "" {
		var err error
		r.NATS.Password, r.NATS.PasswordKey, err = seal.One(
			pki.JoinPasswordID(req.MachineID), req.EncryptionKey, secret.Value(r.NATS.Password))
		if err != nil {
			return nil, err
		}
	}

	return json.Marshal(r)
}

// joinHash is the SHA-256 of the join string join, as hex.
func joinHash(
	join string,
) string {
	sum := sha256.Sum256([]byte(join))

	return hex.EncodeToString(sum[:])
}

var admitted = pki.JoinReply{
	ControllerPublicKey: make([]byte, 32),
	NATS:                pki.JoinNATS{Username: "agent", Password: "ap"},
	Labels:              map[string]string{"group": "web", "dc": "east"},
}

func (s *NATSJoinPublicTestSuite) TestJoinNATS() {
	// use gives the join its identity and request funcs for the row. A nil
	// func keeps the real one.
	use := func(
		i func(avfs.VFS, string) (*identity.Identity, error),
		r func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error),
	) {
		agent.SetJoinNATSFns(i, r)
	}
	// pinned answers a join that has no NATS user, after it checks that
	// the request goes to subject.
	pinned := func(
		subject string,
	) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
		return func(_ context.Context, _ *slog.Logger, _ *natsclient.Options, got string, _ []byte) ([]byte, error) {
			s.Equal(subject, got)

			return json.Marshal(pki.JoinReply{ControllerPublicKey: make([]byte, 32)})
		}
	}
	// tlsJoin joins over tls with a server that shows chain.
	tlsJoin := func(
		chain []*x509.Certificate,
	) {
		sum := sha256.Sum256(chain[0].Raw)
		s.cfg.Agent.Join = "tls://192.0.2.1:4222?token=t&fp=SHA256:" + hex.EncodeToString(sum[:])
		use(
			id,
			func(_ context.Context, _ *slog.Logger, opts *natsclient.Options, _ string, _ []byte) ([]byte, error) {
				s.Require().
					NoError(opts.TLS.VerifyConnection(tls.ConnectionState{PeerCertificates: chain}))

				return json.Marshal(pki.JoinReply{ControllerPublicKey: make([]byte, 32)})
			},
		)
	}
	// trust makes roots the roots that the join checks a chain against.
	trust := func(
		certs ...*x509.Certificate,
	) {
		roots := x509.NewCertPool()
		for _, c := range certs {
			roots.AddCert(c)
		}
		agent.SetJoinRoots(roots)
	}
	// callout answers a join of a server that has auth callout.
	callout := func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
		return json.Marshal(pki.JoinReply{
			ControllerPublicKey: make([]byte, 32),
			NATS:                pki.JoinNATS{Callout: true},
		})
	}
	// server starts a NATS server for the row and joins it. With answer,
	// a controller answers each request with answer; with listen and no
	// answer, a controller takes each request and does not answer.
	server := func(
		listen bool,
		answer *pki.JoinReply,
	) {
		srv := natstest.RunRandClientPortServer()
		s.T().Cleanup(srv.Shutdown)
		if listen {
			nc, err := nats.Connect(srv.ClientURL())
			s.Require().NoError(err)
			s.T().Cleanup(nc.Close)
			// The callback runs on the goroutine of nats.go, so it does not
			// stop the test: an error fails the row and returns.
			_, err = nc.Subscribe("osapi.join.request", func(m *nats.Msg) {
				if answer != nil {
					data, err := sealedReply(*answer, m.Data)
					if !s.NoError(err) {
						return
					}
					//nolint:errcheck // the row checks the answer that comes
					_ = m.Respond(data)
				}
			})
			s.Require().NoError(err)
			s.Require().NoError(nc.Flush())
		}
		s.cfg.Agent.Join = srv.ClientURL() + "?token=t"
		use(id, nil)
	}
	// operatorJoin answers a join in operator mode with a JWT for the
	// agent's user key, which acct signs. With boot, it checks that the
	// join connects with the bootstrap creds.
	operatorJoin := func(
		acct nkeys.KeyPair,
		boot bool,
	) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
		acctPub, err := acct.PublicKey()
		s.Require().NoError(err)

		return func(_ context.Context, _ *slog.Logger, opts *natsclient.Options, _ string, data []byte) ([]byte, error) {
			if boot {
				s.Equal(natsclient.CredsAuth, opts.Auth.AuthType)
				_, err := jwt.ParseDecoratedJWT(opts.Auth.Creds)
				s.NoError(err)
			}
			var req pki.JoinRequest
			s.Require().NoError(json.Unmarshal(data, &req))
			s.True(strings.HasPrefix(req.NATSUserKey, "U"))
			uc := jwt.NewUserClaims(req.NATSUserKey)
			if boot {
				uc.IssuerAccount = acctPub
			}
			agentJWT, err := uc.Encode(acct)
			if err != nil {
				return nil, err
			}

			return json.Marshal(pki.JoinReply{
				ControllerPublicKey: make([]byte, 32),
				NATS:                pki.JoinNATS{JWT: agentJWT},
			})
		}
	}
	// connects answers a join after it checks that the join connects to
	// hub:4222 as auth.
	// ca and leaf are a CA and a certificate that it issued, and dialed the
	// options of the join, of the row that sets them.
	var (
		ca, leaf           *x509.Certificate
		renewedCA, renewed *x509.Certificate
		dialed             *natsclient.Options
	)
	// base is the file system below the one of the row that fails a read.
	var base avfs.VFS
	// logs is what a row with an earlier join logged.
	var logs bytes.Buffer
	// earlier gives the agent the join of old:4222, whose file has hash, with
	// a rotated certificate. A join fails the row, until use replaces it.
	earlier := func(
		hash string,
	) {
		saved, err := json.Marshal(map[string]any{
			"urls": []string{"tls://old:4222"}, "ca": "joined", "join_sha256": hash,
		})
		s.Require().NoError(err)
		for name, data := range map[string]string{
			agent.NATSJoinFile: string(saved), agent.EnrolledControllerKey: "old key",
			"nats-join-ca.pem": "rotated", "nats-cert-serial": "7",
			agent.EnrolledControllerNextKey:               "old next key",
			agent.EnrolledControllerNextKey + ".endorsed": "old endorsed",
			agent.EnrolledControllerNextKey + ".taken":    "old taken",
		} {
			s.Require().NoError(avfs.WriteFile(s.fs, "/pki/"+name, []byte(data), 0o600))
		}
		logs.Reset()
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		s.T().Cleanup(func() { slog.SetDefault(previous) })
		use(
			id,
			func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
				s.Fail("the agent does not join again")

				return nil, nil
			},
		)
	}
	// old checks that a start with join uses the join of earlier, with no
	// new one.
	old := func(
		join string,
	) {
		use(
			id,
			func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
				s.Fail("the agent does not join again")

				return nil, nil
			},
		)
		s.cfg.Agent.Join = join
		got, err := agent.ExportJoinNATS(context.Background(), slog.Default(), s.fs, s.cfg)
		s.Require().NoError(err)
		s.Equal([]string{"tls://old:4222"}, got.Agent.NATS.URLs)
		for name, want := range map[string]string{
			agent.EnrolledControllerKey: "old key", "nats-join-ca.pem": "rotated",
			"nats-cert-serial":                            "7",
			agent.EnrolledControllerNextKey:               "old next key",
			agent.EnrolledControllerNextKey + ".endorsed": "old endorsed",
			agent.EnrolledControllerNextKey + ".taken":    "old taken",
		} {
			data, err := avfs.ReadFile(s.fs, "/pki/"+name)
			s.Require().NoError(err)
			s.Equal(want, string(data))
		}
	}
	connects := func(
		auth natsclient.AuthOptions,
		inbox string,
	) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
		return func(_ context.Context, _ *slog.Logger, opts *natsclient.Options, _ string, data []byte) ([]byte, error) {
			s.Equal(&natsclient.Options{
				URLs:        []string{"nats://hub:4222"},
				Name:        "osapi-agent-join",
				Auth:        auth,
				InboxPrefix: inbox,
			}, opts)

			return sealedReply(admitted, data)
		}
	}
	// recorder records each span of the row.
	var recorder *tracetest.SpanRecorder
	// mode is the permissions of the file at path.
	mode := func(
		path string,
	) string {
		info, err := s.fs.Stat(path)
		s.Require().NoError(err)

		return info.Mode().Perm().String()
	}

	tests := []struct {
		name  string
		setup func()
		// timeout ends the ctx of the join after it, when it is set.
		timeout      time.Duration
		validateFunc func(got config.Config, err error)
	}{
		{
			name:  "when the join string is not for NATS it leaves the config",
			setup: func() { s.cfg.Agent.Join = "osapi://ctl:8443?token=t&fp=SHA256:00" },
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal(s.cfg, got)
			},
		},
		{
			name:  "when a join admits it keeps the user, and the next start reads it",
			setup: func() { use(id, s.reply(admitted, "osapi.join.request")) },
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"nats://hub:4222"}, got.Agent.NATS.URLs)
				s.Equal(
					config.NATSAuth{Type: "user_pass", Username: "agent", Password: "ap"},
					got.Agent.NATS.Auth,
				)
				s.False(got.Agent.NATS.TLS.Enabled)
				// The join is spent.
				s.Empty(got.Agent.Join)
				// The labels are the token's.
				s.Equal(map[string]string{"group": "web", "dc": "east"}, got.Agent.Labels)
				s.Equal("-rw-------", mode(filepath.Join("/pki", agent.NATSJoinFile)))
				// The agent is admitted.
				s.Equal("-rw-r-----", mode(filepath.Join("/pki", agent.EnrolledControllerKey)))

				// A second start reads the join, and does not join again.
				use(
					nil,
					func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
						s.Fail("a second start does not join again")

						return nil, nil
					},
				)
				again, err := agent.ExportJoinNATS(
					context.Background(),
					slog.Default(),
					s.fs,
					s.cfg,
				)
				s.Require().NoError(err)
				s.Equal(got.Agent.NATS, again.Agent.NATS)
				// The file has the hash of the string, and never the string.
				data, err := avfs.ReadFile(s.fs, "/pki/"+agent.NATSJoinFile)
				s.Require().NoError(err)
				s.Contains(string(data), joinHash(s.cfg.Agent.Join))
				s.NotContains(string(data), "osapi_jt_t1")
			},
		},
		{
			name: "when agent.join changed it joins again with the keys of the agent, and logs it",
			setup: func() {
				earlier(joinHash("nats://old:4222?token=t"))
				keys := pki.New(s.fs, "/pki", "agent", pki.WithEncryptionKey())
				s.Require().NoError(keys.LoadOrGenerate(context.Background()))
				use(
					id,
					func(_ context.Context, _ *slog.Logger, _ *natsclient.Options, _ string, data []byte) ([]byte, error) {
						var req pki.JoinRequest
						s.Require().NoError(json.Unmarshal(data, &req))
						s.Equal([]byte(keys.PublicKey()), []byte(req.PublicKey))

						return sealedReply(admitted, data)
					},
				)
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"nats://hub:4222"}, got.Agent.NATS.URLs)
				s.Contains(logs.String(), "agent.join changed")
				s.NotContains(logs.String(), "osapi_jt_t1")
				data, err := avfs.ReadFile(s.fs, "/pki/"+agent.NATSJoinFile)
				s.Require().NoError(err)
				s.Contains(string(data), joinHash(s.cfg.Agent.Join))
				// No file of the earlier controller stays.
				for _, name := range []string{
					"nats-join-ca.pem", "nats-cert-serial",
					agent.EnrolledControllerNextKey,
					agent.EnrolledControllerNextKey + ".endorsed",
					agent.EnrolledControllerNextKey + ".taken",
				} {
					_, err = s.fs.Stat("/pki/" + name)
					s.ErrorIs(err, fs.ErrNotExist)
				}
			},
		},
		{
			name: "when the join with a new string is refused, the old string still works",
			setup: func() {
				earlier(joinHash("tls://old:4222?token=t"))
				use(
					id,
					s.reply(
						pki.JoinReply{Error: "the token has no use left"},
						"osapi.join.request",
					),
				)
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "the token has no use left")
				old("tls://old:4222?token=t")
			},
		},
		{
			name: "when the new join cannot be kept, the old string still works",
			setup: func() {
				earlier(joinHash("tls://old:4222?token=t"))
				base = s.fs
				s.fs = failOn(s.fs, avfs.FnRename, "/"+agent.NATSJoinFile, true)
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "keep the join: ")
				s.fs = base
				old("tls://old:4222?token=t")
			},
		},
		{
			name:  "when an older build saved the join with no hash, it uses the join and adds the hash",
			setup: func() { earlier("") },
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"tls://old:4222"}, got.Agent.NATS.URLs)
				data, err := avfs.ReadFile(s.fs, "/pki/"+agent.NATSJoinFile)
				s.Require().NoError(err)
				s.Contains(string(data), joinHash(s.cfg.Agent.Join))
			},
		},
		{
			name: "when the hash of an older join cannot be saved, it uses the join and logs it",
			setup: func() {
				earlier("")
				s.fs = failOn(s.fs, avfs.FnRename, "/"+agent.NATSJoinFile, true)
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"tls://old:4222"}, got.Agent.NATS.URLs)
				s.Contains(logs.String(), "the hash of agent.join is not saved")
			},
		},
		{
			name: "when the saved join of an earlier version has no urls the agent joins again",
			setup: func() {
				saved, err := json.Marshal(
					map[string]any{"scheme": "nats", "host": "hub", "port": 4222},
				)
				s.Require().NoError(err)
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/pki/"+agent.NATSJoinFile, saved, 0o600))
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"nats://hub:4222"}, got.Agent.NATS.URLs)
			},
		},
		{
			name: "when the string names three servers the agent keeps each",
			setup: func() {
				s.cfg.Agent.Join = "nats://nats-1.example.com:4222,nats-2.example.com:4222," +
					"[2001:db8::3]:4222?token=osapi_jt_t1.secret&user=join&pass=jp"
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					"nats://nats-1.example.com:4222",
					"nats://nats-2.example.com:4222",
					"nats://[2001:db8::3]:4222",
				}, got.Agent.NATS.URLs)
			},
		},
		{
			name: "when the string has a user it connects as the user",
			setup: func() {
				use(
					id,
					connects(
						natsclient.AuthOptions{
							AuthType: natsclient.UserPassAuth,
							Username: "join",
							Password: "jp",
						},
						"_INBOX_join_join",
					),
				)
			},
			validateFunc: func(_ config.Config, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the string has no user it connects with the token",
			setup: func() {
				s.cfg.Agent.Join = "nats://hub:4222?token=osapi_jt_t1.secret"
				use(
					id,
					connects(
						natsclient.AuthOptions{
							AuthType: natsclient.TokenAuth,
							Token:    "osapi_jt_t1.secret",
						},
						"_INBOX_join_t1",
					),
				)
			},
			validateFunc: func(_ config.Config, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the string has a user and creds it connects with the creds",
			setup: func() {
				user, err := nkeys.CreateUser()
				s.Require().NoError(err)
				userKey, err := user.PublicKey()
				s.Require().NoError(err)
				seed, err := user.Seed()
				s.Require().NoError(err)
				account, err := nkeys.CreateAccount()
				s.Require().NoError(err)
				token, err := jwt.NewUserClaims(userKey).Encode(account)
				s.Require().NoError(err)
				creds, err := jwt.FormatUserConfig(token, seed)
				s.Require().NoError(err)
				s.cfg.Agent.Join += "&creds=" + base64.RawURLEncoding.EncodeToString(creds)
				use(
					id,
					connects(
						natsclient.AuthOptions{AuthType: natsclient.CredsAuth, Creds: creds},
						"_INBOX_join_"+userKey,
					),
				)
			},
			validateFunc: func(_ config.Config, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the creds of the string are not creds it sends no join",
			setup: func() {
				s.cfg.Agent.Join += "&creds=" + base64.RawURLEncoding.EncodeToString(
					[]byte("not creds"),
				)
				use(
					id,
					func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
						s.Fail("no join is sent")

						return nil, nil
					},
				)
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "the ID of the NATS user")
			},
		},
		{
			name: "when a tls join pins the server it trusts the certificate after",
			setup: func() {
				cert := selfSigned(s.T())
				sum := sha256.Sum256(cert.Raw)
				s.cfg.Agent.Join = "tls://hub:4222?token=t&ns=prod&fp=SHA256:" +
					hex.EncodeToString(sum[:])
				use(
					id,
					func(_ context.Context, _ *slog.Logger, opts *natsclient.Options, subject string, _ []byte) ([]byte, error) {
						s.Equal("prod.join.request", subject)
						verify := opts.TLS.VerifyConnection
						// A server with no certificate fails the pin.
						s.Error(verify(tls.ConnectionState{}))
						s.Require().
							NoError(verify(tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}))

						return json.Marshal(pki.JoinReply{ControllerPublicKey: make([]byte, 32)})
					},
				)
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("prod", got.Agent.NATS.Namespace)
				s.Equal("none", got.Agent.NATS.Auth.Type)
				s.True(got.Agent.NATS.TLS.Enabled)
				s.Equal("/pki/nats-join-ca.pem", got.Agent.NATS.TLS.CAFile)
				s.Equal("-rw-r-----", mode("/pki/nats-join-ca.pem"))
			},
		},
		{
			name: "when the string has an empty ns it wins over the config's namespace",
			setup: func() {
				cert := selfSigned(s.T())
				sum := sha256.Sum256(cert.Raw)
				s.cfg.Agent.Join = "tls://hub:4222?token=t&ns=&fp=SHA256:" + hex.EncodeToString(
					sum[:],
				)
				use(id, pinned("join.request"))
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Empty(got.Agent.NATS.Namespace)
			},
		},
		{
			// A server sends its chain: the leaf and the certificates above
			// it. The agent dials 192.0.2.1, and checks the name of the
			// certificate. No CA is kept, so a renewal of the leaf changes
			// nothing.
			name: "when a trusted CA issued the certificate it uses the system's roots and its name",
			setup: func() {
				ca, leaf := issued(s.T(), "hub.example.ts.net")
				trust(ca)
				tlsJoin([]*x509.Certificate{leaf, ca})
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.True(got.Agent.NATS.TLS.Enabled)
				s.Empty(got.Agent.NATS.TLS.CAFile)
				s.Equal("hub.example.ts.net", got.Agent.NATS.TLS.ServerName)
				_, err = s.fs.Stat("/pki/nats-join-ca.pem")
				s.Error(err)
			},
		},
		{
			name: "when no trusted CA issued the certificate it uses the leaf it pinned",
			setup: func() {
				trust()
				_, leaf := issued(s.T(), "hub.example.ts.net")
				tlsJoin([]*x509.Certificate{leaf})
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("/pki/nats-join-ca.pem", got.Agent.NATS.TLS.CAFile)
				s.Empty(got.Agent.NATS.TLS.ServerName)
			},
		},
		{
			name: "when the agent has its own server_name and ca_file they win",
			setup: func() {
				ca, leaf := issued(s.T(), "hub.example.ts.net")
				trust(ca)
				s.cfg.Agent.NATS.TLS = config.ClientTLS{
					ServerName:  "nats.lab",
					CAFile:      "/etc/osapi/ca.pem",
					Fingerprint: "SHA256:00",
				}
				tlsJoin([]*x509.Certificate{leaf})
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("nats.lab", got.Agent.NATS.TLS.ServerName)
				s.Equal("/etc/osapi/ca.pem", got.Agent.NATS.TLS.CAFile)
				s.Equal("SHA256:00", got.Agent.NATS.TLS.Fingerprint)
			},
		},
		{
			name: "when the agent has its own fingerprint it keeps no certificate of the join",
			setup: func() {
				trust()
				s.cfg.Agent.NATS.TLS = config.ClientTLS{Fingerprint: "SHA256:00"}
				_, leaf := issued(s.T(), "hub.example.ts.net")
				tlsJoin([]*x509.Certificate{leaf})
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("SHA256:00", got.Agent.NATS.TLS.Fingerprint)
				s.Empty(got.Agent.NATS.TLS.CAFile)
				_, err = s.fs.Stat("/pki/nats-join-ca.pem")
				s.Error(err)
			},
		},
		{
			name: "when a tls join carries a CA and a name the agent trusts them, not a leaf",
			setup: func() {
				ca, leaf = issued(s.T(), "nats.example.com")
				s.cfg.Agent.Join = "tls://192.0.2.1:4222,192.0.2.2:4222?token=t&sn=nats.example.com&ca=" +
					base64.RawURLEncoding.EncodeToString(
						ca.Raw,
					)
				use(
					id,
					func(_ context.Context, _ *slog.Logger, opts *natsclient.Options, _ string, data []byte) ([]byte, error) {
						dialed = opts

						return sealedReply(admitted, data)
					},
				)
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				// A certificate of the CA for the name verifies, with no pin.
				s.Equal("nats.example.com", dialed.TLS.ServerName)
				s.False(dialed.TLS.InsecureSkipVerify)
				_, err = leaf.Verify(x509.VerifyOptions{
					DNSName: dialed.TLS.ServerName, Roots: dialed.TLS.RootCAs,
				})
				s.NoError(err)
				s.Equal("nats.example.com", got.Agent.NATS.TLS.ServerName)
				pemCA, err := avfs.ReadFile(s.fs, got.Agent.NATS.TLS.CAFile)
				s.Require().NoError(err)
				s.Equal(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw}), pemCA)
			},
		},
		{
			name: "when a tls join has sn and no ca it trusts the system's roots, also for a renewed leaf",
			setup: func() {
				root, rootKey := newRoot(s.T())
				trust(root)
				ca, leaf = underRoot(s.T(), root, rootKey, "hub.example.ts.net")
				// The renewal: a leaf from a second intermediate of the root.
				renewedCA, renewed = underRoot(s.T(), root, rootKey, "hub.example.ts.net")
				s.cfg.Agent.Join = "tls://192.0.2.1:4222?token=t&sn=hub.example.ts.net"
				use(
					id,
					func(_ context.Context, _ *slog.Logger, opts *natsclient.Options, _ string, data []byte) ([]byte, error) {
						dialed = opts

						return sealedReply(admitted, data)
					},
				)
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				// The agent dials the address, and checks the name.
				s.Equal("hub.example.ts.net", dialed.TLS.ServerName)
				for _, c := range [][2]*x509.Certificate{{leaf, ca}, {renewed, renewedCA}} {
					inter := x509.NewCertPool()
					inter.AddCert(c[1])
					_, err := c[0].Verify(x509.VerifyOptions{
						DNSName:       dialed.TLS.ServerName,
						Roots:         dialed.TLS.RootCAs,
						Intermediates: inter,
					})
					s.NoError(err)
				}
				// It keeps the name, and no CA: the system's roots stay its roots.
				s.Equal("hub.example.ts.net", got.Agent.NATS.TLS.ServerName)
				s.Empty(got.Agent.NATS.TLS.CAFile)
			},
		},
		{
			name: "when a tls join has a ca that is not a certificate it is an error",
			setup: func() {
				s.cfg.Agent.Join = "tls://hub:4222?token=t&ca=bm90IGRlcg"
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "is not nats://")
			},
		},
		{
			name: "when a join has no port it is an error",
			setup: func() {
				s.cfg.Agent.Join = "nats://hub?token=t"
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "is not nats://")
			},
		},
		{
			name: "when a join has no token it is an error",
			setup: func() {
				s.cfg.Agent.Join = "nats://hub:4222"
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "is not nats://")
			},
		},
		{
			name: "when the creds are not base64 it is an error",
			setup: func() {
				s.cfg.Agent.Join = "nats://hub:4222?token=t&creds=%25%25"
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "is not nats://")
			},
		},
		{
			name: "when the host has no machine ID it is an error",
			setup: func() {
				use(func(avfs.VFS, string) (*identity.Identity, error) {
					return nil, errors.New("no machine-id")
				}, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "no machine-id")
			},
		},
		{
			name: "when the keys cannot be made it is an error",
			setup: func() {
				s.Require().NoError(s.fs.RemoveAll("/pki"))
				s.Require().NoError(avfs.WriteFile(s.fs, "/pki", nil, 0o600))
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "load or make the agent's keys")
			},
		},
		{
			name: "when the server does not answer it is an error",
			setup: func() {
				use(
					id,
					func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
						return nil, nats.ErrTimeout
					},
				)
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "nats://hub:4222: nats: timeout")
			},
		},
		{
			name: "when the reply is not JSON it is an error",
			setup: func() {
				use(
					id,
					func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
						return []byte("{"), nil
					},
				)
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "the reply of the join")
			},
		},
		{
			name: "when the token does not admit it is an error",
			setup: func() {
				use(
					id,
					func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
						return json.Marshal(pki.JoinReply{Error: "join token has expired"})
					},
				)
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "join over NATS: join token has expired")
			},
		},
		{
			name: "when the controller key cannot be kept it is an error",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/pki/"+agent.EnrolledControllerKey+"/x", 0o700))
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "join over NATS: ")
			},
		},
		{
			// The token is spent, so the agent says to use a new one, and
			// keeps no controller key of a join that it did not keep.
			name: "when the join cannot be kept it says to join again and keeps no controller key",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/pki/"+agent.NATSJoinFile+"/x", 0o700))
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "the controller spent the token, so join again with a new one")
				_, statErr := s.fs.Stat("/pki/" + agent.EnrolledControllerKey)
				s.ErrorIs(statErr, fs.ErrNotExist)
			},
		},
		{
			name: "when the password of the reply is not sealed to the agent, it keeps nothing",
			setup: func() {
				use(
					id,
					func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
						return json.Marshal(admitted)
					},
				)
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "the password of the join: open the job key")
				_, statErr := s.fs.Stat("/pki/" + agent.EnrolledControllerKey)
				s.ErrorIs(statErr, fs.ErrNotExist)
			},
		},
		{
			name: "when it joins in operator mode it connects with the bootstrap creds and keeps its own",
			setup: func() {
				acct, err := nkeys.CreateAccount()
				s.Require().NoError(err)
				boot, err := nkeys.CreateUser()
				s.Require().NoError(err)
				bootPub, err := boot.PublicKey()
				s.Require().NoError(err)
				bootSeed, err := boot.Seed()
				s.Require().NoError(err)
				bootJWT, err := jwt.NewUserClaims(bootPub).Encode(acct)
				s.Require().NoError(err)
				bootCreds, err := jwt.FormatUserConfig(bootJWT, bootSeed)
				s.Require().NoError(err)
				s.cfg.Agent.Join = "nats://hub:4222?token=t&creds=" +
					base64.RawURLEncoding.EncodeToString(bootCreds)
				use(id, operatorJoin(acct, true))
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal(
					config.NATSAuth{Type: "creds", CredsFile: "/pki/nats.creds"},
					got.Agent.NATS.Auth,
				)
				s.Equal("-rw-------", mode("/pki/nats.creds"))
				// The agent's seed is in its creds.
				creds, err := avfs.ReadFile(s.fs, "/pki/nats.creds")
				s.Require().NoError(err)
				_, err = jwt.ParseDecoratedNKey(creds)
				s.NoError(err)
			},
		},
		{
			name: "when the JWT of an operator join is not one it is an error",
			setup: func() {
				use(id, s.reply(pki.JoinReply{
					ControllerPublicKey: make([]byte, 32),
					NATS:                pki.JoinNATS{JWT: "not-a-jwt"},
				}, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "the JWT of the join")
			},
		},
		{
			name: "when the creds of an operator join cannot be kept it is an error",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/pki/nats.creds/x", 0o700))
				acct, err := nkeys.CreateAccount()
				s.Require().NoError(err)
				use(id, operatorJoin(acct, false))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "join over NATS: ")
				s.NotContains(err.Error(), "the JWT of the join")
			},
		},
		{
			name:  "when the server has auth callout the agent keeps its own user key and connects with it",
			setup: func() { use(id, callout) },
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("nkey", got.Agent.NATS.Auth.Type)
				s.Equal("/pki/nats-user.nk", got.Agent.NATS.Auth.NKeyFile)
				s.Equal("-rw-------", mode("/pki/nats-user.nk"))
			},
		},
		{
			name: "when the user key of an auth callout join cannot be kept it is an error",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/pki/nats-user.nk/x", 0o700))
				use(id, callout)
			},
			validateFunc: func(_ config.Config, err error) {
				s.Error(err)
			},
		},
		{
			name: "when the user nkey cannot be made it is an error",
			setup: func() {
				agent.SetNewNATSUser(func() ([]byte, string, error) {
					return nil, "", errors.New("no entropy")
				})
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "no entropy")
			},
		},
		{
			name: "when the agent has its own labels the token's win for each key that it sets",
			setup: func() {
				s.cfg.Agent.Labels = map[string]string{"group": "db", "tier": "edge"}
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal(
					map[string]string{"group": "web", "dc": "east", "tier": "edge"},
					got.Agent.Labels,
				)
				s.Equal(map[string]string{"group": "db", "tier": "edge"}, s.cfg.Agent.Labels)
			},
		},
		{
			name: "when the saved join is not JSON it joins again",
			setup: func() {
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/pki/"+agent.NATSJoinFile, []byte("{"), 0o600))
				use(id, s.reply(admitted, "osapi.join.request"))
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("agent", got.Agent.NATS.Auth.Username)
			},
		},
		{
			name:  "when it joins a real NATS server it keeps the user",
			setup: func() { server(true, &admitted) },
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("agent", got.Agent.NATS.Auth.Username)
			},
		},
		{
			name: "when it joins a real NATS server the request is a span of nats-client with no secret",
			setup: func() {
				recorder = tracetest.NewSpanRecorder()
				previous := otel.GetTracerProvider()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
				)
				s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
				server(true, &admitted)
				s.cfg.Agent.Join += "-secret&user=join&pass=jp-secret"
			},
			validateFunc: func(_ config.Config, err error) {
				s.Require().NoError(err)
				names := make([]string, 0, len(recorder.Ended()))
				for _, sp := range recorder.Ended() {
					names = append(names, sp.Name())
					for _, a := range sp.Attributes() {
						s.NotContains(a.Value.String(), "secret")
					}
				}
				s.Contains(names, "nats.request")
			},
		},
		{
			name:  "when no controller answers on the server it is an error",
			setup: func() { server(false, nil) },
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "no responders")
			},
		},
		{
			name:    "when its ctx ends before a controller answers the join ends",
			setup:   func() { server(true, nil) },
			timeout: 100 * time.Millisecond,
			validateFunc: func(_ config.Config, err error) {
				s.ErrorIs(err, context.DeadlineExceeded)
			},
		},
		{
			name: "when the server is not there it is an error",
			setup: func() {
				s.cfg.Agent.Join = "nats://127.0.0.1:1?token=t"
				use(id, nil)
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "nats://127.0.0.1:1: ")
			},
		},
		{
			// followNATSCert keeps the certificate of a rotation in the file.
			name: "when a rotation changed the certificate, a start keeps the new one",
			setup: func() {
				s.cfg.Agent.Join = "tls://hub:4222?token=t&fp=SHA256:00"
				saved, err := json.Marshal(
					map[string]any{"urls": []string{"tls://hub:4222"}, "ca": "joined"},
				)
				s.Require().NoError(err)
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/pki/"+agent.NATSJoinFile, saved, 0o600))
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/pki/nats-join-ca.pem", []byte("rotated"), 0o640))
			},
			validateFunc: func(got config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("/pki/nats-join-ca.pem", got.Agent.NATS.TLS.CAFile)
				data, err := avfs.ReadFile(s.fs, "/pki/nats-join-ca.pem")
				s.Require().NoError(err)
				s.Equal("rotated", string(data))
			},
		},
		{
			name: "when the agent joins again, it replaces the certificate of its earlier join",
			setup: func() {
				trust()
				_, leaf = issued(s.T(), "hub.example.ts.net")
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/pki/nats-join-ca.pem", []byte("earlier"), 0o640))
				tlsJoin([]*x509.Certificate{leaf})
			},
			validateFunc: func(_ config.Config, err error) {
				s.Require().NoError(err)
				data, err := avfs.ReadFile(s.fs, "/pki/nats-join-ca.pem")
				s.Require().NoError(err)
				s.Equal(string(pem.EncodeToMemory(
					&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})), string(data))
			},
		},
		{
			name: "when the certificate of an earlier join cannot be removed, it keeps no join",
			setup: func() {
				trust()
				_, leaf = issued(s.T(), "hub.example.ts.net")
				s.Require().NoError(s.fs.MkdirAll("/pki/nats-join-ca.pem/x", 0o700))
				tlsJoin([]*x509.Certificate{leaf})
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "keep the join: ")
				_, statErr := s.fs.Stat("/pki/" + agent.NATSJoinFile)
				s.ErrorIs(statErr, fs.ErrNotExist)
				_, statErr = s.fs.Stat("/pki/" + agent.EnrolledControllerKey)
				s.ErrorIs(statErr, fs.ErrNotExist)
			},
		},
		{
			name: "when the certificate cannot be read, it is an error and the file stays",
			setup: func() {
				s.cfg.Agent.Join = "tls://hub:4222?token=t&fp=SHA256:00"
				saved, err := json.Marshal(
					map[string]any{"urls": []string{"tls://hub:4222"}, "ca": "joined"},
				)
				s.Require().NoError(err)
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/pki/"+agent.NATSJoinFile, saved, 0o600))
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/pki/nats-join-ca.pem", []byte("rotated"), 0o640))
				base = s.fs
				s.fs = failOn(s.fs, avfs.FnOpenFile, "/nats-join-ca.pem")
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "permission denied")
				data, err := avfs.ReadFile(base, "/pki/nats-join-ca.pem")
				s.Require().NoError(err)
				s.Equal("rotated", string(data))
			},
		},
		{
			name: "when the certificate cannot be written it is an error",
			setup: func() {
				s.cfg.Agent.Join = "tls://hub:4222?token=t&fp=SHA256:00"
				saved, err := json.Marshal(
					map[string]any{"urls": []string{"tls://hub:4222"}, "ca": "x"},
				)
				s.Require().NoError(err)
				s.Require().
					NoError(avfs.WriteFile(s.fs, "/pki/"+agent.NATSJoinFile, saved, 0o600))
				s.fs = failOn(s.fs, avfs.FnRename, "/nats-join-ca.pem", true)
			},
			validateFunc: func(_ config.Config, err error) {
				s.ErrorContains(err, "permission denied")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setup()
			ctx := context.Background()
			if tt.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tt.timeout)
				s.T().Cleanup(cancel)
			}

			got, err := agent.ExportJoinNATS(ctx, slog.Default(), s.fs, s.cfg)

			tt.validateFunc(got, err)
		})
	}
}

// selfSigned is a self-signed certificate.
// issued is a CA and a leaf for name that it signed.
func issued(
	t *testing.T,
	name string,
) (*x509.Certificate, *x509.Certificate) {
	t.Helper()
	caPub, caPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(
			2,
		),
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caPub, caPriv)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(
			3,
		),
		NotBefore:   time.Now().Add(-time.Hour),
		NotAfter:    time.Now().Add(time.Hour),
		DNSNames:    []string{name},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, pub, caPriv)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}

	return ca, leaf
}

func selfSigned(
	t *testing.T,
) *x509.Certificate {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}

	return cert
}

// newRoot is a root CA and its key.
func newRoot(
	t *testing.T,
) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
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
	if err != nil {
		t.Fatal(err)
	}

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
	if err != nil {
		t.Fatal(err)
	}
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
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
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
	if err != nil {
		t.Fatal(err)
	}

	return inter, leaf
}

func (s *NATSJoinPublicTestSuite) TearDownSubTest() {
	agent.ResetJoinNATSFns()
	agent.ResetJoinRoots()
	agent.ResetNewNATSUser()
}

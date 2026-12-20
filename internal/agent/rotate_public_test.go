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
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pki"
)

type RotatePublicTestSuite struct {
	suite.Suite
}

// TestLoadAgentKeys checks that the agent finishes a rotation that stopped
// between the renames of Promote before it loads its keys, so it does not
// sign with the private key of one pair and the public key of the other.
func (s *RotatePublicTestSuite) TestLoadAgentKeys() {
	moves := [][2]string{
		{"/keys/agent.next.kkey", "/keys/agent.kkey"},
		{"/keys/agent.next.skey", "/keys/agent.skey"},
		{"/keys/agent.next.pub", "/keys/agent.pub"},
	}
	tests := []struct {
		name    string
		moved   []int
		garbage bool
		wantNew bool
		wantErr string
	}{
		{name: "with no rotation it loads the keys"},
		{
			name:  "after the private key moved it finishes the rotation",
			moved: []int{0, 1}, wantNew: true,
		},
		{
			name:  "after the encryption key moved it finishes the rotation",
			moved: []int{0}, wantNew: true,
		},
		{
			name: "a next public key that does not decode is the error", garbage: true,
			wantErr: "finish the rotation of the agent's keys",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs := memfs.New()
			s.Require().NoError(fs.MkdirAll("/keys", 0o700))
			old := pki.New(fs, "/keys", "agent", pki.WithEncryptionKey())
			s.Require().NoError(old.LoadOrGenerate(context.Background()))
			want := old.PublicKey()
			if tt.moved != nil || tt.garbage {
				next, err := old.Next(context.Background())
				s.Require().NoError(err)
				want = next.PublicKey()
			}
			for _, i := range tt.moved {
				s.Require().NoError(fs.Rename(moves[i][0], moves[i][1]))
			}
			if tt.garbage {
				s.Require().NoError(fs.WriteFile("/keys/agent.next.pub", []byte("nope"), 0o600))
			}

			keys := pki.New(fs, "/keys", "agent", pki.WithEncryptionKey())
			err := agent.ExportLoadAgentKeys(
				context.Background(), slog.Default(), keys,
				func() error { return keys.LoadOrGenerate(context.Background()) },
			)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(want, keys.PublicKey())
			pair, err := keys.PrivateKey().Public()
			s.Require().NoError(err)
			s.Equal(keys.PublicKey(), pair, "the agent signs with the pair of its public key")
			if tt.wantNew {
				s.NotEqual(old.PublicKey(), keys.PublicKey())
			}
		})
	}
}

func TestRotatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(RotatePublicTestSuite))
}

// failOn is fs, failing fn on a path that ends with suffix, or that holds
// it when anywhere is true.
func failOn(
	fs avfs.VFS,
	fn avfs.FnVFS,
	suffix string,
	anywhere ...bool,
) avfs.VFS {
	vfs := failfs.New(fs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, f avfs.FnVFS, fp *failfs.FailParam) error {
		match := strings.HasSuffix(fp.Path, suffix)
		if len(anywhere) > 0 && anywhere[0] {
			match = strings.Contains(fp.Path, suffix)
		}
		if f == fn && match {
			return errors.New("permission denied")
		}

		return nil
	})

	return vfs
}

// identityOf is the identity of a host with machine ID m-1.
func identityOf(avfs.VFS, string) (*identity.Identity, error) {
	return &identity.Identity{MachineID: "m-1", Hostname: "web-01"}, nil
}

func (s *RotatePublicTestSuite) TestRotateKey() {
	// keys makes the agent's keys in /pki, with a saved join over tls when
	// joined is true, and returns the file system and the keys. The join
	// trusts the system's roots for a name, or a pinned CA when ca is true.
	keys := func(joined bool, ca bool) (avfs.VFS, *pki.Manager) {
		fs := memfs.New()
		s.Require().NoError(fs.MkdirAll("/pki", 0o700))
		m := pki.New(fs, "/pki", "agent", pki.WithEncryptionKey())
		s.Require().NoError(m.LoadOrGenerate(context.Background()))
		if joined {
			join := map[string]any{
				"urls": []string{"tls://hub:4222"}, "namespace": "osapi",
				"creds_file": "/pki/nats.creds", "server_name": "hub.example.com",
			}
			if ca {
				join["ca"] = "PEM"
			}
			saved, err := json.Marshal(join)
			s.Require().NoError(err)
			s.Require().NoError(avfs.WriteFile(fs, "/pki/"+agent.NATSJoinFile, saved, 0o600))
			// The creds of the agent's user, which its inbox names.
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
			s.Require().NoError(avfs.WriteFile(fs, "/pki/nats.creds", creds, 0o600))
		}

		return fs, m
	}
	static := config.Config{Agent: config.AgentConfig{
		Hostname: "web-01",
		PKI:      config.AgentPKI{KeyDir: "/pki"},
		NATS: config.NATSConnection{
			URLs: []string{"nats://nats.example.com:4222"},
			Auth: config.NATSAuth{Type: "user_pass", Username: "agent", Password: "pw"},
		},
	}}
	// taken is a controller that takes the rotation, after it checks it
	// against old, the keys that it admitted, and checks that the agent
	// connects to url, with TLS when tls is true, as auth.
	taken := func(
		old *pki.Manager,
		url string,
		tls bool,
		auth natsclient.AuthOptions,
		wantSubject string,
	) func(
		context.Context, *slog.Logger, *natsclient.Options, string, []byte,
	) ([]byte, error) {
		return func(_ context.Context, _ *slog.Logger, opts *natsclient.Options, subject string, data []byte) ([]byte, error) {
			s.Equal([]string{url}, opts.URLs)
			s.Equal("osapi-agent-rotate", opts.Name)
			s.Equal(tls, opts.TLS != nil)
			s.Equal(auth, opts.Auth)
			s.Equal(wantSubject, subject)
			var req pki.RotateRequest
			s.Require().NoError(json.Unmarshal(data, &req))
			s.Equal("m-1", req.MachineID)
			s.True(req.Verify(old.PublicKey()))

			return json.Marshal(pki.RotateReply{
				Fingerprint: pki.FingerprintOfKeys(req.PublicKey, req.EncryptionKey),
			})
		}
	}
	userPass := natsclient.AuthOptions{
		AuthType: natsclient.UserPassAuth,
		Username: "agent",
		Password: "pw",
	}
	refused := func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
		return json.Marshal(pki.RotateReply{Error: "the machine is not admitted"})
	}

	tests := []struct {
		name    string
		joined  bool
		ca      bool
		noKeys  bool
		fs      func(avfs.VFS) avfs.VFS
		cfg     func(config.Config) config.Config
		id      func(avfs.VFS, string) (*identity.Identity, error)
		request func(old *pki.Manager) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error)
		wantErr string
		// wantNext is whether the new keys stay in agent.next.* after, and
		// wantRotated whether they are the agent's keys.
		wantNext    bool
		wantRotated bool
		isRefused   bool
	}{
		{
			name:   "an agent that joined over tls rotates, as it connects",
			joined: true,
			request: func(old *pki.Manager) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
				return taken(old, "tls://hub:4222", true, natsclient.AuthOptions{
					AuthType:  natsclient.CredsAuth,
					CredsFile: "/pki/nats.creds",
				}, "osapi.join.rotate")
			},
			wantRotated: true,
		},
		{
			name: "an agent with the NATS user of its config rotates, with no namespace",
			request: func(old *pki.Manager) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
				return taken(old, "nats://nats.example.com:4222", false, userPass, "join.rotate")
			},
			wantRotated: true,
		},
		{
			name:    "an agent with no keys",
			noKeys:  true,
			wantErr: "the agent makes them at its first start",
		},
		{
			name:    "the new keys cannot be made",
			fs:      func(fs avfs.VFS) avfs.VFS { return failOn(fs, avfs.FnOpenFile, ".next.skey") },
			wantErr: "make the new keys",
		},
		{
			name: "the identity of the machine cannot be read",
			id: func(avfs.VFS, string) (*identity.Identity, error) {
				return nil, errors.New("no machine-id")
			},
			wantErr:  "the identity of this machine: no machine-id",
			wantNext: true,
		},
		{
			name:     "the certificate of the saved join cannot be written",
			joined:   true,
			ca:       true,
			fs:       func(fs avfs.VFS) avfs.VFS { return failOn(fs, avfs.FnRename, "nats-join-ca.pem", true) },
			wantErr:  "permission denied",
			wantNext: true,
		},
		{
			name: "the TLS of the config does not load",
			cfg: func(c config.Config) config.Config {
				c.Agent.NATS.TLS = config.ClientTLS{Enabled: true, CAFile: "/nonexistent/ca.pem"}

				return c
			},
			wantErr:  "nats tls",
			wantNext: true,
		},
		{
			name: "the controller does not answer: the new keys stay for a second rotation",
			request: func(*pki.Manager) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
				return func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
					return nil, nats.ErrTimeout
				}
			},
			wantErr:  "a second rotation sends them again",
			wantNext: true,
		},
		{
			name: "a reply that is not JSON",
			request: func(*pki.Manager) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
				return func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
					return []byte("{"), nil
				}
			},
			wantErr:  "the reply of the rotation",
			wantNext: true,
		},
		{
			name: "the controller refuses: the new keys are removed",
			request: func(*pki.Manager) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
				return refused
			},
			wantErr:   "the controller refused the rotation: the machine is not admitted",
			isRefused: true,
		},
		{
			name: "the controller refuses, and the new keys cannot be removed",
			fs:   func(fs avfs.VFS) avfs.VFS { return failOn(fs, avfs.FnRemove, ".next.skey") },
			request: func(*pki.Manager) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
				return refused
			},
			wantErr:   "the controller refused the rotation",
			isRefused: true,
			wantNext:  true,
		},
		{
			name: "the controller takes the keys, and they cannot be moved in place",
			fs:   func(fs avfs.VFS) avfs.VFS { return failOn(fs, avfs.FnRename, ".next.kkey") },
			request: func(old *pki.Manager) func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
				return taken(old, "nats://nats.example.com:4222", false, userPass, "join.rotate")
			},
			wantErr:  "run the rotation again to move them in place",
			wantNext: true,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			base, old := keys(tt.joined, tt.ca)
			if tt.noKeys {
				base = memfs.New()
			}
			fs := base
			if tt.fs != nil {
				fs = tt.fs(base)
			}
			cfg := static
			if tt.cfg != nil {
				cfg = tt.cfg(cfg)
			}
			id := tt.id
			if id == nil {
				id = identityOf
			}
			var req func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error)
			if tt.request != nil {
				req = tt.request(old)
			} else {
				req = func(context.Context, *slog.Logger, *natsclient.Options, string, []byte) ([]byte, error) {
					s.Fail("no request is sent")

					return nil, nil
				}
			}
			agent.SetJoinNATSFns(id, req)

			fp, err := agent.RotateKey(context.Background(), slog.Default(), fs, cfg)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)
				s.Equal(tt.isRefused, errors.Is(err, agent.ErrRotateRefused))
			} else {
				s.Require().NoError(err)
			}
			if tt.noKeys {
				return
			}
			after := pki.New(base, "/pki", "agent", pki.WithEncryptionKey())
			s.Require().NoError(after.Load())
			s.Equal(tt.wantRotated, after.Fingerprint() != old.Fingerprint())
			if tt.wantRotated {
				s.Equal(after.Fingerprint(), fp)
			}
			_, statErr := base.Stat("/pki/agent.next.skey")
			s.Equal(tt.wantNext, statErr == nil)
		})
	}
}

func (s *RotatePublicTestSuite) TestNATSDialOptions() {
	// The agent's key and creds, from which its inbox takes its ID.
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll("/pki", 0o700))
	user, err := nkeys.CreateUser()
	s.Require().NoError(err)
	userKey, err := user.PublicKey()
	s.Require().NoError(err)
	seed, err := user.Seed()
	s.Require().NoError(err)
	s.Require().NoError(avfs.WriteFile(fs, "/pki/agent.nk", seed, 0o600))
	account, err := nkeys.CreateAccount()
	s.Require().NoError(err)
	token, err := jwt.NewUserClaims(userKey).Encode(account)
	s.Require().NoError(err)
	creds, err := jwt.FormatUserConfig(token, seed)
	s.Require().NoError(err)
	s.Require().NoError(avfs.WriteFile(fs, "/pki/nats.creds", creds, 0o600))
	tests := []struct {
		name         string
		conn         config.NATSConnection
		validateFunc func(url string, opts *natsclient.Options, err error)
	}{
		{
			name: "no auth",
			conn: config.NATSConnection{URLs: []string{"nats://[::1]:4222"}},
			validateFunc: func(url string, opts *natsclient.Options, err error) {
				s.Require().NoError(err)
				s.Equal("nats://[::1]:4222", url)
				s.Equal(&natsclient.Options{
					URLs:        []string{"nats://[::1]:4222"},
					Name:        "osapi-agent-rotate",
					Auth:        natsclient.AuthOptions{AuthType: natsclient.NoAuth},
					InboxPrefix: "_INBOX_agent_",
				}, opts)
			},
		},
		{
			name: "a user and password, with TLS",
			conn: config.NATSConnection{
				URLs: []string{"tls://hub:4222"}, TLS: config.ClientTLS{Enabled: true},
				Auth: config.NATSAuth{Type: "user_pass", Username: "agent", Password: "pw"},
			},
			validateFunc: func(url string, opts *natsclient.Options, err error) {
				s.Require().NoError(err)
				s.Equal("tls://hub:4222", url)
				s.NotNil(opts.TLS)
				s.Equal(natsclient.AuthOptions{
					AuthType: natsclient.UserPassAuth,
					Username: "agent",
					Password: "pw",
				}, opts.Auth)
				s.Equal("_INBOX_agent_agent", opts.InboxPrefix)
			},
		},
		{
			name: "an nkey",
			conn: config.NATSConnection{
				URLs: []string{"nats://hub:4222"},
				Auth: config.NATSAuth{Type: "nkey", NKeyFile: "/pki/agent.nk"},
			},
			validateFunc: func(url string, opts *natsclient.Options, err error) {
				s.Require().NoError(err)
				s.Equal("nats://hub:4222", url)
				s.Equal(
					natsclient.AuthOptions{
						AuthType: natsclient.NKeyAuth,
						NKeyFile: "/pki/agent.nk",
					},
					opts.Auth,
				)
				s.Equal("_INBOX_agent_"+userKey, opts.InboxPrefix)
			},
		},
		{
			name: "a creds file",
			conn: config.NATSConnection{
				URLs: []string{"nats://hub:4222"},
				Auth: config.NATSAuth{Type: "creds", CredsFile: "/pki/nats.creds"},
			},
			validateFunc: func(url string, opts *natsclient.Options, err error) {
				s.Require().NoError(err)
				s.Equal("nats://hub:4222", url)
				s.Equal(
					natsclient.AuthOptions{
						AuthType:  natsclient.CredsAuth,
						CredsFile: "/pki/nats.creds",
					},
					opts.Auth,
				)
				s.Equal("_INBOX_agent_"+userKey, opts.InboxPrefix)
			},
		},
		{
			name: "an nkey file that is not there",
			conn: config.NATSConnection{
				URLs: []string{"nats://hub:4222"},
				Auth: config.NATSAuth{Type: "nkey", NKeyFile: "/pki/none.nk"},
			},
			validateFunc: func(_ string, _ *natsclient.Options, err error) {
				s.ErrorContains(err, "the ID of the NATS user")
			},
		},
		{
			name: "a TLS config that does not load",
			conn: config.NATSConnection{
				URLs: []string{"nats://hub:4222"},
				TLS:  config.ClientTLS{Enabled: true, CAFile: "/nonexistent/ca.pem"},
			},
			validateFunc: func(_ string, _ *natsclient.Options, err error) {
				s.ErrorContains(err, "nats tls")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(agent.ExportNATSDialOptions(fs, tt.conn))
		})
	}
}

func (s *RotatePublicTestSuite) TearDownSubTest() {
	agent.ResetJoinNATSFns()
}

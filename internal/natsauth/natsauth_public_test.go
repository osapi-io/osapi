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

package natsauth_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/jwt/v2"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/natsjwt"
)

type NatsAuthPublicTestSuite struct {
	suite.Suite
	dir string
	cfg config.NATS
}

func TestNatsAuthPublicTestSuite(t *testing.T) {
	suite.Run(t, new(NatsAuthPublicTestSuite))
}

func (s *NatsAuthPublicTestSuite) SetupTest() {
	s.dir = s.T().TempDir()
	s.cfg = config.NATS{Stream: config.NATSStream{Name: "JOBS", Subjects: "jobs.>"}}
}

// mode is the permission bits of the file at path.
func (s *NatsAuthPublicTestSuite) mode(
	path string,
) string {
	info, err := os.Stat(path)
	s.Require().NoError(err)

	return info.Mode().Perm().String()
}

func (s *NatsAuthPublicTestSuite) TestPassword() {
	r, err := natsauth.Password(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
	s.Require().NoError(err)
	names := make([]string, 0, len(r.Files))
	for _, f := range r.Files {
		names = append(names, filepath.Base(f.Path))
		s.Equal("-rw-------", s.mode(f.Path), f.Path)
	}
	s.ElementsMatch(natsauth.PasswordFiles, names)
	y, err := os.ReadFile(filepath.Join(s.dir, natsauth.OsapiConfig))
	s.Require().NoError(err)
	for _, role := range []string{"setup", "controller", "agent", "join"} {
		s.Contains(string(y), "role: "+role)
	}
	s.Contains(r.Server, "allow_responses", "the controller answers requests")
	s.Contains(r.Server, `"osapi.join.request"`)
	_, err = natsserver.ProcessConfigFile(filepath.Join(s.dir, "nats-server.conf"))
	s.NoError(err, "a NATS server reads the block")

	again, err := natsauth.Password(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
	s.Require().NoError(err)
	s.NotEqual(r.Server, again.Server, "each create makes new passwords")
}

func (s *NatsAuthPublicTestSuite) TestOperator() {
	r, err := natsauth.Operator(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
	s.Require().NoError(err)
	names := make([]string, 0, len(r.Files))
	for _, f := range r.Files {
		names = append(names, filepath.Base(f.Path))
		s.Equal("-rw-------", s.mode(f.Path), f.Path)
	}
	s.ElementsMatch(natsauth.OperatorFiles, names)

	opts, err := natsserver.ProcessConfigFile(filepath.Join(s.dir, "resolver.conf"))
	s.Require().NoError(err, "a NATS server reads the resolver file")
	s.Len(opts.TrustedOperators, 1)

	creds, err := os.ReadFile(filepath.Join(s.dir, "agent.creds"))
	s.Require().NoError(err)
	userJWT, err := jwt.ParseDecoratedJWT(creds)
	s.Require().NoError(err)
	uc, err := jwt.DecodeUserClaims(userJWT)
	s.Require().NoError(err)
	s.Contains(uc.Pub.Allow, "osapi.enroll.request")
	s.Zero(uc.Expires)

	y, err := os.ReadFile(filepath.Join(s.dir, natsauth.OsapiConfig))
	s.Require().NoError(err)
	s.Contains(string(y), "signing_key_file: "+filepath.Join(s.dir, "agent-signing.nk"))
	s.Contains(string(y), "join_signing_key_file: "+filepath.Join(s.dir, "join-signing.nk"))
	s.Contains(string(y), "scoped: true")

	// Each signing key that the controller gets is scoped to its role.
	acctJWT := ""
	for _, line := range strings.Split(r.Server, "\n") {
		if f := strings.Fields(
			line,
		); len(f) == 2 && strings.HasPrefix(f[0], "A") &&
			strings.HasSuffix(f[0], ":") {
			acctJWT = f[1]
		}
	}
	ac, err := jwt.DecodeAccountClaims(acctJWT)
	s.Require().NoError(err)
	s.Equal("osapi", ac.Name)
	roles := map[string]jwt.StringList{}
	for _, file := range []string{"agent-signing.nk", "join-signing.nk"} {
		seed, err := os.ReadFile(filepath.Join(s.dir, file))
		s.Require().NoError(err)
		kp, err := nkeys.FromSeed(seed)
		s.Require().NoError(err)
		pub, err := kp.PublicKey()
		s.Require().NoError(err)
		scope, ok := ac.SigningKeys.GetScope(pub)
		s.Require().True(ok, file)
		us := scope.(*jwt.UserScope)
		roles[us.Role] = us.Template.Pub.Allow
	}
	s.Contains(roles["agent"], "osapi.enroll.request")
	s.Equal(jwt.StringList{"osapi.join.request"}, roles["join"])
	s.True(strings.Contains(r.Server, "resolver_preload"))
}

// TestAgentScope connects to a NATS server of an operator setup as the JWT
// of one agent that the scoped key signed, and publishes to the keys of its
// own machine and of another. The server fills in the machine ID from the
// name of the JWT, so it refuses each key of the other machine.
func (s *NatsAuthPublicTestSuite) TestAgentScope() {
	cfg := config.NATS{
		Stream:   config.NATSStream{Name: "JOBS", Subjects: "jobs.>"},
		KV:       config.NATSKV{Bucket: "job-queue"},
		Registry: config.NATSRegistry{Bucket: "agent-registry"},
		State:    config.NATSState{Bucket: "agent-state"},
	}
	_, err := natsauth.Operator(context.Background(), osfs.New(), s.dir, "osapi", cfg)
	s.Require().NoError(err)
	opts, err := natsserver.ProcessConfigFile(filepath.Join(s.dir, "resolver.conf"))
	s.Require().NoError(err)
	opts.Host, opts.Port, opts.NoLog, opts.NoSigs = "127.0.0.1", -1, true, true
	srv, err := natsserver.NewServer(opts)
	s.Require().NoError(err)
	go srv.Start()
	s.Require().True(srv.ReadyForConnections(5 * time.Second))
	defer srv.Shutdown()

	signer, err := natsjwt.Load(filepath.Join(s.dir, "agent-signing.nk"), "")
	s.Require().NoError(err)
	seed, user, err := natsjwt.NewUser()
	s.Require().NoError(err)
	token, err := signer.Mint(user, "m1", bus.Permissions{}, time.Time{})
	s.Require().NoError(err)
	creds, err := natsjwt.Creds(token, seed)
	s.Require().NoError(err)
	path := filepath.Join(s.dir, "m1.creds")
	s.Require().NoError(os.WriteFile(path, creds, 0o600))

	var mu sync.Mutex
	var violations []string
	nc, err := nats.Connect(srv.ClientURL(), nats.UserCredentials(path),
		nats.ErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, err error) {
			mu.Lock()
			defer mu.Unlock()
			violations = append(violations, err.Error())
		}))
	s.Require().NoError(err)
	defer nc.Close()

	own := []string{
		"$KV.osapi-agent-registry.agents.m1",
		"$KV.osapi-job-queue.status.j1.completed.m1.1797798665123456789",
		"$KV.osapi-agent-state.timeline.m1.started.1797798665123456789",
		"$JS.API.CONSUMER.MSG.NEXT.osapi-JOBS.jobs-agent_query_m1",
	}
	other := []string{
		"$KV.osapi-agent-registry.agents.m2",
		"$KV.osapi-job-queue.status.j1.completed.m2.1797798665123456789",
		"$KV.osapi-job-queue.jobs.j1",
		"$KV.osapi-agent-state.drain.m2",
		"$KV.osapi-agent-state.timeline.m2.admitted.1797798665123456789",
		"$JS.API.CONSUMER.DELETE.osapi-JOBS.jobs-agent_query_m2",
	}
	for _, subj := range append(own, other...) {
		s.Require().NoError(nc.Publish(subj, []byte("x")))
		s.Require().NoError(nc.Flush())
	}
	s.Eventually(func() bool {
		mu.Lock()
		defer mu.Unlock()

		return len(violations) >= len(other)
	}, 5*time.Second, 10*time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	s.Len(violations, len(other))
	var missing []string
	for _, subj := range other {
		if !slices.ContainsFunc(violations, func(v string) bool {
			return strings.Contains(v, `"`+subj+`"`)
		}) {
			missing = append(missing, subj)
		}
	}
	s.Empty(missing)
}

// seeds is each key file of an operator setup in dir.
func (s *NatsAuthPublicTestSuite) seeds() map[string]string {
	out := map[string]string{}
	for _, f := range []string{"operator.nk", "account.nk", "agent-signing.nk", "join-signing.nk"} {
		b, err := os.ReadFile(filepath.Join(s.dir, f))
		s.Require().NoError(err)
		out[f] = string(b)
	}

	return out
}

// signedWith signs the account JWT in dir again with the operator key of
// dir, after edit changes it, as an older version wrote it.
func (s *NatsAuthPublicTestSuite) signedWith(
	edit func(ac *jwt.AccountClaims),
) {
	path := filepath.Join(s.dir, natsauth.AccountJWTFile)
	data, err := os.ReadFile(path)
	s.Require().NoError(err)
	ac, err := jwt.DecodeAccountClaims(strings.TrimSpace(string(data)))
	s.Require().NoError(err)
	edit(ac)
	seed, err := os.ReadFile(filepath.Join(s.dir, "operator.nk"))
	s.Require().NoError(err)
	operator, err := nkeys.FromSeed([]byte(strings.TrimSpace(string(seed))))
	s.Require().NoError(err)
	token, err := ac.Encode(operator)
	s.Require().NoError(err)
	s.Require().NoError(os.WriteFile(path, []byte(token), 0o600))
}

// narrowed makes the permissions of role, and of no other role, what change
// leaves of them, as a later version would give them.
func narrowed(
	role bus.Role,
	change func(p *bus.Permissions),
) func() {
	return func() {
		natsauth.SetPermissionsOf(func(
			r bus.Role,
			namespace string,
			cfg config.NATS,
		) (bus.Permissions, error) {
			p, err := bus.RolePermissions(r, namespace, cfg)
			if r == role {
				change(&p)
			}

			return p, err
		})
	}
}

// narrowedAgent makes the permissions of the agent role what change leaves
// of them, and signs the template of the agents' scoped key with them, as
// a later version would. Thus only agent.creds is wider than its role, and
// Current reaches credsCurrent.
func (s *NatsAuthPublicTestSuite) narrowedAgent(
	change func(p *bus.Permissions),
) func() {
	return func() {
		narrowed(bus.RoleAgent, change)()
		p, err := bus.RolePermissions(bus.RoleAgent, "osapi", s.cfg)
		s.Require().NoError(err)
		change(&p)
		s.signedWith(func(ac *jwt.AccountClaims) {
			for _, scope := range ac.SigningKeys {
				if us, ok := scope.(*jwt.UserScope); ok && us.Role == string(bus.RoleAgent) {
					us.Template.Pub.Allow = p.Publish
					us.Template.Sub.Allow = p.Subscribe
				}
			}
		})
	}
}

// creds is a user JWT of role with the permissions of its role, signed by
// key, or by the account key of dir when key is nil, after edit changes its
// claims, and the seed of its user.
func (s *NatsAuthPublicTestSuite) creds(
	role bus.Role,
	key nkeys.KeyPair,
	edit func(uc *jwt.UserClaims),
) (string, []byte) {
	if key == nil {
		seed, err := os.ReadFile(filepath.Join(s.dir, "account.nk"))
		s.Require().NoError(err)
		key, err = nkeys.FromSeed([]byte(strings.TrimSpace(string(seed))))
		s.Require().NoError(err)
	}
	account, err := key.PublicKey()
	s.Require().NoError(err)
	p, err := bus.RolePermissions(role, "osapi", s.cfg)
	s.Require().NoError(err)
	// A static user is shared by each agent that has it.
	p = p.ForAnyMachine()
	seed, user, err := natsjwt.NewUser()
	s.Require().NoError(err)
	token, err := natsjwt.NewSigner(key, account).Mint(user, "osapi-"+string(role), p, time.Time{})
	s.Require().NoError(err)
	if edit != nil {
		uc, err := jwt.DecodeUserClaims(token)
		s.Require().NoError(err)
		edit(uc)
		token, err = uc.Encode(key)
		s.Require().NoError(err)
	}

	return token, seed
}

// writeCreds writes the credentials of creds to the file of role in dir.
func (s *NatsAuthPublicTestSuite) writeCreds(
	role bus.Role,
	key nkeys.KeyPair,
	edit func(uc *jwt.UserClaims),
) {
	token, seed := s.creds(role, key, edit)
	data, err := jwt.FormatUserConfig(token, seed)
	s.Require().NoError(err)
	s.Require().NoError(os.WriteFile(filepath.Join(s.dir, string(role)+".creds"), data, 0o600))
}

func (s *NatsAuthPublicTestSuite) TestCurrent() {
	tests := []struct {
		name      string
		setup     func()
		namespace string
		want      bool
	}{
		{
			name:      "when the account has the templates of this version it is current",
			namespace: "osapi",
			want:      true,
		},
		{
			name: "when the inbox of the agents is the one of an older version it is not current",
			setup: func() {
				s.signedWith(func(ac *jwt.AccountClaims) {
					for _, scope := range ac.SigningKeys {
						if us, ok := scope.(*jwt.UserScope); ok &&
							us.Role == string(bus.RoleAgent) {
							us.Template.Sub.Allow = jwt.StringList{"_INBOX.>"}
						}
					}
				})
			},
			namespace: "osapi",
		},
		{
			name: "when a role has no scoped signing key it is not current",
			setup: func() {
				s.signedWith(func(ac *jwt.AccountClaims) {
					for key, scope := range ac.SigningKeys {
						if us, ok := scope.(*jwt.UserScope); ok && us.Role == string(bus.RoleJoin) {
							delete(ac.SigningKeys, key)
						}
					}
				})
			},
			namespace: "osapi",
		},
		{
			name: "when the setup role has a subject that its credentials do not have it is not current",
			setup: func() {
				natsauth.SetPermissionsOf(func(
					role bus.Role,
					namespace string,
					cfg config.NATS,
				) (bus.Permissions, error) {
					p, err := bus.RolePermissions(role, namespace, cfg)
					if role == bus.RoleSetup {
						p.Publish = append(p.Publish, "$KV.osapi-agent-state.component.nats.>")
					}

					return p, err
				})
			},
			namespace: "osapi",
		},
		{
			name: "when the credentials of a role do not read it is not current",
			setup: func() {
				s.Require().NoError(os.Remove(filepath.Join(s.dir, "controller.creds")))
			},
			namespace: "osapi",
		},
		{
			name: "when the credentials of a role do not decode it is not current",
			setup: func() {
				s.Require().NoError(os.WriteFile(
					filepath.Join(s.dir, "setup.creds"), []byte("not creds"), 0o600))
			},
			namespace: "osapi",
		},
		{
			name: "when the credentials of a role have no JWT it is not current",
			setup: func() {
				s.Require().NoError(os.WriteFile(filepath.Join(s.dir, "agent.creds"), []byte(
					"-----BEGIN USER NKEY SEED-----\nSUAAAA\n------END USER NKEY SEED------\n",
				), 0o600))
			},
			namespace: "osapi",
		},
		{
			name: "when the credentials of a role have no seed it is not current",
			setup: func() {
				token, _ := s.creds(bus.RoleSetup, nil, nil)
				s.Require().NoError(os.WriteFile(filepath.Join(s.dir, "setup.creds"), []byte(
					"-----BEGIN NATS USER JWT-----\n"+token+"\n------END NATS USER JWT------\n",
				), 0o600))
			},
			namespace: "osapi",
		},
		{
			name: "when a different account key signed the setup user it is not current",
			setup: func() {
				other, err := nkeys.CreateAccount()
				s.Require().NoError(err)
				s.writeCreds(bus.RoleSetup, other, nil)
			},
			namespace: "osapi",
		},
		{
			name: "when the controller credentials have the seed of a different user it is not current",
			setup: func() {
				token, _ := s.creds(bus.RoleController, nil, nil)
				other, seed := s.creds(bus.RoleController, nil, nil)
				creds, err := jwt.FormatUserConfig(other, seed)
				s.Require().NoError(err)
				s.Require().NoError(os.WriteFile(filepath.Join(s.dir, "controller.creds"),
					[]byte(strings.Replace(string(creds), other, token, 1)), 0o600))
			},
			namespace: "osapi",
		},
		{
			name: "when the agent user expires it is not current",
			setup: func() {
				s.writeCreds(bus.RoleAgent, nil, func(uc *jwt.UserClaims) {
					uc.Expires = time.Now().Add(time.Hour).Unix()
				})
			},
			namespace: "osapi",
		},
		{
			name: "when the controller user is a bearer token it is not current",
			setup: func() {
				s.writeCreds(bus.RoleController, nil, func(uc *jwt.UserClaims) {
					uc.BearerToken = true
				})
			},
			namespace: "osapi",
		},
		{
			name: "when the controller user may answer more than once it is not current",
			setup: func() {
				s.writeCreds(bus.RoleController, nil, func(uc *jwt.UserClaims) {
					uc.Resp = &jwt.ResponsePermission{MaxMsgs: -1, Expires: 24 * time.Hour}
				})
			},
			namespace: "osapi",
		},
		{
			name: "when the agent user may answer and its role may not it is not current",
			setup: func() {
				s.writeCreds(bus.RoleAgent, nil, func(uc *jwt.UserClaims) {
					uc.Resp = &jwt.ResponsePermission{MaxMsgs: 1, Expires: time.Minute}
				})
			},
			namespace: "osapi",
		},
		{
			name: "when credentials that the account key signed again have the role's permissions it is current",
			setup: func() {
				for _, role := range []bus.Role{bus.RoleSetup, bus.RoleController, bus.RoleAgent} {
					s.writeCreds(role, nil, nil)
				}
			},
			namespace: "osapi",
			want:      true,
		},
		{
			name: "when the setup role loses a publish subject it is not current",
			setup: narrowed(
				bus.RoleSetup,
				func(p *bus.Permissions) { p.Publish = p.Publish[1:] },
			),
			namespace: "osapi",
		},
		{
			name: "when the setup role loses a subscribe subject it is not current",
			setup: narrowed(
				bus.RoleSetup,
				func(p *bus.Permissions) { p.Subscribe = p.Subscribe[1:] },
			),
			namespace: "osapi",
		},
		{
			name: "when the setup role changes its responses it is not current",
			setup: narrowed(
				bus.RoleSetup,
				func(p *bus.Permissions) { p.Responses = !p.Responses },
			),
			namespace: "osapi",
		},
		{
			name: "when the controller role loses a publish subject it is not current",
			setup: narrowed(
				bus.RoleController,
				func(p *bus.Permissions) { p.Publish = p.Publish[1:] },
			),
			namespace: "osapi",
		},
		{
			name: "when the controller role loses a subscribe subject it is not current",
			setup: narrowed(
				bus.RoleController,
				func(p *bus.Permissions) { p.Subscribe = p.Subscribe[1:] },
			),
			namespace: "osapi",
		},
		{
			name: "when the controller role changes its responses it is not current",
			setup: narrowed(
				bus.RoleController,
				func(p *bus.Permissions) { p.Responses = !p.Responses },
			),
			namespace: "osapi",
		},
		{
			name: "when the agent role and its template lose a publish subject, agent.creds is not current",
			setup: s.narrowedAgent(
				func(p *bus.Permissions) { p.Publish = p.Publish[1:] },
			),
			namespace: "osapi",
		},
		{
			name: "when the agent role and its template lose a subscribe subject, agent.creds is not current",
			setup: s.narrowedAgent(
				func(p *bus.Permissions) { p.Subscribe = p.Subscribe[1:] },
			),
			namespace: "osapi",
		},
		{
			name: "when the agent role changes its responses it is not current",
			setup: narrowed(
				bus.RoleAgent,
				func(p *bus.Permissions) { p.Responses = !p.Responses },
			),
			namespace: "osapi",
		},
		{
			name:      "when the namespace changed the subjects it is not current",
			namespace: "other",
		},
		{
			name: "when the account has no JWT it is not current",
			setup: func() {
				s.Require().NoError(os.Remove(filepath.Join(s.dir, natsauth.AccountJWTFile)))
			},
			namespace: "osapi",
		},
		{
			name:      "when the permissions of the roles cannot be read it is not current",
			setup:     func() { natsauth.SetPermissionsOf(noPermissions) },
			namespace: "osapi",
		},
		{
			name: "when the account JWT does not decode it is not current",
			setup: func() {
				s.Require().NoError(os.WriteFile(
					filepath.Join(s.dir, natsauth.AccountJWTFile), []byte("not a JWT"), 0o600))
			},
			namespace: "osapi",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.dir = s.T().TempDir()
			_, err := natsauth.Operator(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
			s.Require().NoError(err)
			if tc.setup != nil {
				tc.setup()
			}

			s.Equal(tc.want, natsauth.Current(osfs.New(), s.dir, tc.namespace, s.cfg))
		})
	}
}

func (s *NatsAuthPublicTestSuite) TestSignUpdate() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(signed natsauth.Signed, err error)
	}{
		{
			name: "when the keys are there, the account JWT is the one that Write writes",
			setup: func() {
				_, err := natsauth.Operator(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
				s.Require().NoError(err)
			},
			validateFunc: func(signed natsauth.Signed, err error) {
				s.Require().NoError(err)
				_, err = signed.Write(context.Background(), osfs.New(), s.dir)
				s.Require().NoError(err)
				written, err := os.ReadFile(filepath.Join(s.dir, natsauth.AccountJWTFile))
				s.Require().NoError(err)
				s.Equal(signed.AccountJWT(), written)
			},
		},
		{
			name: "when the keys are not there, it is an error",
			validateFunc: func(_ natsauth.Signed, err error) {
				s.ErrorContains(err, "update needs the keys that operator create made")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.dir = s.T().TempDir()
			if tc.setup != nil {
				tc.setup()
			}

			tc.validateFunc(natsauth.SignUpdate(osfs.New(), s.dir, "osapi", s.cfg))
		})
	}
}

func (s *NatsAuthPublicTestSuite) TestUpdateOperator() {
	s.Run("signs the account and each role again, with the same keys", func() {
		created, err := natsauth.Operator(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
		s.Require().NoError(err)
		before := s.seeds()
		sys := natsauth.ExportSystemAccount(created.Server)

		r, err := natsauth.UpdateOperator(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
		s.Require().NoError(err)
		s.Equal(before, s.seeds(), "the keys stay, so no agent joins again")
		s.Equal(sys, natsauth.ExportSystemAccount(r.Server))
		_, err = natsserver.ProcessConfigFile(filepath.Join(s.dir, "resolver.conf"))
		s.Require().NoError(err, "a NATS server reads the new resolver file")

		creds, err := os.ReadFile(filepath.Join(s.dir, "controller.creds"))
		s.Require().NoError(err)
		userJWT, err := jwt.ParseDecoratedJWT(creds)
		s.Require().NoError(err)
		uc, err := jwt.DecodeUserClaims(userJWT)
		s.Require().NoError(err)
		s.Contains(uc.Sub.Allow, "osapi.join.rotate", "the controller has the permissions of now")
	})

	s.Run("a setup from before the revocation gets its keys", func() {
		_, err := natsauth.Operator(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
		s.Require().NoError(err)
		for _, f := range []string{natsauth.OperatorSigningKeyFile, natsauth.SystemSigningKeyFile} {
			s.Require().NoError(os.Remove(filepath.Join(s.dir, f)))
		}

		_, err = natsauth.UpdateOperator(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
		s.Require().NoError(err)
		for _, f := range []string{
			natsauth.OperatorSigningKeyFile, natsauth.SystemSigningKeyFile, natsauth.SystemCredsFile,
		} {
			s.FileExists(filepath.Join(s.dir, f))
		}
	})

	tests := []struct {
		name    string
		edit    func()
		wantErr string
	}{
		{
			name:    "a key that is not there",
			edit:    func() { s.Require().NoError(os.Remove(filepath.Join(s.dir, "operator.nk"))) },
			wantErr: "read operator.nk",
		},
		{
			name: "a key that is not a seed",
			edit: func() {
				s.Require().
					NoError(os.WriteFile(filepath.Join(s.dir, "join-signing.nk"), []byte("no"), 0o600))
			},
			wantErr: "join-signing.nk",
		},
		{
			name: "an operator signing key that cannot be read",
			edit: func() {
				p := filepath.Join(s.dir, natsauth.OperatorSigningKeyFile)
				s.Require().NoError(os.Remove(p))
				s.Require().NoError(os.MkdirAll(filepath.Join(p, "x"), 0o700))
				s.T().Cleanup(func() { _ = os.RemoveAll(p) })
			},
			wantErr: natsauth.OperatorSigningKeyFile,
		},
		{
			name:    "no resolver file",
			edit:    func() { s.Require().NoError(os.Remove(filepath.Join(s.dir, "resolver.conf"))) },
			wantErr: "read resolver.conf",
		},
		{
			name: "a resolver file with no system account",
			edit: func() {
				s.Require().
					NoError(os.WriteFile(filepath.Join(s.dir, "resolver.conf"), []byte("operator: x\n"), 0o600))
			},
			wantErr: "resolver.conf names no system_account",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			_, err := natsauth.Operator(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
			s.Require().NoError(err)
			tt.edit()
			_, err = natsauth.UpdateOperator(
				context.Background(),
				osfs.New(),
				s.dir,
				"osapi",
				s.cfg,
			)
			s.ErrorContains(err, tt.wantErr)
		})
	}
}

func (s *NatsAuthPublicTestSuite) TestNKey() {
	r, err := natsauth.NKey(context.Background(), osfs.New(), s.dir, "osapi", s.cfg)
	s.Require().NoError(err)
	names := make([]string, 0, len(r.Files))
	for _, f := range r.Files {
		names = append(names, filepath.Base(f.Path))
		s.Equal("-rw-------", s.mode(f.Path), f.Path)
	}
	s.ElementsMatch(natsauth.NKeyFiles, names)
	seed, err := os.ReadFile(filepath.Join(s.dir, "agent.nk"))
	s.Require().NoError(err)
	kp, err := nkeys.FromSeed(seed)
	s.Require().NoError(err)
	pub, err := kp.PublicKey()
	s.Require().NoError(err)
	y, err := os.ReadFile(filepath.Join(s.dir, natsauth.OsapiConfig))
	s.Require().NoError(err)
	s.Contains(string(y), pub+": agent", "the nkey's role")
	s.Contains(string(y), "type: nkey")
	s.Contains(r.Server, pub)
	_, err = natsserver.ProcessConfigFile(filepath.Join(s.dir, "nats-server.conf"))
	s.NoError(err, "a NATS server reads the block")

	natsauth.SetCreateUser(
		func() (nkeys.KeyPair, error) { return nil, errors.New("no entropy") },
	)
	_, err = natsauth.NKey(context.Background(), osfs.New(), s.T().TempDir(), "osapi", s.cfg)
	s.ErrorContains(err, "make the nkey of setup: no entropy")
}

func (s *NatsAuthPublicTestSuite) TestFailures() {
	ctx := context.Background()
	boom := errors.New("boom")
	file := filepath.Join(s.dir, "file")
	s.Require().NoError(os.WriteFile(file, nil, 0o600))

	tests := []struct {
		name    string
		run     func() error
		wantErr string
	}{
		{
			name: "a password with no random bytes",
			run: func() error {
				natsauth.SetFns(func([]byte) (int, error) { return 0, boom }, nil, nil)
				_, err := natsauth.Password(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "make a password: boom",
		},
		{
			name: "password files that cannot be written",
			run: func() error {
				_, err := natsauth.Password(ctx, osfs.New(), file, "osapi", s.cfg)
				return err
			},
			wantErr: "file",
		},
		{
			name: "keys that cannot be made",
			run: func() error {
				natsauth.SetFns(
					nil,
					func(int) ([]nkeys.KeyPair, error) { return nil, boom },
					nil,
				)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "boom",
		},
		{
			name: "credentials that cannot be minted",
			run: func() error {
				natsauth.SetFns(
					nil,
					nil,
					func(*natsjwt.Signer, string, bus.Permissions, time.Time) ([]byte, error) {
						return nil, boom
					},
				)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "boom",
		},
		{
			name: "an operator key that cannot be made",
			run: func() error {
				natsauth.SetKeyMakers(
					func() (nkeys.KeyPair, error) { return nil, boom },
					nkeys.CreateAccount,
				)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "boom",
		},
		{
			name: "an account key that cannot be made",
			run: func() error {
				natsauth.SetKeyMakers(
					nkeys.CreateOperator,
					func() (nkeys.KeyPair, error) { return nil, boom },
				)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "boom",
		},
		{
			name: "an operator signing key that cannot be made",
			run: func() error {
				calls := 0
				natsauth.SetKeyMakers(
					func() (nkeys.KeyPair, error) {
						if calls++; calls > 1 {
							return nil, boom
						}

						return nkeys.CreateOperator()
					},
					nkeys.CreateAccount,
				)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "boom",
		},
		{
			name: "the signing key of the credential of a controller key that cannot be made",
			run: func() error {
				calls := 0
				natsauth.SetKeyMakers(
					nkeys.CreateOperator,
					func() (nkeys.KeyPair, error) {
						// newKeys makes five account keys first.
						if calls++; calls > 5 {
							return nil, boom
						}

						return nkeys.CreateAccount()
					},
				)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "boom",
		},
		{
			name: "system credentials that cannot be minted",
			run: func() error {
				mint := natsauth.RealNewCreds()
				natsauth.SetFns(
					nil,
					nil,
					func(sg *natsjwt.Signer, name string, p bus.Permissions, t time.Time) ([]byte, error) {
						if name == "osapi-revocation" {
							return nil, boom
						}

						return mint(sg, name, p, t)
					},
				)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "boom",
		},
		{
			name: "password permissions that cannot be read",
			run: func() error {
				natsauth.SetPermissionsOf(noPermissions)
				_, err := natsauth.Password(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "the permissions of setup: no such role",
		},
		{
			name: "operator permissions that cannot be read",
			run: func() error {
				natsauth.SetPermissionsOf(noPermissions)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "the permissions of join: no such role",
		},
		{
			name: "nkey permissions that cannot be read",
			run: func() error {
				natsauth.SetPermissionsOf(noPermissions)
				_, err := natsauth.NKey(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "the permissions of setup: no such role",
		},
		{
			name: "a system account key with no public key",
			run: func() error {
				natsauth.SetFns(nil, keysWith(1, wiped), nil)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "the public key of the system account",
		},
		{
			name: "an operator key with no public key",
			run: func() error {
				natsauth.SetFns(nil, keysWith(0, wiped), nil)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "the public key of the operator key",
		},
		{
			name: "an operator key that cannot sign",
			run: func() error {
				natsauth.SetFns(nil, keysWith(0, publicOnly), nil)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "sign the JWT of the operator",
		},
		{
			name: "an agent signing key with no seed",
			run: func() error {
				natsauth.SetFns(nil, keysWith(3, publicOnly), nil)
				_, err := natsauth.Operator(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "the seed of agent-signing.nk",
		},
		{
			name: "an nkey with no seed",
			run: func() error {
				natsauth.SetCreateUser(func() (nkeys.KeyPair, error) {
					kp, err := nkeys.CreateUser()
					s.Require().NoError(err)

					return publicOnly(kp), nil
				})
				_, err := natsauth.NKey(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "the seed of setup.nk",
		},
		{
			name: "an nkey with no public key",
			run: func() error {
				natsauth.SetCreateUser(func() (nkeys.KeyPair, error) {
					kp, err := nkeys.CreateUser()
					s.Require().NoError(err)

					return wiped(kp), nil
				})
				_, err := natsauth.NKey(ctx, osfs.New(), s.dir, "osapi", s.cfg)
				return err
			},
			wantErr: "the public key of the setup key",
		},
		{
			name: "operator files that cannot be written",
			run: func() error {
				_, err := natsauth.Operator(ctx, osfs.New(), file, "osapi", s.cfg)
				return err
			},
			wantErr: "file",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.ErrorContains(tt.run(), tt.wantErr)
		})
	}
}

// noPermissions is a read of the permissions of a role that fails.
func noPermissions(
	bus.Role,
	string,
	config.NATS,
) (bus.Permissions, error) {
	return bus.Permissions{}, bus.ErrRole
}

// wiped is kp after a wipe: it has no public key.
func wiped(
	kp nkeys.KeyPair,
) nkeys.KeyPair {
	kp.Wipe()

	return kp
}

// publicOnly is the public half of kp: it has no seed, and signs nothing.
func publicOnly(
	kp nkeys.KeyPair,
) nkeys.KeyPair {
	pub, _ := kp.PublicKey()
	out, _ := nkeys.FromPublicKey(pub)

	return out
}

// keysWith makes the keys of an operator setup, with key i changed by fn.
func keysWith(
	i int,
	fn func(nkeys.KeyPair) nkeys.KeyPair,
) func(int) ([]nkeys.KeyPair, error) {
	return func(n int) ([]nkeys.KeyPair, error) {
		keys := make([]nkeys.KeyPair, 0, n)
		op, err := nkeys.CreateOperator()
		if err != nil {
			return nil, err
		}
		keys = append(keys, op)
		for len(keys) < n {
			kp, err := nkeys.CreateAccount()
			if err != nil {
				return nil, err
			}
			keys = append(keys, kp)
		}
		keys[i] = fn(keys[i])

		return keys, nil
	}
}

// TestBlockedFiles: a file that a create writes after others, whose path is
// a directory, is the error.
func (s *NatsAuthPublicTestSuite) TestBlockedFiles() {
	ctx := context.Background()
	tests := []struct {
		blocked string
		run     func(dir string) error
	}{
		{"nats-server.conf", func(dir string) error {
			_, err := natsauth.Password(ctx, osfs.New(), dir, "osapi", s.cfg)
			return err
		}},
		{"agent.creds", func(dir string) error {
			_, err := natsauth.Operator(ctx, osfs.New(), dir, "osapi", s.cfg)
			return err
		}},
		{"agent.nk", func(dir string) error {
			_, err := natsauth.NKey(ctx, osfs.New(), dir, "osapi", s.cfg)
			return err
		}},
		{"nats-server.conf", func(dir string) error {
			_, err := natsauth.NKey(ctx, osfs.New(), dir, "osapi", s.cfg)
			return err
		}},
		{natsauth.OsapiConfig, func(dir string) error {
			_, err := natsauth.NKey(ctx, osfs.New(), dir, "osapi", s.cfg)
			return err
		}},
		{natsauth.SystemCredsFile, func(dir string) error {
			_, err := natsauth.Operator(ctx, osfs.New(), dir, "osapi", s.cfg)
			return err
		}},
		{"resolver.conf", func(dir string) error {
			_, err := natsauth.Operator(ctx, osfs.New(), dir, "osapi", s.cfg)
			return err
		}},
		{natsauth.OsapiConfig, func(dir string) error {
			_, err := natsauth.Operator(ctx, osfs.New(), dir, "osapi", s.cfg)
			return err
		}},
	}
	for _, tt := range tests {
		s.Run(tt.blocked, func() {
			dir := s.T().TempDir()
			s.Require().NoError(os.MkdirAll(filepath.Join(dir, tt.blocked, "x"), 0o700))
			s.Error(tt.run(dir))
		})
	}
}

func (s *NatsAuthPublicTestSuite) TearDownSubTest() {
	natsauth.ResetCreateUser()
	natsauth.ResetFns()
	natsauth.ResetKeyMakers()
	natsauth.ResetPermissionsOf()
}

func (s *NatsAuthPublicTestSuite) TearDownTest() {
	natsauth.ResetCreateUser()
}

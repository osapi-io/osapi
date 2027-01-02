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
package controller_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/natscallout"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/revocation"
)

type EnrollmentPublicTestSuite struct {
	suite.Suite
}

func (s *EnrollmentPublicTestSuite) TearDownSubTest() {
	controller.ResetReconcilerFns()
	controller.ResetCalloutConnect()
	controller.ResetRevocationConnect()
}

func (s *EnrollmentPublicTestSuite) TearDownTest() {
	controller.ResetReconcilerFns()
	controller.ResetCalloutConnect()
	controller.ResetRevocationConnect()
}

// revocationDeps records the deps that the controller gives the revocation
// reconciler, and gives each reconciler its deps as the controller does.
func (s *EnrollmentPublicTestSuite) revocationDeps() *revocation.Deps {
	var got revocation.Deps
	controller.SetProvideFn(func(d controller.ExportProvided) error {
		got = d.Revocation

		return controller.ExportProvide(d)
	})

	return &got
}

// issuerFile is a file with the seed of key.
func (s *EnrollmentPublicTestSuite) issuerFile(
	seed []byte,
) string {
	f := filepath.Join(s.T().TempDir(), "issuer.nk")
	s.Require().NoError(os.WriteFile(f, seed, 0o600))

	return f
}

func (s *EnrollmentPublicTestSuite) TestCalloutService() {
	acct, err := nkeys.CreateAccount()
	s.Require().NoError(err)
	acctSeed, err := acct.Seed()
	s.Require().NoError(err)
	user, err := nkeys.CreateUser()
	s.Require().NoError(err)
	userSeed, err := user.Seed()
	s.Require().NoError(err)
	tests := []struct {
		name    string
		file    func() string
		wantErr string
	}{
		{
			name: "an account seed is the issuer",
			file: func() string { return s.issuerFile(acctSeed) },
		},
		{
			name:    "a file that is not a seed",
			file:    func() string { return s.issuerFile([]byte("nope")) },
			wantErr: "the issuer key",
		},
		{
			name:    "a seed that is not an account's",
			file:    func() string { return s.issuerFile(userSeed) },
			wantErr: "not an account key",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			var cfg config.Config
			cfg.Controller.Join.Callout.IssuerKeyFile = tt.file()
			err := controller.ExportCalloutService(cfg)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *EnrollmentPublicTestSuite) TestCalloutConnect() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "TLS that does not load is an error",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.NATS.TLS = config.ClientTLS{Enabled: true, CAFile: "/no/such/ca.pem"}
				s.Error(controller.ExportCalloutConnect(cfg))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *EnrollmentPublicTestSuite) TestJoinGivesNoUser() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the callout decides each connection, a join gives no user, and nothing renews",
			validateFunc: func() {
				acct, err := nkeys.CreateAccount()
				s.Require().NoError(err)
				seed, err := acct.Seed()
				s.Require().NoError(err)
				var cfg config.Config
				cfg.Controller.Join.Callout.IssuerKeyFile = s.issuerFile(seed)
				user, mint, err := controller.ExportJoinAgentUser(cfg, "osapi", nil)
				s.Require().NoError(err)
				s.Nil(mint, "the callout renews nothing: it decides each connection")
				got, err := user(context.Background(), pki.JoinRequest{NATSUserKey: "UA1"})
				s.Require().NoError(err)
				s.Equal(pki.JoinNATS{Callout: true}, got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestKeepCallout: the auth callout has a connection of its own. A subscription
// that stopped or a connection that fails connects again, and the end of the
// controller closes the connection.
func (s *EnrollmentPublicTestSuite) TestKeepCallout() {
	errDown := errors.New("no route")
	tests := []struct {
		name         string
		validateFunc func(dials *[]*natsclient.Client, fail *bool)
	}{
		{
			name: "when the connection closed, it is the error, and the callout connects again",
			validateFunc: func(dials *[]*natsclient.Client, _ *bool) {
				ctx, cancel := context.WithCancel(context.Background())
				kept := controller.ExportKeepCallout(ctx, natscallout.Service{})
				s.Require().NoError(kept.Check(ctx))
				s.Require().NoError(kept.Check(ctx))
				s.Require().Len(*dials, 1)

				(*dials)[0].Close()

				s.Require().ErrorIs(kept.Check(ctx), reconciler.ErrStopped)
				s.Require().Len(*dials, 2)
				s.Require().NoError(kept.Check(ctx))
				cancel()
				s.Eventually(func() bool {
					_, err := (*dials)[1].JetStream()

					return errors.Is(err, natsclient.ErrNotConnected)
				}, 5*time.Second, time.Millisecond)
			},
		},
		{
			name: "when the callout cannot connect, it is the error, and the next check connects",
			validateFunc: func(dials *[]*natsclient.Client, fail *bool) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				kept := controller.ExportKeepCallout(ctx, natscallout.Service{})
				*fail = true
				s.Require().ErrorIs(kept.Check(ctx), errDown)
				*fail = false

				s.NoError(kept.Check(ctx))
				s.Len(*dials, 1)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			cfg := startServer(s.T())
			var dials []*natsclient.Client
			fail := false
			controller.SetCalloutConnect(
				func(ctx context.Context, log *slog.Logger, _ config.Config) (*natsclient.Client, error) {
					if fail {
						return nil, errDown
					}
					c := natsclient.New(log, natsOptions(cfg))
					dials = append(dials, c)

					return c, c.Connect(ctx)
				},
			)

			tc.validateFunc(&dials, &fail)
		})
	}
}

func (s *EnrollmentPublicTestSuite) TestJoinAgentUser() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "static users give each agent the agent user",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.Join.Agent = config.NATSUser{Username: "agent", Password: "ap"}
				user, _, err := controller.ExportJoinAgentUser(cfg, "osapi", nil)
				s.Require().NoError(err)
				got, err := user(context.Background(), pki.JoinRequest{})
				s.Require().NoError(err)
				s.Equal(pki.JoinNATS{Username: "agent", Password: "ap"}, got)
			},
		},
		{
			name: "operator mode mints a JWT for the agent's own key, and records its expiry first",
			validateFunc: func() {
				ctx := context.Background()
				nc := natsclient.New(slog.Default(), natsOptions(startServer(s.T())))
				s.Require().NoError(nc.Connect(ctx))
				defer nc.Close()
				s.Require().NoError(nc.KVCreateOrUpdate(
					ctx,
					jetstream.KeyValueConfig{
						Bucket:  "enrollment",
						Storage: jetstream.MemoryStorage,
					},
				))
				expiry := func(userKey string) string {
					e, err := nc.KVGet(ctx, "enrollment", "natsexpires."+userKey)
					if errors.Is(err, jetstream.ErrKeyNotFound) {
						return ""
					}
					s.Require().NoError(err)

					return string(e.Value())
				}
				acct, err := nkeys.CreateAccount()
				s.Require().NoError(err)
				acctPub, err := acct.PublicKey()
				s.Require().NoError(err)
				seed, err := acct.Seed()
				s.Require().NoError(err)
				file := filepath.Join(s.T().TempDir(), "signing.nk")
				s.Require().NoError(os.WriteFile(file, seed, 0o600))
				var cfg config.Config
				cfg.Controller.Join.SigningKeyFile = file
				cfg.Controller.Join.Account = acctPub
				cfg.Controller.Join.AgentTTL = "1h"
				cfg.NATS.Stream = config.NATSStream{Name: "JOBS", Subjects: "jobs.>"}
				user, mint, err := controller.ExportJoinAgentUser(cfg, "osapi", nc)
				s.Require().NoError(err)

				kp, err := nkeys.CreateUser()
				s.Require().NoError(err)
				pub, err := kp.PublicKey()
				s.Require().NoError(err)
				got, err := user(ctx, pki.JoinRequest{MachineID: "m-1", NATSUserKey: pub})
				s.Require().NoError(err)
				uc, err := jwt.DecodeUserClaims(got.JWT)
				s.Require().NoError(err)
				s.Equal(pub, uc.Subject)
				s.Equal("m-1", uc.Name)
				s.Contains(uc.Pub.Allow, "osapi.enroll.request", "the agent's permissions")
				s.Empty(got.Password)
				s.InDelta(time.Now().Add(time.Hour).Unix(), uc.Expires, 5)
				s.Equal(strconv.FormatInt(uc.Expires, 10), expiry(pub))

				_, err = user(ctx, pki.JoinRequest{MachineID: "m-1", NATSUserKey: "bad"})
				s.ErrorContains(err, "is not a user public key")
				s.Empty(expiry("bad"))

				token, err := mint(ctx, pub, "m-1")
				s.Require().NoError(err)
				uc, err = jwt.DecodeUserClaims(token)
				s.Require().NoError(err)
				s.Equal(strconv.FormatInt(uc.Expires, 10), expiry(pub))

				// A renewal of a user with no record is of a user whose JWT
				// can have no expiry.
				old, err := nkeys.CreateUser()
				s.Require().NoError(err)
				oldPub, err := old.PublicKey()
				s.Require().NoError(err)
				_, err = mint(ctx, oldPub, "m-2")
				s.Require().NoError(err)
				s.Equal("0", expiry(oldPub))

				// A machine ID that is not one token gets no NATS user: its
				// permissions would name the keys of other hosts.
				_, err = mint(ctx, pub, "m.>")
				s.ErrorIs(err, bus.ErrMachineID)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestEnrollmentPublicTestSuite(t *testing.T) {
	suite.Run(t, new(EnrollmentPublicTestSuite))
}

// seedFile is a file with the seed of a key that newKey makes, or with
// data when newKey is nil.
func (s *EnrollmentPublicTestSuite) seedFile(
	newKey func() (nkeys.KeyPair, error),
	data []byte,
) string {
	if newKey != nil {
		kp, err := newKey()
		s.Require().NoError(err)
		data, err = kp.Seed()
		s.Require().NoError(err)
	}
	f := filepath.Join(s.T().TempDir(), "operator-signing.nk")
	s.Require().NoError(os.WriteFile(f, data, 0o600))

	return f
}

// TestStartRevocation: a controller in operator mode with a revocation
// setup starts its revoker, and refuses a setup that it cannot use.
func (s *EnrollmentPublicTestSuite) TestStartRevocation() {
	tests := []struct {
		name    string
		key     func() string
		connect func(context.Context, *slog.Logger, config.Config) (*natsclient.Client, error)
		wantErr string
	}{
		{
			name: "an operator signing key and a system user start the revoker, with the audit log",
			key:  func() string { return s.seedFile(nkeys.CreateOperator, nil) },
		},
		{
			name:    "no operator signing key",
			key:     func() string { return filepath.Join(s.T().TempDir(), "none.nk") },
			wantErr: "read the operator signing key",
		},
		{
			name:    "a file that is not a seed",
			key:     func() string { return s.seedFile(nil, []byte("nope")) },
			wantErr: "the operator signing key",
		},
		{
			name:    "a seed that is not an operator's",
			key:     func() string { return s.seedFile(nkeys.CreateAccount, nil) },
			wantErr: "not an operator key (SO...)",
		},
		{
			name: "a system user that does not connect",
			key:  func() string { return s.seedFile(nkeys.CreateOperator, nil) },
			connect: func(context.Context, *slog.Logger, config.Config) (*natsclient.Client, error) {
				return nil, errors.New("no route")
			},
			wantErr: "no route",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			cfg := startServer(s.T())
			connect := tt.connect
			if connect == nil {
				// The test's server is not in operator mode: the revoker
				// connects as the controller, and its sends fail and log.
				connect = func(ctx context.Context, log *slog.Logger, c config.Config) (*natsclient.Client, error) {
					opts, err := bus.ConnectionOptions(c.Controller.NATS, "osapi-revocation")
					s.Require().NoError(err)

					return bus.Dial(ctx, log, opts)
				}
			}
			controller.SetRevocationConnect(connect)
			r := &cfg.Controller.Join.Revocation
			r.AccountJWTFile = filepath.Join(s.T().TempDir(), "account.jwt")
			s.Require().NoError(os.WriteFile(r.AccountJWTFile, []byte("eyJ"), 0o600))
			r.OperatorSigningKeyFile = tt.key()
			r.SystemCredsFile = filepath.Join(s.T().TempDir(), "system.creds")
			cfg.Controller.Join.AgentTTL = "1h"
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			revoke := s.revocationDeps()
			// A revocation whose last JWT expired, which the revocation
			// reconciler removes when the controller starts.
			nc, err := bus.Dial(ctx, slog.Default(), natsOptions(cfg))
			s.Require().NoError(err)
			defer nc.Close()
			enrollment := bus.EnrollmentKV("test", cfg.NATS.Enrollment)
			s.Require().NoError(nc.KVCreateOrUpdate(ctx, enrollment))
			user, err := nkeys.CreateUser()
			s.Require().NoError(err)
			userPub, err := user.PublicKey()
			s.Require().NoError(err)
			_, err = nc.KVPut(ctx, enrollment.Bucket, "natsrevoked."+userPub,
				[]byte(strconv.FormatInt(time.Now().Add(-2*time.Hour).Unix(), 10)+" "+
					strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)))
			s.Require().NoError(err)

			c, err := controller.New(ctx, slog.Default(), cfg)
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), "NATS user revocation")
				s.Contains(err.Error(), tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Require().NoError(c.Start())
			defer c.Stop(context.Background())
			s.NotNil(revoke.Revoker)
			// The controller gives the revoker its audit log: the removal
			// is an entry.
			log := audit.NewStreamStore(slog.Default(), nc,
				job.ApplyNamespaceToInfraName("test", cfg.NATS.Audit.Stream),
				job.ApplyNamespaceToSubjects("test", cfg.NATS.Audit.Subject))
			s.Eventually(func() bool {
				found := false
				err := log.Scan(ctx, 0, func(e audit.Entry) bool {
					found = e.Action == "nats.revocation.remove" && e.Target == userPub

					return !found
				})
				s.Require().NoError(err)

				return found
			}, 5*time.Second, 50*time.Millisecond)
		})
	}
}

// TestNoAccountJWT: a setup from before the revocation, with no account
// JWT, starts with the revocation off.
func (s *EnrollmentPublicTestSuite) TestNoAccountJWT() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the setup has no account JWT, the controller starts with the revocation off",
			validateFunc: func() {
				controller.SetRevocationConnect(
					func(context.Context, *slog.Logger, config.Config) (*natsclient.Client, error) {
						s.Fail("a controller with no account JWT connects no revoker")

						return nil, errors.New("not called")
					},
				)
				cfg := startServer(s.T())
				cfg.Controller.Join.Revocation.AccountJWTFile = filepath.Join(
					s.T().TempDir(),
					"account.jwt",
				)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				revoke := s.revocationDeps()

				c, err := controller.New(ctx, slog.Default(), cfg)
				s.Require().NoError(err)
				s.Require().NoError(c.Start())
				c.Stop(context.Background())
				s.Nil(revoke.Revoker)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *EnrollmentPublicTestSuite) TestServedNATSCert() {
	tests := []struct {
		name         string
		validateFunc func([]byte, error)
	}{
		{
			name: "it reads the certificate with the controller's connection, which has no TLS here",
			validateFunc: func(cert []byte, err error) {
				s.ErrorIs(err, bus.ErrNoTLS)
				s.Nil(cert)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			cfg := startServer(s.T())

			tc.validateFunc(controller.ExportServedNATSCert(cfg)(context.Background()))
		})
	}
}

func (s *EnrollmentPublicTestSuite) TestRevocationConnect() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "TLS that does not load is an error",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.NATS.TLS = config.ClientTLS{Enabled: true, CAFile: "/no/such/ca.pem"}
				s.Error(controller.ExportRevocationConnect(cfg))
			},
		},
		{
			name: "a server that is not there is an error",
			validateFunc: func() {
				var cfg config.Config
				cfg.Controller.NATS = config.NATSConnection{URLs: []string{"nats://127.0.0.1:1"}}
				cfg.Controller.Join.Revocation.SystemCredsFile = filepath.Join(
					s.T().TempDir(),
					"system.creds",
				)
				s.Error(controller.ExportRevocationConnect(cfg))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

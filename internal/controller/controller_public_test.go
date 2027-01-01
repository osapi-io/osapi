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
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	hostnamegen "github.com/osapi-io/osapi/internal/behaviors/hostname/gen"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	installgen "github.com/osapi-io/osapi/internal/behaviors/install/gen"
	ifacegen "github.com/osapi-io/osapi/internal/behaviors/network/iface/gen"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/provider/node/host"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/authcallout"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerheartbeat"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerkey"
	"github.com/osapi-io/osapi/internal/reconcilers/deadletters"
	"github.com/osapi-io/osapi/internal/reconcilers/enrollmentrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/healthmetrics"
	"github.com/osapi-io/osapi/internal/reconcilers/jobindex"
	"github.com/osapi-io/osapi/internal/reconcilers/joinrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/renewrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/rotaterequests"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
	"github.com/osapi-io/osapi/internal/signer/signertest"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ControllerPublicTestSuite struct {
	suite.Suite
}

// clusterUpgradesName is the name of the instrument of the upgrades, which a
// row replaces.
var clusterUpgradesName = instruments.ClusterUpgrades.Name

func (s *ControllerPublicTestSuite) TearDownSubTest() {
	instruments.ClusterUpgrades.Name = clusterUpgradesName
	controller.ResetReconcilerFns()
	controller.ResetMeterProviderFn()
	validation.RegisterHostnameValidator(nil)
	validation.RegisterOneHostValidator(nil)
	validation.RegisterLookup(validation.RuleInstallObject, nil)
	validation.RegisterLookup(validation.RuleIdleComponents, nil)
	validation.RegisterLookup(validation.RuleScheduleCommand, nil)
}

func TestControllerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ControllerPublicTestSuite))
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

// natsConfig names each stream and bucket that the controller uses.
func natsConfig() config.NATS {
	return config.NATS{
		Stream: config.NATSStream{
			Name:     "JOBS",
			Subjects: "jobs.>",
			Storage:  "memory",
			Replicas: 1,
		},
		KV:  config.NATSKV{Bucket: "job-queue"},
		DLQ: config.NATSDLQ{Storage: "memory", Replicas: 1},
		Audit: config.NATSAudit{
			Stream:   "AUDIT",
			Subject:  "audit",
			Storage:  "memory",
			Replicas: 1,
		},
		Registry:   config.NATSRegistry{Bucket: "agent-registry"},
		Facts:      config.NATSFacts{Bucket: "agent-facts"},
		State:      config.NATSState{Bucket: "agent-state"},
		Objects:    config.NATSObjects{Bucket: "file-objects"},
		FileState:  config.NATSFileState{Bucket: "file-state"},
		Enrollment: config.NATSEnrollment{Bucket: "agent-enrollment"},
		Secrets:    config.NATSSecrets{Bucket: "secrets", History: 5},
		Reconcile:  config.NATSReconcile{Bucket: "reconcile", Storage: "memory", Replicas: 1},
		Cluster:    config.NATSCluster{Bucket: "cluster", Storage: "memory", Replicas: 1},
	}
}

// withVault is cfg with a nats vault default, whose key the signer of cfg
// holds.
func withVault(
	t *testing.T,
	cfg config.Config,
) config.Config {
	_, err := natsvault.CreateKey(context.Background(), osfs.NewWithNoIdm(),
		natsvault.KeyFile(cfg.Signer.KeyDir, "default"))
	require.NoError(t, err)
	cfg.Controller.Secrets.Vaults = []vault.Spec{{Name: "default", Type: "nats"}}

	return cfg
}

// withSecret puts value at key in the vault default of cfg, as the
// controller reads it.
func withSecret(
	t *testing.T,
	cfg config.Config,
	key string,
	value string,
) config.Config {
	nc := natsclient.New(slog.Default(), natsOptions(cfg))
	require.NoError(t, nc.Connect(context.Background()))
	defer nc.Close()
	spec := cfg.Controller.Secrets.Vaults[0]
	v, err := natsvault.Open(context.Background(), nc,
		job.ApplyNamespaceToInfraName(cfg.Controller.NATS.Namespace, cfg.NATS.Secrets.Bucket),
		spec.Name, natsvault.Keys{FS: osfs.NewWithNoIdm(), Dir: cfg.Signer.KeyDir})
	require.NoError(t, err)
	_, err = v.Put(context.Background(), key, []byte(value))
	require.NoError(t, err)

	return cfg
}

// startServer runs an embedded server and returns a controller config that
// connects to it.
func startServer(
	t *testing.T,
) config.Config {
	n := natsConfig()
	n.Server = config.NATSServer{
		Host:      "127.0.0.1",
		Port:      freePort(t),
		StoreDir:  t.TempDir(),
		Namespace: "test",
		Auth:      config.NATSServerAuth{Type: "none"},
	}
	srv, err := server.New(context.Background(), slog.Default(), n, nil)
	require.NoError(t, err)
	t.Cleanup(func() { srv.Stop(context.Background()) })

	var cfg config.Config
	cfg.NATS = n
	cfg.Controller.NATS = config.NATSConnection{
		URLs:       []string{fmt.Sprintf("nats://127.0.0.1:%d", n.Server.Port)},
		Namespace:  "test",
		ClientName: "test-controller",
		Auth:       config.NATSAuth{Type: "none"},
	}
	cfg.Controller.API.Port = freePort(t)
	cfg.Controller.API.JobTimeout = "5s"
	cfg.Controller.API.Security.SigningKeys = []config.SigningKey{
		{ID: "test", Key: "test-key-of-at-least-32-characters"},
	}
	cfg.Controller.PKI.KeyDir = t.TempDir()
	cfg.Controller.PKI.NameGracePeriod = "5m"
	// The signer of the test holds the controller key, the build key and
	// the vault keys.
	cfg.Signer = config.Signer{KeyDir: t.TempDir(), Timeout: "5s"}
	cfg.Signer.Socket = signertest.Start(t, cfg.Signer.KeyDir)
	cfg.Controller.Audit = config.ControllerAudit{
		Batch: 100, Wait: "100ms", Timeout: "2s", RetryMin: "50ms", RetryMax: "1s", Behind: 1000,
		StoreTimeout: "5s",
	}

	return cfg
}

// auditEntry is the entry of action in the audit stream of the NATS that
// cfg names.
func (s *ControllerPublicTestSuite) auditEntry(
	cfg config.Config,
	action string,
) audit.Entry {
	nc, err := bus.Dial(context.Background(), slog.Default(), natsOptions(cfg))
	s.Require().NoError(err)
	defer bus.Close(nc)
	ns := cfg.Controller.NATS.Namespace
	store := audit.NewStreamStore(
		slog.Default(),
		nc,
		job.ApplyNamespaceToInfraName(ns, cfg.NATS.Audit.Stream),
		ns+"."+cfg.NATS.Audit.Subject,
	)
	var found *audit.Entry
	err = store.Scan(context.Background(), 0, func(e audit.Entry) bool {
		if e.Action == action {
			found = &e

			return false
		}

		return true
	})
	s.Require().NoError(err)
	s.Require().NotNil(found)

	return *found
}

// natsOptions are the client options for the NATS that cfg names.
func natsOptions(
	cfg config.Config,
) *natsclient.Options {
	return &natsclient.Options{
		URLs: cfg.Controller.NATS.URLs,
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
		Name: "test",
	}
}

// unwrittenSwitch leaves the keys of cfg as a switch of the controller key
// that stopped before its record: the next key is in place of the key, and
// the record still has the rotation, signed with the old key. It returns
// the fingerprint of the next key.
func unwrittenSwitch(
	t *testing.T,
	cfg config.Config,
) string {
	ctx := context.Background()
	keys := pki.New(osfs.New(), cfg.Signer.KeyDir, "controller", pki.WithAdminRead())
	require.NoError(t, keys.LoadOrGenerate(ctx))
	next, err := keys.Next(ctx)
	require.NoError(t, err)
	rec := pki.ControllerKeyRecord{
		Serial: 1, Current: keys.PublicKey(), Next: next.PublicKey(), StartedAt: time.Now(),
	}
	rec.Sign(keys.PrivateKey())
	require.NoError(t, keys.KeepReplaced(ctx))
	require.NoError(t, keys.Promote(ctx, next))

	nc := natsclient.New(slog.Default(), natsOptions(cfg))
	require.NoError(t, nc.Connect(ctx))
	defer nc.Close()
	kv := bus.StateKV(cfg.Controller.NATS.Namespace, cfg.NATS.State)
	require.NoError(t, nc.KVCreateOrUpdate(ctx, kv))
	data, err := json.Marshal(rec)
	require.NoError(t, err)
	_, err = nc.KVPut(ctx, kv.Bucket, pki.ControllerKeyStateKey, data)
	require.NoError(t, err)

	return next.Fingerprint()
}

func (s *ControllerPublicTestSuite) TestNew() {
	// nextFP is the fingerprint of the key that a row switched to.
	var nextFP string
	tests := []struct {
		name       string
		cfg        func() config.Config
		opts       []controller.Option
		wantErr    string
		wantVaults []string
		// validateFunc checks the controller of cfg after it started.
		validateFunc func(cfg config.Config)
		// wantStaleAfter is the delete_after that the stale-machine
		// reconciler gets, with the admission watcher; zero is none.
		wantStaleAfter time.Duration
		// wantNotify is a conditions reconciler with a notifier.
		wantNotify bool
		// noSpec is a controller that keeps no Cluster spec.
		noSpec bool
		// wantHandlers are the request handlers that only the config of the
		// row has.
		wantHandlers []*reconciler.Definition
		// wantSinks are the reconcilers of the audit sinks, which are steps
		// of each controller too.
		wantSinks []string
		// noMeter is the instrument that the meter provider does not make.
		noMeter string
	}{
		{
			name: "when the instrument JobsCreated is not made does not start",
			cfg:  func() config.Config { return startServer(s.T()) },
			opts: []controller.Option{
				controller.WithMeterProvider(sdkmetric.NewMeterProvider()),
			},
			noMeter: instruments.JobsCreated.Name,
			wantErr: "the instrument " + instruments.JobsCreated.Name + ": boom",
		},
		{
			name: "when the instrument JobStoreBytes is not made does not start",
			cfg:  func() config.Config { return startServer(s.T()) },
			opts: []controller.Option{
				controller.WithMeterProvider(sdkmetric.NewMeterProvider()),
			},
			noMeter: instruments.JobStoreBytes.Name,
			wantErr: "the instrument " + instruments.JobStoreBytes.Name + ": boom",
		},
		{
			name: "when the instrument ClusterRolloutHosts is not made does not start",
			cfg:  func() config.Config { return startServer(s.T()) },
			opts: []controller.Option{
				controller.WithMeterProvider(sdkmetric.NewMeterProvider()),
			},
			noMeter: instruments.ClusterRolloutHosts.Name,
			wantErr: "the instruments of the rollout: boom",
		},
		{
			name: "when NATS runs serves the API and answers health checks",
			cfg:  func() config.Config { return startServer(s.T()) },
		},
		{
			name: "when a reconciler is paused, the health status names it and the controller is ready",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				nc := natsclient.New(slog.Default(), natsOptions(cfg))
				s.Require().NoError(nc.Connect(context.Background()))
				defer nc.Close()
				kv := bus.ReconcileKV(cfg.Controller.NATS.Namespace, cfg.NATS.Reconcile)
				s.Require().NoError(nc.KVCreateOrUpdate(context.Background(), kv))
				_, err := nc.KVPut(context.Background(), kv.Bucket, "control.hostname.pause",
					[]byte(`{"paused":true}`))
				s.Require().NoError(err)
				return cfg
			},
			validateFunc: func(cfg config.Config) {
				key := cfg.Controller.API.Security.SigningKeys[0]
				token, err := authtoken.New().Generate(authtoken.Key{ID: key.ID, Secret: key.Key},
					[]types.Role{types.RoleObserver}, "test", nil, nil)
				s.Require().NoError(err)
				api := client.New(
					fmt.Sprintf("http://127.0.0.1:%d", cfg.Controller.API.Port), token)
				s.Eventually(func() bool {
					ready, err := api.Health.Ready(context.Background())

					return err == nil && ready.Data.Status == "ready"
				}, 5*time.Second, 50*time.Millisecond)
				got, err := api.Health.Status(context.Background(), client.HealthStatusParams{})
				s.Require().NoError(err)
				var text string
				for _, c := range got.Data.Checks {
					if c.Name == "reconcilers" {
						text = c.Error
					}
				}
				s.Contains(text, "1 paused: hostname")
			},
		},
		{
			name: "when the API serves TLS with no certificate, it makes api.crt and audits it",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.API.TLS.Enabled = true
				return cfg
			},
			validateFunc: func(cfg config.Config) {
				s.NoFileExists(controller.Pending(cfg, nil).File())
				e := s.auditEntry(cfg, "cert.create")
				s.Equal("api", e.Target)
				s.Equal("controller", e.User)
				s.Equal(audit.ActorSystem, e.Actor)
			},
		},
		{
			name: "when a route is wired wrong does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				wiring.Report(errors.New("endpoint: no deps given to the server"))
				return cfg
			},
			wantErr: "the controller's routes are wired wrong: endpoint: no deps given",
		},
		{
			// Only the controller-key reconciler runs, whose first step loads
			// the record.
			name: "when the controller key moved and its record was not written, writes the record at the start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				nextFP = unwrittenSwitch(s.T(), cfg)
				controller.SetNewManagerFn(func(c reconciler.Config) (*reconciler.Manager, error) {
					c.Definitions = []*reconciler.Definition{
						reconciler.Lookup(controllerkey.Reconciler.Name()),
					}

					return reconciler.New(c)
				})
				return cfg
			},
			validateFunc: func(cfg config.Config) {
				nc := natsclient.New(slog.Default(), natsOptions(cfg))
				s.Require().NoError(nc.Connect(context.Background()))
				defer nc.Close()
				bucket := bus.StateKV(cfg.Controller.NATS.Namespace, cfg.NATS.State).Bucket
				s.Eventually(func() bool {
					entry, err := nc.KVGet(context.Background(), bucket, pki.ControllerKeyStateKey)
					if err != nil {
						return false
					}
					var rec pki.ControllerKeyRecord
					if json.Unmarshal(entry.Value(), &rec) != nil {
						return false
					}

					return !rec.Rotating() && pki.FingerprintOf(rec.Current) == nextFP
				}, 5*time.Second, 50*time.Millisecond)
			},
		},
		{
			name: "when PKI, stale cleanup, notifications and metrics are on starts each of them",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.PKI.RotationGracePeriod = "1h"
				cfg.Controller.PKI.DeleteAfter = "720h"
				cfg.Controller.Notifications.Enabled = true
				return cfg
			},
			opts: []controller.Option{
				controller.WithMeterProvider(sdkmetric.NewMeterProvider()),
			},
			wantStaleAfter: 720 * time.Hour,
			wantNotify:     true,
		},
		{
			name: "when the join is in operator mode serves renewals",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				acct, err := nkeys.CreateAccount()
				s.Require().NoError(err)
				seed, err := acct.Seed()
				s.Require().NoError(err)
				cfg.Controller.Join.Account, err = acct.PublicKey()
				s.Require().NoError(err)
				cfg.Controller.Join.SigningKeyFile = filepath.Join(s.T().TempDir(), "signing.nk")
				s.Require().NoError(os.WriteFile(cfg.Controller.Join.SigningKeyFile, seed, 0o600))
				return cfg
			},
			wantHandlers: []*reconciler.Definition{
				reconciler.Lookup(renewrequests.Reconciler.Name()),
			},
		},
		{
			name: "when the join is through a server's auth callout serves it",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				acct, err := nkeys.CreateAccount()
				s.Require().NoError(err)
				seed, err := acct.Seed()
				s.Require().NoError(err)
				cfg.Controller.Join.Callout.IssuerKeyFile = filepath.Join(
					s.T().TempDir(),
					"issuer.nk",
				)
				cfg.Controller.Join.Callout.Account = "OSAPI"
				cfg.Controller.Join.Callout.Auth = config.NATSAuth{
					Type: "user_pass", Username: "callout", Password: "pw",
				}
				s.Require().
					NoError(os.WriteFile(cfg.Controller.Join.Callout.IssuerKeyFile, seed, 0o600))
				return cfg
			},
			wantHandlers: []*reconciler.Definition{
				reconciler.Lookup(authcallout.Reconciler.Name()),
			},
		},
		{
			name: "when a duration of the config does not parse does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.API.JobTimeout = "soon"
				return cfg
			},
			wantErr: `controller.api.job_timeout: time: invalid duration "soon"`,
		},
		{
			name: "when the issuer key of the auth callout does not load does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.Join.Callout.IssuerKeyFile = "/no/such/key"
				return cfg
			},
			wantErr: "auth callout: read the issuer key",
		},
		{
			name: "when the join's signing key does not load does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.Join.SigningKeyFile = "/no/such/key"
				return cfg
			},
			wantErr: "join over NATS: read the signing key",
		},
		{
			name: "when the enrollment bucket fails does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.NATS.Enrollment.Bucket = "bad name"
				return cfg
			},
			wantErr: "create the enrollment KV bucket",
		},
		{
			name: "when the reconcile bucket fails does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.NATS.Reconcile.Bucket = "bad name"
				return cfg
			},
			wantErr: "create the reconcile KV bucket",
		},
		{
			name: "when an instrument of the Cluster reconciler has a bad name does not start",
			cfg: func() config.Config {
				instruments.ClusterUpgrades.Name = "a bad name"
				return startServer(s.T())
			},
			opts: []controller.Option{
				controller.WithMeterProvider(sdkmetric.NewMeterProvider()),
			},
			wantErr: "the metrics of the Cluster reconciler:",
		},
		{
			name: "when the cluster bucket fails does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.NATS.Cluster.Bucket = "bad name"
				return cfg
			},
			wantErr: "create the cluster KV bucket",
		},
		{
			name: "when no cluster bucket is named starts with no Cluster spec",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.NATS.Cluster.Bucket = ""
				return cfg
			},
			noSpec: true,
		},
		{
			name: "when a reconciler takes other deps does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				controller.SetProvideFn(func(controller.ExportProvided) error {
					return errors.New("the deps of the reconciler are wrong")
				})
				return cfg
			},
			wantErr: "the deps of the reconciler are wrong",
		},
		{
			name: "when the reconciler manager cannot start does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				controller.SetNewManagerFn(func(reconciler.Config) (*reconciler.Manager, error) {
					return nil, errors.New("a bucket is missing")
				})
				return cfg
			},
			wantErr: "a bucket is missing",
		},
		{
			name:       "when a vault is configured opens it",
			cfg:        func() config.Config { return withVault(s.T(), startServer(s.T())) },
			wantVaults: []string{"default"},
		},
		{
			name: "when a signing key is a reference resolves it from the vault",
			cfg: func() config.Config {
				cfg := withSecret(s.T(), withVault(s.T(), startServer(s.T())), "jwt",
					"0123456789abcdef0123456789abcdef")
				cfg.Controller.API.Security.SigningKeys[0].Key = "secret://default/jwt"
				return cfg
			},
			wantVaults: []string{"default"},
		},
		{
			name: "when a signing key is a reference of a key that is not there returns the error",
			cfg: func() config.Config {
				cfg := withVault(s.T(), startServer(s.T()))
				cfg.Controller.API.Security.SigningKeys[0].Key = "secret://default/none"
				return cfg
			},
			wantErr: `resolve the references of the config: controller.api.security.signing_keys[0].key: secret://default/none: the vault "default" has no key "none"`,
		},
		{
			name: "when there is no signing key and its file cannot be read returns the error",
			cfg: func() config.Config {
				cfg := withVault(s.T(), startServer(s.T()))
				cfg.Controller.API.Security.SigningKeys = nil
				cfg.Controller.PKI.KeyDir = s.T().TempDir()
				s.Require().
					NoError(os.Mkdir(filepath.Join(cfg.Controller.PKI.KeyDir, config.SigningKeyFile), 0o700))
				return cfg
			},
			wantErr: "read the signing key",
		},
		{
			name: "when the value of a signing key breaks its rule returns the error",
			cfg: func() config.Config {
				cfg := withSecret(s.T(), withVault(s.T(), startServer(s.T())), "jwt", "short")
				cfg.Controller.API.Security.SigningKeys[0].Key = "secret://default/jwt"
				return cfg
			},
			wantErr: `the value of secret://default/jwt breaks its rule "signing_key"`,
		},
		{
			name: "when the key of a vault is not there, the signer makes it, and the vault opens",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.Secrets.Vaults = []vault.Spec{{Name: "default", Type: "nats"}}
				return cfg
			},
			wantVaults: []string{"default"},
		},
		{
			name: "when the signer cannot read the key of a vault returns the error",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.Secrets.Vaults = []vault.Spec{{Name: "default", Type: "nats"}}
				s.Require().
					NoError(os.Mkdir(natsvault.KeyFile(cfg.Signer.KeyDir, "default"), 0o700))
				return cfg
			},
			wantErr: `vault "default": make its key: `,
		},
		{
			name: "when no secrets bucket is named and a vault needs it returns the error",
			cfg: func() config.Config {
				cfg := withVault(s.T(), startServer(s.T()))
				cfg.NATS.Secrets.Bucket = ""
				return cfg
			},
			wantErr: `vault "default": nats.secrets.bucket is empty`,
		},
		{
			name: "when nothing listens returns the error",
			cfg: func() config.Config {
				var cfg config.Config
				cfg.Controller.NATS = config.NATSConnection{
					URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", freePort(s.T()))},
					Auth: config.NATSAuth{Type: "none"},
				}
				return cfg
			},
			wantErr: "connect to NATS: ",
		},
		{
			name: "when the config names a sink the controller makes its consumer, with its entry",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.Audit.Sinks = []config.AuditSink{{
					Name: "logs", Type: "syslog", Config: map[string]any{"address": "127.0.0.1:1"},
				}}
				return cfg
			},
			wantSinks: []string{"audit-sink-logs"},
			validateFunc: func(cfg config.Config) {
				e := s.auditEntry(cfg, "audit_sink.create")
				s.Equal("logs", e.Target)
				s.Equal(audit.ActorSystem, e.Actor)
			},
		},
		{
			name: "when a wait of the audit sinks is not a duration returns the error",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.Audit.Wait = "soon"
				return cfg
			},
			wantErr: "controller.audit.wait: ",
		},
		{
			name: "when the consumer of a sink cannot be made returns the error",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.Audit.Sinks = []config.AuditSink{{
					Name: "a.b", Type: "syslog", Config: map[string]any{"address": "127.0.0.1:1"},
				}}
				return cfg
			},
			wantErr: "make the consumer of the audit sink a.b: ",
		},
		{
			name: "when the audit stream fails returns the error",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.NATS.Audit.Stream = "bad name"
				return cfg
			},
			wantErr: "create audit stream: ",
		},
		{
			name: "when the API's certificate does not load returns the error",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Controller.API.TLS = config.ServerTLS{
					Enabled: true, CertFile: "/none.crt", KeyFile: "/none.key",
				}
				return cfg
			},
			wantErr: "load the API's certificate: ",
		},
		{
			name: "when the signer has half of the controller key returns the error",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				s.Require().NoError(os.WriteFile(
					filepath.Join(cfg.Signer.KeyDir, "controller.skey"), []byte{1}, 0o600))
				return cfg
			},
			wantErr: "load or generate controller keypair: ",
		},
		{
			name: "when the signer does not answer, the controller does not start",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				cfg.Signer.Socket = filepath.Join(s.T().TempDir(), "none.sock")
				return cfg
			},
			wantErr: "load or generate controller keypair: reach the signer on ",
		},
		{
			name: "when the build key does not load returns the error",
			cfg: func() config.Config {
				cfg := startServer(s.T())
				s.Require().NoError(os.WriteFile(
					filepath.Join(cfg.Signer.KeyDir, "build.skey"), []byte{1}, 0o600))
				return cfg
			},
			wantErr: "load or make the build key: ",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// The deps that the controller gives the reconcilers. A row that
			// sets its own provide replaces this one.
			var got controller.ExportProvided
			controller.SetProvideFn(func(d controller.ExportProvided) error {
				got = d

				return controller.ExportProvide(d)
			})

			if tc.noMeter != "" {
				controller.SetMeterProviderFn(func(*sdkmetric.MeterProvider) metric.MeterProvider {
					return failingProvider{fail: tc.noMeter}
				})
			}
			cfg := tc.cfg()
			c, err := controller.New(ctx, slog.Default(), cfg, tc.opts...)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Nil(c)
				return
			}
			s.Require().NoError(err)
			s.Require().NoError(c.Start())
			if tc.validateFunc != nil {
				tc.validateFunc(cfg)
			}
			s.NoError(c.CheckHealth(context.Background()))
			s.Contains(c.SubComponents(), "controller.api")
			s.Equal(tc.wantVaults, c.Vaults().Names())
			s.Equal(tc.wantStaleAfter, got.StaleMachine.After)
			s.Equal(tc.wantStaleAfter > 0, got.StaleMachine.Admission != nil)
			s.NotNil(got.StaleMachine.Seen)
			s.NotNil(got.StaleMachine.Names)
			s.Equal(5*time.Minute, got.StaleMachine.Grace)
			s.NotNil(got.ControllerKey.Rotation)
			s.NotNil(got.NATSCert.Rotation)
			s.Equal(tc.wantNotify, got.Conditions.Notifier != nil)
			s.NotNil(got.Conditions.Store)
			s.Equal("test-agent-registry", got.Conditions.Registry)
			s.Equal("test-reconcile", got.Conditions.Records)
			s.NotNil(got.Pending.Jobs)
			s.IsType(&admission.Watcher{}, got.KeyCache.Keys)
			s.NotNil(got.KeyCache.Audit)
			s.Equal(tc.noSpec, got.Cluster.Spec == nil)
			s.Equal(tc.noSpec, got.Cluster.Build == cluster.Build{})
			s.NotNil(got.Cluster.Agents)
			s.Equal(cluster.Install{}, got.Cluster.Install)
			// Each request handler that the config has subscribes: its
			// reconciler finds no error.
			handlers := append([]*reconciler.Definition{
				reconciler.Lookup(
					enrollmentrequests.Reconciler.Name(),
				),
				reconciler.Lookup(joinrequests.Reconciler.Name()),
				reconciler.Lookup(rotaterequests.Reconciler.Name()),
			}, tc.wantHandlers...)
			// The health metrics, the index of the jobs, the records of the
			// dead letters and the heartbeat are steps of each controller.
			s.Len(got.Steps, len(handlers)+4+len(tc.wantSinks))
			var sinkSteps []string
			for d := range got.Steps {
				if strings.HasPrefix(d.Name, "audit-sink-") {
					sinkSteps = append(sinkSteps, d.Name)
				}
			}
			s.Equal(tc.wantSinks, sinkSteps)
			s.Contains(got.Steps, reconciler.Lookup(healthmetrics.Reconciler.Name()))
			s.Contains(got.Steps, reconciler.Lookup(jobindex.Reconciler.Name()))
			s.Contains(got.Steps, reconciler.Lookup(deadletters.Reconciler.Name()))
			s.Contains(got.Steps, reconciler.Lookup(controllerheartbeat.Reconciler.Name()))
			for _, d := range handlers {
				s.Require().Contains(got.Steps, d)
				s.NoError(got.Steps[d](ctx))
				s.NoError(got.Steps[d](ctx))
			}
			c.Stop(context.Background())
		})
	}
}

func (s *ControllerPublicTestSuite) TestRegisterTargetValidator() {
	tests := []struct {
		name         string
		agents       []job.AgentInfo
		err          error
		validateFunc func()
	}{
		{
			name: "when the agents answer resolves a hostname to its machine ID",
			agents: []job.AgentInfo{
				{MachineID: "machine-1", Hostname: "web-01", State: "Ready", Verified: true},
			},
			validateFunc: func() {
				s.Equal("machine-1", validation.ResolveTarget(context.Background(), "web-01"))
			},
		},
		{
			name: "when the agents fail leaves the target as it is",
			err:  errBoom,
			validateFunc: func() {
				s.Equal("web-01", validation.ResolveTarget(context.Background(), "web-01"))
			},
		},
		{
			name: "when the only ready agent is on darwin, a job to _any of a Linux method is refused",
			agents: []job.AgentInfo{
				{
					MachineID: "machine-1", Hostname: "mac-01", State: "Ready", Verified: true,
					OSInfo: &host.Result{Family: "darwin"},
				},
				{MachineID: "machine-2", Hostname: "web-01", State: "Draining", Verified: true},
			},
			validateFunc: func() {
				got, ok := validation.Struct(context.Background(), installgen.GetRequest{
					Hostname: "_any", Components: []install.Part{install.Agent},
				})
				s.False(ok)
				s.Equal("hostname: no ready agent runs install · get: 1 agent is draining; "+
					"1 agent is on darwin, where the method does not run (rule valid_target)", got)
			},
		},
		{
			name: "when a ready agent is on debian, a job to _any of a Linux method goes",
			agents: []job.AgentInfo{{
				MachineID: "machine-1", Hostname: "web-01", State: "Ready", Verified: true,
				OSInfo: &host.Result{Family: "debian"},
			}},
			validateFunc: func() {
				_, ok := validation.Struct(context.Background(), installgen.GetRequest{
					Hostname: "_any", Components: []install.Part{install.Agent},
				})
				s.True(ok)
			},
		},
		{
			name: "when the host only reports a label, a scope of that label does not cover it",
			agents: []job.AgentInfo{{
				MachineID: "machine-1", Hostname: "web-01", State: "Ready", Verified: true,
				Signed: true, Labels: map[string]string{"group": "web"},
				ReportedLabels: map[string]string{"group": "db"},
			}},
			validateFunc: func() {
				s.False(validation.InScope(context.Background(), "web-01", []string{"group:db"}))
				s.True(validation.InScope(context.Background(), "web-01", []string{"group:web"}))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			jobs := jobmocks.NewMockJobClient(gomock.NewController(s.T()))
			jobs.EXPECT().ListAgents(gomock.Any()).Return(tc.agents, tc.err).AnyTimes()

			controller.ExportRegisterTargetValidator(jobs)

			tc.validateFunc()
		})
	}
}

// TestOneHost sends the requests of an interface create and update through
// their validate tags, as the routes do: an address, a MAC address and
// no_wait are each for one host.
func (s *ControllerPublicTestSuite) TestOneHost() {
	web := map[string]string{"group": "web"}
	agent := func(id string, labels map[string]string, state types.AgentState) job.AgentInfo {
		return job.AgentInfo{
			MachineID: id, Hostname: "host-" + id, Labels: labels, State: state,
			Verified: true, Signed: true,
		}
	}
	two := []job.AgentInfo{
		agent("m-1", web, types.AgentReady), agent("m-2", nil, types.AgentReady),
	}
	create := func(target string, body ifacegen.InterfaceCreateRequest) ifacegen.CreateRequest {
		return ifacegen.CreateRequest{Hostname: target, Name: "eth0", Body: body}
	}
	addresses := []string{"192.0.2.5/24"}
	address := ifacegen.InterfaceCreateRequest{Addresses: addresses}
	refused := func(field string, target string) string {
		return field + ": the target " + target + " is 2 hosts, and the field is for one host " +
			"(rule one_host)"
	}

	tests := []struct {
		name    string
		in      any
		agents  []job.AgentInfo
		listErr error
		want    string
	}{
		{
			name: "when the target is one machine, an address is valid",
			in:   create("m-1", address), agents: two,
		},
		{
			name: "when the target is _any, it is one host",
			in:   create("_any", address), agents: two,
		},
		{
			name: "when _all is one host, an address is valid",
			in:   create("_all", address), agents: two[:1],
		},
		{
			name: "when _all is two hosts, an address is refused",
			in:   create("_all", address), agents: two,
			want: refused("Body.addresses", "_all"),
		},
		{
			name: "when _all is two hosts, a MAC address is refused",
			in: create("_all", ifacegen.InterfaceCreateRequest{
				MACAddress: "52:54:00:aa:bb:cc",
			}),
			agents: two,
			want:   refused("Body.mac_address", "_all"),
		},
		{
			name: "when _all is two hosts, an update is refused too",
			in: ifacegen.UpdateRequest{
				Hostname: "_all", Name: "eth0",
				Body: ifacegen.InterfaceUpdateRequest{Addresses: addresses},
			},
			agents: two,
			want:   refused("Body.addresses", "_all"),
		},
		{
			name: "when _all is two hosts, no_wait is refused",
			in: ifacegen.CreateRequest{
				Hostname: "_all", Name: "eth0", NoWait: true,
				Body: ifacegen.InterfaceCreateRequest{DHCP4: true},
			},
			agents: two,
			want:   refused("no_wait", "_all"),
		},
		{
			name: "when the target is _any, no_wait is valid",
			in: ifacegen.CreateRequest{
				Hostname: "_any", Name: "eth0", NoWait: true,
				Body: ifacegen.InterfaceCreateRequest{DHCP4: true},
			},
			agents: two,
		},
		{
			name: "when _all is two hosts, DHCP is valid",
			in:   create("_all", ifacegen.InterfaceCreateRequest{DHCP4: true}), agents: two,
		},
		{
			name: "when a label is one host, an address is valid",
			in:   create("group:web", address), agents: two,
		},
		{
			name: "when a label is a host and a drained one, it is refused",
			in:   create("group:web", address),
			agents: []job.AgentInfo{
				agent("m-1", web, types.AgentReady), agent("m-2", web, types.AgentDraining),
			},
			want: refused("Body.addresses", "group:web"),
		},
		{
			name: "when a label is a host and a cordoned one, it is refused",
			in:   create("group:web", address),
			agents: []job.AgentInfo{
				agent("m-1", web, types.AgentReady), agent("m-2", web, types.AgentCordoned),
			},
			want: refused("Body.addresses", "group:web"),
		},
		{
			name: "when the agents cannot be listed, an address for more hosts is refused",
			in:   create("_all", address), listErr: errBoom,
			want: "Body.addresses: the controller could not count the hosts of the target: " +
				"try again (rule one_host)",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			jobs := jobmocks.NewMockJobClient(gomock.NewController(s.T()))
			jobs.EXPECT().ListAgents(gomock.Any()).Return(tc.agents, tc.listErr).AnyTimes()
			controller.ExportRegisterTargetValidator(jobs)

			got, _ := validation.Struct(context.Background(), tc.in)
			s.Equal(tc.want, got)
		})
	}
}

// TestRegisterHostnameValidator sends the request of a hostname update through
// its validate tags, with m-1 as app-01, as the route does.
func (s *ControllerPublicTestSuite) TestRegisterHostnameValidator() {
	web := map[string]string{"group": "web"}
	agent := func(id string, labels map[string]string) job.AgentInfo {
		return job.AgentInfo{
			MachineID: id,
			Hostname:  "host-" + id,
			Labels:    labels,
			State:     "Ready",
			Verified:  true,
			Signed:    true,
		}
	}
	cordoned := agent("m-2", web)
	cordoned.State = "Cordoned"
	const held = "Body.name: the name is held by a different admitted machine: " +
		"web-01 is a name of machine m-2; use a different name, or delete that machine first: " +
		"osapi client admission delete --machine-id m-2 (rule free_hostname)"

	tests := []struct {
		name   string
		target string
		// holder is the machine ID of the admitted machine that has web-01.
		holder string
		agents []job.AgentInfo
		// listErr and keysErr are the errors of the registry and of the store.
		listErr error
		keysErr error
		want    string
	}{
		{
			name:   "when no machine has the name, the request is valid",
			target: "m-1", agents: []job.AgentInfo{agent("m-1", nil)},
		},
		{
			name:   "when the host has the name already, the request is valid",
			target: "m-1", holder: "m-1", agents: []job.AgentInfo{agent("m-1", nil)},
		},
		{
			name:   "when the target is a hostname, it is checked as its machine",
			target: "host-m-1", holder: "m-1", agents: []job.AgentInfo{agent("m-1", nil)},
		},
		{
			name:   "when a different machine has the name, the error names it",
			target: "m-1", holder: "m-2", agents: []job.AgentInfo{agent("m-1", nil)},
			want: held,
		},
		{
			name:   "when _any is the one host that has the name, the request is valid",
			target: "_any", holder: "m-2", agents: []job.AgentInfo{agent("m-2", nil)},
		},
		{
			name:   "when _any can be a host that does not have the held name, it is refused",
			target: "_any", holder: "m-2",
			agents: []job.AgentInfo{agent("m-2", nil), agent("m-1", nil)},
			want:   held,
		},
		{
			name:   "when _any is no host now, a held name is refused",
			target: "_any", holder: "m-2",
			want: held,
		},
		{
			name:   "when _all is two hosts, it is refused",
			target: "_all", agents: []job.AgentInfo{agent("m-1", nil), agent("m-2", nil)},
			want: "Body.name: the target _all is 2 hosts, and a hostname names one host: " +
				"rename each host by its own name (rule free_hostname)",
		},
		{
			name:   "when a label is two hosts, it is refused",
			target: "group:web",
			agents: []job.AgentInfo{agent("m-1", web), agent("m-2", web), agent("m-3", nil)},
			want: "Body.name: the target group:web is 2 hosts, and a hostname names one host: " +
				"rename each host by its own name (rule free_hostname)",
		},
		{
			name:   "when a label is one host and a drained host, it is refused",
			target: "group:web",
			agents: []job.AgentInfo{agent("m-1", web), cordoned},
			want: "Body.name: the target group:web is 2 hosts, and a hostname names one host: " +
				"rename each host by its own name (rule free_hostname)",
		},
		{
			name:   "when a label is one host, the request is valid",
			target: "group:web",
			agents: []job.AgentInfo{agent("m-1", web), agent("m-3", nil)},
		},
		{
			name:   "when the agents cannot be listed, the request is refused",
			target: "_any", listErr: errBoom,
			want: "Body.name: the controller could not read the names of the admitted machines: " +
				"try again (rule free_hostname)",
		},
		{
			name:   "when the store cannot be read, the request is refused",
			target: "m-1", agents: []job.AgentInfo{agent("m-1", nil)}, keysErr: errBoom,
			want: "Body.name: the controller could not read the names of the admitted machines: " +
				"try again (rule free_hostname)",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			ctrl := gomock.NewController(s.T())
			jobs := jobmocks.NewMockJobClient(ctrl)
			jobs.EXPECT().ListAgents(gomock.Any()).Return(tc.agents, tc.listErr).AnyTimes()
			keys := jobmocks.NewMockAgentKeyStore(ctrl)
			keys.EXPECT().RefuseHeldHostname(gomock.Any(), gomock.Any(), "web-01").
				DoAndReturn(func(_ context.Context, id string, name string) error {
					if tc.keysErr != nil || tc.holder == "" || tc.holder == id {
						return tc.keysErr
					}

					return &job.HostnameHeldError{Hostname: name, MachineID: tc.holder}
				}).AnyTimes()
			controller.ExportRegisterTargetValidator(jobs)
			controller.ExportRegisterHostnameValidator(slog.New(slog.DiscardHandler), jobs, keys)

			// The target has rules of its own, whose errors are not of the name.
			got, _ := validation.Struct(context.Background(), hostnamegen.UpdateRequest{
				Hostname: tc.target,
				Body:     hostnamegen.HostnameUpdateRequest{Name: "web-01"},
			})
			if _, name, ok := strings.Cut(got, "; Body.name"); ok {
				got = "Body.name" + name
			}
			s.Equal(tc.want, got)
		})
	}
}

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

package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/certrotation"
	"github.com/osapi-io/osapi/internal/controller/jointoken"
	"github.com/osapi-io/osapi/internal/controller/keyrotation"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/natscallout"
	"github.com/osapi-io/osapi/internal/natsjwt"
	"github.com/osapi-io/osapi/internal/natsrevoke"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/validation"
)

// hostFS is the filesystem of the host, which the package reads and
// writes.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// defaultControllerKeyGrace is the overlap of a rotation of the
// controller's key when controller.pki.rotation_grace_period is empty.
const defaultControllerKeyGrace = 24 * time.Hour

// enrollment is what startEnrollment started: the watcher, which the agent
// and admission handlers list, accept and reject agents with, and the
// rotation of the controller's key, which the pki handlers start and show.
type enrollment struct {
	watcher  *admission.Watcher
	rotation *keyrotation.Rotation
	certs    *certrotation.Rotation
	// revoker is nil when the controller has no account JWT.
	revoker *natsrevoke.Revoker
}

// servedNATSCert reads the certificate that the NATS server serves, with a
// handshake of the controller's own connection to NATS.
func servedNATSCert(
	cfg config.Config,
) func(ctx context.Context) ([]byte, error) {
	return func(ctx context.Context) ([]byte, error) {
		return bus.ServedCert(ctx, cfg.Controller.NATS)
	}
}

// natsCertSource is the NATS server's certificate in cfg.
func natsCertSource(
	cfg config.Config,
) pki.CertSource {
	var out pki.CertSource
	for _, src := range config.CertSources(cfg) {
		if src.Name == "nats" {
			out = src
		}
	}

	return out
}

// startEnrollment loads or makes the controller keypair, and starts the
// enrollment watcher and the rotation of the controller's key. If the enrollment bucket does not open,
// the controller does not start: PKI is always on, and an agent that is not
// admitted takes no job.
func startEnrollment(
	ctx context.Context,
	log *slog.Logger,
	conn *jobclient.Connection,
	namespace string,
	cfg config.Config,
	auditLog audit.Writer,
) (enrollment, error) {
	enrollmentCfg := bus.EnrollmentKV(namespace, cfg.NATS.Enrollment)
	if err := conn.NATS.KVCreateOrUpdate(ctx, enrollmentCfg); err != nil {
		return enrollment{}, fmt.Errorf("create the enrollment KV bucket: %w", err)
	}

	keys := pki.New(osfs.New(), cfg.Controller.PKI.KeyDir, componentController, pki.WithAdminRead())
	if err := keys.LoadOrGenerate(ctx); err != nil {
		return enrollment{}, fmt.Errorf("load or generate controller keypair: %w", err)
	}
	// The controller verifies the job records that it signed with its own
	// key: a reader refuses a record that it cannot verify.
	keys.SetControllerPublicKey(keys.PublicKey())

	log.Info(
		"controller PKI initialized",
		slog.String("fingerprint", keys.Fingerprint()),
		slog.String("key_dir", cfg.Controller.PKI.KeyDir),
	)

	// The job client signs job payloads from now on, and verifies the
	// answers of agents as they arrive.
	conn.Jobs.SetPKISigner(keys)

	watcher := admission.NewWatcher(
		log,
		conn.NATS,
		conn.NATS,
		enrollmentCfg.Bucket,
		keys,
		cfg.Controller.PKI.AutoAdmit,
		namespace,
	)

	// Verify the answers of agents against the key recorded when each agent
	// was accepted. The watcher owns those records, so verification reads
	// what acceptance wrote and shares its cache.
	conn.Jobs.SetAgentKeyStore(watcher.KeyStore())
	if auditLog != nil {
		conn.Jobs.SetAudit(auditLog)
	}

	// Unverified registrations stop deciding where work goes. Both sides of
	// this turn on together: the store makes verification possible.
	validation.SetEnforceVerifiedRegistrations(true)

	// A rotation replaces the key of an agent. The replaced key stays
	// acceptable for the configured window, so that a message signed just
	// before the rotation is not rejected for arriving late.
	grace, err := time.ParseDuration(cfg.Controller.PKI.RotationGracePeriod)
	if err == nil {
		watcher.SetRotationGracePeriod(grace)
	}
	// With no grace period, a rotation of the controller's key would switch
	// at once, and cut off each agent that does not have the next key yet.
	if grace <= 0 {
		grace = defaultControllerKeyGrace
	}

	// A join takes a use of a token in the same bucket that join token
	// create writes.
	tokens := jointoken.Store{KV: conn.NATS, Bucket: enrollmentCfg.Bucket, Now: time.Now}
	watcher.SetJoinTokens(tokens)

	// Each admission decision is an event of the machine's timeline.
	watcher.SetTimeline(conn.Jobs)

	background(ctx, log, "enrollment watcher", watcher.Start)

	// A join over NATS: the agent sends the same signed request as over
	// HTTPS, and gets the NATS user that it connects with after the join.
	if auditLog != nil {
		watcher.SetAudit(auditLog)
	}
	agentUser, mint, err := joinAgentUser(cfg, namespace)
	if err != nil {
		return enrollment{}, fmt.Errorf("join over NATS: %w", err)
	}
	// In operator mode, a revocation, a rejection or a delete cuts the
	// machine's NATS user from the server at once.
	// A setup from before it has no account JWT until osapi nats auth
	// operator update, or the next start of osapi's own NATS server, writes
	// one: until then a removed agent is cut when its JWT expires.
	var revoker *natsrevoke.Revoker
	if f := cfg.Controller.Join.Revocation.AccountJWTFile; f != "" {
		if _, err := hostFS.Stat(f); err != nil {
			log.Warn(
				"no account JWT for the revocation of an agent's NATS user; a removed agent is cut from NATS when its JWT expires",
				slog.String("account_jwt_file", f),
				slog.String("fix", "osapi nats auth operator update"),
			)
		} else if revoker, err = startRevocation(ctx, log, cfg, conn, enrollmentCfg.Bucket, watcher, auditLog); err != nil {
			return enrollment{}, fmt.Errorf("NATS user revocation: %w", err)
		}
	}
	background(ctx, log, "join over NATS", func(ctx context.Context) error {
		return watcher.ServeJoin(ctx, conn.NATS.QueueSubscribe, agentUser)
	})
	// With a NATS server's auth callout, the controller decides each
	// connection of a join or an agent.
	if cfg.Controller.Join.Callout.IssuerKeyFile != "" {
		svc, err := calloutService(cfg, namespace, watcher, tokens, log)
		if err != nil {
			return enrollment{}, fmt.Errorf("auth callout: %w", err)
		}
		background(ctx, log, "auth callout", func(ctx context.Context) error {
			c, err := calloutConnect(ctx, log, cfg)
			if err != nil {
				return err
			}
			defer bus.Close(c.NC)

			return svc.Serve(ctx, c)
		})
	}
	// In operator mode an agent renews the JWT of its NATS user; only an
	// admitted machine gets a new one.
	if mint != nil {
		background(ctx, log, "renewal over NATS", func(ctx context.Context) error {
			return watcher.ServeRenew(ctx, conn.NATS.QueueSubscribe, mint)
		})
	}

	// An admitted agent rotates its keys over NATS, in each auth mode.
	background(ctx, log, "key rotation over NATS", func(ctx context.Context) error {
		return watcher.ServeRotate(ctx, conn.NATS.QueueSubscribe)
	})

	// The controller's own key rotates with no new admission of the agents:
	// the grace period is the overlap, in which both keys verify.
	// A retired key verifies the jobs that it signed for its lifetime only,
	// so that a leaked old key cannot sign a stored job forever. An empty
	// or bad lifetime is the default.
	//nolint:errcheck // an empty or bad lifetime is the default
	retiredLifetime, _ := time.ParseDuration(cfg.Controller.PKI.RetiredKeyLifetime)
	rotation := keyrotation.New(keyrotation.Config{
		KV:                 conn.NATS,
		Bucket:             bus.StateKV(namespace, cfg.NATS.State).Bucket,
		Keys:               keys,
		Admitted:           watcher,
		Seen:               conn.Jobs,
		Grace:              grace,
		RetiredKeyLifetime: retiredLifetime,
		Audit:              auditLog,
		Logger:             log,
	})
	// The switch of a previous start keeps verifying the records that its
	// old key signed. The controller-key reconciler switches the key when a
	// rotation is ready.
	background(ctx, log, "load of the controller key record", rotation.Load)

	// The nats-cert reconciler steps the rotation of the NATS server's
	// certificate.
	certs := certrotation.New(certrotation.Config{
		KV:       conn.NATS,
		Bucket:   bus.StateKV(namespace, cfg.NATS.State).Bucket,
		Serials:  bus.ReconcileKV(namespace, cfg.NATS.Reconcile).Bucket,
		Keys:     keys,
		Source:   natsCertSource(cfg),
		Served:   servedNATSCert(cfg),
		Admitted: watcher,
		Seen:     conn.Jobs,
		Grace:    grace,
		// A controller that moved to another host signs no record of the
		// certificate: the controller there does.
		Moved:  rotation.Moved,
		Logger: log,
	})

	return enrollment{watcher: watcher, rotation: rotation, certs: certs, revoker: revoker}, nil
}

// joinAgentUser is the NATS user that a join gives an agent: in operator
// mode, a JWT for the agent's own user key, with the agent's permissions,
// signed with controller.join.signing_key_file; else the static agent user.
func joinAgentUser(
	cfg config.Config,
	namespace string,
) (admission.AgentUser, admission.Mint, error) {
	j := cfg.Controller.Join
	// With auth callout, the agent connects with its own user key, which
	// the callout admits as the machine: the join gives it no user.
	if j.Callout.IssuerKeyFile != "" {
		return func(pki.JoinRequest) (pki.JoinNATS, error) {
			return pki.JoinNATS{Callout: true}, nil
		}, nil, nil
	}
	if j.SigningKeyFile == "" {
		_, user := cfg.JoinUsers()

		return admission.StaticUser(
			pki.JoinNATS{Username: user.Username, Password: user.Password},
		), nil, nil
	}
	signer, err := natsjwt.Load(j.SigningKeyFile, j.Account)
	if err != nil {
		return nil, nil, err
	}
	// A scoped key's template sets the permissions, and a JWT that it signs
	// carries none.
	var perms bus.Permissions
	if !j.Scoped {
		//nolint:errcheck // the agent role is known
		perms, _ = bus.RolePermissions(bus.RoleAgent, namespace, cfg.NATS)
	}
	// The config's check refuses an agent_ttl that is not a duration; an
	// empty one is no expiry.
	//nolint:errcheck // the config check refuses a bad agent_ttl; empty is no expiry
	ttl, _ := time.ParseDuration(j.AgentTTL)
	mint := func(userKey string, machineID string) (string, error) {
		var expires time.Time
		if ttl > 0 {
			expires = time.Now().Add(ttl)
		}

		return signer.Mint(userKey, machineID, perms, expires)
	}

	return func(req pki.JoinRequest) (pki.JoinNATS, error) {
		token, err := mint(req.NATSUserKey, req.MachineID)
		if err != nil {
			return pki.JoinNATS{}, err
		}

		return pki.JoinNATS{JWT: token}, nil
	}, mint, nil
}

// calloutService is osapi's auth callout: the issuer key of
// controller.join.callout, and the decisions of the watcher, with the join
// and agent roles of the config.
func calloutService(
	cfg config.Config,
	namespace string,
	watcher *admission.Watcher,
	tokens admission.TokenChecker,
	log *slog.Logger,
) (natscallout.Service, error) {
	c := cfg.Controller.Join.Callout
	data, err := avfs.ReadFile(hostFS, c.IssuerKeyFile)
	if err != nil {
		return natscallout.Service{}, fmt.Errorf("read the issuer key: %w", err)
	}
	issuer, err := nkeys.FromSeed([]byte(strings.TrimSpace(string(data))))
	if err != nil {
		return natscallout.Service{}, fmt.Errorf("the issuer key: %w", err)
	}
	//nolint:errcheck // "" fails the check
	if pub, _ := issuer.PublicKey(); !nkeys.IsValidPublicAccountKey(pub) {
		return natscallout.Service{}, errors.New("the issuer key is not an account key (SA...)")
	}
	//nolint:errcheck // the join role is known
	join, _ := bus.RolePermissions(bus.RoleJoin, namespace, cfg.NATS)
	//nolint:errcheck // the agent role is known
	agent, _ := bus.RolePermissions(bus.RoleAgent, namespace, cfg.NATS)
	// The config's check refuses an agent_ttl that is not a duration.
	//nolint:errcheck // the config check refuses a bad agent_ttl
	ttl, _ := time.ParseDuration(cfg.Controller.Join.AgentTTL)

	return natscallout.Service{
		Issuer:  issuer,
		Account: c.Account,
		Logger:  log,
		Decide: watcher.Callout(admission.CalloutRoles{
			Join: join, Agent: agent, AgentTTL: ttl, Tokens: tokens,
		}),
	}, nil
}

// startRevocation gives watcher the revoker of controller.join.revocation,
// and returns it for the revocation reconciler, which sends the
// revocations to the NATS server each minute. Its connection to the system
// account closes when ctx is done.
func startRevocation(
	ctx context.Context,
	log *slog.Logger,
	cfg config.Config,
	conn *jobclient.Connection,
	bucket string,
	watcher *admission.Watcher,
	auditLog audit.Writer,
) (*natsrevoke.Revoker, error) {
	r := cfg.Controller.Join.Revocation
	data, err := avfs.ReadFile(hostFS, r.OperatorSigningKeyFile)
	if err != nil {
		return nil, fmt.Errorf("read the operator signing key: %w", err)
	}
	signer, err := nkeys.FromSeed([]byte(strings.TrimSpace(string(data))))
	if err != nil {
		return nil, fmt.Errorf("the operator signing key: %w", err)
	}
	//nolint:errcheck // "" fails the check
	if pub, _ := signer.PublicKey(); !nkeys.IsValidPublicOperatorKey(pub) {
		return nil, errors.New("the operator signing key is not an operator key (SO...)")
	}
	system, err := revocationConnect(ctx, log, cfg)
	if err != nil {
		return nil, err
	}
	// The config's check refuses an agent_ttl that is not a duration; an
	// empty one keeps each revocation.
	//nolint:errcheck // the config check refuses a bad agent_ttl; empty keeps each revocation
	ttl, _ := time.ParseDuration(cfg.Controller.Join.AgentTTL)
	revoker := natsrevoke.New(natsrevoke.Config{
		KV:             conn.NATS,
		Bucket:         bucket,
		Conn:           system,
		Signer:         signer,
		AccountJWTFile: r.AccountJWTFile,
		TTL:            ttl,
		Audit:          auditLog,
		Logger:         log,
	})
	watcher.SetRevoker(revoker)
	go func() {
		<-ctx.Done()
		bus.Close(system.NC)
	}()

	return revoker, nil
}

// revocationConnect connects to the controller's NATS as the system
// account's user of controller.join.revocation.
var revocationConnect = func(
	ctx context.Context,
	log *slog.Logger,
	cfg config.Config,
) (*natsclient.Client, error) {
	n := cfg.Controller.NATS
	n.Auth = config.NATSAuth{
		Type:      "creds",
		CredsFile: cfg.Controller.Join.Revocation.SystemCredsFile,
	}
	opts, err := bus.ConnectionOptions(n, "osapi-revocation")
	if err != nil {
		return nil, err
	}

	return bus.Dial(ctx, log, opts)
}

// calloutConnect connects to the controller's NATS as the callout user,
// one of the server's auth_users, which the callout does not decide.
var calloutConnect = func(
	ctx context.Context,
	log *slog.Logger,
	cfg config.Config,
) (*natsclient.Client, error) {
	n := cfg.Controller.NATS
	n.Auth = cfg.Controller.Join.Callout.Auth
	opts, err := bus.ConnectionOptions(n, "osapi-auth-callout")
	if err != nil {
		return nil, err
	}

	return bus.Dial(ctx, log, opts)
}

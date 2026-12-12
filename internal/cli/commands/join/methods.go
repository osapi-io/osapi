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

package join

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/controller/jointoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/natsjwt"
	"github.com/osapi-io/osapi/internal/tlspolicy"
)

// errNoTLS is the error of create on a controller that does not serve
// HTTPS: a join pins the controller's certificate.
var errNoTLS = errors.New(
	"a join needs controller.api.tls.enabled: the join token pins the controller's certificate",
)

// errNoURL is the error of create with no controller.api.url, which the
// join string carries.
var errNoURL = errors.New("a join needs controller.api.url: the address that an agent joins at")

// store is the join token store in the enrollment bucket, and the function
// that closes its connection.
func store(
	ctx context.Context,
	d Deps,
) (jointoken.Store, func(), error) {
	kv, closeKV, err := d.Dial(ctx)
	if err != nil {
		return jointoken.Store{}, nil, err
	}
	bucket := job.ApplyNamespaceToInfraName(
		d.Config.Controller.NATS.Namespace, d.Config.NATS.Enrollment.Bucket,
	)

	return jointoken.Store{KV: kv, Bucket: bucket, Now: d.Now}, closeKV, nil
}

// errNoNATSURL is the error of a NATS join with no address of NATS.
var errNoNATSURL = errors.New(
	"a join over NATS needs controller.join.urls or nats.server.url: the addresses that an agent joins at",
)

// errNATSFingerprint is a tls:// server whose certificate create could not read.
var errNATSFingerprint = errors.New("read the certificate of the NATS server")

// natsFingerprintTimeout is the longest that natsFingerprint waits for the
// connection.
const natsFingerprintTimeout = 10 * time.Second

// natsFingerprint is the SHA-256 fingerprint of the certificate of the NATS
// server of opts, which it connects to as the user of opts, the bootstrap
// user, to read it. Tests swap it.
var natsFingerprint = func(
	ctx context.Context,
	opts *natsclient.Options,
) (string, error) {
	var fp string
	opts.TLS = fingerprintTLS(&fp)
	ctx, cancel := context.WithTimeout(ctx, natsFingerprintTimeout)
	defer cancel()
	// The probe only reads the certificate, and returns the error of its
	// connection: the logs of the connection would only add to the output
	// of the command.
	nc, err := bus.Dial(ctx, slog.New(slog.DiscardHandler), opts)
	if err != nil {
		return "", fmt.Errorf("%w at %s: %w", errNATSFingerprint, strings.Join(opts.URLs, ","), err)
	}
	bus.Close(nc)

	return fp, nil
}

// natsJoin is what makes the join string of a token for a join over NATS:
// nats|tls://host:port,host:port?token=&user=&pass=&fp=&ns=, with each server
// of controller.join.urls in the authority. It checks the settings, and
// reads the server's certificate, before a token is made.
func natsJoin(
	ctx context.Context,
	d Deps,
	expires time.Time,
) (func(token string) string, error) {
	raws := d.Config.JoinURLs()
	if len(raws) == 0 {
		return nil, errNoNATSURL
	}
	// The probe of the certificate and the agent dial the port of each URL,
	// or the port of NATS when the URL has none, as nats.go does. The join
	// string names it: the agent refuses a string with no port. The
	// validation of the config gives the URLs one scheme.
	var scheme string
	hostPorts := make([]string, 0, len(raws))
	urls := make([]string, 0, len(raws))
	for _, raw := range raws {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return nil, errNoNATSURL
		}
		port := u.Port()
		if port == "" {
			port = strconv.Itoa(nats.DefaultPort)
		}
		scheme = u.Scheme
		hostPorts = append(hostPorts, net.JoinHostPort(u.Hostname(), port))
		urls = append(urls, scheme+"://"+hostPorts[len(hostPorts)-1])
	}
	q := url.Values{}
	opts := &natsclient.Options{URLs: urls, Name: "osapi-join-token"}
	if d.Config.Controller.Join.SigningKeyFile != "" {
		creds, err := bootstrapCreds(d, expires)
		if err != nil {
			return nil, err
		}
		q.Set("creds", base64.RawURLEncoding.EncodeToString(creds))
		opts.Auth = natsclient.AuthOptions{AuthType: natsclient.CredsAuth, Creds: creds}
	} else if user, _ := d.Config.JoinUsers(); user.Username != "" {
		q.Set("user", user.Username)
		q.Set("pass", user.Password)
		opts.Auth = natsclient.AuthOptions{
			AuthType: natsclient.UserPassAuth,
			Username: user.Username,
			Password: user.Password,
		}
	} else if c := d.Config.Controller.Join.Callout; c.IssuerKeyFile != "" {
		// With auth callout the string carries no user: the agent connects
		// with its token. This command reads the server's certificate as
		// the callout user, which the callout does not decide, as the
		// controller connects as it.
		opts.Auth = bus.AuthOptions(c.Auth)
	}
	// The string carries the namespace also when it is empty: an agent
	// takes its own config's only when the string has none (#1563).
	q.Set("ns", d.Config.Controller.NATS.Namespace)
	if scheme == "tls" {
		fp, err := natsFingerprint(ctx, opts)
		if err != nil {
			return nil, err
		}
		q.Set("fp", fp)
	}

	return func(token string) string {
		q.Set("token", token)

		return fmt.Sprintf("%s://%s?%s", scheme, strings.Join(hostPorts, ","), q.Encode())
	}, nil
}

// Create makes a token and prints it one time, with its join string.
func Create(
	ctx context.Context,
	d Deps,
	in CreateInput,
) (CreateOutput, error) {
	if in.Transport == "nats" {
		expires, _ := time.ParseDuration(in.Expires)
		join, err := natsJoin(ctx, d, d.Now().Add(expires))
		if err != nil {
			return CreateOutput{}, err
		}

		return create(ctx, d, in, join)
	}
	a := d.Config.Controller.API
	if !a.TLS.Enabled {
		return CreateOutput{}, errNoTLS
	}
	u, err := url.Parse(a.URL)
	if a.URL == "" || err != nil || u.Host == "" {
		return CreateOutput{}, errNoURL
	}
	fp, err := api.CertFingerprint(a.TLS, d.Config.Controller.PKI.KeyDir)
	if err != nil {
		return CreateOutput{}, err
	}

	return create(ctx, d, in, func(token string) string {
		q := url.Values{"token": {token}, "fp": {fp}}

		return fmt.Sprintf("osapi://%s?%s", u.Host, q.Encode())
	})
}

// create makes the token, and its join string with join.
func create(
	ctx context.Context,
	d Deps,
	in CreateInput,
	join func(token string) string,
) (CreateOutput, error) {
	expires, _ := time.ParseDuration(in.Expires)
	s, closeKV, err := store(ctx, d)
	if err != nil {
		return CreateOutput{}, err
	}
	defer closeKV()
	token, t, err := s.Create(ctx, expires, in.Uses, in.Labels)
	if err != nil {
		return CreateOutput{}, err
	}
	audit.RecordLocal(
		ctx,
		d.Audit,
		"jointoken.create",
		t.ID,
		fmt.Sprintf("uses=%d expires=%s transport=%s labels=%v",
			in.Uses, t.ExpiresAt.UTC().Format(time.RFC3339), in.Transport, in.Labels),
	)
	return CreateOutput{
		ID:        t.ID,
		Token:     token,
		Join:      join(token),
		ExpiresAt: t.ExpiresAt,
		Uses:      t.UsesLeft,
		Labels:    t.Labels,
	}, nil
}

// List is each join token, with no secret.
func List(
	ctx context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	s, closeKV, err := store(ctx, d)
	if err != nil {
		return ListOutput{}, err
	}
	defer closeKV()
	tokens, err := s.List(ctx)
	if err != nil {
		return ListOutput{}, err
	}
	out := ListOutput{Items: []Row{}}
	for _, t := range tokens {
		out.Items = append(out.Items, Row{
			ID: t.ID, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt,
			UsesLeft: t.UsesLeft, Labels: t.Labels,
		})
	}

	return out, nil
}

// Revoke removes the token, so it admits no agent.
func Revoke(
	ctx context.Context,
	d Deps,
	in RevokeInput,
) (RevokeOutput, error) {
	s, closeKV, err := store(ctx, d)
	if err != nil {
		return RevokeOutput{}, err
	}
	defer closeKV()
	if err := s.Revoke(ctx, in.ID); err != nil {
		return RevokeOutput{}, err
	}
	audit.RecordLocal(ctx, d.Audit, "jointoken.revoke", in.ID, "")

	return RevokeOutput{ID: in.ID}, nil
}

// bootstrapCreds are, in operator mode, the credentials of a new bootstrap
// user: a user JWT with the join role's permissions, which expires with the
// token, signed with controller.join.signing_key_file.
func bootstrapCreds(
	d Deps,
	expires time.Time,
) ([]byte, error) {
	j := d.Config.Controller.Join
	file := j.SigningKeyFile
	if j.JoinSigningKeyFile != "" {
		file = j.JoinSigningKeyFile
	}
	signer, err := natsjwt.Load(file, j.Account)
	if err != nil {
		return nil, err
	}
	// A scoped key's template sets the permissions of the join role.
	var perms bus.Permissions
	if !j.Scoped {
		perms, _ = bus.RolePermissions(
			bus.RoleJoin,
			d.Config.Controller.NATS.Namespace,
			d.Config.NATS,
		)
	}

	return signer.NewCreds("osapi-join", perms, expires)
}

// fingerprintTLS is the TLS config of the connection that reads the NATS
// server's certificate, with tlspolicy's suites and groups: it puts the
// fingerprint of the certificate in fp, to put it in the join string, and it
// sends nothing.
func fingerprintTLS(
	fp *string,
) *tls.Config {
	c := tlspolicy.Client()
	c.InsecureSkipVerify = true //nolint:gosec // reads the certificate only
	c.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) > 0 {
			sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
			*fp = "SHA256:" + hex.EncodeToString(sum[:])
		}

		return nil
	}

	return c
}

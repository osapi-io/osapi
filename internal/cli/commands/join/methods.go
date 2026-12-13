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
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/api"
	"github.com/osapi-io/osapi/internal/controller/jointoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/natsjwt"
	"github.com/osapi-io/osapi/internal/tlspolicy"
)

// transportNATS is the transport of a join over NATS.
const transportNATS = "nats"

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

// errNoCA is a list of servers whose certificate no CA of the controller
// issued: the agent cannot pin a leaf for each server.
var errNoCA = errors.New(
	"the certificate of the NATS server does not verify against the system's roots or " +
		"controller.nats.tls.ca_file, and a list of servers needs the certificates of one CA: " +
		"set controller.nats.tls.ca_file to their CA",
)

// natsRoots are the roots that joinTrust checks a chain against when the
// controller has no ca_file: nil is the system's. Tests swap it.
var natsRoots *x509.CertPool

// natsChainTimeout is the longest that natsChain waits for the connection.
const natsChainTimeout = 10 * time.Second

// errChainRead stops the TLS handshake of the probe when it has the chain
// of the server.
var errChainRead = errors.New("the chain of the certificate is read")

// natsChain is the chain of the certificate of a NATS server of opts. The
// probe stops in the TLS handshake, before CONNECT, so it sends nothing,
// and no credentials, to a server that it did not check. Tests swap it.
var natsChain = func(
	ctx context.Context,
	opts *natsclient.Options,
) ([]*x509.Certificate, error) {
	var chain []*x509.Certificate
	opts.TLS = chainTLS(&chain)
	ctx, cancel := context.WithTimeout(ctx, natsChainTimeout)
	defer cancel()
	// The probe only reads the certificate, and returns the error of its
	// connection: the logs of the connection would only add to the output
	// of the command.
	// chainTLS stops each handshake, so Dial never gives a connection.
	_, err := bus.Dial(ctx, slog.New(slog.DiscardHandler), opts)
	// nats.go tries each server, and returns the error of the last one:
	// errChainRead, or no servers when the last one is down. The chain of
	// any server that answered is the answer.
	if len(chain) > 0 {
		return chain, nil
	}

	return nil, fmt.Errorf(
		"%w at %s: %w",
		errNATSFingerprint,
		strings.Join(opts.URLs, ","),
		err,
	)
}

// joinTrust sets in q how the agent trusts the NATS server of chain, as
// the controller trusts it. When a CA of the controller's roots issued the
// chain for the name of the server, the string carries that trust: ca, the
// certificates of controller.nats.tls.ca_file, and sn, its server_name.
// Else, as for the self-signed certificate of the embedded server, it pins
// the leaf in fp, which only one server can serve.
func joinTrust(
	q url.Values,
	t config.ClientTLS,
	chain []*x509.Certificate,
	hosts []string,
) error {
	if len(chain) == 0 {
		return errNATSFingerprint
	}
	// The roots are ca_file's, or else the system's. The string carries
	// the roots of ca_file only: never an intermediate of the chain, so a
	// leaf that a different intermediate of the root renews still verifies.
	roots := natsRoots
	var der []byte
	if t.CAFile != "" {
		cas, err := t.CACerts()
		if err != nil {
			return fmt.Errorf("controller.nats.tls: %w", err)
		}
		roots = x509.NewCertPool()
		for _, ca := range cas {
			roots.AddCert(ca)
			der = append(der, ca.Raw...)
		}
	}
	names := hosts
	if t.ServerName != "" {
		names = []string{t.ServerName}
	}
	if !issuedByCA(roots, chain, names) {
		if len(hosts) > 1 {
			return errNoCA
		}
		sum := sha256.Sum256(chain[0].Raw)
		q.Set("fp", "SHA256:"+hex.EncodeToString(sum[:]))

		return nil
	}
	if der != nil {
		q.Set("ca", base64.RawURLEncoding.EncodeToString(der))
	}
	if t.ServerName != "" {
		q.Set("sn", t.ServerName)
	}

	return nil
}

// issuedByCA reports whether a CA of roots, nil for the system's, issued
// chain for one of names. A self-signed leaf that roots holds, as the
// embedded server's, verifies as its own chain of one, so it is no CA.
func issuedByCA(
	roots *x509.CertPool,
	chain []*x509.Certificate,
	names []string,
) bool {
	intermediates := x509.NewCertPool()
	for _, c := range chain[1:] {
		intermediates.AddCert(c)
	}
	for _, name := range names {
		chains, err := chain[0].Verify(x509.VerifyOptions{
			DNSName: name, Roots: roots, Intermediates: intermediates,
		})
		if err == nil &&
			slices.ContainsFunc(chains, func(c []*x509.Certificate) bool { return len(c) > 1 }) {
			return true
		}
	}

	return false
}

// natsJoin is what makes the join string of a token for a join over NATS:
// nats|tls://host:port,host:port?token=&user=&pass=&fp=|ca=&sn=&ns=, with each server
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
	hosts := make([]string, 0, len(raws))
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
		hosts = append(hosts, u.Hostname())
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
	} else if user, _ := d.Config.JoinUsers(); user.Username != "" {
		// With auth callout there is no join user, and the string carries
		// no user: the agent connects with its token.
		q.Set("user", user.Username)
		q.Set("pass", user.Password)
	}
	// The string carries the namespace also when it is empty: an agent
	// takes its own config's only when the string has none (#1563).
	q.Set("ns", d.Config.Controller.NATS.Namespace)
	if scheme == "tls" {
		chain, err := natsChain(ctx, opts)
		if err != nil {
			return nil, err
		}
		if err := joinTrust(q, d.Config.Controller.NATS.TLS, chain, hosts); err != nil {
			return nil, err
		}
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
	if in.Transport == transportNATS {
		//nolint:errcheck // the input rule refuses a bad duration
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
	//nolint:errcheck // the input rule refuses a bad duration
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
		//nolint:errcheck // the join role is known
		perms, _ = bus.RolePermissions(
			bus.RoleJoin,
			d.Config.Controller.NATS.Namespace,
			d.Config.NATS,
		)
	}

	return signer.NewCreds("osapi-join", perms, expires)
}

// chainTLS is the TLS config of the connection that reads the NATS
// server's certificate, with tlspolicy's suites and groups: it puts the
// chain of the certificate in chain, which joinTrust checks, and stops the
// handshake with errChainRead.
func chainTLS(
	chain *[]*x509.Certificate,
) *tls.Config {
	c := tlspolicy.Client()
	// VerifyConnection checks nothing and stops each handshake, so no
	// connection is made with a certificate that nothing checked.
	c.InsecureSkipVerify = true //nolint:gosec // the handshake always stops
	c.VerifyConnection = func(cs tls.ConnectionState) error {
		*chain = cs.PeerCertificates

		return errChainRead
	}

	return c
}

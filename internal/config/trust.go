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

package config

import (
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
)

// TrustLocal is c where each client that connects to a server of osapi on
// this host, with TLS, no ca_file and no fingerprint, trusts that server's self-signed
// certificate in its key directory: the CLI the API's api.crt, and the
// controller and the agent the NATS server's nats.crt. A server with its own
// cert_file, or one on another host, needs ca_file, or the pin of a join
// string. An agent with a join over NATS, nats:// or tls://, is left as it
// is: its join gives it its NATS server, its user and what it trusts
// (osapi#1491). An osapi:// join only admits the agent and gives it no NATS
// settings, so that agent trusts this host as an agent with no join does.
func TrustLocal(
	c Config,
) Config {
	agentLocal := !IsNATSJoin(c.Agent.Join)
	if u, err := url.Parse(c.Controller.Client.URL); err == nil &&
		u.Scheme == schemeHTTPS && isLocal(u.Hostname()) &&
		c.Controller.Client.TLS.CAFile == "" && c.Controller.Client.TLS.Fingerprint == "" &&
		c.Controller.API.TLS.CertFile == "" {
		c.Controller.Client.TLS.CAFile, _ = SelfSignedFiles(c.Controller.PKI.KeyDir, "api")
	}
	// osapi's NATS server in operator mode with no resolver_file makes its
	// credentials at its first start in NATSAuthDir: a client on this host
	// with no auth of its own connects with its role's.
	auth := c.NATS.Server.Auth
	if auth.Type == "operator" && auth.ResolverFile == "" {
		dir := NATSAuthDir(c.NATS.Server.KeyDir)
		creds := map[*NATSConnection]string{&c.Controller.NATS: "controller.creds"}
		if agentLocal {
			creds[&c.Agent.NATS] = "agent.creds"
		}
		for n, file := range creds {
			if allLocal(n.Hosts()) && (n.Auth.Type == "" || n.Auth.Type == "none") {
				n.Auth = NATSAuth{Type: "creds", CredsFile: filepath.Join(dir, file)}
			}
		}
		if j := &c.Controller.Join; j.SigningKeyFile == "" && j.Callout.IssuerKeyFile == "" {
			j.Scoped = true
			j.SigningKeyFile = filepath.Join(dir, "agent-signing.nk")
			j.JoinSigningKeyFile = filepath.Join(dir, "join-signing.nk")
			j.ControllerKeySigningKeyFile = filepath.Join(dir, "controller-key-signing.nk")
		}
		if r := &c.Controller.Join.Revocation; r.AccountJWTFile == "" &&
			c.Controller.Join.Callout.IssuerKeyFile == "" {
			r.AccountJWTFile = filepath.Join(dir, "account.jwt")
			r.OperatorSigningKeyFile = filepath.Join(dir, "operator-signing.nk")
			r.SystemCredsFile = filepath.Join(dir, "system.creds")
		}
	}
	natsCA, _ := SelfSignedFiles(NATSTLSDir(c.NATS.Server.KeyDir), "nats")
	clients := []*NATSConnection{&c.Controller.NATS}
	if agentLocal {
		clients = append(clients, &c.Agent.NATS)
	}
	for _, n := range clients {
		if n.TLS.Enabled && n.TLS.CAFile == "" && n.TLS.Fingerprint == "" && allLocal(n.Hosts()) &&
			c.NATS.Server.TLS.CertFile == "" {
			n.TLS.CAFile = natsCA
		}
	}

	return c
}

// NATSAuthDir is where osapi's NATS server keeps the credentials that it
// makes in operator mode with no resolver_file: nats-auth in its key
// directory.
func NATSAuthDir(
	keyDir string,
) string {
	return filepath.Join(keyDir, "nats-auth")
}

// NATSTLSDir is the directory of the NATS server's self-signed certificate,
// nats.crt and nats.key: tls in its key directory. It is apart from
// NATSAuthDir, because NATS writes it when it rotates its certificate,
// and must not rename the credentials.
func NATSTLSDir(
	keyDir string,
) string {
	return filepath.Join(keyDir, "tls")
}

// NATSControllerKey is the public key of the controller that osapi's NATS
// server trusts: controller.pub in its key directory. The install copies it
// from the controller.
func NATSControllerKey(
	keyDir string,
) string {
	return filepath.Join(keyDir, "controller.pub")
}

// NATSControllerNextKey is the key that the controller switches to during a
// rotation of its key, which osapi's NATS server keeps beside
// NATSControllerKey.
func NATSControllerNextKey(
	keyDir string,
) string {
	return filepath.Join(keyDir, "controller.next.pub")
}

// IsNATSJoin is whether s is a join string over NATS, nats:// or tls://.
// The agent joins over NATS only with such a string. An osapi:// join goes
// through the API of the controller, and gives the agent no NATS settings.
func IsNATSJoin(
	s string,
) bool {
	_, _, _, ok := SplitNATSJoin(s)

	return ok
}

// SplitNATSJoin splits s, a join string for NATS, into its scheme, its
// servers, each host:port, and its query, such as
// tls://nats-1.example.com:4222,[2001:db8::2]:4222?token=t. The servers are in
// the authority, with a comma between them. url.Parse refuses an IPv6 address
// after the first server, so the authority is split before it is read. ok is
// false for a string that is not nats:// or tls://.
func SplitNATSJoin(
	s string,
) (string, []string, url.Values, bool) {
	scheme, rest, found := strings.Cut(s, "://")
	if !found || (scheme != "nats" && scheme != "tls") {
		return "", nil, nil, false
	}
	authority, query, _ := strings.Cut(rest, "?")
	q, err := url.ParseQuery(query)
	if err != nil || authority == "" {
		return "", nil, nil, false
	}

	return scheme, strings.Split(authority, ","), q, true
}

// isLocal is whether host is this host by its loopback name or address.
func isLocal(
	host string,
) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}

// allLocal reports whether hosts has a host and each is this host's.
func allLocal(
	hosts []string,
) bool {
	return len(hosts) > 0 && !slices.ContainsFunc(hosts, func(h string) bool { return !isLocal(h) })
}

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

package config_test

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
)

type TrustPublicTestSuite struct {
	suite.Suite
}

func TestTrustPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TrustPublicTestSuite))
}

func (s *TrustPublicTestSuite) TestTrustLocal() {
	// local is a config whose clients connect with TLS to the servers of
	// this host.
	local := func() config.Config {
		var c config.Config
		c.Controller.PKI.KeyDir = "/etc/osapi/pki"
		c.NATS.Server.KeyDir = "/var/osapi/pki"
		c.Controller.Client.URL = "https://localhost:8080"
		c.Controller.NATS = config.NATSConnection{
			URLs: []string{"tls://localhost:4222"},
			TLS:  config.ClientTLS{Enabled: true},
		}
		c.Agent.NATS = config.NATSConnection{
			URLs: []string{"tls://127.0.0.1:4222"},
			TLS:  config.ClientTLS{Enabled: true},
		}

		return c
	}
	// operator is a config of osapi's NATS server in operator mode with no
	// resolver_file: a client on this host with no auth of its own takes its
	// role's credentials, and the controller the join's signing keys.
	operator := func() config.Config {
		var c config.Config
		c.NATS.Server.KeyDir = "/etc/osapi/pki"
		c.NATS.Server.Auth = config.NATSServerAuth{Type: "operator"}
		c.Controller.NATS = config.NATSConnection{
			URLs: []string{"tls://localhost:4222"},
			Auth: config.NATSAuth{Type: "none"},
		}
		c.Agent.NATS = config.NATSConnection{URLs: []string{"tls://127.0.0.1:4222"}}

		return c
	}
	// cas checks the ca_file of the CLI, the controller's NATS and the
	// agent's NATS.
	cas := func(client, nats, agent string) func(config.Config) {
		return func(got config.Config) {
			s.Equal(client, got.Controller.Client.TLS.CAFile)
			s.Equal(nats, got.Controller.NATS.TLS.CAFile)
			s.Equal(agent, got.Agent.NATS.TLS.CAFile)
		}
	}
	tests := []struct {
		name         string
		config       func() config.Config
		change       func(*config.Config)
		validateFunc func(got config.Config)
	}{
		{
			name:   "each client on this host trusts the self-signed certificate",
			config: local,
			validateFunc: cas(
				"/etc/osapi/pki/api.crt",
				"/var/osapi/pki/tls/nats.crt",
				"/var/osapi/pki/tls/nats.crt",
			),
		},
		{
			name:   "a server on another host needs ca_file",
			config: local,
			change: func(c *config.Config) {
				c.Controller.Client.URL = "https://controller.example.com:8080"
				c.Controller.NATS.URLs = []string{"tls://nats.example.com:4222"}
				c.Agent.NATS.URLs = []string{"tls://[::1]:4222"}
			},
			validateFunc: cas("", "", "/var/osapi/pki/tls/nats.crt"),
		},
		{
			name:   "plain HTTP and NATS without TLS trust nothing",
			config: local,
			change: func(c *config.Config) {
				c.Controller.Client.URL = "http://localhost:8080"
				c.Controller.NATS.TLS.Enabled = false
				c.Agent.NATS.TLS.Enabled = false
			},
			validateFunc: cas("", "", ""),
		},
		{
			name:   "a ca_file that is set is kept",
			config: local,
			change: func(c *config.Config) {
				c.Controller.Client.TLS.CAFile = "/mine/ca.pem"
				c.Agent.NATS.TLS.CAFile = "/mine/ca.pem"
			},
			validateFunc: cas("/mine/ca.pem", "/var/osapi/pki/tls/nats.crt", "/mine/ca.pem"),
		},
		{
			name:   "a client with a fingerprint is left as it is",
			config: local,
			change: func(c *config.Config) {
				c.Controller.Client.TLS.Fingerprint = "SHA256:00"
				c.Controller.NATS.TLS.Fingerprint = "SHA256:00"
				c.Agent.NATS.TLS.Fingerprint = "SHA256:00"
			},
			validateFunc: cas("", "", ""),
		},
		{
			name:   "a server with its own certificate is not self-signed",
			config: local,
			change: func(c *config.Config) {
				c.Controller.API.TLS.CertFile = "/etc/tls/api.crt"
				c.NATS.Server.TLS.CertFile = "/etc/tls/nats.crt"
			},
			validateFunc: cas("", "", ""),
		},
		{
			name:   "a URL that does not parse trusts nothing",
			config: local,
			change: func(c *config.Config) {
				c.Controller.Client.URL = "://"
			},
			validateFunc: cas("", "/var/osapi/pki/tls/nats.crt", "/var/osapi/pki/tls/nats.crt"),
		},
		{
			name:   "each local client takes its role's credentials",
			config: operator,
			validateFunc: func(got config.Config) {
				s.Equal(
					config.NATSAuth{
						Type:      "creds",
						CredsFile: "/etc/osapi/pki/nats-auth/controller.creds",
					},
					got.Controller.NATS.Auth,
				)
				s.Equal(
					config.NATSAuth{
						Type:      "creds",
						CredsFile: "/etc/osapi/pki/nats-auth/agent.creds",
					},
					got.Agent.NATS.Auth,
				)
				s.True(got.Controller.Join.Scoped)
				s.Equal(
					"/etc/osapi/pki/nats-auth/agent-signing.nk",
					got.Controller.Join.SigningKeyFile,
				)
				s.Equal(
					"/etc/osapi/pki/nats-auth/join-signing.nk",
					got.Controller.Join.JoinSigningKeyFile,
				)
			},
		},
		{
			name:   "an auth, a host elsewhere, signing keys or a callout of the config are kept",
			config: operator,
			change: func(c *config.Config) {
				c.Controller.NATS.Auth = config.NATSAuth{Type: "user_pass", Username: "ctl"}
				c.Agent.NATS.URLs = []string{"tls://nats.example.com:4222"}
				c.Controller.Join.Callout.IssuerKeyFile = "/etc/osapi/issuer.nk"
			},
			validateFunc: func(got config.Config) {
				s.Equal("user_pass", got.Controller.NATS.Auth.Type)
				s.Empty(got.Agent.NATS.Auth.Type)
				s.Empty(got.Controller.Join.SigningKeyFile)
			},
		},
		{
			name:   "an agent with a NATS join string is left to its join",
			config: operator,
			change: func(c *config.Config) {
				c.Agent.Join = "tls://nats.example.com:4222?token=t&fp=SHA256:aa"
				c.Agent.NATS.TLS.Enabled = true
			},
			validateFunc: func(got config.Config) {
				s.Empty(got.Agent.NATS.Auth.Type)
				s.Empty(got.Agent.NATS.TLS.CAFile)
				s.Equal(
					"/etc/osapi/pki/nats-auth/controller.creds",
					got.Controller.NATS.Auth.CredsFile,
				)
			},
		},
		{
			name:   "an agent with an osapi:// join takes the trust of this host",
			config: operator,
			change: func(c *config.Config) {
				c.Agent.Join = "osapi://controller.example.com:8080?token=t&fp=SHA256:00"
				c.Agent.NATS.TLS.Enabled = true
			},
			validateFunc: func(got config.Config) {
				s.Equal(
					config.NATSAuth{
						Type:      "creds",
						CredsFile: "/etc/osapi/pki/nats-auth/agent.creds",
					},
					got.Agent.NATS.Auth,
				)
				s.Equal("/etc/osapi/pki/tls/nats.crt", got.Agent.NATS.TLS.CAFile)
			},
		},
		{
			name:   "a server with its own resolver_file is not self-made",
			config: operator,
			change: func(c *config.Config) {
				c.NATS.Server.Auth.ResolverFile = "/etc/nsc/resolver.conf"
			},
			validateFunc: func(got config.Config) {
				s.Equal("none", got.Controller.NATS.Auth.Type)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := tt.config()
			if tt.change != nil {
				tt.change(&c)
			}

			tt.validateFunc(config.TrustLocal(c))
		})
	}
}

func (s *TrustPublicTestSuite) TestNATSControllerKey() {
	tests := []struct {
		name   string
		keyDir string
		want   string
	}{
		{
			name:   "when the key directory is set, the key is controller.pub in it",
			keyDir: "/var/lib/osapi/nats/pki",
			want:   "/var/lib/osapi/nats/pki/controller.pub",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, config.NATSControllerKey(tc.keyDir))
		})
	}
}

func (s *TrustPublicTestSuite) TestNATSControllerNextKey() {
	tests := []struct {
		name   string
		keyDir string
		want   string
	}{
		{
			name:   "when the key directory is set, the next key is controller.next.pub in it",
			keyDir: "/var/lib/osapi/nats/pki",
			want:   "/var/lib/osapi/nats/pki/controller.next.pub",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, config.NATSControllerNextKey(tc.keyDir))
		})
	}
}

func (s *TrustPublicTestSuite) TestSplitNATSJoin() {
	tests := []struct {
		name         string
		join         string
		validateFunc func(scheme string, servers []string, q url.Values, ok bool)
	}{
		{
			name: "when the string names servers, with an IPv6 address after the first, it has each",
			join: "tls://nats-1.example.com:4222,[2001:db8::2]:4222?token=t&ns=osapi",
			validateFunc: func(scheme string, servers []string, q url.Values, ok bool) {
				s.Require().True(ok)
				s.Equal("tls", scheme)
				s.Equal([]string{"nats-1.example.com:4222", "[2001:db8::2]:4222"}, servers)
				s.Equal("t", q.Get("token"))
				s.True(
					config.IsNATSJoin("tls://nats-1.example.com:4222,[2001:db8::2]:4222?token=t"),
				)
			},
		},
		{
			name: "when the scheme is not nats or tls, it is not a join for NATS",
			join: "https://osapi.example.com:8080?token=t",
			validateFunc: func(_ string, _ []string, _ url.Values, ok bool) {
				s.False(ok)
			},
		},
		{
			name: "when the string has no server, it is not a join for NATS",
			join: "nats://?token=t",
			validateFunc: func(_ string, _ []string, _ url.Values, ok bool) {
				s.False(ok)
			},
		},
		{
			name: "when the query does not parse, it is not a join for NATS",
			join: "nats://hub:4222?token=%zz",
			validateFunc: func(_ string, _ []string, _ url.Values, ok bool) {
				s.False(ok)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(config.SplitNATSJoin(tc.join))
		})
	}
}

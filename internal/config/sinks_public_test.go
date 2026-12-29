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
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/secret/vault"
)

type SinksPublicTestSuite struct {
	suite.Suite
}

func TestSinksPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SinksPublicTestSuite))
}

// sinkProblems are the problems of the sinks, and of the keys under
// controller.audit, in a config with sinks, stream as its audit stream and
// the vault default. audit, when it is set, changes controller.audit.
func (s *SinksPublicTestSuite) sinkProblems(
	sinks []config.AuditSink,
	stream string,
	audit func(a *config.ControllerAudit),
) []config.Problem {
	var c config.Config
	c.NATS.Audit.Stream = stream
	c.Controller.Secrets.Vaults = []vault.Spec{
		{Name: "default", Type: "nats", KeyFile: "/etc/osapi/secrets.key"},
	}
	c.Controller.Audit = testAudit
	c.Controller.Audit.Sinks = sinks
	if audit != nil {
		audit(&c.Controller.Audit)
	}

	var out []config.Problem
	for _, p := range config.Problems(context.Background(), &c) {
		if p.Rule == config.RuleSink || strings.HasPrefix(p.Key, "controller.audit") {
			p.Fix = ""
			out = append(out, p)
		}
	}

	return out
}

func (s *SinksPublicTestSuite) TestSinkProblems() {
	webhook := config.AuditSink{
		Name: "siem", Type: config.AuditSinkWebhook,
		URL: "https://siem.example.com/osapi", Secret: "secret://default/audit-hook",
	}
	syslog := config.AuditSink{
		Name: "logs", Type: config.AuditSinkSyslog, Address: "syslog.example.com:6514",
	}
	key := func(suffix string) string { return "controller.audit.sinks[0]" + suffix }
	tests := []struct {
		name   string
		sinks  []config.AuditSink
		stream string
		// audit changes controller.audit.
		audit func(a *config.ControllerAudit)
		want  []config.Problem
	}{
		{
			name:   "when each sink is valid there is no problem",
			sinks:  []config.AuditSink{webhook, syslog},
			stream: "AUDIT",
		},
		{
			name: "when two sinks have one name the second names the first",
			sinks: []config.AuditSink{
				webhook,
				func() config.AuditSink { x := syslog; x.Name = "siem"; return x }(),
			},
			stream: "AUDIT",
			want: []config.Problem{{
				Rule: config.RuleSink, Key: "controller.audit.sinks[1].name",
				Message: `is "siem", as sink 0 is: each sink needs its own name`,
			}},
		},
		{
			name:  "when the config has no audit stream a sink has nothing to push",
			sinks: []config.AuditSink{syslog},
			want: []config.Problem{{
				Rule: config.RuleSink, Key: key(""),
				Message: "has no audit log to push: nats.audit.stream is empty",
			}},
		},
		{
			name: "when a webhook has no URL and its secret is a value it says so",
			sinks: []config.AuditSink{
				{Name: "siem", Type: config.AuditSinkWebhook, Secret: "hunter2"},
			},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule: config.RuleSink, Key: key(".url"),
					Message: "is empty: a webhook needs the HTTPS URL that it posts to",
				},
				{
					Rule: config.RuleSink,
					Key:  key(".secret"),
					Message: "is not a reference: give secret://<vault>/<key>, so that the key of " +
						"the signature is in a vault and not in the config file",
				},
			},
		},
		{
			name: "when a webhook posts over plain HTTP it is refused",
			sinks: []config.AuditSink{func() config.AuditSink {
				x := webhook
				x.URL = "http://siem.example.com/osapi"
				return x
			}()},
			stream: "AUDIT",
			want: []config.Problem{{
				Rule: config.RuleSink, Key: key(".url"),
				Message: "is not an https:// URL: a webhook sends the log only over TLS",
			}},
		},
		{
			name: "when a webhook URL has a user and the webhook has an address both are refused",
			sinks: []config.AuditSink{func() config.AuditSink {
				x := webhook
				x.URL = "https://ops:pw@siem.example.com/osapi"
				x.Address = "siem.example.com:443"
				return x
			}()},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule:    config.RuleSink,
					Key:     key(".url"),
					Message: "has a user: a webhook signs each batch with its secret, and a URL keeps no secret",
				},
				{
					Rule: config.RuleSink, Key: key(".address"),
					Message: "is set: a webhook takes a URL, not an address",
				},
			},
		},
		{
			name: "when a syslog sink has no address, a URL and a secret each is refused",
			sinks: []config.AuditSink{{
				Name: "logs", Type: config.AuditSinkSyslog,
				URL: "https://syslog.example.com", Secret: "secret://default/x",
			}},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule: config.RuleSink, Key: key(".address"),
					Message: "is empty: a syslog sink needs the host and the port of its server",
				},
				{
					Rule: config.RuleSink, Key: key(".url"),
					Message: "is set: a syslog sink takes an address, not a URL",
				},
				{
					Rule: config.RuleSink, Key: key(".secret"),
					Message: "is set: only a webhook signs what it sends",
				},
			},
		},
		{
			name:   "when a wait, the timeout and retry_min are 0 each is refused",
			sinks:  []config.AuditSink{syslog},
			stream: "AUDIT",
			audit: func(a *config.ControllerAudit) {
				a.Wait, a.Timeout, a.RetryMin = "0s", "0", "0ms"
			},
			want: []config.Problem{
				{
					Rule: config.RuleSink, Key: "controller.audit.wait",
					Message: "is 0: a pull of the audit stream needs time to wait for an entry",
				},
				{
					Rule: config.RuleSink, Key: "controller.audit.timeout",
					Message: "is 0: each delivery to a sink would fail at once",
				},
				{
					Rule: config.RuleSink, Key: "controller.audit.retry_min",
					Message: "is 0: a sink that fails would get each batch again with no wait",
				},
			},
		},
		{
			name:   "when retry_max is below retry_min it is refused",
			sinks:  []config.AuditSink{syslog},
			stream: "AUDIT",
			audit: func(a *config.ControllerAudit) {
				a.RetryMin, a.RetryMax = "1m", "30s"
			},
			want: []config.Problem{{
				Rule: config.RuleSink, Key: "controller.audit.retry_max",
				Message: "is 30s, below retry_min 1m: the wait after a failure only grows",
			}},
		},
		{
			name:   "when retry_max is retry_min there is no problem",
			sinks:  []config.AuditSink{syslog},
			stream: "AUDIT",
			audit: func(a *config.ControllerAudit) {
				a.RetryMin, a.RetryMax = "1s", "1s"
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, s.sinkProblems(tt.sinks, tt.stream, tt.audit))
		})
	}
}

func (s *SinksPublicTestSuite) TestSinkKeys() {
	tests := []struct {
		name string
		key  string
		want string
	}{
		{
			name: "when a sink has a name its key is under the list",
			key:  "controller.audit.sinks[].name",
			want: "The name of the sink, which also names its consumer of the audit stream.",
		},
		{
			name: "when a sink has a TLS block its keys are under tls",
			key:  "controller.audit.sinks[].tls.ca_file",
			want: "A PEM certificate to trust besides the system's roots",
		},
	}

	keys := map[string]config.Key{}
	for _, k := range config.SinkKeys() {
		keys[k.Name] = k
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			k, ok := keys[tt.key]
			s.Require().True(ok)
			s.Contains(k.Doc, tt.want)
			s.Empty(k.Env)
		})
	}
}

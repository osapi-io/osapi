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
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/secret/vault"
	// The built-in sink types, which the check of a sink reads.
	_ "github.com/osapi-io/osapi/internal/sinks"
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
		{Name: "default", Type: "nats"},
	}
	c.Controller.Audit = testAudit
	c.Controller.Secrets.Timeout = "3s"
	c.Controller.Audit.Sinks = sinks
	if audit != nil {
		audit(&c.Controller.Audit)
	}

	var out []config.Problem
	for _, p := range config.Validate(context.Background(), &c) {
		if p.Rule == config.RuleSink || strings.HasPrefix(p.Key, "controller.audit") {
			p.Fix = ""
			out = append(out, p)
		}
	}

	return out
}

func (s *SinksPublicTestSuite) TestSinkProblems() {
	webhook := func(cfg map[string]any) config.AuditSink {
		return config.AuditSink{Name: "siem", Type: "webhook", Start: "new", Config: cfg}
	}
	hook := map[string]any{
		"url": "https://siem.example.com/osapi", "secret": "secret://default/audit-hook",
	}
	syslog := config.AuditSink{
		Name: "logs", Type: "syslog", Start: "all",
		Config: map[string]any{"address": "syslog.example.com:6514"},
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
			sinks:  []config.AuditSink{webhook(hook), syslog},
			stream: "AUDIT",
		},
		{
			name: "when two sinks have one name the second names the first",
			sinks: []config.AuditSink{
				webhook(hook),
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
			name:   "when a sink has a type that the build does not have it names the types",
			sinks:  []config.AuditSink{{Name: "elk", Type: "acme.elk", Start: "new"}},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule:    config.RuleSink,
					Key:     key(".type"),
					Message: `"acme.elk" is not a sink type of this build: the types are otlp, syslog, webhook`,
				},
			},
		},
		{
			name: "when a config block has a key that its type does not have it names the key",
			sinks: []config.AuditSink{{
				Name: "logs", Type: "syslog", Start: "new",
				Config: map[string]any{"address": "syslog.example.com:6514", "url": "https://x"},
			}},
			stream: "AUDIT",
			want: []config.Problem{{
				Rule: config.RuleSink, Key: key(".config"),
				Message: "the type syslog has no setting url",
			}},
		},
		{
			name:   "when a webhook has no URL and its secret is a value the rule and the check say so",
			sinks:  []config.AuditSink{webhook(map[string]any{"secret": "hunter2"})},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule: config.RuleSink, Key: key(".config.url"),
					Message: `breaks its rule "required"`,
				},
				{
					Rule: config.RuleSink,
					Key:  key(".config"),
					Message: "secret is not a reference: give secret://<vault>/<key>, so that the key of " +
						"the signature is in a vault and not in the config file",
				},
			},
		},
		{
			name: "when a webhook posts over plain HTTP it is refused",
			sinks: []config.AuditSink{webhook(map[string]any{
				"url": "http://siem.example.com/osapi", "secret": "secret://default/audit-hook",
			})},
			stream: "AUDIT",
			want: []config.Problem{{
				Rule: config.RuleSink, Key: key(".config"),
				Message: "url is not an https:// URL: a webhook sends the log only over TLS",
			}},
		},
		{
			name: "when a webhook URL has a user it is refused",
			sinks: []config.AuditSink{webhook(map[string]any{
				"url":    "https://ops:pw@siem.example.com/osapi",
				"secret": "secret://default/audit-hook",
			})},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule:    config.RuleSink,
					Key:     key(".config"),
					Message: "url has a user: a webhook signs each batch with its secret, and a URL keeps no secret",
				},
			},
		},
		{
			name: "when a reference in a config block names a vault that the config does not have it says so",
			sinks: []config.AuditSink{webhook(map[string]any{
				"url": "https://siem.example.com/osapi", "secret": "secret://other/audit-hook",
			})},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule:    config.RuleSink,
					Key:     key(".config"),
					Message: `has secret://other/audit-hook: the vault "other" is not in controller.secrets.vaults`,
				},
			},
		},
		{
			name: "when a reference in a config block does not parse it says so",
			sinks: []config.AuditSink{webhook(map[string]any{
				"url": "https://siem.example.com/osapi", "secret": "secret://default",
			})},
			stream: "AUDIT",
			want: []config.Problem{{
				Rule: config.RuleSink, Key: key(".config"),
				Message: "secret://default: a reference is secret://<vault>/<key>, with a vault " +
					"name of 1 to 64 letters, digits, - or _",
			}},
		},
		{
			name: "when a list of a config block has a reference to a vault that is not there it says so",
			sinks: []config.AuditSink{{
				Name: "logs", Type: "syslog", Start: "new", Config: map[string]any{
					"address": "syslog.example.com:6514", "extra": []any{"secret://other/x", 1},
				},
			}},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule:    config.RuleSink,
					Key:     key(".config"),
					Message: `has secret://other/x: the vault "other" is not in controller.secrets.vaults`,
				},
				{
					Rule: config.RuleSink, Key: key(".config"),
					Message: "the type syslog has no setting extra",
				},
			},
		},
		{
			name:   "when a sink has no type only the rule of the type says so",
			sinks:  []config.AuditSink{{Name: "logs", Start: "new"}},
			stream: "AUDIT",
			want: []config.Problem{{
				Rule: config.RuleValue, Key: key(".type"), Message: `breaks its rule "required"`,
			}},
		},
		{
			name: "when an OTLP sink has a header that is a value and an HTTP URL each is refused",
			sinks: []config.AuditSink{
				{Name: "otel", Type: "otlp", Start: "new", Config: map[string]any{
					"url": "http://otel.example.com/v1/logs", "protocol": "http",
					"headers": map[string]any{"authorization": "Bearer abc"},
				}},
			},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule: config.RuleSink, Key: key(".config"),
					Message: "url is not an https:// URL: an OTLP sink sends the log only over TLS",
				},
				{
					Rule: config.RuleSink,
					Key:  key(".config"),
					Message: "headers.authorization is not a reference: give secret://<vault>/<key>, " +
						"so that the value is in a vault and not in the config file",
				},
			},
		},
		{
			name:   "when a syslog sink has no address the rule says so",
			sinks:  []config.AuditSink{{Name: "logs", Type: "syslog", Start: "new"}},
			stream: "AUDIT",
			want: []config.Problem{{
				Rule: config.RuleSink, Key: key(".config.address"),
				Message: `breaks its rule "required"`,
			}},
		},
		{
			name: "when a name has a capital and the start is not one, each is refused",
			sinks: []config.AuditSink{func() config.AuditSink {
				x := syslog
				x.Name, x.Start = "Logs_1", "oldest"
				return x
			}()},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule: config.RuleValue, Key: key(".start"),
					Message: `breaks its rule "oneof=new all"`,
				},
				{
					Rule: config.RuleSink,
					Key:  key(".name"),
					Message: `is "Logs_1": a name is lower case letters, digits and hyphens, and starts ` +
						"with a letter, because it names the reconciler of the sink",
				},
			},
		},
		{
			name: "when a sink has no start the rule says so",
			sinks: []config.AuditSink{
				func() config.AuditSink { x := syslog; x.Start = ""; return x }(),
			},
			stream: "AUDIT",
			want: []config.Problem{{
				Rule: config.RuleValue, Key: key(".start"), Message: `breaks its rule "required"`,
			}},
		},
		{
			name: "when a prefix of the actions is not one, or is there twice, each is refused",
			sinks: []config.AuditSink{func() config.AuditSink {
				x := syslog
				x.Actions = []string{"agent.", "agent *", "agent."}
				return x
			}()},
			stream: "AUDIT",
			want: []config.Problem{
				{
					Rule: config.RuleSink, Key: key(".actions[1]"),
					Message: `is "agent *": a prefix of an action is letters, digits, ., _ and -`,
				},
				{
					Rule: config.RuleSink, Key: key(".actions[2]"),
					Message: `is "agent." again: give each prefix once`,
				},
			},
		},
		{
			name: "when the prefixes of the actions are valid there is no problem",
			sinks: []config.AuditSink{func() config.AuditSink {
				x := syslog
				x.Actions = []string{"agent.", "PutNode", "jointoken.create"}
				return x
			}()},
			stream: "AUDIT",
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
			want: "It also names its consumer of the audit stream, sink-<name>, and its reconciler",
		},
		{
			name: "when a type has a TLS block its keys are under config, with the type",
			key:  "controller.audit.sinks[].config.tls.ca_file",
			want: "A PEM certificate to trust besides the system's roots",
		},
		{
			name: "when a type has a key it is under config, with the type",
			key:  "controller.audit.sinks[].config.url",
			want: "Type webhook: The HTTPS URL that the webhook posts each batch to.",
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

func (s *SinksPublicTestSuite) TestSinkTypeKeys() {
	typeOf := func(name string) sink.Type {
		t, err := sink.TypeOf(name)
		s.Require().NoError(err)

		return t
	}
	tests := []struct {
		name string
		typ  sink.Type
		// validateFunc gets each key of the type by its name, without the
		// Go type that a Key keeps.
		validateFunc func(map[string]config.Key)
	}{
		{
			name: "when a key is required it has its rules and its doc, by its name in the block",
			typ:  typeOf("webhook"),
			validateFunc: func(keys map[string]config.Key) {
				s.Equal(config.Key{
					Name:     "url",
					Type:     "string",
					Validate: "required,http_url",
					Doc:      "The HTTPS URL that the webhook posts each batch to.",
				}, keys["url"])
			},
		},
		{
			name: "when a key is a switch its default is false",
			typ:  typeOf("syslog"),
			validateFunc: func(keys map[string]config.Key) {
				s.Equal(config.Key{
					Name:    "tls.enabled",
					Type:    "bool",
					Default: false,
					Doc:     "Connect with TLS. A URL that starts with https:// uses TLS without it.",
				}, keys["tls.enabled"])
			},
		},
		{
			name: "when the config is not a struct the type has no keys",
			typ:  sink.Type{Name: "acme.pointer", Config: reflect.TypeFor[*struct{}]()},
			validateFunc: func(keys map[string]config.Key) {
				s.Empty(keys)
			},
		},
		{
			name: "when the type has no config it has no keys",
			typ:  sink.Type{Name: "acme.none"},
			validateFunc: func(keys map[string]config.Key) {
				s.Empty(keys)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			keys := map[string]config.Key{}
			for _, k := range config.SinkTypeKeys(tt.typ) {
				keys[k.Name] = config.Key{
					Name: k.Name, Type: k.Type, Default: k.Default,
					Validate: k.Validate, Doc: k.Doc, Env: k.Env,
				}
			}

			tt.validateFunc(keys)
		})
	}
}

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
	"fmt"
	"net/url"
	"reflect"
	"time"

	"github.com/osapi-io/osapi/internal/secret/vault"
)

// sinksKey is the config key of the sinks of the audit log.
const sinksKey = "controller.audit.sinks"

// sinkProblems are the problems of each sink of c: two sinks with one name,
// a sink with no audit stream to read, a webhook that is not HTTPS or has
// no secret from a vault, and a syslog sink with no address. They are also
// the problems of the waits of the delivery. The struct check already
// refuses a name or a type that breaks its rule.
func sinkProblems(
	c *Config,
) []Problem {
	problems := waitProblems(c.Controller.Audit)
	add := func(i int, suffix string, msg string) {
		problems = append(problems, Problem{
			Rule:    RuleSink,
			Key:     fmt.Sprintf("%s[%d]%s", sinksKey, i, suffix),
			Message: msg,
		})
	}
	names := map[string]int{}
	for i, s := range c.Controller.Audit.Sinks {
		if j, ok := names[s.Name]; ok {
			add(
				i,
				".name",
				fmt.Sprintf("is %q, as sink %d is: each sink needs its own name", s.Name, j),
			)
		}
		names[s.Name] = i
		if c.NATS.Audit.Stream == "" {
			add(i, "", "has no audit log to push: nats.audit.stream is empty")
		}
		switch s.Type {
		case AuditSinkWebhook:
			webhookProblems(i, s, add)
		case AuditSinkSyslog:
			if s.Address == "" {
				add(
					i,
					".address",
					"is empty: a syslog sink needs the host and the port of its server",
				)
			}
			if s.URL != "" {
				add(i, ".url", "is set: a syslog sink takes an address, not a URL")
			}
			if s.Secret != "" {
				add(i, ".secret", "is set: only a webhook signs what it sends")
			}
		}
	}

	return problems
}

// waitProblems are the problems of the waits of the delivery to the sinks
// of a: a wait, timeout or retry_min of 0, and a retry_max below retry_min.
// The struct check already refuses a value that is not a duration.
func waitProblems(
	a ControllerAudit,
) []Problem {
	var problems []Problem
	add := func(key string, msg string) {
		problems = append(problems, Problem{
			Rule: RuleSink, Key: "controller.audit." + key, Message: msg,
		})
	}
	for _, d := range []struct {
		key   string
		value string
		why   string
	}{
		{"wait", a.Wait, "a pull of the audit stream needs time to wait for an entry"},
		{"timeout", a.Timeout, "each delivery to a sink would fail at once"},
		{"retry_min", a.RetryMin, "a sink that fails would get each batch again with no wait"},
	} {
		if v, err := time.ParseDuration(d.value); err == nil && v == 0 {
			add(d.key, "is 0: "+d.why)
		}
	}
	lo, errMin := time.ParseDuration(a.RetryMin)
	hi, errMax := time.ParseDuration(a.RetryMax)
	if errMin == nil && errMax == nil && hi < lo {
		add("retry_max", fmt.Sprintf(
			"is %s, below retry_min %s: the wait after a failure only grows",
			a.RetryMax,
			a.RetryMin,
		))
	}

	return problems
}

// webhookProblems gives add the problems of the webhook s, the sink i: a
// URL that is not HTTPS or that has a user, an address, and a secret that
// is not a reference.
func webhookProblems(
	i int,
	s AuditSink,
	add func(i int, suffix string, msg string),
) {
	u, err := url.Parse(s.URL)
	switch {
	case s.URL == "":
		add(i, ".url", "is empty: a webhook needs the HTTPS URL that it posts to")
	case err != nil || u.Scheme != schemeHTTPS || u.Host == "":
		add(i, ".url", "is not an https:// URL: a webhook sends the log only over TLS")
	case u.User != nil:
		add(
			i,
			".url",
			"has a user: a webhook signs each batch with its secret, and a URL keeps no secret",
		)
	}
	if s.Address != "" {
		add(i, ".address", "is set: a webhook takes a URL, not an address")
	}
	if !vault.IsReference(s.Secret) {
		add(i, ".secret", "is not a reference: give secret://<vault>/<key>, "+
			"so that the key of the signature is in a vault and not in the config file")
	}
}

// SinkKeys lists the settings of a sink, under controller.audit.sinks[]. A
// table of the docs shows them, as it shows the keys of Keys. An environment
// variable does not set one, because a sink is an item of a list.
func SinkKeys() []Key {
	keys := walk(reflect.TypeFor[AuditSink](), sinksKey+"[]", reflect.Value{})
	for i := range keys {
		keys[i].Env = ""
	}

	return keys
}

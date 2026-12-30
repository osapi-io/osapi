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
	"context"
	"fmt"
	"reflect"
	"sort"
	"time"

	"github.com/go-playground/validator/v10"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/secret/vault"
)

// sinksKey is the config key of the sinks of the audit log.
const sinksKey = "controller.audit.sinks"

// sinkName is the name of a sink, which the name of its reconciler,
// audit-sink-<name>, keeps.
var sinkName = pattern.New(`^[a-z][a-z0-9-]*$`)

// actionPrefix is a prefix of the action of an entry, such as agent. or
// PutNode.
var actionPrefix = pattern.New(`^[A-Za-z0-9._-]+$`)

// sinkProblems are the problems of each sink of c: two sinks with one name,
// a sink with no audit stream to read, a type that the build does not
// have, and a config block that its type refuses or that names a vault
// that the config does not have. They are also the problems of the waits of
// the delivery. The struct check already refuses a name or a type that
// breaks its rule.
func sinkProblems(
	ctx context.Context,
	v *validator.Validate,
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
	vaults := map[string]bool{}
	for _, spec := range c.Controller.Secrets.Vaults {
		vaults[spec.Name] = true
	}
	names := map[string]int{}
	for i, s := range c.Controller.Audit.Sinks {
		if s.Name != "" && !sinkName.MatchString(s.Name) {
			add(i, ".name", fmt.Sprintf(
				"is %q: a name is lower case letters, digits and hyphens, and starts with a letter, "+
					"because it names the reconciler of the sink",
				s.Name,
			))
		}
		prefixes := map[string]bool{}
		for k, p := range s.Actions {
			switch {
			case p != "" && !actionPrefix.MatchString(p):
				add(i, fmt.Sprintf(".actions[%d]", k), fmt.Sprintf(
					"is %q: a prefix of an action is letters, digits, ., _ and -", p))
			case prefixes[p]:
				add(
					i,
					fmt.Sprintf(".actions[%d]", k),
					fmt.Sprintf("is %q again: give each prefix once", p),
				)
			}
			prefixes[p] = true
		}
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
		for _, ref := range references(s.Config) {
			if r, err := vault.ParseReference(ref); err != nil {
				add(i, ".config", err.Error())
			} else if !vaults[r.Vault] {
				add(
					i,
					".config",
					fmt.Sprintf("has %s: the vault %q is not in %s", r, r.Vault, vaultsKey),
				)
			}
		}
		if s.Type == "" {
			continue
		}
		t, err := sink.TypeOf(s.Type)
		if err != nil {
			add(i, ".type", err.Error())

			continue
		}
		cfg, err := t.Decode(s.Config)
		if err != nil {
			add(i, ".config", err.Error())

			continue
		}
		if err := v.Struct(cfg); err != nil {
			problems = append(problems, valueProblems(
				ctx, err, RuleSink, t.Config, fmt.Sprintf("%s[%d].config", sinksKey, i),
			)...)
		}
		for _, err := range t.Check(cfg) {
			add(i, ".config", err.Error())
		}
	}

	return problems
}

// references are the references, secret://<vault>/<key>, of each string
// of a config block, at each depth, sorted.
func references(
	raw any,
) []string {
	var out []string
	switch x := raw.(type) {
	case string:
		if vault.IsReference(x) {
			out = append(out, x)
		}
	case map[string]any:
		for _, v := range x {
			out = append(out, references(v)...)
		}
	case []any:
		for _, v := range x {
			out = append(out, references(v)...)
		}
	}
	sort.Strings(out)

	return out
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

// SinkKeys lists the settings of a sink, under controller.audit.sinks[],
// then the settings of the config block of each registered type, under
// controller.audit.sinks[].config, with the type in the doc. A table of the
// docs shows them, as it shows the keys of Keys. An environment variable
// does not set one, because a sink is an item of a list.
func SinkKeys() []Key {
	prefix := sinksKey + "[]"
	keys := walk(reflect.TypeFor[AuditSink](), prefix, reflect.Value{})
	for i := range keys {
		keys[i].Env = ""
	}
	for _, t := range sink.Types() {
		for _, k := range SinkTypeKeys(t) {
			k.Name = prefix + ".config." + k.Name
			k.Doc = fmt.Sprintf("Type %s: %s", t.Name, k.Doc)
			keys = append(keys, k)
		}
	}

	return keys
}

// SinkTypeKeys lists the settings of the config block of the sink type t,
// by their names in the block, as Keys lists a key of osapi. A key that the
// block does not set is the zero value of its field, so a switch has the
// default false. A config that is not a struct has no keys: osapi dsl sink
// validate reports it as the rule config. osapi dsl sink get shows them.
func SinkTypeKeys(
	t sink.Type,
) []Key {
	if t.Config == nil || t.Config.Kind() != reflect.Struct {
		return nil
	}
	keys := walk(t.Config, "", reflect.New(t.Config).Elem())
	for i := range keys {
		keys[i].Env = ""
	}

	return keys
}

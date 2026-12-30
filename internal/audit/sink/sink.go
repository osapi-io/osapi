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

// Package sink is the kit of a sink type of the audit log, and the registry
// of the types. A sink of controller.audit.sinks names its type. A type has
// a name, the Go struct of its config block, a check of the block, and the
// function that opens a sink of it. The kit, pkg/sdk/extension/sink,
// forwards to it, and internal/sinks delivers the log to each sink through
// it.
package sink

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-viper/mapstructure/v2"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/wiring"
)

var (
	mu    sync.RWMutex
	types = map[string]Type{}
	// registeredBy is the package that registered each name.
	registeredBy = map[string]string{}
)

// Entry is one audit entry as a sink gets it.
type Entry struct {
	// Seq is the sequence of the entry in the audit stream.
	Seq uint64
	// Time is the time of the entry.
	Time time.Time
	// Action is what the entry did: its action, or the operation ID of a
	// request through the API. The filter of a sink reads it.
	Action string
	// JSON is the entry as the stream keeps it, with seq.
	JSON []byte
}

// Env is what the controller gives a type when it opens a sink.
type Env struct {
	// Name is the name of the sink in controller.audit.sinks.
	Name string
	// Hostname is the host of the controller.
	Hostname string
	// Secret reads the value of a reference, secret://<vault>/<key>,
	// through the signer. A sink reads it for each batch, so a new value
	// takes effect at the next batch.
	// It reads only a reference that the config block of the sink names,
	// and refuses each other.
	Secret func(ctx context.Context, ref string) ([]byte, error)
}

// Sender is one open sink.
type Sender struct {
	// Destination is where the sink sends, for a person: a URL with no
	// user and no query, or an address. It has no secret.
	Destination string
	// Send sends one batch, oldest first. An error is a batch that the
	// receiver did not take: the controller tries it again.
	Send func(ctx context.Context, batch []Entry) error
}

// Type is a sink type, such as webhook: its name, what it does, the Go
// struct of its config block, and how to open a sink of it. Define makes
// one, and Register adds it to the types that the controller and the config
// check know.
type Type struct {
	// Name is what the type of a sink names, such as webhook.
	Name string
	// Doc says what the type does, in one sentence.
	Doc string
	// Config is the struct of the config block. Each field has a
	// mapstructure name, a doc tag and its validate rules.
	Config reflect.Type

	check func(cfg any) error
	open  func(cfg any, env Env) (Sender, error)
}

// Define is a sink type: name, what it does in one sentence, check, and
// open. check, when it is not nil, gives each problem of a config block
// that its struct rules cannot give, joined with errors.Join. open makes
// the sender of one sink from its config block. It does not connect.
func Define[C any](
	name string,
	doc string,
	check func(cfg C) error,
	open func(cfg C, env Env) (Sender, error),
) Type {
	t := Type{Name: name, Doc: doc, Config: reflect.TypeFor[C]()}
	if check != nil {
		t.check = func(cfg any) error { return check(cfg.(C)) }
	}
	if open != nil {
		t.open = func(cfg any, env Env) (Sender, error) { return open(cfg.(C), env) }
	}

	return t
}

// RegisterBy adds t to the types, as registered by the package by, and
// returns it. Two types with one name are a mistake in the code:
// RegisterBy reports it to wiring, with the two packages, and keeps the
// first.
func RegisterBy(
	t Type,
	by string,
) Type {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := types[t.Name]; ok {
		wiring.Duplicate("sink type", t.Name, registeredBy[t.Name], by)

		return t
	}
	types[t.Name] = t
	registeredBy[t.Name] = by

	return t
}

// Unregister removes the type name. A test that registers a type removes
// it with this.
func Unregister(
	name string,
) {
	mu.Lock()
	defer mu.Unlock()
	delete(types, name)
	delete(registeredBy, name)
}

// Lookup is the registered type name.
func Lookup(
	name string,
) (Type, bool) {
	mu.RLock()
	defer mu.RUnlock()
	t, ok := types[name]

	return t, ok
}

// RegisteredBy is the package that registered the type name, or "".
func RegisteredBy(
	name string,
) string {
	mu.RLock()
	defer mu.RUnlock()

	return registeredBy[name]
}

// Types is each registered type, sorted by name.
func Types() []Type {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Type, 0, len(types))
	for _, t := range types {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}

// TypeOf is the registered type name, or an error that names the types that
// there are.
func TypeOf(
	name string,
) (Type, error) {
	if t, ok := Lookup(name); ok {
		return t, nil
	}
	names := []string{}
	for _, t := range Types() {
		names = append(names, t.Name)
	}

	return Type{}, fmt.Errorf("%q is not a sink type of this build: the types are %s",
		name, strings.Join(names, ", "))
}

// Decode is the config block raw as the struct of t, a value of t.Config. A
// key that the struct does not have is an error, so a typo does not pass.
func (t Type) Decode(
	raw map[string]any,
) (any, error) {
	out := reflect.New(t.Config)
	var md mapstructure.Metadata
	//nolint:errcheck // Result is a pointer
	dec, _ := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Metadata:         &md,
		WeaklyTypedInput: true,
		Result:           out.Interface(),
	})
	if err := dec.Decode(raw); err != nil {
		return nil, err
	}
	if len(md.Unused) > 0 {
		sort.Strings(md.Unused)

		return nil, fmt.Errorf("the type %s has no setting %s",
			t.Name, strings.Join(md.Unused, ", "))
	}

	return out.Elem().Interface(), nil
}

// Check is each problem of cfg, a value that Decode gave, by the check of
// t, or nil for a type with no check.
func (t Type) Check(
	cfg any,
) []error {
	if t.check == nil {
		return nil
	}
	err := t.check(cfg)
	if err == nil {
		return nil
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		return joined.Unwrap()
	}

	return []error{err}
}

// Open is the sender of a sink of t with cfg, a value that Decode gave.
func (t Type) Open(
	cfg any,
	env Env,
) (Sender, error) {
	if t.open == nil {
		return Sender{}, fmt.Errorf("the type %s has no open", t.Name)
	}
	s, err := t.open(cfg, env)
	if err == nil && s.Send == nil {
		err = fmt.Errorf("the type %s opened a sink with no Send", t.Name)
	}

	return s, err
}

// The rules of Validate, by the name that a Problem reports.
const (
	RuleName   = "name"
	RuleDoc    = "doc"
	RuleOpen   = "open"
	RuleConfig = "config"
)

// Problem is one rule that a type breaks.
type Problem struct {
	// Rule is the name of the rule.
	Rule string
	// Message says what is wrong.
	Message string
	// Fix says how to fix it.
	Fix string
}

// validName is the name of a type: a built-in name, or the name of an
// extension, <vendor>.<name>.
var validName = pattern.New(`^(?:[a-z][a-z0-9]*\.)?[a-z][a-z0-9-]*$`)

// Validate is each rule that t breaks: its name, its sentence, its open,
// and the struct of its config block, whose each field has a mapstructure
// name and a doc tag, so the docs and osapi config get describe it.
func Validate(
	t Type,
) []Problem {
	var out []Problem
	add := func(rule, msg, fix string) {
		out = append(out, Problem{Rule: rule, Message: msg, Fix: fix})
	}
	if !validName.MatchString(t.Name) {
		add(
			RuleName,
			fmt.Sprintf("the name %q is not lower case letters, digits and hyphens", t.Name),
			"Name the type <vendor>.<name>, such as acme.relay.",
		)
	}
	if strings.TrimSpace(t.Doc) == "" {
		add(RuleDoc, "the type says nothing of what it does",
			"Give Define a sentence, such as \"Posts each batch to the relay of Acme\".")
	}
	if t.open == nil {
		add(RuleOpen, "the type has no open",
			"Give Define the function that makes the sender of one sink.")
	}
	if t.Config == nil || t.Config.Kind() != reflect.Struct {
		add(RuleConfig, "the config of the type is not a struct",
			"Give Define a struct as its config, such as Config{URL string}.")

		return out
	}
	for i := range t.Config.NumField() {
		f := t.Config.Field(i)
		if !f.IsExported() {
			continue
		}
		if f.Tag.Get("mapstructure") == "" || f.Tag.Get("doc") == "" {
			add(
				RuleConfig,
				fmt.Sprintf("the field %s has no mapstructure name or no doc tag", f.Name),
				"Give the field a mapstructure name and a doc tag, such as `mapstructure:\"url\" doc:\"The URL.\"`.",
			)
		}
	}

	return out
}

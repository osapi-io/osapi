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

// Package vault is the store of secrets that the controller resolves a
// secret://<vault>/<key> reference from. A vault has a name and a type. A
// type registers with its name, a constructor and the Go struct of its
// config block, so a different store, such as HashiCorp Vault, is a type
// that plugs in. osapi ships one type, nats, in package natsvault.
package vault

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/go-viper/mapstructure/v2"

	"github.com/osapi-io/osapi/internal/wiring"
)

var (
	mu         sync.RWMutex
	registered = map[string]Type{}
	// registeredBy is the package that registered each name.
	registeredBy = map[string]string{}
)

// osapiPackage starts the path of each package of osapi.
const osapiPackage = "github.com/osapi-io/osapi/"

// Define is a type of vault: name, what it is in one line, check and
// build. check, when it is not nil, gives each problem of a config block
// that its struct rules cannot give, joined with errors.Join. build makes a
// vault from its spec and its config block as a C.
func Define[C any](
	name string,
	doc string,
	check func(cfg C) error,
	build func(ctx context.Context, env Env, spec Spec, cfg C) (Vault, error),
) Type {
	t := Type{Name: name, Doc: doc, Config: reflect.TypeFor[C]()}
	if check != nil {
		t.check = func(cfg any) error { return check(cfg.(C)) }
	}
	if build != nil {
		t.build = func(ctx context.Context, env Env, spec Spec, cfg any) (Vault, error) {
			return build(ctx, env, spec, cfg.(C))
		}
	}

	return t
}

// Register adds t to the types that the controller and the config check
// know, as registered by the package that calls it, and returns it.
func Register(
	t Type,
) Type {
	return RegisterBy(t, wiring.Caller())
}

// RegisterBy adds t to the types, as registered by the package by, and
// returns it. Two types with one name are a mistake in the code:
// RegisterBy reports it to wiring, with the two packages, and keeps the
// first. A name with no dot is a built-in, which gets the store of osapi,
// so RegisterBy reports such a name from a package outside osapi, and
// does not add it.
func RegisterBy(
	t Type,
	by string,
) Type {
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(t.Name, ".") && !strings.HasPrefix(by, osapiPackage) {
		wiring.Report(fmt.Errorf(
			"vault type %q of %s has no dot: name the type of an extension <vendor>.<name>",
			t.Name,
			by,
		))

		return t
	}
	if _, ok := registered[t.Name]; ok {
		wiring.Duplicate("vault type", t.Name, registeredBy[t.Name], by)

		return t
	}
	registered[t.Name] = t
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
	delete(registered, name)
	delete(registeredBy, name)
}

// RegisteredBy is the package that registered the type name, or "".
func RegisteredBy(
	name string,
) string {
	mu.RLock()
	defer mu.RUnlock()

	return registeredBy[name]
}

// Lookup is the registered type name.
func Lookup(
	name string,
) (Type, bool) {
	mu.RLock()
	defer mu.RUnlock()
	t, ok := registered[name]

	return t, ok
}

// Types is each registered type, sorted by name.
func Types() []Type {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Type, 0, len(registered))
	for _, t := range registered {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}

// TypeOf is the registered type of spec, or an error that names the types
// that there are.
func TypeOf(
	spec Spec,
) (Type, error) {
	t, ok := Lookup(spec.Type)
	if ok {
		return t, nil
	}
	names := make([]string, 0, len(registered))
	for _, t := range Types() {
		names = append(names, t.Name)
	}

	return Type{}, fmt.Errorf(
		"vault %q: type %q is not a type of vault: the types are %s",
		spec.Name, spec.Type, strings.Join(names, ", "),
	)
}

// Decode is the config block of spec as the struct of t, a value of
// t.Config. A key that the struct does not have is an error,
// so a typo does not pass.
func (t Type) Decode(
	spec Spec,
) (any, error) {
	out := reflect.New(t.Config)
	var md mapstructure.Metadata
	//nolint:errcheck // Result is a pointer
	dec, _ := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Metadata:         &md,
		WeaklyTypedInput: true,
		Result:           out.Interface(),
	})
	if err := dec.Decode(spec.Config); err != nil {
		return nil, fmt.Errorf("vault %q: config: %w", spec.Name, err)
	}
	if len(md.Unused) > 0 {
		sort.Strings(md.Unused)

		return nil, fmt.Errorf(
			"vault %q: config: the type %s has no setting %s",
			spec.Name, t.Name, strings.Join(md.Unused, ", "),
		)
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

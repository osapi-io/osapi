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

package behavior

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/wiring"
)

var (
	mu       sync.RWMutex
	registry = map[string]*Behavior{}
	// registeredBy is the package that registered each name.
	registeredBy = map[string]string{}
)

// Register adds b to the registry and returns it, so a behavior's package
// can declare and register in one statement:
//
//	var Behavior = behavior.Register(behavior.Define("sysctl", ...))
//
// A behavior is registered when its package is imported, and
// internal/behaviors/all imports every one. A second behavior with a name
// that is registered stays out of the registry, and the start stops with an
// error that names the two packages.
func Register(
	b *Behavior,
) *Behavior {
	return RegisterBy(b, wiring.Caller())
}

// RegisterBy is Register for a package that registers b for the package by,
// such as the extension kit of the SDK for the package that called it. The
// error of a second registration names by.
func RegisterBy(
	b *Behavior,
	by string,
) *Behavior {
	mu.Lock()
	defer mu.Unlock()

	if prev, ok := registry[b.Name]; ok {
		if prev != b {
			wiring.Duplicate("behavior", b.Name, registeredBy[b.Name], by)
		}

		return b
	}
	registry[b.Name] = b
	registeredBy[b.Name] = by

	return b
}

// All returns every registered behavior, in the order of the words of its
// command: a group's behaviors are with each other, and a behavior that Of
// nests, such as sshkey, is after its parent, as osapi client node lists
// them.
func All() []*Behavior {
	mu.RLock()
	defer mu.RUnlock()

	out := make([]*Behavior, 0, len(registry))
	for _, b := range registry {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].words() < out[j].words()
	})

	return out
}

// Lookup returns the behavior with the given name, or nil.
func Lookup(
	name string,
) *Behavior {
	mu.RLock()
	defer mu.RUnlock()

	return registry[name]
}

// RegisteredBy is the package that registered the behavior with name, or
// "" when no package registered it. osapi extension list reads it for the
// module of an extension's behavior.
func RegisteredBy(
	name string,
) string {
	mu.RLock()
	defer mu.RUnlock()

	return registeredBy[name]
}

// Reset empties the registry. Tests use it to start from nothing.
func Reset() {
	mu.Lock()
	defer mu.Unlock()

	registry = map[string]*Behavior{}
	registeredBy = map[string]string{}
}

// Unregister removes the behavior with name from the registry. A test of a
// package that has the built-ins registers a behavior of its own, and removes
// it when it ends, so that the next test does not see it.
func Unregister(
	name string,
) {
	mu.Lock()
	defer mu.Unlock()

	delete(registry, name)
	delete(registeredBy, name)
}

// DigestFields are the JSON names of the input fields tagged
// audit:"digest" of each method of each registered behavior, keyed by its
// operation, such as command.exec, and by its route, such as
// POST /api/node/{hostname}/command/exec. The audit entry of a request and
// the answer of job get and job list keep only the Digest of such a field.
// They find it by the operation, not by the name: command of exec is the
// program, which they keep.
func DigestFields() map[string][]string {
	out := map[string][]string{}
	for _, b := range All() {
		for _, m := range b.Methods {
			if m.In.Kind() != reflect.Struct {
				continue
			}
			var names []string
			for i := range m.In.NumField() {
				if f := m.In.Field(i); f.Tag.Get("audit") == "digest" {
					names = append(names, jsontag.Name(f))
				}
			}
			if len(names) > 0 {
				out[b.Operation(m)] = names
				out[m.HTTPMethod()+" "+b.Path(m)] = names
			}
		}
	}

	return out
}

// Digest is what a record keeps of v, a value of a field tagged
// audit:"digest": the length and the SHA-256 of a string, and of the JSON of
// each other value, such as a list of arguments as one whole, as the record
// of a privileged step keeps a Data field. A list has one digest, so the
// record says nothing of the length or the order of its items.
func Digest(
	v any,
) string {
	text, ok := v.(string)
	if !ok {
		// json.Marshal writes &, < and > as \u0026, \u003c and \u003e, so
		// its hash would not be the hash of the JSON, such as of the list
		// ["sh","-c","echo a > /tmp/x"].
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		//nolint:errcheck // v is a value of JSON, and a write to a strings.Builder does not fail
		_ = enc.Encode(v)
		text = strings.TrimSuffix(b.String(), "\n")
	}
	sum := sha256.Sum256([]byte(text))

	return fmt.Sprintf("(%d bytes, sha256 %x)", len(text), sum)
}

// SecretFields are the JSON names of every secret.Value input field, at
// each depth, across every registered behavior's methods. The audit log
// redacts each by name.
func SecretFields() map[string]bool {
	names := map[string]bool{}
	for _, b := range All() {
		for _, m := range b.Methods {
			for _, name := range secret.Fields(m.In) {
				names[name] = true
			}
		}
	}

	return names
}

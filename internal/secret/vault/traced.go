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

package vault

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the vaults that osapi opens.
const tracerName = "osapi-vault"

// ProbeKey is the key whose metadata osapi reads to see that a vault
// answers. No vault has it: ErrNotFound is an answer.
const ProbeKey = "osapi-probe"

// traced is a vault that osapi opened, with the span of each call: the
// name of the vault, its type and the key, never a value. An error of the
// type that has the value of the call becomes an error that names only the
// vault and the key, so the value reaches no span, no log line and no
// answer of the API.
type traced struct {
	v    Vault
	name string
	typ  string
}

// Get is the value of key, in a vault.get span.
func (t traced) Get(
	ctx context.Context,
	key string,
) ([]byte, Meta, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).
		Start(ctx, "vault.get", trace.WithAttributes(t.attrs(key)...))
	defer span.End()
	value, meta, err := t.v.Get(ctx, key)
	err = t.clean(err, "get", key, value)
	if err != nil {
		value = nil
	}

	return value, meta, opspan.Status(span, err)
}

// Meta is the metadata of key, in a vault.meta span.
func (t traced) Meta(
	ctx context.Context,
	key string,
) (Meta, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).
		Start(ctx, "vault.meta", trace.WithAttributes(t.attrs(key)...))
	defer span.End()
	meta, err := t.v.Meta(ctx, key)

	return meta, opspan.Status(span, err)
}

// Put writes value as the next version of key, in a vault.put span.
func (t traced) Put(
	ctx context.Context,
	key string,
	value []byte,
) (Meta, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).
		Start(ctx, "vault.put", trace.WithAttributes(t.attrs(key)...))
	defer span.End()
	meta, err := t.v.Put(ctx, key, value)

	return meta, opspan.Status(span, t.clean(err, "put", key, value))
}

// Delete deletes key, in a vault.delete span.
func (t traced) Delete(
	ctx context.Context,
	key string,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).
		Start(ctx, "vault.delete", trace.WithAttributes(t.attrs(key)...))
	defer span.End()

	return opspan.Status(span, t.v.Delete(ctx, key))
}

// List is the metadata of each key, in a vault.list span.
func (t traced) List(
	ctx context.Context,
) ([]Meta, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).
		Start(ctx, "vault.list", trace.WithAttributes(t.attrs("")...))
	defer span.End()
	list, err := t.v.List(ctx)
	span.SetAttributes(attribute.Int("osapi.vault.keys", len(list)))

	return list, opspan.Status(span, err)
}

// attrs are the attributes of a span on key: the vault, its type, and the
// key when there is one. A value is never an attribute.
func (t traced) attrs(
	key string,
) []attribute.KeyValue {
	out := []attribute.KeyValue{
		attribute.String("osapi.vault.name", t.name),
		attribute.String("osapi.vault.type", t.typ),
	}
	if key != "" {
		out = append(out, attribute.String("osapi.secret.key", key))
	}

	return out
}

// clean is err, or an error that names only the vault and the key when the
// text of err has value. ErrNotFound stays in it.
func (t traced) clean(
	err error,
	op string,
	key string,
	value []byte,
) error {
	if err == nil || len(value) == 0 || !bytes.Contains([]byte(err.Error()), value) {
		return err
	}
	out := fmt.Errorf("%s %s/%s: the type %s gave an error that has the value, "+
		"which osapi does not show", op, t.name, key, t.typ)
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%w: %w", out, ErrNotFound)
	}

	return out
}

// Answers is whether v answers a read of the metadata of ProbeKey before
// ctx ends: a value or ErrNotFound.
func Answers(
	ctx context.Context,
	v Vault,
) bool {
	_, err := v.Meta(ctx, ProbeKey)

	return err == nil || errors.Is(err, ErrNotFound)
}

// Silent is the name of each vault of s that does not answer within
// timeout, in the order of the config. It asks each vault at the same time,
// so one vault that does not answer does not delay the others, and it does
// not wait past timeout for a type that does not stop at the end of ctx.
func (s *Set) Silent(
	ctx context.Context,
	timeout time.Duration,
) []string {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type answer struct {
		name string
		ok   bool
	}
	answers := make(chan answer, len(s.names))
	for _, name := range s.names {
		go func() { answers <- answer{name, Answers(ctx, s.vaults[name])} }()
	}
	ok := map[string]bool{}
	for range s.names {
		select {
		case a := <-answers:
			ok[a.name] = a.ok
			continue
		case <-ctx.Done():
		}

		break
	}
	var out []string
	for _, name := range s.names {
		if !ok[name] {
			out = append(out, name)
		}
	}

	return out
}

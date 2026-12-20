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

package validation

import (
	"context"
	"sync/atomic"

	"github.com/go-playground/validator/v10"
)

// tagOneHost is the rule of a value that only one host can have, such as a
// static address.
const tagOneHost = "one_host"

// spanOneHost is the span of a lookup of one_host.
const spanOneHost = "validate.one_host"

// OneHostLookup says why target is more than one host, with their number, or
// nothing when it is not.
type OneHostLookup func(ctx context.Context, target string) (string, error)

// oneHostLookup is the lookup that RegisterOneHostValidator set, or nil.
var oneHostLookup atomic.Pointer[OneHostLookup]

// RegisterOneHostValidator sets the lookup that one_host uses. With nil, as
// in the agent, the rule passes.
func RegisterOneHostValidator(
	lookup OneHostLookup,
) {
	if lookup == nil {
		oneHostLookup.Store(nil)

		return
	}
	oneHostLookup.Store(&lookup)
}

// oneHost checks that the request's target is at most one host. Agents that
// cannot be read are a refusal, so that no value goes to hosts that were not
// counted.
func oneHost(
	ctx context.Context,
	fl validator.FieldLevel,
) bool {
	lookup := oneHostLookup.Load()
	if lookup == nil {
		return true
	}

	return lookUp(ctx, fl, spanOneHost,
		func(ctx context.Context, target string, _ validator.FieldLevel) (string, error) {
			return (*lookup)(ctx, target)
		})
}

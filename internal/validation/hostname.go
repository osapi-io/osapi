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
	"reflect"
	"sync/atomic"

	"github.com/go-playground/validator/v10"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tagFreeHostname is the rule of a hostname that a request gives to a host.
const tagFreeHostname = "free_hostname"

// spanHostname is the span of a lookup of free_hostname.
const spanHostname = "validate.hostname"

// targetField is the field of a generated request that has its target.
const targetField = "Hostname"

// HostnameLookup says why the hosts that target names cannot take the hostname
// name, such as the machine that holds it, or nothing when they can. An empty
// target is a host that the input does not name.
type HostnameLookup func(ctx context.Context, target string, name string) (string, error)

// hostnameLookup is the lookup that RegisterHostnameValidator set, or nil.
var hostnameLookup atomic.Pointer[HostnameLookup]

// RegisterHostnameValidator sets the lookup that free_hostname uses. The
// controller calls it when it has the store of the admitted machines. With nil,
// as in the agent, the rule passes.
func RegisterHostnameValidator(
	lookup HostnameLookup,
) {
	if lookup == nil {
		hostnameLookup.Store(nil)

		return
	}
	hostnameLookup.Store(&lookup)
}

type (
	targetKey  struct{}
	refusalKey struct{}
)

// WithTarget is ctx with the target of an input that has no target of its own,
// such as the stored input of a job that a retry sends again.
func WithTarget(
	ctx context.Context,
	target string,
) context.Context {
	return context.WithValue(ctx, targetKey{}, target)
}

// withRefusal is ctx with a place for the reason of a refusal. The hint of a
// rule gets only the field, and the reason depends on the target too.
func withRefusal(
	ctx context.Context,
) context.Context {
	return context.WithValue(ctx, refusalKey{}, new(string))
}

// refusalOf is the reason that passes put in ctx, or nothing.
func refusalOf(
	ctx context.Context,
) string {
	if r, ok := ctx.Value(refusalKey{}).(*string); ok {
		return *r
	}

	return ""
}

// targetOf is the target of the request top, or the one of WithTarget, or
// nothing.
func targetOf(
	ctx context.Context,
	top reflect.Value,
) string {
	if top = reflect.Indirect(top); top.Kind() == reflect.Struct {
		if f := top.FieldByName(targetField); f.Kind() == reflect.String {
			return f.String()
		}
	}
	target, _ := ctx.Value(targetKey{}).(string)

	return target
}

// freeHostname checks that each host of the request's target can take the
// hostname in the field. It passes with no lookup, as in the agent. Names that
// cannot be read are a refusal, so that no host takes a name that was not
// checked.
func freeHostname(
	ctx context.Context,
	fl validator.FieldLevel,
) bool {
	lookup := hostnameLookup.Load()
	if lookup == nil {
		return true
	}

	return passes(ctx, fl, spanHostname,
		"the controller could not read the names of the admitted machines: try again",
		func(ctx context.Context, target string) (string, error) {
			return (*lookup)(ctx, target, fl.Field().String())
		})
}

// passes asks lookup why the target of the request refuses the field, and
// keeps the reason for the hint of the rule. An error of lookup is a refusal
// with the reason unread, and the span has its cause.
func passes(
	ctx context.Context,
	fl validator.FieldLevel,
	spanName string,
	unread string,
	lookup func(ctx context.Context, target string) (string, error),
) bool {
	target := targetOf(ctx, fl.Top())

	ctx, span := opspan.Start(ctx, tracerName, spanName,
		attribute.String("osapi.target", target),
	)
	refusal, err := lookup(ctx, target)
	if err := opspan.End(span, err); err != nil {
		refusal = unread
	}
	if r, ok := ctx.Value(refusalKey{}).(*string); ok {
		*r = refusal
	}

	return refusal == ""
}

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

	"github.com/go-playground/validator/v10"
)

// tagClusterServers is the rule of the hosts of a Cluster spec: NATS and the
// controller stay on their machines.
const tagClusterServers = "cluster_servers"

// serversKey is the key of the check of WithServers in a context.
type serversKey struct{}

// ServersCheck says why the hosts of a Cluster spec cannot have the roles nats
// and controller that they have, or nothing when they can.
type ServersCheck func(hosts any) string

// WithServers is ctx with the check that cluster_servers runs. The cluster
// group makes it from the registry, which it reads before the rule, so that it
// can answer that the registry has no NATS server. With none, as in a command,
// the rule passes.
func WithServers(
	ctx context.Context,
	check ServersCheck,
) context.Context {
	return context.WithValue(ctx, serversKey{}, check)
}

// clusterServers checks the hosts in the field with the check of WithServers.
func clusterServers(
	ctx context.Context,
	fl validator.FieldLevel,
) bool {
	check, ok := ctx.Value(serversKey{}).(ServersCheck)
	if !ok {
		return true
	}
	refusal := check(fl.Field().Interface())
	if r, ok := ctx.Value(refusalKey{}).(*refusals); ok {
		r.reasons[fl.GetTag()] = refusal
	}

	return refusal == ""
}

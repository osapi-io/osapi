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

package health

import (
	"context"
	"net/http"
	"slices"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Liveness says the process is alive. It checks nothing.
func Liveness(
	_ context.Context,
	_ Deps,
	_ LivenessInput,
) (Response, error) {
	return Response{Status: "ok"}, nil
}

// notReady is the error of a Ready that fails.
const notReady = "a dependency of the controller failed its check: the controller log has the cause"

// Ready says whether the controller can take traffic, and why not with a
// 503.
func Ready(
	ctx context.Context,
	d Deps,
	_ ReadyInput,
) (ReadyResponse, error) {
	// The probe answers with no token, so the answer does not give the
	// cause, which can name a URL of NATS or a bucket. Ready logs it.
	if err := d.Health.Ready(ctx); err != nil {
		return ReadyResponse{Status: "not_ready", Error: notReady},
			endpoint.Answer(http.StatusServiceUnavailable)
	}

	return ReadyResponse{Status: "ready"}, nil
}

// Status is the health of each component. A component that is not healthy
// makes the status degraded; the request still succeeds, because it is a
// report and not a probe. Ready is the probe. A scoped token gets only the
// components of its hosts, and no count of the agents, which is of each host.
func Status(
	ctx context.Context,
	d Deps,
	in StatusInput,
) (StatusResponse, error) {
	out := d.Health.Status(ctx)
	// A clone, because requests share the registry of the cached status.
	out.Registry = slices.DeleteFunc(slices.Clone(out.Registry), func(e ComponentEntry) bool {
		return (in.Component != "" && types.ComponentType(e.Type) != in.Component) ||
			!authtoken.Sees(ctx, e.Hostname)
	})
	if len(authtoken.TargetsFrom(ctx)) > 0 {
		out.Agents = nil
	}

	return out, nil
}

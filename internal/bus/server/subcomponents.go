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

package server

import (
	"fmt"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
)

// SubComponents returns the parts of the embedded NATS server that its
// heartbeat and its metrics server report.
func SubComponents(
	sc config.NATSServer,
) map[string]job.SubComponentInfo {
	scs := map[string]job.SubComponentInfo{
		"nats.heartbeat": {Status: "ok"},
		"nats.server": {
			Status:  "ok",
			Address: fmt.Sprintf("%s://%s:%d", natsScheme(sc.TLS), sc.Host, sc.Port),
			URL:     sc.URL,
		},
		"nats.metrics": {Status: "disabled"},
	}

	if sc.Metrics.Enabled {
		scs["nats.metrics"] = job.SubComponentInfo{
			Status:  "ok",
			Address: sc.Metrics.Address(),
			URL:     sc.Metrics.URL,
		}
	}

	return scs
}

// natsScheme is tls when the server serves TLS, else nats.
func natsScheme(
	t config.ServerTLS,
) string {
	if t.Enabled {
		return schemeTLS
	}

	return schemeNATS
}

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

package snapshot

import (
	"context"
	"log/slog"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
)

// Dial connects to NATS with conn, as the controller does, with the spans
// of nats-client, and returns what closes the connection.
func Dial(
	ctx context.Context,
	log *slog.Logger,
	conn config.NATSConnection,
) (JetStream, func(), error) {
	opts, err := bus.ConnectionOptions(conn, "osapi-snapshot")
	if err != nil {
		return nil, nil, err
	}
	nc, err := bus.Dial(ctx, log, bus.Telemetry(opts, nil))
	if err != nil {
		return nil, nil, err
	}

	return nc, func() { bus.Close(nc) }, nil
}

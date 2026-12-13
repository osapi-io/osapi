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

package bus

import (
	"context"
	"log/slog"
	"strings"

	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
)

// Answer is handler for the requests of a subscription that answers on
// the reply subject of each. It drops a request whose reply subject does
// not start with prefix, the inbox of the senders, before handler runs:
// a responder answers only in an inbox.
func Answer(
	log *slog.Logger,
	prefix string,
	handler natsclient.MsgHandler,
) natsclient.MsgHandler {
	return func(ctx context.Context, msg *nats.Msg) {
		if !strings.HasPrefix(msg.Reply, prefix) {
			log.Warn("dropped a request whose reply subject is not an inbox",
				slog.String("subject", msg.Subject),
				slog.String("reply", msg.Reply),
			)

			return
		}
		handler(ctx, msg)
	}
}

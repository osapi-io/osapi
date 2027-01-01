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

package storekey

import (
	"context"
	"errors"
	"strconv"
	"strings"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
)

// Start runs a server on a store as a copy does, for a test that makes a
// store or opens one, and Stop stops it. Next is the wait for a part of a
// snapshot. Ended and Compare are the checks of the end of a snapshot and of
// the counts of a copy.
var (
	Start   = start
	Stop    = stop
	Next    = next
	Ended   = ended
	Compare = compare
)

// ErrInjected is the error of a call that SetFail makes fail.
var ErrInjected = errors.New("injected")

// The calls of a copy before SetFail, which ResetFail puts back.
var (
	origNewServer = newServerFn
	origConnect   = connectFn
	origSubscribe = subscribeFn
	origRequest   = requestFn
	origNext      = nextFn
	origRespond   = respondFn
)

// restoreSubject starts the subject of each part of a restore.
const restoreSubject = "$JS.SNAPSHOT.RESTORE."

// SetFail makes the call of a copy that call names fail: "new server",
// "connect 2" for the second connection, "subscribe", "request <subject>" for
// the first request whose subject starts with it, "end" for the first request
// that ends a restore, "next", "status" for a snapshot that ends with the
// status 500, or "respond". An empty call changes nothing. A connect with no
// number is the error.
func SetFail(
	call string,
) error {
	connects := 0
	switch {
	case call == "new server":
		newServerFn = func(*natsserver.Options) (*natsserver.Server, error) {
			return nil, ErrInjected
		}
	case strings.HasPrefix(call, "connect "):
		n, err := strconv.Atoi(strings.TrimPrefix(call, "connect "))
		if err != nil {
			return err
		}
		connectFn = func(
			ctx context.Context,
			srv *natsserver.Server,
			user string,
			password string,
		) (*natsclient.Client, error) {
			if connects++; connects == n {
				return nil, ErrInjected
			}

			return connect(ctx, srv, user, password)
		}
	case call == "subscribe":
		subscribeFn = func(
			*natsclient.Client,
			context.Context,
			string,
			natsclient.MsgHandler,
		) (*nats.Subscription, error) {
			return nil, ErrInjected
		}
	case strings.HasPrefix(call, "request "), call == "end":
		prefix := strings.TrimPrefix(call, "request ")
		failed := false
		requestFn = func(
			c *natsclient.Client,
			ctx context.Context,
			subject string,
			data []byte,
		) (*nats.Msg, error) {
			end := call == "end" && strings.HasPrefix(subject, restoreSubject) && len(data) == 0
			if !failed && (end || call != "end" && strings.HasPrefix(subject, prefix)) {
				failed = true

				return nil, ErrInjected
			}

			return c.Request(ctx, subject, data)
		}
	case call == "next":
		nextFn = func(context.Context, <-chan *nats.Msg) (*nats.Msg, error) {
			return nil, ErrInjected
		}
	case call == "status":
		nextFn = func(context.Context, <-chan *nats.Msg) (*nats.Msg, error) {
			return &nats.Msg{Header: nats.Header{
				"Status": {"500"}, "Description": {"the snapshot failed"},
			}}, nil
		}
	case call == "respond":
		respondFn = func(*natsclient.Client, context.Context, *nats.Msg, []byte) error {
			return ErrInjected
		}
	}

	return nil
}

// ResetFail puts back each call of a copy that SetFail replaced.
func ResetFail() {
	newServerFn, connectFn, subscribeFn, requestFn, nextFn, respondFn =
		origNewServer, origConnect, origSubscribe, origRequest, origNext, origRespond
}

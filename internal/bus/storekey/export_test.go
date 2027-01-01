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
	"sync/atomic"
	"time"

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
	origStop      = stopFn
	origTimeout   = stopTimeout
)

// release ends the stop that SetFail("stop") holds, and returns when the
// server stopped. It does nothing for each other call.
var release = func() {}

// restoreSubject starts the subject of each part of a restore.
const restoreSubject = "$JS.SNAPSHOT.RESTORE."

// SetFail makes the call of a copy that call names fail: "new server",
// "connect 2" for the second connection, "subscribe", "request <subject>" for
// the first request whose subject starts with it, "end" for the first request
// that ends a restore, "end error" for an end that the server answers with an
// error and a second end with no answer, "next", "status" for a snapshot that
// ends with the status 500, "respond", "stop" for a stop of the new server
// that stops JetStream and ends only at ResetFail, with a stopTimeout of
// 1 ms, or "slow stop" for a stop with JetStream that runs for 200 ms, with
// a stopTimeout of 100 ms. An empty call changes nothing. A connect with no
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
	case call == "end error":
		ends := 0
		requestFn = func(
			c *natsclient.Client,
			ctx context.Context,
			subject string,
			data []byte,
		) (*nats.Msg, error) {
			if !strings.HasPrefix(subject, restoreSubject) || len(data) > 0 {
				return c.Request(ctx, subject, data)
			}
			// A second end that comes before the server removes the restore
			// has no answer.
			if ends++; ends > 1 {
				<-ctx.Done()

				return nil, ctx.Err()
			}
			if _, err := c.Request(ctx, subject, data); err != nil {
				return nil, err
			}

			return &nats.Msg{Data: []byte(`{"error":{"code":500,"description":"injected"}}`)}, nil
		}
	case call == "stop":
		var called atomic.Bool
		held, stopped := make(chan struct{}), make(chan struct{})
		stopTimeout = time.Millisecond
		// As the stop in the window of a restore, the stop stops JetStream
		// and then waits.
		stopFn = func(srv *natsserver.Server) {
			called.Store(true)
			_ = srv.ShutdownJetStream()
			<-held
			stop(srv)
			close(stopped)
		}
		release = func() {
			close(held)
			if called.Load() {
				<-stopped
			}
		}
	case call == "slow stop":
		stopTimeout = 100 * time.Millisecond
		stopFn = func(srv *natsserver.Server) {
			time.Sleep(200 * time.Millisecond)
			stop(srv)
		}
	}

	return nil
}

// ResetFail ends a stop that SetFail holds, and puts back each call of a
// copy that SetFail replaced.
func ResetFail() {
	release()
	release = func() {}
	newServerFn, connectFn, subscribeFn, requestFn, nextFn, respondFn, stopFn, stopTimeout =
		origNewServer, origConnect, origSubscribe, origRequest, origNext, origRespond,
		origStop, origTimeout
}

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
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/avfs/avfs"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the spans of a rotation.
const tracerName = "osapi-storekey"

// requestTimeout bounds each request of a copy, and each wait for a part of
// a snapshot.
const requestTimeout = 30 * time.Second

// statusEnd is the status of the last message of a snapshot that completed.
const statusEnd = "204"

// stopPoll is the interval of the checks of JetStream of the new server
// while the server stops.
const stopPoll = 10 * time.Millisecond

// The calls of a copy to its servers, and the time that the stop of the new
// server can take after JetStream stopped (injectable for testing).
// stopTimeout is longer than the 5 s after which nats-server ends a restore
// that gets no part.
var (
	newServerFn = natsserver.NewServer
	connectFn   = connect
	subscribeFn = (*natsclient.Client).Subscribe
	requestFn   = (*natsclient.Client).Request
	nextFn      = next
	respondFn   = (*natsclient.Client).Respond
	stopFn      = stop
	stopTimeout = 30 * time.Second
)

// apiResponse is a response of the JetStream API, whose error is ToError.
type apiResponse interface {
	ToError() error
}

// Copy copies each stream of each account of from, with its consumers, to
// to, and compares the counts of messages and of consumers of each stream
// on the two. It runs a server for each store in this process, with no
// listener: each connection is in the process. The servers do not use the
// auth of the store. Each has an account with the name of each account
// directory of from, because NATS derives the key of a stream from the name
// of its account, and one user for the copy in each. The snapshot of a
// stream goes from one server to the other in memory, because it has each
// message in clear text. A stop of the new server that does not end in
// stopTimeout after it stopped JetStream is an error of the copy.
func Copy(
	ctx context.Context,
	fsys avfs.VFS,
	from Store,
	to Store,
) (out []Count, err error) {
	entries, err := fsys.ReadDir(filepath.Join(from.Dir, StreamsDir))
	if err != nil {
		return nil, fmt.Errorf("read the accounts of %s: %w", from.Dir, err)
	}
	// NATS does not load a stream that the key does not open, and the copy
	// would leave it out: want is the streams of each account on the disk.
	want := map[string]int{}
	accounts := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dirs, err := fsys.ReadDir(filepath.Join(from.Dir, StreamsDir, e.Name(), "streams"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read the streams of %s: %w", e.Name(), err)
		}
		accounts = append(accounts, e.Name())
		want[e.Name()] = len(dirs)
	}
	password := rand.Text()

	src, err := start(from, "osapi-rotate-old", accounts, password)
	if err != nil {
		return nil, fmt.Errorf("start a server on the old store: %w", err)
	}
	defer stop(src)
	dst, err := start(to, "osapi-rotate-new", accounts, password)
	if err != nil {
		return nil, fmt.Errorf("start a server on the new store: %w", err)
	}
	defer func() { err = errors.Join(err, stopNew(dst)) }()

	for _, account := range accounts {
		counts, err := copyAccount(ctx, src, dst, account, password, want[account])
		if err != nil {
			return nil, fmt.Errorf("account %s: %w", account, err)
		}
		out = append(out, counts...)
	}

	return out, nil
}

// start runs a server on the store s, with no listener, and an account with
// JetStream for each name of accounts, each with one user.
func start(
	s Store,
	name string,
	accounts []string,
	password string,
) (*natsserver.Server, error) {
	opts := &natsserver.Options{
		ServerName:      name,
		DontListen:      true,
		JetStream:       true,
		StoreDir:        s.Dir,
		JetStreamKey:    s.Key,
		JetStreamCipher: natsserver.AES,
		NoSigs:          true,
		NoLog:           true,
	}
	for _, a := range accounts {
		acc := natsserver.NewAccount(a)
		opts.Accounts = append(opts.Accounts, acc)
		opts.Users = append(opts.Users,
			&natsserver.User{Username: a, Password: password, Account: acc})
	}
	srv, err := newServerFn(opts)
	if err != nil {
		return nil, err
	}
	// With no listener, the server takes a connection in the process when
	// Start returns.
	srv.Start()
	for _, a := range accounts {
		acc, err := srv.LookupAccount(a)
		if err == nil && !acc.JetStreamEnabled() {
			err = acc.EnableJetStream(nil, nil)
		}
		if err != nil {
			stop(srv)

			return nil, fmt.Errorf("account %s: %w", a, err)
		}
	}

	return srv, nil
}

// stop stops srv, and returns when it stopped.
func stop(
	srv *natsserver.Server,
) {
	srv.Shutdown()
	srv.WaitForShutdown()
}

// stopNew stops srv, the server of the new store, and is an error when the
// stop does not end in stopTimeout after JetStream of srv stopped. In
// nats-server v2.15.4 the stop never ends when it starts in a window of a
// restore, and a restore request that failed on the client cannot end that
// restore. That stop stops JetStream before it waits for the restore. While
// JetStream of srv runs, stopNew waits with no limit: the undo of the
// rotation moves the old store to the path of the new store, where JetStream
// of srv writes. A stop that does not end leaks its goroutine, the goroutine
// of the restore and the server until the process ends.
func stopNew(
	srv *natsserver.Server,
) error {
	done := make(chan struct{})
	go func() {
		stopFn(srv)
		close(done)
	}()
	poll := time.NewTicker(stopPoll)
	defer poll.Stop()
	// wait is nil, and never ready, until JetStream of srv stopped.
	var wait <-chan time.Time
	for {
		select {
		case <-done:
			return nil
		case <-poll.C:
			if wait == nil && !srv.JetStreamEnabled() {
				wait = time.After(stopTimeout)
			}
		case <-wait:
			return fmt.Errorf("the server of the new store did not stop in %s", stopTimeout)
		}
	}
}

// connect is a connection in the process to srv, as user. Its log is
// discarded: the copy returns each error, and the command prints it.
func connect(
	ctx context.Context,
	srv *natsserver.Server,
	user string,
	password string,
) (*natsclient.Client, error) {
	c := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		InProcessServer: srv,
		Auth: natsclient.AuthOptions{
			AuthType: natsclient.UserPassAuth,
			Username: user,
			Password: password,
		},
		Telemetry: true,
	})
	if err := c.Connect(ctx); err != nil {
		return nil, err
	}

	return c, nil
}

// copyAccount copies each stream of the account from src to dst. want is
// the number of streams of the account on the disk.
func copyAccount(
	ctx context.Context,
	src *natsserver.Server,
	dst *natsserver.Server,
	account string,
	password string,
	want int,
) ([]Count, error) {
	from, err := connectFn(ctx, src, account, password)
	if err != nil {
		return nil, fmt.Errorf("connect to the old store: %w", err)
	}
	defer from.Close()
	to, err := connectFn(ctx, dst, account, password)
	if err != nil {
		return nil, fmt.Errorf("connect to the new store: %w", err)
	}
	defer to.Close()

	// A page of the names has 1024 names: more streams are a different count.
	var names natsserver.JSApiStreamNamesResponse
	if err := request(ctx, from, natsserver.JSApiStreams, nil, &names); err != nil {
		return nil, fmt.Errorf("list the streams: %w", err)
	}
	if len(names.Streams) != want {
		return nil, fmt.Errorf("the old store has %d streams, and its server loaded %d: "+
			"the key does not open each stream", want, len(names.Streams))
	}
	out := make([]Count, 0, len(names.Streams))
	for _, name := range names.Streams {
		c := Count{Account: account, Stream: name}
		if err := copyStream(ctx, from, to, &c); err != nil {
			return nil, fmt.Errorf("stream %s: %w", name, err)
		}
		out = append(out, c)
	}

	return out, nil
}

// copyStream copies the stream that c names, with its consumers, from one
// connection to the other, in its span, and sets the counts of c. It takes
// the snapshot of the stream and restores it as it reads it.
func copyStream(
	ctx context.Context,
	from *natsclient.Client,
	to *natsclient.Client,
	c *Count,
) (err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "nats.stream.copy",
		trace.WithAttributes(
			attribute.String("osapi.stream", c.Stream),
		),
	)
	defer span.End()
	defer func() {
		span.SetAttributes(
			attribute.Int64("osapi.messages", int64(c.Messages)),
			attribute.Int("osapi.consumers", c.Consumers),
		)
		_ = opspan.Status(span, err)
	}()

	inbox := nats.NewInbox()
	// The end of sctx unsubscribes, and frees a handler that waits on parts.
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	parts := make(chan *nats.Msg)
	if _, err := subscribeFn(from, sctx, inbox, func(_ context.Context, msg *nats.Msg) {
		select {
		case parts <- msg:
		case <-sctx.Done():
		}
	}); err != nil {
		return fmt.Errorf("subscribe to the snapshot: %w", err)
	}
	var snap natsserver.JSApiStreamSnapshotResponse
	if err := request(ctx, from, fmt.Sprintf(natsserver.JSApiStreamSnapshotT, c.Stream),
		natsserver.JSApiStreamSnapshotRequest{DeliverSubject: inbox}, &snap); err != nil {
		return err
	}
	c.Messages, c.Consumers = snap.State.Msgs, snap.State.Consumers
	var restore natsserver.JSApiStreamRestoreResponse
	if err := request(ctx, to, fmt.Sprintf(natsserver.JSApiStreamRestoreT, c.Stream),
		natsserver.JSApiStreamRestoreRequest{Config: *snap.Config, State: *snap.State},
		&restore); err != nil {
		return err
	}

	// The server reads each part of a restore as raw bytes, headers too: a
	// part goes with no trace context.
	plain := trace.ContextWithSpanContext(ctx, trace.SpanContext{})
	// The shutdown of a server waits until each restore on the server ends.
	// In nats-server v2.15.4 the shutdown waits forever when it starts before
	// the server watches the restore. Thus an error ends the restore before
	// the copy stops the server, also when ctx ends. A restore that answered
	// its end is not open: the server can get a second end before it removes
	// the restore, and then nothing answers it.
	open := true
	defer func() {
		if err != nil && open {
			_ = request(context.WithoutCancel(plain), to, restore.DeliverSubject, []byte{},
				&natsserver.JSApiStreamCreateResponse{})
		}
	}()
	for {
		msg, err := nextFn(ctx, parts)
		if err != nil {
			return fmt.Errorf("read the snapshot: %w", err)
		}
		last, err := ended(msg)
		if err != nil {
			return err
		}
		if last {
			break
		}
		var part natsserver.JSApiStreamCreateResponse
		if err := request(plain, to, restore.DeliverSubject, msg.Data, &part); err != nil {
			return err
		}
		// Each part but the last has a reply: the server sends more when it
		// has an ack.
		if msg.Reply != "" {
			if err := respondFn(from, ctx, msg, nil); err != nil {
				return fmt.Errorf("ack the snapshot: %w", err)
			}
		}
	}
	// A message with no data ends the restore, and its reply is the stream, or
	// the error of the restore.
	var done natsserver.JSApiStreamCreateResponse
	err = request(plain, to, restore.DeliverSubject, []byte{}, &done)
	var answer *natsserver.ApiError
	open = err != nil && !errors.As(err, &answer)
	if err != nil {
		return err
	}

	return compare(*c, done.State)
}

// next is the next part of a snapshot from parts, or an error when none comes
// in requestTimeout.
func next(
	ctx context.Context,
	parts <-chan *nats.Msg,
) (*nats.Msg, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	select {
	case msg := <-parts:
		return msg, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// ended reports whether msg is the last message of a snapshot: it has no
// data, and the status of the snapshot. None or 204 is a snapshot that
// completed, and each other status is its error.
func ended(
	msg *nats.Msg,
) (bool, error) {
	if len(msg.Data) > 0 {
		return false, nil
	}
	if status := msg.Header.Get("Status"); status != "" && status != statusEnd {
		return true, fmt.Errorf("snapshot: %s %s", status, msg.Header.Get("Description"))
	}

	return true, nil
}

// compare is an error when the copy, whose state is got, does not have the
// counts of c, the stream of the old store.
func compare(
	c Count,
	got natsserver.StreamState,
) error {
	if got.Msgs != c.Messages || got.Consumers != c.Consumers {
		return fmt.Errorf("the copy has %d messages and %d consumers, the store has %d and %d",
			got.Msgs, got.Consumers, c.Messages, c.Consumers)
	}

	return nil
}

// request sends req on conn: the bytes of req, or its JSON. It reads the
// JSON of the reply into resp, and is the error of the API in it. A reply
// with no data leaves resp as it is.
func request(
	ctx context.Context,
	conn *natsclient.Client,
	subject string,
	req any,
	resp apiResponse,
) error {
	data, ok := req.([]byte)
	if !ok && req != nil {
		data, _ = json.Marshal(req)
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	msg, err := requestFn(conn, ctx, subject, data)
	if err == nil && len(msg.Data) > 0 {
		err = json.Unmarshal(msg.Data, resp)
	}
	if err == nil {
		err = resp.ToError()
	}
	if err != nil {
		return fmt.Errorf("%s: %w", subject, err)
	}

	return nil
}

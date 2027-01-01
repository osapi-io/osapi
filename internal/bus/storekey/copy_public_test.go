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

package storekey_test

import (
	"context"
	"crypto/rand"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/osfs"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/bus/storekey"
)

// The keys of the tests: example values, never a real key.
var (
	oldKey = strings.Repeat("a1", 32)
	newKey = strings.Repeat("b2", 32)
)

// The account of the tests, as the name of an account of operator mode.
const account = "AOSAPIEXAMPLE"

// password is the password of the test user of each account.
const password = "example"

// aJob is the data of a job that no agent acknowledged before a rotation.
const aJob = "job-2-of-the-store"

// restoreStall is the time with no part after which nats-server ends a
// restore, and the shutdown of its server can continue.
const restoreStall = 5 * time.Second

type CopyPublicTestSuite struct {
	suite.Suite

	spans      *tracetest.SpanRecorder
	previous   trace.TracerProvider
	propagator propagation.TextMapPropagator
}

// SetupSubTest records the spans, and sets the propagator of osapi, so that
// nats-client sends the context of the trace of each copy.
func (s *CopyPublicTestSuite) SetupSubTest() {
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	s.propagator = otel.GetTextMapPropagator()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
}

func (s *CopyPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
	otel.SetTextMapPropagator(s.propagator)
	storekey.ResetFail()
}

// connect is a connection to the account of the test on a server of the
// store, and a stop of the two.
func connect(
	t *testing.T,
	st storekey.Store,
) (jetstream.JetStream, func()) {
	t.Helper()
	srv, err := storekey.Start(st, "osapi-test", []string{account}, password)
	if err != nil {
		t.Fatalf("start a server on %s: %v", st.Dir, err)
	}
	nc, err := nats.Connect("", nats.InProcessServer(srv), nats.UserInfo(account, password))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream: %v", err)
	}

	return js, func() {
		nc.Close()
		storekey.Stop(srv)
	}
}

// seed makes a store with the key: the JOBS stream with three jobs and two
// durable consumers, of which agent-1 acknowledged the first job, and a KV
// bucket with three values.
func seed(
	t *testing.T,
	st storekey.Store,
) {
	t.Helper()
	ctx := context.Background()
	js, done := connect(t, st)
	defer done()
	if _, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name: "JOBS", Subjects: []string{"jobs.>"},
	}); err != nil {
		t.Fatalf("create JOBS: %v", err)
	}
	for _, name := range []string{"agent-1", "agent-2"} {
		if _, err := js.CreateConsumer(ctx, "JOBS", jetstream.ConsumerConfig{
			Durable: name, AckPolicy: jetstream.AckExplicitPolicy,
		}); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	for _, data := range []string{"job-1", aJob, "job-3"} {
		if _, err := js.Publish(ctx, "jobs.run", []byte(data)); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}
	c, err := js.Consumer(ctx, "JOBS", "agent-1")
	if err != nil {
		t.Fatalf("agent-1: %v", err)
	}
	batch, err := c.Fetch(1)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	for m := range batch.Messages() {
		if err := m.DoubleAck(ctx); err != nil {
			t.Fatalf("ack: %v", err)
		}
	}
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "facts"})
	if err != nil {
		t.Fatalf("create facts: %v", err)
	}
	for _, k := range []string{"web-01", "web-02"} {
		if _, err := kv.Put(ctx, k, []byte("facts-of-"+k)); err != nil {
			t.Fatalf("put: %v", err)
		}
	}
	// A random value, which does not compress, larger than a part of a
	// snapshot, 128 KiB, so that a part has an ack.
	big := make([]byte, 200*1024)
	_, _ = rand.Read(big)
	if _, err := kv.Put(ctx, "web-03", big); err != nil {
		t.Fatalf("put: %v", err)
	}
}

// runJob checks a store after a rotation, on a server with its key only:
// agent-1 gets the job that it did not acknowledge, then a new job.
func runJob(
	t *testing.T,
	st storekey.Store,
) []string {
	t.Helper()
	ctx := context.Background()
	js, done := connect(t, st)
	defer done()
	if _, err := js.Publish(ctx, "jobs.run", []byte("job-4")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	c, err := js.Consumer(ctx, "JOBS", "agent-1")
	if err != nil {
		t.Fatalf("agent-1: %v", err)
	}
	batch, err := c.Fetch(3, jetstream.FetchMaxWait(2*time.Second))
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	var got []string
	for m := range batch.Messages() {
		got = append(got, string(m.Data()))
		if err := m.Ack(); err != nil {
			t.Fatalf("ack: %v", err)
		}
	}
	kv, err := js.KeyValue(ctx, "facts")
	if err != nil {
		t.Fatalf("facts: %v", err)
	}
	e, err := kv.Get(ctx, "web-02")
	if err != nil {
		t.Fatalf("get: %v", err)
	}

	return append(got, string(e.Value()))
}

// plain is each file of the store in dir that has data in clear text.
func plain(
	t *testing.T,
	dir string,
	data ...string,
) []string {
	t.Helper()
	var out []string
	fsys := osfs.NewWithNoIdm()
	err := fsys.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fsys.ReadFile(path)
		if err != nil {
			return err
		}
		for _, v := range data {
			if strings.Contains(string(b), v) {
				out = append(out, path)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}

	return out
}

func (s *CopyPublicTestSuite) TestCopy() {
	// copied checks a copy of the stores of seed: its counts, a job on the
	// new store, and no data of the old store in clear text.
	copied := func(to storekey.Store, got []storekey.Count, err error) {
		s.Require().NoError(err)
		s.ElementsMatch([]storekey.Count{
			{Account: account, Stream: "JOBS", Messages: 3, Consumers: 2},
			{Account: account, Stream: "KV_facts", Messages: 3, Consumers: 0},
		}, got)
		s.Equal([]string{aJob, "job-3", "job-4", "facts-of-web-02"}, runJob(s.T(), to))
		s.Empty(plain(s.T(), to.Dir, "job-1", aJob, "facts-of-web"))
	}
	// fails checks a copy that fails with an error that has want.
	fails := func(want string) func(storekey.Store, []storekey.Count, error) {
		return func(_ storekey.Store, _ []storekey.Count, err error) {
			s.ErrorContains(err, want)
		}
	}
	tests := []struct {
		name string
		// key is the key of the old store.
		key string
		// fail is the call of the copy that fails, as storekey.SetFail names
		// it.
		fail string
		// setup changes the stores of the row, and fsys is the file system of
		// the copy, or the host's.
		setup        func(from, to *storekey.Store)
		fsys         func(dir string) avfs.VFS
		validateFunc func(to storekey.Store, got []storekey.Count, err error)
	}{
		{
			name:         "copies each stream with its consumers to the new key",
			validateFunc: copied,
		},
		{
			name: "a file beside the accounts is not an account",
			setup: func(from, _ *storekey.Store) {
				s.Require().NoError(osfs.NewWithNoIdm().WriteFile(
					filepath.Join(from.Dir, storekey.StreamsDir, "notes"), []byte("x"), 0o600))
			},
			validateFunc: copied,
		},
		{
			name: "a store with no jetstream directory is an error",
			setup: func(from, _ *storekey.Store) {
				from.Dir = filepath.Join(from.Dir, "missing")
			},
			validateFunc: fails("read the accounts of"),
		},
		{
			name: "streams that cannot be read are an error",
			fsys: func(string) avfs.VFS {
				return failing(osfs.NewWithNoIdm(), func(fn avfs.FnVFS, fp *failfs.FailParam) bool {
					return fn == avfs.FnReadDir && filepath.Base(fp.Path) == "streams"
				})
			},
			validateFunc: fails("read the streams of " + account),
		},
		{
			name:         "a key that does not open the old store is an error",
			key:          newKey,
			validateFunc: fails("the old store has 2 streams, and its server loaded 0"),
		},
		{
			name:         "a server that is not made is an error",
			fail:         "new server",
			validateFunc: fails("start a server on the old store: injected"),
		},
		{
			name: "a new store that cannot have JetStream is an error",
			setup: func(_, to *storekey.Store) {
				s.Require().NoError(osfs.NewWithNoIdm().WriteFile(to.Dir, []byte("x"), 0o600))
			},
			validateFunc: fails("start a server on the new store: account " + account),
		},
		{
			name:         "a connection to the old store that fails is an error",
			fail:         "connect 1",
			validateFunc: fails("connect to the old store: injected"),
		},
		{
			name:         "a connection to the new store that fails is an error",
			fail:         "connect 2",
			validateFunc: fails("connect to the new store: injected"),
		},
		{
			name:         "a list of the streams that fails is an error",
			fail:         "request $JS.API.STREAM.NAMES",
			validateFunc: fails("list the streams"),
		},
		{
			name:         "a subscription to the snapshot that fails is an error",
			fail:         "subscribe",
			validateFunc: fails("subscribe to the snapshot: injected"),
		},
		{
			name:         "a snapshot that the old store refuses is an error",
			fail:         "request $JS.API.STREAM.SNAPSHOT.",
			validateFunc: fails("$JS.API.STREAM.SNAPSHOT."),
		},
		{
			name:         "a restore that the new store refuses is an error",
			fail:         "request $JS.API.STREAM.RESTORE.",
			validateFunc: fails("$JS.API.STREAM.RESTORE."),
		},
		{
			name:         "a snapshot that stops is an error",
			fail:         "next",
			validateFunc: fails("read the snapshot: injected"),
		},
		{
			name:         "a snapshot that ends with an error is an error",
			fail:         "status",
			validateFunc: fails("snapshot: 500 the snapshot failed"),
		},
		{
			name:         "a part that the restore refuses is an error",
			fail:         "request $JS.SNAPSHOT.RESTORE.",
			validateFunc: fails("$JS.SNAPSHOT.RESTORE."),
		},
		{
			name:         "an ack of the snapshot that fails is an error",
			fail:         "respond",
			validateFunc: fails("ack the snapshot: injected"),
		},
		{
			name:         "an end of the restore that fails is an error",
			fail:         "end",
			validateFunc: fails("$JS.SNAPSHOT.RESTORE."),
		},
		{
			name:         "an end that the restore answers with an error is not sent again",
			fail:         "end error",
			validateFunc: fails("$JS.SNAPSHOT.RESTORE."),
		},
		{
			name:         "a stop of the new server that does not end is an error",
			fail:         "stop",
			validateFunc: fails("the server of the new store did not stop in 1ms"),
		},
		{
			name:         "a slow stop of the new server with JetStream that runs is not an error",
			fail:         "slow stop",
			validateFunc: copied,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			dir := s.T().TempDir()
			from := storekey.Store{Dir: filepath.Join(dir, "old"), Key: oldKey}
			to := storekey.Store{Dir: filepath.Join(dir, "new"), Key: newKey}
			seed(s.T(), from)
			if tt.key != "" {
				from.Key = tt.key
			}
			if tt.setup != nil {
				tt.setup(&from, &to)
			}
			var fsys avfs.VFS = osfs.NewWithNoIdm()
			if tt.fsys != nil {
				fsys = tt.fsys(dir)
			}
			s.Require().NoError(storekey.SetFail(tt.fail))
			ctx, span := otel.Tracer("test").Start(context.Background(), "pki.key.rotate")
			defer span.End()
			began := time.Now()

			got, err := storekey.Copy(ctx, fsys, from, to)

			// Each copy returns before a restore stalls: a copy that fails
			// ends its restore.
			s.Less(time.Since(began), restoreStall)
			tt.validateFunc(to, got, err)
		})
	}
}

func (s *CopyPublicTestSuite) TestNext() {
	part := &nats.Msg{Data: []byte("part")}
	tests := []struct {
		name         string
		ctx          func() context.Context
		parts        func() <-chan *nats.Msg
		validateFunc func(msg *nats.Msg, err error)
	}{
		{
			name: "returns the part that comes",
			ctx:  context.Background,
			parts: func() <-chan *nats.Msg {
				c := make(chan *nats.Msg, 1)
				c <- part

				return c
			},
			validateFunc: func(msg *nats.Msg, err error) {
				s.Require().NoError(err)
				s.Same(part, msg)
			},
		},
		{
			name: "a ctx that ends before a part is the error of ctx",
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()

				return ctx
			},
			parts: func() <-chan *nats.Msg { return make(chan *nats.Msg) },
			validateFunc: func(msg *nats.Msg, err error) {
				s.Nil(msg)
				s.ErrorIs(err, context.Canceled)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			msg, err := storekey.Next(tt.ctx(), tt.parts())

			tt.validateFunc(msg, err)
		})
	}
}

func (s *CopyPublicTestSuite) TestEnded() {
	tests := []struct {
		name         string
		msg          *nats.Msg
		validateFunc func(last bool, err error)
	}{
		{
			name: "a part with data is not the last",
			msg:  &nats.Msg{Data: []byte("part")},
			validateFunc: func(last bool, err error) {
				s.False(last)
				s.NoError(err)
			},
		},
		{
			name: "no data and no status is a snapshot that completed",
			msg:  &nats.Msg{},
			validateFunc: func(last bool, err error) {
				s.True(last)
				s.NoError(err)
			},
		},
		{
			name: "the status 204 is a snapshot that completed",
			msg:  &nats.Msg{Header: nats.Header{"Status": {"204"}}},
			validateFunc: func(last bool, err error) {
				s.True(last)
				s.NoError(err)
			},
		},
		{
			name: "another status is the error of the snapshot",
			msg: &nats.Msg{Header: nats.Header{
				"Status": {"408"}, "Description": {"No Flow Response"},
			}},
			validateFunc: func(last bool, err error) {
				s.True(last)
				s.EqualError(err, "snapshot: 408 No Flow Response")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			last, err := storekey.Ended(tt.msg)

			tt.validateFunc(last, err)
		})
	}
}

func (s *CopyPublicTestSuite) TestCompare() {
	tests := []struct {
		name         string
		got          natsserver.StreamState
		validateFunc func(err error)
	}{
		{
			name: "the same counts are the copy of the stream",
			got:  natsserver.StreamState{Msgs: 3, Consumers: 2},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "fewer messages are an error",
			got:  natsserver.StreamState{Msgs: 2, Consumers: 2},
			validateFunc: func(err error) {
				s.EqualError(err, "the copy has 2 messages and 2 consumers, the store has 3 and 2")
			},
		},
		{
			name: "fewer consumers are an error",
			got:  natsserver.StreamState{Msgs: 3, Consumers: 1},
			validateFunc: func(err error) {
				s.EqualError(err, "the copy has 3 messages and 1 consumers, the store has 3 and 2")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			err := storekey.Compare(
				storekey.Count{Stream: "JOBS", Messages: 3, Consumers: 2},
				tt.got,
			)

			tt.validateFunc(err)
		})
	}
}

// failing is fsys, where each call that fail reports fails.
func failing(
	fsys avfs.VFS,
	fail func(fn avfs.FnVFS, fp *failfs.FailParam) bool,
) avfs.VFS {
	vfs := failfs.New(fsys)
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, fp *failfs.FailParam) error {
		if fail(fn, fp) {
			return storekey.ErrInjected
		}

		return nil
	})

	return vfs
}

func TestCopyPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CopyPublicTestSuite))
}

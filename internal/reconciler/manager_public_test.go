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

package reconciler_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
)

// The buckets of the server that startNATS runs.
const (
	reconcileBucket = "reconcile"
	registryBucket  = "registry"
)

// wait is how long a test waits for the runners.
const wait = 5 * time.Second

// startNATS runs a NATS server with JetStream, the reconcile bucket and a
// registry bucket, and is a client of it.
func startNATS(
	t *testing.T,
) *natsclient.Client {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())

	ns, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: port, JetStream: true, StoreDir: t.TempDir(),
	})
	require.NoError(t, err)
	ns.Start()
	t.Cleanup(ns.Shutdown)
	require.True(t, ns.ReadyForConnections(5*time.Second))

	nc := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", port)},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth}, Name: "test",
	})
	require.NoError(t, nc.Connect(context.Background()))
	t.Cleanup(nc.Close)
	for _, b := range []string{reconcileBucket, registryBucket} {
		require.NoError(t, nc.KVCreateOrUpdate(context.Background(), jetstream.KeyValueConfig{
			Bucket: b, Storage: jetstream.MemoryStorage,
		}))
	}

	return nc
}

// calls are the keys that a handler of the tests reconciled.
type calls struct {
	mu    sync.Mutex
	keys  []string
	times map[string][]time.Time
	// running and most are the reconciles that run now, and the most
	// that ran at one time.
	running, most int
	// spans are the span that the ctx of each reconcile had, by key.
	spans map[string]trace.SpanContext
}

func (c *calls) add(
	ctx context.Context,
	key string,
) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keys = append(c.keys, key)
	if c.times == nil {
		c.times = map[string][]time.Time{}
		c.spans = map[string]trace.SpanContext{}
	}
	c.times[key] = append(c.times[key], time.Now())
	c.spans[key] = trace.SpanContextFromContext(ctx)
	c.running++
	c.most = max(c.most, c.running)
}

// span is the span that the ctx of the last reconcile of key had.
func (c *calls) span(
	key string,
) trace.SpanContext {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.spans[key]
}

// done ends a reconcile that add started.
func (c *calls) done() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.running--
}

// gaps are the times between the reconciles of key.
func (c *calls) gaps(
	key string,
) []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []time.Duration
	for i := 1; i < len(c.times[key]); i++ {
		out = append(out, c.times[key][i].Sub(c.times[key][i-1]))
	}

	return out
}

// mostAtOnce is the most reconciles that ran at one time.
func (c *calls) mostAtOnce() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.most
}

// count is how many times key was reconciled.
func (c *calls) count(
	key string,
) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, k := range c.keys {
		if k == key {
			n++
		}
	}

	return n
}

// runDeps are the deps of the reconcilers that the manager runs.
type runDeps struct {
	calls  *calls
	answer map[string]error
}

// run records the key, and answers the error of the key, or done.
func run(
	ctx context.Context,
	d runDeps,
	r reconciler.Request,
) (reconciler.Result, error) {
	d.calls.add(ctx, r.Key)
	defer d.calls.done()
	if strings.HasPrefix(r.Key, "agents.slow") {
		time.Sleep(100 * time.Millisecond)
	}
	if r.Key == "agents.again" {
		return reconciler.Result{RequeueAfter: time.Hour}, nil
	}
	if r.Key == "gone" {
		return reconciler.Result{Forget: true}, nil
	}
	if r.Key == "agents.rev" {
		return reconciler.Result{Revision: 7}, nil
	}

	return reconciler.Result{}, d.answer[r.Key]
}

// define is a reconciler named name that runs run, with its deps.
func define(
	s *suite.Suite,
	name string,
	c *calls,
	opts ...reconciler.Option,
) *reconciler.Definition {
	d := reconciler.Define(name, "Does a thing.", run, opts...)
	s.Require().NoError(reconciler.Provide(d, func() runDeps {
		return runDeps{calls: c, answer: map[string]error{
			"agents.err":  errors.New("boom"),
			"agents.end":  reconciler.Ended(errors.New("refused")),
			"agents.pend": reconciler.ErrPending,
		}}
	}))

	return d
}

// startManager starts a manager of defs on host until the test ends.
func startManager(
	s *suite.Suite,
	nc reconciler.KV,
	bucket string,
	host string,
	defs ...*reconciler.Definition,
) (*reconciler.Manager, context.CancelFunc) {
	m, err := reconciler.New(reconciler.Config{
		KV: nc, Bucket: bucket, Host: host, Definitions: defs,
		Buckets: map[reconciler.Bucket]string{reconciler.BucketRegistry: registryBucket},
		Log:     slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(err)
	ctx, cancel := context.WithCancel(context.Background())
	s.T().Cleanup(cancel)
	m.Start(ctx)

	return m, cancel
}

// outcomes are the outcome of each key of the reconciler name.
func outcomes(
	m *reconciler.Manager,
	name string,
) map[string]reconciler.Outcome {
	out := map[string]reconciler.Outcome{}
	got, err := m.Get(context.Background(), name)
	if err != nil {
		return out
	}
	for _, r := range got.Results {
		out[r.Key] = r.Outcome
	}

	return out
}

// errorOf is the error of the result of key of the reconciler name, or "".
func errorOf(
	m *reconciler.Manager,
	name string,
	key string,
) string {
	got, err := m.Get(context.Background(), name)
	if err != nil {
		return ""
	}
	for _, r := range got.Results {
		if r.Key == key {
			return r.Error
		}
	}

	return ""
}

// statusOf is the status of the reconciler name.
func statusOf(
	m *reconciler.Manager,
	name string,
) reconciler.Status {
	got, err := m.Get(context.Background(), name)
	if err != nil {
		return reconciler.Status{}
	}

	return got.Status
}

// reconcileSpan is the ended span of a reconcile of key, or nil.
func reconcileSpan(
	recorder *tracetest.SpanRecorder,
	key string,
) sdktrace.ReadOnlySpan {
	for _, sp := range recorder.Ended() {
		if sp.Name() != "reconciler.reconcile" {
			continue
		}
		for _, a := range sp.Attributes() {
			if a.Key == "osapi.reconciler.key" && a.Value.AsString() == key {
				return sp
			}
		}
	}

	return nil
}

type ManagerPublicTestSuite struct {
	suite.Suite
}

func (s *ManagerPublicTestSuite) SetupSuite() {
	reconciler.SetWaits(
		50*time.Millisecond,
		200*time.Millisecond,
		20*time.Millisecond,
		50*time.Millisecond,
	)
	reconciler.SetBackoff(50*time.Millisecond, time.Minute)
}

// TearDownSubTest puts back the waits that a row replaces. A manager reads
// them only in New.
func (s *ManagerPublicTestSuite) TearDownSubTest() {
	reconciler.ResetStopWait()
	reconciler.ResetTimelineKeep()
	reconciler.SetBackoff(50*time.Millisecond, time.Minute)
}

func (s *ManagerPublicTestSuite) TearDownSuite() {
	reconciler.ResetWaits()
}

// expires runs a reconciler of a bucket whose keys expire after a second,
// and puts a key in it. The key has its result first. After the key
// expires, which leaves no delete marker, the reconciler does not know the
// key, its result is gone, and nothing runs it again.
//
// With requeue zero, the resync, each 30 ms, runs the expired key. With
// requeue above zero, the reconciler has no resync: the test waits for the
// expiry, and asks for a run of the key. Its handler finds the key gone and
// puts it in the queue again, after 100 ms, requeue times. Thus the handler
// and the manager read the key after it expired, and the row does not
// depend on when it expires.
func (s *ManagerPublicTestSuite) expires(
	nc *natsclient.Client,
	result string,
	requeue int32,
	opts ...reconciler.Option,
) {
	ctx := context.Background()
	s.Require().NoError(nc.KVCreateOrUpdate(ctx, jetstream.KeyValueConfig{
		Bucket: "expiring", TTL: time.Second, Storage: jetstream.MemoryStorage,
	}))
	c := &calls{}
	var requeued atomic.Int32
	resync := reconciler.Resync(30 * time.Millisecond)
	if requeue > 0 {
		resync = reconciler.Resync(0)
	}
	d := reconciler.Define("web", "Does a thing.",
		func(ctx context.Context, _ struct{}, r reconciler.Request) (reconciler.Result, error) {
			c.add(ctx, r.Key)
			defer c.done()
			_, err := nc.KVGet(ctx, "expiring", r.Key)
			if errors.Is(err, jetstream.ErrKeyNotFound) && requeued.Load() < requeue {
				requeued.Add(1)

				return reconciler.Result{RequeueAfter: 100 * time.Millisecond}, nil
			}

			return reconciler.Result{}, nil
		},
		append(opts,
			reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
			resync)...)
	m, err := reconciler.New(reconciler.Config{
		KV: nc, Bucket: reconcileBucket, Host: "controller-01",
		Buckets:     map[reconciler.Bucket]string{reconciler.BucketRegistry: "expiring"},
		Log:         slog.New(slog.DiscardHandler),
		Definitions: []*reconciler.Definition{d},
	})
	s.Require().NoError(err)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	m.Start(runCtx)
	_, err = nc.KVPut(ctx, "expiring", "agents.web-01", []byte("{}"))
	s.Require().NoError(err)
	s.Eventually(func() bool {
		_, err := nc.KVGet(ctx, reconcileBucket, result)

		return err == nil && statusOf(m, "web").Keys == 1
	}, wait, 10*time.Millisecond)

	if requeue > 0 {
		s.Eventually(func() bool {
			_, err := nc.KVGet(ctx, "expiring", "agents.web-01")

			return errors.Is(err, jetstream.ErrKeyNotFound)
		}, wait, 10*time.Millisecond)
		before := c.count("agents.web-01")
		s.Require().NoError(m.Run(ctx, "web", "agents.web-01"))
		// The run that the test asked for, each run that the handler asked
		// for, and the run after the last one, which asks for none.
		s.Eventually(func() bool {
			return c.count("agents.web-01") == before+int(requeue)+1
		}, wait, 10*time.Millisecond)
	}
	s.Eventually(func() bool {
		_, err := nc.KVGet(ctx, reconcileBucket, result)

		return errors.Is(err, jetstream.ErrKeyNotFound) && statusOf(m, "web").Keys == 0 &&
			requeued.Load() == requeue
	}, wait, 10*time.Millisecond)
	// A resync that put the key in the queue while its last run ran gives
	// one more run, which writes no result.
	n := c.count("agents.web-01")
	if requeue == 0 {
		n++
	}
	s.Never(
		func() bool { return c.count("agents.web-01") > n },
		300*time.Millisecond,
		10*time.Millisecond,
	)
	_, err = nc.KVGet(ctx, reconcileBucket, result)
	s.ErrorIs(err, jetstream.ErrKeyNotFound)
	s.Zero(statusOf(m, "web").Keys)
}

// local starts a manager of process with defs, which has no KV: a manager of
// an agent or of NATS never uses the reconcile bucket, so a use of it fails
// the test.
func (s *ManagerPublicTestSuite) local(
	process reconciler.Process,
	defs ...*reconciler.Definition,
) *reconciler.Manager {
	m, err := reconciler.New(reconciler.Config{Process: process, Definitions: defs})
	s.Require().NoError(err)
	ctx, cancel := context.WithCancel(context.Background())
	s.T().Cleanup(cancel)
	m.Start(ctx)

	return m
}

// handler is a reconciler of an agent named web, with no deps, that runs fn.
func handler(
	fn func(ctx context.Context) (reconciler.Result, error),
	opts ...reconciler.Option,
) *reconciler.Definition {
	return reconciler.Define("web", "Does a thing.",
		func(ctx context.Context, _ struct{}, _ reconciler.Request) (reconciler.Result, error) {
			return fn(ctx)
		},
		append([]reconciler.Option{reconciler.InAgent(), reconciler.Each()}, opts...)...)
}

func (s *ManagerPublicTestSuite) TestStop() {
	tests := []struct {
		name string
		// start is a manager that started before the stop.
		start bool
		// ignores is a handler that does not end with its ctx.
		ignores bool
		wait    time.Duration
	}{
		{
			name:  "when a reconcile runs, its ctx ends and the stop waits for it",
			start: true,
			wait:  wait,
		},
		{
			name:    "when a reconcile does not end with its ctx, the stop returns after its wait",
			start:   true,
			ignores: true,
			wait:    50 * time.Millisecond,
		},
		{name: "when the manager did not start, the stop does nothing", wait: wait},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			reconciler.SetStopWait(tc.wait)
			release := make(chan struct{})
			defer close(release)
			var running, ended atomic.Bool
			d := handler(func(ctx context.Context) (reconciler.Result, error) {
				running.Store(true)
				if tc.ignores {
					<-release
				}
				<-ctx.Done()
				// The stop waits for what the handler still does.
				time.Sleep(20 * time.Millisecond)
				ended.Store(true)

				return reconciler.Result{}, ctx.Err()
			}, reconciler.Every(time.Hour))
			m, err := reconciler.New(reconciler.Config{
				Process: reconciler.ProcessAgent, Definitions: []*reconciler.Definition{d},
			})
			s.Require().NoError(err)
			if tc.start {
				m.Start(context.Background())
				s.Eventually(running.Load, wait, time.Millisecond)
			}
			began := time.Now()

			m.Stop(context.Background())

			s.Less(time.Since(began), wait)
			s.Equal(tc.start && !tc.ignores, ended.Load())
		})
	}
}

func (s *ManagerPublicTestSuite) TestWake() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a run is in progress, it returns after the run that starts next",
			validateFunc: func() {
				var runs atomic.Int32
				first := make(chan struct{})
				m := s.local(reconciler.ProcessAgent,
					handler(func(context.Context) (reconciler.Result, error) {
						if runs.Add(1) == 1 {
							<-first
						}

						return reconciler.Result{}, nil
					}, reconciler.Every(time.Hour)))
				s.Eventually(func() bool { return runs.Load() == 1 }, wait, time.Millisecond)
				woken := make(chan error, 1)
				go func() { woken <- m.Wake(context.Background(), "web") }()
				select {
				case err := <-woken:
					s.Require().NoError(err)
					s.Fail("the wake returned before a run that started after it")
				case <-time.After(50 * time.Millisecond):
				}

				close(first)

				s.Require().NoError(<-woken)
				s.Equal(int32(2), runs.Load())
			},
		},
		{
			name: "when the ctx of the caller ends first, it is the error of the ctx",
			validateFunc: func() {
				release := make(chan struct{})
				defer close(release)
				m := s.local(reconciler.ProcessAgent,
					handler(func(context.Context) (reconciler.Result, error) {
						<-release

						return reconciler.Result{}, nil
					}, reconciler.Every(time.Hour)))
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
				defer cancel()

				s.ErrorIs(m.Wake(ctx, "web"), context.DeadlineExceeded)
			},
		},
		{
			name: "when the manager starts after the call, the first run ends it",
			validateFunc: func() {
				m, err := reconciler.New(reconciler.Config{
					Process: reconciler.ProcessAgent,
					Definitions: []*reconciler.Definition{
						handler(func(context.Context) (reconciler.Result, error) {
							return reconciler.Result{}, nil
						}, reconciler.Once()),
					},
				})
				s.Require().NoError(err)
				woken := make(chan error, 1)
				go func() { woken <- m.Wake(context.Background(), "web") }()
				time.Sleep(20 * time.Millisecond)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				m.Start(ctx)

				s.NoError(<-woken)
			},
		},
		{
			name: "when no reconciler of the process has the name, it is ErrNoReconciler",
			validateFunc: func() {
				m := s.local(reconciler.ProcessAgent, define(&s.Suite, "web", &calls{}))

				s.ErrorIs(m.Wake(context.Background(), "web"), reconciler.ErrNoReconciler)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *ManagerPublicTestSuite) TestLoops() {
	tests := []struct {
		name string
		defs func(release chan struct{}) []*reconciler.Definition
		want func(got []job.Loop) bool
	}{
		{
			name: "when a run succeeds, its loop has the last run and no error",
			defs: func(chan struct{}) []*reconciler.Definition {
				return []*reconciler.Definition{
					handler(func(context.Context) (reconciler.Result, error) {
						return reconciler.Result{}, nil
					}, reconciler.Every(time.Hour), reconciler.Deadline(time.Hour)),
					// A reconciler of the controller does not run in an agent.
					define(&s.Suite, "other", &calls{}, reconciler.Every(time.Hour)),
				}
			},
			want: func(got []job.Loop) bool {
				return len(got) == 1 && got[0].Name == "web" && !got[0].LastRun.IsZero() &&
					got[0].LastErr == "" && got[0].Retries == 0
			},
		},
		{
			name: "when a run fails again, its loop has the error and the retries",
			defs: func(chan struct{}) []*reconciler.Definition {
				return []*reconciler.Definition{
					handler(func(context.Context) (reconciler.Result, error) {
						return reconciler.Result{}, errors.New("boom")
					}, reconciler.Every(time.Hour)),
				}
			},
			want: func(got []job.Loop) bool {
				return len(got) == 1 && got[0].LastErr == "boom" && got[0].Retries >= 2
			},
		},
		{
			name: "when a run succeeds after a failure, its loop has no error and no retries",
			defs: func(chan struct{}) []*reconciler.Definition {
				var runs atomic.Int32

				return []*reconciler.Definition{
					handler(func(context.Context) (reconciler.Result, error) {
						if runs.Add(1) == 1 {
							return reconciler.Result{}, errors.New("boom")
						}

						return reconciler.Result{Note: "second"}, nil
					}, reconciler.Every(time.Hour)),
				}
			},
			want: func(got []job.Loop) bool {
				return !got[0].LastRun.IsZero() && got[0].LastErr == "" && got[0].Retries == 0
			},
		},
		{
			name: "when an error is not UTF-8, its loop has an error that JSON does not change",
			defs: func(chan struct{}) []*reconciler.Definition {
				return []*reconciler.Definition{
					handler(func(context.Context) (reconciler.Result, error) {
						return reconciler.Result{}, errors.New("lscpu: caf\xe9\xe8")
					}, reconciler.Every(time.Hour)),
				}
			},
			want: func(got []job.Loop) bool {
				data, err := json.Marshal(got)
				s.Require().NoError(err)
				var read []job.Loop
				s.Require().NoError(json.Unmarshal(data, &read))

				return got[0].LastErr == "lscpu: caf\uFFFD" && read[0].LastErr == got[0].LastErr
			},
		},
		{
			name: "when a run ends at its deadline, its loop has the deadline",
			defs: func(chan struct{}) []*reconciler.Definition {
				return []*reconciler.Definition{
					handler(func(ctx context.Context) (reconciler.Result, error) {
						<-ctx.Done()

						return reconciler.Result{}, ctx.Err()
					}, reconciler.Every(time.Hour), reconciler.Deadline(20*time.Millisecond)),
				}
			},
			want: func(got []job.Loop) bool {
				return got[0].LastErr ==
					"the run passed its deadline of 20ms: context deadline exceeded"
			},
		},
		{
			name: "when a run answers with no error after its deadline, it is an error",
			defs: func(chan struct{}) []*reconciler.Definition {
				return []*reconciler.Definition{
					handler(func(ctx context.Context) (reconciler.Result, error) {
						<-ctx.Done()

						return reconciler.Result{}, nil
					}, reconciler.Every(time.Hour), reconciler.Deadline(20*time.Millisecond)),
				}
			},
			want: func(got []job.Loop) bool {
				return got[0].LastErr == "the run passed its deadline of 20ms" && got[0].Retries > 0
			},
		},
		{
			name: "when a run does not return, its loop has the deadline and the start of the run",
			defs: func(release chan struct{}) []*reconciler.Definition {
				return []*reconciler.Definition{
					handler(func(context.Context) (reconciler.Result, error) {
						<-release

						return reconciler.Result{}, nil
					}, reconciler.Every(time.Hour), reconciler.Deadline(20*time.Millisecond)),
				}
			},
			want: func(got []job.Loop) bool {
				return got[0].LastRun.IsZero() && strings.HasPrefix(got[0].LastErr,
					"the run passed its deadline of 20ms: the run of tick that started at ")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			release := make(chan struct{})
			defer close(release)
			m := s.local(reconciler.ProcessAgent, tc.defs(release)...)

			s.Eventually(func() bool { return tc.want(m.Loops()) }, wait, 5*time.Millisecond)
		})
	}
}

func (s *ManagerPublicTestSuite) TestNewSteps() {
	errRan := errors.New("ran")
	tests := []struct {
		name  string
		defs  []*reconciler.Definition
		steps map[*reconciler.Definition]reconciler.Step
		// want are the loops of the manager, by name.
		want    []string
		wantErr error
	}{
		{
			name: "when the process has steps, each one is a loop, beside the definitions, by name",
			defs: []*reconciler.Definition{
				handler(func(context.Context) (reconciler.Result, error) {
					return reconciler.Result{}, errRan
				}, reconciler.Once()),
			},
			steps: map[*reconciler.Definition]reconciler.Step{
				reconciler.Define("a", "Does a thing.", reconciler.RunStep, reconciler.InAgent(),
					reconciler.Each(), reconciler.Once()): func(context.Context) error { return errRan },
				reconciler.Define("z", "Does a thing.", reconciler.RunStep, reconciler.InAgent(),
					reconciler.Each(), reconciler.Once()): func(context.Context) error { return errRan },
			},
			want: []string{"a", "web", "z"},
		},
		{name: "when the process has none, the manager runs none", want: []string{}},
		{
			name: "when a definition beside a step is nil, it is ErrNoReconciler",
			defs: []*reconciler.Definition{reconciler.Lookup("nosuch")},
			steps: map[*reconciler.Definition]reconciler.Step{
				reconciler.Define("a", "Does a thing.", reconciler.RunStep, reconciler.InAgent(),
					reconciler.Each(), reconciler.Once()): func(context.Context) error { return nil },
			},
			wantErr: reconciler.ErrNoReconciler,
		},
		{
			name: "when a step has a nil definition, it is ErrNoReconciler",
			steps: map[*reconciler.Definition]reconciler.Step{
				reconciler.Lookup("nosuch"): func(context.Context) error { return nil },
			},
			wantErr: reconciler.ErrNoReconciler,
		},
		{
			name: "when a reconciler takes no Step, it is ErrDeps",
			steps: map[*reconciler.Definition]reconciler.Step{
				define(&s.Suite, "web", &calls{}, reconciler.InAgent()): nil,
			},
			wantErr: reconciler.ErrDeps,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m, err := reconciler.NewSteps(reconciler.Config{
				Process: reconciler.ProcessAgent, Definitions: tc.defs,
			}, tc.steps)

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			m.Start(ctx)
			s.Eventually(func() bool {
				names := []string{}
				for _, l := range m.Loops() {
					if l.LastErr == errRan.Error() {
						names = append(names, l.Name)
					}
				}

				return slices.Equal(tc.want, names)
			}, wait, time.Millisecond)
		})
	}
}

func (s *ManagerPublicTestSuite) TestNew() {
	type empty struct{}
	tests := []struct {
		name    string
		defs    func() []*reconciler.Definition
		buckets map[reconciler.Bucket]string
		wantErr bool
		wantIs  error
	}{
		{
			name: "when each reconciler has its deps, it is a manager",
			defs: func() []*reconciler.Definition {
				return []*reconciler.Definition{define(&s.Suite, "web", &calls{})}
			},
		},
		{
			name: "when a definition is nil, such as a name that nothing registered, it is ErrNoReconciler",
			defs: func() []*reconciler.Definition {
				return []*reconciler.Definition{reconciler.Lookup("nosuch")}
			},
			wantErr: true,
			wantIs:  reconciler.ErrNoReconciler,
		},
		{
			name: "when a reconciler has no handler, it is ErrDeps",
			defs: func() []*reconciler.Definition {
				return []*reconciler.Definition{
					reconciler.Define[runDeps]("web", "Does a thing.", nil),
				}
			},
			wantErr: true,
			wantIs:  reconciler.ErrDeps,
		},
		{
			name: "when deps with a field have no Provide, it is ErrDeps",
			defs: func() []*reconciler.Definition {
				return []*reconciler.Definition{reconciler.Define("web", "Does a thing.", run)}
			},
			wantErr: true,
			wantIs:  reconciler.ErrDeps,
		},
		{
			name: "when deps have no field, they need no Provide",
			defs: func() []*reconciler.Definition {
				return []*reconciler.Definition{reconciler.Define("web", "Does a thing.",
					func(context.Context, empty, reconciler.Request) (reconciler.Result, error) {
						return reconciler.Result{}, nil
					})}
			},
		},
		{
			name: "when deps are not a struct and have no Provide, it is ErrDeps",
			defs: func() []*reconciler.Definition {
				return []*reconciler.Definition{reconciler.Define("web", "Does a thing.",
					func(context.Context, string, reconciler.Request) (reconciler.Result, error) {
						return reconciler.Result{}, nil
					})}
			},
			wantErr: true,
			wantIs:  reconciler.ErrDeps,
		},
		{
			name: "when a Watch names a bucket that the controller does not have, it is an error",
			defs: func() []*reconciler.Definition {
				return []*reconciler.Definition{define(&s.Suite, "web", &calls{},
					reconciler.Watch(reconciler.BucketState, "a.>"))}
			},
			wantErr: true,
		},
		{
			name: "when a reconciler of a different process has no deps, it is a manager",
			defs: func() []*reconciler.Definition {
				return []*reconciler.Definition{
					reconciler.Define("web", "Does a thing.", run, reconciler.InNATS()),
				}
			},
		},
		{
			name: "when it has no definitions, it runs each registered one",
			defs: func() []*reconciler.Definition { return nil },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m, err := reconciler.New(reconciler.Config{Definitions: tc.defs(), Buckets: tc.buckets})

			if tc.wantErr {
				s.Error(err)
				if tc.wantIs != nil {
					s.ErrorIs(err, tc.wantIs)
				}

				return
			}
			s.Require().NoError(err)
			s.NotNil(m)
		})
	}
}

func (s *ManagerPublicTestSuite) TestStart() {
	tests := []struct {
		name         string
		validateFunc func(nc *natsclient.Client)
	}{
		{
			name: "when a key of a watched bucket changes, the leader reconciles it to done",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", c, reconciler.Kind("Web"),
						reconciler.Watch(reconciler.BucketRegistry, "agents.>")))
				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-01",
					[]byte("{}"),
				)
				s.Require().NoError(err)

				s.Eventually(func() bool {
					return outcomes(m, "web")["agents.web-01"] == reconciler.OutcomeDone
				}, wait, 10*time.Millisecond)
				s.Eventually(func() bool {
					st := statusOf(m, "web")

					return st.Leader == "controller-01" && st.Keys == 1 && !st.LastRun.IsZero()
				}, wait, 10*time.Millisecond)
			},
		},
		{
			name: "when a key of a mapped watch changes, each key that it maps to reconciles, and only a forgotten key goes",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				// A put maps to each machine ID in the value; a delete to none.
				hosts := func(_ string, value []byte) []string {
					if value == nil {
						return nil
					}

					return strings.Split(string(value), ",")
				}
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", c, reconciler.Kind("Web"),
						reconciler.WatchKeys(reconciler.BucketRegistry, "spec", hosts)))
				_, err := nc.KVPut(context.Background(), registryBucket, "spec", []byte("m1,m2"))
				s.Require().NoError(err)

				s.Eventually(func() bool {
					got := outcomes(m, "web")

					return got["m1"] == reconciler.OutcomeDone &&
						got["m2"] == reconciler.OutcomeDone
				}, wait, 10*time.Millisecond)
				s.Zero(c.count("spec"))
				s.Require().NoError(nc.KVDelete(context.Background(), registryBucket, "spec"))
				_, err = nc.KVPut(context.Background(), registryBucket, "spec", []byte("m1"))
				s.Require().NoError(err)

				s.Eventually(func() bool { return c.count("m1") >= 2 }, wait, 10*time.Millisecond)
				// m2 is in no bucket, and still known: the resync runs it, and
				// its result stays.
				s.Equal(2, statusOf(m, "web").Keys)
				s.Equal(reconciler.OutcomeDone, outcomes(m, "web")["m2"])
				// A key that the handler forgets goes, with its result.
				_, err = nc.KVPut(context.Background(), registryBucket, "spec", []byte("m1,gone"))
				s.Require().NoError(err)
				s.Eventually(func() bool { return c.count("gone") >= 1 }, wait, 10*time.Millisecond)
				s.Eventually(func() bool {
					_, ok := outcomes(m, "web")["gone"]

					return !ok && statusOf(m, "web").Keys == 2
				}, wait, 10*time.Millisecond)
			},
		},
		{
			name: "when a person disabled the extension of a reconciler, its handler does not " +
				"run and its key says why, and an enable resumes it",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				var refusal atomic.Value
				refusal.Store("the extension acme.tick is disabled in the fleet, by alice")
				asked := atomic.Int32{}
				m, err := reconciler.New(reconciler.Config{
					KV:     nc,
					Bucket: reconcileBucket,
					Host:   "controller-01",
					Definitions: []*reconciler.Definition{
						define(&s.Suite, "acme.tick", c,
							reconciler.Watch(reconciler.BucketRegistry, "agents.>")),
						define(&s.Suite, "web", c,
							reconciler.Watch(reconciler.BucketRegistry, "agents.>")),
					},
					Buckets: map[reconciler.Bucket]string{
						reconciler.BucketRegistry: registryBucket,
					},
					Log: slog.New(slog.DiscardHandler),
					Refusal: func(_ context.Context, name string) (string, error) {
						s.Equal("acme.tick", name)
						asked.Add(1)

						return refusal.Load().(string), nil
					},
				})
				s.Require().NoError(err)
				ctx, cancel := context.WithCancel(context.Background())
				s.T().Cleanup(cancel)
				m.Start(ctx)
				_, err = nc.KVPut(context.Background(), registryBucket, "agents.ok", []byte("{}"))
				s.Require().NoError(err)

				// The built-in runs, and the gate does not ask of it.
				s.Eventually(func() bool {
					return outcomes(m, "web")["agents.ok"] == reconciler.OutcomeDone
				}, wait, 10*time.Millisecond)
				s.Eventually(func() bool {
					return outcomes(m, "acme.tick")["agents.ok"] == reconciler.OutcomeRequeue &&
						strings.Contains(
							errorOf(m, "acme.tick", "agents.ok"),
							"disabled in the fleet",
						)
				}, wait, 10*time.Millisecond)
				s.Equal(1, c.count("agents.ok"))
				s.Eventually(func() bool { return asked.Load() >= 2 }, wait, 10*time.Millisecond)
				refusal.Store("")

				s.Eventually(func() bool {
					return outcomes(m, "acme.tick")["agents.ok"] == reconciler.OutcomeDone
				}, wait, 10*time.Millisecond)
				s.Equal(2, c.count("agents.ok"))
			},
		},
		{
			name: "when the deny list does not read, the reconciler of an extension does not run",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				m, err := reconciler.New(reconciler.Config{
					KV:     nc,
					Bucket: reconcileBucket,
					Host:   "controller-01",
					Definitions: []*reconciler.Definition{
						define(&s.Suite, "acme.tick", c,
							reconciler.Watch(reconciler.BucketRegistry, "agents.>")),
					},
					Buckets: map[reconciler.Bucket]string{
						reconciler.BucketRegistry: registryBucket,
					},
					Log: slog.New(slog.DiscardHandler),
					Refusal: func(context.Context, string) (string, error) {
						return "", errors.New("nats: timeout")
					},
				})
				s.Require().NoError(err)
				ctx, cancel := context.WithCancel(context.Background())
				s.T().Cleanup(cancel)
				m.Start(ctx)
				_, err = nc.KVPut(context.Background(), registryBucket, "agents.ok", []byte("{}"))
				s.Require().NoError(err)

				s.Eventually(func() bool {
					return strings.Contains(errorOf(m, "acme.tick", "agents.ok"),
						"the deny list of the extensions: nats: timeout")
				}, wait, 10*time.Millisecond)
				s.Zero(c.count("agents.ok"))
			},
		},
		{
			name: "when the handler answers, the outcome of each key is its answer",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				keys := []string{
					"agents.err",
					"agents.end",
					"agents.pend",
					"agents.again",
					"agents.ok",
				}
				for _, k := range keys {
					_, err := nc.KVPut(context.Background(), registryBucket, k, []byte("{}"))
					s.Require().NoError(err)
				}
				m, _ := startManager(
					&s.Suite,
					nc,
					reconcileBucket,
					"controller-01",
					define(
						&s.Suite,
						"web",
						c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
					),
				)

				s.Eventually(func() bool {
					got := outcomes(m, "web")

					return got["agents.err"] == reconciler.OutcomeError &&
						got["agents.end"] == reconciler.OutcomeEnded &&
						got["agents.pend"] == reconciler.OutcomeRequeue &&
						got["agents.again"] == reconciler.OutcomeRequeue
				}, wait, 10*time.Millisecond)
				// A pending fix runs again after the wait of the manager,
				// 50 ms, and a failed key after a backoff that doubles.
				s.Eventually(func() bool { return c.count("agents.pend") >= 4 },
					600*time.Millisecond, 10*time.Millisecond)
				s.Eventually(func() bool { return len(c.gaps("agents.err")) >= 3 },
					wait, 10*time.Millisecond)
				gaps := c.gaps("agents.err")
				s.Greater(gaps[2], gaps[0]*3/2)
				// The status has the error of the first key that fails, by name:
				// the pending key, which runs each 50 ms, does not hide it.
				refused := func() bool {
					return strings.Contains(statusOf(m, "web").LastErr, "refused")
				}
				s.Eventually(refused,
					wait, 10*time.Millisecond)
				s.Never(func() bool { return !refused() },
					200*time.Millisecond, 10*time.Millisecond)
				// Only the done key is ready: an error, an end and a requeue
				// are not.
				s.Eventually(func() bool {
					st := statusOf(m, "web")

					return st.Keys == 5 && st.Ready == 1
				}, wait, 10*time.Millisecond)
			},
		},
		{
			name: "when a key reconciles, the reconcile is a root span that names it, and a failure fails it",
			validateFunc: func(nc *natsclient.Client) {
				recorder := tracetest.NewSpanRecorder()
				previous := otel.GetTracerProvider()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
				)
				defer otel.SetTracerProvider(previous)
				for _, k := range []string{"agents.web-01", "agents.err", "agents.rev"} {
					_, err := nc.KVPut(context.Background(), registryBucket, k, []byte("{}"))
					s.Require().NoError(err)
				}
				c := &calls{}
				startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>")))

				s.Eventually(func() bool {
					return reconcileSpan(recorder, "agents.web-01") != nil &&
						reconcileSpan(recorder, "agents.err") != nil &&
						reconcileSpan(recorder, "agents.rev") != nil
				}, wait, 10*time.Millisecond)
				done := reconcileSpan(recorder, "agents.web-01")
				s.False(done.Parent().IsValid())
				// The handler runs in the span, so its reads and writes are
				// in the trace.
				s.Equal(done.SpanContext().SpanID(), c.span("agents.web-01").SpanID())
				s.Equal(codes.Unset, done.Status().Code)
				s.Contains(done.Attributes(), attribute.String("osapi.reconciler.name", "web"))
				s.Contains(
					done.Attributes(),
					attribute.String("osapi.reconciler.process", "controller"),
				)
				s.Contains(
					done.Attributes(),
					attribute.String("osapi.reconciler.outcome", "done"),
				)
				s.Contains(done.Attributes(), attribute.Int("osapi.reconciler.retries", 0))
				read := reconcileSpan(recorder, "agents.rev")
				s.Contains(read.Attributes(), attribute.Int64("osapi.reconciler.revision", 7))
				failed := reconcileSpan(recorder, "agents.err")
				s.Equal(codes.Error, failed.Status().Code)
				s.Equal("boom", failed.Status().Description)
				s.Contains(
					failed.Attributes(),
					attribute.String("osapi.reconciler.outcome", "error"),
				)
				s.Contains(failed.Attributes(), attribute.Int("osapi.reconciler.retries", 1))
			},
		},
		{
			name: "when the resync passes, each key that the reconciler saw runs again",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-01",
					[]byte("{}"),
				)
				s.Require().NoError(err)
				startManager(
					&s.Suite,
					nc,
					reconcileBucket,
					"controller-01",
					define(
						&s.Suite,
						"web",
						c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
						reconciler.Resync(30*time.Millisecond),
					),
				)

				s.Eventually(func() bool { return c.count("agents.web-01") >= 3 },
					wait, 10*time.Millisecond)
			},
		},
		{
			name: "when a key expires with no delete marker, the leader forgets it and removes its result",
			validateFunc: func(nc *natsclient.Client) {
				s.expires(nc, "result.web.agents.web-01", 0)
			},
		},
		{
			name: "when the handler puts a key that expired in the queue again, its result does not come back",
			validateFunc: func(nc *natsclient.Client) {
				s.expires(nc, "result.web.agents.web-01", 2)
			},
		},
		{
			name: "when a key expires with no delete marker, each controller forgets it and removes its result",
			validateFunc: func(nc *natsclient.Client) {
				s.expires(nc, "result.web.controller-01.agents.web-01", 0, reconciler.Each())
			},
		},
		{
			name: "when it has two workers, two keys run at one time",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				for _, k := range []string{"agents.slow-1", "agents.slow-2"} {
					_, err := nc.KVPut(context.Background(), registryBucket, k, []byte("{}"))
					s.Require().NoError(err)
				}
				startManager(
					&s.Suite,
					nc,
					reconcileBucket,
					"controller-01",
					define(
						&s.Suite,
						"web",
						c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
						reconciler.Workers(2),
					),
				)

				s.Eventually(func() bool {
					return c.count("agents.slow-1") == 1 && c.count("agents.slow-2") == 1
				}, wait, 10*time.Millisecond)
				s.Equal(2, c.mostAtOnce())
			},
		},
		{
			name: "when the definition sets no workers and no resync, the keys of its process give them",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				for _, k := range []string{"agents.slow-1", "agents.slow-2"} {
					_, err := nc.KVPut(context.Background(), registryBucket, k, []byte("{}"))
					s.Require().NoError(err)
				}
				m, err := reconciler.New(reconciler.Config{
					KV:     nc,
					Bucket: reconcileBucket,
					Host:   "controller-01",
					Definitions: []*reconciler.Definition{define(
						&s.Suite,
						"web",
						c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
					)},
					Buckets: map[reconciler.Bucket]string{
						reconciler.BucketRegistry: registryBucket,
					},
					Log:     slog.New(slog.DiscardHandler),
					Resync:  30 * time.Millisecond,
					Workers: 2,
				})
				s.Require().NoError(err)
				ctx, cancel := context.WithCancel(context.Background())
				s.T().Cleanup(cancel)
				m.Start(ctx)

				s.Eventually(func() bool { return c.count("agents.slow-1") >= 2 },
					wait, 10*time.Millisecond)
				s.Equal(2, c.mostAtOnce())
			},
		},
		{
			name: "when a key is deleted, the reconciler reconciles it, forgets it and removes its result",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-01",
					[]byte("{}"),
				)
				s.Require().NoError(err)
				m, _ := startManager(
					&s.Suite,
					nc,
					reconcileBucket,
					"controller-01",
					define(
						&s.Suite,
						"web",
						c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
					),
				)
				s.Eventually(
					func() bool {
						return outcomes(m, "web")["agents.web-01"] == reconciler.OutcomeDone
					},
					wait,
					10*time.Millisecond,
				)

				s.Require().
					NoError(nc.KVDelete(context.Background(), registryBucket, "agents.web-01"))

				s.Eventually(func() bool {
					return c.count("agents.web-01") == 2 && statusOf(m, "web").Keys == 0 &&
						len(outcomes(m, "web")) == 0
				}, wait, 10*time.Millisecond)
			},
		},
		{
			name: "when a paused reconciler starts, its status has the error of the first stored result that failed",
			validateFunc: func(nc *natsclient.Client) {
				for key, value := range map[string]string{
					"control.web.pause":        `{"paused":true}`,
					"result.web.agents.web-01": `{"key":"agents.web-01","outcome":"done"}`,
					"result.web.agents.web-02": `{"key":"agents.web-02","outcome":"ended","error":"refused"}`,
					"result.web.agents.web-03": `{"key":"agents.web-03","outcome":"error","error":"boom"}`,
				} {
					_, err := nc.KVPut(context.Background(), reconcileBucket, key, []byte(value))
					s.Require().NoError(err)
				}

				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", &calls{},
						reconciler.Watch(reconciler.BucketRegistry, "agents.>")))

				s.Eventually(func() bool {
					st := statusOf(m, "web")

					return st.Paused && st.LastErr == "refused"
				}, wait, 10*time.Millisecond)
			},
		},
		{
			name: "when a key went while no controller ran, the start reconciles it and removes its result",
			validateFunc: func(nc *natsclient.Client) {
				for key, result := range map[string]string{
					"result.web.agents.web-01": `{"key":"agents.web-01","outcome":"done"}`,
					"result.web.agents.web-02": `{"key":"agents.web-02","outcome":"done"}`,
					"result.web.agents.web-03": `not a result`,
				} {
					_, err := nc.KVPut(context.Background(), reconcileBucket, key, []byte(result))
					s.Require().NoError(err)
				}
				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-01",
					[]byte("{}"),
				)
				s.Require().NoError(err)
				c := &calls{}

				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>")))

				s.Eventually(func() bool {
					got := outcomes(m, "web")

					return c.count("agents.web-02") == 1 && len(got) == 1 &&
						got["agents.web-01"] == reconciler.OutcomeDone
				}, wait, 10*time.Millisecond)
			},
		},
		{
			name: "when the mode is each, each controller runs the ticks and the resync",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(
						&s.Suite,
						"web",
						c,
						reconciler.Each(),
						reconciler.Workers(2),
						reconciler.Every(
							20*time.Millisecond,
						),
						reconciler.Resync(30*time.Millisecond),
					))

				s.Eventually(
					func() bool { return c.count(reconciler.Tick) > 2 },
					wait,
					10*time.Millisecond,
				)
				s.Equal("each", statusOf(m, "web").Leader)
			},
		},
		{
			name: "when the mode is each, each controller keeps its own status and results, and get shows each one",
			validateFunc: func(nc *natsclient.Client) {
				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-01",
					[]byte("{}"),
				)
				s.Require().NoError(err)
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", &calls{}, reconciler.Each(),
						reconciler.Watch(reconciler.BucketRegistry, "agents.>")))
				// The second controller cannot send: its reconcile fails.
				failing := reconciler.Define("web", "Does a thing.", run, reconciler.Each(),
					reconciler.Watch(reconciler.BucketRegistry, "agents.>"))
				s.Require().NoError(reconciler.Provide(failing, func() runDeps {
					return runDeps{calls: &calls{}, answer: map[string]error{
						"agents.web-01": errors.New("no account"),
					}}
				}))
				startManager(&s.Suite, nc, reconcileBucket, "controller-02.example.com", failing)

				// A reconcile writes its result before the status that holds
				// its error: wait for both.
				var got reconciler.Details
				s.Eventually(func() bool {
					got, err = m.Get(context.Background(), "web")

					return err == nil && len(got.Status.Hosts) == 2 &&
						len(got.Results) == 2 &&
						got.Status.LastErr != ""
				}, wait, 10*time.Millisecond)
				s.Equal("controller-01", got.Status.Hosts[0].Host)
				s.Equal("controller-02.example.com", got.Status.Hosts[1].Host)
				s.Equal("controller-02.example.com: no account", got.Status.LastErr)
				s.Equal("controller-01", got.Results[0].Host)
				s.Equal(reconciler.OutcomeDone, got.Results[0].Outcome)
				s.Equal("controller-02.example.com", got.Results[1].Host)
				s.Equal(reconciler.OutcomeError, got.Results[1].Outcome)
				keys, err := nc.KVKeys(context.Background(), reconcileBucket, "result.web.>")
				s.Require().NoError(err)
				s.ElementsMatch([]string{
					"result.web.controller-01.agents.web-01",
					"result.web.controller-02_example_com.agents.web-01",
				}, keys)
			},
		},
		{
			name: "when the clock of a controller is ahead, its get still shows each controller of mode each",
			validateFunc: func(nc *natsclient.Client) {
				defer reconciler.ResetNow()
				_, err := nc.KVPut(context.Background(), registryBucket, "agents.err", []byte("{}"))
				s.Require().NoError(err)
				startManager(&s.Suite, nc, reconcileBucket, "ctl-a",
					define(&s.Suite, "web", &calls{}, reconciler.Each(),
						reconciler.Watch(reconciler.BucketRegistry, "agents.>")))
				reconciler.SetNow(func() time.Time { return time.Now().Add(20 * time.Second) })
				ahead, _ := startManager(&s.Suite, nc, reconcileBucket, "ctl-b",
					define(&s.Suite, "web", &calls{}, reconciler.Each(),
						reconciler.Watch(reconciler.BucketRegistry, "agents.>")))
				reconciler.ResetNow()

				// A reconcile writes its result before the status that holds
				// its error, and the error of the get is the first controller's:
				// wait for the status of ctl-a too.
				var got reconciler.Details
				s.Eventually(func() bool {
					got, err = ahead.Get(context.Background(), "web")

					return err == nil && len(got.Status.Hosts) == 2 &&
						len(got.Results) == 2 &&
						got.Status.Hosts[0].LastErr != ""
				}, wait, 10*time.Millisecond)
				s.Equal("ctl-a: boom", got.Status.LastErr)
				s.Equal("ctl-a", got.Results[0].Host)
				s.Equal(reconciler.OutcomeError, got.Results[0].Outcome)
			},
		},
		{
			name: "when the leader stops, another controller takes the lease and runs it",
			validateFunc: func(nc *natsclient.Client) {
				first, second := &calls{}, &calls{}
				_, stop := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					define(&s.Suite, "web", first, reconciler.Every(time.Hour)))
				s.Eventually(
					func() bool { return first.count(reconciler.Tick) == 1 },
					wait,
					10*time.Millisecond,
				)
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-02",
					define(&s.Suite, "web", second, reconciler.Every(time.Hour)))
				s.Never(
					func() bool { return second.count(reconciler.Tick) > 0 },
					150*time.Millisecond,
					10*time.Millisecond,
				)

				stop()

				s.Eventually(func() bool {
					return second.count(reconciler.Tick) == 1 &&
						statusOf(m, "web").Leader == "controller-02"
				}, wait, 10*time.Millisecond)
			},
		},
		{
			name: "when another controller takes the lease, the leader stops its reconciles",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				m, _ := startManager(
					&s.Suite,
					nc,
					reconcileBucket,
					"controller-01",
					define(
						&s.Suite,
						"web",
						c,
						reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
					),
				)
				s.Eventually(
					func() bool { return statusOf(m, "web").Leader == "controller-01" },
					wait,
					10*time.Millisecond,
				)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				go func() {
					for n := 0; ctx.Err() == nil; n++ {
						data := fmt.Appendf(nil,
							`{"holder":"other","host":"controller-09","count":%d}`, n)
						if _, err := nc.KVPut(ctx, reconcileBucket, "lease.web", data); err != nil {
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
				}()
				s.Eventually(
					func() bool { return statusOf(m, "web").Leader == "controller-09" },
					wait,
					10*time.Millisecond,
				)
				time.Sleep(100 * time.Millisecond)

				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-02",
					[]byte("{}"),
				)
				s.Require().NoError(err)

				s.Never(
					func() bool { return c.count("agents.web-02") > 0 },
					200*time.Millisecond,
					10*time.Millisecond,
				)
			},
		},
		{
			name: "when the controller takes the lease and another takes it, each is an event of its timeline",
			validateFunc: func(nc *natsclient.Client) {
				var mu sync.Mutex
				var events []string
				got := func() []string {
					mu.Lock()
					defer mu.Unlock()

					return slices.Clone(events)
				}
				m, err := reconciler.New(reconciler.Config{
					KV: nc, Bucket: reconcileBucket, Host: "controller-01",
					Log: slog.New(slog.DiscardHandler),
					Definitions: []*reconciler.Definition{
						define(&s.Suite, "web", &calls{}, reconciler.Every(time.Hour)),
					},
					Event: func(_ context.Context, event string, message string) {
						mu.Lock()
						defer mu.Unlock()
						events = append(events, event+" "+message)
					},
				})
				s.Require().NoError(err)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				m.Start(ctx)
				s.Eventually(
					func() bool { return slices.Equal(got(), []string{"lease_taken web"}) },
					wait,
					10*time.Millisecond,
				)

				go func() {
					for n := 0; ctx.Err() == nil; n++ {
						data := fmt.Appendf(nil,
							`{"holder":"other","host":"controller-09","count":%d}`, n)
						if _, err := nc.KVPut(ctx, reconcileBucket, "lease.web", data); err != nil {
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
				}()

				s.Eventually(func() bool {
					return slices.Equal(got(), []string{"lease_taken web", "lease_lost web"})
				}, wait, 10*time.Millisecond)
			},
		},
		{
			name: "when the controller loses the lease, the reconciles stop before the event lease_lost",
			validateFunc: func(nc *natsclient.Client) {
				running := make(chan context.Context, 1)
				stopped := make(chan bool, 1)
				m, err := reconciler.New(reconciler.Config{
					KV: nc, Bucket: reconcileBucket, Host: "controller-01",
					Log: slog.New(slog.DiscardHandler),
					Definitions: []*reconciler.Definition{
						reconciler.Define(
							"web",
							"Does a thing.",
							func(ctx context.Context, _ struct{}, _ reconciler.Request) (reconciler.Result, error) {
								running <- ctx
								<-ctx.Done()

								return reconciler.Result{}, nil
							},
							reconciler.Every(time.Hour),
						),
					},
					Event: func(_ context.Context, event string, _ string) {
						if event == "lease_lost" {
							stopped <- (<-running).Err() != nil
						}
					},
				})
				s.Require().NoError(err)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				m.Start(ctx)
				s.Eventually(func() bool { return len(running) == 1 }, wait, 10*time.Millisecond)

				go func() {
					for n := 0; ctx.Err() == nil; n++ {
						data := fmt.Appendf(nil,
							`{"holder":"other","host":"controller-09","count":%d}`, n)
						if _, err := nc.KVPut(ctx, reconcileBucket, "lease.web", data); err != nil {
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
				}()

				select {
				case got := <-stopped:
					s.True(got)
				case <-time.After(wait):
					s.Fail("no event lease_lost")
				}
			},
		},
		{
			name: "when a key waits for its backoff, each tick of Every still runs it",
			validateFunc: func(nc *natsclient.Client) {
				reconciler.SetBackoff(time.Hour, time.Hour)
				var runs atomic.Int32
				startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					reconciler.Define(
						"web",
						"Does a thing.",
						func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
							runs.Add(1)

							return reconciler.Result{}, errors.New("boom")
						},
						reconciler.Each(),
						reconciler.Every(20*time.Millisecond),
					))

				s.Eventually(func() bool { return runs.Load() >= 3 }, wait, 5*time.Millisecond)
			},
		},
		{
			name: "when the handler gives a time and an error, the key runs again after the time, not after a longer backoff",
			validateFunc: func(nc *natsclient.Client) {
				reconciler.SetBackoff(time.Hour, time.Hour)
				var runs atomic.Int32
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					reconciler.Define(
						"web",
						"Does a thing.",
						func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
							runs.Add(1)

							return reconciler.Result{
								RequeueAfter: 20 * time.Millisecond,
							}, errors.New(
								"boom",
							)
						},
						reconciler.Each(),
						reconciler.Once(),
						reconciler.Resync(0),
					))

				s.Eventually(func() bool { return runs.Load() >= 3 }, wait, 5*time.Millisecond)
				s.Eventually(func() bool { return statusOf(m, "web").LastErr != "" },
					wait, 5*time.Millisecond)
			},
		},
		{
			name: "when the handler gives a note, a revision and an error, the result of the key has each",
			validateFunc: func(nc *natsclient.Client) {
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					reconciler.Define(
						"web",
						"Does a thing.",
						func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
							return reconciler.Result{
								Note:     "pending removal",
								Revision: 3,
							}, errors.New(
								"boom",
							)
						},
						reconciler.Once(),
					))

				s.Eventually(func() bool {
					got, err := m.Get(context.Background(), "web")

					return err == nil && len(got.Results) == 1 &&
						got.Results[0].Note == "pending removal" && got.Results[0].Error == "boom" &&
						got.Results[0].Revision == 3
				}, wait, 5*time.Millisecond)
			},
		},
		{
			name: "when a key reconciles more times than the timeline keeps, the timeline has the newest results, also after a new leader",
			validateFunc: func(nc *natsclient.Client) {
				reconciler.SetTimelineKeep(3)
				var runs atomic.Int32
				define := func() *reconciler.Definition {
					return reconciler.Define(
						"web",
						"Does a thing.",
						func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
							n := runs.Add(1)
							if n < 5 {
								return reconciler.Result{
									Note:         strconv.Itoa(int(n)),
									RequeueAfter: time.Millisecond,
								}, nil
							}

							return reconciler.Result{Note: strconv.Itoa(int(n))}, nil
						},
						reconciler.Once(),
						reconciler.Resync(0),
					)
				}
				notes := func(m *reconciler.Manager) []string {
					got, err := m.Timeline(context.Background(), "web")
					s.Require().NoError(err)
					out := make([]string, 0, len(got))
					for _, r := range got {
						out = append(out, r.Note)
					}

					return out
				}
				m, stop := startManager(&s.Suite, nc, reconcileBucket, "controller-01", define())
				s.Eventually(func() bool { return slices.Equal(notes(m), []string{"5", "4", "3"}) },
					wait, 5*time.Millisecond)
				stop()

				// The next leader writes over the oldest result, not over the first slot.
				m, _ = startManager(&s.Suite, nc, reconcileBucket, "controller-02", define())
				s.Eventually(func() bool { return slices.Equal(notes(m), []string{"6", "5", "4"}) },
					wait, 5*time.Millisecond)
			},
		},
		{
			name: "when the source is Once, it runs one time, and again as its handler asks",
			validateFunc: func(nc *natsclient.Client) {
				var runs atomic.Int32
				startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					reconciler.Define(
						"web",
						"Does a thing.",
						func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
							if runs.Add(1) == 1 {
								return reconciler.Result{RequeueAfter: 20 * time.Millisecond}, nil
							}

							return reconciler.Result{}, nil
						},
						reconciler.Each(),
						reconciler.Once(),
						reconciler.Resync(0),
					))

				s.Eventually(func() bool { return runs.Load() == 2 }, wait, 5*time.Millisecond)
				s.Never(
					func() bool { return runs.Load() > 2 },
					100*time.Millisecond,
					5*time.Millisecond,
				)
			},
		},
		{
			name: "when the handler passes its deadline, the status in the bucket has the error while it runs",
			validateFunc: func(nc *natsclient.Client) {
				release := make(chan struct{})
				defer close(release)
				m, _ := startManager(&s.Suite, nc, reconcileBucket, "controller-01",
					reconciler.Define(
						"web",
						"Does a thing.",
						func(context.Context, struct{}, reconciler.Request) (reconciler.Result, error) {
							<-release

							return reconciler.Result{}, nil
						},
						reconciler.Each(),
						reconciler.Every(time.Hour),
						reconciler.Deadline(20*time.Millisecond),
					))

				s.Eventually(func() bool {
					return strings.Contains(
						statusOf(m, "web").LastErr,
						reconciler.ErrDeadline.Error(),
					)
				}, wait, 5*time.Millisecond)
			},
		},
		{
			name: "when a reconciler of NATS watches a bucket, a key that is gone is forgotten with no reconcile bucket",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				_, err := nc.KVPut(
					context.Background(),
					registryBucket,
					"agents.web-01",
					[]byte("{}"),
				)
				s.Require().NoError(err)
				_, err = nc.KVPut(context.Background(), registryBucket, "gone", []byte("{}"))
				s.Require().NoError(err)
				m, err := reconciler.New(reconciler.Config{
					Process: reconciler.ProcessNATS,
					KV:      nc,
					Buckets: map[reconciler.Bucket]string{
						reconciler.BucketRegistry: registryBucket,
					},
					Definitions: []*reconciler.Definition{
						define(&s.Suite, "web", c, reconciler.InNATS(), reconciler.Each(),
							reconciler.Watch(reconciler.BucketRegistry, ">"),
							reconciler.Resync(20*time.Millisecond)),
					},
				})
				s.Require().NoError(err)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				m.Start(ctx)

				s.Eventually(func() bool {
					return c.count("agents.web-01") >= 3 && c.count("gone") == 1
				}, wait, 5*time.Millisecond)
				keys, err := nc.KVKeys(context.Background(), reconcileBucket)
				s.Require().NoError(err)
				s.Empty(keys)
			},
		},
		{
			name: "when the buckets do not open, the reconciler still runs and logs each failure",
			validateFunc: func(nc *natsclient.Client) {
				c := &calls{}
				m, err := reconciler.New(reconciler.Config{
					KV:      nc,
					Bucket:  "nosuch",
					Host:    "controller-01",
					Buckets: map[reconciler.Bucket]string{reconciler.BucketRegistry: "nosuch"},
					Definitions: []*reconciler.Definition{
						define(
							&s.Suite,
							"web",
							c,
							reconciler.Each(),
							reconciler.Every(
								time.Hour,
							),
							reconciler.Watch(reconciler.BucketRegistry, "agents.>"),
						),
					},
				})
				s.Require().NoError(err)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				m.Start(ctx)

				s.Eventually(
					func() bool { return c.count(reconciler.Tick) == 1 },
					wait,
					10*time.Millisecond,
				)
				time.Sleep(100 * time.Millisecond)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(startNATS(s.T()))
		})
	}
}

func TestManagerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ManagerPublicTestSuite))
}

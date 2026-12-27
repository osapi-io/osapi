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

package pendingconfirm_test

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/pendingconfirm"
	"github.com/osapi-io/osapi/internal/reconcilers/pendingconfirm/mocks"
)

// settles are the markers that the reconciler settled, in order.
type settles struct {
	mu   sync.Mutex
	keys []string
}

func (st *settles) add(
	key string,
) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.keys = append(st.keys, key)
}

func (st *settles) all() []string {
	st.mu.Lock()
	defer st.mu.Unlock()

	return append([]string(nil), st.keys...)
}

type PendingConfirmPublicTestSuite struct {
	suite.Suite
}

// startNATS runs a NATS server with the jobs bucket and the reconcile
// bucket, and is a client of it.
func (s *PendingConfirmPublicTestSuite) startNATS() *natsclient.Client {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	port := l.Addr().(*net.TCPAddr).Port
	s.Require().NoError(l.Close())
	ns, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: port, JetStream: true, StoreDir: s.T().TempDir(),
	})
	s.Require().NoError(err)
	ns.Start()
	s.T().Cleanup(ns.Shutdown)
	s.Require().True(ns.ReadyForConnections(5 * time.Second))
	nc := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{fmt.Sprintf("nats://127.0.0.1:%d", port)},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth}, Name: "test",
	})
	s.Require().NoError(nc.Connect(context.Background()))
	s.T().Cleanup(nc.Close)
	for _, b := range []string{"jobs", "reconcile"} {
		s.Require().NoError(nc.KVCreateOrUpdate(context.Background(), jetstream.KeyValueConfig{
			Bucket: b, Storage: jetstream.MemoryStorage,
		}))
	}

	return nc
}

func (s *PendingConfirmPublicTestSuite) TestReconciler() {
	tests := []struct {
		name string
		// before are the keys of the jobs bucket before the controller
		// leads, and after the keys that it writes when it leads.
		before []string
		after  []string
		// slow is a marker whose settle waits, as the confirm to a host
		// that the change cut off waits for the job timeout.
		slow         string
		validateFunc func(st *settles)
	}{
		{
			name:   "when a new leader starts, it settles each marker that the jobs bucket has",
			before: []string{"pending.job-1.web-1", "pending.job-2.web-2"},
			validateFunc: func(st *settles) {
				s.Eventually(
					func() bool { return len(st.all()) == 2 },
					5*time.Second,
					10*time.Millisecond,
				)
				s.ElementsMatch([]string{"pending.job-1.web-1", "pending.job-2.web-2"}, st.all())
			},
		},
		{
			name:   "when an agent writes a marker, the leader settles it, and no result of a job",
			before: []string{"responses.job-3.web-1.1", "jobs.job-3"},
			after:  []string{"pending.job-3.web-1", "responses.job-3.web-1.2"},
			validateFunc: func(st *settles) {
				s.Eventually(
					func() bool { return len(st.all()) == 1 },
					5*time.Second,
					10*time.Millisecond,
				)
				s.Never(
					func() bool { return len(st.all()) > 1 },
					200*time.Millisecond,
					10*time.Millisecond,
				)
				s.Equal([]string{"pending.job-3.web-1"}, st.all())
			},
		},
		{
			name:   "when the confirm to a host that the change cut off waits, the other hosts are settled",
			before: []string{"pending.job-4.cut-off", "pending.job-4.web-1", "pending.job-4.web-2"},
			slow:   "pending.job-4.cut-off",
			validateFunc: func(st *settles) {
				s.Eventually(
					func() bool { return len(st.all()) == 2 },
					5*time.Second,
					10*time.Millisecond,
				)
				s.ElementsMatch([]string{"pending.job-4.web-1", "pending.job-4.web-2"}, st.all())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			nc := s.startNATS()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			for _, k := range tc.before {
				_, err := nc.KVPut(ctx, "jobs", k, []byte("{}"))
				s.Require().NoError(err)
			}
			st := &settles{}
			jobs := mocks.NewMockSettler(gomock.NewController(s.T()))
			jobs.EXPECT().SettlePending(gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, key string) (time.Duration, error) {
					if key == tc.slow {
						<-ctx.Done()

						return 0, ctx.Err()
					}
					st.add(key)

					return 0, nil
				}).AnyTimes()
			s.Require().NoError(reconciler.Provide(
				reconciler.Lookup(pendingconfirm.Reconciler.Name()),
				func() pendingconfirm.Deps { return pendingconfirm.Deps{Jobs: jobs} },
			))
			m, err := reconciler.New(reconciler.Config{
				KV:     nc,
				Bucket: "reconcile",
				Host:   "controller-01",
				Buckets: map[reconciler.Bucket]string{
					reconciler.BucketJobs: "jobs",
				},
				Definitions: []*reconciler.Definition{
					reconciler.Lookup(pendingconfirm.Reconciler.Name()),
				},
			})
			s.Require().NoError(err)
			m.Start(ctx)
			for _, k := range tc.after {
				_, err := nc.KVPut(ctx, "jobs", k, []byte("{}"))
				s.Require().NoError(err)
			}

			tc.validateFunc(st)
		})
	}
}

func TestPendingConfirmPublicTestSuite(t *testing.T) {
	suite.Run(t, new(PendingConfirmPublicTestSuite))
}

// Copyright (c) 2027 John Dewey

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

package jobevict_test

import (
	"context"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/jobevict"
	"github.com/osapi-io/osapi/internal/reconcilers/jobevict/mocks"
)

// reconcileBucket is the reconcile bucket of the NATS server of the test.
const reconcileBucket = "reconcile"

// wait is how long the test waits for a reconciler of a controller.
const wait = 5 * time.Second

// JobevictPublicTestSuite runs the job-evict reconciler in two controllers
// on one reconcile bucket.
type JobevictPublicTestSuite struct {
	suite.Suite

	nc *natsclient.Client
	// removals counts the removals of the two controllers.
	removals atomic.Int32
}

func TestJobevictPublicTestSuite(t *testing.T) {
	suite.Run(t, new(JobevictPublicTestSuite))
}

func (s *JobevictPublicTestSuite) SetupTest() {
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
	s.Require().True(ns.ReadyForConnections(wait))

	s.nc = natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{ns.ClientURL()},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth}, Name: "test",
	})
	s.Require().NoError(s.nc.Connect(context.Background()))
	s.T().Cleanup(s.nc.Close)
	s.Require().NoError(s.nc.KVCreateOrUpdate(context.Background(),
		jetstream.KeyValueConfig{Bucket: reconcileBucket, Storage: jetstream.MemoryStorage}))

	ctx, cancel := context.WithCancel(context.Background())
	s.T().Cleanup(cancel)
	for _, host := range []string{"controller-a", "controller-b"} {
		// A removal of a controller removes nothing with no marker, and
		// deletes the marker, as the job client does.
		jobs := mocks.NewMockEvictor(gomock.NewController(s.T()))
		jobs.EXPECT().EvictFull(gomock.Any(), bus.JobStoreFullKey).
			DoAndReturn(func(ctx context.Context, key string) (int, error) {
				if _, err := s.nc.KVGet(ctx, reconcileBucket, key); err != nil {
					return 0, nil
				}
				s.removals.Add(1)

				return 1, s.nc.KVDelete(ctx, reconcileBucket, key)
			}).
			AnyTimes()
		s.Require().NoError(reconciler.Provide(reconciler.Lookup(jobevict.Reconciler.Name()),
			func() jobevict.Deps { return jobevict.Deps{Jobs: jobs} }))
		m, err := reconciler.New(reconciler.Config{
			KV:          s.nc,
			Bucket:      reconcileBucket,
			Buckets:     map[reconciler.Bucket]string{reconciler.BucketReconcile: reconcileBucket},
			Host:        host,
			Definitions: []*reconciler.Definition{reconciler.Lookup(jobevict.Reconciler.Name())},
		})
		s.Require().NoError(err)
		m.Start(ctx)
	}
}

func (s *JobevictPublicTestSuite) TestTwoControllers() {
	tests := []struct {
		name string
		// markers is how many times a write finds the store full.
		markers int
		// validateFunc gets the count of the removals of the two controllers.
		validateFunc func(removals int32)
	}{
		{
			name:    "when a write finds the store full, one of the two controllers removes jobs",
			markers: 1,
			validateFunc: func(removals int32) {
				s.Equal(int32(1), removals)
			},
		},
		{
			name:    "when writes find the store full two times, each marker is one removal",
			markers: 2,
			validateFunc: func(removals int32) {
				s.Equal(int32(2), removals)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.removals.Store(0)
			for range tc.markers {
				_, err := s.nc.KVCreate(context.Background(), reconcileBucket,
					bus.JobStoreFullKey, []byte("jobs"))
				s.Require().NoError(err)
				s.Eventually(func() bool {
					_, err := s.nc.KVGet(context.Background(), reconcileBucket, bus.JobStoreFullKey)

					return err != nil
				}, wait, 10*time.Millisecond)
			}
			// The controller that does not hold the lease runs nothing.
			time.Sleep(200 * time.Millisecond)
			tc.validateFunc(s.removals.Load())
		})
	}
}

func (s *JobevictPublicTestSuite) TestReconciler() {
	tests := []struct {
		name         string
		validateFunc func(*reconciler.Definition)
	}{
		{
			name: "it runs in the leader with one worker, and watches the marker of a full store",
			validateFunc: func(d *reconciler.Definition) {
				s.Equal(reconciler.ModeLeader, d.Mode)
				s.Equal(1, d.Workers)
				s.Require().Len(d.Sources, 1)
				s.Equal(reconciler.BucketReconcile, d.Sources[0].Bucket)
				s.Equal(bus.JobStoreFullKey, d.Sources[0].Pattern)
				s.Equal([]string{"job.evict"}, d.Audits)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(reconciler.Lookup(jobevict.Reconciler.Name()))
		})
	}
}

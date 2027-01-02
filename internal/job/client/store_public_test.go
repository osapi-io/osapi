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
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
// IN THE SOFTWARE.

package client_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
)

type StorePublicTestSuite struct {
	suite.Suite

	mockCtrl *gomock.Controller
	nc       *jobmocks.MockNATSClient
	purger   *jobmocks.MockStorePurger
}

func TestStorePublicTestSuite(t *testing.T) {
	suite.Run(t, new(StorePublicTestSuite))
}

func (s *StorePublicTestSuite) SetupSubTest() {
	client.SetIndexIdle(10 * time.Millisecond)
	s.mockCtrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.mockCtrl)
	s.purger = jobmocks.NewMockStorePurger(s.mockCtrl)
}

func (s *StorePublicTestSuite) TearDownSubTest() {
	client.ResetIndexIdle()
	s.mockCtrl.Finish()
}

// errFull is the error that NATS gives for a write past a bucket's
// max_bytes.
var errFull = &jetstream.APIError{
	Code:        503,
	ErrorCode:   10077,
	Description: "maximum bytes exceeded",
}

// jobKey matches the put of a job's record, not of its status events.
var jobKey = gomock.Cond(func(key string) bool { return strings.HasPrefix(key, "jobs.") })

// bucket is the store of the tests, oldest first: a job that an agent runs
// now, a finished job, a job no agent has answered, and a newer failed one.
// A third of four jobs is one job, and the job that runs stays.
func (s *StorePublicTestSuite) bucket() {
	watchStore(s.mockCtrl, s.nc, 0,
		[]stored{
			{key: "jobs.running", value: `{"id":"running"}`},
			{key: "jobs.old", value: `{"id":"old"}`},
			{key: "jobs.pending", value: `{"id":"pending"}`},
			{key: "jobs.new", value: `{"id":"new"}`},
		},
		[]stored{
			{key: "status.running.started.web-01.0", value: `{}`},
			{key: "status.old.completed.web-01.1", value: `{}`},
			{key: "status.new.failed.web-01.2", value: `{}`},
		})
}

func (s *StorePublicTestSuite) newClient(
	purger client.StorePurger,
) *client.Client {
	c, err := newTrusted(s.nc, &client.Options{
		Timeout:      time.Second,
		JobsBucket:   "jobs",
		ConfigBucket: "reconcile",
		StreamName:   "JOBS",
		Purger:       purger,
	})
	s.Require().NoError(err)

	return c
}

// marker is the marker of a full job store in the reconcile bucket.
const marker = "job-store-full"

// askRoom expects the create of the marker, with err, and a watch of it that
// gives entries: the marker, and its delete when the value is empty.
func (s *StorePublicTestSuite) askRoom(
	err error,
	entries ...stored,
) {
	s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", marker, []byte("jobs")).
		Return(uint64(1), err)
	s.nc.EXPECT().KVWatch(gomock.Any(), "reconcile", marker).
		Return(feed(s.mockCtrl, entries), nil)
}

// purged expects the purge of the record, the status events and the
// responses of the job id.
func (s *StorePublicTestSuite) purged(
	id string,
) []any {
	calls := make([]any, 0, 3)
	for _, subject := range []string{
		"$KV.jobs.status." + id + ".>", "$KV.jobs.responses." + id + ".>", "$KV.jobs.jobs." + id,
	} {
		calls = append(calls, s.purger.EXPECT().
			StreamPurgeSubject(gomock.Any(), "KV_jobs", subject).
			Return(nil))
	}

	return calls
}

func (s *StorePublicTestSuite) TestPutJob() {
	tests := []struct {
		name       string
		noPurger   bool
		setupMocks func()
		// validateFunc gets the error of the write.
		validateFunc func(err error)
	}{
		{
			name:     "with no purger a full store is ErrStoreFull",
			noPurger: true,
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "maximum bytes exceeded")
				s.ErrorIs(err, job.ErrStoreFull)
			},
		},
		{
			name: "a full store asks for room with the marker, and writes again when the marker goes",
			setupMocks: func() {
				gomock.InOrder(
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errFull),
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(3), nil),
				)
				s.askRoom(nil, stored{key: marker, value: "jobs"}, stored{key: marker})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "a marker that is there is a removal that a different write asked for, " +
				"so the write waits for it and makes none",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull)
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(3), nil)
				s.askRoom(jetstream.ErrKeyExists, stored{key: marker})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "a marker that cannot be made is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", marker, gomock.Any()).
					Return(uint64(0), errors.New("nats down"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "ask for room: nats down")
				s.ErrorIs(err, job.ErrStoreFull)
			},
		},
		{
			name: "a watch of the marker that does not start is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", marker, gomock.Any()).
					Return(uint64(1), nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "reconcile", marker).
					Return(nil, errors.New("watch refused"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "wait for room: watch refused")
				s.ErrorIs(err, job.ErrStoreFull)
			},
		},
		{
			name: "a watch of the marker that ends is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull)
				s.nc.EXPECT().KVCreate(gomock.Any(), "reconcile", marker, gomock.Any()).
					Return(uint64(1), nil)
				ended := make(chan jetstream.KeyValueEntry)
				close(ended)
				s.nc.EXPECT().KVWatch(gomock.Any(), "reconcile", marker).Return(ended, nil)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "wait for room: the watch ended")
				s.ErrorIs(err, job.ErrStoreFull)
			},
		},
		{
			name: "a marker that no controller deletes in the timeout of the client is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull)
				s.askRoom(nil, stored{key: marker, value: "jobs"})
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "no controller removed jobs in 1s: context deadline exceeded")
				s.ErrorIs(err, job.ErrStoreFull)
			},
		},
		{
			name: "a store still full after the removal is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull).
					Times(2)
				s.askRoom(nil, stored{key: marker})
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "maximum bytes exceeded")
				s.ErrorIs(err, job.ErrStoreFull)
			},
		},
		{
			name: "a write that fails for another reason after the removal is that error",
			setupMocks: func() {
				gomock.InOrder(
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errFull),
					s.nc.EXPECT().KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errors.New("nats down")),
				)
				s.askRoom(nil, stored{key: marker})
			},
			validateFunc: func(err error) {
				s.EqualError(err, "nats down")
				s.NotErrorIs(err, job.ErrStoreFull)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var purger client.StorePurger = s.purger
			if tt.noPurger {
				purger = nil
			}
			c := s.newClient(purger)
			tt.setupMocks()

			_, err := client.ExportPutJob(context.Background(), c, "jobs.new-job", []byte("{}"))

			tt.validateFunc(err)
		})
	}
}

func (s *StorePublicTestSuite) TestEvictFull() {
	tests := []struct {
		name     string
		noPurger bool
		// readErr is the read of the marker: jetstream.ErrKeyNotFound is a
		// marker that the reconcile bucket does not have.
		readErr    error
		setupMocks func()
		// deleted is whether the marker is deleted, with deleteErr.
		deleted   bool
		deleteErr error
		// validateFunc gets how many jobs the removal removed, and its error.
		validateFunc func(n int, err error)
	}{
		{
			name:    "with no marker it removes nothing",
			readErr: jetstream.ErrKeyNotFound,
			validateFunc: func(n int, err error) {
				s.Equal(0, n)
				s.NoError(err)
			},
		},
		{
			name:     "with no purger it removes nothing",
			noPurger: true,
			validateFunc: func(n int, err error) {
				s.Equal(0, n)
				s.EqualError(err, "the job client removes no job: it has no purger")
			},
		},
		{
			name: "removes the oldest finished job and deletes the marker",
			setupMocks: func() {
				s.bucket()
				gomock.InOrder(s.purged("old")...)
			},
			deleted: true,
			validateFunc: func(n int, err error) {
				s.Equal(1, n)
				s.NoError(err)
			},
		},
		{
			name: "a read that found no item is a finished job, which it removes",
			setupMocks: func() {
				watchStore(s.mockCtrl, s.nc, 0,
					[]stored{
						{key: "jobs.running", value: `{"id":"running"}`},
						{key: "jobs.nf", value: `{"id":"nf"}`},
						{key: "jobs.pending", value: `{"id":"pending"}`},
						{key: "jobs.new", value: `{"id":"new"}`},
					},
					[]stored{
						{key: "status.running.started.web-01.0", value: `{}`},
						{key: "status.nf.not_found.web-01.1", value: `{}`},
					})
				gomock.InOrder(s.purged("nf")...)
			},
			deleted: true,
			validateFunc: func(n int, err error) {
				s.Equal(1, n)
				s.NoError(err)
			},
		},
		{
			name: "a finished job with a status event in the timeout stays, so a host " +
				"that has not acknowledged it can read it",
			setupMocks: func() {
				now := strconv.FormatInt(time.Now().UnixNano(), 10)
				watchStore(s.mockCtrl, s.nc, 0,
					[]stored{
						{key: "jobs.broadcast", value: `{"id":"broadcast"}`},
						{key: "jobs.old", value: `{"id":"old"}`},
					},
					[]stored{
						{key: "status.broadcast.completed.web-01." + now, value: `{}`},
						{key: "status.old.completed.web-01.1", value: `{}`},
						{key: "status.old.bad.web-01.soon", value: `{}`},
					})
				gomock.InOrder(s.purged("old")...)
			},
			deleted: true,
			validateFunc: func(n int, err error) {
				s.Equal(1, n)
				s.NoError(err)
			},
		},
		{
			// The watch gives the event that finished the job after the
			// index read the store. Before, the removal read the index at
			// once, found no finished job, and the store was full.
			name: "an index that lags the store waits for the newest event, and removes " +
				"the job that it finished",
			setupMocks: func() {
				watchStore(s.mockCtrl, s.nc, 0,
					[]stored{{key: "jobs.old", value: `{"id":"old"}`}},
					[]stored{
						{key: "status.old.started.web-01.0", value: `{}`},
						{key: "status.old.completed.web-01.1", value: `{}`, late: true},
					})
				gomock.InOrder(s.purged("old")...)
			},
			deleted: true,
			validateFunc: func(n int, err error) {
				s.Equal(1, n)
				s.NoError(err)
			},
		},
		{
			name: "a store of jobs that are not finished removes nothing, and deletes " +
				"the marker, so the write fails at once",
			setupMocks: func() {
				watchStore(s.mockCtrl, s.nc, 0,
					[]stored{{key: "jobs.pending", value: `{"id":"pending"}`}}, nil)
			},
			deleted: true,
			validateFunc: func(n int, err error) {
				s.Equal(0, n)
				s.NoError(err)
			},
		},
		{
			name: "an index that does not get the newest event in the timeout of the " +
				"client keeps the marker",
			setupMocks: func() {
				// The store has an event that the watch never gives.
				s.nc.EXPECT().
					StreamLastMsg(gomock.Any(), "KV_jobs", "$KV.jobs.status.>").
					Return(&jetstream.RawStreamMsg{Sequence: 9}, nil)
				s.bucket()
			},
			validateFunc: func(n int, err error) {
				s.Equal(0, n)
				s.EqualError(
					err,
					"list the jobs to remove: wait for the index of the jobs: context deadline exceeded",
				)
			},
		},
		{
			name: "a read of the newest entry of the store that fails keeps the marker",
			setupMocks: func() {
				s.nc.EXPECT().
					StreamLastMsg(gomock.Any(), "KV_jobs", "$KV.jobs.jobs.>").
					Return(nil, errors.New("read refused"))
				s.bucket()
			},
			validateFunc: func(n int, err error) {
				s.Equal(0, n)
				s.EqualError(
					err,
					"list the jobs to remove: read the newest entry of the job store: read refused",
				)
			},
		},
		{
			name: "a watch that ends before the index gets the newest entry keeps the marker",
			setupMocks: func() {
				records := make(chan jetstream.KeyValueEntry)
				close(records)
				s.nc.EXPECT().StreamInfo(gomock.Any(), "KV_jobs").
					Return(&jetstream.StreamInfo{}, nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "jobs.>").Return(records, nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "status.>").
					Return(feed(s.mockCtrl, nil), nil)
				s.nc.EXPECT().StreamLastMsg(gomock.Any(), "KV_jobs", gomock.Any()).
					Return(&jetstream.RawStreamMsg{Sequence: 1}, nil).
					AnyTimes()
			},
			validateFunc: func(n int, err error) {
				s.Equal(0, n)
				s.EqualError(err, "list the jobs to remove: the watch of the job store ended")
			},
		},
		{
			name: "an index that does not read keeps the marker",
			setupMocks: func() {
				s.nc.EXPECT().
					StreamInfo(gomock.Any(), "KV_jobs").
					Return(nil, errors.New("keys down"))
			},
			validateFunc: func(n int, err error) {
				s.Equal(0, n)
				s.EqualError(
					err,
					"list the jobs to remove: read the config of the job store: keys down",
				)
			},
		},
		{
			name: "a purge that fails keeps the marker",
			setupMocks: func() {
				s.bucket()
				s.purger.EXPECT().StreamPurgeSubject(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("purge refused"))
			},
			validateFunc: func(n int, err error) {
				s.Equal(0, n)
				s.EqualError(err, "remove job old: purge refused")
			},
		},
		{
			name: "a marker that cannot be deleted is an error, after the removal",
			setupMocks: func() {
				s.bucket()
				gomock.InOrder(s.purged("old")...)
			},
			deleted:   true,
			deleteErr: errors.New("nats down"),
			validateFunc: func(n int, err error) {
				s.Equal(1, n)
				s.EqualError(err, "delete the marker of a full job store: nats down")
			},
		},
		{
			name:    "a marker that cannot be read is an error",
			readErr: errors.New("nats down"),
			validateFunc: func(n int, err error) {
				s.Zero(n)
				s.EqualError(err, "read the marker of a full job store: nats down")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var purger client.StorePurger = s.purger
			if tt.noPurger {
				purger = nil
			}
			c := s.newClient(purger)
			s.nc.EXPECT().KVGet(gomock.Any(), "reconcile", marker).
				Return(jobmocks.NewMockKeyValueEntry(s.mockCtrl), tt.readErr)
			if tt.setupMocks != nil {
				tt.setupMocks()
			}
			if tt.deleted {
				s.nc.EXPECT().KVDelete(gomock.Any(), "reconcile", marker).Return(tt.deleteErr)
			}

			n, err := c.EvictFull(context.Background(), marker)

			tt.validateFunc(n, err)
		})
	}
}

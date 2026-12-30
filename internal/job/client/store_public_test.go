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
		Timeout:    time.Second,
		JobsBucket: "jobs",
		StreamName: "JOBS",
		Purger:     purger,
	})
	s.Require().NoError(err)

	return c
}

func (s *StorePublicTestSuite) TestPutJob() {
	tests := []struct {
		name       string
		noPurger   bool
		setupMocks func()
		wantErr    string
	}{
		{
			name:     "with no purger a full store is ErrStoreFull",
			noPurger: true,
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull)
			},
			wantErr: "maximum bytes exceeded",
		},
		{
			name: "a write that another write made room for removes nothing",
			setupMocks: func() {
				gomock.InOrder(
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errFull),
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(1), nil),
				)
			},
		},
		{
			name: "removes the oldest finished job and writes again",
			setupMocks: func() {
				s.bucket()
				gomock.InOrder(
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errFull),
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errFull),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.status.old.>").
						Return(nil),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.responses.old.>").
						Return(nil),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.jobs.old").
						Return(nil),
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(3), nil),
				)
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
				gomock.InOrder(
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errFull).
						Times(2),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.status.nf.>").
						Return(nil),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.responses.nf.>").
						Return(nil),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.jobs.nf").
						Return(nil),
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(3), nil),
				)
			},
		},
		{
			name: "a finished job with a status event in the timeout stays, so a host that has not acknowledged it can read it",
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
				gomock.InOrder(
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errFull).
						Times(2),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.status.old.>").
						Return(nil),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.responses.old.>").
						Return(nil),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.jobs.old").
						Return(nil),
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(3), nil),
				)
			},
		},
		{
			// The watch gives the event that finished the job after the
			// index read the store. Before, the removal read the index at
			// once, found no finished job, and the store was full.
			name: "an index that lags the store waits for the newest event, and removes the job that it finished",
			setupMocks: func() {
				watchStore(s.mockCtrl, s.nc, 0,
					[]stored{{key: "jobs.old", value: `{"id":"old"}`}},
					[]stored{
						{key: "status.old.started.web-01.0", value: `{}`},
						{key: "status.old.completed.web-01.1", value: `{}`, late: true},
					})
				gomock.InOrder(
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errFull).
						Times(2),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.status.old.>").
						Return(nil),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.responses.old.>").
						Return(nil),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), "KV_jobs", "$KV.jobs.jobs.old").
						Return(nil),
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(3), nil),
				)
			},
		},
		{
			name: "an index that does not get the newest event in the timeout of the client is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull).
					Times(2)
				// The store has an event that the watch never gives.
				s.nc.EXPECT().
					StreamLastMsg(gomock.Any(), "KV_jobs", "$KV.jobs.status.>").
					Return(&jetstream.RawStreamMsg{Sequence: 9}, nil)
				s.bucket()
			},
			wantErr: "wait for the index of the jobs: context deadline exceeded",
		},
		{
			name: "a read of the newest entry of the store that fails is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull).
					Times(2)
				s.nc.EXPECT().
					StreamLastMsg(gomock.Any(), "KV_jobs", "$KV.jobs.jobs.>").
					Return(nil, errors.New("read refused"))
				s.bucket()
			},
			wantErr: "list the jobs to remove: read the newest entry of the job store: read refused",
		},
		{
			name: "a watch that ends before the index gets the newest entry is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull).
					Times(2)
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
			wantErr: "list the jobs to remove: the watch of the job store ended",
		},
		{
			name: "a store of jobs that are not finished is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errors.New("nats: maximum bytes exceeded")).Times(2)
				watchStore(s.mockCtrl, s.nc, 0,
					[]stored{{key: "jobs.pending", value: `{"id":"pending"}`}}, nil)
			},
			wantErr: "no finished job to remove",
		},
		{
			name: "an index that does not read is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull).
					Times(2)
				s.nc.EXPECT().
					StreamInfo(gomock.Any(), "KV_jobs").
					Return(nil, errors.New("keys down"))
			},
			wantErr: "list the jobs to remove: read the config of the job store: keys down",
		},
		{
			name: "a purge that fails is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull).
					Times(2)
				s.bucket()
				s.purger.EXPECT().StreamPurgeSubject(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("purge refused"))
			},
			wantErr: "remove job old: purge refused",
		},
		{
			name: "a store still full after the removal is ErrStoreFull",
			setupMocks: func() {
				s.nc.EXPECT().
					KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
					Return(uint64(0), errFull).
					Times(3)
				s.bucket()
				s.purger.EXPECT().
					StreamPurgeSubject(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(3)
			},
			wantErr: "maximum bytes exceeded",
		},
		{
			name: "a write that fails for another reason after the removal is that error",
			setupMocks: func() {
				s.bucket()
				gomock.InOrder(
					s.nc.EXPECT().
						KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errFull).
						Times(2),
					s.purger.EXPECT().
						StreamPurgeSubject(gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil).
						Times(3),
					s.nc.EXPECT().KVPut(gomock.Any(), "jobs", jobKey, gomock.Any()).
						Return(uint64(0), errors.New("nats down")),
				)
			},
			wantErr: "nats down",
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

			if tt.wantErr == "" {
				s.NoError(err)

				return
			}
			s.ErrorContains(err, tt.wantErr)
			if tt.wantErr != "nats down" {
				s.ErrorIs(err, job.ErrStoreFull)
			} else {
				s.NotErrorIs(err, job.ErrStoreFull)
			}
		})
	}
}

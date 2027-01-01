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
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// stored is an entry of a watch of the job store: value at key, or a
// delete of key when value is "". at is when the store wrote it; the zero
// time is now. A late entry comes after the others, and the watch gives it
// some time after them, as a watch that lags the store does.
type stored struct {
	key   string
	value string
	at    time.Time
	late  bool
}

// watchStore makes nc give the job store "jobs", with the TTL ttl, to the
// watches of the index: each record, then each event. The revision of a
// record is its place in records, so the last record is the newest job.
func watchStore(
	ctrl *gomock.Controller,
	nc *jobmocks.MockNATSClient,
	ttl time.Duration,
	records []stored,
	events []stored,
) {
	nc.EXPECT().StreamInfo(gomock.Any(), "KV_jobs").
		Return(&jetstream.StreamInfo{Config: jetstream.StreamConfig{MaxAge: ttl}}, nil)
	nc.EXPECT().KVWatch(gomock.Any(), "jobs", "jobs.>").Return(feed(ctrl, records), nil)
	nc.EXPECT().KVWatch(gomock.Any(), "jobs", "status.>").Return(feed(ctrl, events), nil)
	// The newest entry of each watch is the last of its entries.
	for pattern, entries := range map[string][]stored{"jobs.>": records, "status.>": events} {
		last := nc.EXPECT().StreamLastMsg(gomock.Any(), "KV_jobs", "$KV.jobs."+pattern).AnyTimes()
		if len(entries) == 0 {
			last.Return(nil, jetstream.ErrMsgNotFound)
		} else {
			last.Return(&jetstream.RawStreamMsg{Sequence: uint64(len(entries))}, nil)
		}
	}
}

// feed is a watch that sends each of entries, with the count of the
// entries after it that are not late as its delta, and stays open. It
// sends the late entries 50 milliseconds after the others.
func feed(
	ctrl *gomock.Controller,
	entries []stored,
) <-chan jetstream.KeyValueEntry {
	ch := make(chan jetstream.KeyValueEntry, len(entries))
	var late []jetstream.KeyValueEntry
	early := len(entries)
	for i, e := range entries {
		if e.late {
			early = min(early, i)
		}
	}
	for i, e := range entries {
		op, at := jetstream.KeyValuePut, e.at
		if e.value == "" {
			op = jetstream.KeyValueDelete
		}
		if at.IsZero() {
			at = time.Now()
		}
		m := jobmocks.NewMockKeyValueEntry(ctrl)
		m.EXPECT().Key().Return(e.key).AnyTimes()
		m.EXPECT().Value().Return([]byte(e.value)).AnyTimes()
		m.EXPECT().Operation().Return(op).AnyTimes()
		m.EXPECT().Revision().Return(uint64(i + 1)).AnyTimes()
		m.EXPECT().Created().Return(at).AnyTimes()
		m.EXPECT().Delta().Return(uint64(max(early-1-i, 0))).AnyTimes()
		if i < early {
			ch <- m
		} else {
			late = append(late, m)
		}
	}
	time.AfterFunc(50*time.Millisecond, func() {
		for _, m := range late {
			ch <- m
		}
	})

	return ch
}

// readRecord makes nc give value as the record of the job id to one read.
func readRecord(
	ctrl *gomock.Controller,
	nc *jobmocks.MockNATSClient,
	id string,
	value string,
) {
	e := jobmocks.NewMockKeyValueEntry(ctrl)
	e.EXPECT().Value().Return([]byte(value)).AnyTimes()
	nc.EXPECT().KVGet(gomock.Any(), "jobs", "jobs."+id).Return(e, nil)
}

type IndexPublicTestSuite struct {
	suite.Suite

	mockCtrl *gomock.Controller
	nc       *jobmocks.MockNATSClient
	ctx      context.Context
	// staleRecords and staleEvents are the watches of the records and of
	// the events that a start of the index left open after the other watch
	// of the start ended.
	staleRecords, staleEvents chan jetstream.KeyValueEntry
}

// staleEntry is a put of value at key, which a stale watch sends.
func (s *IndexPublicTestSuite) staleEntry(
	key string,
	value string,
) jetstream.KeyValueEntry {
	m := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
	m.EXPECT().Key().Return(key).AnyTimes()
	m.EXPECT().Value().Return([]byte(value)).AnyTimes()
	m.EXPECT().Operation().Return(jetstream.KeyValuePut).AnyTimes()
	m.EXPECT().Revision().Return(uint64(1)).AnyTimes()
	m.EXPECT().Created().Return(time.Now()).AnyTimes()
	m.EXPECT().Delta().Return(uint64(0)).AnyTimes()

	return m
}

func TestIndexPublicTestSuite(t *testing.T) {
	suite.Run(t, new(IndexPublicTestSuite))
}

func (s *IndexPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.nc = jobmocks.NewMockNATSClient(s.mockCtrl)
	s.ctx = context.Background()
	s.staleRecords = make(chan jetstream.KeyValueEntry)
	s.staleEvents = make(chan jetstream.KeyValueEntry)
}

func (s *IndexPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *IndexPublicTestSuite) SetupSubTest() {
	client.SetIndexIdle(10 * time.Millisecond)
}

func (s *IndexPublicTestSuite) TearDownSubTest() {
	client.ResetIndexIdle()
}

func (s *IndexPublicTestSuite) newClient() *client.Client {
	c, err := newTrusted(s.nc, &client.Options{JobsBucket: "jobs", StreamName: "JOBS"})
	s.Require().NoError(err)

	return c
}

func (s *IndexPublicTestSuite) TestFollowJobs() {
	errNATS := errors.New("nats down")
	tests := []struct {
		name         string
		setupMocks   func()
		follows      int
		validateFunc func(c *client.Client, err error)
	}{
		{
			name: "when the watches run, a second follow starts nothing",
			setupMocks: func() {
				watchStore(s.mockCtrl, s.nc, time.Hour, nil, nil)
			},
			follows: 2,
			validateFunc: func(_ *client.Client, err error) {
				s.NoError(err)
			},
		},
		{
			name: "when a watch ends, the next follow reads the store again",
			setupMocks: func() {
				closed := make(chan jetstream.KeyValueEntry)
				close(closed)
				s.nc.EXPECT().StreamInfo(gomock.Any(), "KV_jobs").
					Return(&jetstream.StreamInfo{}, nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "jobs.>").Return(closed, nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "status.>").
					Return(feed(s.mockCtrl, nil), nil)
				watchStore(s.mockCtrl, s.nc, time.Hour, nil, nil)
			},
			follows: 1,
			validateFunc: func(c *client.Client, err error) {
				s.Require().NoError(err)
				s.Eventually(func() bool { return !client.IndexRunning(c) },
					time.Second, time.Millisecond)
				s.NoError(c.FollowJobs(s.ctx))
				s.True(client.IndexRunning(c))
			},
		},
		{
			name: "when the watches of an earlier start send an entry, the index takes none",
			setupMocks: func() {
				closed := make(chan jetstream.KeyValueEntry)
				close(closed)
				// The first start ends with its records, the second with its
				// events: the watch of each that stays goes to no index.
				for _, watches := range [][2]<-chan jetstream.KeyValueEntry{
					{closed, s.staleEvents}, {s.staleRecords, closed},
				} {
					s.nc.EXPECT().StreamInfo(gomock.Any(), "KV_jobs").
						Return(&jetstream.StreamInfo{}, nil)
					s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "jobs.>").Return(watches[0], nil)
					s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "status.>").Return(watches[1], nil)
				}
				watchStore(s.mockCtrl, s.nc, time.Hour, nil, nil)
			},
			follows: 1,
			validateFunc: func(c *client.Client, err error) {
				s.Require().NoError(err)
				for range 2 {
					s.Eventually(func() bool { return !client.IndexRunning(c) },
						time.Second, time.Millisecond)
					s.NoError(c.FollowJobs(s.ctx))
				}
				// The drain of each watch takes the second entry only after it
				// put the first, so the first went to no index.
				for range 2 {
					s.staleRecords <- s.staleEntry("jobs.job-1", `{"id":"job-1"}`)
					s.staleEvents <- s.staleEntry("status.job-1.failed.web-01.1", `{}`)
				}
				got, err := c.ListJobs(s.ctx, "", false, 10, 0, nil)
				s.Require().NoError(err)
				s.Empty(got.Jobs)
			},
		},
		{
			name: "when the ctx of a read ends before the watches give each key, the read fails",
			setupMocks: func() {
				client.SetIndexIdle(time.Hour)
				s.nc.EXPECT().StreamInfo(gomock.Any(), "KV_jobs").
					Return(&jetstream.StreamInfo{}, nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", gomock.Any()).
					Return(make(chan jetstream.KeyValueEntry), nil).Times(2)
			},
			follows: 1,
			validateFunc: func(c *client.Client, err error) {
				s.Require().NoError(err)
				ctx, cancel := context.WithCancel(s.ctx)
				cancel()
				_, err = c.ListJobs(ctx, "", false, 10, 0, nil)
				s.ErrorIs(err, context.Canceled)
				s.ErrorContains(err, "read the index of the jobs")
			},
		},
		{
			name: "when the config of the store does not read, it is the error",
			setupMocks: func() {
				s.nc.EXPECT().StreamInfo(gomock.Any(), "KV_jobs").Return(nil, errNATS)
			},
			follows: 1,
			validateFunc: func(c *client.Client, err error) {
				s.ErrorIs(err, errNATS)
				s.ErrorContains(err, "read the config of the job store")
				s.False(client.IndexRunning(c))
			},
		},
		{
			name: "when a watch does not start, it is the error",
			setupMocks: func() {
				s.nc.EXPECT().StreamInfo(gomock.Any(), "KV_jobs").
					Return(&jetstream.StreamInfo{}, nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "jobs.>").
					Return(feed(s.mockCtrl, nil), nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "status.>").Return(nil, errNATS)
			},
			follows: 1,
			validateFunc: func(c *client.Client, err error) {
				s.ErrorIs(err, errNATS)
				s.ErrorContains(err, "watch the job store")
				s.False(client.IndexRunning(c))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()
			c := s.newClient()
			var err error
			for range tt.follows {
				err = c.FollowJobs(s.ctx)
			}

			tt.validateFunc(c, err)
		})
	}
}

func (s *IndexPublicTestSuite) TestFailedJobs() {
	now := time.Now()
	at := func(d time.Duration) string { return strconv.FormatInt(now.Add(d).UnixNano(), 10) }
	records := []stored{
		{
			key:   "jobs.job-1",
			value: `{"id":"job-1","target":"web-01","operation":{"type":"node.hostname.get"}}`,
		},
		{key: "jobs.job-2", value: `{"id":"job-2","target":"_all","expected":["web-01","web-02"]}`},
		{key: "jobs.job-3", value: `{"id":"job-3","target":"web-01"}`},
		{key: "jobs.job-4", value: `{"id":"job-4","target":"web-02"}`},
		{key: "jobs.job-5", value: `not json`},
	}
	events := []stored{
		{
			key:   "status.job-1.failed.web-01." + at(-4*time.Minute),
			value: `{"hostname":"web-01","data":{"error":"no such host"}}`,
		},
		{
			key:   "status.job-2.completed.web-01." + at(-3*time.Minute),
			value: `{"hostname":"web-01"}`,
		},
		{key: "status.job-2.failed.web-02." + at(-2*time.Minute), value: `{"hostname":"web-02"}`},
		{key: "status.job-3.completed.web-01." + at(-time.Minute), value: `{"hostname":"web-01"}`},
		{key: "status.job-4.failed.web-02." + at(0), value: `{"hostname":"web-02"}`},
		{key: "status.job-5.failed.web-02." + at(0), value: `{}`},
		// An event whose time or value does not parse is not in the index:
		// job-3 stays completed.
		{key: "status.job-3.failed.web-01.soon", value: `{"hostname":"web-01"}`},
		{key: "status.job-3.failed.web-02." + at(-time.Minute), value: `not json`},
	}
	tests := []struct {
		name         string
		before       int64
		take         int
		setupMocks   func()
		validateFunc func(got []*job.QueuedJob, err error)
	}{
		{
			name:   "gives each failed and partly failed job older than before, newest change first",
			before: now.Add(-time.Second).UnixNano(),
			take:   10,
			setupMocks: func() {
				watchStore(s.mockCtrl, s.nc, time.Hour, records, events)
			},
			validateFunc: func(got []*job.QueuedJob, err error) {
				s.Require().NoError(err)
				// job-3 completed, job-4 is not older, and job-5 does not verify.
				s.Require().Len(got, 2)
				s.Equal("job-2", got[0].ID)
				s.Equal(types.JobStatusPartialFailure, got[0].Status)
				s.Equal(2, got[0].HostsDone)
				s.Equal(2, got[0].HostsExpected)
				s.Equal("job-1", got[1].ID)
				s.Equal(types.JobStatusFailed, got[1].Status)
				s.Equal("no such host", got[1].Error)
				s.Equal("web-01", got[1].Hostname)
				s.Equal("web-01", got[1].Target)
				s.Equal("node.hostname.get", got[1].Operation["type"])
				s.Equal(now.Add(-4*time.Minute).UTC().Format(time.RFC3339Nano), got[1].UpdatedAt)
			},
		},
		{
			name: "stops when fn takes no more",
			take: 1,
			setupMocks: func() {
				watchStore(s.mockCtrl, s.nc, time.Hour, records, events)
			},
			validateFunc: func(got []*job.QueuedJob, err error) {
				s.Require().NoError(err)
				s.Require().Len(got, 1)
				s.Equal("job-4", got[0].ID)
			},
		},
		{
			name: "when a watch ends before it gives each key, the read fails",
			take: 10,
			setupMocks: func() {
				closed := make(chan jetstream.KeyValueEntry)
				close(closed)
				s.nc.EXPECT().StreamInfo(gomock.Any(), "KV_jobs").
					Return(&jetstream.StreamInfo{}, nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "jobs.>").Return(closed, nil)
				s.nc.EXPECT().KVWatch(gomock.Any(), "jobs", "status.>").
					Return(make(chan jetstream.KeyValueEntry), nil)
			},
			validateFunc: func(got []*job.QueuedJob, err error) {
				s.ErrorContains(err, "the watch of the job store ended")
				s.Empty(got)
			},
		},
		{
			name: "when the index does not read, it is the error",
			take: 10,
			setupMocks: func() {
				s.nc.EXPECT().
					StreamInfo(gomock.Any(), "KV_jobs").
					Return(nil, errors.New("nats down"))
			},
			validateFunc: func(got []*job.QueuedJob, err error) {
				s.ErrorContains(err, "nats down")
				s.Empty(got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()
			var got []*job.QueuedJob
			err := s.newClient().FailedJobs(s.ctx, tt.before, func(qj *job.QueuedJob) bool {
				got = append(got, qj)

				return len(got) < tt.take
			})

			tt.validateFunc(got, err)
		})
	}
}

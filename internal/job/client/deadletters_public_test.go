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

package client_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
)

type DeadLettersPublicTestSuite struct {
	suite.Suite
	ctrl *gomock.Controller
	nats *jobmocks.MockNATSClient
	jobs *client.Client
	// recorded is a client with the reconcile bucket, which holds the
	// records of the dead letters.
	recorded *client.Client
}

func TestDeadLettersPublicTestSuite(t *testing.T) {
	suite.Run(t, new(DeadLettersPublicTestSuite))
}

func (s *DeadLettersPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.nats = jobmocks.NewMockNATSClient(s.ctrl)
	var err error
	s.jobs, err = newTrusted(s.nats, &client.Options{JobsBucket: "jobs", StreamName: "JOBS"})
	s.Require().NoError(err)
	s.recorded, err = newTrusted(s.nats, &client.Options{
		JobsBucket: "jobs", StreamName: "JOBS", ConfigBucket: "reconcile",
	})
	s.Require().NoError(err)
}

// record is the record of dead letter seq in the reconcile bucket: data, or
// none when data is empty.
func (s *DeadLettersPublicTestSuite) record(
	seq uint64,
	data string,
) {
	key := "deadletters." + strconv.FormatUint(seq, 10)
	if data == "" {
		s.nats.EXPECT().KVGet(gomock.Any(), "reconcile", key).Return(nil, jetstream.ErrKeyNotFound)

		return
	}
	entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
	entry.EXPECT().Value().Return([]byte(data)).AnyTimes()
	s.nats.EXPECT().KVGet(gomock.Any(), "reconcile", key).Return(entry, nil)
}

// job is the job id in the job store, a write to _any of hostname update,
// with no status event and no response. A job with no id is gone.
func (s *DeadLettersPublicTestSuite) job(
	id string,
	err error,
) {
	if err != nil {
		s.nats.EXPECT().KVGet(gomock.Any(), "jobs", "jobs."+id).Return(nil, err)

		return
	}
	entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
	entry.EXPECT().Value().Return([]byte(`{"id":"` + id + `","subject":"jobs.modify._any",` +
		`"target":"_any","operation":{"type":"behavior.hostname.update","data":{"name":"web-02"}},` +
		`"created":"2026-11-26T09:59:00Z"}`))
	s.nats.EXPECT().KVGet(gomock.Any(), "jobs", "jobs."+id).Return(entry, nil)
	s.nats.EXPECT().KVKeys(gomock.Any(), "jobs", "status."+id+".>").Return([]string{}, nil)
	s.nats.EXPECT().KVKeys(gomock.Any(), "jobs", "responses."+id+".>").Return([]string{}, nil)
}

// state is the dead letter stream with its first and last sequences, and
// msgs messages.
func (s *DeadLettersPublicTestSuite) state(first, last, msgs uint64) {
	s.nats.EXPECT().StreamInfo(gomock.Any(), "JOBS-DLQ").Return(&jetstream.StreamInfo{
		State: jetstream.StreamState{FirstSeq: first, LastSeq: last, Msgs: msgs},
	}, nil)
}

// advisory is the dead letter at seq, for the job stream's message streamSeq.
func (s *DeadLettersPublicTestSuite) advisory(seq, streamSeq uint64) {
	data := []byte(`{"type":"io.nats.jetstream.advisory.v1.max_deliver",` +
		`"timestamp":"2026-11-26T10:00:00Z","stream":"JOBS","consumer":"jobs-agent",` +
		`"stream_seq":` + strconv.FormatUint(streamSeq, 10) + `,"deliveries":5}`)
	s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", seq).
		Return(&jetstream.RawStreamMsg{Data: data}, nil)
}

func (s *DeadLettersPublicTestSuite) TestListDeadLetters() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the newest first, each with its job, up to the limit",
			validateFunc: func() {
				s.state(1, 3, 3)
				s.advisory(3, 30)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(30)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-3")}, nil)
				s.advisory(2, 20)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(20)).
					Return(nil, jetstream.ErrMsgNotFound)
				s.advisory(1, 10)

				got, total, err := s.jobs.ListDeadLetters(context.Background(), 2, 0)
				s.Require().NoError(err)
				s.Equal(3, total)
				s.Require().Len(got, 2)
				s.Equal(uint64(3), got[0].Seq)
				s.Equal("job-3", got[0].JobID)
				s.Equal("jobs-agent", got[0].Consumer)
				s.Equal(uint64(5), got[0].Deliveries)
				s.Equal(time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC), got[0].Time)
				s.Empty(got[1].JobID, "a job whose message is gone has no ID")
			},
		},
		{
			name: "the offset skips the newest dead letters without reading their jobs",
			validateFunc: func() {
				s.state(1, 4, 4)
				s.advisory(4, 40)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(3)).
					Return(&jetstream.RawStreamMsg{Data: []byte("not json")}, nil)
				s.advisory(2, 20)
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)

				got, total, err := s.jobs.ListDeadLetters(context.Background(), 5, 2)
				s.Require().NoError(err)
				s.Equal(3, total)
				s.Require().Len(got, 1)
				s.Equal(uint64(1), got[0].Seq)
				s.Equal("job-1", got[0].JobID)
			},
		},
		{
			name: "a sequence that the stream no longer has is skipped",
			validateFunc: func() {
				s.state(1, 2, 1)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(2)).
					Return(nil, jetstream.ErrMsgNotFound)
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)

				got, _, err := s.jobs.ListDeadLetters(context.Background(), 10, 0)
				s.Require().NoError(err)
				s.Require().Len(got, 1)
				s.Equal(uint64(1), got[0].Seq)
			},
		},
		{
			name: "a dead letter with a record has the job of its record, and reads no job message",
			validateFunc: func() {
				s.state(1, 2, 2)
				s.advisory(2, 20)
				s.record(
					2,
					`{"job_id":"job-2","target":"_any","operation":"behavior.hostname.get"}`,
				)
				s.advisory(1, 10)
				s.record(1, "")
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)

				got, _, err := s.recorded.ListDeadLetters(context.Background(), 10, 0)
				s.Require().NoError(err)
				s.Require().Len(got, 2)
				s.Equal("job-2", got[0].JobID)
				s.Equal(&job.DeadLetterRecord{
					JobID: "job-2", Target: "_any", Operation: "behavior.hostname.get",
				}, got[0].Record)
				s.Equal("job-1", got[1].JobID)
				s.Nil(got[1].Record)
			},
		},
		{
			name: "a record that does not read is the error",
			validateFunc: func() {
				s.state(1, 1, 1)
				s.advisory(1, 10)
				s.nats.EXPECT().KVGet(gomock.Any(), "reconcile", "deadletters.1").
					Return(nil, errors.New("timeout"))

				_, _, err := s.recorded.ListDeadLetters(context.Background(), 10, 0)
				s.ErrorContains(err, "read the record of dead letter 1: timeout")
			},
		},
		{
			name: "a record that does not unmarshal is none",
			validateFunc: func() {
				s.state(1, 1, 1)
				s.advisory(1, 10)
				s.record(1, "not json")
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)

				got, _, err := s.recorded.ListDeadLetters(context.Background(), 10, 0)
				s.Require().NoError(err)
				s.Require().Len(got, 1)
				s.Nil(got[0].Record)
				s.Equal("job-1", got[0].JobID)
			},
		},
		{
			name: "an empty stream is none",
			validateFunc: func() {
				s.state(0, 0, 0)
				got, total, err := s.jobs.ListDeadLetters(context.Background(), 10, 0)
				s.Require().NoError(err)
				s.Empty(got)
				s.Zero(total)
			},
		},
		{
			name: "a stream that cannot be read is the error",
			validateFunc: func() {
				s.nats.EXPECT().
					StreamInfo(gomock.Any(), "JOBS-DLQ").
					Return(nil, errors.New("nats down"))
				_, _, err := s.jobs.ListDeadLetters(context.Background(), 10, 0)
				s.ErrorContains(err, "read the dead letter stream JOBS-DLQ: nats down")
			},
		},
		{
			name: "a dead letter that cannot be read is the error",
			validateFunc: func() {
				s.state(1, 1, 1)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(1)).
					Return(nil, errors.New("timeout"))
				_, _, err := s.jobs.ListDeadLetters(context.Background(), 10, 0)
				s.ErrorContains(err, "read dead letter 1: timeout")
			},
		},
		{
			name: "a dead letter that is not an advisory is skipped, and not in the total",
			validateFunc: func() {
				s.state(1, 2, 2)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(2)).
					Return(&jetstream.RawStreamMsg{Data: []byte("not json")}, nil)
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)
				got, total, err := s.jobs.ListDeadLetters(context.Background(), 10, 0)
				s.Require().NoError(err)
				s.Equal(1, total)
				s.Require().Len(got, 1)
				s.Equal("job-1", got[0].JobID)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *DeadLettersPublicTestSuite) TestGetDeadLetter() {
	tests := []struct {
		name string
		// validateFunc gets the dead letter in ctx, the span of a request.
		validateFunc func(ctx context.Context)
	}{
		{
			name: "a dead letter with a record has the job of its record",
			validateFunc: func(ctx context.Context) {
				s.advisory(7, 70)
				s.record(7, `{"job_id":"job-7","target":"web-01","error":"boom"}`)

				got, err := s.recorded.GetDeadLetter(ctx, 7)
				s.Require().NoError(err)
				s.Equal(uint64(7), got.Seq)
				s.Equal("job-7", got.JobID)
				s.Equal(uint64(70), got.StreamSeq)
				s.Equal("web-01", got.Record.Target)
				s.Equal("boom", got.Record.Error)
			},
		},
		{
			name: "a dead letter with no record has the job of the job stream",
			validateFunc: func(ctx context.Context) {
				s.advisory(7, 70)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(70)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-7")}, nil)

				got, err := s.jobs.GetDeadLetter(ctx, 7)
				s.Require().NoError(err)
				s.Equal("job-7", got.JobID)
				s.Nil(got.Record)
			},
		},
		{
			name: "a sequence that the stream does not have is not found",
			validateFunc: func(ctx context.Context) {
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(7)).
					Return(nil, jetstream.ErrMsgNotFound)

				_, err := s.jobs.GetDeadLetter(ctx, 7)
				s.ErrorIs(err, job.ErrNotFound)
			},
		},
		{
			name: "a message that is not an advisory is not found",
			validateFunc: func(ctx context.Context) {
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(7)).
					Return(&jetstream.RawStreamMsg{Data: []byte("not json")}, nil)

				_, err := s.jobs.GetDeadLetter(ctx, 7)
				s.ErrorIs(err, job.ErrNotFound)
			},
		},
		{
			name: "a dead letter that does not read is the error",
			validateFunc: func(ctx context.Context) {
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(7)).
					Return(nil, errors.New("timeout"))

				_, err := s.jobs.GetDeadLetter(ctx, 7)
				s.ErrorContains(err, "read dead letter 7: timeout")
			},
		},
		{
			name: "a record that does not read is the error",
			validateFunc: func(ctx context.Context) {
				s.advisory(7, 70)
				s.nats.EXPECT().KVGet(gomock.Any(), "reconcile", "deadletters.7").
					Return(nil, errors.New("timeout"))

				_, err := s.recorded.GetDeadLetter(ctx, 7)
				s.ErrorContains(err, "read the record of dead letter 7: timeout")
			},
		},
		{
			name: "a job message that does not read is the error, not a job that is gone",
			validateFunc: func(ctx context.Context) {
				s.advisory(7, 70)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(70)).
					Return(nil, errors.New("timeout"))

				_, err := s.jobs.GetDeadLetter(ctx, 7)
				s.ErrorContains(err, "read the job of dead letter 7: timeout")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)

			ctx, req := otel.Tracer("test").Start(context.Background(), "request")

			tc.validateFunc(ctx)

			req.End()
			var span sdktrace.ReadOnlySpan
			for _, sp := range recorder.Ended() {
				if sp.Name() == "job.deadletter.get" {
					span = sp
				}
			}
			s.Require().NotNil(span)
			s.Contains(attrMap(span), "osapi.seq=7")
		})
	}
}

func (s *DeadLettersPublicTestSuite) TestRecordDeadLetters() {
	// created expects the record of dead letter seq with data, and answers
	// the create with err.
	created := func(seq uint64, data string, err error) {
		s.nats.EXPECT().
			KVCreate(gomock.Any(), "reconcile", "deadletters."+strconv.FormatUint(seq, 10),
				[]byte(data)).
			Return(uint64(1), err)
	}
	// noRecords is the list of the records before the first run.
	noRecords := func() {
		s.nats.EXPECT().KVKeys(gomock.Any(), "reconcile", "deadletters.>").
			Return(nil, jetstream.ErrNoKeysFound)
	}
	const record = `{"job_id":"job-1","target":"_any","operation":"behavior.hostname.update"}`

	tests := []struct {
		name string
		// setup sets up the run, and its client when it is not recorded.
		setup   func() *client.Client
		wantErr string
		// count is the osapi.count of the job.deadletter.record span.
		count string
	}{
		{
			name: "a new dead letter gets the record of its job, with no data of the operation",
			setup: func() *client.Client {
				s.state(1, 2, 2)
				noRecords()
				s.record(1, "")
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)
				s.job("job-1", nil)
				created(1, record, nil)
				// A dead letter with a record gets no second one.
				s.record(2, `{"job_id":"job-2"}`)

				return s.recorded
			},
			count: "1",
		},
		{
			name: "a dead letter whose job is gone keeps its job ID",
			setup: func() *client.Client {
				s.state(1, 1, 1)
				noRecords()
				s.record(1, "")
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)
				s.job("job-1", jetstream.ErrKeyNotFound)
				created(1, `{"job_id":"job-1"}`, nil)

				return s.recorded
			},
			count: "1",
		},
		{
			name: "a record that a different controller wrote first is kept",
			setup: func() *client.Client {
				s.state(1, 1, 1)
				noRecords()
				s.record(1, "")
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)
				s.job("job-1", nil)
				created(1, record, jetstream.ErrKeyExists)

				return s.recorded
			},
			count: "1",
		},
		{
			name: "a dead letter whose job message is gone, or that is gone, gets no record",
			setup: func() *client.Client {
				s.state(1, 3, 3)
				noRecords()
				s.record(1, "")
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(nil, jetstream.ErrMsgNotFound)
				s.record(2, "")
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(2)).
					Return(nil, jetstream.ErrMsgNotFound)
				s.record(3, "")
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(3)).
					Return(&jetstream.RawStreamMsg{Data: []byte("not json")}, nil)

				return s.recorded
			},
			count: "0",
		},
		{
			name: "the records of the dead letters that the stream removed go",
			setup: func() *client.Client {
				s.state(5, 5, 1)
				s.nats.EXPECT().KVKeys(gomock.Any(), "reconcile", "deadletters.>").
					Return([]string{"deadletters.3", "deadletters.5", "deadletters.x"}, nil)
				s.nats.EXPECT().KVDelete(gomock.Any(), "reconcile", "deadletters.3").Return(nil)
				s.record(5, `{"job_id":"job-5"}`)

				return s.recorded
			},
			count: "0",
		},
		{
			name: "a second run reads only the dead letters after the first, and lists the " +
				"records only when the first sequence moved",
			setup: func() *client.Client {
				s.state(1, 1, 1)
				noRecords()
				s.record(1, `{"job_id":"job-1"}`)
				s.Require().NoError(s.recorded.RecordDeadLetters(context.Background()))
				s.state(1, 2, 2)
				s.record(2, `{"job_id":"job-2"}`)

				return s.recorded
			},
			count: "0",
		},
		{
			name: "with no reconcile bucket it reads nothing",
			setup: func() *client.Client {
				return s.jobs
			},
			count: "0",
		},
		{
			name: "a stream that does not read is the error",
			setup: func() *client.Client {
				s.nats.EXPECT().StreamInfo(gomock.Any(), "JOBS-DLQ").Return(nil, errors.New("down"))

				return s.recorded
			},
			wantErr: "read the dead letter stream JOBS-DLQ: down",
			count:   "0",
		},
		{
			name: "records that do not list are the error",
			setup: func() *client.Client {
				s.state(1, 1, 1)
				s.nats.EXPECT().KVKeys(gomock.Any(), "reconcile", "deadletters.>").
					Return(nil, errors.New("down"))

				return s.recorded
			},
			wantErr: "list the records of the dead letters: down",
			count:   "0",
		},
		{
			name: "a record that does not go is the error",
			setup: func() *client.Client {
				s.state(5, 5, 1)
				s.nats.EXPECT().KVKeys(gomock.Any(), "reconcile", "deadletters.>").
					Return([]string{"deadletters.3"}, nil)
				s.nats.EXPECT().KVDelete(gomock.Any(), "reconcile", "deadletters.3").
					Return(errors.New("down"))

				return s.recorded
			},
			wantErr: "remove the record of dead letter 3: down",
			count:   "0",
		},
		{
			name: "a record that does not read is the error",
			setup: func() *client.Client {
				s.state(1, 1, 1)
				noRecords()
				s.nats.EXPECT().KVGet(gomock.Any(), "reconcile", "deadletters.1").
					Return(nil, errors.New("down"))

				return s.recorded
			},
			wantErr: "read the record of dead letter 1: down",
			count:   "0",
		},
		{
			name: "a dead letter that does not read is the error",
			setup: func() *client.Client {
				s.state(1, 1, 1)
				noRecords()
				s.record(1, "")
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS-DLQ", uint64(1)).
					Return(nil, errors.New("down"))

				return s.recorded
			},
			wantErr: "read dead letter 1: down",
			count:   "0",
		},
		{
			name: "a job message that does not read is the error",
			setup: func() *client.Client {
				s.state(1, 1, 1)
				noRecords()
				s.record(1, "")
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(nil, errors.New("down"))

				return s.recorded
			},
			wantErr: "read the job of dead letter 1: down",
			count:   "0",
		},
		{
			name: "a job that does not read is the error",
			setup: func() *client.Client {
				s.state(1, 1, 1)
				noRecords()
				s.record(1, "")
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)
				s.job("job-1", errors.New("down"))

				return s.recorded
			},
			wantErr: "read job job-1: down",
			count:   "0",
		},
		{
			name: "a record that does not write is the error",
			setup: func() *client.Client {
				s.state(1, 1, 1)
				noRecords()
				s.record(1, "")
				s.advisory(1, 10)
				s.nats.EXPECT().StreamGetMsg(gomock.Any(), "JOBS", uint64(10)).
					Return(&jetstream.RawStreamMsg{Data: []byte("job-1")}, nil)
				s.job("job-1", nil)
				created(1, record, errors.New("down"))

				return s.recorded
			},
			wantErr: "write the record of dead letter 1: down",
			count:   "0",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			c := tc.setup()
			// The reconciler runs the step in the span of its run.
			ctx, run := otel.Tracer("test").Start(context.Background(), "reconcile.run")
			defer run.End()

			err := c.RecordDeadLetters(ctx)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			var span sdktrace.ReadOnlySpan
			for _, sp := range recorder.Ended() {
				if sp.Name() == "job.deadletter.record" {
					span = sp
				}
			}
			s.Require().NotNil(span)
			s.Contains(attrMap(span), "osapi.count="+tc.count)
		})
	}
}

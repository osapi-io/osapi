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

package audit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type StreamStorePublicTestSuite struct {
	suite.Suite

	ctrl       *gomock.Controller
	mockStream *mocks.MockStream
	store      *audit.StreamStore
}

func (s *StreamStorePublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.mockStream = mocks.NewMockStream(s.ctrl)
	s.store = audit.NewStreamStore(
		slog.Default(),
		s.mockStream,
		"AUDIT",
		"audit.log",
	)
}

func (s *StreamStorePublicTestSuite) TearDownTest() {
	s.ctrl.Finish()
}

func (s *StreamStorePublicTestSuite) TearDownSubTest() {
	audit.ResetMarshalJSON()
}

func (s *StreamStorePublicTestSuite) newEntry(
	id string,
) audit.Entry {
	return audit.Entry{
		ID:           id,
		Timestamp:    time.Now(),
		User:         "user@example.com",
		Roles:        []types.Role{types.RoleAdmin},
		Method:       "GET",
		Path:         "/node/hostname",
		SourceIP:     "127.0.0.1",
		ResponseCode: 200,
		DurationMs:   42,
		TraceID:      "abc123",
	}
}

func (s *StreamStorePublicTestSuite) newStreamInfo(
	msgs uint64,
	firstSeq uint64,
) *jetstream.StreamInfo {
	var lastSeq uint64
	if msgs > 0 {
		lastSeq = firstSeq + msgs - 1
	}

	return &jetstream.StreamInfo{
		State: jetstream.StreamState{
			Msgs:     msgs,
			FirstSeq: firstSeq,
			LastSeq:  lastSeq,
		},
	}
}

// msgAt is a message of the stream at the sequence seq.
func (s *StreamStorePublicTestSuite) msgAt(
	seq uint64,
	data []byte,
) jetstream.Msg {
	msg := mocks.NewMockMsg(s.ctrl)
	msg.EXPECT().Data().Return(data).AnyTimes()
	msg.EXPECT().Metadata().Return(&jetstream.MsgMetadata{
		Sequence: jetstream.SequencePair{Stream: seq},
	}, nil).AnyTimes()

	return msg
}

func (s *StreamStorePublicTestSuite) TestWrite() {
	tests := []struct {
		name         string
		entry        audit.Entry
		setupMock    func()
		validateFunc func(error)
	}{
		{
			name:  "successfully publishes entry",
			entry: s.newEntry("entry-1"),
			setupMock: func() {
				s.mockStream.EXPECT().
					Publish(gomock.Any(), "audit.log.entry-1", gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:  "returns error when publish fails",
			entry: s.newEntry("entry-2"),
			setupMock: func() {
				s.mockStream.EXPECT().
					Publish(gomock.Any(), "audit.log.entry-2", gomock.Any()).
					Return(fmt.Errorf("publish error"))
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "publish audit entry")
			},
		},
		{
			name:  "returns error when marshal fails",
			entry: s.newEntry("entry-3"),
			setupMock: func() {
				audit.SetMarshalJSON(func(_ interface{}) ([]byte, error) {
					return nil, fmt.Errorf("marshal failure")
				})
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "marshal audit entry")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMock()
			err := s.store.Write(context.Background(), tt.entry)
			tt.validateFunc(err)
		})
	}
}

func (s *StreamStorePublicTestSuite) TestGet() {
	entry := s.newEntry("entry-1")
	data, err := json.Marshal(entry)
	s.Require().NoError(err)

	tests := []struct {
		name         string
		id           string
		setupMock    func()
		validateFunc func(*audit.Entry, error)
	}{
		{
			name: "successfully gets entry",
			id:   "entry-1",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamLastMsg(gomock.Any(), "AUDIT", "audit.log.entry-1").
					Return(&jetstream.RawStreamMsg{Data: data}, nil)
			},
			validateFunc: func(e *audit.Entry, err error) {
				s.NoError(err)
				s.Require().NotNil(e)
				s.Equal("entry-1", e.ID)
				s.Equal("user@example.com", e.User)
				s.Equal("abc123", e.TraceID)
			},
		},
		{
			name: "returns error with not found when subject not found",
			id:   "missing",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamLastMsg(gomock.Any(), "AUDIT", "audit.log.missing").
					Return(nil, jetstream.ErrMsgNotFound)
			},
			validateFunc: func(e *audit.Entry, err error) {
				s.ErrorIs(err, audit.ErrNotFound)
				s.Nil(e)
			},
		},
		{
			name: "when NATS fails, the error is not a not found",
			id:   "entry-1",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamLastMsg(gomock.Any(), "AUDIT", "audit.log.entry-1").
					Return(nil, nats.ErrTimeout)
			},
			validateFunc: func(e *audit.Entry, err error) {
				s.ErrorIs(err, nats.ErrTimeout)
				s.NotErrorIs(err, audit.ErrNotFound)
				s.Nil(e)
			},
		},
		{
			name: "returns error when unmarshal fails",
			id:   "bad-json",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamLastMsg(gomock.Any(), "AUDIT", "audit.log.bad-json").
					Return(&jetstream.RawStreamMsg{Data: []byte("not-json")}, nil)
			},
			validateFunc: func(e *audit.Entry, err error) {
				s.Error(err)
				s.Nil(e)
				s.Contains(err.Error(), "unmarshal audit entry")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMock()
			result, err := s.store.Get(context.Background(), tt.id)
			tt.validateFunc(result, err)
		})
	}
}

func (s *StreamStorePublicTestSuite) TestList() {
	data := func(id string) []byte {
		b, err := json.Marshal(s.newEntry(id))
		s.Require().NoError(err)

		return b
	}

	tests := []struct {
		name         string
		limit        int
		offset       int
		setupMock    func()
		validateFunc func([]audit.Entry, int, error)
	}{
		{
			name:   "returns entries newest-first within limit",
			limit:  10,
			offset: 0,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(3, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 3).
					Return([]jetstream.Msg{
						s.msgAt(1, data("aaa")),
						s.msgAt(2, data("bbb")),
						s.msgAt(3, data("ccc")),
					}, nil)
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.NoError(err)
				s.Equal(3, total)
				s.Len(entries, 3)
				s.Equal("ccc", entries[0].ID)
				s.Equal("bbb", entries[1].ID)
				s.Equal("aaa", entries[2].ID)
			},
		},
		{
			name:   "applies pagination offset and limit",
			limit:  1,
			offset: 1,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(3, 1), nil)
				// last=3, offset=1, count=1, so the page starts at 2.
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(2), 1).
					Return([]jetstream.Msg{s.msgAt(2, data("bbb"))}, nil)
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.NoError(err)
				s.Equal(3, total)
				s.Len(entries, 1)
				s.Equal("bbb", entries[0].ID)
			},
		},
		{
			name:   "the first page ends at the newest entry when a deleted entry left a gap",
			limit:  2,
			offset: 0,
			setupMock: func() {
				// Sequences 1, 3 and 4: 2 was deleted. FirstSeq+Msgs-1 is 3,
				// but the newest is 4.
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(&jetstream.StreamInfo{State: jetstream.StreamState{
						Msgs: 3, FirstSeq: 1, LastSeq: 4,
					}}, nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(3), 2).
					Return([]jetstream.Msg{
						s.msgAt(3, data("ccc")),
						s.msgAt(4, data("ddd")),
					}, nil)
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.NoError(err)
				s.Equal(3, total)
				s.Len(entries, 2)
				s.Equal("ddd", entries[0].ID)
				s.Equal("ccc", entries[1].ID)
			},
		},
		{
			name:   "returns empty when offset exceeds total",
			limit:  10,
			offset: 100,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(3, 1), nil)
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.NoError(err)
				s.Equal(3, total)
				s.Empty(entries)
			},
		},
		{
			name:   "returns empty for empty stream",
			limit:  10,
			offset: 0,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(0, 0), nil)
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.NoError(err)
				s.Equal(0, total)
				s.Empty(entries)
			},
		},
		{
			name:   "returns error when Info fails",
			limit:  10,
			offset: 0,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(nil, fmt.Errorf("connection error"))
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.Error(err)
				s.Nil(entries)
				s.Equal(0, total)
				s.Contains(err.Error(), "get stream info")
			},
		},
		{
			name:   "returns error when the read fails",
			limit:  10,
			offset: 0,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(3, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", gomock.Any(), gomock.Any()).
					Return(nil, fmt.Errorf("read error"))
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.Error(err)
				s.Nil(entries)
				s.Equal(0, total)
				s.Contains(err.Error(), "fetch audit entries")
			},
		},
		{
			name:   "returns error when the read stops before the last entry",
			limit:  10,
			offset: 0,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(3, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 3).
					Return([]jetstream.Msg{s.msgAt(1, data("aaa"))},
						fmt.Errorf("batch timeout"))
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.Error(err)
				s.Nil(entries)
				s.Equal(0, total)
				s.Contains(err.Error(), "stopped at sequence 1 of 3")
			},
		},
		{
			name:   "returns error when a message has no metadata",
			limit:  10,
			offset: 0,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(1, 1), nil)
				msg := mocks.NewMockMsg(s.ctrl)
				msg.EXPECT().Metadata().Return(nil, fmt.Errorf("not a JetStream message"))
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 1).
					Return([]jetstream.Msg{msg}, nil)
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.Error(err)
				s.Nil(entries)
				s.Equal(0, total)
				s.Contains(err.Error(), "not a JetStream message")
			},
		},
		{
			name:   "skips entries when unmarshal fails",
			limit:  10,
			offset: 0,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(2, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 2).
					Return([]jetstream.Msg{
						s.msgAt(1, []byte("not-json")),
						s.msgAt(2, data("aaa")),
					}, nil)
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.NoError(err)
				s.Equal(2, total)
				s.Len(entries, 1)
				s.Equal("aaa", entries[0].ID)
			},
		},
		{
			name:   "a batch error after the last entry is not an error",
			limit:  10,
			offset: 0,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(1, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 1).
					Return([]jetstream.Msg{s.msgAt(1, data("aaa"))},
						fmt.Errorf("batch timeout"))
			},
			validateFunc: func(entries []audit.Entry, total int, err error) {
				s.NoError(err)
				s.Equal(1, total)
				s.Len(entries, 1)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMock()
			entries, total, err := s.store.List(context.Background(), tt.limit, tt.offset)
			tt.validateFunc(entries, total, err)
		})
	}
}

func (s *StreamStorePublicTestSuite) TestScan() {
	data := func(id string) []byte {
		b, err := json.Marshal(s.newEntry(id))
		s.Require().NoError(err)

		return b
	}

	tests := []struct {
		name string
		// stopAfter is the number of entries after which fn returns false;
		// 0 takes each entry.
		stopAfter int
		// before is the sequence that the scan starts below; 0 is the
		// newest entry.
		before       uint64
		setupMock    func()
		validateFunc func([]audit.Entry, error)
	}{
		{
			name: "gives each entry newest-first",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(3, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 3).
					Return([]jetstream.Msg{
						s.msgAt(1, data("aaa")),
						s.msgAt(2, data("bbb")),
						s.msgAt(3, data("ccc")),
					}, nil)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Len(entries, 3)
				s.Equal("ccc", entries[0].ID)
				s.Equal("bbb", entries[1].ID)
				s.Equal("aaa", entries[2].ID)
				s.Equal(uint64(3), entries[0].Seq)
				s.Equal(uint64(1), entries[2].Seq)
			},
		},
		{
			name:   "when before is set, gives each entry older than it",
			before: 3,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(3, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 2).
					Return([]jetstream.Msg{
						s.msgAt(1, data("aaa")),
						s.msgAt(2, data("bbb")),
					}, nil)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Len(entries, 2)
				s.Equal("bbb", entries[0].ID)
				s.Equal("aaa", entries[1].ID)
			},
		},
		{
			name:   "when before is past the newest entry, starts at the newest",
			before: 9,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(2, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 2).
					Return([]jetstream.Msg{
						s.msgAt(1, data("aaa")),
						s.msgAt(2, data("bbb")),
					}, nil)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Len(entries, 2)
			},
		},
		{
			name:   "when before is the oldest entry, gives nothing",
			before: 1,
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(3, 1), nil)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Empty(entries)
			},
		},
		{
			name: "reads a stream larger than a page backward, one page at a time",
			setupMock: func() {
				const n = audit.ReadPage + 2
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(n, 1), nil)

				newest := make([]jetstream.Msg, 0, audit.ReadPage)
				for seq := uint64(3); seq <= n; seq++ {
					newest = append(newest, s.msgAt(seq, data(fmt.Sprintf("e%d", seq))))
				}
				gomock.InOrder(
					s.mockStream.EXPECT().
						StreamRead(gomock.Any(), "AUDIT", uint64(3), audit.ReadPage).
						Return(newest, nil),
					s.mockStream.EXPECT().
						StreamRead(gomock.Any(), "AUDIT", uint64(1), 2).
						Return([]jetstream.Msg{
							s.msgAt(1, data("oldest")),
							s.msgAt(2, data("next")),
						}, nil),
				)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Len(entries, audit.ReadPage+2)
				s.Equal(fmt.Sprintf("e%d", audit.ReadPage+2), entries[0].ID)
				s.Equal("next", entries[len(entries)-2].ID)
				s.Equal("oldest", entries[len(entries)-1].ID)
			},
		},
		{
			name:      "stops when fn returns false, with no read of an older page",
			stopAfter: 1,
			setupMock: func() {
				const n = audit.ReadPage + 2
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(n, 1), nil)

				newest := make([]jetstream.Msg, 0, audit.ReadPage)
				for seq := uint64(3); seq <= n; seq++ {
					newest = append(newest, s.msgAt(seq, data(fmt.Sprintf("e%d", seq))))
				}
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(3), audit.ReadPage).
					Return(newest, nil)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Len(entries, 1)
				s.Equal(fmt.Sprintf("e%d", audit.ReadPage+2), entries[0].ID)
			},
		},
		{
			name: "returns error when an older page stops before its last entry",
			setupMock: func() {
				const n = audit.ReadPage + 2
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(n, 1), nil)

				newest := make([]jetstream.Msg, 0, audit.ReadPage)
				for seq := uint64(3); seq <= n; seq++ {
					newest = append(newest, s.msgAt(seq, data("e")))
				}
				gomock.InOrder(
					s.mockStream.EXPECT().
						StreamRead(gomock.Any(), "AUDIT", uint64(3), audit.ReadPage).
						Return(newest, nil),
					s.mockStream.EXPECT().
						StreamRead(gomock.Any(), "AUDIT", uint64(1), 2).
						Return(nil, nil),
				)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.Len(entries, audit.ReadPage)
				s.ErrorContains(err, "stopped at sequence 0 of 2")
			},
		},
		{
			name: "an entry written after the read began is left out",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(1, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 1).
					Return([]jetstream.Msg{
						s.msgAt(1, data("aaa")),
						s.msgAt(2, data("later")),
					}, nil)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Len(entries, 1)
				s.Equal("aaa", entries[0].ID)
			},
		},
		{
			name: "gives nothing for an empty stream",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(0, 0), nil)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Empty(entries)
			},
		},
		{
			name: "returns error when Info fails",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(nil, fmt.Errorf("connection error"))
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.Empty(entries)
				s.ErrorContains(err, "get stream info")
			},
		},
		{
			name: "returns error when the read fails",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(3, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", gomock.Any(), gomock.Any()).
					Return(nil, fmt.Errorf("read error"))
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.Empty(entries)
				s.ErrorContains(err, "fetch audit entries")
			},
		},
		{
			name: "when a read gets no responders, reads the page again",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(2, 1), nil)
				gomock.InOrder(
					s.mockStream.EXPECT().
						StreamRead(gomock.Any(), "AUDIT", uint64(1), 2).
						Return(nil, fmt.Errorf("read stream AUDIT: %w", nats.ErrNoResponders)),
					s.mockStream.EXPECT().
						StreamRead(gomock.Any(), "AUDIT", uint64(1), 2).
						Return([]jetstream.Msg{
							s.msgAt(1, data("aaa")),
							s.msgAt(2, data("bbb")),
						}, nil),
				)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Len(entries, 2)
				s.Equal("bbb", entries[0].ID)
			},
		},
		{
			name: "returns error when each read gets no responders",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(2, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 2).
					Return(nil, fmt.Errorf("read stream AUDIT: %w", nats.ErrNoResponders)).
					Times(audit.ReadRetries + 1)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.Empty(entries)
				s.ErrorIs(err, nats.ErrNoResponders)
			},
		},
		{
			name: "skips entries when unmarshal fails",
			setupMock: func() {
				s.mockStream.EXPECT().
					StreamInfo(gomock.Any(), "AUDIT").
					Return(s.newStreamInfo(2, 1), nil)
				s.mockStream.EXPECT().
					StreamRead(gomock.Any(), "AUDIT", uint64(1), 2).
					Return([]jetstream.Msg{
						s.msgAt(1, []byte("not-json")),
						s.msgAt(2, data("aaa")),
					}, nil)
			},
			validateFunc: func(entries []audit.Entry, err error) {
				s.NoError(err)
				s.Len(entries, 1)
				s.Equal("aaa", entries[0].ID)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMock()
			var entries []audit.Entry
			err := s.store.Scan(context.Background(), tt.before, func(e audit.Entry) bool {
				entries = append(entries, e)

				return tt.stopAfter == 0 || len(entries) < tt.stopAfter
			})
			tt.validateFunc(entries, err)
		})
	}
}

func TestStreamStorePublicTestSuite(t *testing.T) {
	suite.Run(t, new(StreamStorePublicTestSuite))
}

// StreamStorePublicTestSuite checks that each read of the audit store has its own
// span under the request, with the stream calls inside it.

func (s *StreamStorePublicTestSuite) TestReads() {
	tests := []struct {
		name string
		span string
		call func(st *audit.StreamStore, ctx context.Context) error
	}{
		{
			name: "when a page is listed opens audit.list",
			span: "audit.list",
			call: func(st *audit.StreamStore, ctx context.Context) error {
				_, _, err := st.List(ctx, 10, 0)
				return err
			},
		},
		{
			name: "when one entry is read opens audit.get",
			span: "audit.get",
			call: func(st *audit.StreamStore, ctx context.Context) error {
				_, err := st.Get(ctx, "e1")
				return err
			},
		},
		{
			name: "when the log is scanned opens audit.scan",
			span: "audit.scan",
			call: func(st *audit.StreamStore, ctx context.Context) error {
				return st.Scan(ctx, 0, func(audit.Entry) bool { return true })
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)

			stream := mocks.NewMockStream(gomock.NewController(s.T()))
			var inside []context.Context
			stream.EXPECT().StreamInfo(gomock.Any(), "AUDIT").
				DoAndReturn(func(ctx context.Context, _ string) (*jetstream.StreamInfo, error) {
					inside = append(inside, ctx)
					return nil, errors.New("stream down")
				}).AnyTimes()
			stream.EXPECT().StreamLastMsg(gomock.Any(), "AUDIT", gomock.Any()).
				DoAndReturn(func(ctx context.Context, _, _ string) (*jetstream.RawStreamMsg, error) {
					inside = append(inside, ctx)
					return nil, errors.New("stream down")
				}).
				AnyTimes()
			store := audit.NewStreamStore(slog.Default(), stream, "AUDIT", "audit.log")

			ctx, request := otel.Tracer("test").Start(context.Background(), "GET /api/audit")
			s.Error(tc.call(store, ctx))
			request.End()

			var span sdktrace.ReadOnlySpan
			for _, sp := range recorder.Ended() {
				if sp.Name() == tc.span {
					span = sp
				}
			}
			s.Require().NotNil(span)
			s.Equal(request.SpanContext().SpanID(), span.Parent().SpanID())
			s.Equal(codes.Error, span.Status().Code)
			s.Require().NotEmpty(inside)
			for _, c := range inside {
				s.Equal(span.SpanContext().SpanID(), trace.SpanContextFromContext(c).SpanID())
			}
		})
	}
}

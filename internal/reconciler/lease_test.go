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

package reconciler

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/reconciler/mocks"
)

type LeaseTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	kv   *mocks.MockKV
	now  time.Time
}

func (s *LeaseTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.kv = mocks.NewMockKV(s.ctrl)
	s.now = time.Date(2026, time.January, 15, 10, 0, 0, 0, time.UTC)
}

func (s *LeaseTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

// entry is a lease entry of holder at rev.
func (s *LeaseTestSuite) entry(
	holder string,
	rev uint64,
) jetstream.KeyValueEntry {
	e := mocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().
		Value().
		Return([]byte(`{"holder":"` + holder + `","host":"controller-02","count":3}`)).
		AnyTimes()
	e.EXPECT().Revision().Return(rev).AnyTimes()

	return e
}

func (s *LeaseTestSuite) TestStep() {
	errBoom := errors.New("boom")
	tests := []struct {
		name  string
		setup func(l *lease)
		want  []bool
	}{
		{
			name: "when no controller holds it, this one creates it",
			setup: func(_ *lease) {
				s.kv.EXPECT().
					KVGet(gomock.Any(), "reconcile", "lease.web").
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVCreate(gomock.Any(), "reconcile", "lease.web", gomock.Any()).
					Return(uint64(1), nil)
			},
			want: []bool{true},
		},
		{
			name: "when another controller creates it first, this one does not hold it",
			setup: func(_ *lease) {
				s.kv.EXPECT().
					KVGet(gomock.Any(), "reconcile", "lease.web").
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().KVCreate(gomock.Any(), "reconcile", "lease.web", gomock.Any()).
					Return(uint64(0), jetstream.ErrKeyExists)
			},
			want: []bool{false},
		},
		{
			name: "when the read fails, this one does not hold it",
			setup: func(_ *lease) {
				s.kv.EXPECT().KVGet(gomock.Any(), "reconcile", "lease.web").Return(nil, errBoom)
			},
			want: []bool{false},
		},
		{
			name: "when this one holds it, it renews it at the revision that it read",
			setup: func(_ *lease) {
				s.kv.EXPECT().
					KVGet(gomock.Any(), "reconcile", "lease.web").
					Return(s.entry("me", 7), nil)
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), "reconcile", "lease.web", gomock.Any(), uint64(7)).
					Return(uint64(8), nil)
			},
			want: []bool{true},
		},
		{
			name: "when the renewal fails, this one does not hold it",
			setup: func(_ *lease) {
				s.kv.EXPECT().
					KVGet(gomock.Any(), "reconcile", "lease.web").
					Return(s.entry("me", 7), nil)
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), "reconcile", "lease.web", gomock.Any(), uint64(7)).
					Return(uint64(0), errBoom)
			},
			want: []bool{false},
		},
		{
			name: "when another holder renews it, this one waits",
			setup: func(_ *lease) {
				gomock.InOrder(
					s.kv.EXPECT().
						KVGet(gomock.Any(), "reconcile", "lease.web").
						Return(s.entry("other", 3), nil),
					s.kv.EXPECT().KVGet(gomock.Any(), "reconcile", "lease.web").DoAndReturn(
						func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
							s.now = s.now.Add(10 * time.Second)

							return s.entry("other", 4), nil
						}),
					s.kv.EXPECT().KVGet(gomock.Any(), "reconcile", "lease.web").DoAndReturn(
						func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
							s.now = s.now.Add(10 * time.Second)

							return s.entry("other", 4), nil
						}),
				)
			},
			want: []bool{false, false, false},
		},
		{
			name: "when the lease does not decode, this one takes it after the expiry",
			setup: func(_ *lease) {
				bad := mocks.NewMockKeyValueEntry(s.ctrl)
				bad.EXPECT().Value().Return([]byte("not json")).AnyTimes()
				bad.EXPECT().Revision().Return(uint64(3)).AnyTimes()
				gomock.InOrder(
					s.kv.EXPECT().KVGet(gomock.Any(), "reconcile", "lease.web").Return(bad, nil),
					s.kv.EXPECT().KVGet(gomock.Any(), "reconcile", "lease.web").DoAndReturn(
						func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
							s.now = s.now.Add(15 * time.Second)

							return bad, nil
						}),
					s.kv.EXPECT().
						KVUpdate(gomock.Any(), "reconcile", "lease.web", gomock.Any(), uint64(3)).
						Return(uint64(4), nil),
				)
			},
			want: []bool{false, true},
		},
		{
			name: "when the holder stops renewing it, this one takes it after the expiry",
			setup: func(_ *lease) {
				gomock.InOrder(
					s.kv.EXPECT().
						KVGet(gomock.Any(), "reconcile", "lease.web").
						Return(s.entry("other", 3), nil),
					s.kv.EXPECT().KVGet(gomock.Any(), "reconcile", "lease.web").DoAndReturn(
						func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
							s.now = s.now.Add(15 * time.Second)

							return s.entry("other", 3), nil
						}),
					s.kv.EXPECT().
						KVUpdate(gomock.Any(), "reconcile", "lease.web", gomock.Any(), uint64(3)).
						Return(uint64(4), nil),
				)
			},
			want: []bool{false, true},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			l := &lease{
				log:    slog.New(slog.DiscardHandler),
				kv:     s.kv,
				bucket: "reconcile",
				key:    "lease.web",
				holder: "me",
				host:   "controller-01",
				expire: 15 * time.Second,
				now:    func() time.Time { return s.now },
			}
			tc.setup(l)

			var got []bool
			for range tc.want {
				got = append(got, l.step(context.Background()))
			}

			s.Equal(tc.want, got)
		})
	}
}

func (s *LeaseTestSuite) TestHolderOf() {
	tests := []struct {
		name  string
		entry func() jetstream.KeyValueEntry
		want  string
	}{
		{
			name:  "when the lease has a holder, it is its host",
			entry: func() jetstream.KeyValueEntry { return s.entry("other", 1) },
			want:  "controller-02",
		},
		{
			name:  "when there is no lease, it is empty",
			entry: func() jetstream.KeyValueEntry { return nil },
		},
		{
			name: "when the lease is not JSON, it is empty",
			entry: func() jetstream.KeyValueEntry {
				e := mocks.NewMockKeyValueEntry(s.ctrl)
				e.EXPECT().Value().Return([]byte("{"))

				return e
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, holderOf(tc.entry()))
		})
	}
}

func TestLeaseTestSuite(t *testing.T) {
	suite.Run(t, new(LeaseTestSuite))
}

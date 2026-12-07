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

package jointoken_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/osapi-io/osapi/internal/controller/jointoken"
)

// entry is a value of the bucket and its revision.
type entry struct {
	jetstream.KeyValueEntry
	value []byte
	rev   uint64
}

func (e entry) Value() []byte    { return e.value }
func (e entry) Revision() uint64 { return e.rev }

// bucket is the enrollment bucket in memory, with an error to return for
// each call that a test sets.
type bucket struct {
	data                                          map[string]entry
	getErr, createErr, updateErr, delErr, keysErr error
	// beforeUpdate runs before each update, for a test of a race.
	beforeUpdate func()
	// gone are keys that KVKeys lists and that are not there, as after a
	// revoke between the keys and the read.
	gone []string
}

func (b *bucket) KVGet(_ context.Context, _ string, key string) (jetstream.KeyValueEntry, error) {
	if b.getErr != nil {
		return nil, b.getErr
	}
	e, ok := b.data[key]
	if !ok {
		return nil, jetstream.ErrKeyNotFound
	}

	return e, nil
}

func (b *bucket) KVCreate(_ context.Context, _ string, key string, value []byte) (uint64, error) {
	if b.createErr != nil {
		return 0, b.createErr
	}
	b.data[key] = entry{value: value, rev: 1}

	return 1, nil
}

func (b *bucket) KVUpdate(
	_ context.Context,
	_ string,
	key string,
	value []byte,
	rev uint64,
) (uint64, error) {
	if b.updateErr != nil {
		return 0, b.updateErr
	}
	if b.beforeUpdate != nil {
		b.beforeUpdate()
	}
	if b.data[key].rev != rev {
		return 0, jetstream.ErrKeyExists
	}
	b.data[key] = entry{value: value, rev: rev + 1}

	return rev + 1, nil
}

func (b *bucket) KVDelete(_ context.Context, _ string, key string) error {
	if b.delErr != nil {
		return b.delErr
	}
	delete(b.data, key)

	return nil
}

func (b *bucket) KVKeys(_ context.Context, _ string, _ ...string) ([]string, error) {
	if b.keysErr != nil {
		return nil, b.keysErr
	}
	if len(b.data) == 0 {
		return nil, jetstream.ErrNoKeysFound
	}
	out := append([]string{}, b.gone...)
	for k := range b.data {
		out = append(out, k)
	}

	return out, nil
}

type JoinTokenPublicTestSuite struct {
	suite.Suite

	kv    *bucket
	now   time.Time
	store jointoken.Store
}

func (s *JoinTokenPublicTestSuite) SetupTest() {
	s.kv = &bucket{data: map[string]entry{}}
	s.now = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	s.store = jointoken.Store{
		KV:     s.kv,
		Bucket: "enrollment",
		Now:    func() time.Time { return s.now },
	}
}

func (s *JoinTokenPublicTestSuite) TearDownTest() {
	jointoken.SetRandRead(rand.Read)
}

func (s *JoinTokenPublicTestSuite) TestCreate() {
	token, t, err := s.store.Create(
		context.Background(),
		time.Hour,
		2,
		map[string]string{"group": "web"},
	)
	s.Require().NoError(err)
	s.True(strings.HasPrefix(token, "osapi_jt_"+t.ID+"."))
	s.NotContains(string(s.kv.data["jointoken."+t.ID].value), strings.Split(token, ".")[1],
		"the bucket has the hash, not the token")
	s.Equal(s.now.Add(time.Hour), t.ExpiresAt)
	s.Equal(2, t.UsesLeft)

	s.kv.createErr = errors.New("kv down")
	_, _, err = s.store.Create(context.Background(), time.Hour, 1, nil)
	s.ErrorContains(err, "store the join token")
	s.kv.createErr = nil

	// A create prunes the tokens that admit no one, and a prune that
	// fails fails the create.
	s.now = s.now.Add(2 * time.Hour)
	_, _, err = s.store.Create(context.Background(), time.Hour, 1, nil)
	s.Require().NoError(err)
	s.NotContains(s.kv.data, "jointoken."+t.ID)
	s.kv.keysErr = errors.New("kv down")
	_, _, err = s.store.Create(context.Background(), time.Hour, 1, nil)
	s.ErrorContains(err, "list the join tokens")
	s.kv.keysErr = nil

	for _, bad := range []struct {
		expires time.Duration
		uses    int
	}{{time.Hour, 0}, {0, 1}, {-time.Hour, 1}} {
		_, _, err = s.store.Create(context.Background(), bad.expires, bad.uses, nil)
		s.ErrorIs(err, jointoken.ErrBounds, "uses %d, expires %s", bad.uses, bad.expires)
	}

	for _, fail := range []int{1, 2} {
		n := 0
		jointoken.SetRandRead(func(b []byte) (int, error) {
			n++
			if n == fail {
				return 0, errors.New("no entropy")
			}

			return rand.Read(b)
		})
		_, _, err = s.store.Create(context.Background(), time.Hour, 1, nil)
		s.ErrorContains(err, "make a join token")
	}
}

// TestCheck: the auth callout checks a token at each connection of its
// join, and takes no use of it.
func (s *JoinTokenPublicTestSuite) TestCheck() {
	ctx := context.Background()
	token, made, err := s.store.Create(ctx, time.Hour, 1, nil)
	s.Require().NoError(err)

	for range 3 {
		t, err := s.store.Check(ctx, token)
		s.Require().NoError(err)
		s.Equal(made.ID, t.ID)
		s.Equal(1, t.UsesLeft, "a check takes no use")
	}
	_, err = s.store.Check(ctx, "nope")
	s.ErrorIs(err, jointoken.ErrInvalid)

	_, err = s.store.Consume(ctx, token)
	s.Require().NoError(err)
	_, err = s.store.Check(ctx, token)
	s.ErrorIs(err, jointoken.ErrUsed, "a token with no use left does not admit")
}

func (s *JoinTokenPublicTestSuite) TestConsume() {
	ctx := context.Background()
	token, _, err := s.store.Create(ctx, time.Hour, 1, nil)
	s.Require().NoError(err)

	tests := []struct {
		name    string
		token   string
		setup   func()
		wantErr error
		errText string
	}{
		{
			name:    "when the token is not a join token, it is invalid",
			token:   "nope",
			wantErr: jointoken.ErrInvalid,
		},
		{
			name:    "when the token has no secret, it is invalid",
			token:   "osapi_jt_abc",
			wantErr: jointoken.ErrInvalid,
		},
		{
			name:    "when the secret is not base64, it is invalid",
			token:   "osapi_jt_abc.***",
			wantErr: jointoken.ErrInvalid,
		},
		{
			name:    "when the controller does not have it, it is invalid",
			token:   "osapi_jt_00000000.c2VjcmV0",
			wantErr: jointoken.ErrInvalid,
		},
		{
			name:    "when the secret is wrong, it is invalid",
			token:   strings.Split(token, ".")[0] + ".d3Jvbmc",
			wantErr: jointoken.ErrInvalid,
		},
		{
			name: "when the bucket cannot be read, it is an error", token: token,
			setup:   func() { s.kv.getErr = errors.New("kv down") },
			errText: "read the join token",
		},
		{
			name: "when the use cannot be taken, it is an error", token: token,
			setup:   func() { s.kv.updateErr = errors.New("kv down") },
			errText: "take a use of the join token",
		},
		{
			name: "when it has expired, it does not admit", token: token,
			setup:   func() { s.now = s.now.Add(2 * time.Hour) },
			wantErr: jointoken.ErrExpired,
		},
		{name: "when it is valid, it admits and takes a use", token: token},
		{
			name:    "when its uses are gone, it does not admit",
			token:   token,
			wantErr: jointoken.ErrUsed,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			now := s.now
			defer func() { s.kv.getErr, s.kv.updateErr, s.now = nil, nil, now }()
			if tc.setup != nil {
				tc.setup()
			}
			t, err := s.store.Consume(ctx, tc.token)
			switch {
			case tc.wantErr != nil:
				s.ErrorIs(err, tc.wantErr)
			case tc.errText != "":
				s.ErrorContains(err, tc.errText)
			default:
				s.Require().NoError(err)
				s.Equal(0, t.UsesLeft)
			}
		})
	}

	s.kv.data["jointoken.bad"] = entry{value: []byte("not json"), rev: 1}
	_, err = s.store.Consume(ctx, "osapi_jt_bad.c2VjcmV0")
	s.ErrorContains(err, "read the join token")
}

// TestConsumeRace: a join that loses the swap to a different join takes the
// next use, or gets ErrUsed when none is left.
func (s *JoinTokenPublicTestSuite) TestConsumeRace() {
	ctx := context.Background()

	tests := []struct {
		name     string
		uses     int
		races    int
		wantErr  error
		errText  string
		wantLeft int
	}{
		{
			name: "a join that loses the swap takes the next use",
			uses: 2, races: 1, wantLeft: 0,
		},
		{
			name: "a join that loses the swap for the last use gets ErrUsed",
			uses: 1, races: 1, wantErr: jointoken.ErrUsed,
		},
		{
			name: "a join that loses the swap each time is an error",
			uses: 100, races: 100, errText: "changed 5 times during the join",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer func() { s.kv.beforeUpdate = nil }()
			token, made, err := s.store.Create(ctx, time.Hour, tc.uses, nil)
			s.Require().NoError(err)
			key := "jointoken." + made.ID
			races := tc.races
			s.kv.beforeUpdate = func() {
				if races == 0 {
					return
				}
				races--
				// A different join takes a use first.
				var t jointoken.Token
				s.Require().NoError(json.Unmarshal(s.kv.data[key].value, &t))
				t.UsesLeft--
				data, _ := json.Marshal(t)
				s.kv.data[key] = entry{value: data, rev: s.kv.data[key].rev + 1}
			}

			t, err := s.store.Consume(ctx, token)
			switch {
			case tc.wantErr != nil:
				s.ErrorIs(err, tc.wantErr)
			case tc.errText != "":
				s.ErrorContains(err, tc.errText)
			default:
				s.Require().NoError(err)
				s.Equal(tc.wantLeft, t.UsesLeft)
			}
		})
	}
}

func (s *JoinTokenPublicTestSuite) TestRelease() {
	ctx := context.Background()

	tests := []struct {
		name     string
		id       string
		races    int
		setup    func(key string)
		wantErr  error
		errText  string
		wantLeft int
		// gone is a token that must stay gone after the release.
		gone bool
	}{
		{
			name:     "when the token is there, it gets its use back",
			wantLeft: 2,
		},
		{
			name:     "when a different join takes a use at the same time, both uses count",
			races:    1,
			wantLeft: 1,
		},
		{
			name:    "when the controller does not have it, it is invalid",
			id:      "00000000",
			wantErr: jointoken.ErrInvalid,
		},
		{
			name: "when a list runs after the join took the last use, the use still comes back",
			setup: func(key string) {
				// The join takes the second use too, so none is left.
				var t jointoken.Token
				e := s.kv.data[key]
				s.Require().NoError(json.Unmarshal(e.value, &t))
				t.UsesLeft = 0
				data, _ := json.Marshal(t)
				s.kv.data[key] = entry{value: data, rev: e.rev + 1}
				_, err := s.store.List(ctx)
				s.Require().NoError(err)
			},
			wantLeft: 1,
		},
		{
			name: "when the token was revoked, it is invalid and is not made again",
			setup: func(key string) {
				s.Require().NoError(s.store.Revoke(ctx, strings.TrimPrefix(key, "jointoken.")))
			},
			wantErr: jointoken.ErrInvalid,
			gone:    true,
		},
		{
			name:    "when the bucket cannot be read, it is an error",
			setup:   func(string) { s.kv.getErr = errors.New("kv down") },
			errText: "read the join token",
		},
		{
			name:    "when the use cannot be written, it is an error",
			setup:   func(string) { s.kv.updateErr = errors.New("kv down") },
			errText: "give back a use of the join token: kv down",
		},
		{
			name:    "when the token changes each time, it is an error",
			races:   100,
			errText: "changed 5 times",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer func() { s.kv.getErr, s.kv.updateErr, s.kv.beforeUpdate = nil, nil, nil }()
			token, made, err := s.store.Create(ctx, time.Hour, 2, nil)
			s.Require().NoError(err)
			key := "jointoken." + made.ID
			// The join took one of two uses.
			_, err = s.store.Consume(ctx, token)
			s.Require().NoError(err)
			races := tc.races
			s.kv.beforeUpdate = func() {
				if races == 0 {
					return
				}
				races--
				// A different join takes a use first.
				var t jointoken.Token
				s.Require().NoError(json.Unmarshal(s.kv.data[key].value, &t))
				t.UsesLeft--
				data, _ := json.Marshal(t)
				s.kv.data[key] = entry{value: data, rev: s.kv.data[key].rev + 1}
			}
			if tc.setup != nil {
				tc.setup(key)
			}
			id := made.ID
			if tc.id != "" {
				id = tc.id
			}

			err = s.store.Release(ctx, id)

			switch {
			case tc.wantErr != nil:
				s.ErrorIs(err, tc.wantErr)
				if tc.gone {
					s.NotContains(s.kv.data, key)
				}
			case tc.errText != "":
				s.ErrorContains(err, tc.errText)
			default:
				s.Require().NoError(err)
				var got jointoken.Token
				s.Require().NoError(json.Unmarshal(s.kv.data[key].value, &got))
				s.Equal(tc.wantLeft, got.UsesLeft)
			}
		})
	}
}

func (s *JoinTokenPublicTestSuite) TestListAndRevoke() {
	ctx := context.Background()
	got, err := s.store.List(ctx)
	s.Require().NoError(err)
	s.Empty(got, "an empty bucket lists none")

	_, first, err := s.store.Create(ctx, time.Hour, 1, nil)
	s.Require().NoError(err)
	s.now = s.now.Add(time.Minute)
	_, second, err := s.store.Create(ctx, time.Hour, 1, nil)
	s.Require().NoError(err)

	got, err = s.store.List(ctx)
	s.Require().NoError(err)
	s.Equal(
		[]string{first.ID, second.ID},
		[]string{got[0].ID, got[1].ID},
		"by when it was made",
	)

	// A token that a revoke removed after the keys were read is left out.
	s.kv.gone = []string{"jointoken.revoked"}
	got, err = s.store.List(ctx)
	s.Require().NoError(err)
	s.Len(got, 2)
	s.kv.gone = nil

	// A token that cannot be read is the error of the list, not left out.
	s.kv.data["jointoken.bad"] = entry{value: []byte("not json"), rev: 1}
	_, err = s.store.List(ctx)
	s.ErrorContains(err, "list the join token bad: read the join token")
	delete(s.kv.data, "jointoken.bad")

	// A token that expired admits no one: a list deletes it. A token with
	// no use left stays until it expires, so a use that a join gives back
	// counts; a delete that fails is the error.
	usedToken, used, err := s.store.Create(ctx, 2*time.Hour, 1, nil)
	s.Require().NoError(err)
	_, err = s.store.Consume(ctx, usedToken)
	s.Require().NoError(err)
	got, err = s.store.List(ctx)
	s.Require().NoError(err)
	s.Len(got, 3)
	s.Contains(s.kv.data, "jointoken."+used.ID)
	s.now = s.now.Add(150 * time.Minute)
	got, err = s.store.List(ctx)
	s.Require().NoError(err)
	s.Empty(got)
	s.NotContains(s.kv.data, "jointoken."+used.ID)
	s.NotContains(s.kv.data, "jointoken."+first.ID)
	s.now = s.now.Add(-60 * time.Minute)
	s.now = s.now.Add(-90 * time.Minute)
	_, first, err = s.store.Create(ctx, time.Hour, 1, nil)
	s.Require().NoError(err)
	_, second, err = s.store.Create(ctx, 2*time.Hour, 1, nil)
	s.Require().NoError(err)
	s.now = s.now.Add(90 * time.Minute)
	s.kv.delErr = errors.New("kv down")
	_, err = s.store.List(ctx)
	s.ErrorContains(err, "prune the join token "+first.ID+": kv down")
	s.kv.delErr = nil
	s.now = s.now.Add(-90 * time.Minute)

	s.Require().NoError(s.store.Revoke(ctx, first.ID))
	s.ErrorIs(s.store.Revoke(ctx, first.ID), jointoken.ErrInvalid, "a revoked token is gone")

	s.kv.delErr = errors.New("kv down")
	s.ErrorContains(s.store.Revoke(ctx, second.ID), "revoke the join token")

	s.kv.keysErr = errors.New("kv down")
	_, err = s.store.List(ctx)
	s.ErrorContains(err, "list the join tokens")
}

func (s *JoinTokenPublicTestSuite) TestID() {
	id, ok := jointoken.ID("osapi_jt_t1.c2VjcmV0")
	s.True(ok)
	s.Equal("t1", id)
	_, ok = jointoken.ID("not-a-token")
	s.False(ok)
}

func TestJoinTokenPublicTestSuite(t *testing.T) {
	suite.Run(t, new(JoinTokenPublicTestSuite))
}

// TestSpans: each operation of the store opens its span, which names the
// token's ID, never the token (osapi-io/osapi#1426).
func (s *JoinTokenPublicTestSuite) TestSpans() {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	defer otel.SetTracerProvider(previous)
	// A span opens under the request's, as in the controller.
	ctx, root := otel.Tracer("test").Start(context.Background(), "request")
	defer root.End()

	token, t, err := s.store.Create(ctx, time.Hour, 2, nil)
	s.Require().NoError(err)
	_, err = s.store.Consume(ctx, token)
	s.Require().NoError(err)
	_, err = s.store.List(ctx)
	s.Require().NoError(err)
	s.Require().NoError(s.store.Release(ctx, t.ID))
	s.Require().NoError(s.store.Revoke(ctx, t.ID))

	secret := token[strings.Index(token, ".")+1:]
	seen := map[string]bool{}
	for _, sp := range recorder.Ended() {
		seen[sp.Name()] = true
		for _, a := range sp.Attributes() {
			s.False(
				strings.Contains(a.Value.String(), secret),
				"%s holds the token in %s",
				sp.Name(),
				a.Key,
			)
		}
	}
	for _, name := range []string{"jointoken.create", "jointoken.consume", "jointoken.list", "jointoken.release", "jointoken.revoke"} {
		s.True(seen[name], name)
	}
}

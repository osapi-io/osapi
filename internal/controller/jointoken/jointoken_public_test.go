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
	"fmt"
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

// errReplicatedConflict is the error of an update at a revision that is not
// the last one on a replicated bucket while another write of the key is in
// progress: the server's error 10164 and jetstream.ErrKeyRevisionMismatch,
// with no ErrKeyExists.
var errReplicatedConflict = fmt.Errorf("%w: %w",
	&jetstream.APIError{Code: 400, ErrorCode: 10164, Description: "wrong last sequence"},
	jetstream.ErrKeyRevisionMismatch)

// entry is a value of the bucket and its revision.
type entry struct {
	jetstream.KeyValueEntry
	value []byte
	rev   uint64
}

func (e entry) Value() []byte    { return e.value }
func (e entry) Revision() uint64 { return e.rev }

// bucket is the enrollment bucket in memory, with an error to return for
// each call that a test sets. It is the second exception of
// CONTRIBUTING's Test doubles: a double with a real implementation of the
// behavior under test, a key-value store with revisions, so a test checks
// what the store keeps rather than the calls it gets.
type bucket struct {
	data                                          map[string]entry
	getErr, createErr, updateErr, delErr, keysErr error
	// beforeUpdate runs before each update, for a test of a race.
	beforeUpdate func()
	// conflictErr is the error of an update at a revision that is not the
	// last one: jetstream.ErrKeyExists when it is nil, as a bucket with one
	// replica gives it.
	conflictErr error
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
		if b.conflictErr != nil {
			return 0, b.conflictErr
		}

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
	s.reset()
}

// reset gives the suite an empty bucket, a store on it and the time of the
// store. A method whose rows each need their own bucket calls it in each
// row.
func (s *JoinTokenPublicTestSuite) reset() {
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
	// failRead fails the call of the random reader with number fail.
	failRead := func(fail int) func() {
		return func() {
			n := 0
			jointoken.SetRandRead(func(b []byte) (int, error) {
				n++
				if n == fail {
					return 0, errors.New("no entropy")
				}

				return rand.Read(b)
			})
		}
	}

	// pruned is the ID of the token that a create prunes.
	var pruned string

	tests := []struct {
		name         string
		setup        func()
		expires      time.Duration
		uses         int
		validateFunc func(token string, t jointoken.Token, err error)
	}{
		{
			name:    "when the bounds are valid, it stores the hash of the token",
			expires: time.Hour,
			uses:    2,
			validateFunc: func(token string, t jointoken.Token, err error) {
				s.Require().NoError(err)
				s.True(strings.HasPrefix(token, "osapi_jt_"+t.ID+"."))
				s.NotContains(
					string(s.kv.data["jointoken."+t.ID].value),
					strings.Split(token, ".")[1],
				)
				s.Equal(s.now.Add(time.Hour), t.ExpiresAt)
				s.Equal(2, t.UsesLeft)
			},
		},
		{
			name:    "when the bucket fails, it returns the error",
			setup:   func() { s.kv.createErr = errors.New("kv down") },
			expires: time.Hour,
			uses:    1,
			validateFunc: func(_ string, _ jointoken.Token, err error) {
				s.ErrorContains(err, "store the join token")
			},
		},
		{
			name: "when a token admits no one, the create prunes it",
			setup: func() {
				_, old, err := s.store.Create(context.Background(), time.Hour, 1, nil)
				s.Require().NoError(err)
				pruned = old.ID
				s.now = s.now.Add(2 * time.Hour)
			},
			expires: time.Hour,
			uses:    1,
			validateFunc: func(_ string, _ jointoken.Token, err error) {
				s.Require().NoError(err)
				s.NotContains(s.kv.data, "jointoken."+pruned)
			},
		},
		{
			name: "when the prune cannot list the tokens, it returns the error",
			setup: func() {
				_, _, err := s.store.Create(context.Background(), time.Hour, 1, nil)
				s.Require().NoError(err)
				s.kv.keysErr = errors.New("kv down")
			},
			expires: time.Hour,
			uses:    1,
			validateFunc: func(_ string, _ jointoken.Token, err error) {
				s.ErrorContains(err, "list the join tokens")
			},
		},
		{
			name:    "when it has no uses, it is out of bounds",
			expires: time.Hour,
			validateFunc: func(_ string, _ jointoken.Token, err error) {
				s.ErrorIs(err, jointoken.ErrBounds)
			},
		},
		{
			name: "when it has no time, it is out of bounds",
			uses: 1,
			validateFunc: func(_ string, _ jointoken.Token, err error) {
				s.ErrorIs(err, jointoken.ErrBounds)
			},
		},
		{
			name:    "when its time is before now, it is out of bounds",
			expires: -time.Hour,
			uses:    1,
			validateFunc: func(_ string, _ jointoken.Token, err error) {
				s.ErrorIs(err, jointoken.ErrBounds)
			},
		},
		{
			name:    "when the ID cannot be made, it returns the error",
			setup:   failRead(1),
			expires: time.Hour,
			uses:    1,
			validateFunc: func(_ string, _ jointoken.Token, err error) {
				s.ErrorContains(err, "make a join token")
			},
		},
		{
			name:    "when the secret cannot be made, it returns the error",
			setup:   failRead(2),
			expires: time.Hour,
			uses:    1,
			validateFunc: func(_ string, _ jointoken.Token, err error) {
				s.ErrorContains(err, "make a join token")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.reset()
			s.T().Cleanup(func() { jointoken.SetRandRead(rand.Read) })
			if tt.setup != nil {
				tt.setup()
			}
			tt.validateFunc(s.store.Create(
				context.Background(),
				tt.expires,
				tt.uses,
				map[string]string{"group": "web"},
			))
		})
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
		name  string
		token string
		setup func()
		// uses makes the row its own token with that many uses.
		uses int
		// races is how many times a different join takes a use first.
		races   int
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
		{
			name:  "when a join loses the swap, it takes the next use",
			uses:  2,
			races: 1,
		},
		{
			name:  "when a join loses the swap on a replicated bucket, it takes the next use",
			setup: func() { s.kv.conflictErr = errReplicatedConflict },
			uses:  2,
			races: 1,
		},
		{
			name:    "when a join loses the swap for the last use, it is ErrUsed",
			uses:    1,
			races:   1,
			wantErr: jointoken.ErrUsed,
		},
		{
			name:    "when a join loses the swap each time, it is an error",
			uses:    100,
			races:   100,
			errText: "changed 5 times during the join",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			now := s.now
			defer func() {
				s.kv.getErr, s.kv.updateErr, s.kv.beforeUpdate, s.now = nil, nil, nil, now
				s.kv.conflictErr = nil
			}()
			if tc.setup != nil {
				tc.setup()
			}
			token := tc.token
			if tc.uses > 0 {
				made, created, createErr := s.store.Create(ctx, time.Hour, tc.uses, nil)
				s.Require().NoError(createErr)
				token = made
				key := "jointoken." + created.ID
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
					data, err := json.Marshal(t)
					s.Require().NoError(err)
					s.kv.data[key] = entry{value: data, rev: s.kv.data[key].rev + 1}
				}
			}

			t, err := s.store.Consume(ctx, token)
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
				data, err := json.Marshal(t)
				s.Require().NoError(err)
				s.kv.data[key] = entry{value: data, rev: e.rev + 1}
				_, err = s.store.List(ctx)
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
			name:     "when a join takes a use during the give back on a replicated bucket, the use still comes back",
			setup:    func(string) { s.kv.conflictErr = errReplicatedConflict },
			races:    1,
			wantLeft: 1,
		},
		{
			name:    "when the token changes each time, it is an error",
			races:   100,
			errText: "changed 5 times",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer func() {
				s.kv.getErr, s.kv.updateErr, s.kv.beforeUpdate = nil, nil, nil
				s.kv.conflictErr = nil
			}()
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
				data, err := json.Marshal(t)
				s.Require().NoError(err)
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

// twoTokens makes two tokens, a minute apart, and returns their IDs.
func (s *JoinTokenPublicTestSuite) twoTokens() (string, string) {
	ctx := context.Background()
	_, first, err := s.store.Create(ctx, time.Hour, 1, nil)
	s.Require().NoError(err)
	s.now = s.now.Add(time.Minute)
	_, second, err := s.store.Create(ctx, time.Hour, 1, nil)
	s.Require().NoError(err)

	return first.ID, second.ID
}

func (s *JoinTokenPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		setup        func() []string
		validateFunc func(got []jointoken.Token, err error, ids []string)
	}{
		{
			name:  "when the bucket is empty, it lists none",
			setup: func() []string { return nil },
			validateFunc: func(got []jointoken.Token, err error, _ []string) {
				s.Require().NoError(err)
				s.Empty(got)
			},
		},
		{
			name: "when it has tokens, it lists them by when they were made",
			setup: func() []string {
				first, second := s.twoTokens()
				return []string{first, second}
			},
			validateFunc: func(got []jointoken.Token, err error, ids []string) {
				s.Require().NoError(err)
				s.Require().Len(got, 2)
				s.Equal(ids, []string{got[0].ID, got[1].ID})
			},
		},
		{
			name: "when a token was revoked after the keys were read, it leaves it out",
			setup: func() []string {
				first, second := s.twoTokens()
				s.kv.gone = []string{"jointoken.revoked"}
				return []string{first, second}
			},
			validateFunc: func(got []jointoken.Token, err error, ids []string) {
				s.Require().NoError(err)
				s.Require().Len(got, 2)
				s.Equal(ids, []string{got[0].ID, got[1].ID})
			},
		},
		{
			name: "when a token cannot be read, it returns the error",
			setup: func() []string {
				s.twoTokens()
				s.kv.data["jointoken.bad"] = entry{value: []byte("not json"), rev: 1}
				return nil
			},
			validateFunc: func(_ []jointoken.Token, err error, _ []string) {
				s.ErrorContains(err, "list the join token bad: read the join token")
			},
		},
		{
			// A use that a join gives back counts, so the token stays.
			name: "when a token has no use left and has not expired, it keeps it",
			setup: func() []string {
				ctx := context.Background()
				token, used, err := s.store.Create(ctx, 2*time.Hour, 1, nil)
				s.Require().NoError(err)
				_, err = s.store.Consume(ctx, token)
				s.Require().NoError(err)
				return []string{used.ID}
			},
			validateFunc: func(got []jointoken.Token, err error, ids []string) {
				s.Require().NoError(err)
				s.Require().Len(got, 1)
				s.Equal(ids[0], got[0].ID)
				s.Contains(s.kv.data, "jointoken."+ids[0])
			},
		},
		{
			name: "when a token expired, it deletes it",
			setup: func() []string {
				_, t, err := s.store.Create(context.Background(), time.Hour, 1, nil)
				s.Require().NoError(err)
				s.now = s.now.Add(90 * time.Minute)
				return []string{t.ID}
			},
			validateFunc: func(got []jointoken.Token, err error, ids []string) {
				s.Require().NoError(err)
				s.Empty(got)
				s.NotContains(s.kv.data, "jointoken."+ids[0])
			},
		},
		{
			name: "when an expired token cannot be deleted, it returns the error",
			setup: func() []string {
				_, t, err := s.store.Create(context.Background(), time.Hour, 1, nil)
				s.Require().NoError(err)
				s.now = s.now.Add(90 * time.Minute)
				s.kv.delErr = errors.New("kv down")
				return []string{t.ID}
			},
			validateFunc: func(_ []jointoken.Token, err error, ids []string) {
				s.ErrorContains(err, "prune the join token "+ids[0]+": kv down")
			},
		},
		{
			name: "when the bucket cannot list, it returns the error",
			setup: func() []string {
				s.kv.keysErr = errors.New("kv down")
				return nil
			},
			validateFunc: func(_ []jointoken.Token, err error, _ []string) {
				s.ErrorContains(err, "list the join tokens")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.reset()
			ids := tt.setup()
			got, err := s.store.List(context.Background())
			tt.validateFunc(got, err, ids)
		})
	}
}

func (s *JoinTokenPublicTestSuite) TestRevoke() {
	tests := []struct {
		name string
		// setup makes the tokens, and returns the ID to revoke.
		setup        func() string
		validateFunc func(err error)
	}{
		{
			name: "when the token exists, it revokes it",
			setup: func() string {
				first, _ := s.twoTokens()
				return first
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the token was revoked, it is gone",
			setup: func() string {
				first, _ := s.twoTokens()
				s.Require().NoError(s.store.Revoke(context.Background(), first))
				return first
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, jointoken.ErrInvalid)
			},
		},
		{
			name: "when the bucket cannot delete, it returns the error",
			setup: func() string {
				_, second := s.twoTokens()
				s.kv.delErr = errors.New("kv down")
				return second
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "revoke the join token")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.reset()
			tt.validateFunc(s.store.Revoke(context.Background(), tt.setup()))
		})
	}
}

func (s *JoinTokenPublicTestSuite) TestID() {
	tests := []struct {
		name   string
		token  string
		wantID string
		wantOK bool
	}{
		{
			name:   "when the token has an ID, it is the ID",
			token:  "osapi_jt_t1.c2VjcmV0",
			wantID: "t1",
			wantOK: true,
		},
		{name: "when the text is not a token, it has no ID", token: "not-a-token"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			id, ok := jointoken.ID(tc.token)
			s.Equal(tc.wantOK, ok)
			s.Equal(tc.wantID, id)
		})
	}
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

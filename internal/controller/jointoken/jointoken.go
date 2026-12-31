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

// Package jointoken is the store of join tokens: a token that admits an
// agent at its join (osapi-io/osapi#1313). The controller keeps a hash of
// each token in its enrollment bucket, never the token, with its expiry, the
// number of uses that it has left and the labels that an agent that uses it
// gets. Consume, which the join calls, takes one use, and Release gives it
// back when the join cannot admit.
package jointoken

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// prefix is the prefix of a token's key in the enrollment bucket.
const prefix = "jointoken."

// tokenPrefix starts each token, so a person and a scanner of secrets know
// one when they see it.
const tokenPrefix = "osapi_jt_"

// The causes of a token that does not admit.
var (
	// ErrInvalid is a token that the controller does not have: unknown,
	// revoked, or malformed.
	ErrInvalid = errors.New("join token is not valid")
	// ErrExpired is a token past its expiry.
	ErrExpired = errors.New("join token has expired")
	// ErrUsed is a token with no use left.
	ErrUsed = errors.New("join token has no use left")
)

// consumeTries is how many times Consume reads the token again when a
// different join took a use at the same time.
const consumeTries = 5

// KV is what the store needs of the enrollment bucket.
type KV interface {
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	KVCreate(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	KVUpdate(
		ctx context.Context,
		bucket string,
		key string,
		value []byte,
		revision uint64,
	) (uint64, error)
	KVDelete(ctx context.Context, bucket string, key string) error
	KVKeys(ctx context.Context, bucket string, filters ...string) ([]string, error)
}

// Token is what the controller keeps of a join token.
type Token struct {
	// ID names the token in list and revoke. It is not secret.
	ID string `json:"id"`
	// Hash is the SHA-256 of the secret part of the token, in hex.
	Hash string `json:"hash"`
	// CreatedAt is when it was made.
	CreatedAt time.Time `json:"created_at"`
	// ExpiresAt is when it stops admitting.
	ExpiresAt time.Time `json:"expires_at"`
	// UsesLeft is how many more agents it admits.
	UsesLeft int `json:"uses_left"`
	// Labels are the labels that an agent that joins with it gets.
	Labels map[string]string `json:"labels,omitempty"`
}

// Store keeps the join tokens in bucket.
type Store struct {
	KV     KV
	Bucket string
	// Now is the time, for a test to replace.
	Now func() time.Time
}

// randRead is rand.Read, for a test to replace.
var randRead = rand.Read

// Create makes a token that admits uses agents until expires has passed, and
// gives each the labels. It returns the token, which it does not keep, and
// what it keeps. The rules of join token create's input hold uses, expires
// and labels.
func (s Store) create(
	ctx context.Context,
	expires time.Duration,
	uses int,
	labels map[string]string,
) (string, Token, error) {
	// Each create prunes the tokens that admit no one, so the bucket does
	// not keep every token ever made.
	if _, err := s.list(ctx); err != nil {
		return "", Token{}, err
	}
	id := make([]byte, 4)
	secret := make([]byte, 32)
	if _, err := randRead(id); err != nil {
		return "", Token{}, fmt.Errorf("make a join token: %w", err)
	}
	if _, err := randRead(secret); err != nil {
		return "", Token{}, fmt.Errorf("make a join token: %w", err)
	}
	now := s.Now()
	t := Token{
		ID:        hex.EncodeToString(id),
		Hash:      hash(secret),
		CreatedAt: now,
		ExpiresAt: now.Add(expires),
		UsesLeft:  uses,
		Labels:    labels,
	}
	data, _ := json.Marshal(t)
	if _, err := s.KV.KVCreate(ctx, s.Bucket, prefix+t.ID, data); err != nil {
		return "", Token{}, fmt.Errorf("store the join token: %w", err)
	}

	return tokenPrefix + t.ID + "." + base64.RawURLEncoding.EncodeToString(secret), t, nil
}

// List is each token that the controller keeps, by when it was made. A
// token that expired admits no one, so list deletes it. A token with no use
// left stays until it expires: a join that took its last use and then
// could not admit gives the use back (Release), and nats-client has no
// delete at a revision, so a delete could remove that use. Each token
// expires, so the bucket still does not keep every token.
func (s Store) list(
	ctx context.Context,
) ([]Token, error) {
	keys, err := s.KV.KVKeys(ctx, s.Bucket, prefix+">")
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil, fmt.Errorf("list the join tokens: %w", err)
	}
	out := []Token{}
	for _, k := range keys {
		id := strings.TrimPrefix(k, prefix)
		t, _, err := s.get(ctx, id)
		if errors.Is(err, ErrInvalid) {
			// A revoke between the keys and the read.
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("list the join token %s: %w", id, err)
		}
		if !s.Now().Before(t.ExpiresAt) {
			if err := s.KV.KVDelete(ctx, s.Bucket, k); err != nil {
				return nil, fmt.Errorf("prune the join token %s: %w", t.ID, err)
			}

			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })

	return out, nil
}

// Revoke removes the token id, so it admits no agent.
func (s Store) revoke(
	ctx context.Context,
	id string,
) error {
	if _, _, err := s.get(ctx, id); err != nil {
		return err
	}
	if err := s.KV.KVDelete(ctx, s.Bucket, prefix+id); err != nil {
		return fmt.Errorf("revoke the join token: %w", err)
	}

	return nil
}

// Consume checks token, and takes one of its uses: ErrInvalid, ErrExpired
// or ErrUsed when it does not admit. Two joins at once cannot both take the
// last use: the update is a compare and swap on the revision. The join that
// loses the swap reads the token again, so it takes the next use, or gets
// ErrUsed when none is left.
func (s Store) consume(
	ctx context.Context,
	token string,
) (Token, error) {
	for range consumeTries {
		t, rev, err := s.check(ctx, token)
		if err != nil {
			return Token{}, err
		}
		t.UsesLeft--
		data, _ := json.Marshal(t)
		_, err = s.KV.KVUpdate(ctx, s.Bucket, prefix+t.ID, data, rev)
		if err == nil {
			return t, nil
		}
		if !kvconflict.Is(err) {
			return Token{}, fmt.Errorf("take a use of the join token: %w", err)
		}
	}

	return Token{}, fmt.Errorf(
		"take a use of the join token: it changed %d times during the join",
		consumeTries)
}

// release gives back one use of the token id: a join that took the use and
// then could not admit its machine. Like consume, the update is a compare and
// swap, so a join that takes a use at the same time keeps its use. A token
// that is gone was revoked, or expired and was pruned: release does not make
// it again, because a revoke must stop each join.
func (s Store) release(
	ctx context.Context,
	id string,
) error {
	for range consumeTries {
		t, rev, err := s.get(ctx, id)
		if err != nil {
			return err
		}
		t.UsesLeft++
		data, _ := json.Marshal(t)
		_, err = s.KV.KVUpdate(ctx, s.Bucket, prefix+t.ID, data, rev)
		if err == nil {
			return nil
		}
		if !kvconflict.Is(err) {
			return fmt.Errorf("give back a use of the join token: %w", err)
		}
	}

	return fmt.Errorf(
		"give back a use of the join token: it changed %d times",
		consumeTries)
}

// check is the token, and its revision, when it admits now: ErrInvalid,
// ErrExpired or ErrUsed when it does not. It takes no use. A join has no
// form, so the store checks its token: the token authorizes the join.
func (s Store) check(
	ctx context.Context,
	token string,
) (Token, uint64, error) {
	id, secret, ok := parse(token)
	if !ok {
		return Token{}, 0, ErrInvalid
	}
	t, rev, err := s.get(ctx, id)
	if err != nil {
		return Token{}, 0, err
	}
	if subtle.ConstantTimeCompare([]byte(t.Hash), []byte(hash(secret))) != 1 {
		return Token{}, 0, ErrInvalid
	}
	if !s.Now().Before(t.ExpiresAt) {
		return Token{}, 0, ErrExpired
	}
	if t.UsesLeft < 1 {
		return Token{}, 0, ErrUsed
	}

	return t, rev, nil
}

// get is the token id and its revision; ErrInvalid when there is none.
func (s Store) get(
	ctx context.Context,
	id string,
) (Token, uint64, error) {
	e, err := s.KV.KVGet(ctx, s.Bucket, prefix+id)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return Token{}, 0, ErrInvalid
	}
	if err != nil {
		return Token{}, 0, fmt.Errorf("read the join token: %w", err)
	}
	var t Token
	if err := json.Unmarshal(e.Value(), &t); err != nil {
		return Token{}, 0, fmt.Errorf("read the join token: %w", err)
	}

	return t, e.Revision(), nil
}

// ID is the ID of token, which is not secret, and whether token has the
// form of a join token.
func ID(
	token string,
) (string, bool) {
	id, _, ok := parse(token)

	return id, ok
}

// parse splits a token into its ID and its secret.
func parse(
	token string,
) (string, []byte, bool) {
	rest, ok := strings.CutPrefix(token, tokenPrefix)
	if !ok {
		return "", nil, false
	}
	id, enc, ok := strings.Cut(rest, ".")
	if !ok || id == "" {
		return "", nil, false
	}
	secret, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || len(secret) == 0 {
		return "", nil, false
	}

	return id, secret, true
}

// hash is the SHA-256 of secret, in hex.
func hash(
	secret []byte,
) string {
	sum := sha256.Sum256(secret)

	return hex.EncodeToString(sum[:])
}

// Create makes a token, in a jointoken.create span that names its ID. The
// span never holds the token.
func (s Store) Create(
	ctx context.Context,
	expires time.Duration,
	uses int,
	labels map[string]string,
) (string, Token, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "jointoken.create",
		trace.WithAttributes(
			attribute.Int("osapi.jointoken.uses", uses),
		),
	)
	defer span.End()
	token, t, err := s.create(ctx, expires, uses, labels)
	span.SetAttributes(attribute.String("osapi.jointoken.id", t.ID))

	return token, t, opspan.Status(span, err)
}

// List is each token, in a jointoken.list span.
func (s Store) List(
	ctx context.Context,
) ([]Token, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "jointoken.list")
	defer span.End()
	tokens, err := s.list(ctx)

	return tokens, opspan.Status(span, err)
}

// Revoke removes the token with id, in a jointoken.revoke span.
func (s Store) Revoke(
	ctx context.Context,
	id string,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "jointoken.revoke",
		trace.WithAttributes(
			attribute.String("osapi.jointoken.id", id),
		),
	)
	defer span.End()

	return opspan.Status(span, s.revoke(ctx, id))
}

// Consume takes a use of token, in a jointoken.consume span that names the
// token's ID, never the token.
func (s Store) Consume(
	ctx context.Context,
	token string,
) (Token, error) {
	id, _ := ID(token)
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "jointoken.consume",
		trace.WithAttributes(
			attribute.String("osapi.jointoken.id", id),
		),
	)
	defer span.End()
	t, err := s.consume(ctx, token)

	return t, opspan.Status(span, err)
}

// Release gives back a use of the token id, in a jointoken.release span
// that names the ID.
func (s Store) Release(
	ctx context.Context,
	id string,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "jointoken.release",
		trace.WithAttributes(
			attribute.String("osapi.jointoken.id", id),
		),
	)
	defer span.End()

	return opspan.Status(span, s.release(ctx, id))
}

// Check is token when it admits now, in a jointoken.check span that names
// the token's ID, never the token. It takes no use: the auth callout checks
// a token at each connection of its join.
func (s Store) Check(
	ctx context.Context,
	token string,
) (Token, error) {
	id, _ := ID(token)
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "jointoken.check",
		trace.WithAttributes(
			attribute.String("osapi.jointoken.id", id),
		),
	)
	defer span.End()
	t, _, err := s.check(ctx, token)

	return t, opspan.Status(span, err)
}

// tracerName is the tracer of the join token store.
const tracerName = "osapi-jointoken"

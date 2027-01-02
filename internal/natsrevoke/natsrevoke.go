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

// Package natsrevoke cuts the NATS user of a machine from a NATS server in
// operator mode at once. It adds the user's key to the revocations of
// osapi's account, signs the account again with an operator signing key,
// and sends it to the server as a user of the system account. The server
// closes each connection of the user, and refuses each JWT of the user that
// was issued before the revocation.
//
// The server keeps the account that it gets in memory only: at its next
// start it has the account of its resolver file again. Thus the revocations
// are records in KV, and the revocation reconciler of the controller calls
// Send each minute, which sends the account again while any revocation is
// left.
package natsrevoke

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nkeys"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// hostFS is the filesystem of the host, which the package reads and
// writes.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// kvPrefix keys each revocation by the user's public key: its time, and
// the time after which no JWT of the user that it refuses is valid, when that
// time is known.
const kvPrefix = "natsrevoked."

// expiresPrefix keys, by the user's public key, the latest expiry of a JWT
// that the controller minted for the user. Zero is a JWT that can have no
// expiry.
const expiresPrefix = "natsexpires."

// KV is the store of the revocations.
type KV interface {
	KVPut(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	KVDelete(ctx context.Context, bucket string, key string) error
	KVKeys(ctx context.Context, bucket string, filters ...string) ([]string, error)
}

// Conn sends a request to the NATS server as a user of the system account.
// A *natsclient.Client is one.
type Conn interface {
	Request(ctx context.Context, subject string, data []byte) (*nats.Msg, error)
}

// Config is what a Revoker needs.
type Config struct {
	KV     KV
	Bucket string
	Conn   Conn
	// Signer is a signing key of the operator: the server takes an
	// account that the operator or one of its signing keys signed.
	Signer nkeys.KeyPair
	// AccountJWTFile is the JWT of osapi's account, as the server has it.
	// Each send reads it again, so an account that an operator update
	// signed again keeps its new permissions.
	AccountJWTFile string
	// Audit is the audit log, which has each revocation that the revoker
	// removes, or nil.
	Audit  audit.Writer
	Logger *slog.Logger
}

// Revoker revokes NATS users.
type Revoker struct {
	cfg Config
	// mu keeps the sends in order: a send with fewer revocations must not
	// replace one with more.
	mu sync.Mutex
	// sent is the account that the last send had, and the JWT that it
	// sent: the same account is sent with the same JWT, which the server
	// takes as no change.
	sentKey  string
	sentJWT  string
	sentSubj string
	// sizeMu holds size, count and prev, which the heartbeat reads while a
	// send waits for the server.
	sizeMu sync.Mutex
	// size is the size of the account that the last send signed, above
	// jwt.MaxTokenSize when it was too large to sign, and count is its
	// revocations.
	size, count int
	// prev is the condition of the last call of Conditions.
	prev *job.Condition
}

// nearSize is the size of the account JWT from which RevocationsNear is
// true: 80 percent of the most that NATS takes, about 9,000 revocations, so
// an operator has time before a send fails.
const nearSize = jwt.MaxTokenSize * 8 / 10

// nowFn is the time. Tests swap it.
var nowFn = time.Now

// New is a Revoker of cfg.
func New(
	cfg Config,
) *Revoker {
	cfg.Logger = cfg.Logger.With(slog.String("subsystem", "controller.revocation"))

	return &Revoker{cfg: cfg}
}

// Minted records, before a JWT of userKey is signed, that the JWT expires at
// expires. A revocation of the user stays until the latest such time. first
// is the JWT of a join, the first JWT of its user. A later JWT of a user with
// no record is of a user from before the records, whose JWT can have no
// expiry: its revocation stays.
func Minted(
	ctx context.Context,
	kv KV,
	bucket string,
	userKey string,
	expires time.Time,
	first bool,
) error {
	key := expiresPrefix + userKey
	next := expires.Unix()
	entry, err := kv.KVGet(ctx, bucket, key)
	switch {
	case errors.Is(err, jetstream.ErrKeyNotFound):
		if !first {
			next = 0
		}
	case err != nil:
		return fmt.Errorf("read the expiry of %s: %w", userKey, err)
	default:
		prev, err := strconv.ParseInt(string(bytes.TrimSpace(entry.Value())), 10, 64)
		switch {
		case err != nil:
			next = 0
		case prev == 0 || prev >= next:
			return nil
		}
	}
	if _, err := kv.KVPut(ctx, bucket, key, []byte(strconv.FormatInt(next, 10))); err != nil {
		return fmt.Errorf("record the expiry of %s: %w", userKey, err)
	}

	return nil
}

// Revoke records that each JWT of the user key that was issued until now is
// revoked, with the latest expiry of those JWTs, and sends the account to the
// server. Only a record that is not written is an error: a send that fails,
// the next Send sends again.
func (r *Revoker) Revoke(
	ctx context.Context,
	userKey string,
) error {
	if !nkeys.IsValidPublicUserKey(userKey) {
		return fmt.Errorf("%q is not a user public key (U...)", userKey)
	}
	record := strconv.FormatInt(nowFn().Unix(), 10)
	entry, err := r.cfg.KV.KVGet(ctx, r.cfg.Bucket, expiresPrefix+userKey)
	switch {
	case err == nil:
		record += " " + string(bytes.TrimSpace(entry.Value()))
	case !errors.Is(err, jetstream.ErrKeyNotFound):
		return fmt.Errorf("read the expiry of %s: %w", userKey, err)
	}
	if _, err := r.cfg.KV.KVPut(ctx, r.cfg.Bucket, kvPrefix+userKey, []byte(record)); err != nil {
		return fmt.Errorf("record the revocation of %s: %w", userKey, err)
	}
	if err := r.Send(ctx); err != nil {
		r.cfg.Logger.Warn("failed to send the revocation to the NATS server; it is sent again",
			slog.String("user", userKey),
			slog.String("error", err.Error()),
		)
	}

	return nil
}

// Send sends osapi's account, with each revocation whose JWTs can still be
// valid, to the server. With no revocation, it sends nothing, or the account
// with none one time after the last revocation expires: the server then
// has the account of its resolver file.
func (r *Revoker) Send(
	ctx context.Context,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	revoked, err := r.revocations(ctx)
	if err != nil {
		return err
	}
	if len(revoked) == 0 {
		r.measured(0, 0)
	}
	if len(revoked) == 0 && r.sentKey == "" {
		return nil
	}
	raw, err := avfs.ReadFile(hostFS, r.cfg.AccountJWTFile)
	if err != nil {
		return fmt.Errorf("read the account: %w", err)
	}
	account := strings.TrimSpace(string(raw))
	key := account + "\n" + revocationKey(revoked)
	switch {
	case key == r.sentKey && len(revoked) == 0:
		// The server has the account with no revocation, as its resolver
		// file has it: a server that starts again needs nothing.
		return nil
	case key == r.sentKey:
		return r.send(ctx, r.sentSubj, r.sentJWT)
	}
	ac, err := jwt.DecodeAccountClaims(account)
	if err != nil {
		return fmt.Errorf("decode the account: %w", err)
	}
	for user, at := range revoked {
		ac.RevokeAt(user, time.Unix(at, 0))
	}
	signed, err := ac.Encode(r.cfg.Signer)
	if errors.Is(err, jwt.ErrTokenTooLarge) {
		r.measured(jwt.MaxTokenSize+1, len(revoked))
	}
	if err != nil {
		return fmt.Errorf("sign the account: %w", err)
	}
	r.measured(len(signed), len(revoked))
	if err := r.send(ctx, ac.Subject, signed); err != nil {
		return err
	}
	r.sentKey, r.sentJWT, r.sentSubj = key, signed, ac.Subject

	return nil
}

// measured records the size of the account that a send signed, and its
// count of revocations.
func (r *Revoker) measured(
	size int,
	count int,
) {
	r.sizeMu.Lock()
	defer r.sizeMu.Unlock()
	r.size, r.count = size, count
}

// Conditions is RevocationsNear: true while the account that the last send
// signed is nearSize or more, or was too large to sign. Each revocation
// stays until the last JWT that it refuses expires.
func (r *Revoker) Conditions(
	_ context.Context,
) []job.Condition {
	r.sizeMu.Lock()
	defer r.sizeMu.Unlock()
	c := job.Condition{
		Type:               types.ConditionRevocationsNear,
		Status:             r.size >= nearSize,
		LastTransitionTime: nowFn(),
	}
	switch {
	case r.size > jwt.MaxTokenSize:
		c.Reason = fmt.Sprintf("the account of osapi with %d revocations of NATS users is "+
			"larger than the %d bytes that NATS takes, so the server does not get them",
			r.count, jwt.MaxTokenSize)
	case c.Status:
		c.Reason = fmt.Sprintf("the account of osapi with %d revocations of NATS users is "+
			"%d of the %d bytes that NATS takes", r.count, r.size, jwt.MaxTokenSize)
	}
	if r.prev != nil && r.prev.Status == c.Status {
		c.LastTransitionTime = r.prev.LastTransitionTime
	}
	r.prev = &c

	return []job.Condition{c}
}

// revocations is the time of each revocation whose JWTs can still be valid.
// It removes the others, and the expiry of their users.
func (r *Revoker) revocations(
	ctx context.Context,
) (map[string]int64, error) {
	keys, err := r.cfg.KV.KVKeys(ctx, r.cfg.Bucket, kvPrefix+">")
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil, fmt.Errorf("list the revocations: %w", err)
	}
	now := nowFn()
	out := map[string]int64{}
	for _, k := range keys {
		entry, err := r.cfg.KV.KVGet(ctx, r.cfg.Bucket, k)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", k, err)
		}
		// A record with the time alone has no known expiry, and stays.
		at, expires, err := parseRevocation(entry.Value())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		user := strings.TrimPrefix(k, kvPrefix)
		if expires > 0 && now.Unix() > expires {
			for _, key := range []string{k, expiresPrefix + user} {
				if err := r.cfg.KV.KVDelete(ctx, r.cfg.Bucket, key); err != nil {
					return nil, fmt.Errorf("remove %s: %w", key, err)
				}
			}
			r.audit(ctx, user, at, expires)

			continue
		}
		out[user] = at
	}

	return out, nil
}

// parseRevocation is the time of a revocation record, and the expiry of the
// last JWT that it refuses, or zero when the record has none.
func parseRevocation(
	value []byte,
) (int64, int64, error) {
	at, expires, _ := strings.Cut(string(bytes.TrimSpace(value)), " ")
	t, err := strconv.ParseInt(at, 10, 64)
	if err != nil || expires == "" {
		return t, 0, err
	}
	e, err := strconv.ParseInt(expires, 10, 64)

	return t, e, err
}

// audit writes the entry of the revocation of user, from the time at, whose
// last JWT expired at expires, that the revoker removed. Two controllers can remove the same revocation
// at the same time, and then each one writes an entry. A write that fails
// is a warning: the revocation is already removed.
func (r *Revoker) audit(
	ctx context.Context,
	user string,
	at int64,
	expires int64,
) {
	if r.cfg.Audit == nil {
		return
	}
	e := audit.Change(ctx, audit.ActorSystem, "jwt_expiry", "nats.revocation.remove", user,
		http.StatusOK, "revoked_at="+time.Unix(at, 0).UTC().Format(time.RFC3339)+
			" expires_at="+time.Unix(expires, 0).UTC().Format(time.RFC3339))
	// The revocation is already removed, so its entry is written also
	// when ctx ends.
	if err := r.cfg.Audit.Write(context.WithoutCancel(ctx), e); err != nil {
		r.cfg.Logger.Warn("failed to write an audit entry",
			slog.String("action", e.Action),
			slog.String("error", err.Error()),
		)
	}
}

// revocationKey is revoked in a fixed order.
func revocationKey(
	revoked map[string]int64,
) string {
	users := make([]string, 0, len(revoked))
	for u := range revoked {
		users = append(users, u)
	}
	slices.Sort(users)
	var b strings.Builder
	for _, u := range users {
		fmt.Fprintf(&b, "%s=%d\n", u, revoked[u])
	}

	return b.String()
}

// reply is the server's answer to an account that it was sent.
type reply struct {
	Data *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"data"`
	Error *struct {
		Code        int    `json:"code"`
		Description string `json:"description"`
	} `json:"error"`
}

// requestTimeout bounds a send whose ctx has no deadline.
const requestTimeout = 10 * time.Second

// send sends signed, the JWT of the account with the public key account, to
// the server, and waits for its reply until the deadline of ctx, or
// requestTimeout when ctx has none.
func (r *Revoker) send(
	ctx context.Context,
	account string,
	signed string,
) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, requestTimeout)
		defer cancel()
	}
	msg, err := r.cfg.Conn.Request(ctx, ClaimsUpdateSubject(account), []byte(signed))
	if err != nil {
		return fmt.Errorf("send the account: %w", err)
	}
	var rep reply
	if err := json.Unmarshal(msg.Data, &rep); err != nil {
		return fmt.Errorf("the server's reply: %w", err)
	}
	switch {
	case rep.Error != nil:
		return fmt.Errorf("the server refused the account: %s", rep.Error.Description)
	case rep.Data == nil || rep.Data.Code != 200:
		return fmt.Errorf("the server did not take the account: %s", msg.Data)
	}

	return nil
}

// ClaimsUpdateSubject is the subject of the system account that a NATS
// server in operator mode takes a new JWT of account on.
func ClaimsUpdateSubject(
	account string,
) string {
	return "$SYS.REQ.ACCOUNT." + account + ".CLAIMS.UPDATE"
}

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

package natsrevoke_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/jwt/v2"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/config"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/natsrevoke"
	"github.com/osapi-io/osapi/internal/natsrevoke/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const bucket = "enrollment"

type NatsRevokePublicTestSuite struct {
	suite.Suite
	ctrl *gomock.Controller
	dir  string
	now  time.Time
}

func TestNatsRevokePublicTestSuite(t *testing.T) {
	suite.Run(t, new(NatsRevokePublicTestSuite))
}

func (s *NatsRevokePublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.dir = s.T().TempDir()
	s.now = time.Unix(1_800_000_000, 0)
	natsrevoke.SetNowFn(func() time.Time { return s.now })
}

func (s *NatsRevokePublicTestSuite) TearDownTest() {
	natsrevoke.ResetNowFn()
}

// memKV is a KV of a map, for a test that needs the store to keep what it
// is given.
type memKV struct {
	mu   sync.Mutex
	m    map[string][]byte
	ctrl *gomock.Controller
}

func (s *NatsRevokePublicTestSuite) memKV() (*mocks.MockKV, *memKV) {
	store := &memKV{m: map[string][]byte{}, ctrl: s.ctrl}
	kv := mocks.NewMockKV(s.ctrl)
	kv.EXPECT().KVPut(gomock.Any(), bucket, gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _, k string, v []byte) (uint64, error) {
			store.mu.Lock()
			defer store.mu.Unlock()
			store.m[k] = v

			return 1, nil
		}).AnyTimes()
	kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, filters ...string) ([]string, error) {
			store.mu.Lock()
			defer store.mu.Unlock()
			keys := make([]string, 0, len(store.m))
			for k := range store.m {
				if len(filters) == 0 || strings.HasPrefix(k, strings.TrimSuffix(filters[0], ">")) {
					keys = append(keys, k)
				}
			}
			if len(keys) == 0 {
				return nil, jetstream.ErrNoKeysFound
			}
			sort.Strings(keys)

			return keys, nil
		}).AnyTimes()
	kv.EXPECT().KVGet(gomock.Any(), bucket, gomock.Any()).
		DoAndReturn(func(_ context.Context, _, k string) (jetstream.KeyValueEntry, error) {
			store.mu.Lock()
			defer store.mu.Unlock()
			v, ok := store.m[k]
			if !ok {
				return nil, jetstream.ErrKeyNotFound
			}

			return entry(s.ctrl, v), nil
		}).AnyTimes()
	kv.EXPECT().KVDelete(gomock.Any(), bucket, gomock.Any()).
		DoAndReturn(func(_ context.Context, _, k string) error {
			store.mu.Lock()
			defer store.mu.Unlock()
			delete(store.m, k)

			return nil
		}).AnyTimes()

	return kv, store
}

// entry is a KV entry of value.
func entry(
	ctrl *gomock.Controller,
	value []byte,
) jetstream.KeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(ctrl)
	e.EXPECT().Value().Return(value).AnyTimes()

	return e
}

// setup writes an operator setup in s.dir and returns the operator signing
// key and the public key of the account.
func (s *NatsRevokePublicTestSuite) setup() (nkeys.KeyPair, string) {
	_, err := natsauth.Operator(
		context.Background(), osfs.New(), s.dir, "osapi", config.NATS{},
	)
	s.Require().NoError(err)
	seed, err := os.ReadFile(filepath.Join(s.dir, natsauth.OperatorSigningKeyFile))
	s.Require().NoError(err)
	signer, err := nkeys.FromSeed(seed)
	s.Require().NoError(err)
	acct, err := os.ReadFile(filepath.Join(s.dir, natsauth.AccountPubFile))
	s.Require().NoError(err)

	return signer, strings.TrimSpace(string(acct))
}

// startServer runs a NATS server on the resolver file of the setup in
// s.dir.
func (s *NatsRevokePublicTestSuite) startServer() *natsserver.Server {
	opts, err := natsserver.ProcessConfigFile(filepath.Join(s.dir, "resolver.conf"))
	s.Require().NoError(err)
	opts.Host, opts.Port, opts.NoLog, opts.NoSigs = "127.0.0.1", -1, true, true
	srv, err := natsserver.NewServer(opts)
	s.Require().NoError(err)
	go srv.Start()
	s.Require().True(srv.ReadyForConnections(5 * time.Second))
	s.T().Cleanup(srv.Shutdown)

	return srv
}

// userKey is the public key of the user in the creds file name of s.dir.
func (s *NatsRevokePublicTestSuite) userKey(
	name string,
) string {
	raw, err := os.ReadFile(filepath.Join(s.dir, name))
	s.Require().NoError(err)
	token, err := jwt.ParseDecoratedJWT(raw)
	s.Require().NoError(err)
	uc, err := jwt.DecodeUserClaims(token)
	s.Require().NoError(err)

	return uc.Subject
}

// connect connects to srv as the user of the creds file name of s.dir.
func (s *NatsRevokePublicTestSuite) connect(
	srv *natsserver.Server,
	name string,
	opts ...nats.Option,
) (*nats.Conn, error) {
	return nats.Connect(srv.ClientURL(), append(opts,
		nats.UserCredentials(filepath.Join(s.dir, name)),
		nats.NoReconnect(),
	)...)
}

// system connects to srv through nats-client as the controller's user of
// the system account, as the controller does.
func (s *NatsRevokePublicTestSuite) system(
	srv *natsserver.Server,
) *natsclient.Client {
	addr := srv.Addr().(*net.TCPAddr)
	c := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
		URLs: []string{fmt.Sprintf("nats://%s:%d", addr.IP.String(), addr.Port)},
		Auth: natsclient.AuthOptions{
			AuthType:  natsclient.CredsAuth,
			CredsFile: filepath.Join(s.dir, natsauth.SystemCredsFile),
		},
	})
	s.Require().NoError(c.Connect(context.Background()))
	s.T().Cleanup(c.Close)

	return c
}

// reply is a NATS reply with data.
func reply(
	data string,
) *nats.Msg {
	return &nats.Msg{Data: []byte(data)}
}

const ok = `{"data":{"code":200,"message":"jwt updated"}}`

func (s *NatsRevokePublicTestSuite) TestSend() {
	user, err := nkeys.CreateUser()
	s.Require().NoError(err)
	userPub, err := user.PublicKey()
	s.Require().NoError(err)
	key := natsrevoke.KVPrefix() + userPub
	expiresKey := natsrevoke.ExpiresPrefix() + userPub
	at := []byte("1800000000")
	// expired is a revocation whose last JWT expired before now.
	expired := []byte("1799990000 1799999000")
	errBoom := errors.New("boom")

	tests := []struct {
		name string
		// kv sets the store's expectations.
		kv func(kv *mocks.MockKV)
		// conn sets the expectations of the system user's connection.
		conn func(c *mocks.MockConn)
		// audit sets the expectations of the audit log, or is nil for a
		// controller that keeps none.
		audit   func(w *auditmocks.MockWriter)
		signer  func(op nkeys.KeyPair) nkeys.KeyPair
		account func(path string)
		// deadline is the deadline of the ctx of Send, from now; zero is a
		// ctx with none.
		deadline time.Duration
		wantErr  string
	}{
		{
			name: "no revocation and none sent sends nothing",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).
					Return(nil, jetstream.ErrNoKeysFound)
			},
		},
		{
			name: "a revocation is sent with the account",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			conn: func(c *mocks.MockConn) {
				c.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, subj string, data []byte) (*nats.Msg, error) {
						ac, err := jwt.DecodeAccountClaims(string(data))
						s.Require().NoError(err)
						s.Equal(natsrevoke.ClaimsUpdateSubject(ac.Subject), subj)
						s.True(ac.Revocations.IsRevoked(userPub, time.Unix(1_800_000_000, 0)))

						return reply(ok), nil
					})
			},
		},
		{
			name: "a send with no deadline waits for the reply 10 seconds at most",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			conn: func(c *mocks.MockConn) {
				c.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, _ string, _ []byte) (*nats.Msg, error) {
						deadline, has := ctx.Deadline()
						s.Require().True(has)
						s.WithinDuration(time.Now().Add(10*time.Second), deadline, time.Second)

						return reply(ok), nil
					})
			},
		},
		{
			name:     "a send with a deadline of its own keeps it",
			deadline: time.Minute,
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			conn: func(c *mocks.MockConn) {
				c.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(ctx context.Context, _ string, _ []byte) (*nats.Msg, error) {
						deadline, has := ctx.Deadline()
						s.Require().True(has)
						s.WithinDuration(time.Now().Add(time.Minute), deadline, time.Second)

						return reply(ok), nil
					})
			},
		},
		{
			name: "a revocation whose last JWT can still be valid is sent",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(entry(s.ctrl, []byte("1799990000 1800003600")), nil)
			},
			conn: func(c *mocks.MockConn) {
				c.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).Return(reply(ok), nil)
			},
		},
		{
			name: "a revocation of a JWT that can have no expiry is sent",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(entry(s.ctrl, []byte("1700000000 0")), nil)
			},
			conn: func(c *mocks.MockConn) {
				c.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).Return(reply(ok), nil)
			},
		},
		{
			name: "a revocation whose last JWT expired is removed with its expiry, audited and not sent",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, expired), nil)
				kv.EXPECT().KVDelete(gomock.Any(), bucket, key).Return(nil)
				kv.EXPECT().KVDelete(gomock.Any(), bucket, expiresKey).Return(nil)
			},
			audit: func(w *auditmocks.MockWriter) {
				w.EXPECT().Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						s.Equal(audit.ActorSystem, e.Actor)
						s.Equal("jwt_expiry", e.User)
						s.Equal("nats.revocation.remove", e.Action)
						s.Equal(userPub, e.Target)
						s.Equal(200, e.ResponseCode)
						s.Equal(
							"revoked_at=2027-01-15T05:13:20Z expires_at=2027-01-15T07:43:20Z",
							e.RequestSummary,
						)

						return nil
					})
			},
		},
		{
			name: "a removed revocation whose audit entry is not written stays removed",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, expired), nil)
				kv.EXPECT().KVDelete(gomock.Any(), bucket, key).Return(nil)
				kv.EXPECT().KVDelete(gomock.Any(), bucket, expiresKey).Return(nil)
			},
			audit: func(w *auditmocks.MockWriter) {
				w.EXPECT().Write(gomock.Any(), gomock.Any()).Return(errBoom)
			},
		},
		{
			name: "a list that fails",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return(nil, errBoom)
			},
			wantErr: "list the revocations: boom",
		},
		{
			name: "a read that fails",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, errBoom)
			},
			wantErr: "read " + key + ": boom",
		},
		{
			name: "a record that is not a time",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(entry(s.ctrl, []byte("soon")), nil)
			},
			wantErr: "invalid syntax",
		},
		{
			name: "a record whose expiry is not a time",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(entry(s.ctrl, []byte("1799990000 soon")), nil)
			},
			wantErr: "invalid syntax",
		},
		{
			name: "a remove that fails",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, expired), nil)
				kv.EXPECT().KVDelete(gomock.Any(), bucket, key).Return(errBoom)
			},
			wantErr: "remove " + key + ": boom",
		},
		{
			name: "a remove of the expiry that fails",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, expired), nil)
				kv.EXPECT().KVDelete(gomock.Any(), bucket, key).Return(nil)
				kv.EXPECT().KVDelete(gomock.Any(), bucket, expiresKey).Return(errBoom)
			},
			wantErr: "remove " + expiresKey + ": boom",
		},
		{
			name: "an account file that is not there",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			account: func(path string) { s.Require().NoError(os.Remove(path)) },
			wantErr: "read the account",
		},
		{
			name: "an account file that is not a JWT",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			account: func(path string) { s.Require().NoError(os.WriteFile(path, []byte("x"), 0o600)) },
			wantErr: "decode the account",
		},
		{
			name: "a signer that is not an operator key",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			signer: func(nkeys.KeyPair) nkeys.KeyPair {
				u, err := nkeys.CreateUser()
				s.Require().NoError(err)

				return u
			},
			wantErr: "sign the account",
		},
		{
			name: "a request that fails",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			conn: func(c *mocks.MockConn) {
				c.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errBoom)
			},
			wantErr: "send the account: boom",
		},
		{
			name: "a reply that is not JSON",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			conn: func(c *mocks.MockConn) {
				c.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(reply("nope"), nil)
			},
			wantErr: "the server's reply",
		},
		{
			name: "a reply with an error",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			conn: func(c *mocks.MockConn) {
				c.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(reply(`{"error":{"code":500,"description":"not trusted"}}`), nil)
			},
			wantErr: "the server refused the account: not trusted",
		},
		{
			name: "a reply that did not take the account",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).Return([]string{key}, nil)
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(entry(s.ctrl, at), nil)
			},
			conn: func(c *mocks.MockConn) {
				c.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(reply(`{"data":{"code":304,"message":"jwt update skipped"}}`), nil)
			},
			wantErr: "the server did not take the account",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.dir = s.T().TempDir()
			signer, _ := s.setup()
			if tt.signer != nil {
				signer = tt.signer(signer)
			}
			path := filepath.Join(s.dir, natsauth.AccountJWTFile)
			if tt.account != nil {
				tt.account(path)
			}
			kv := mocks.NewMockKV(s.ctrl)
			tt.kv(kv)
			conn := mocks.NewMockConn(s.ctrl)
			if tt.conn != nil {
				tt.conn(conn)
			}
			var log audit.Writer
			if tt.audit != nil {
				w := auditmocks.NewMockWriter(s.ctrl)
				tt.audit(w)
				log = w
			}
			r := natsrevoke.New(natsrevoke.Config{
				KV: kv, Bucket: bucket, Conn: conn, Signer: signer,
				AccountJWTFile: path, Audit: log,
				Logger: slog.New(slog.DiscardHandler),
			})

			ctx := context.Background()
			if tt.deadline > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tt.deadline)
				defer cancel()
			}
			err := r.Send(ctx)
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)

				return
			}
			s.NoError(err)
		})
	}

	s.Run("the same revocations send the same JWT, and none after some sends the account", func() {
		s.dir = s.T().TempDir()
		signer, _ := s.setup()
		user, err := nkeys.CreateUser()
		s.Require().NoError(err)
		userPub, err := user.PublicKey()
		s.Require().NoError(err)
		kv, store := s.memKV()
		store.m[natsrevoke.KVPrefix()+userPub] = []byte("1800000000 1800003600")
		conn := mocks.NewMockConn(s.ctrl)
		var sent []string
		conn.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _ string, data []byte) (*nats.Msg, error) {
				sent = append(sent, string(data))

				return reply(ok), nil
			}).Times(3)
		r := natsrevoke.New(natsrevoke.Config{
			KV: kv, Bucket: bucket, Conn: conn, Signer: signer,
			AccountJWTFile: filepath.Join(s.dir, natsauth.AccountJWTFile),
			Logger:         slog.New(slog.DiscardHandler),
		})

		s.Require().NoError(r.Send(context.Background()))
		s.Require().NoError(r.Send(context.Background()))
		s.Equal(sent[0], sent[1], "the same account is the same JWT")

		// The revocation expires: the account is sent with none, so the
		// server stops refusing the user's later JWTs.
		s.now = s.now.Add(2 * time.Hour)
		s.Require().NoError(r.Send(context.Background()))
		ac, err := jwt.DecodeAccountClaims(sent[2])
		s.Require().NoError(err)
		s.Empty(ac.Revocations)
		s.Require().NoError(r.Send(context.Background()), "none left, and none to send again")
	})
}

func (s *NatsRevokePublicTestSuite) TestConditions() {
	tests := []struct {
		name string
		// users is the count of revocations in the store.
		users      int
		wantStatus bool
		wantReason string
		wantErr    string
	}{
		{
			name:  "a few revocations are far from the limit",
			users: 1,
		},
		{
			name:       "about 9,000 revocations are near the limit",
			users:      9000,
			wantStatus: true,
			wantReason: "the account of osapi with 9000 revocations of NATS users is ",
		},
		{
			name:       "an account too large to sign is past the limit",
			users:      12000,
			wantStatus: true,
			wantReason: "is larger than the 1048576 bytes that NATS takes",
			wantErr:    "sign the account",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.dir = s.T().TempDir()
			signer, _ := s.setup()
			kv, store := s.memKV()
			for range tt.users {
				user, err := nkeys.CreateUser()
				s.Require().NoError(err)
				pub, _ := user.PublicKey()
				store.m[natsrevoke.KVPrefix()+pub] = []byte("1800000000")
			}
			conn := mocks.NewMockConn(s.ctrl)
			conn.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(reply(ok), nil).AnyTimes()
			r := natsrevoke.New(natsrevoke.Config{
				KV: kv, Bucket: bucket, Conn: conn, Signer: signer,
				AccountJWTFile: filepath.Join(s.dir, natsauth.AccountJWTFile),
				Logger:         slog.New(slog.DiscardHandler),
			})

			err := r.Send(context.Background())
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)
			} else {
				s.Require().NoError(err)
			}
			first := r.Conditions(context.Background())
			s.Require().Len(first, 1)
			s.Equal(types.ConditionRevocationsNear, first[0].Type)
			s.Equal(tt.wantStatus, first[0].Status)
			if tt.wantReason == "" {
				s.Empty(first[0].Reason)
			} else {
				s.Contains(first[0].Reason, tt.wantReason)
			}
			// The same status keeps the time of its transition.
			s.now = s.now.Add(time.Minute)
			again := r.Conditions(context.Background())
			s.Equal(first[0].LastTransitionTime, again[0].LastTransitionTime)
		})
	}

	s.Run("no revocation left is not near the limit", func() {
		s.dir = s.T().TempDir()
		kv := mocks.NewMockKV(s.ctrl)
		kv.EXPECT().KVKeys(gomock.Any(), bucket, gomock.Any()).
			Return(nil, jetstream.ErrNoKeysFound)
		r := natsrevoke.New(natsrevoke.Config{
			KV: kv, Bucket: bucket, Logger: slog.New(slog.DiscardHandler),
		})
		s.Require().NoError(r.Send(context.Background()))
		s.False(r.Conditions(context.Background())[0].Status)
	})
}

func (s *NatsRevokePublicTestSuite) TestRevoke() {
	user, err := nkeys.CreateUser()
	s.Require().NoError(err)
	userPub, err := user.PublicKey()
	s.Require().NoError(err)

	tests := []struct {
		name    string
		userKey string
		kv      func(kv *mocks.MockKV)
		conn    func(c *mocks.MockConn)
		wantErr string
	}{
		{
			name:    "a key that is not a user key",
			userKey: "ABAD",
			wantErr: `"ABAD" is not a user public key (U...)`,
		},
		{
			name:    "a record that does not write",
			userKey: userPub,
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), bucket, natsrevoke.ExpiresPrefix()+userPub).
					Return(nil, jetstream.ErrKeyNotFound)
				kv.EXPECT().
					KVPut(gomock.Any(), bucket, natsrevoke.KVPrefix()+userPub, []byte("1800000000")).
					Return(uint64(0), errors.New("boom"))
			},
			wantErr: "record the revocation of " + userPub + ": boom",
		},
		{
			name:    "the record has the expiry of the user's last JWT",
			userKey: userPub,
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), bucket, natsrevoke.ExpiresPrefix()+userPub).
					Return(entry(s.ctrl, []byte("1800003600")), nil)
				kv.EXPECT().
					KVPut(gomock.Any(), bucket, natsrevoke.KVPrefix()+userPub,
						[]byte("1800000000 1800003600")).
					Return(uint64(0), errors.New("boom"))
			},
			wantErr: "record the revocation of " + userPub + ": boom",
		},
		{
			name:    "an expiry that does not read",
			userKey: userPub,
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), bucket, natsrevoke.ExpiresPrefix()+userPub).
					Return(nil, errors.New("boom"))
			},
			wantErr: "read the expiry of " + userPub + ": boom",
		},
		{
			name:    "a send that fails is not an error: the next Send sends it again",
			userKey: userPub,
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), bucket, gomock.Any()).
					Return(nil, jetstream.ErrKeyNotFound)
				kv.EXPECT().
					KVPut(gomock.Any(), bucket, gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				kv.EXPECT().
					KVKeys(gomock.Any(), bucket, gomock.Any()).
					Return(nil, errors.New("boom"))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			kv := mocks.NewMockKV(s.ctrl)
			if tt.kv != nil {
				tt.kv(kv)
			}
			conn := mocks.NewMockConn(s.ctrl)
			r := natsrevoke.New(natsrevoke.Config{
				KV: kv, Bucket: bucket, Conn: conn,
				Logger: slog.New(slog.DiscardHandler),
			})

			err := r.Revoke(context.Background(), tt.userKey)
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Equal(tt.wantErr, err.Error())

				return
			}
			s.NoError(err)
		})
	}

	signer, _ := s.setup()
	srv := s.startServer()
	kv, _ := s.memKV()

	closed := make(chan struct{})
	agent, err := s.connect(srv, "agent.creds",
		nats.ClosedHandler(func(*nats.Conn) { close(closed) }))
	s.Require().NoError(err, "the agent connects before its revocation")
	defer agent.Close()

	r := natsrevoke.New(natsrevoke.Config{
		KV:             kv,
		Bucket:         bucket,
		Conn:           s.system(srv),
		Signer:         signer,
		AccountJWTFile: filepath.Join(s.dir, natsauth.AccountJWTFile),
		Logger:         slog.New(slog.DiscardHandler),
	})
	s.now = time.Now()
	s.Require().NoError(r.Revoke(context.Background(), s.userKey("agent.creds")))

	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		s.Fail("the server did not close the revoked user's connection")
	}
	_, err = s.connect(srv, "agent.creds")
	s.Error(err, "the server refuses the revoked user")
	other, err := s.connect(srv, "controller.creds")
	s.Require().NoError(err, "a user that is not revoked still connects")
	other.Close()

	// A server that starts again has the account of its resolver file, so
	// the revoked user connects until the revoker sends the account again.
	srv.Shutdown()
	srv = s.startServer()
	again, err := s.connect(srv, "agent.creds")
	s.Require().NoError(err, "a new server has no revocations")
	defer again.Close()
	r2 := natsrevoke.New(natsrevoke.Config{
		KV:             kv,
		Bucket:         bucket,
		Conn:           s.system(srv),
		Signer:         signer,
		AccountJWTFile: filepath.Join(s.dir, natsauth.AccountJWTFile),
		Logger:         slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(r2.Send(context.Background()))
	_, err = s.connect(srv, "agent.creds")
	s.Error(err, "the revocation is sent again from the store")
}

func (s *NatsRevokePublicTestSuite) TestMinted() {
	const user = "UA1"
	key := natsrevoke.ExpiresPrefix() + user
	at := time.Unix(1_800_003_600, 0)

	tests := []struct {
		name string
		// record is the expiry that the store has, or nil for none.
		record []byte
		first  bool
		// kv sets the expectations of a store that fails, or is nil for a
		// store that keeps what it is given.
		kv func(kv *mocks.MockKV)
		// want is the expiry that the store has after the mint.
		want    string
		wantErr string
	}{
		{
			name:  "the first JWT of a user records its expiry",
			first: true,
			want:  "1800003600",
		},
		{
			name: "a later JWT of a user with no record is of a JWT that can have no expiry",
			want: "0",
		},
		{
			name:   "a later expiry replaces an earlier one",
			record: []byte("1800000000"),
			want:   "1800003600",
		},
		{
			name:   "an earlier expiry keeps the later one: a JWT from a longer TTL is still valid",
			record: []byte("1800009999"),
			want:   "1800009999",
		},
		{
			name:   "a JWT that can have no expiry stays so",
			record: []byte("0"),
			first:  true,
			want:   "0",
		},
		{
			name:   "a record that is not a time is of a JWT that can have no expiry",
			record: []byte("soon"),
			first:  true,
			want:   "0",
		},
		{
			name: "a read that fails is the error",
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, errors.New("boom"))
			},
			wantErr: "read the expiry of UA1: boom",
		},
		{
			name:  "a write that fails is the error",
			first: true,
			kv: func(kv *mocks.MockKV) {
				kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)
				kv.EXPECT().KVPut(gomock.Any(), bucket, key, []byte("1800003600")).
					Return(uint64(0), errors.New("boom"))
			},
			wantErr: "record the expiry of UA1: boom",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			kv, store := s.memKV()
			if tt.record != nil {
				store.m[key] = tt.record
			}
			var into natsrevoke.KV = kv
			if tt.kv != nil {
				failing := mocks.NewMockKV(s.ctrl)
				tt.kv(failing)
				into = failing
			}

			err := natsrevoke.Minted(context.Background(), into, bucket, user, at, tt.first)
			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.want, string(store.m[key]))
		})
	}
}

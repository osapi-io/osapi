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

package controllerkey_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/jwt/v2"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nkeys"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/controllerkey"
	"github.com/osapi-io/osapi/internal/pki"
)

type TakePublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	dir  string
	now  time.Time
	// account is osapi's account, with the scoped signing key of a
	// controller key, the scoped signing key of an agent and an unscoped
	// signing key.
	account, scoped, agent, unscoped, other nkeys.KeyPair
	accounts                                *natsserver.MemAccResolver
	entries                                 []audit.Entry
	// token and seed are the user JWT and the seed of the last credential
	// that the row made, and inbox the reply subject of the last request.
	token string
	seed  []byte
	inbox string
	// spans are the spans that the row ended, and previous is the tracer
	// provider before the row.
	spans    *tracetest.SpanRecorder
	previous trace.TracerProvider
}

func TestTakePublicTestSuite(t *testing.T) {
	suite.Run(t, new(TakePublicTestSuite))
}

func (s *TakePublicTestSuite) SetupSubTest() {
	s.spans = tracetest.NewSpanRecorder()
	s.previous = otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
	s.ctrl = gomock.NewController(s.T())
	s.dir = s.T().TempDir()
	s.now = time.Now()
	s.entries = nil
	keys := make([]nkeys.KeyPair, 5)
	for i := range keys {
		kp, err := nkeys.CreateAccount()
		s.Require().NoError(err)
		keys[i] = kp
	}
	s.account, s.scoped, s.agent, s.unscoped, s.other = keys[0], keys[1], keys[2], keys[3], keys[4]
	operator, err := nkeys.CreateOperator()
	s.Require().NoError(err)
	ac := jwt.NewAccountClaims(s.pub(s.account))
	for _, k := range []struct {
		key  nkeys.KeyPair
		role string
	}{{s.scoped, pki.ControllerKeyUser}, {s.agent, "agent"}} {
		scope := jwt.NewUserScope()
		scope.Key = s.pub(k.key)
		scope.Role = k.role
		ac.SigningKeys.AddScopedSigner(scope)
	}
	ac.SigningKeys.Add(s.pub(s.unscoped))
	token, err := ac.Encode(operator)
	s.Require().NoError(err)
	s.accounts = &natsserver.MemAccResolver{}
	s.Require().NoError(s.accounts.Store(s.pub(s.account), token))
}

func (s *TakePublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// span is the controller_key.request span that the row ended.
func (s *TakePublicTestSuite) span() sdktrace.ReadOnlySpan {
	for _, sp := range s.spans.Ended() {
		if sp.Name() == "controller_key.request" {
			return sp
		}
	}
	s.FailNow("no controller_key.request span")

	return nil
}

// pub is the public key of kp.
func (s *TakePublicTestSuite) pub(
	kp nkeys.KeyPair,
) string {
	p, err := kp.PublicKey()
	s.Require().NoError(err)

	return p
}

// credential is a user nkey and its JWT, named name, signed with signer
// for the account account, with the permissions p, that expires at
// expires, or never when it is zero.
func (s *TakePublicTestSuite) credential(
	signer nkeys.KeyPair,
	account string,
	name string,
	p *bus.Permissions,
	expires time.Time,
) (nkeys.KeyPair, string) {
	user, err := nkeys.CreateUser()
	s.Require().NoError(err)
	uc := jwt.NewUserClaims(s.pub(user))
	uc.Name = name
	uc.IssuerAccount = account
	if p != nil {
		uc.Pub.Allow = p.Publish
		uc.Sub.Allow = p.Subscribe
	} else {
		uc.UserPermissionLimits = jwt.UserPermissionLimits{}
	}
	if !expires.IsZero() {
		uc.Expires = expires.Unix()
	}
	token, err := uc.Encode(signer)
	s.Require().NoError(err)
	s.token = token
	s.seed, err = user.Seed()
	s.Require().NoError(err)

	return user, token
}

// request is the request of key from m-2, with token, signed by user.
func (s *TakePublicTestSuite) request(
	user nkeys.KeyPair,
	token string,
	key ed25519.PublicKey,
) []byte {
	req := pki.ControllerKeyRequest{Key: key, MachineID: "m-2", JWT: token}
	s.Require().NoError(req.Sign(user))
	data, err := json.Marshal(req)
	s.Require().NoError(err)
	s.inbox = pki.ControllerKeyInbox(s.pub(user)) + ".reply"

	return data
}

// unscopedWith is a request of key with a credential of the unscoped key,
// with the permissions of a controller key changed by change.
func (s *TakePublicTestSuite) unscopedWith(
	key ed25519.PublicKey,
	change func(uc *jwt.UserClaims),
) []byte {
	user, err := nkeys.CreateUser()
	s.Require().NoError(err)
	p := bus.ControllerKeyPermissions("osapi", s.pub(user))
	uc := jwt.NewUserClaims(s.pub(user))
	uc.Name = pki.ControllerKeyUser
	uc.IssuerAccount = s.pub(s.account)
	uc.Pub.Allow, uc.Sub.Allow = p.Publish, p.Subscribe
	uc.Expires = s.now.Add(10 * time.Minute).Unix()
	change(uc)
	token, err := uc.Encode(s.unscoped)
	s.Require().NoError(err)

	return s.request(user, token, key)
}

// taker is the taker of the suite, with its files on the disk, because the
// audit log sends the entry of a file that is there.
func (s *TakePublicTestSuite) taker() controllerkey.Taker {
	w := auditmocks.NewMockWriter(s.ctrl)
	w.EXPECT().Write(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, e audit.Entry) error {
			s.entries = append(s.entries, e)
			return nil
		}).AnyTimes()

	return controllerkey.Taker{
		Log: slog.New(slog.DiscardHandler),
		Follower: controllerkey.Follower{
			Log:         slog.New(slog.DiscardHandler),
			FS:          osfs.NewWithNoIdm(),
			Keys:        pki.New(osfs.NewWithNoIdm(), s.dir, "nats"),
			CurrentFile: filepath.Join(s.dir, "controller.pub"),
			NextFile:    filepath.Join(s.dir, "controller.next.pub"),
			Mode:        0o644,
			Pending: audit.Pending{
				Dir: s.dir, User: "nats", Log: slog.New(slog.DiscardHandler),
			},
			Audit: w,
		},
		Namespace: "osapi",
		Accounts:  s.accounts,
		UsedFile:  filepath.Join(s.dir, "controller-key.used"),
		Now:       func() time.Time { return s.now },
	}
}

func (s *TakePublicTestSuite) TestReply() {
	key, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	// scoped is a request with a credential of the scoped signing key of a
	// controller key, which expires in 10 minutes.
	scoped := func() []byte {
		user, token := s.credential(s.scoped, s.pub(s.account), pki.ControllerKeyUser,
			nil, s.now.Add(10*time.Minute))

		return s.request(user, token, key)
	}
	taken := func(t controllerkey.Taker, reply pki.ControllerKeyReply) {
		s.Empty(reply.Error)
		s.Equal(pki.FingerprintOf(key), reply.Fingerprint)
		s.Equal(ed25519.PublicKey(key), t.Follower.Keys.NextControllerPublicKey())
	}
	refused := func(want string) func(controllerkey.Taker, pki.ControllerKeyReply) {
		return func(t controllerkey.Taker, reply pki.ControllerKeyReply) {
			s.Equal(want, reply.Error)
			s.Empty(reply.Fingerprint)
			s.Nil(t.Follower.Keys.NextControllerPublicKey())
			s.NoFileExists(t.Follower.NextFile)
			s.Empty(s.entries)
		}
	}

	tests := []struct {
		name  string
		setup func(t *controllerkey.Taker) []byte
		// silent is a request that the server answers nothing.
		silent       bool
		validateFunc func(t controllerkey.Taker, reply pki.ControllerKeyReply)
	}{
		{
			name:  "when a credential of the scoped key of a controller key sends it, the server takes the key",
			setup: func(*controllerkey.Taker) []byte { return scoped() },
			validateFunc: func(t controllerkey.Taker, reply pki.ControllerKeyReply) {
				taken(t, reply)
				s.Require().Len(s.entries, 1)
				e := s.entries[0]
				s.Equal("controller_key.take", e.Action)
				s.Equal("nats", e.User)
				s.Contains(e.RequestSummary, "key="+pki.FingerprintOf(key))
				s.Contains(e.RequestSummary, "machine=m-2")
				data, err := os.ReadFile(t.UsedFile)
				s.Require().NoError(err)
				info, err := os.Stat(t.UsedFile)
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o600), info.Mode().Perm())
				s.Contains(string(data), strconv.FormatInt(s.now.Add(10*time.Minute).Unix(), 10))
				s.Equal(codes.Unset, s.span().Status().Code)
				// No span and no entry holds the credential: its JWT or the
				// seed of its user.
				s.Empty(audittest.Leaks(s.token+"\n"+string(s.seed), s.entries, s.spans.Ended()))
			},
		},
		{
			name: "when a credential of an unscoped key has the permissions of a controller key, the server takes the key",
			setup: func(*controllerkey.Taker) []byte {
				user, err := nkeys.CreateUser()
				s.Require().NoError(err)
				p := bus.ControllerKeyPermissions("osapi", s.pub(user))
				uc := jwt.NewUserClaims(s.pub(user))
				uc.Name = pki.ControllerKeyUser
				uc.IssuerAccount = s.pub(s.account)
				uc.Pub.Allow, uc.Sub.Allow = p.Publish, p.Subscribe
				uc.Expires = s.now.Add(10 * time.Minute).Unix()
				token, err := uc.Encode(s.unscoped)
				s.Require().NoError(err)

				return s.request(user, token, key)
			},
			validateFunc: taken,
		},
		{
			name: "when the account's own key signed the credential, the server takes the key",
			setup: func(*controllerkey.Taker) []byte {
				user, err := nkeys.CreateUser()
				s.Require().NoError(err)
				p := bus.ControllerKeyPermissions("osapi", s.pub(user))
				uc := jwt.NewUserClaims(s.pub(user))
				uc.Name = pki.ControllerKeyUser
				uc.Pub.Allow, uc.Sub.Allow = p.Publish, p.Subscribe
				uc.Expires = s.now.Add(10 * time.Minute).Unix()
				token, err := uc.Encode(s.account)
				s.Require().NoError(err)

				return s.request(user, token, key)
			},
			validateFunc: taken,
		},
		{
			name: "when the credential sent a key already, the server refuses the second",
			setup: func(t *controllerkey.Taker) []byte {
				data := scoped()
				first, _ := t.Reply(context.Background(), data, s.inbox)
				s.Empty(first.Error)
				t.Follower.Keys.SetNextControllerPublicKey(nil)
				s.entries = nil
				s.Require().NoError(os.Remove(t.Follower.NextFile))

				return data
			},
			validateFunc: refused("the credential sent a key already"),
		},
		{
			name: "when a credential expired after it sent a key, the server forgets it",
			setup: func(t *controllerkey.Taker) []byte {
				used, err := json.Marshal(map[string]int64{"old": s.now.Add(-time.Minute).Unix()})
				s.Require().NoError(err)
				s.Require().NoError(os.WriteFile(t.UsedFile, used, 0o600))

				return scoped()
			},
			validateFunc: func(t controllerkey.Taker, reply pki.ControllerKeyReply) {
				taken(t, reply)
				data, err := os.ReadFile(t.UsedFile)
				s.Require().NoError(err)
				s.NotContains(string(data), `"old"`)
			},
		},
		{
			name: "when the server is not in operator mode, it refuses",
			setup: func(t *controllerkey.Taker) []byte {
				t.Accounts = nil

				return scoped()
			},
			validateFunc: refused("the server takes a controller key only in operator mode"),
		},
		{
			name: "when it refuses, its span has the error and the reason, and no credential",
			setup: func(*controllerkey.Taker) []byte {
				user, token := s.credential(s.scoped, s.pub(s.account), pki.ControllerKeyUser,
					nil, s.now.Add(10*time.Minute))
				s.now = s.now.Add(11 * time.Minute)

				return s.request(user, token, key)
			},
			validateFunc: func(t controllerkey.Taker, reply pki.ControllerKeyReply) {
				refused("the credential expired")(t, reply)
				span := s.span()
				s.Equal(codes.Error, span.Status().Code)
				s.Contains(span.Attributes(),
					attribute.String("osapi.controller_key.refused", "the credential expired"))
				s.Empty(audittest.Leaks(s.token+"\n"+string(s.seed), s.entries, s.spans.Ended()))
			},
		},
		{
			name:         "when the request is not JSON, it answers nothing",
			setup:        func(*controllerkey.Taker) []byte { return []byte("{") },
			silent:       true,
			validateFunc: refused(""),
		},
		{
			name: "when the credential is not a JWT, it answers nothing",
			setup: func(*controllerkey.Taker) []byte {
				user, err := nkeys.CreateUser()
				s.Require().NoError(err)

				return s.request(user, "not a jwt", key)
			},
			silent:       true,
			validateFunc: refused(""),
		},
		{
			name: "when the reply subject is not the inbox of the credential, it answers nothing and takes nothing",
			setup: func(*controllerkey.Taker) []byte {
				data := scoped()
				s.inbox = "$KV.osapi-agent-state.pki.controller"

				return data
			},
			silent:       true,
			validateFunc: refused(""),
		},
		{
			name: "when the reply subject is the inbox of another user, it answers nothing",
			setup: func(*controllerkey.Taker) []byte {
				data := scoped()
				other, err := nkeys.CreateUser()
				s.Require().NoError(err)
				s.inbox = pki.ControllerKeyInbox(s.pub(other)) + ".reply"

				return data
			},
			silent:       true,
			validateFunc: refused(""),
		},
		{
			name: "when the credential does not expire, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				user, token := s.credential(s.scoped, s.pub(s.account), pki.ControllerKeyUser,
					nil, time.Time{})

				return s.request(user, token, key)
			},
			validateFunc: refused("the credential does not expire"),
		},
		{
			name: "when the credential expired, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				user, token := s.credential(s.scoped, s.pub(s.account), pki.ControllerKeyUser,
					nil, s.now.Add(10*time.Minute))
				s.now = s.now.Add(11 * time.Minute)

				return s.request(user, token, key)
			},
			validateFunc: refused("the credential expired"),
		},
		{
			name: "when the credential has another name, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				user, token := s.credential(s.scoped, s.pub(s.account), "agent",
					nil, s.now.Add(10*time.Minute))

				return s.request(user, token, key)
			},
			validateFunc: refused("the credential is not of a controller key"),
		},
		{
			name: "when the account is not one of the server, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				user, token := s.credential(s.other, s.pub(s.other), pki.ControllerKeyUser,
					nil, s.now.Add(10*time.Minute))

				return s.request(user, token, key)
			},
			validateFunc: refused("the credential is not of an account of the server"),
		},
		{
			name: "when the JWT of the account does not read, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				s.Require().NoError(s.accounts.Store(s.pub(s.account), "not a jwt"))

				return scoped()
			},
			validateFunc: refused("the credential is not of an account of the server"),
		},
		{
			name: "when a key that is not of the account signed the credential, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				user, token := s.credential(s.other, s.pub(s.account), pki.ControllerKeyUser,
					nil, s.now.Add(10*time.Minute))

				return s.request(user, token, key)
			},
			validateFunc: refused("the credential is not signed by a key of its account"),
		},
		{
			name: "when the scoped key of another role signed the credential, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				user, token := s.credential(s.agent, s.pub(s.account), pki.ControllerKeyUser,
					nil, s.now.Add(10*time.Minute))

				return s.request(user, token, key)
			},
			validateFunc: refused("the credential is not signed by the key of a controller key"),
		},
		{
			name: "when an unscoped credential may publish more, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				return s.unscopedWith(key, func(uc *jwt.UserClaims) { uc.Pub.Allow.Add(">") })
			},
			validateFunc: refused("the credential has other permissions than a controller key"),
		},
		{
			name: "when an unscoped credential may subscribe more, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				return s.unscopedWith(key, func(uc *jwt.UserClaims) { uc.Sub.Allow.Add(">") })
			},
			validateFunc: refused("the credential has other permissions than a controller key"),
		},
		{
			name: "when an unscoped credential has a publish deny, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				return s.unscopedWith(key, func(uc *jwt.UserClaims) { uc.Pub.Deny.Add("x") })
			},
			validateFunc: refused("the credential has other permissions than a controller key"),
		},
		{
			name: "when an unscoped credential has a subscribe deny, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				return s.unscopedWith(key, func(uc *jwt.UserClaims) { uc.Sub.Deny.Add("x") })
			},
			validateFunc: refused("the credential has other permissions than a controller key"),
		},
		{
			name: "when an unscoped credential may answer requests, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				return s.unscopedWith(key, func(uc *jwt.UserClaims) {
					uc.Resp = &jwt.ResponsePermission{MaxMsgs: 1, Expires: time.Minute}
				})
			},
			validateFunc: refused("the credential has other permissions than a controller key"),
		},
		{
			name: "when another user signed the request, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				user, token := s.credential(s.scoped, s.pub(s.account), pki.ControllerKeyUser,
					nil, s.now.Add(10*time.Minute))
				other, err := nkeys.CreateUser()
				s.Require().NoError(err)
				data := s.request(other, token, key)
				// The reply goes to the inbox of the user of the credential.
				s.inbox = pki.ControllerKeyInbox(s.pub(user)) + ".reply"

				return data
			},
			validateFunc: refused("the request is not signed by the user of the credential"),
		},
		{
			name: "when the used credentials do not read, it refuses",
			setup: func(t *controllerkey.Taker) []byte {
				s.Require().NoError(os.Mkdir(t.UsedFile, 0o700))

				return scoped()
			},
			validateFunc: func(t controllerkey.Taker, reply pki.ControllerKeyReply) {
				s.Contains(reply.Error, "the used credentials do not read")
				s.Nil(t.Follower.Keys.NextControllerPublicKey())
			},
		},
		{
			name: "when the used credentials do not parse, it refuses",
			setup: func(t *controllerkey.Taker) []byte {
				s.Require().NoError(os.WriteFile(t.UsedFile, []byte("{"), 0o600))

				return scoped()
			},
			validateFunc: func(_ controllerkey.Taker, reply pki.ControllerKeyReply) {
				s.Contains(reply.Error, "the used credentials do not read")
			},
		},
		{
			name: "when the key is not an Ed25519 key, it refuses",
			setup: func(*controllerkey.Taker) []byte {
				user, token := s.credential(s.scoped, s.pub(s.account), pki.ControllerKeyUser,
					nil, s.now.Add(10*time.Minute))

				return s.request(user, token, ed25519.PublicKey("short"))
			},
			validateFunc: func(t controllerkey.Taker, reply pki.ControllerKeyReply) {
				s.Contains(reply.Error, "the server did not take the key")
				// The credential was kept as used before the take.
				data, err := os.ReadFile(t.UsedFile)
				s.Require().NoError(err)
				s.Contains(string(data), strconv.FormatInt(s.now.Add(10*time.Minute).Unix(), 10))
			},
		},
		{
			name: "when the used credential is not kept, the server refuses and takes nothing",
			setup: func(t *controllerkey.Taker) []byte {
				t.Follower.FS = failingTo(t.Follower.FS, "controller-key.used")

				return scoped()
			},
			validateFunc: func(t controllerkey.Taker, reply pki.ControllerKeyReply) {
				s.Contains(reply.Error, "the used credential is not kept")
				s.Nil(t.Follower.Keys.NextControllerPublicKey())
				s.NoFileExists(t.Follower.NextFile)
				s.NoFileExists(t.UsedFile)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			t := s.taker()
			s.inbox = ""
			data := tc.setup(&t)
			reply, answer := t.Reply(context.Background(), data, s.inbox)
			s.Equal(!tc.silent, answer)
			tc.validateFunc(t, reply)
		})
	}
}

// failingTo is fsys with each rename to a path that ends with suffix
// failing.
func failingTo(
	fsys avfs.VFS,
	suffix string,
) avfs.VFS {
	vfs := failfs.New(fsys)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, fp *failfs.FailParam) error {
		if fn == avfs.FnRename && strings.HasSuffix(fp.NewPath, suffix) {
			return errors.New("injected")
		}

		return nil
	})

	return vfs
}

func (s *TakePublicTestSuite) TestNow() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the taker has no clock, it takes the time now",
			validateFunc: func() {
				user, token := s.credential(s.scoped, s.pub(s.account), pki.ControllerKeyUser,
					nil, time.Now().Add(10*time.Minute))
				key, _, err := ed25519.GenerateKey(rand.Reader)
				s.Require().NoError(err)
				t := s.taker()
				t.Now = nil
				data := s.request(user, token, key)
				reply, answer := t.Reply(context.Background(), data, s.inbox)
				s.True(answer)
				s.Empty(reply.Error)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

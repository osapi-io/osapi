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

package admission_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"

	"github.com/nats-io/nkeys"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/controller/admission"
	admissionMocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
	"github.com/osapi-io/osapi/internal/controller/jointoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// tokensOf is a store of join tokens for the tests. With calls nil it
// admits one token, osapi_jt_t1.secret. With calls set it admits each token
// whose ID is t1, and counts each use in calls. Release records each ID
// that it gets back in released, and fails with releaseErr.
type tokensOf struct {
	err error
	// spent fails each use, not the check before it: a different join took
	// the last use between the two.
	spent      bool
	released   *[]string
	releaseErr error
	calls      *int
}

// mock is a generated JoinTokens that answers as t says.
func (t tokensOf) mock(
	ctrl *gomock.Controller,
) *admissionMocks.MockJoinTokens {
	m := admissionMocks.NewMockJoinTokens(ctrl)
	m.EXPECT().Release(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id string) error {
			if t.released != nil {
				*t.released = append(*t.released, id)
			}

			return t.releaseErr
		},
	).AnyTimes()
	check := func(_ context.Context, token string) (jointoken.Token, error) {
		id, ok := jointoken.ID(token)
		switch {
		case t.err != nil:
			return jointoken.Token{}, t.err
		case !ok || id != "t1" || t.calls == nil && token != "osapi_jt_t1.secret":
			return jointoken.Token{}, jointoken.ErrInvalid
		}

		return jointoken.Token{ID: "t1", Labels: map[string]string{"group": "web"}}, nil
	}
	m.EXPECT().Check(gomock.Any(), gomock.Any()).DoAndReturn(check).AnyTimes()
	m.EXPECT().Consume(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, token string) (jointoken.Token, error) {
			if t.calls != nil {
				*t.calls++
			}
			if t.spent {
				return jointoken.Token{}, jointoken.ErrUsed
			}

			return check(ctx, token)
		},
	).AnyTimes()

	return m
}

// joinRequest is a join of m-1 with token, signed by its own key.
func joinRequest(
	token string,
) pki.JoinRequest {
	return joinRequestWith(token, testEncryptionKey)
}

// joinRequestWith is joinRequest with the encryption key ekey.
func joinRequestWith(
	token string,
	ekey string,
) pki.JoinRequest {
	return joinRequestOf("m-1", "web-01", token, ekey)
}

// joinRequestOf is joinRequestWith for the machine id with hostname.
func joinRequestOf(
	id string,
	hostname string,
	token string,
	ekey string,
) pki.JoinRequest {
	//nolint:errcheck // a key from crypto/rand does not fail
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	r := pki.JoinRequest{
		Token:         token,
		MachineID:     id,
		Hostname:      hostname,
		PublicKey:     pub,
		EncryptionKey: ekey,
		NATSUserKey:   testUserKey1,
	}
	r.Sign(priv)

	return r
}

// revoker is a revoker that revokes each NATS user, and the users that it
// revoked so far.
func (s *StorePublicTestSuite) revoker() (*admissionMocks.MockRevoker, *[]string) {
	cut := []string{}
	r := admissionMocks.NewMockRevoker(s.ctrl)
	r.EXPECT().Revoke(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, key string) error {
			cut = append(cut, key)

			return nil
		}).
		AnyTimes()

	return r, &cut
}

// rejoin stores m-1 as admitted by the token joinToken with the NATS user testUserKey1,
// and is its next join: with the token t1 and the NATS user testUserKey2, on another
// controller, which revokes with revoker.
func (s *StorePublicTestSuite) rejoin(
	joinToken string,
	revoker admission.Revoker,
) func() error {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	s.put(admission.AcceptedKVPrefix+"m-1", admission.AcceptedAgent{
		MachineID: "m-1", Hostname: "web-01", PublicKey: pub, EncryptionKey: testEncryptionKey,
		Fingerprint: pki.FingerprintOfKeys(pub, testEncryptionKey), AcceptedAt: s.at,
		NATSUserKey: testUserKey1, JoinToken: joinToken,
	})
	req := pki.JoinRequest{
		Token: "osapi_jt_t1.c2VjcmV0", MachineID: "m-1", Hostname: "web-01",
		PublicKey: pub, EncryptionKey: testEncryptionKey, NATSUserKey: testUserKey2,
	}
	req.Sign(priv)
	other := s.other()
	other.SetRevoker(revoker)
	other.SetJoinTokens(tokensOf{calls: new(int)}.mock(s.ctrl))

	return func() error {
		_, err := other.Join(context.Background(), req)

		return err
	}
}

func (s *StorePublicTestSuite) TestJoin() {
	s.Run("when the token admits, the machine is admitted at once, with the token named", func() {
		s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
		s.pending("m-1", "web-01")
		s.put("rejected.m-1", admission.Record{MachineID: "m-1"})
		s.put("revoked.m-1", admission.Record{MachineID: "m-1"})
		req := joinRequest("osapi_jt_t1.secret")

		key, err := s.watcher.Join(context.Background(), req)

		s.Require().NoError(err)
		s.Len(key, ed25519.PublicKeySize, "the controller's key, for the agent to keep")
		got, err := s.watcher.Get(context.Background(), "m-1")
		s.Require().NoError(err)
		s.Equal(types.AdmissionAdmitted, got.State)
		s.Equal("t1", got.JoinToken)
		s.Equal(map[string]string{"group": "web"}, got.JoinLabels, "the token's labels are kept")
		s.Equal(pki.FingerprintOfKeys(req.PublicKey, req.EncryptionKey), got.Fingerprint)
		s.NotContains(s.kv.data, admission.KVPrefix()+"m-1")
		s.NotContains(s.kv.data, "rejected.m-1")
		s.NotContains(s.kv.data, "revoked.m-1")
	})

	s.Run(
		"when the reply was lost, the same machine, key and token join again with no use",
		func() {
			calls := 0
			s.watcher.SetJoinTokens(tokensOf{calls: &calls}.mock(gomock.NewController(s.T())))
			req := joinRequest("osapi_jt_t1.c2VjcmV0")

			_, err := s.watcher.Join(context.Background(), req)
			s.Require().NoError(err)
			got, err := s.watcher.Get(context.Background(), "m-1")
			s.Require().NoError(err)
			s.Equal(map[string]string{"group": "web"}, got.JoinLabels)
			key, err := s.watcher.Join(context.Background(), req)

			s.Require().NoError(err)
			s.Len(key, ed25519.PublicKeySize)
			s.Equal(1, calls, "one use of the token")

			bad := joinRequest("not-a-token")
			_, err = s.watcher.Join(context.Background(), bad)
			s.Error(err)
			s.Equal(1, calls)
		},
	)

	// An agent makes a new NATS user key for each join. The machine has the
	// last one only, and the user before it is revoked. A renewal of that user
	// during its revocation gets no JWT, which would be later than it.
	for _, tc := range []struct {
		name string
		// joinToken is the token of the admitted record.
		joinToken string
		cutErr    error
		wantCalls int
	}{
		{
			name:      "when a join is answered again with a new NATS user key, the machine has the new one",
			joinToken: "t1", wantCalls: 1,
		},
		{
			name:      "when a join of a new token has a new NATS user key, the machine has the new one",
			joinToken: "t0", wantCalls: 2,
		},
		{
			name:      "when the NATS user cannot be revoked, a join that is answered again fails",
			joinToken: "t1", cutErr: errors.New("kv: down"), wantCalls: 1,
		},
		{
			name:      "when the NATS user cannot be revoked, a join of a new token fails",
			joinToken: "t0", cutErr: errors.New("kv: down"), wantCalls: 2,
		},
	} {
		s.Run(tc.name, func() {
			calls := 0
			released := []string{}
			s.watcher.SetJoinTokens(tokensOf{calls: &calls, released: &released}.
				mock(gomock.NewController(s.T())))
			pub, priv, err := ed25519.GenerateKey(rand.Reader)
			s.Require().NoError(err)
			req := pki.JoinRequest{
				Token: "osapi_jt_t1.c2VjcmV0", MachineID: "m-1", Hostname: "web-01",
				PublicKey: pub, EncryptionKey: testEncryptionKey,
			}
			// join joins with the NATS user key, and is the admitted record after it.
			join := func(key string) (*admission.AcceptedAgent, error) {
				req.NATSUserKey = key
				req.Sign(priv)
				_, joinErr := s.watcher.Join(context.Background(), req)
				r, err := s.watcher.LookupAgentKey(context.Background(), "m-1")
				s.Require().NoError(err)

				return r, joinErr
			}
			r, err := join(testUserKey1)
			s.Require().NoError(err)
			r.JoinToken = tc.joinToken
			s.put(admission.AcceptedKVPrefix+"m-1", r)
			admission.ResetKeyCache(s.watcher)
			renewal := pki.RenewRequest{
				MachineID:   "m-1",
				NATSUserKey: testUserKey1,
				At:          s.at.Unix(),
			}
			renewal.Sign(priv)
			data, err := json.Marshal(renewal)
			s.Require().NoError(err)
			revoker := admissionMocks.NewMockRevoker(s.ctrl)
			revoker.EXPECT().Revoke(gomock.Any(), testUserKey1).
				DoAndReturn(func(context.Context, string) error {
					reply := s.renew(data, func(userKey, _ string) (string, error) {
						return "jwt-for-" + userKey, nil
					})
					s.Contains(reply.Error, "join again")
					s.Empty(reply.NATS.JWT)

					return tc.cutErr
				})
			s.watcher.SetRevoker(revoker)

			r, err = join(testUserKey2)

			s.Equal(testUserKey2, r.NATSUserKey)
			// The auth callout finds the machine by its new key.
			s.Equal("m-1", string(s.kv.data["natsuser."+testUserKey2]))
			s.Equal(tc.wantCalls, calls)
			if tc.cutErr == nil {
				s.NoError(err)
				s.Empty(r.ReplacedNATSUserKeys)

				return
			}
			s.ErrorContains(err, "revoke the NATS user of m-1: kv: down")
			s.Equal([]string{testUserKey1}, r.ReplacedNATSUserKeys)
			// The token admitted the machine, so it does not get its use back.
			s.Empty(released)

			// The next join revokes each user that is left.
			revoker.EXPECT().Revoke(gomock.Any(), testUserKey1).Return(nil)
			revoker.EXPECT().Revoke(gomock.Any(), testUserKey2).Return(nil)

			r, err = join(testUserKey3)

			s.NoError(err)
			s.Equal(testUserKey3, r.NATSUserKey)
			s.Empty(r.ReplacedNATSUserKeys)
			// The join took no second use of the token.
			s.Equal(tc.wantCalls, calls)
		})
	}

	s.Run("when a removal of the machine runs, the same join needs a token that admits", func() {
		s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
		req := joinRequest("osapi_jt_t1.secret")
		_, err := s.watcher.Join(context.Background(), req)
		s.Require().NoError(err)
		s.put("revoked.m-1", admission.Record{MachineID: "m-1"})
		s.watcher.SetJoinTokens(
			tokensOf{err: jointoken.ErrUsed}.mock(gomock.NewController(s.T())))

		_, err = s.watcher.Join(context.Background(), req)

		s.ErrorIs(err, jointoken.ErrUsed)
	})

	s.Run(
		"when a removal of the machine did not end, a join with a new token ends it first",
		func() {
			revoker, cut := s.revoker()
			join := s.rejoin("t0", revoker)
			s.put("revoked.m-1", admission.Record{MachineID: "m-1"})
			s.kv.afterDelete = func(key string) {
				if key == "revoked.m-1" {
					// Else a renewal of testUserKey1 could get a JWT after its revocation.
					s.Equal([]string{testUserKey1}, *cut)
					s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
				}
			}

			s.Require().NoError(join())

			s.Equal([]string{testUserKey1}, *cut)
			s.NotContains(s.kv.data, "revoked.m-1")
			r, err := s.watcher.LookupAgentKey(context.Background(), "m-1")
			s.Require().NoError(err)
			s.Equal(testUserKey2, r.NATSUserKey)
		},
	)

	s.Run("when a removal of the machine still cannot end, a join with a new token fails", func() {
		revoker := admissionMocks.NewMockRevoker(s.ctrl)
		revoker.EXPECT().Revoke(gomock.Any(), testUserKey1).Return(errors.New("kv: down"))
		join := s.rejoin("t0", revoker)
		s.put("revoked.m-1", admission.Record{MachineID: "m-1"})

		s.ErrorContains(join(), "revoke the NATS user of m-1: kv: down")

		s.Contains(s.kv.data, "revoked.m-1")
		r, err := s.watcher.LookupAgentKey(context.Background(), "m-1")
		s.Require().NoError(err)
		s.Equal(testUserKey1, r.NATSUserKey)
	})

	s.Run("when the machine is admitted with a different key, the join is refused", func() {
		s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
		first := joinRequest("osapi_jt_t1.secret")
		_, err := s.watcher.Join(context.Background(), first)
		s.Require().NoError(err)

		_, err = s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.ErrorIs(err, admission.ErrMachineAdmitted)
		got, err := s.watcher.Get(context.Background(), "m-1")
		s.Require().NoError(err)
		s.Equal(
			pki.FingerprintOfKeys(first.PublicKey, first.EncryptionKey),
			got.Fingerprint,
		)
	})

	s.Run(
		"when the machine is admitted with the same key, a join of a new token admits it",
		func() {
			calls := 0
			s.watcher.SetJoinTokens(tokensOf{calls: &calls}.mock(gomock.NewController(s.T())))
			req := joinRequest("osapi_jt_t1.c2VjcmV0")
			_, err := s.watcher.Join(context.Background(), req)
			s.Require().NoError(err)
			s.put(admission.AcceptedKVPrefix+"m-1", func() admission.AcceptedAgent {
				r, err := s.watcher.LookupAgentKey(context.Background(), "m-1")
				s.Require().NoError(err)
				r.JoinToken = "t0"

				return *r
			}())
			admission.ResetKeyCache(s.watcher)

			_, err = s.watcher.Join(context.Background(), req)

			s.NoError(err)
			s.Equal(2, calls)
		},
	)

	s.Run("when the machine was deleted, a join with a new key admits it", func() {
		s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
		_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))
		s.Require().NoError(err)
		delete(s.kv.data, admission.AcceptedKVPrefix+"m-1")
		admission.ResetKeyCache(s.watcher)

		_, err = s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.NoError(err)
	})

	s.Run("when the request is not signed by its key, nothing is admitted", func() {
		s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
		req := joinRequest("osapi_jt_t1.secret")
		req.Hostname = "other"

		_, err := s.watcher.Join(context.Background(), req)

		s.ErrorIs(err, admission.ErrJoinSignature)
		s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
	})

	s.Run("when the encryption key is not a P-256 key, nothing is admitted", func() {
		s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		s.Require().NoError(err)
		req := pki.JoinRequest{
			Token:         "osapi_jt_t1.secret",
			MachineID:     "m-1",
			Hostname:      "web-01",
			PublicKey:     pub,
			EncryptionKey: "XA7NTLWJ2ECILFDLHORNVYROXOK65ONQ2SJYHRNAWRJZ3UXMVXIGUVJM",
		}
		req.Sign(priv)

		_, err = s.watcher.Join(context.Background(), req)

		s.ErrorIs(err, admission.ErrJoinEncryptionKey)
		s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
	})

	s.Run("when the NATS user key is not a user public key, the join changes nothing", func() {
		calls := 0
		s.watcher.SetJoinTokens(tokensOf{calls: &calls}.mock(gomock.NewController(s.T())))
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		s.Require().NoError(err)
		req := pki.JoinRequest{
			Token: "osapi_jt_t1.c2VjcmV0", MachineID: "m-1", Hostname: "web-01",
			PublicKey: pub, EncryptionKey: testEncryptionKey, NATSUserKey: "example",
		}
		req.Sign(priv)

		_, err = s.watcher.Join(context.Background(), req)

		s.Require().ErrorIs(err, admission.ErrJoinNATSUserKey)
		// The token keeps its use.
		s.Zero(calls)
		s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")

		// The same join of an admitted machine is not answered again.
		req.NATSUserKey = testUserKey1
		req.Sign(priv)
		_, err = s.watcher.Join(context.Background(), req)
		s.Require().NoError(err)
		admitted := s.kv.data[admission.AcceptedKVPrefix+"m-1"]
		req.NATSUserKey = "example"
		req.Sign(priv)

		_, err = s.watcher.Join(context.Background(), req)

		s.Require().ErrorIs(err, admission.ErrJoinNATSUserKey)
		s.Equal(admitted, s.kv.data[admission.AcceptedKVPrefix+"m-1"])
	})

	s.Run("when the token does not admit, its error comes back and nothing is admitted", func() {
		s.watcher.SetJoinTokens(
			tokensOf{err: jointoken.ErrExpired}.mock(gomock.NewController(s.T())),
		)

		_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.ErrorIs(err, jointoken.ErrExpired)
		s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
	})

	// m-1 asks to join as web-01. The admitted machine m-2 has no
	// registration here: a machine keeps its name while it is offline.
	heldTests := []struct {
		name    string
		id      string
		host    string
		token   string
		wantErr error
		want    string
		uses    int
	}{
		{
			name:    "when a different admitted machine has the hostname, the join is refused with no use",
			id:      "m-2",
			host:    "web-01",
			token:   "osapi_jt_t1.c2VjcmV0",
			wantErr: job.ErrHostnameHeld,
			want:    "web-01 is a name of machine m-2",
		},
		{
			name:    "when the hostname is the machine ID of an admitted machine, the join is refused with no use",
			id:      "web-01",
			host:    "app-01",
			token:   "osapi_jt_t1.c2VjcmV0",
			wantErr: job.ErrHostnameHeld,
			want:    "web-01 is a name of machine web-01",
		},
		{
			name:    "when the machine ID is the hostname of an admitted machine, the join is refused with no use",
			id:      "m-2",
			host:    "m-1",
			token:   "osapi_jt_t1.c2VjcmV0",
			wantErr: job.ErrHostnameHeld,
			want:    "m-1 is a name of machine m-2",
		},
		{
			name:    "when the token does not admit, its error does not tell which machine has the name",
			id:      "m-2",
			host:    "web-01",
			token:   "osapi_jt_t9.c2VjcmV0",
			wantErr: jointoken.ErrInvalid,
			want:    jointoken.ErrInvalid.Error(),
		},
		{
			name: "when no admitted machine has a name of the machine, the join takes a use",
			id:   "m-2", host: "web-02", token: "osapi_jt_t1.c2VjcmV0", uses: 1,
		},
	}
	for _, tt := range heldTests {
		s.Run(tt.name, func() {
			calls := 0
			s.watcher.SetJoinTokens(tokensOf{calls: &calls}.mock(gomock.NewController(s.T())))
			s.put(admission.AcceptedKVPrefix+tt.id,
				admission.AcceptedAgent{MachineID: tt.id, Hostname: tt.host})

			_, err := s.watcher.Join(context.Background(), joinRequest(tt.token))

			s.Equal(tt.uses, calls)
			if tt.wantErr == nil {
				s.Require().NoError(err)
				s.Contains(s.kv.data, admission.AcceptedKVPrefix+"m-1")

				return
			}
			s.ErrorIs(err, tt.wantErr)
			s.ErrorContains(err, tt.want)
			s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
		})
	}

	s.Run("when a different join takes the last use, nothing is admitted", func() {
		s.watcher.SetJoinTokens(tokensOf{spent: true}.mock(gomock.NewController(s.T())))

		_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.ErrorIs(err, jointoken.ErrUsed)
		s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
	})

	s.Run("when the controller has no store of tokens, it takes no join", func() {
		_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.ErrorIs(err, admission.ErrNoJoinTokens)
	})

	s.Run("when a join through the API has no NATS user key, it records no NATS user", func() {
		s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		s.Require().NoError(err)
		req := pki.JoinRequest{
			Token:         "osapi_jt_t1.secret",
			MachineID:     "m-1",
			Hostname:      "web-01",
			PublicKey:     pub,
			EncryptionKey: "BH0Fq2u2_BBIGuYw6KRZYg4I1pT5DACIZUCrhDK5Y7Phpl1MRex_y4Y60InurvbYIiZDQ2MHIcmOXF8SfLlA5fs",
		}
		req.Sign(priv)

		_, err = s.watcher.Join(context.Background(), req)

		s.Require().NoError(err)
		s.Contains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
		for key := range s.kv.data {
			s.NotContains(key, "natsuser.")
		}
	})

	for prefix, want := range map[string]string{
		admission.AcceptedKVPrefix: "get accepted agent m-1",
		"revoked.":                 "read the revoked record of m-1",
	} {
		s.Run("when the "+prefix+" record cannot be read, the join fails and takes no use", func() {
			calls := 0
			s.watcher.SetJoinTokens(tokensOf{calls: &calls}.mock(gomock.NewController(s.T())))
			s.kv.failGet = prefix

			_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.c2VjcmV0"))

			s.ErrorContains(err, want)
			s.Equal(0, calls)
			s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
		})
	}

	s.Run("when the record cannot be written, it is the error", func() {
		s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
		admission.SetMarshalFn(func(any) ([]byte, error) { return nil, errors.New("no marshal") })

		_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.ErrorContains(err, "admit m-1")
	})

	s.Run("when the record cannot be stored, the token gets its use back", func() {
		released := []string{}
		s.watcher.SetJoinTokens(tokensOf{released: &released}.mock(gomock.NewController(s.T())))
		s.kv.failPut = admission.AcceptedKVPrefix

		_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.ErrorContains(err, "admit m-1")
		s.Equal([]string{"t1"}, released)
		s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
	})

	s.Run("when the use cannot be given back, the join is still the error", func() {
		released := []string{}
		s.watcher.SetJoinTokens(tokensOf{
			released:   &released,
			releaseErr: errors.New("kv: down"),
		}.mock(gomock.NewController(s.T())))
		s.kv.failPut = admission.AcceptedKVPrefix

		_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.ErrorContains(err, "admit m-1")
		s.Equal([]string{"t1"}, released)
	})

	// Two joins for one machine ID at once, each on its own controller: the
	// other one admits after this one read that the machine has no record.
	for name, read := range map[string]int{
		"after this one looked for another key":   2,
		"after this one read the record to write": 3,
	} {
		s.Run(
			"when another controller admits the machine "+name+", the join is refused, and gives its use back",
			func() {
				released := []string{}
				s.watcher.SetJoinTokens(
					tokensOf{released: &released}.mock(gomock.NewController(s.T())))
				first := joinRequest("osapi_jt_t1.secret")
				s.duringRead(admission.AcceptedKVPrefix+"m-1", read, func() {
					other := s.other()
					other.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
					_, err := other.Join(context.Background(), first)
					s.Require().NoError(err)
				})

				_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

				s.ErrorIs(err, admission.ErrMachineAdmitted)
				s.Equal([]string{"t1"}, released)
				r, err := s.watcher.LookupAgentKey(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Equal(first.PublicKey, r.PublicKey)
			},
		)
	}

	s.Run("when an old record cannot be cleared, the machine is still admitted", func() {
		s.watcher.SetJoinTokens(tokensOf{}.mock(gomock.NewController(s.T())))
		s.put("rejected.m-1", admission.Record{MachineID: "m-1"})
		s.kv.failDelete = "rejected."

		_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.Require().NoError(err)
		s.Contains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
		s.Contains(s.kv.data, "rejected.m-1")
	})

	s.Run("when a revoked record cannot be cleared, the token gets its use back", func() {
		released := []string{}
		s.watcher.SetJoinTokens(tokensOf{released: &released}.mock(gomock.NewController(s.T())))
		s.put("revoked.m-1", admission.Record{MachineID: "m-1"})
		s.kv.failDelete = "revoked."

		_, err := s.watcher.Join(context.Background(), joinRequest("osapi_jt_t1.secret"))

		s.ErrorContains(err, "admit m-1: clear the revoked record of m-1: kv: down")
		s.Equal([]string{"t1"}, released)
		s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
	})

	// A join whose NATS user key cannot be recorded still admits. The
	// callout refuses that agent's connections until it joins again.
	s.Run("when the index cannot be written the machine is still admitted", func() {
		s.kv.failPut = "natsuser."
		user, err := nkeys.CreateUser()
		s.Require().NoError(err)
		s.joinWithUserKey(user)
		// The machine is admitted.
		_, err = s.watcher.LookupAgentKey(context.Background(), "m-1")
		s.NoError(err)
	})
}

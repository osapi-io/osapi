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

package pki_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/signer"
	"github.com/osapi-io/osapi/internal/signer/signertest"
)

type ControllerKeyPublicTestSuite struct {
	suite.Suite
}

func (s *ControllerKeyPublicTestSuite) TestRecord() {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	otherPub, _, err := pki.GenerateKey()
	s.Require().NoError(err)
	nextPub, _, err := pki.GenerateKey()
	s.Require().NoError(err)
	started := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	signed := func() pki.ControllerKeyRecord {
		r := pki.ControllerKeyRecord{Serial: 3, Current: pub, Next: nextPub, StartedAt: started}
		r.Sign(priv)

		return r
	}

	tests := []struct {
		name        string
		record      func() pki.ControllerKeyRecord
		key         pki.PublicKey
		wantSigned  bool
		wantRotates bool
	}{
		{
			name:        "the key that signed it verifies it, and it rotates to its next key",
			record:      signed,
			key:         pub,
			wantSigned:  true,
			wantRotates: true,
		},
		{
			name:        "another key does not verify it",
			record:      signed,
			key:         otherPub,
			wantRotates: true,
		},
		{
			name:        "a key of the wrong size does not verify it",
			record:      signed,
			key:         pki.PublicKey{1, 2, 3},
			wantRotates: true,
		},
		{
			name: "a field changed after the signature does not verify",
			record: func() pki.ControllerKeyRecord {
				r := signed()
				r.Serial++

				return r
			},
			key:         pub,
			wantRotates: true,
		},
		{
			name: "a time changed after the signature does not verify",
			record: func() pki.ControllerKeyRecord {
				r := signed()
				r.SwitchedAt = started

				return r
			},
			key:         pub,
			wantRotates: true,
		},
		{
			name: "a record with retired keys verifies with them",
			record: func() pki.ControllerKeyRecord {
				r := pki.ControllerKeyRecord{
					Serial:  4,
					Current: pub,
					Retired: []pki.RetiredKey{{Key: otherPub, RetiredAt: started}},
				}
				r.Sign(priv)

				return r
			},
			key:        pub,
			wantSigned: true,
		},
		{
			name: "a retired key added after the signature does not verify",
			record: func() pki.ControllerKeyRecord {
				r := signed()
				r.Retired = []pki.RetiredKey{{Key: otherPub, RetiredAt: started}}

				return r
			},
			key:         pub,
			wantRotates: true,
		},
		{
			name: "a retired time changed after the signature does not verify",
			record: func() pki.ControllerKeyRecord {
				r := pki.ControllerKeyRecord{
					Serial:  4,
					Current: pub,
					Retired: []pki.RetiredKey{{Key: otherPub, RetiredAt: started}},
				}
				r.Sign(priv)
				r.Retired[0].RetiredAt = started.Add(time.Hour)

				return r
			},
			key: pub,
		},
		{
			name: "no signature does not verify",
			record: func() pki.ControllerKeyRecord {
				r := signed()
				r.Signature = nil

				return r
			},
			key:         pub,
			wantRotates: true,
		},
		{
			name: "a record with no next key does not rotate",
			record: func() pki.ControllerKeyRecord {
				r := pki.ControllerKeyRecord{Serial: 1, Current: pub}
				r.Sign(priv)

				return r
			},
			key:        pub,
			wantSigned: true,
		},
		{
			name: "a record whose next key is its current one does not rotate",
			record: func() pki.ControllerKeyRecord {
				r := pki.ControllerKeyRecord{Serial: 1, Current: pub, Next: pub}
				r.Sign(priv)

				return r
			},
			key:        pub,
			wantSigned: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			r := tc.record()
			s.Equal(tc.wantSigned, r.SignedBy(tc.key))
			s.Equal(tc.wantRotates, r.Rotating())
		})
	}
}

// TestStoredRecordKeys reads the keys that verify a record the controller
// stored: the current, the next, the previous and each retired key that has
// not expired, in that order, and no key that is not set.
func (s *ControllerKeyPublicTestSuite) TestStoredRecordKeys() {
	keyOf := func() pki.PublicKey {
		pub, _, err := pki.GenerateKey()
		s.Require().NoError(err)

		return pub
	}
	current, next, previous, retired, expired := keyOf(), keyOf(), keyOf(), keyOf(), keyOf()

	tests := []struct {
		name     string
		setup    func(m *pki.Manager)
		wantKeys []pki.PublicKey
	}{
		{
			name: "each key that is set, in order",
			setup: func(m *pki.Manager) {
				m.SetControllerPublicKey(current)
				m.SetNextControllerPublicKey(next)
				m.SetPreviousControllerPublicKey(previous)
				m.SetRetiredControllerKeys(
					[]pki.RetiredKey{{Key: retired, RetiredAt: time.Now()}},
					time.Hour,
				)
			},
			wantKeys: []pki.PublicKey{current, next, previous, retired},
		},
		{
			name: "a retired key past its lifetime is left out",
			setup: func(m *pki.Manager) {
				m.SetControllerPublicKey(current)
				m.SetRetiredControllerKeys([]pki.RetiredKey{
					{Key: expired, RetiredAt: time.Now().Add(-2 * time.Hour)},
					{Key: retired, RetiredAt: time.Now()},
				}, time.Hour)
			},
			wantKeys: []pki.PublicKey{current, retired},
		},
		{
			name: "with no lifetime, a retired key does not expire",
			setup: func(m *pki.Manager) {
				m.SetControllerPublicKey(current)
				m.SetRetiredControllerKeys([]pki.RetiredKey{
					{Key: expired, RetiredAt: time.Now().Add(-1000 * time.Hour)},
				}, 0)
			},
			wantKeys: []pki.PublicKey{current, expired},
		},
		{
			name: "a key that is not set, or of the wrong size, is left out",
			setup: func(m *pki.Manager) {
				m.SetControllerPublicKey(current)
				m.SetRetiredControllerKeys([]pki.RetiredKey{
					{Key: []byte{1, 2, 3}, RetiredAt: time.Now()},
					{Key: retired, RetiredAt: time.Now()},
				}, time.Hour)
			},
			wantKeys: []pki.PublicKey{current, retired},
		},
		{
			name:     "no key",
			setup:    func(*pki.Manager) {},
			wantKeys: []pki.PublicKey{},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := pki.New(memfs.New(), "/keys", "controller")
			tc.setup(m)
			s.Equal(tc.wantKeys, m.StoredRecordKeys())
		})
	}

	// A record signed with a retired key past its lifetime, as a leaked old
	// key would sign it, is verified by no stored record key.
	forgedCurrent, _, err := pki.GenerateKey()
	s.Require().NoError(err)
	leaked, leakedPriv, err := pki.GenerateKey()
	s.Require().NoError(err)
	data := []byte("a forged stored job")
	sig := pki.Sign(leakedPriv, data)

	yRefusesForgedRecordTests := []struct {
		name      string
		retiredAt time.Time
		want      bool
	}{
		{name: "within its lifetime, it verifies", retiredAt: time.Now(), want: true},
		{name: "past its lifetime, it is refused", retiredAt: time.Now().Add(-169 * time.Hour)},
	}

	for _, tc := range yRefusesForgedRecordTests {
		s.Run(tc.name, func() {
			m := pki.New(memfs.New(), "/keys", "controller")
			m.SetControllerPublicKey(forgedCurrent)
			m.SetRetiredControllerKeys(
				[]pki.RetiredKey{{Key: leaked, RetiredAt: tc.retiredAt}},
				168*time.Hour,
			)
			got := false
			for _, k := range m.StoredRecordKeys() {
				got = got || pki.Verified(k, data, sig)
			}
			s.Equal(tc.want, got)
		})
	}
}

func TestControllerKeyPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ControllerKeyPublicTestSuite))
}

// TestRetiredKeyExpired reads when a retired key stops verifying.
func (s *ControllerKeyPublicTestSuite) TestRetiredKeyExpired() {
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	k := pki.RetiredKey{RetiredAt: at}

	tests := []struct {
		name     string
		now      time.Time
		lifetime time.Duration
		want     bool
	}{
		{name: "before the end of its lifetime", now: at.Add(time.Hour), lifetime: 2 * time.Hour},
		{
			name:     "at the end of its lifetime",
			now:      at.Add(2 * time.Hour),
			lifetime: 2 * time.Hour,
			want:     true,
		},
		{
			name:     "after the end of its lifetime",
			now:      at.Add(3 * time.Hour),
			lifetime: 2 * time.Hour,
			want:     true,
		},
		{name: "no lifetime never expires", now: at.Add(1000 * time.Hour)},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, k.Expired(tc.now, tc.lifetime))
		})
	}
}

func (s *ControllerKeyPublicTestSuite) TestSignWith() {
	tests := []struct {
		name string
		// down is a signer that does not answer.
		down         bool
		validateFunc func(rec pki.ControllerKeyRecord, keys *pki.Manager, err error)
	}{
		{
			name: "when the signer signs the record, the key of the manager verifies it",
			validateFunc: func(rec pki.ControllerKeyRecord, keys *pki.Manager, err error) {
				s.Require().NoError(err)
				s.True(rec.SignedBy(keys.PublicKey()))
			},
		},
		{
			name: "when the signer does not answer, the record has no signature",
			down: true,
			validateFunc: func(rec pki.ControllerKeyRecord, _ *pki.Manager, err error) {
				s.ErrorContains(err, "reach the signer")
				s.Empty(rec.Signature)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			keys := heldKeys(s.T(), "controller", tc.down)
			rec := pki.ControllerKeyRecord{Serial: 1, StartedAt: time.Now()}

			err := rec.SignWith(context.Background(), keys)

			tc.validateFunc(rec, keys, err)
		})
	}
}

// heldKeys is a manager of prefix whose keys a signer of a new directory
// holds, with its key made, or a signer that does not answer when down is
// true.
func heldKeys(
	t *testing.T,
	prefix string,
	down bool,
) *pki.Manager {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "none.sock")
	if !down {
		socket = signertest.Start(t, t.TempDir())
	}
	keys := pki.New(memfs.New(), "/none", prefix,
		pki.WithHolder(&signer.Client{Socket: socket, Timeout: 5 * time.Second}))
	if !down {
		require.NoError(t, keys.LoadOrGenerate(context.Background()))
	}

	return keys
}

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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/controller/admission"
	admissionMocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
	jobMocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
)

type KeyStorePublicTestSuite struct {
	suite.Suite

	ctx       context.Context
	mockCtrl  *gomock.Controller
	mockNC    *admissionMocks.MockNATSSubscriber
	mockKV    *admissionMocks.MockKVStore
	mockPKI   *admissionMocks.MockPKIProvider
	watcher   *admission.Watcher
	fixedTime time.Time
	pubKey    pki.PublicKey
	oldKey    pki.PublicKey
	newKey    pki.PublicKey
}

// freeNames lets each record of a name in kv succeed: a claim makes the
// record, and a name to free has none. StorePublicTestSuite tests the records
// of names in a bucket.
func freeNames(
	kv *admissionMocks.MockKVStore,
) {
	name := gomock.Cond(func(key string) bool { return strings.HasPrefix(key, "name.") })
	kv.EXPECT().
		KVCreate(gomock.Any(), "enrollment", name, gomock.Any()).
		Return(uint64(1), nil).
		AnyTimes()
	kv.EXPECT().
		KVGet(gomock.Any(), "enrollment", name).
		Return(nil, jetstream.ErrKeyNotFound).
		AnyTimes()
}

func (s *KeyStorePublicTestSuite) SetupTest() {
	s.ctx = context.Background()
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNC = admissionMocks.NewMockNATSSubscriber(s.mockCtrl)
	s.mockKV = admissionMocks.NewMockKVStore(s.mockCtrl)
	freeNames(s.mockKV)
	s.mockPKI = admissionMocks.NewMockPKIProvider(s.mockCtrl)
	s.fixedTime = time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC)
	s.pubKey = testPublicKey

	oldPub, _, err := pki.GenerateKey()
	s.Require().NoError(err)
	newPub, _, err := pki.GenerateKey()
	s.Require().NoError(err)
	s.oldKey, s.newKey = oldPub, newPub

	admission.SetNowFn(func() time.Time { return s.fixedTime })

	s.watcher = admission.NewWatcher(
		slog.Default(),
		s.mockNC,
		s.mockKV, "enrollment",
		s.mockPKI,
		false,
		"osapi",
	)
}

func (s *KeyStorePublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *KeyStorePublicTestSuite) SetupSubTest() {
	// A fresh watcher per subtest. The key cache lives on the Watcher, so a
	// record cached by an earlier case would satisfy a lookup that this case
	// expects to reach the store.
	s.watcher = admission.NewWatcher(
		slog.Default(),
		s.mockNC,
		s.mockKV, "enrollment",
		s.mockPKI,
		false,
		"osapi",
	)
}

func (s *KeyStorePublicTestSuite) TearDownSubTest() {
	admission.ResetNowFn()
}

func (s *KeyStorePublicTestSuite) TestLookupAgentKey() {
	tests := []struct {
		name         string
		machineID    string
		setupMock    func()
		validateFunc func(*admission.AcceptedAgent, error)
	}{
		{
			name:      "returns the stored record",
			machineID: "machine-001",
			setupMock: func() {
				entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(
					s.makeAcceptedJSON("machine-001", "web-01"),
				)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(entry, nil)
			},
			validateFunc: func(record *admission.AcceptedAgent, err error) {
				s.Require().NoError(err)
				s.Equal("machine-001", record.MachineID)
				s.Equal("web-01", record.Hostname)
				s.Equal(
					pki.FingerprintOf(s.pubKey),
					record.Fingerprint,
				)
			},
		},
		{
			name:      "reports a missing record as not found",
			machineID: "machine-404",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-404").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(record *admission.AcceptedAgent, err error) {
				s.Require().Error(err)
				s.Nil(record)
				s.Require().ErrorIs(err, admission.ErrAgentKeyNotFound)
				s.NotErrorIs(err, admission.ErrAgentKeyStoreUnavailable)
			},
		},
		{
			name:      "reports an unreadable store as unavailable",
			machineID: "machine-001",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, errors.New("kv error"))
			},
			validateFunc: func(record *admission.AcceptedAgent, err error) {
				s.Require().Error(err)
				s.Nil(record)
				s.Require().ErrorIs(err, admission.ErrAgentKeyStoreUnavailable)
				s.NotErrorIs(err, admission.ErrAgentKeyNotFound)
			},
		},
		{
			name:      "reports an undecodable record as unavailable",
			machineID: "machine-001",
			setupMock: func() {
				entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte("bad json"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(entry, nil)
			},
			validateFunc: func(record *admission.AcceptedAgent, err error) {
				s.Require().Error(err)
				s.Nil(record)
				s.Require().ErrorIs(err, admission.ErrAgentKeyStoreUnavailable)
				s.NotErrorIs(err, admission.ErrAgentKeyNotFound)
			},
		},
		{
			// The second lookup does not read the store: the Get is
			// expected one time.
			name:      "when a record was read the next lookup takes it from the cache",
			machineID: "machine-001",
			setupMock: func() {
				entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(s.makeAcceptedJSON("machine-001", "web-01"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(entry, nil).
					Times(1)
			},
			validateFunc: func(first *admission.AcceptedAgent, err error) {
				s.Require().NoError(err)
				second, err := s.watcher.LookupAgentKey(s.ctx, "machine-001")
				s.Require().NoError(err)
				s.Equal(first, second)
			},
		},
		{
			// The cached record is shared, so a caller must not change
			// what the next lookup returns.
			name:      "when a caller changes the record the next lookup returns a copy",
			machineID: "machine-001",
			setupMock: func() {
				entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(s.makeAcceptedJSON("machine-001", "web-01"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(entry, nil).
					Times(1)
			},
			validateFunc: func(first *admission.AcceptedAgent, err error) {
				s.Require().NoError(err)
				first.Hostname = "attacker-01"
				second, err := s.watcher.LookupAgentKey(s.ctx, "machine-001")
				s.Require().NoError(err)
				s.Equal("web-01", second.Hostname)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setupMock()

			tc.validateFunc(s.watcher.LookupAgentKey(s.ctx, tc.machineID))
		})
	}
}

// TestRenameAgentKey records a new hostname on an accepted record, and
// keeps its machine ID and keys.
func (s *KeyStorePublicTestSuite) TestRenameAgentKey() {
	admitted := func() {
		entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
		entry.EXPECT().Value().Return(s.makeAcceptedJSON("machine-001", "web-01"))
		entry.EXPECT().Revision().Return(uint64(7)).AnyTimes()
		s.mockKV.EXPECT().
			KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
			Return(entry, nil)
	}
	// stored is the bucket with machine-001 admitted, and not revoked.
	stored := func() {
		admitted()
		s.mockKV.EXPECT().
			KVGet(gomock.Any(), "enrollment", "revoked.machine-001").
			Return(nil, jetstream.ErrKeyNotFound)
	}
	// gone is the bucket after another controller removed the record.
	gone := func() {
		s.mockKV.EXPECT().
			KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
			Return(nil, jetstream.ErrKeyNotFound)
	}
	// others is the bucket with a second admitted machine, machine-002,
	// named hostname.
	others := func(hostname string) {
		s.mockKV.EXPECT().
			KVKeys(gomock.Any(), "enrollment").
			Return([]string{"accepted.machine-001", "accepted.machine-002", "enrollment.machine-003"}, nil)
		entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
		entry.EXPECT().Value().Return(s.makeAcceptedJSON("machine-002", hostname))
		s.mockKV.EXPECT().
			KVGet(gomock.Any(), "enrollment", "accepted.machine-002").
			Return(entry, nil)
	}
	tests := []struct {
		name      string
		setupMock func()
		wantErr   string
		// wantLog is in the log of the controller.
		wantLog string
	}{
		{
			name: "when the record exists, it holds the new hostname",
			setupMock: func() {
				stored()
				others("app-01")
				s.mockKV.EXPECT().
					KVUpdate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any(), uint64(7)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var r admission.AcceptedAgent
						s.Require().NoError(json.Unmarshal(data, &r))
						s.Equal("db-01", r.Hostname)
						s.Equal("machine-001", r.MachineID)
						s.Equal(pki.PublicKey(s.pubKey), pki.PublicKey(r.PublicKey))

						return 1, nil
					})
			},
		},
		{
			name:      "when there is no record, it is an error",
			setupMock: gone,
			wantErr:   "no stored key for agent: machine-001",
		},
		{
			name: "when another controller removed a record that the cache has, it is an error",
			setupMock: func() {
				admitted()
				_, err := s.watcher.LookupAgentKey(s.ctx, "machine-001")
				s.Require().NoError(err)
				gone()
			},
			wantErr: "no stored key for agent: machine-001",
		},
		{
			name: "when another controller removes the record during the rename, it is not put back",
			setupMock: func() {
				stored()
				others("app-01")
				s.mockKV.EXPECT().
					KVUpdate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any(), uint64(7)).
					DoAndReturn(func(context.Context, string, string, []byte, uint64) (uint64, error) {
						gone()
						// The release of the claimed name reads the record.
						gone()

						return 0, jetstream.ErrKeyRevisionMismatch
					})
			},
			wantErr: "no stored key for agent: machine-001",
		},
		{
			name: "when the machine has a revoked record, it is refused",
			setupMock: func() {
				admitted()
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(jobMocks.NewMockKeyValueEntry(s.mockCtrl), nil)
			},
			wantErr: "the machine is revoked: machine-001",
		},
		{
			name: "when the revoked record cannot be read, it is an error",
			setupMock: func() {
				admitted()
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil, errors.New("kv down"))
			},
			wantErr: "read the revoked record of machine-001: kv down",
		},
		{
			// GHSA-m92w-c649-c8jf: an agent cannot take the name, and with it
			// the jobs and the sealed secrets, of an offline machine.
			name: "when a different admitted machine has the hostname, it is refused",
			setupMock: func() {
				stored()
				others("db-01")
			},
			wantErr: "the name is held by a different admitted machine: db-01 is a name of " +
				"machine machine-002; use a different name, or delete that machine first: " +
				"osapi client admission delete --machine-id machine-002",
		},
		{
			name: "when the hostname is the machine ID of a different machine, it is refused",
			setupMock: func() {
				stored()
				s.mockKV.EXPECT().
					KVKeys(gomock.Any(), "enrollment").
					Return([]string{"accepted.machine-001", "accepted.db-01"}, nil)
			},
			wantErr: "db-01 is a name of machine db-01",
		},
		{
			name: "when the admitted machines cannot be listed, it is an error",
			setupMock: func() {
				stored()
				s.mockKV.EXPECT().
					KVKeys(gomock.Any(), "enrollment").
					Return(nil, errors.New("kv down"))
			},
			wantErr: "list admitted machines",
		},
		{
			name: "when a different admitted machine cannot be read, it is an error",
			setupMock: func() {
				stored()
				s.mockKV.EXPECT().
					KVKeys(gomock.Any(), "enrollment").
					Return([]string{"accepted.machine-002"}, nil)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-002").
					Return(nil, errors.New("kv down"))
			},
			wantErr: "kv down",
		},
		{
			name: "when other admitted records are gone or do not decode, they are left out",
			setupMock: func() {
				stored()
				s.mockKV.EXPECT().
					KVKeys(gomock.Any(), "enrollment").
					Return([]string{"accepted.machine-002", "accepted.machine-003"}, nil)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-002").
					Return(nil, jetstream.ErrKeyNotFound)
				entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte("{"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-003").
					Return(entry, nil)
				s.mockKV.EXPECT().
					KVUpdate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any(), uint64(7)).
					Return(uint64(8), nil)
			},
			wantLog: "machine_id=machine-003",
		},
		{
			name: "when the record does not encode, it is an error",
			setupMock: func() {
				stored()
				others("app-01")
				// The release of the claimed name reads the record.
				admitted()
				admission.SetMarshalFn(
					func(any) ([]byte, error) { return nil, errors.New("encode") },
				)
			},
			wantErr: "marshal accepted agent machine-001",
		},
		{
			name: "when the store refuses the write, it is an error",
			setupMock: func() {
				stored()
				others("app-01")
				s.mockKV.EXPECT().
					KVUpdate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any(), uint64(7)).
					Return(uint64(0), errors.New("kv error"))
				admitted()
			},
			wantErr: "store accepted agent machine-001",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer admission.ResetMarshalFn()
			var log bytes.Buffer
			s.watcher = admission.NewWatcher(
				slog.New(slog.NewTextHandler(&log, nil)),
				s.mockNC, s.mockKV, "enrollment", s.mockPKI, false, "osapi",
			)
			tc.setupMock()

			err := s.watcher.RenameAgentKey(s.ctx, "machine-001", "db-01")
			s.Contains(log.String(), tc.wantLog)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *KeyStorePublicTestSuite) TestRemoveAgentKey() {
	const userKey = testUserKey1
	withUser := func(natsUser string) []byte {
		data, err := json.Marshal(admission.AcceptedAgent{
			MachineID:   "machine-001",
			Hostname:    "web-01",
			PublicKey:   s.pubKey,
			NATSUserKey: natsUser,
		})
		s.Require().NoError(err)

		return data
	}
	lookup := func(value []byte, err error) {
		var e jetstream.KeyValueEntry
		if value != nil {
			m := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
			m.EXPECT().Value().Return(value)
			m.EXPECT().Revision().Return(uint64(7)).AnyTimes()
			e = m
		}
		s.mockKV.EXPECT().
			KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
			Return(e, err)
	}
	// marked is the revoked record of the machine, which comes before the rest
	// of the removal.
	marked := func() *gomock.Call {
		return s.mockKV.EXPECT().
			KVPut(gomock.Any(), "enrollment", "revoked.machine-001", gomock.Any()).
			DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
				var r admission.Record
				s.Require().NoError(json.Unmarshal(data, &r))
				s.Equal("web-01", r.Hostname)

				return 1, nil
			})
	}
	// deleted is the delete at the revision that the removal read.
	deleted := func(err error) *gomock.Call {
		return s.mockKV.EXPECT().
			KVDeleteRevision(gomock.Any(), "enrollment", "accepted.machine-001", uint64(7)).
			Return(err)
	}
	// revoker gives the watcher a revoker, and returns it.
	revoker := func() *admissionMocks.MockRevoker {
		r := admissionMocks.NewMockRevoker(s.mockCtrl)
		s.watcher.SetRevoker(r)

		return r
	}

	tests := []struct {
		name         string
		machineID    string
		setupMock    func()
		validateFunc func(error)
	}{
		{
			name:      "keeps a revoked record, then removes the stored record",
			machineID: "machine-001",
			setupMock: func() {
				lookup(withUser(""), nil)
				gomock.InOrder(marked(), deleted(nil))
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
			},
		},
		{
			name:      "when the record changes at each try it returns the error, and deletes nothing",
			machineID: "machine-001",
			setupMock: func() {
				for range 5 {
					lookup(withUser(""), nil)
					marked()
					deleted(jetstream.ErrKeyRevisionMismatch)
				}
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "machine-001: it changed 5 times")
			},
		},
		{
			name:      "returns error when the delete fails",
			machineID: "machine-001",
			setupMock: func() {
				lookup(withUser(""), nil)
				marked()
				deleted(errors.New("delete error"))
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "remove accepted agent machine-001")
			},
		},
		{
			// With a revoker, a removal cuts the NATS user that the
			// machine joined with before it deletes the record, and after
			// the revoked record refuses each renewal.
			name:      "when it has a revoker it revokes the machine's NATS user, then removes the record",
			machineID: "machine-001",
			setupMock: func() {
				r := revoker()
				lookup(withUser(userKey), nil)
				gomock.InOrder(
					marked(),
					r.EXPECT().Revoke(gomock.Any(), userKey).Return(nil),
					deleted(nil),
				)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:      "when the machine has no NATS user of its own it revokes nothing",
			machineID: "machine-001",
			setupMock: func() {
				revoker()
				lookup(withUser(""), nil)
				marked()
				deleted(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:      "when the machine is not admitted it revokes nothing and keeps no record",
			machineID: "machine-001",
			setupMock: func() {
				revoker()
				lookup(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:      "when the lookup before a revocation fails it keeps the record",
			machineID: "machine-001",
			setupMock: func() {
				revoker()
				lookup(nil, errors.New("kv down"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "kv down")
			},
		},
		{
			// A revocation that fails leaves the record for the removal to
			// run again.
			name:      "when the revocation fails it keeps the record",
			machineID: "machine-001",
			setupMock: func() {
				r := revoker()
				lookup(withUser(userKey), nil)
				marked()
				r.EXPECT().Revoke(gomock.Any(), userKey).Return(errors.New("no record"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "revoke the NATS user of machine-001: no record")
			},
		},
		{
			// A removed agent stops verifying at once, and not when a cache
			// entry would expire: the store is read again after the removal.
			name:      "when the record was cached the next lookup reads the store again",
			machineID: "machine-001",
			setupMock: func() {
				lookup(s.makeAcceptedJSON("machine-001", "web-01"), nil)
				_, err := s.watcher.LookupAgentKey(s.ctx, "machine-001")
				s.Require().NoError(err)
				lookup(s.makeAcceptedJSON("machine-001", "web-01"), nil)
				marked()
				deleted(nil)
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				lookup(nil, jetstream.ErrKeyNotFound)
				_, err = s.watcher.LookupAgentKey(s.ctx, "machine-001")
				s.ErrorIs(err, admission.ErrAgentKeyNotFound)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setupMock()

			tc.validateFunc(s.watcher.RemoveAgentKey(s.ctx, tc.machineID))
		})
	}
}

// makeAcceptedJSON creates serialized AcceptedAgent JSON.
func (s *KeyStorePublicTestSuite) makeAcceptedJSON(
	machineID string,
	hostname string,
) []byte {
	s.T().Helper()

	record := admission.AcceptedAgent{
		MachineID:   machineID,
		Hostname:    hostname,
		PublicKey:   s.pubKey,
		Fingerprint: pki.FingerprintOf(s.pubKey),
		AcceptedAt:  s.fixedTime,
	}

	data, err := json.Marshal(record)
	s.Require().NoError(err)

	return data
}

func TestKeyStorePublicTestSuite(t *testing.T) {
	// Not parallel: this package's tests swap package-level seams, and a
	// parallel suite races them over those globals.
	suite.Run(t, new(KeyStorePublicTestSuite))
}

// existing returns a KV entry holding the record a rotation replaces.
func (s *KeyStorePublicTestSuite) existing() []byte {
	s.T().Helper()

	data, err := json.Marshal(admission.AcceptedAgent{
		MachineID:  "machine-001",
		Hostname:   "web-01",
		PublicKey:  s.oldKey,
		AcceptedAt: s.fixedTime.Add(-time.Hour),
	})
	s.Require().NoError(err)

	return data
}

func (s *KeyStorePublicTestSuite) TestForgetAgentKey() {
	record, err := json.Marshal(admission.AcceptedAgent{
		MachineID: "machine-001",
		Hostname:  "web-01",
		PublicKey: s.pubKey,
	})
	s.Require().NoError(err)
	// read expects one read of the record from the store.
	read := func() {
		m := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
		m.EXPECT().Value().Return(record)
		s.mockKV.EXPECT().
			KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
			Return(m, nil)
	}

	tests := []struct {
		name string
		// cache reads the record into the cache before the forget.
		cache        bool
		validateFunc func(forgot bool)
	}{
		{
			name:  "when the cache has the key, it drops it and the next lookup reads the store",
			cache: true,
			validateFunc: func(forgot bool) {
				s.True(forgot)
				read()
				_, err := s.watcher.LookupAgentKey(s.ctx, "machine-001")
				s.NoError(err)
			},
		},
		{
			name: "when the cache does not have the key, it reports none",
			validateFunc: func(forgot bool) {
				s.False(forgot)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.cache {
				read()
				_, err := s.watcher.LookupAgentKey(s.ctx, "machine-001")
				s.Require().NoError(err)
			}

			tc.validateFunc(s.watcher.ForgetAgentKey("machine-001"))
		})
	}
}

func (s *KeyStorePublicTestSuite) TestRecordAgentKey() {
	// stored is the bucket with data as the record of the machine.
	stored := func(data []byte) {
		entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
		entry.EXPECT().Value().Return(data)
		entry.EXPECT().Revision().Return(uint64(7))
		s.mockKV.EXPECT().
			KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
			Return(entry, nil)
	}
	tests := []struct {
		name      string
		grace     time.Duration
		setupMock func()
		// first is an acceptance of a machine with no record.
		first        bool
		validateFunc func(admission.AcceptedAgent)
	}{
		{
			name:  "a replacement keeps the outgoing key for the grace period",
			grace: 24 * time.Hour,
			setupMock: func() {
				stored(s.existing())
			},
			validateFunc: func(stored admission.AcceptedAgent) {
				s.Equal(pki.PublicKey(s.newKey), stored.PublicKey)
				s.Equal(pki.PublicKey(s.oldKey), stored.SupersededKey)
				s.Equal(
					s.fixedTime.Add(24*time.Hour),
					stored.SupersededUntil,
					"the expiry is an instant, so a restart cannot extend it",
				)
			},
		},
		{
			name:  "with no grace configured the replacement takes effect at once",
			grace: 0,
			setupMock: func() {
				stored(s.existing())
			},
			validateFunc: func(stored admission.AcceptedAgent) {
				s.Equal(pki.PublicKey(s.newKey), stored.PublicKey)
				s.Empty(stored.SupersededKey)
				s.True(stored.SupersededUntil.IsZero())
			},
		},
		{
			name:  "re-accepting the same key is not a rotation",
			grace: 24 * time.Hour,
			setupMock: func() {
				data, err := json.Marshal(admission.AcceptedAgent{
					MachineID: "machine-001",
					Hostname:  "web-01",
					PublicKey: s.newKey,
				})
				s.Require().NoError(err)
				stored(data)
			},
			validateFunc: func(stored admission.AcceptedAgent) {
				s.Empty(
					stored.SupersededKey,
					"nothing was replaced, so nothing needs a grace period",
				)
			},
		},
		{
			name:  "a first acceptance has nothing to supersede",
			grace: 24 * time.Hour,
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			first: true,
			validateFunc: func(stored admission.AcceptedAgent) {
				s.Empty(stored.SupersededKey)
			},
		},
		{
			// A new acceptance shows in the next lookup, and the record
			// that the lookup cached before does not hide it.
			name:  "when the record was cached the next lookup reads the new one",
			grace: 0,
			setupMock: func() {
				stale := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				stale.EXPECT().Value().Return(s.makeAcceptedJSON("machine-001", "web-01"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(stale, nil)
				_, err := s.watcher.LookupAgentKey(s.ctx, "machine-001")
				s.Require().NoError(err)
				stored(s.existing())
			},
			validateFunc: func(admission.AcceptedAgent) {
				fresh := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				fresh.EXPECT().Value().Return(s.makeAcceptedJSON("machine-001", "web-01-renamed"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(fresh, nil)
				record, err := s.watcher.LookupAgentKey(s.ctx, "machine-001")
				s.Require().NoError(err)
				s.Equal("web-01-renamed", record.Hostname)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.watcher = admission.NewWatcher(
				slog.Default(), s.mockNC, s.mockKV, "enrollment", s.mockPKI, false, "osapi",
			)
			s.watcher.SetRotationGracePeriod(tt.grace)
			tt.setupMock()
			if tt.first {
				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil)
			} else {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
			}
			s.mockKV.EXPECT().
				KVKeys(gomock.Any(), "enrollment").
				Return([]string{"accepted.machine-001"}, nil)

			var stored admission.AcceptedAgent

			save := func(data []byte) (uint64, error) {
				s.Require().NoError(json.Unmarshal(data, &stored))

				return uint64(8), nil
			}
			if tt.first {
				s.mockKV.EXPECT().
					KVCreate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
						return save(data)
					})
			} else {
				s.mockKV.EXPECT().
					KVUpdate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any(), uint64(7)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						return save(data)
					})
			}

			s.Require().NoError(admission.ExportRecordAgentKey(
				s.ctx,
				s.watcher,
				admission.PendingAgent{
					MachineID: "machine-001",
					Hostname:  "web-01",
					PublicKey: s.newKey,
				},
			))

			tt.validateFunc(stored)
		})
	}
}

func (s *KeyStorePublicTestSuite) TestClaimName() {
	tests := []struct {
		name string
		// get is the answer of the read of the record after the create fails.
		get          error
		validateFunc func(error)
	}{
		{
			name: "when the name is freed after the create, it is a conflict, so the change tries again",
			get:  jetstream.ErrKeyNotFound,
			validateFunc: func(err error) {
				s.True(kvconflict.Is(err))
				s.ErrorContains(err, "claim the name web-09")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			// A bucket of its own: the one of the suite lets each record of a
			// name succeed (freeNames).
			ctrl := gomock.NewController(s.T())
			kv := admissionMocks.NewMockKVStore(ctrl)
			key := admission.NameKey("web-09")
			kv.EXPECT().
				KVCreate(gomock.Any(), "enrollment", key, []byte("machine-001")).
				Return(uint64(0), jetstream.ErrKeyExists)
			kv.EXPECT().KVGet(gomock.Any(), "enrollment", key).Return(nil, tc.get)
			w := admission.NewWatcher(
				slog.Default(),
				s.mockNC,
				kv,
				"enrollment",
				s.mockPKI,
				false,
				"osapi",
			)

			tc.validateFunc(admission.ExportClaimName(s.ctx, w, "machine-001", "web-09"))
		})
	}
}

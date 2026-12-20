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
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/controller/admission"
	admissionMocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobMocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
)

type KeyStoreAdapterPublicTestSuite struct {
	suite.Suite

	ctx       context.Context
	mockCtrl  *gomock.Controller
	mockNC    *admissionMocks.MockNATSSubscriber
	mockKV    *admissionMocks.MockKVStore
	mockPKI   *admissionMocks.MockPKIProvider
	watcher   *admission.Watcher
	fixedTime time.Time
	pubKey    ed25519.PublicKey
}

func (s *KeyStoreAdapterPublicTestSuite) SetupTest() {
	s.ctx = context.Background()
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNC = admissionMocks.NewMockNATSSubscriber(s.mockCtrl)
	s.mockKV = admissionMocks.NewMockKVStore(s.mockCtrl)
	s.mockPKI = admissionMocks.NewMockPKIProvider(s.mockCtrl)
	s.fixedTime = time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC)
	s.pubKey = make(ed25519.PublicKey, ed25519.PublicKeySize)

	s.watcher = admission.NewWatcher(
		slog.Default(),
		s.mockNC,
		s.mockKV, "enrollment",
		s.mockPKI,
		false,
		"osapi",
	)
}

func (s *KeyStoreAdapterPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *KeyStoreAdapterPublicTestSuite) SetupSubTest() {
	// A fresh watcher per subtest so a record cached by an earlier case does
	// not satisfy a lookup this case expects to reach the store.
	s.watcher = admission.NewWatcher(
		slog.Default(),
		s.mockNC,
		s.mockKV, "enrollment",
		s.mockPKI,
		false,
		"osapi",
	)
}

func (s *KeyStoreAdapterPublicTestSuite) TestRenameAgentKey() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the agent has no key, it is ErrAgentKeyNotFound",
			validateFunc: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-404").
					Return(nil, jetstream.ErrKeyNotFound)

				err := s.watcher.KeyStore().RenameAgentKey(s.ctx, "machine-404", "db-01")

				s.ErrorIs(err, admission.ErrAgentKeyNotFound)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *KeyStoreAdapterPublicTestSuite) TestRefuseHeldHostname() {
	tests := []struct {
		name      string
		machineID string
		wantErr   error
	}{
		{
			name:      "when a different admitted machine has the hostname, it is ErrHostnameHeld",
			machineID: "machine-002",
			wantErr:   job.ErrHostnameHeld,
		},
		{
			name:      "when the machine has the hostname itself, it is no error",
			machineID: "machine-001",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
			entry.EXPECT().Value().
				Return([]byte(`{"machine_id":"machine-001","hostname":"web-01"}`)).AnyTimes()
			s.mockKV.EXPECT().KVKeys(gomock.Any(), "enrollment").
				Return([]string{"accepted.machine-001"}, nil)
			s.mockKV.EXPECT().KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
				Return(entry, nil).AnyTimes()

			err := s.watcher.KeyStore().RefuseHeldHostname(s.ctx, tc.machineID, "web-01")

			s.ErrorIs(err, tc.wantErr)
		})
	}
}

func (s *KeyStoreAdapterPublicTestSuite) TestLookupAgentKey() {
	tests := []struct {
		name         string
		machineID    string
		setupMock    func()
		validateFunc func(*client.AgentKey, error)
	}{
		{
			name:      "returns the stored key, the enrolled hostname and the encryption key",
			machineID: "machine-001",
			setupMock: func() {
				record := admission.AcceptedAgent{
					MachineID:     "machine-001",
					Hostname:      "web-01",
					PublicKey:     s.pubKey,
					EncryptionKey: "BH0Fq2u2_BBIGuYw6KRZYg4I1pT5DACIZUCrhDK5Y7Phpl1MRex_y4Y60InurvbYIiZDQ2MHIcmOXF8SfLlA5fs",
					Fingerprint:   pki.FingerprintOf(s.pubKey),
					AcceptedAt:    s.fixedTime,
				}
				data, err := json.Marshal(record)
				s.Require().NoError(err)

				entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(data)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(entry, nil)
			},
			validateFunc: func(key *client.AgentKey, err error) {
				s.Require().NoError(err)
				s.Equal("machine-001", key.MachineID)
				s.Equal("web-01", key.Hostname)
				s.Equal(ed25519.PublicKey(s.pubKey), key.PublicKey)
				s.Equal(
					"BH0Fq2u2_BBIGuYw6KRZYg4I1pT5DACIZUCrhDK5Y7Phpl1MRex_y4Y60InurvbYIiZDQ2MHIcmOXF8SfLlA5fs",
					key.EncryptionKey,
				)
			},
		},
		{
			name:      "maps a missing record to the client's unknown-key cause",
			machineID: "machine-404",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-404").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(key *client.AgentKey, err error) {
				s.Require().Error(err)
				s.Nil(key)
				s.Require().ErrorIs(err, client.ErrResponseKeyUnknown)
				s.NotErrorIs(err, client.ErrResponseStoreUnavailable)
			},
		},
		{
			name:      "maps an unreadable store to the client's unavailable cause",
			machineID: "machine-001",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, errors.New("kv error"))
			},
			validateFunc: func(key *client.AgentKey, err error) {
				s.Require().Error(err)
				s.Nil(key)
				s.Require().ErrorIs(err, client.ErrResponseStoreUnavailable)
				s.NotErrorIs(err, client.ErrResponseKeyUnknown)
			},
		},
		{
			name:      "maps an undecodable record to the unavailable cause",
			machineID: "machine-001",
			setupMock: func() {
				entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return([]byte("bad json"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(entry, nil)
			},
			validateFunc: func(key *client.AgentKey, err error) {
				s.Require().Error(err)
				s.Nil(key)
				s.Require().ErrorIs(err, client.ErrResponseStoreUnavailable)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMock()

			tt.validateFunc(
				s.watcher.KeyStore().LookupAgentKey(s.ctx, tt.machineID),
			)
		})
	}
}

func TestKeyStoreAdapterPublicTestSuite(t *testing.T) {
	suite.Run(t, new(KeyStoreAdapterPublicTestSuite))
}

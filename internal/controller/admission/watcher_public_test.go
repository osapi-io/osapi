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
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	natstest "github.com/nats-io/nats-server/v2/test"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditMocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/admission"
	admissionMocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
	jobMocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
)

type WatcherPublicTestSuite struct {
	suite.Suite

	ctx       context.Context
	mockCtrl  *gomock.Controller
	mockNC    *admissionMocks.MockNATSSubscriber
	mockKV    *admissionMocks.MockKVStore
	mockPKI   *admissionMocks.MockPKIProvider
	watcher   *admission.Watcher
	fixedTime time.Time
	pubKey    pki.PublicKey
}

func (s *WatcherPublicTestSuite) SetupTest() {
	s.ctx = context.Background()
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNC = admissionMocks.NewMockNATSSubscriber(s.mockCtrl)
	s.mockKV = admissionMocks.NewMockKVStore(s.mockCtrl)
	freeNames(s.mockKV)
	s.mockPKI = admissionMocks.NewMockPKIProvider(s.mockCtrl)
	s.fixedTime = time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC)
	s.pubKey = testPublicKey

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

func (s *WatcherPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *WatcherPublicTestSuite) TearDownSubTest() {
	admission.ResetKeyCache(s.watcher)
	admission.ResetMarshalFn()
	admission.ResetUnmarshalFn()
	admission.ResetNowFn()
}

func (s *WatcherPublicTestSuite) TestHandleEnrollmentRequest() {
	// otherKey is the record of machine-001, admitted with another key than
	// the one of its request.
	otherKey := func() jetstream.KeyValueEntry {
		data, err := json.Marshal(admission.AcceptedAgent{
			MachineID:   "machine-001",
			PublicKey:   []byte("admitted-pubkey"),
			Fingerprint: pki.FingerprintOfKeys([]byte("admitted-pubkey"), testEncryptionKey),
		})
		s.Require().NoError(err)
		entry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
		entry.EXPECT().Value().Return(data)

		return entry
	}
	tests := []struct {
		name      string
		setupMock func()
		msg       *nats.Msg
		// autoAdmit serves the request with a watcher that has
		// auto_admit on.
		autoAdmit bool
		// admitted are the keys of the bucket that the check of the name
		// lists.
		admitted     []string
		validateFunc func(entries []audit.Entry)
	}{
		{
			name: "stores pending agent in KV",
			setupMock: func() {
				// A new request: no pending record yet.
				// The machine is not admitted with a different key.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "enrollment", "enrollment.machine-001", gomock.Any()).
					DoAndReturn(func(
						_ context.Context, _ string,
						_ string,
						value []byte,
					) (uint64, error) {
						var stored admission.PendingAgent
						err := json.Unmarshal(value, &stored)
						s.Require().NoError(err, "stored value must be valid JSON")
						s.Equal("machine-001", stored.MachineID)
						s.Equal("web-01", stored.Hostname)
						s.Equal(
							testFingerprint,
							stored.Fingerprint,
						)
						s.Equal(testEncryptionKey, stored.EncryptionKey)
						s.False(
							stored.RequestedAt.IsZero(),
							"requested_at must be non-zero",
						)

						return uint64(1), nil
					})
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
		},
		{
			name:      "logs warning on unmarshal failure",
			setupMock: func() {},
			msg:       &nats.Msg{Data: []byte("invalid json")},
		},
		{
			// An agent older than the controller sends no encryption key.
			// Nothing is stored, so it cannot be admitted without one.
			name:      "drops a request with no encryption key",
			setupMock: func() {},
			msg: func() *nats.Msg {
				data, err := json.Marshal(pki.EnrollmentRequest{
					MachineID: "machine-001",
					Hostname:  "web-01",
					PublicKey: []byte("test-pubkey"),
				})
				s.Require().NoError(err)
				return &nats.Msg{Data: data}
			}(),
		},
		{
			name:      "drops a request whose encryption key is not a curve key",
			setupMock: func() {},
			msg: func() *nats.Msg {
				data, err := json.Marshal(pki.EnrollmentRequest{
					MachineID:     "machine-001",
					Hostname:      "web-01",
					PublicKey:     []byte("test-pubkey"),
					EncryptionKey: "UABC",
				})
				s.Require().NoError(err)
				return &nats.Msg{Data: data}
			}(),
		},
		{
			name: "a request with a different key for an admitted machine is pending for the operator",
			setupMock: func() {
				other := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				other.EXPECT().Value().Return(func() []byte {
					b, err := json.Marshal(admission.AcceptedAgent{
						MachineID: "machine-001",
						PublicKey: []byte("victim-pubkey"),
						Fingerprint: pki.FingerprintOfKeys(
							[]byte("victim-pubkey"),
							testEncryptionKey,
						),
					})
					s.Require().NoError(err)

					return b
				}())
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(other, nil)
				// It is pending, so that an operator compares its fingerprint
				// with the host and admits it.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "enrollment", "enrollment.machine-001", gomock.Any()).
					Return(uint64(1), nil)
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
		},
		{
			name: "refuses a request when the accepted record cannot be read",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, errors.New("kv down"))
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
		},
		{
			name: "logs warning on marshal failure",
			setupMock: func() {
				// The machine is not admitted with a different key.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				admission.SetMarshalFn(func(_ any) ([]byte, error) {
					return nil, errors.New("marshal error")
				})
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
		},
		{
			name: "logs warning on KV put failure",
			setupMock: func() {
				// A new request: no pending record yet.
				// The machine is not admitted with a different key.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "enrollment", "enrollment.machine-001", gomock.Any()).
					Return(uint64(0), errors.New("kv error"))
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
		},
		{
			autoAdmit: true,
			name:      "when auto_admit is on it admits a stored request",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				// Store in KV.
				// A new request: no pending record yet.
				// The machine is not admitted with a different key.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "enrollment", "enrollment.machine-001", gomock.Any()).
					Return(uint64(1), nil)

				// AcceptAgent: Get from KV.
				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				// AcceptAgent: Publish response. Verify the acceptance payload.
				s.mockPKI.EXPECT().PublicKey().Return(s.pubKey)
				s.mockNC.EXPECT().
					PublishCore(gomock.Any(), "osapi.enroll.response.machine-001", gomock.Any()).
					DoAndReturn(func(_ context.Context,
						_ string,
						data []byte,
					) error {
						var resp struct {
							Accepted            bool   `json:"accepted"`
							ControllerPublicKey []byte `json:"controller_public_key"`
						}
						err := json.Unmarshal(data, &resp)
						s.Require().NoError(err, "response must be valid JSON")
						s.True(resp.Accepted, "response must indicate acceptance")
						s.NotEmpty(
							resp.ControllerPublicKey,
							"response must include controller public key",
						)

						return nil
					})

				// AcceptAgent: Delete from KV.
				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVCreate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any()).
					Return(uint64(1), nil)
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
			validateFunc: func(entries []audit.Entry) {
				// The request and the admission are audited.
				s.Require().Len(entries, 2)
				s.Equal(audit.ActorAgent, entries[0].Actor)
				s.Equal("agent.enroll.request", entries[0].Action)
				e := entries[1]
				s.Equal(audit.ActorSystem, e.Actor)
				s.Equal("auto_admit", e.User)
				s.Equal("agent.admit", e.Action)
				s.Equal("machine-001", e.Target)
			},
		},
		{
			// The name stays with the machine that has it, also when that
			// machine is offline. The request waits for the operator.
			autoAdmit: true,
			name:      "when auto_admit is on and a different admitted machine has the hostname it stays pending",
			admitted:  []string{"accepted.machine-002"},
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "enrollment", "enrollment.machine-001", gomock.Any()).
					Return(uint64(1), nil)
				pending := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				pending.EXPECT().
					Value().
					Return(s.makePendingJSON("machine-001", "web-01", "SHA256:abc123"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(pending, nil)
				held := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				held.EXPECT().
					Value().
					Return([]byte(`{"machine_id":"machine-002","hostname":"web-01"}`))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-002").
					Return(held, nil)
				// No accepted record is written, and no response is published:
				// the mocks fail on a call that is not expected.
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
			validateFunc: func(entries []audit.Entry) {
				s.Require().Len(entries, 1)
				s.Equal("agent.enroll.request", entries[0].Action)
			},
		},
		{
			// A request carries no proof that it comes from the machine, so
			// auto_admit does not let it replace an admitted key.
			autoAdmit: true,
			name:      "when auto_admit is on it does not admit a different key for an admitted machine",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(otherKey(), nil)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "enrollment", "enrollment.machine-001", gomock.Any()).
					Return(uint64(1), nil)
				// No response is published and the accepted record is not
				// written: the mocks fail on a call that is not expected.
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
		},
		{
			autoAdmit: true,
			name:      "when another controller admits a different key during auto_admit it is not replaced",
			setupMock: func() {
				// The machine has no admission when the request arrives, and
				// none when the record is read to write it.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound).
					Times(2)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "enrollment", "enrollment.machine-001", gomock.Any()).
					Return(uint64(1), nil)
				request := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				request.EXPECT().
					Value().
					Return(s.makePendingJSON("machine-001", "web-01", "SHA256:abc123"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(request, nil)
				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil)
				s.mockKV.EXPECT().
					KVCreate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any()).
					DoAndReturn(func(context.Context, string, string, []byte) (uint64, error) {
						s.mockKV.EXPECT().
							KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
							Return(otherKey(), nil)
						// The release of the claimed names reads it too.
						s.mockKV.EXPECT().
							KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
							Return(otherKey(), nil)

						return 0, jetstream.ErrKeyExists
					})
				// No response is published and the record is not written
				// again: the mocks fail on a call that is not expected.
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
			validateFunc: func(entries []audit.Entry) {
				// Only the request is audited, and it stays for the operator.
				s.Require().Len(entries, 1)
				s.Equal("agent.enroll.request", entries[0].Action)
			},
		},
		{
			// The handler of the new request admits that one, and audits it with
			// its own fingerprint.
			autoAdmit: true,
			name:      "when a new request replaces the stored one during auto_admit it is not admitted",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "enrollment", "enrollment.machine-001", gomock.Any()).
					Return(uint64(1), nil)
				data, err := json.Marshal(admission.PendingAgent{
					MachineID: "machine-001", Hostname: "web-01",
					PublicKey: []byte("new-pubkey"), EncryptionKey: testEncryptionKey,
				})
				s.Require().NoError(err)
				request := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				request.EXPECT().Value().Return(data)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(request, nil)
				// Nothing is recorded or published: the mocks fail on a call
				// that is not expected.
			},
			msg: s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"),
			validateFunc: func(entries []audit.Entry) {
				s.Require().Len(entries, 1)
				s.Equal("agent.enroll.request", entries[0].Action)
			},
		},
		{
			autoAdmit: true,
			name:      "when auto_admit is on and the admission fails it logs a warning",
			setupMock: func() {
				// The machine is not admitted with a different key.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-002").
					Return(nil, jetstream.ErrKeyNotFound)
				// Store in KV.
				// A new request: no pending record yet.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-002").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVPut(gomock.Any(), "enrollment", "enrollment.machine-002", gomock.Any()).
					Return(uint64(1), nil)

				// AcceptAgent: Get from KV fails.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-002").
					Return(nil, errors.New("kv error"))
			},
			msg: s.makeEnrollmentMsg("machine-002", "web-02", "SHA256:def456"),
		},
	}

	// The subtests share the mocks, so one expectation answers each of them.
	var admitted []string
	s.mockKV.EXPECT().KVKeys(gomock.Any(), "enrollment").
		DoAndReturn(func(context.Context, string, ...string) ([]string, error) {
			return admitted, nil
		}).
		AnyTimes()

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setupMock()
			admitted = tc.admitted
			w := s.watcher
			if tc.autoAdmit {
				w = admission.NewWatcher(
					slog.Default(),
					s.mockNC,
					s.mockKV, "enrollment",
					s.mockPKI,
					true,
					"osapi",
				)
			}
			log := &joinLog{}
			w.SetAudit(log.writer(gomock.NewController(s.T())))

			admission.ExportHandleEnrollmentRequest(s.ctx, w, tc.msg)

			if tc.validateFunc != nil {
				tc.validateFunc(log.entries)
			}
		})
	}
}

// TestEnrollmentRequestRepeats: a pending agent asks again each
// 10 seconds. Only a new request, or one with a new key, is audited
// (osapi-io/osapi#1453).
func (s *WatcherPublicTestSuite) TestEnrollmentRequestRepeats() {
	stored := func(fp string) jetstream.KeyValueEntry {
		e := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
		e.EXPECT().Value().Return(s.makePendingJSON("machine-001", "web-01", fp))

		return e
	}
	tests := []struct {
		name    string
		entry   func() jetstream.KeyValueEntry
		audited bool
	}{
		{name: "the same key again is not audited", entry: func() jetstream.KeyValueEntry {
			return stored(testFingerprint)
		}, audited: false},
		{name: "a new key is audited", entry: func() jetstream.KeyValueEntry {
			return stored("SHA256:old")
		}, audited: true},
		{name: "a record that is not JSON is a new request", entry: func() jetstream.KeyValueEntry {
			e := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
			e.EXPECT().Value().Return([]byte("{"))

			return e
		}, audited: true},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			log := &joinLog{}
			s.watcher.SetAudit(log.writer(gomock.NewController(s.T())))
			defer s.watcher.SetAudit(nil)
			// The machine is not admitted with a different key.
			s.mockKV.EXPECT().
				KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
				Return(nil, jetstream.ErrKeyNotFound)
			s.mockKV.EXPECT().
				KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
				Return(tc.entry(), nil)
			s.mockKV.EXPECT().
				KVPut(gomock.Any(), "enrollment", "enrollment.machine-001", gomock.Any()).
				Return(uint64(1), nil)
			admission.ExportHandleEnrollmentRequest(
				s.ctx, s.watcher, s.makeEnrollmentMsg("machine-001", "web-01", "SHA256:abc123"))
			if tc.audited {
				s.Require().Len(log.entries, 1)
				s.Equal("agent.enroll.request", log.entries[0].Action)
				s.Equal("machine-001", log.entries[0].User)
			} else {
				s.Empty(log.entries)
			}
		})
	}
}

func (s *WatcherPublicTestSuite) TestAcceptAgent() {
	tests := []struct {
		name         string
		machineID    string
		setupMock    func()
		validateFunc func(error)
	}{
		{
			name:      "accepts pending agent and publishes response",
			machineID: "machine-001",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				s.mockPKI.EXPECT().PublicKey().Return(s.pubKey)
				s.mockNC.EXPECT().
					PublishCore(gomock.Any(), "osapi.enroll.response.machine-001", gomock.Any()).
					Return(nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVCreate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any()).
					DoAndReturn(func(
						_ context.Context, _ string,
						_ string,
						value []byte,
					) (uint64, error) {
						var stored admission.AcceptedAgent
						s.Require().NoError(json.Unmarshal(value, &stored))
						s.Equal("machine-001", stored.MachineID)
						s.Equal("web-01", stored.Hostname)
						s.Equal(
							pki.FingerprintOfKeys([]byte("test-pubkey"), testEncryptionKey),
							stored.Fingerprint,
							"the fingerprint is recomputed over both keys, not taken from the request",
						)
						s.Equal(testEncryptionKey, stored.EncryptionKey)
						s.Equal(s.fixedTime, stored.AcceptedAt)

						return uint64(1), nil
					})
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
			},
		},
		{
			name:      "returns error when pending agent not found",
			machineID: "missing",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.missing").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(err error) {
				s.Require().ErrorIs(err, admission.ErrNoPendingAgent)
			},
		},
		{
			name:      "returns error on unmarshal failure",
			machineID: "machine-001",
			setupMock: func() {
				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte("bad json"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "unmarshal pending agent machine-001")
			},
		},
		{
			name:      "returns error on marshal failure",
			machineID: "machine-001",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVCreate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any()).
					Return(uint64(1), nil)

				s.mockPKI.EXPECT().PublicKey().Return(s.pubKey)

				// The stored record marshals first; fail the response marshal.
				calls := 0
				admission.SetMarshalFn(func(v any) ([]byte, error) {
					calls++
					if calls == 1 {
						return json.Marshal(v)
					}

					return nil, errors.New("marshal error")
				})
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "marshal acceptance response")
			},
		},
		{
			name:      "returns error on publish failure",
			machineID: "machine-001",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVCreate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any()).
					Return(uint64(1), nil)

				s.mockPKI.EXPECT().PublicKey().Return(s.pubKey)
				s.mockNC.EXPECT().
					PublishCore(gomock.Any(), "osapi.enroll.response.machine-001", gomock.Any()).
					Return(errors.New("publish error"))
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "publish acceptance for machine-001")
			},
		},
		{
			name:      "returns error on delete failure",
			machineID: "machine-001",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
				s.mockKV.EXPECT().
					KVCreate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any()).
					Return(uint64(1), nil)

				s.mockPKI.EXPECT().PublicKey().Return(s.pubKey)
				s.mockNC.EXPECT().
					PublishCore(gomock.Any(), "osapi.enroll.response.machine-001", gomock.Any()).
					Return(nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(errors.New("delete error"))
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "delete pending agent machine-001")
			},
		},
		{
			name:      "returns error when the key store rejects the record",
			machineID: "machine-001",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil)
				// The release of the claimed names reads the record again.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound).
					Times(2)
				s.mockKV.EXPECT().
					KVCreate(gomock.Any(), "enrollment", "accepted.machine-001", gomock.Any()).
					Return(uint64(0), errors.New("kv error"))
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "store accepted agent machine-001")
			},
		},
		{
			name:      "returns error when the record fails to marshal",
			machineID: "machine-001",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)
				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "revoked.machine-001").
					Return(nil)
				// The release of the claimed names reads the record again.
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound).
					Times(2)

				admission.SetMarshalFn(func(_ any) ([]byte, error) {
					return nil, errors.New("marshal error")
				})
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "marshal accepted agent machine-001")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setupMock()
			s.mockKV.EXPECT().KVKeys(gomock.Any(), "enrollment").Return(nil, nil).AnyTimes()
			tc.validateFunc(s.watcher.AcceptAgent(
				s.ctx,
				tc.machineID,
				pki.FingerprintOfKeys([]byte("test-pubkey"), testEncryptionKey),
			))
		})
	}
}

func (s *WatcherPublicTestSuite) TestRejectAgent() {
	tests := []struct {
		name         string
		machineID    string
		reason       string
		setupMock    func()
		validateFunc func(error)
	}{
		{
			name:      "rejects pending agent and publishes response",
			machineID: "machine-001",
			reason:    "not authorized",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				s.mockNC.EXPECT().
					PublishCore(gomock.Any(), "osapi.enroll.response.machine-001", gomock.Any()).
					DoAndReturn(func(_ context.Context, _ string, data []byte) error {
						var resp pki.EnrollmentResponse
						s.Require().NoError(json.Unmarshal(data, &resp))
						s.False(resp.Accepted)
						s.Equal("not authorized", resp.Reason)
						return nil
					})

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil)

				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
			},
		},
		{
			name:      "returns error when pending agent not found",
			machineID: "missing",
			reason:    "denied",
			setupMock: func() {
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.missing").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "get pending agent missing")
			},
		},
		{
			name:      "returns error on unmarshal failure",
			machineID: "machine-001",
			reason:    "denied",
			setupMock: func() {
				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte("bad"))
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "unmarshal pending agent machine-001")
			},
		},
		{
			name:      "returns error on marshal failure",
			machineID: "machine-001",
			reason:    "denied",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				admission.SetMarshalFn(func(_ any) ([]byte, error) {
					return nil, errors.New("marshal error")
				})
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "marshal rejection response")
			},
		},
		{
			name:      "returns error on publish failure",
			machineID: "machine-001",
			reason:    "denied",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				s.mockNC.EXPECT().
					PublishCore(gomock.Any(), "osapi.enroll.response.machine-001", gomock.Any()).
					Return(errors.New("publish error"))
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "publish rejection for machine-001")
			},
		},
		{
			name:      "returns error on delete failure",
			machineID: "machine-001",
			reason:    "denied",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				s.mockNC.EXPECT().
					PublishCore(gomock.Any(), "osapi.enroll.response.machine-001", gomock.Any()).
					Return(nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(errors.New("delete error"))
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "delete pending agent machine-001")
			},
		},
		{
			name:      "returns error when removing the stored key fails",
			machineID: "machine-001",
			reason:    "denied",
			setupMock: func() {
				pendingData := s.makePendingJSON("machine-001", "web-01", "SHA256:abc123")

				mockEntry := jobMocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(pendingData)
				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(mockEntry, nil)

				s.mockNC.EXPECT().
					PublishCore(gomock.Any(), "osapi.enroll.response.machine-001", gomock.Any()).
					Return(nil)

				s.mockKV.EXPECT().
					KVDelete(gomock.Any(), "enrollment", "enrollment.machine-001").
					Return(nil)

				s.mockKV.EXPECT().
					KVGet(gomock.Any(), "enrollment", "accepted.machine-001").
					Return(nil, errors.New("kv down"))
			},
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(err.Error(), "get accepted agent machine-001: kv down")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setupMock()
			tc.validateFunc(s.watcher.RejectAgent(s.ctx, tc.machineID, tc.reason))
		})
	}
}

func (s *WatcherPublicTestSuite) TestServeEnroll() {
	want := &nats.Subscription{Subject: "osapi.enroll.request"}
	// mocked is the watcher of the suite, whose subscribe gives err.
	mocked := func(err error) []*admission.Watcher {
		s.mockNC.EXPECT().
			QueueSubscribe(gomock.Any(), "osapi.enroll.request", "osapi-controllers", gomock.Any()).
			DoAndReturn(func(_ context.Context, _, _ string, cb natsclient.MsgHandler) (*nats.Subscription, error) {
				if err != nil {
					return nil, err
				}
				// A request that does not read has no effect: the KV mock has
				// no call.
				cb(context.Background(), &nats.Msg{Data: []byte("invalid")})

				return want, nil
			})

		return []*admission.Watcher{s.watcher}
	}
	// The NATS server, the bucket and the count of audit entries of the case
	// of two controllers.
	var url string
	var kv *fakeKV
	var audited atomic.Int32

	tests := []struct {
		name string
		// setup gives the watchers that serve, one for each controller.
		setup func() []*admission.Watcher
		// send, when it is not nil, runs after each watcher serves.
		send         func()
		validateFunc func(subs []*nats.Subscription, err error)
	}{
		{
			name:  "when NATS takes the subscription, it returns it and does not block",
			setup: func() []*admission.Watcher { return mocked(nil) },
			validateFunc: func(subs []*nats.Subscription, err error) {
				s.Require().NoError(err)
				s.Require().Len(subs, 1)
				s.Same(want, subs[0])
			},
		},
		{
			name:  "when the subscribe fails, it is the error",
			setup: func() []*admission.Watcher { return mocked(errors.New("subscribe error")) },
			validateFunc: func(_ []*nats.Subscription, err error) {
				s.EqualError(err, "subscribe to enrollment requests: subscribe error")
			},
		},
		{
			name: "when two controllers serve enrollment, one handles each request",
			setup: func() []*admission.Watcher {
				url = s.enrollServer()
				// Each read waits, so two handlers of one request read before
				// either writes.
				kv = &fakeKV{
					ctrl: s.mockCtrl,
					data: map[string][]byte{},
					wait: 5 * time.Millisecond,
				}
				audited.Store(0)
				watchers := make([]*admission.Watcher, 0, 2)
				for range 2 {
					nc := natsclient.New(slog.New(slog.DiscardHandler), &natsclient.Options{
						URLs: []string{url},
						Auth: natsclient.AuthOptions{
							AuthType: natsclient.UserPassAuth,
							Username: "controller",
							Password: "c",
						},
					})
					s.Require().NoError(nc.Connect(s.ctx))
					s.T().Cleanup(nc.Close)
					w := admission.NewWatcher(
						slog.New(
							slog.DiscardHandler,
						),
						nc,
						kv,
						"enrollment",
						s.mockPKI,
						false,
						"osapi",
					)
					a := auditMocks.NewMockWriter(s.mockCtrl)
					a.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
						func(context.Context, audit.Entry) error {
							audited.Add(1)

							return nil
						},
					).AnyTimes()
					w.SetAudit(a)
					watchers = append(watchers, w)
				}

				return watchers
			},
			send: func() {
				agent, err := nats.Connect(url, nats.UserInfo("agent", "a"))
				s.Require().NoError(err)
				defer agent.Close()
				msg := s.makeEnrollmentMsg("machine-001", "web-01", testFingerprint)
				s.Require().NoError(agent.Publish("osapi.enroll.request", msg.Data))
				s.Require().NoError(agent.Flush())
			},
			validateFunc: func(subs []*nats.Subscription, err error) {
				s.Require().NoError(err)
				s.Len(subs, 2)
				s.Require().Eventually(
					func() bool { return audited.Load() > 0 }, 5*time.Second, 5*time.Millisecond,
				)
				s.Never(
					func() bool { return audited.Load() > 1 },
					200*time.Millisecond,
					5*time.Millisecond,
				)
				s.Contains(kv.data, admission.KVPrefix()+"machine-001")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var subs []*nats.Subscription
			var err error
			for _, w := range tc.setup() {
				var sub *nats.Subscription
				if sub, err = w.ServeEnroll(s.ctx); err != nil {
					break
				}
				subs = append(subs, sub)
			}
			if tc.send != nil {
				tc.send()
			}

			tc.validateFunc(subs, err)
		})
	}
}

// enrollServer runs a NATS server with the roles of osapi, a controller user
// and an agent user, until the case ends, and gives its URL.
func (s *WatcherPublicTestSuite) enrollServer() string {
	auth := config.NATSServerAuth{Type: "user_pass", Users: []config.NATSServerUser{
		{Username: "controller", Password: "c", Role: string(bus.RoleController)},
		{Username: "agent", Password: "a", Role: string(bus.RoleAgent)},
	}}
	opts := natstest.DefaultTestOptions
	opts.Port = -1
	for _, u := range auth.Users {
		opts.Users = append(
			opts.Users,
			&natsserver.User{Username: u.Username, Password: u.Password},
		)
	}
	s.Require().NoError(bus.ApplyRoles(&opts, auth, "osapi", config.NATS{}))
	srv := natstest.RunServer(&opts)
	s.T().Cleanup(srv.Shutdown)

	return srv.ClientURL()
}

func (s *WatcherPublicTestSuite) TestEnrollSubject() {
	tests := []struct {
		name         string
		namespace    string
		suffix       string
		validateFunc func(string)
	}{
		{
			name:      "with namespace",
			namespace: "osapi",
			suffix:    "enroll.request",
			validateFunc: func(got string) {
				s.Equal("osapi.enroll.request", got)
			},
		},
		{
			name:      "without namespace",
			namespace: "",
			suffix:    "enroll.request",
			validateFunc: func(got string) {
				s.Equal("enroll.request", got)
			},
		},
		{
			name:      "response subject with namespace",
			namespace: "osapi",
			suffix:    "enroll.response.machine-001",
			validateFunc: func(got string) {
				s.Equal("osapi.enroll.response.machine-001", got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := admission.EnrollSubject(tc.namespace, tc.suffix)
			tc.validateFunc(got)
		})
	}
}

func (s *WatcherPublicTestSuite) TestKVPrefix() {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{
			name: "the keys of an enrollment start with enrollment",
			got:  admission.KVPrefix(),
			want: "enrollment.",
		},
		{
			name: "the keys of an accepted agent start with accepted",
			got:  admission.AcceptedKVPrefix,
			want: "accepted.",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.got)
		})
	}
}

// testEncryptionKey is a public encryption key in pki.EncryptionKeyEncoding.
var testEncryptionKey = encryptionKey()

// testPublicKey is a public signing key, such as the controller's.
var testPublicKey = func() pki.PublicKey {
	pub, _, _ := pki.GenerateKey()

	return pub
}()

// The public keys of four example NATS users. Their seeds are 32 bytes of 0, 1,
// 2 and 3.
const (
	testUserKey0 = "UA5WUJ54Z23KILLCUOUNAKTPBVZWKMQVO4O6EQ5GHLAERIMLLHNCTYM5"
	testUserKey1 = "UCFIRY65OQE7DFP5KLNS2PF2LVZMUZYJX4OZIEQ36N2IQANUB5XVZ45L"
	testUserKey2 = "UCATS5YOVB6ROX2WUNKGNQ2MP3GMXDMKSG2O4N5CLX3A6W4PZGZZJPJO"
	testUserKey3 = "UDWUSKGGFDI4FRXK5EBTRECZSVQSSWJHHJOGH6JWG3AUMFFMQ435C2U4"
)

// testFingerprint is the fingerprint of the keys of makeEnrollmentMsg.
var testFingerprint = pki.FingerprintOfKeys([]byte("test-pubkey"), testEncryptionKey)

// makeEnrollmentMsg creates a *nats.Msg with a serialized EnrollmentRequest.
func (s *WatcherPublicTestSuite) makeEnrollmentMsg(
	machineID string,
	hostname string,
	fingerprint string,
) *nats.Msg {
	s.T().Helper()

	req := pki.EnrollmentRequest{
		MachineID:     machineID,
		Hostname:      hostname,
		PublicKey:     []byte("test-pubkey"),
		EncryptionKey: testEncryptionKey,
		Fingerprint:   fingerprint,
	}

	data, err := json.Marshal(req)
	s.Require().NoError(err)

	return &nats.Msg{Data: data}
}

// makePendingJSON creates serialized PendingAgent JSON.
func (s *WatcherPublicTestSuite) makePendingJSON(
	machineID string,
	hostname string,
	fingerprint string,
) []byte {
	s.T().Helper()

	pending := admission.PendingAgent{
		MachineID:     machineID,
		Hostname:      hostname,
		PublicKey:     []byte("test-pubkey"),
		EncryptionKey: testEncryptionKey,
		Fingerprint:   fingerprint,
		RequestedAt:   s.fixedTime,
	}

	data, err := json.Marshal(pending)
	s.Require().NoError(err)

	return data
}

// WatcherPublicTestSuite checks that each admission operation the API calls
// has its own span under the request, with its KV calls inside it.

func TestWatcherPublicTestSuite(t *testing.T) {
	suite.Run(t, new(WatcherPublicTestSuite))
}

func (s *WatcherPublicTestSuite) TestOperations() {
	tests := []struct {
		name string
		span string
		root bool
		call func(w *admission.Watcher, ctx context.Context) error
	}{
		{
			name: "when the records are listed opens admission.list",
			span: "admission.list",
			call: func(w *admission.Watcher, ctx context.Context) error {
				_, err := w.List(ctx)
				return err
			},
		},
		{
			name: "when a record is read opens admission.get",
			span: "admission.get",
			call: func(w *admission.Watcher, ctx context.Context) error {
				_, err := w.Get(ctx, "m-1")
				return err
			},
		},
		{
			name: "when a machine is admitted opens admission.admit",
			span: "admission.admit",
			call: func(w *admission.Watcher, ctx context.Context) error {
				return w.Admit(ctx, "m-1", "SHA256:ab")
			},
		},
		{
			name: "when a machine is rejected opens admission.reject",
			span: "admission.reject",
			call: func(w *admission.Watcher, ctx context.Context) error {
				return w.Reject(ctx, "m-1", "no")
			},
		},
		{
			name: "when a machine is deleted opens admission.delete",
			span: "admission.delete",
			call: func(w *admission.Watcher, ctx context.Context) error {
				return w.Delete(ctx, "m-1")
			},
		},
		{
			name: "when a stale machine is looked at opens admission.stale_cleanup",
			span: "admission.stale_cleanup",
			call: func(w *admission.Watcher, ctx context.Context) error {
				_, err := w.DeleteStale(ctx, nil, "m-1", time.Hour)
				return err
			},
		},
		{
			name: "when the record of a name is looked at opens admission.name_cleanup",
			span: "admission.name_cleanup",
			call: func(w *admission.Watcher, ctx context.Context) error {
				_, err := w.FreeStaleName(
					ctx,
					"reconciler:stale-machine",
					admission.NameKey("web-09"),
					time.Hour,
				)
				return err
			},
		},
		{
			name: "when a machine is revoked opens admission.revoke",
			span: "admission.revoke",
			call: func(w *admission.Watcher, ctx context.Context) error {
				return w.Revoke(ctx, "m-1")
			},
		},
		{
			name: "when a connection asks the callout with no span opens admission.callout",
			span: "admission.callout",
			root: true,
			call: func(w *admission.Watcher, ctx context.Context) error {
				user, err := nkeys.CreateUser()
				s.Require().NoError(err)
				_, err = w.Callout(admission.CalloutRoles{})(ctx, nkeyRequest(s.T(), user, user))
				return err
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)

			ctrl := gomock.NewController(s.T())
			kv := admissionMocks.NewMockKVStore(ctrl)
			var inside []context.Context
			kv.EXPECT().KVKeys(gomock.Any(), "enrollment").
				DoAndReturn(func(ctx context.Context, _ string, _ ...string) ([]string, error) {
					inside = append(inside, ctx)
					return nil, errors.New("kv down")
				}).AnyTimes()
			kv.EXPECT().KVGet(gomock.Any(), "enrollment", gomock.Any()).
				DoAndReturn(func(ctx context.Context, _, _ string) (jetstream.KeyValueEntry, error) {
					inside = append(inside, ctx)
					return nil, errors.New("kv down")
				}).
				AnyTimes()
			w := admission.NewWatcher(slog.Default(), admissionMocks.NewMockNATSSubscriber(ctrl),
				kv, "enrollment", admissionMocks.NewMockPKIProvider(ctrl), false, "osapi")

			ctx := context.Background()
			var request trace.Span
			if !tc.root {
				ctx, request = otel.Tracer("test").Start(ctx, "POST /api/admission")
			}
			s.Error(tc.call(w, ctx))
			if request != nil {
				request.End()
			}

			var span sdktrace.ReadOnlySpan
			for _, sp := range recorder.Ended() {
				if sp.Name() == tc.span {
					span = sp
				}
			}
			s.Require().NotNil(span)
			if tc.root {
				s.False(span.Parent().IsValid())
			} else {
				s.Equal(request.SpanContext().SpanID(), span.Parent().SpanID())
			}
			s.Equal(codes.Error, span.Status().Code)
			s.Require().NotEmpty(inside)
			for _, c := range inside {
				s.Equal(span.SpanContext().SpanID(), trace.SpanContextFromContext(c).SpanID())
			}
		})
	}
}

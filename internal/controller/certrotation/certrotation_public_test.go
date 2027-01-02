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

package certrotation_test

import (
	"context"
	"crypto"
	"crypto/tls"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/certrotation"
	"github.com/osapi-io/osapi/internal/controller/certrotation/mocks"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	pkimocks "github.com/osapi-io/osapi/internal/pki/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const bucket = "state"

// serials is the reconcile bucket, and serialKey the key in it of the
// highest serial that a controller wrote.
const (
	serials   = "reconcile"
	serialKey = "certserial.nats"
)

var errBoom = errors.New("boom")

type CertRotationPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	kv   *mocks.MockKV
	// auditLog is the audit log of the rotation, or nil.
	auditLog audit.Writer
	admitted *mocks.MockAdmitted
	seen     *mocks.MockSeen
	keys     *pki.Manager
	src      pki.CertSource
	now      time.Time
	// served is the certificate that NATS serves, curKey its key, and
	// servedErr fails each read of it. next is a next certificate.
	served    []byte
	curKey    []byte
	servedErr error
	next      []byte
	// serial is the highest serial in the reconcile bucket, which each
	// controller reads and writes. serialErr fails each read of it, and
	// serialWriteErr each write.
	serial         uint64
	serialErr      error
	serialWriteErr error
	// serialRaw, when set, is the value of the key of the serial, and
	// onServed runs at each read of the certificate that NATS serves.
	serialRaw []byte
	onServed  func()
}

func TestCertRotationPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CertRotationPublicTestSuite))
}

func (s *CertRotationPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.kv = mocks.NewMockKV(s.ctrl)
	s.auditLog = nil
	s.admitted = mocks.NewMockAdmitted(s.ctrl)
	s.seen = mocks.NewMockSeen(s.ctrl)
	dir := s.T().TempDir()
	s.keys = pki.New(osfs.NewWithNoIdm(), dir, "controller")
	s.Require().NoError(s.keys.LoadOrGenerate(context.Background()))
	s.src = pki.CertSource{Name: "nats", SelfSigned: true}
	s.now = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	var err error
	s.served, s.curKey, err = config.NewSelfSigned()
	s.Require().NoError(err)
	s.next, _, err = config.NewSelfSigned()
	s.Require().NoError(err)
	s.servedErr = nil
	s.serial, s.serialErr, s.serialWriteErr, s.serialRaw, s.onServed = 0, nil, nil, nil, nil
	s.kv.EXPECT().KVGet(gomock.Any(), gomock.Any(), serialKey).DoAndReturn(
		func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
			if s.serialErr != nil {
				return nil, s.serialErr
			}
			if s.serial == 0 && s.serialRaw == nil {
				return nil, jetstream.ErrKeyNotFound
			}
			value := []byte(strconv.FormatUint(s.serial, 10))
			if s.serialRaw != nil {
				value = s.serialRaw
			}
			e := jobmocks.NewMockKeyValueEntry(s.ctrl)
			e.EXPECT().Value().Return(value).AnyTimes()
			e.EXPECT().Revision().Return(s.serial).AnyTimes()

			return e, nil
		}).AnyTimes()
	keep := func(data []byte) (uint64, error) {
		if s.serialWriteErr != nil {
			return 0, s.serialWriteErr
		}
		s.serial, err = strconv.ParseUint(string(data), 10, 64)
		s.Require().NoError(err)

		return s.serial, nil
	}
	s.kv.EXPECT().KVCreate(gomock.Any(), gomock.Any(), serialKey, gomock.Any()).DoAndReturn(
		func(_ context.Context, _, _ string, data []byte) (uint64, error) {
			return keep(data)
		}).AnyTimes()
	s.kv.EXPECT().KVUpdate(gomock.Any(), gomock.Any(), serialKey, gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
			return keep(data)
		}).AnyTimes()
}

func (s *CertRotationPublicTestSuite) SetupSubTest() {
	s.SetupTest()
}

// rotation is a Rotation with the suite's doubles, and admitted and seen
// unless bare.
func (s *CertRotationPublicTestSuite) rotation(
	bare bool,
) *certrotation.Rotation {
	cfg := certrotation.Config{
		KV: s.kv, Bucket: bucket, Serials: serials, Keys: s.keys, Source: s.src,
		Served: func(context.Context) ([]byte, error) {
			if s.onServed != nil {
				s.onServed()
			}

			return s.served, s.servedErr
		},
		Grace: time.Hour, Now: func() time.Time { return s.now }, Audit: s.auditLog,
	}
	if !bare {
		cfg.Admitted, cfg.Seen = s.admitted, s.seen
	}

	return certrotation.New(cfg)
}

// record is rec, signed with priv, as KVGet returns it at revision 3.
func (s *CertRotationPublicTestSuite) record(
	rec pki.CertRecord,
	priv pki.PrivateKey,
) {
	rec.Sign(priv)
	data, err := json.Marshal(rec)
	s.Require().NoError(err)
	entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
	entry.EXPECT().Value().Return(data).AnyTimes()
	entry.EXPECT().Revision().Return(uint64(3)).AnyTimes()
	s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(entry, nil)
}

// noRecord is a state bucket with no record.
func (s *CertRotationPublicTestSuite) noRecord() {
	s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
		Return(nil, jetstream.ErrKeyNotFound)
}

// offer is o, signed with the key of the certificate that NATS serves, as
// KVGet returns it.
func (s *CertRotationPublicTestSuite) offer(
	o pki.CertOffer,
) {
	pair, err := tls.X509KeyPair(s.served, s.curKey)
	s.Require().NoError(err)
	s.Require().NoError(o.Sign(pair.PrivateKey.(crypto.Signer)))
	data, err := json.Marshal(o)
	s.Require().NoError(err)
	entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
	entry.EXPECT().Value().Return(data).AnyTimes()
	s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertOfferKey).Return(entry, nil)
}

// written expects one write of the record at revision 3, and is it.
func (s *CertRotationPublicTestSuite) written() *pki.CertRecord {
	var rec pki.CertRecord
	s.kv.EXPECT().
		KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
		DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
			s.Require().NoError(json.Unmarshal(data, &rec))

			return 4, nil
		})

	return &rec
}

// request is the record of a request for the certificate that NATS serves.
func (s *CertRotationPublicTestSuite) request() pki.CertRecord {
	return pki.CertRecord{
		Serial: 4, Name: "nats", Current: s.served,
		RequestedAt: s.now.Format(time.RFC3339Nano),
	}
}

// rotating is a record of a rotation to s.next that started at started.
func (s *CertRotationPublicTestSuite) rotating(
	started time.Time,
) pki.CertRecord {
	return pki.CertRecord{
		Serial: 5, Name: "nats", Current: s.served, Next: s.next,
		StartedAt: started.Format(time.RFC3339Nano),
	}
}

// agents are the admitted agents that the switch waits for: a with next,
// b as hasB, a pending one, and one that has not reported for a day.
func (s *CertRotationPublicTestSuite) agents(
	hasB bool,
) {
	fp := pki.CertFingerprint(s.next)
	s.admitted.EXPECT().List(gomock.Any()).Return([]admission.Record{
		{MachineID: "a", Hostname: "web-01", State: types.AdmissionAdmitted},
		{MachineID: "b", Hostname: "web-02", State: types.AdmissionAdmitted},
		{MachineID: "p", Hostname: "new", State: types.AdmissionPending},
		{MachineID: "gone", Hostname: "old", State: types.AdmissionAdmitted},
	}, nil)
	bNext := ""
	if hasB {
		bNext = fp
	}
	s.seen.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
		{MachineID: "a", NATSCertNext: fp},
		{MachineID: "b", NATSCertNext: bNext},
	}, nil)
	s.seen.EXPECT().AgentsLastSeen(gomock.Any()).Return(map[string]time.Time{
		"gone": s.now.Add(-24 * time.Hour),
	}, nil)
}

// verify checks a signature with the controller's key.
func (s *CertRotationPublicTestSuite) verify(
	data []byte,
	signature []byte,
) bool {
	return pki.Verified(s.keys.PublicKey(), data, signature)
}

func (s *CertRotationPublicTestSuite) TestPreviousKey() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a record that the controller's previous key signed is its own",
			validateFunc: func() {
				pub, priv, err := pki.GenerateKey()
				s.Require().NoError(err)
				s.keys.SetPreviousControllerPublicKey(pub)
				s.record(pki.CertRecord{Serial: 5, Name: "nats", Current: s.next}, priv)
				got, err := s.rotation(true).Status(context.Background())
				s.Require().NoError(err)
				s.Equal(pki.CertFingerprint(s.next), got.Current)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *CertRotationPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the config has no clock, a request takes the time now",
			validateFunc: func() {
				s.noRecord()
				s.kv.EXPECT().KVCreate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any()).
					Return(uint64(1), nil)
				before := time.Now()
				got, err := certrotation.New(certrotation.Config{
					KV: s.kv, Bucket: bucket, Serials: serials, Keys: s.keys, Source: s.src,
					Served: func(context.Context) ([]byte, error) { return s.served, nil },
				}).Start(context.Background())
				s.Require().NoError(err)
				s.WithinRange(got.RequestedAt, before, time.Now())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *CertRotationPublicTestSuite) TestStart() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(certrotation.Status, error)
	}{
		{
			name: "when no rotation is in progress, it writes the request for the certificate that NATS serves",
			setup: func() {
				s.noRecord()
				s.kv.EXPECT().KVCreate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
						var rec pki.CertRecord
						s.Require().NoError(json.Unmarshal(data, &rec))
						s.True(rec.Requested())
						s.Equal(uint64(1), rec.Serial)
						s.Equal(s.served, rec.Current)
						s.True(rec.SignedWith(s.verify))

						return 1, nil
					})
			},
			validateFunc: func(got certrotation.Status, err error) {
				s.Require().NoError(err)
				s.Equal(certrotation.Status{
					Current: pki.CertFingerprint(s.served), RequestedAt: s.now,
				}, got)
				s.Equal(uint64(1), s.serial)
			},
		},
		{
			name: "when a request waits for NATS, it asks no more",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
			},
			validateFunc: func(got certrotation.Status, err error) {
				s.Require().NoError(err)
				s.Equal(s.now, got.RequestedAt)
				s.Empty(got.Next)
			},
		},
		{
			name: "when a rotation is in progress, it shows it",
			setup: func() {
				s.record(s.rotating(s.now), s.keys.PrivateKey())
			},
			validateFunc: func(got certrotation.Status, err error) {
				s.Require().NoError(err)
				s.Equal(pki.CertFingerprint(s.next), got.Next)
				s.Equal(s.now.Add(time.Hour), got.SwitchBy)
			},
		},
		{
			name:  "when the certificate is the operator's cert_file, it is refused",
			setup: func() { s.src.SelfSigned = false },
			validateFunc: func(_ certrotation.Status, err error) {
				s.ErrorIs(err, certrotation.ErrOperatorCert)
			},
		},
		{
			name:         "when the record does not read, it is an error",
			setup:        func() { s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(nil, errBoom) },
			validateFunc: func(_ certrotation.Status, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the certificate that NATS serves does not read, it is an error",
			setup: func() {
				s.noRecord()
				s.servedErr = errBoom
			},
			validateFunc: func(_ certrotation.Status, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			// The serial goes first, so it stays above the request that
			// did not write: the next start writes above it.
			name: "when the request does not write, it is an error, and the serial stays above it",
			setup: func() {
				s.noRecord()
				s.kv.EXPECT().KVCreate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any()).
					Return(uint64(0), errBoom)
			},
			validateFunc: func(_ certrotation.Status, err error) {
				s.ErrorIs(err, errBoom)
				s.Equal(uint64(1), s.serial)
			},
		},
		{
			// Last: it gives the rotation keys that a signer holds.
			name: "when the signer does not sign the record, it writes no record",
			setup: func() {
				held := pkimocks.NewMockHolder(s.ctrl)
				held.EXPECT().Load(gomock.Any(), "controller", true).Return(s.keys.PublicKey(), nil)
				held.EXPECT().Sign(gomock.Any(), "controller", gomock.Any()).
					Return(nil, errors.New("the signer does not answer"))
				s.keys = pki.New(memfs.New(), "/none", "controller", pki.WithHolder(held))
				s.Require().NoError(s.keys.LoadOrGenerate(context.Background()))
				s.noRecord()
			},
			validateFunc: func(_ certrotation.Status, err error) {
				s.ErrorContains(err, "sign the certificate record: the signer does not answer")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(s.rotation(true).Start(context.Background()))
		})
	}
}

func (s *CertRotationPublicTestSuite) TestStatus() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(certrotation.Status, error)
	}{
		{
			name:  "with no record, it is the certificate that NATS serves",
			setup: s.noRecord,
			validateFunc: func(got certrotation.Status, err error) {
				s.Require().NoError(err)
				s.Equal(certrotation.Status{Current: pki.CertFingerprint(s.served)}, got)
			},
		},
		{
			name: "with no record, a certificate that does not read is an error",
			setup: func() {
				s.noRecord()
				s.servedErr = errBoom
			},
			validateFunc: func(_ certrotation.Status, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "after a refusal, it shows the reason",
			setup: func() {
				s.record(pki.CertRecord{
					Serial: 5, Name: "nats", Current: s.served, Refused: "the operator's",
				}, s.keys.PrivateKey())
			},
			validateFunc: func(got certrotation.Status, err error) {
				s.Require().NoError(err)
				s.Equal("the operator's", got.Refused)
			},
		},
		{
			name: "when the time of the request does not parse, it is an error",
			setup: func() {
				rec := s.request()
				rec.RequestedAt = "yesterday"
				s.record(rec, s.keys.PrivateKey())
			},
			validateFunc: func(_ certrotation.Status, err error) {
				s.ErrorContains(err, "the time of the request of the certificate record")
			},
		},
		{
			name: "when the time of the start does not parse, it is an error",
			setup: func() {
				rec := s.rotating(s.now)
				rec.StartedAt = "yesterday"
				s.record(rec, s.keys.PrivateKey())
			},
			validateFunc: func(_ certrotation.Status, err error) {
				s.ErrorContains(err, "the time of the start of the certificate record")
			},
		},
		{
			name: "while a rotation waits, it shows the agents that it waits for",
			setup: func() {
				s.record(s.rotating(s.now), s.keys.PrivateKey())
				s.agents(false)
			},
			validateFunc: func(got certrotation.Status, err error) {
				s.Require().NoError(err)
				s.Equal([]certrotation.Agent{
					{MachineID: "a", Hostname: "web-01", HasNext: true},
					{MachineID: "b", Hostname: "web-02"},
				}, got.Agents)
			},
		},
		{
			name: "when the agents do not list, it is an error",
			setup: func() {
				s.record(s.rotating(s.now), s.keys.PrivateKey())
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, nil)
				s.seen.EXPECT().ListAgents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ certrotation.Status, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the admitted agents do not list, it is an error",
			setup: func() {
				s.record(s.rotating(s.now), s.keys.PrivateKey())
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ certrotation.Status, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the last reports do not read, it is an error",
			setup: func() {
				s.record(s.rotating(s.now), s.keys.PrivateKey())
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, nil)
				s.seen.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.seen.EXPECT().AgentsLastSeen(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ certrotation.Status, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the record does not read, it is an error",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(nil, errBoom)
			},
			validateFunc: func(_ certrotation.Status, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "a record that does not unmarshal is no record",
			setup: func() {
				entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
				entry.EXPECT().Value().Return([]byte("{"))
				entry.EXPECT().Revision().Return(uint64(2))
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(entry, nil)
			},
			validateFunc: func(got certrotation.Status, err error) {
				s.Require().NoError(err)
				s.Equal(pki.CertFingerprint(s.served), got.Current)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(s.rotation(false).Status(context.Background()))
		})
	}
}

func (s *CertRotationPublicTestSuite) TestStep() {
	tests := []struct {
		name  string
		setup func()
		// wantAudit is in the summary of the entry cert.rotate that the step
		// writes; empty is no entry. auditErr is the answer of the log.
		wantAudit string
		auditErr  error
		// noAudit is a rotation with no audit log.
		noAudit      bool
		validateFunc func(switched bool, err error)
	}{
		{
			name:  "with no rotation, it does nothing",
			setup: s.noRecord,
			validateFunc: func(switched bool, err error) {
				s.Require().NoError(err)
				s.False(switched)
			},
		},
		{
			name: "when the record does not read, it is an error",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(nil, errBoom)
			},
			validateFunc: func(_ bool, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "a request that no controller key signed is no record",
			setup: func() {
				_, other, err := pki.GenerateKey()
				s.Require().NoError(err)
				s.record(s.request(), other)
			},
			validateFunc: func(switched bool, err error) {
				s.Require().NoError(err)
				s.False(switched)
			},
		},
		{
			name: "on a request, it takes the offer of NATS, and writes the next certificate",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.offer(pki.CertOffer{Serial: 4, Next: s.next})
				rec := s.written()
				s.T().Cleanup(func() {
					s.Equal(uint64(5), rec.Serial)
					s.Equal(s.served, rec.Current)
					s.Equal(s.next, rec.Next)
					s.Equal(s.now.Format(time.RFC3339Nano), rec.StartedAt)
					s.True(rec.SignedWith(s.verify))
				})
			},
			validateFunc: func(switched bool, err error) {
				s.Require().NoError(err)
				s.False(switched)
				s.Equal(uint64(5), s.serial)
			},
			wantAudit: "phase=start serial=5 current=",
		},
		{
			name: "when the next certificate does not write, it is an error and no entry",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.offer(pki.CertOffer{Serial: 4, Next: s.next})
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
					Return(uint64(0), errBoom)
			},
			validateFunc: func(_ bool, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "with no audit log, a step writes its record and no entry",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.offer(pki.CertOffer{Serial: 4, Next: s.next})
				s.written()
			},
			noAudit:      true,
			validateFunc: func(_ bool, err error) { s.Require().NoError(err) },
		},
		{
			name: "when the entry cert.rotate does not write, the step is still done",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.offer(pki.CertOffer{Serial: 4, Next: s.next})
				s.written()
			},
			wantAudit: "phase=start",
			auditErr:  errBoom,
			validateFunc: func(_ bool, err error) {
				s.Require().NoError(err)
				s.Equal(uint64(5), s.serial)
			},
		},
		{
			name: "on a request, it writes the reason that NATS refused",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.offer(pki.CertOffer{Serial: 4, Refused: "the operator's cert_file"})
				rec := s.written()
				s.T().Cleanup(func() {
					s.Equal("the operator's cert_file", rec.Refused)
					s.False(rec.Rotating())
					s.False(rec.Requested())
				})
			},
			wantAudit:    "phase=refused serial=5 current=",
			validateFunc: func(_ bool, err error) { s.Require().NoError(err) },
		},
		{
			name: "an offer with another serial writes no next certificate",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.offer(pki.CertOffer{Serial: 3, Next: s.next})
			},
			validateFunc: func(_ bool, err error) { s.Require().NoError(err) },
		},
		{
			name: "an offer that the key of current did not sign writes no next certificate",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				data, err := json.Marshal(pki.CertOffer{Serial: 4, Next: s.next})
				s.Require().NoError(err)
				entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
				entry.EXPECT().Value().Return(data)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertOfferKey).Return(entry, nil)
			},
			validateFunc: func(_ bool, err error) { s.Require().NoError(err) },
		},
		{
			name: "an offer while NATS serves a certificate that is not current writes no next certificate",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.offer(pki.CertOffer{Serial: 4, Next: s.next})
				// NATS serves another certificate now.
				s.served = s.next
			},
			validateFunc: func(_ bool, err error) { s.Require().NoError(err) },
		},
		{
			name: "on a request with no offer yet, it waits",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertOfferKey).
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(_ bool, err error) { s.Require().NoError(err) },
		},
		{
			name: "when the offer does not read, it is an error",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertOfferKey).Return(nil, errBoom)
			},
			validateFunc: func(_ bool, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the certificate that NATS serves does not read, the offer waits",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.offer(pki.CertOffer{Serial: 4, Next: s.next})
				s.servedErr = errBoom
			},
			validateFunc: func(_ bool, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the time of the start does not parse, it is an error",
			setup: func() {
				rec := s.rotating(s.now)
				rec.StartedAt = "yesterday"
				s.record(rec, s.keys.PrivateKey())
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorContains(err, "the time of the start of the certificate record")
			},
		},
		{
			name: "when an agent does not trust the next certificate yet, it waits",
			setup: func() {
				s.record(s.rotating(s.now), s.keys.PrivateKey())
				s.agents(false)
			},
			validateFunc: func(switched bool, err error) {
				s.Require().NoError(err)
				s.False(switched)
			},
		},
		{
			name: "when each agent trusts the next certificate, it writes the switch, trusted",
			setup: func() {
				s.record(s.rotating(s.now), s.keys.PrivateKey())
				s.agents(true)
				rec := s.written()
				s.T().Cleanup(func() {
					s.Equal(pki.SwitchTrusted, rec.Switch)
					s.Equal(uint64(6), rec.Serial)
					s.Equal(s.next, rec.Next)
				})
			},
			wantAudit: "switch=" + pki.SwitchTrusted,
			validateFunc: func(switched bool, err error) {
				s.Require().NoError(err)
				s.False(switched)
			},
		},
		{
			name: "when the grace period ended, it writes the switch without the agents",
			setup: func() {
				s.record(s.rotating(s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
				rec := s.written()
				s.T().Cleanup(func() { s.Equal(pki.SwitchGrace, rec.Switch) })
			},
			wantAudit:    "switch=" + pki.SwitchGrace,
			validateFunc: func(_ bool, err error) { s.Require().NoError(err) },
		},
		{
			name: "when the switch does not write, it is an error and no entry",
			setup: func() {
				s.record(s.rotating(s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
					Return(uint64(0), errBoom)
			},
			validateFunc: func(_ bool, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the agents do not list, the switch waits",
			setup: func() {
				s.record(s.rotating(s.now), s.keys.PrivateKey())
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ bool, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when NATS serves the next certificate, it writes the record of the switch",
			setup: func() {
				rec := s.rotating(s.now)
				rec.Serial, rec.Switch = 6, pki.SwitchTrusted
				s.record(rec, s.keys.PrivateKey())
				s.served = s.next
				done := s.written()
				s.T().Cleanup(func() {
					s.Equal(pki.CertRecord{
						Serial: 7, Name: "nats", Current: s.next, Signature: done.Signature,
					}, *done)
				})
			},
			wantAudit: "phase=done serial=7 current=",
			validateFunc: func(switched bool, err error) {
				s.Require().NoError(err)
				s.True(switched)
			},
		},
		{
			name: "when NATS does not serve the next certificate yet, it waits",
			setup: func() {
				rec := s.rotating(s.now)
				rec.Serial, rec.Switch = 6, pki.SwitchTrusted
				s.record(rec, s.keys.PrivateKey())
			},
			validateFunc: func(switched bool, err error) {
				s.Require().NoError(err)
				s.False(switched)
			},
		},
		{
			name: "when the certificate that NATS serves does not read, the switch waits",
			setup: func() {
				rec := s.rotating(s.now)
				rec.Serial, rec.Switch = 6, pki.SwitchTrusted
				s.record(rec, s.keys.PrivateKey())
				s.servedErr = errBoom
			},
			validateFunc: func(_ bool, err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the record of the switch does not write, it is an error",
			setup: func() {
				rec := s.rotating(s.now)
				rec.Serial, rec.Switch = 6, pki.SwitchTrusted
				s.record(rec, s.keys.PrivateKey())
				s.served = s.next
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
					Return(uint64(0), errBoom)
			},
			validateFunc: func(switched bool, err error) {
				s.ErrorIs(err, errBoom)
				s.False(switched)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			w := auditmocks.NewMockWriter(s.ctrl)
			if tc.wantAudit != "" {
				w.EXPECT().Write(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, e audit.Entry) error {
						s.Equal("cert.rotate", e.Action)
						s.Equal("nats", e.Target)
						s.Equal(audit.ActorSystem, e.Actor)
						s.Contains(e.RequestSummary, tc.wantAudit)
						s.NotContains(e.RequestSummary, "CERTIFICATE")

						return tc.auditErr
					})
			}
			s.auditLog = w
			if tc.noAudit {
				s.auditLog = nil
			}

			tc.validateFunc(s.rotation(false).Step(context.Background()))
		})
	}
}

// TestEarlierRecord: a record of an earlier rotation that someone writes
// again is not taken, also by a controller that started again. A controller
// wrote serial 5 before each controller stopped; the record of serial 3 is
// the switch of an earlier rotation.
func (s *CertRotationPublicTestSuite) TestEarlierRecord() {
	tests := []struct {
		name         string
		run          func(*certrotation.Rotation) (any, error)
		validateFunc func(got any, err error)
	}{
		{
			name: "a step writes nothing",
			run: func(r *certrotation.Rotation) (any, error) {
				return r.Step(context.Background())
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal(false, got)
			},
		},
		{
			name: "the status shows the certificate that NATS serves",
			run: func(r *certrotation.Rotation) (any, error) {
				return r.Status(context.Background())
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal(certrotation.Status{Current: pki.CertFingerprint(s.served)}, got)
			},
		},
		{
			name: "a start writes a request with a serial above the last one taken",
			run: func(r *certrotation.Rotation) (any, error) {
				rec := s.written()
				_, err := r.Start(context.Background())

				return rec, err
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				rec := got.(*pki.CertRecord)
				s.Equal(uint64(6), rec.Serial)
				s.True(rec.Requested())
				s.Equal(uint64(6), s.serial)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.serial = 5
			// A controller that started again.
			r := s.rotation(true)
			s.record(pki.CertRecord{
				Serial: 3, Name: "nats", Current: s.next, Next: s.served,
				StartedAt: s.now.Format(time.RFC3339Nano), Switch: pki.SwitchTrusted,
			}, s.keys.PrivateKey())

			tc.validateFunc(tc.run(r))
		})
	}
}

// TestSerial: the highest serial is in the reconcile bucket. A rotation that
// cannot read it takes no record, and one that cannot write it reports it.
func (s *CertRotationPublicTestSuite) TestSerial() {
	tests := []struct {
		name string
		// setup sets the record and the bucket of the serial.
		setup        func()
		run          func(*certrotation.Rotation) error
		validateFunc func(error)
	}{
		{
			name: "when the serial does not read, a start is an error",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.serialErr = errBoom
			},
			run: func(r *certrotation.Rotation) error {
				_, err := r.Start(context.Background())

				return err
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "read the serial of the certificate record")
			},
		},
		{
			name: "when the serial does not read, the status is an error",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.serialErr = errBoom
			},
			run: func(r *certrotation.Rotation) error {
				_, err := r.Status(context.Background())

				return err
			},
			validateFunc: func(err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the serial does not read, a step is an error",
			setup: func() {
				s.record(s.request(), s.keys.PrivateKey())
				s.serialErr = errBoom
			},
			run: func(r *certrotation.Rotation) error {
				_, err := r.Step(context.Background())

				return err
			},
			validateFunc: func(err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when another controller wrote a higher serial meanwhile, it stays",
			setup: func() {
				s.noRecord()
				// The other controller writes while this one reads the
				// certificate that NATS serves.
				s.onServed = func() { s.serial = 9 }
				s.kv.EXPECT().
					KVCreate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any()).
					Return(uint64(1), nil)
			},
			run: func(r *certrotation.Rotation) error {
				_, err := r.Start(context.Background())

				return err
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				s.Equal(uint64(9), s.serial)
			},
		},
		{
			// The serial goes first: an earlier record cannot pass while
			// the record is not written.
			name: "when the serial does not write, a start writes no record and is an error",
			setup: func() {
				s.noRecord()
				s.serialWriteErr = errBoom
			},
			run: func(r *certrotation.Rotation) error {
				_, err := r.Start(context.Background())

				return err
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "write the serial of the certificate record")
			},
		},
		{
			name: "when the serial does not parse, a start takes no record",
			setup: func() {
				s.noRecord()
				s.serialRaw = []byte("x")
			},
			run: func(r *certrotation.Rotation) error {
				_, err := r.Start(context.Background())

				return err
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "the serial of the certificate record does not read")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(tc.run(s.rotation(true)))
		})
	}
}

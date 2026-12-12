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
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/certrotation"
	"github.com/osapi-io/osapi/internal/controller/certrotation/mocks"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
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

	ctrl     *gomock.Controller
	kv       *mocks.MockKV
	admitted *mocks.MockAdmitted
	seen     *mocks.MockSeen
	keys     *pki.Manager
	src      pki.CertSource
	now      time.Time
	// audit is the audit log, which keeps each entry in entries and
	// answers auditErr.
	audit    *auditmocks.MockWriter
	entries  []audit.Entry
	auditErr error
	// serial is the highest serial in the reconcile bucket, which each
	// controller reads and writes. serialErr fails each read of it, and
	// serialWriteErr each write.
	serial         uint64
	serialErr      error
	serialWriteErr error
	// serialRaw, when set, is the value of the key of the serial.
	serialRaw []byte
}

func TestCertRotationPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CertRotationPublicTestSuite))
}

func (s *CertRotationPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.kv = mocks.NewMockKV(s.ctrl)
	s.admitted = mocks.NewMockAdmitted(s.ctrl)
	s.seen = mocks.NewMockSeen(s.ctrl)
	dir := s.T().TempDir()
	s.keys = pki.New(osfs.NewWithNoIdm(), dir, "controller")
	s.Require().NoError(s.keys.LoadOrGenerate(context.Background()))
	_, err := config.ServerTLS{Enabled: true}.WithSelfSigned(dir, "nats")
	s.Require().NoError(err)
	cert, key := config.SelfSignedFiles(dir, "nats")
	s.src = pki.CertSource{Name: "nats", CertFile: cert, KeyFile: key, SelfSigned: true}
	s.now = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	s.entries, s.auditErr = nil, nil
	s.audit = auditmocks.NewMockWriter(s.ctrl)
	s.audit.EXPECT().Write(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, e audit.Entry) error {
			s.entries = append(s.entries, e)

			return s.auditErr
		}).
		AnyTimes()
	s.serial, s.serialErr, s.serialWriteErr, s.serialRaw = 0, nil, nil, nil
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
		s.serial, _ = strconv.ParseUint(string(data), 10, 64)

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
		Grace: time.Hour, Now: func() time.Time { return s.now },
	}
	if !bare {
		cfg.Admitted, cfg.Seen, cfg.Audit = s.admitted, s.seen, s.audit
	}

	return certrotation.New(cfg)
}

// current is the PEM certificate that the server serves.
func (s *CertRotationPublicTestSuite) current() []byte {
	data, err := os.ReadFile(s.src.CertFile)
	s.Require().NoError(err)

	return data
}

// link puts a link at file to a file of the controller with a secret in
// it, as a different user that can write the directory of file could.
func (s *CertRotationPublicTestSuite) link(
	file string,
) {
	secret := filepath.Join(s.T().TempDir(), "secrets.key")
	s.Require().NoError(os.WriteFile(secret, []byte("a secret of the controller"), 0o600))
	_ = os.Remove(file)
	s.Require().NoError(os.Symlink(secret, file))
}

// above makes the files of the source pass through a link above their
// directory, as a different user that can write a directory of the path
// could, and returns the source as it was.
func (s *CertRotationPublicTestSuite) above() pki.CertSource {
	old := s.src
	dir, err := filepath.EvalSymlinks(s.T().TempDir())
	s.Require().NoError(err)
	// Each user can write it, so the link in it is not root's, also when
	// the test runs as root.
	s.Require().NoError(os.Chmod(dir, 0o777))
	tls := filepath.Dir(s.src.CertFile)
	link := filepath.Join(dir, "link")
	s.Require().NoError(os.Symlink(filepath.Dir(tls), link))
	through := filepath.Join(link, filepath.Base(tls))
	s.src.CertFile = filepath.Join(through, filepath.Base(old.CertFile))
	s.src.KeyFile = filepath.Join(through, filepath.Base(old.KeyFile))

	return old
}

// makeNext makes the next certificate in its files, and returns it.
func (s *CertRotationPublicTestSuite) makeNext() []byte {
	cert, key := certrotation.NextFiles(s.src)
	data, keyData, err := config.NewSelfSigned()
	s.Require().NoError(err)
	s.Require().NoError(os.WriteFile(key, keyData, config.NATSKeyMode))
	s.Require().NoError(os.WriteFile(cert, data, 0o644))

	return data
}

// record is rec, signed with the controller's key, as KVGet returns it at
// revision 3.
func (s *CertRotationPublicTestSuite) record(
	rec pki.CertRecord,
	priv ed25519.PrivateKey,
) {
	rec.Sign(priv)
	data, err := json.Marshal(rec)
	s.Require().NoError(err)
	entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
	entry.EXPECT().Value().Return(data).AnyTimes()
	entry.EXPECT().Revision().Return(uint64(3)).AnyTimes()
	s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(entry, nil)
}

// rotating is a record of a rotation in progress that started at started.
func (s *CertRotationPublicTestSuite) rotating(
	next []byte,
	started time.Time,
) pki.CertRecord {
	return pki.CertRecord{
		Serial: 4, Name: "nats", Current: s.current(), Next: next,
		StartedAt: started.Format(time.RFC3339Nano),
	}
}

// agents are the admitted agents that the switch waits for: a with next,
// b as hasB, a pending one, and one that has not reported for a day.
func (s *CertRotationPublicTestSuite) agents(
	next []byte,
	hasB bool,
) {
	fp := pki.CertFingerprint(next)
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
	return ed25519.Verify(s.keys.PublicKey(), data, signature)
}

func (s *CertRotationPublicTestSuite) TestPreviousKey() {
	s.Run("a record that the controller's previous key signed is its own", func() {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		s.Require().NoError(err)
		s.keys.SetPreviousControllerPublicKey(pub)
		s.record(pki.CertRecord{Serial: 5, Name: "nats", Current: []byte("x")}, priv)
		got, err := s.rotation(true).Status(context.Background())
		s.Require().NoError(err)
		s.Equal(pki.CertFingerprint([]byte("x")), got.Current)
	})
}

// TestEarlierRecord: a record of an earlier rotation that someone writes
// again is not taken, also by a controller that started again. A controller
// wrote serial 5 before each controller stopped; the record of serial 3
// names a next certificate that the host does not have.
func (s *CertRotationPublicTestSuite) TestEarlierRecord() {
	tests := []struct {
		name         string
		run          func(*certrotation.Rotation) (any, error)
		validateFunc func(got any, err error)
	}{
		{
			name: "a switch does not run",
			run: func(r *certrotation.Rotation) (any, error) {
				return r.Step(context.Background())
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal(false, got)
			},
		},
		{
			name: "the status shows the certificate that the server serves",
			run: func(r *certrotation.Rotation) (any, error) {
				return r.Status(context.Background())
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal(certrotation.Status{Current: pki.CertFingerprint(s.current())}, got)
			},
		},
		{
			name: "a start writes a rotation with a serial above the last one taken",
			run: func(r *certrotation.Rotation) (any, error) {
				var written pki.CertRecord
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						s.Require().NoError(json.Unmarshal(data, &written))
						return 4, nil
					})
				_, err := r.Start(context.Background())

				return written, err
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				rec := got.(pki.CertRecord)
				s.Equal(uint64(6), rec.Serial)
				s.Equal(s.current(), rec.Current)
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
				Serial: 3, Name: "nats", Current: []byte("old"), Next: []byte("old next"),
				StartedAt: s.now.Format(time.RFC3339Nano),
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
				s.record(pki.CertRecord{Serial: 1, Name: "nats", Current: s.current()},
					s.keys.PrivateKey())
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
				s.record(pki.CertRecord{Serial: 1, Name: "nats", Current: s.current()},
					s.keys.PrivateKey())
				s.serialErr = errBoom
			},
			run: func(r *certrotation.Rotation) error {
				_, err := r.Status(context.Background())

				return err
			},
			validateFunc: func(err error) { s.ErrorIs(err, errBoom) },
		},
		{
			name: "when the serial does not read, a switch is an error",
			setup: func() {
				s.record(pki.CertRecord{Serial: 1, Name: "nats", Current: s.current()},
					s.keys.PrivateKey())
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
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
					Return(nil, jetstream.ErrKeyNotFound)
				// The other controller writes while this one makes the next
				// certificate.
				old := certrotation.SetMakeCert(nil)
				certrotation.SetMakeCert(
					func(ctx context.Context, certFile string, keyFile string) error {
						s.serial = 9

						return old(ctx, certFile, keyFile)
					})
				s.T().Cleanup(func() { certrotation.SetMakeCert(old) })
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
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
					Return(nil, jetstream.ErrKeyNotFound)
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
			name: "when the record does not write after the serial, the serial stays above it",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
					Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVCreate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any()).
					Return(uint64(0), errBoom)
			},
			run: func(r *certrotation.Rotation) error {
				_, err := r.Start(context.Background())

				return err
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "write the certificate record")
				s.Equal(uint64(1), s.serial)
			},
		},
		{
			name: "when the serial does not parse, a start takes no record",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
					Return(nil, jetstream.ErrKeyNotFound)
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

func (s *CertRotationPublicTestSuite) TestNextFiles() {
	cert, key := certrotation.NextFiles(
		pki.CertSource{CertFile: "/k/nats.crt", KeyFile: "/k/nats.key"},
	)
	s.Equal("/k/nats.next.crt", cert)
	s.Equal("/k/nats.next.key", key)
}

func (s *CertRotationPublicTestSuite) TestNew() {
	s.Run("when the config has no clock, a start takes the time now", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		s.kv.EXPECT().KVCreate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any()).
			Return(uint64(1), nil)
		before := time.Now()
		got, err := certrotation.New(certrotation.Config{
			KV: s.kv, Bucket: bucket, Keys: s.keys, Source: s.src, Grace: time.Hour,
		}).Start(context.Background())
		s.Require().NoError(err)
		s.WithinRange(got.SwitchBy, before.Add(time.Hour), time.Now().Add(time.Hour))
	})
}

func (s *CertRotationPublicTestSuite) TestStart() {
	s.Run("when no rotation is in progress, it makes the next certificate and writes it", func() {
		var written pki.CertRecord
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		s.kv.EXPECT().KVCreate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any()).
			DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
				s.Require().NoError(json.Unmarshal(data, &written))
				return 1, nil
			})
		got, err := s.rotation(true).Start(context.Background())
		s.Require().NoError(err)
		next, _ := certrotation.NextFiles(s.src)
		data, err := os.ReadFile(next)
		s.Require().NoError(err)
		s.Equal(pki.CertFingerprint(data), got.Next)
		s.Equal(pki.CertFingerprint(s.current()), got.Current)
		s.Equal(s.now.Add(time.Hour), got.SwitchBy)
		s.Empty(got.Agents, "a rotation of the CLI waits for no agents")
		s.True(written.Rotating())
		s.Equal(uint64(1), written.Serial)
		s.Equal(uint64(1), s.serial)
		s.True(written.SignedWith(s.verify))
	})
	s.Run("when a rotation is in progress, it shows it and makes nothing", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now), s.keys.PrivateKey())
		s.agents(next, false)
		got, err := s.rotation(false).Start(context.Background())
		s.Require().NoError(err)
		s.Equal(pki.CertFingerprint(next), got.Next)
		s.Equal([]certrotation.Agent{
			{MachineID: "a", Hostname: "web-01", HasNext: true},
			{MachineID: "b", Hostname: "web-02"},
		}, got.Agents)
	})
	s.Run("when the record is not the controller's, it starts over the record", func() {
		_, other, _ := ed25519.GenerateKey(rand.Reader)
		s.record(s.rotating([]byte("forged"), s.now), other)
		s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
			Return(uint64(4), nil)
		got, err := s.rotation(true).Start(context.Background())
		s.Require().NoError(err)
		s.NotEmpty(got.Next)
	})
	s.Run("when the certificate is the operator's, it refuses", func() {
		s.src.SelfSigned = false
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorIs(err, certrotation.ErrOperatorCert)
	})
	s.Run("when the record does not read, it is an error", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(nil, errBoom)
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorIs(err, errBoom)
	})
	s.Run("when the record is not JSON, it starts over the record", func() {
		entry := jobmocks.NewMockKeyValueEntry(s.ctrl)
		entry.EXPECT().Value().Return([]byte("nope"))
		entry.EXPECT().Revision().Return(uint64(3))
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(entry, nil)
		s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
			Return(uint64(4), nil)
		got, err := s.rotation(true).Start(context.Background())
		s.Require().NoError(err)
		s.NotEmpty(got.Next)
	})
	s.Run("when the next certificate does not read, it is an error", func() {
		old := certrotation.SetMakeCert(func(context.Context, string, string) error { return nil })
		defer func() { certrotation.SetMakeCert(old) }()
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorContains(err, "read the next certificate")
	})
	s.Run("when the certificate is not on this host, it says where to rotate it", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		s.Require().NoError(os.Remove(s.src.CertFile))
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorContains(err, "rotate it on the host of the NATS server")
	})
	s.Run("when the certificate is a link, it does not read the file of the link", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		s.link(s.src.CertFile)
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorContains(err, "not a link")
	})
	s.Run("when the next certificate is a link, it does not read the file of the link", func() {
		old := certrotation.SetMakeCert(func(_ context.Context, cert string, _ string) error {
			s.link(cert)

			return nil
		})
		defer func() { certrotation.SetMakeCert(old) }()
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorContains(err, "read the next certificate")
		s.ErrorContains(err, "not a link")
	})
	s.Run("when a directory above the certificate is a link, it makes nothing", func() {
		old := s.above()
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorContains(err, "not a link")
		next, _ := certrotation.NextFiles(old)
		_, serr := os.Lstat(next)
		s.ErrorIs(serr, os.ErrNotExist)
	})
	s.Run("when the PEMs of the next certificate are not made, it is an error", func() {
		defer certrotation.SetNewSelfSigned(func() ([]byte, []byte, error) {
			return nil, nil, errBoom
		})()
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorIs(err, errBoom)
	})
	s.Run("when the next key does not write, it is an error", func() {
		_, key := certrotation.NextFiles(s.src)
		s.Require().NoError(os.MkdirAll(filepath.Join(key, "busy"), 0o700))
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorContains(err, "make the next certificate")
	})
	s.Run("when the next certificate is not made, it is an error", func() {
		old := certrotation.SetMakeCert(
			func(context.Context, string, string) error { return errBoom },
		)
		defer func() { certrotation.SetMakeCert(old) }()
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorIs(err, errBoom)
	})
	s.Run("when the record does not write, it is an error", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		s.kv.EXPECT().KVCreate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any()).
			Return(uint64(0), errBoom)
		_, err := s.rotation(true).Start(context.Background())
		s.ErrorIs(err, errBoom)
	})
	s.Run("when the agents do not list, it is an error", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now), s.keys.PrivateKey())
		s.admitted.EXPECT().List(gomock.Any()).Return(nil, errBoom)
		_, err := s.rotation(false).Start(context.Background())
		s.ErrorIs(err, errBoom)
	})
}

func (s *CertRotationPublicTestSuite) TestStatus() {
	s.Run("with no record, it is the certificate that the server serves", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		got, err := s.rotation(true).Status(context.Background())
		s.Require().NoError(err)
		s.Equal(pki.CertFingerprint(s.current()), got.Current)
		s.Empty(got.Next)
	})
	s.Run("with no record and no certificate, it is an error", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		s.Require().NoError(os.Remove(s.src.CertFile))
		_, err := s.rotation(true).Status(context.Background())
		s.ErrorIs(err, os.ErrNotExist)
	})
	s.Run("with a switch, it is the new certificate", func() {
		s.record(pki.CertRecord{Serial: 5, Name: "nats", Current: []byte("x")}, s.keys.PrivateKey())
		got, err := s.rotation(true).Status(context.Background())
		s.Require().NoError(err)
		s.Equal(pki.CertFingerprint([]byte("x")), got.Current)
	})
	s.Run("when the record does not read, it is an error", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(nil, errBoom)
		_, err := s.rotation(true).Status(context.Background())
		s.ErrorIs(err, errBoom)
	})

	// While a rotation waits, its status reads the agents that it waits
	// for.
	for _, tc := range []struct {
		name  string
		setup func()
	}{
		{
			name: "when the agents do not list, it is an error",
			setup: func() {
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, nil)
				s.seen.EXPECT().ListAgents(gomock.Any()).Return(nil, errBoom)
			},
		},
		{
			name: "when the last reports do not read, it is an error",
			setup: func() {
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, nil)
				s.seen.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.seen.EXPECT().AgentsLastSeen(gomock.Any()).Return(nil, errBoom)
			},
		},
	} {
		s.Run(tc.name, func() {
			next := s.makeNext()
			s.record(s.rotating(next, s.now), s.keys.PrivateKey())
			tc.setup()
			_, err := s.rotation(false).Status(context.Background())
			s.ErrorIs(err, errBoom)
		})
	}
}

func (s *CertRotationPublicTestSuite) TestStep() {
	s.Run("with no rotation, it does nothing", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).
			Return(nil, jetstream.ErrKeyNotFound)
		got, err := s.rotation(false).Step(context.Background())
		s.Require().NoError(err)
		s.False(got)
	})
	s.Run("when an agent does not trust the next certificate yet, it waits", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now), s.keys.PrivateKey())
		s.agents(next, false)
		got, err := s.rotation(false).Step(context.Background())
		s.Require().NoError(err)
		s.False(got)
	})
	s.Run("when each agent trusts it, it renames it into place and writes the switch", func() {
		previous := s.current()
		previousKey, err := os.ReadFile(s.src.KeyFile)
		s.Require().NoError(err)
		next := s.makeNext()
		_, nextKeyFile := certrotation.NextFiles(s.src)
		nextKey, err := os.ReadFile(nextKeyFile)
		s.Require().NoError(err)
		s.record(s.rotating(next, s.now), s.keys.PrivateKey())
		s.agents(next, true)
		var written pki.CertRecord
		s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
			DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
				s.Require().NoError(json.Unmarshal(data, &written))
				return 4, nil
			})
		got, err := s.rotation(false).Step(context.Background())
		s.Require().NoError(err)
		s.True(got)
		s.Equal(next, s.current(), "the next certificate is in place")
		cert, key := certrotation.NextFiles(s.src)
		s.NoFileExists(cert)
		s.NoFileExists(key)
		s.False(written.Rotating())
		s.Equal(next, written.Current)
		s.Equal(uint64(5), written.Serial)
		s.True(written.SignedWith(s.verify))
		s.Require().Len(s.entries, 1)
		e := s.entries[0]
		s.Equal(audit.ActorSystem, e.Actor)
		s.Equal("controller", e.User)
		s.Equal("cert.rotate", e.Action)
		s.Equal("nats", e.Target)
		s.Equal("previous="+pki.CertFingerprint(previous)+" current="+pki.CertFingerprint(next),
			e.RequestSummary)
		s.Empty(audittest.Leaks(string(previousKey)+string(nextKey), s.entries, nil))
	})
	s.Run("when the audit entry does not write, the switch stands", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		s.auditErr = errBoom
		s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
			Return(uint64(4), nil)
		got, err := s.rotation(false).Step(context.Background())
		s.Require().NoError(err)
		s.True(got)
		s.Len(s.entries, 1)
	})
	s.Run("with no audit log, the switch writes no entry", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
			Return(uint64(4), nil)
		got, err := s.rotation(true).Step(context.Background())
		s.Require().NoError(err)
		s.True(got)
		s.Empty(s.entries)
	})
	s.Run("when the grace period ended, it switches without the agents", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
			Return(uint64(4), nil)
		got, err := s.rotation(false).Step(context.Background())
		s.Require().NoError(err)
		s.True(got)
	})
	s.Run("when a switch stopped after its renames, it writes the switch", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		cert, key := certrotation.NextFiles(s.src)
		s.Require().NoError(os.Rename(key, s.src.KeyFile))
		s.Require().NoError(os.Rename(cert, s.src.CertFile))
		s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
			Return(uint64(4), nil)
		got, err := s.rotation(false).Step(context.Background())
		s.Require().NoError(err)
		s.True(got)
	})
	s.Run("when a switch stopped between its renames, it renames the certificate", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		_, key := certrotation.NextFiles(s.src)
		s.Require().NoError(os.Rename(key, s.src.KeyFile))
		s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
			Return(uint64(4), nil)
		got, err := s.rotation(false).Step(context.Background())
		s.Require().NoError(err)
		s.True(got)
		s.Equal(next, s.current(), "the next certificate is in place")
	})
	s.Run("when the next key is gone and the key in place is not its pair, it is an error", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		_, key := certrotation.NextFiles(s.src)
		s.Require().NoError(os.Remove(key))
		_, err := s.rotation(false).Step(context.Background())
		s.ErrorContains(err, "switch to the next certificate")
	})
	s.Run("when the next certificate is a link, it does not switch", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		cert, _ := certrotation.NextFiles(s.src)
		s.link(cert)
		_, err := s.rotation(false).Step(context.Background())
		s.ErrorContains(err, "not a link")
	})
	s.Run("when a directory above the certificate is a link, it does not switch", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		old := s.above()
		_, err := s.rotation(false).Step(context.Background())
		s.ErrorContains(err, "not a link")
		cert, _ := certrotation.NextFiles(old)
		_, serr := os.Lstat(cert)
		s.NoError(serr)
	})
	s.Run("when the next key is gone and the key in place is a link, it is an error", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		_, key := certrotation.NextFiles(s.src)
		// The key in place is a link to the pair of the next certificate,
		// which a switch that reads through the link would accept.
		s.Require().NoError(os.Rename(key, key+".moved"))
		s.Require().NoError(os.Remove(s.src.KeyFile))
		s.Require().NoError(os.Symlink(key+".moved", s.src.KeyFile))
		_, err := s.rotation(false).Step(context.Background())
		s.ErrorContains(err, "switch to the next certificate")
	})
	s.Run("when the next certificate is gone, it is an error", func() {
		s.record(s.rotating([]byte("next"), s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		_, err := s.rotation(false).Step(context.Background())
		s.ErrorContains(err, "read the next certificate")
	})
	s.Run("when the next certificate is not the record's, it is an error", func() {
		s.makeNext()
		s.record(s.rotating([]byte("other"), s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		_, err := s.rotation(false).Step(context.Background())
		s.ErrorContains(err, "is not the one of the record")
	})
	for _, file := range []string{"key", "cert"} {
		s.Run("when the "+file+" does not rename, it is an error", func() {
			next := s.makeNext()
			s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
			target := s.src.KeyFile
			if file == "cert" {
				target = s.src.CertFile
			}
			s.Require().NoError(os.Remove(target))
			s.Require().NoError(os.MkdirAll(filepath.Join(target, "busy"), 0o700))
			_, err := s.rotation(false).Step(context.Background())
			s.ErrorContains(err, "switch to the next certificate")
		})
	}
	s.Run("when the switch does not write, it is an error", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now.Add(-2*time.Hour)), s.keys.PrivateKey())
		s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, pki.NATSCertStateKey, gomock.Any(), uint64(3)).
			Return(uint64(0), errBoom)
		_, err := s.rotation(false).Step(context.Background())
		s.ErrorIs(err, errBoom)
	})
	s.Run("when the record does not read, it is an error", func() {
		s.kv.EXPECT().KVGet(gomock.Any(), bucket, pki.NATSCertStateKey).Return(nil, errBoom)
		_, err := s.rotation(false).Step(context.Background())
		s.ErrorIs(err, errBoom)
	})
	s.Run("when the agents do not list, it is an error", func() {
		next := s.makeNext()
		s.record(s.rotating(next, s.now), s.keys.PrivateKey())
		s.admitted.EXPECT().List(gomock.Any()).Return(nil, errBoom)
		_, err := s.rotation(false).Step(context.Background())
		s.ErrorIs(err, errBoom)
	})
}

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

package keyrotation_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/keyrotation"
	"github.com/osapi-io/osapi/internal/controller/keyrotation/mocks"
	"github.com/osapi-io/osapi/internal/job"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	pkimocks "github.com/osapi-io/osapi/internal/pki/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	bucket = "agent-state"
	key    = pki.ControllerKeyStateKey
)

type KeyRotationPublicTestSuite struct {
	suite.Suite

	ctrl     *gomock.Controller
	kv       *mocks.MockKV
	admitted *mocks.MockAdmitted
	seen     *mocks.MockSeen
	fs       avfs.VFS
	keys     *pki.Manager
	now      time.Time
	// audit is the audit log of the rotation, which keeps each entry in
	// entries and fails a write with auditErr.
	audit    *auditmocks.MockWriter
	entries  []audit.Entry
	auditErr error
}

func (s *KeyRotationPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.kv = mocks.NewMockKV(s.ctrl)
	s.admitted = mocks.NewMockAdmitted(s.ctrl)
	s.seen = mocks.NewMockSeen(s.ctrl)
	s.fs = memfs.New()
	s.keys = pki.New(s.fs, "/ctl", "controller")
	s.Require().NoError(s.keys.LoadOrGenerate(context.Background()))
	s.keys.SetControllerPublicKey(s.keys.PublicKey())
	// The keys' manager reads the wall clock for a retired key's lifetime,
	// so the suite's clock is now.
	s.now = time.Now().UTC().Truncate(time.Second)
	s.entries, s.auditErr = nil, nil
	s.audit = auditmocks.NewMockWriter(s.ctrl)
	s.audit.EXPECT().Write(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, e audit.Entry) error {
			s.entries = append(s.entries, e)

			return s.auditErr
		}).
		AnyTimes()
}

// retiredLifetime is the lifetime of a retired key in each Rotation of the
// suite: controller.pki.retired_key_lifetime of the config.
const retiredLifetime = 7 * 24 * time.Hour

// rotation is a Rotation over the suite's doubles and keys.
func (s *KeyRotationPublicTestSuite) rotation() *keyrotation.Rotation {
	return keyrotation.New(keyrotation.Config{
		KV: s.kv, Bucket: bucket, Keys: s.keys, Admitted: s.admitted, Seen: s.seen,
		Grace: time.Hour, Audit: s.audit, Logger: slog.New(slog.DiscardHandler),
		RetiredKeyLifetime: retiredLifetime, Now: func() time.Time { return s.now },
	})
}

// entry is a KV entry that holds rec at revision.
func (s *KeyRotationPublicTestSuite) entry(
	rec pki.ControllerKeyRecord,
	revision uint64,
) jetstream.KeyValueEntry {
	data, err := json.Marshal(rec)
	s.Require().NoError(err)
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return(data).AnyTimes()
	e.EXPECT().Revision().Return(revision).AnyTimes()

	return e
}

// raw is a KV entry that holds data.
func (s *KeyRotationPublicTestSuite) raw(
	data []byte,
) jetstream.KeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return(data).AnyTimes()
	e.EXPECT().Revision().Return(uint64(1)).AnyTimes()

	return e
}

// rawAt is a KV entry that holds data at revision.
func (s *KeyRotationPublicTestSuite) rawAt(
	data []byte,
	revision uint64,
) jetstream.KeyValueEntry {
	e := jobmocks.NewMockKeyValueEntry(s.ctrl)
	e.EXPECT().Value().Return(data).AnyTimes()
	e.EXPECT().Revision().Return(revision).AnyTimes()

	return e
}

// next makes the next key on the suite's file system, as a Start makes it.
func (s *KeyRotationPublicTestSuite) next() *pki.Manager {
	next, err := s.keys.Next(context.Background())
	s.Require().NoError(err)

	return next
}

// rotating is a record of a rotation to next that the current key signed.
func (s *KeyRotationPublicTestSuite) rotating(
	next pki.PublicKey,
) pki.ControllerKeyRecord {
	rec := pki.ControllerKeyRecord{
		Serial: 1, Current: s.keys.PublicKey(), Next: next, StartedAt: s.now,
	}
	rec.Sign(s.keys.PrivateKey())

	return rec
}

// restart starts the controller again, with its keys on the host.
func (s *KeyRotationPublicTestSuite) restart() {
	s.keys = pki.New(s.fs, "/ctl", "controller")
	s.Require().NoError(s.keys.LoadOrGenerate(context.Background()))
	s.keys.SetControllerPublicKey(s.keys.PublicKey())
}

// promote moves the keys of next in place, as a step of the controller.
func (s *KeyRotationPublicTestSuite) promote(
	next *pki.Manager,
) {
	s.Require().NoError(s.keys.KeepReplaced(context.Background()))
	s.Require().NoError(s.keys.Promote(context.Background(), next))
}

// moved moves the keys of next in place, as a switch that stopped before
// its record, and starts the controller again.
func (s *KeyRotationPublicTestSuite) moved(
	next *pki.Manager,
) {
	s.promote(next)
	s.restart()
}

// switched is the record of a switch from previous to the current key.
func (s *KeyRotationPublicTestSuite) switched(
	previous pki.PublicKey,
) pki.ControllerKeyRecord {
	rec := pki.ControllerKeyRecord{
		Serial: 2, Current: s.keys.PublicKey(), Previous: previous, SwitchedAt: s.now,
	}
	rec.Sign(s.keys.PrivateKey())

	return rec
}

// noReplaced checks that the host has no key that the controller moved out.
func (s *KeyRotationPublicTestSuite) noReplaced() {
	_, err := s.fs.Stat("/ctl/controller.replaced.pub")
	s.ErrorIs(err, fs.ErrNotExist)
}

// halfway stops a switch to next between its renames, as at a crash, and
// starts the controller again: it signs with next's private key, and gives
// the current public key.
func (s *KeyRotationPublicTestSuite) halfway(
	next *pki.Manager,
) {
	stopped := pki.New(failing(s.fs, avfs.FnRename, ".next.pub"), "/ctl", "controller")
	s.Require().NoError(stopped.Load())
	s.Require().NoError(stopped.KeepReplaced(context.Background()))
	s.Require().ErrorContains(stopped.Promote(context.Background(), next), ".next.pub")
	s.restart()
}

// forged is a record of a rotation to next that a key which the controller
// never had signed, with that key as current.
func (s *KeyRotationPublicTestSuite) forged(
	next pki.PublicKey,
) pki.ControllerKeyRecord {
	pub, priv := s.foreign()
	rec := pki.ControllerKeyRecord{Serial: 8, Current: pub, Next: next, StartedAt: s.now}
	rec.Sign(priv)

	return rec
}

// foreign is a key that the controller does not have.
func (s *KeyRotationPublicTestSuite) foreign() (pki.PublicKey, pki.PrivateKey) {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)

	return pub, priv
}

// agents expects the admitted agents and the registry: an admitted
// agent web-01 that reports next, or not.
func (s *KeyRotationPublicTestSuite) agents(
	reports string,
) {
	s.admitted.EXPECT().List(gomock.Any()).Return([]admission.Record{
		{MachineID: "m-1", Hostname: "web-01", State: types.AdmissionAdmitted},
	}, nil)
	s.seen.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
		{MachineID: "m-1", Hostname: "web-01", ControllerKeyNext: reports},
	}, nil)
	s.seen.EXPECT().AgentsLastSeen(gomock.Any()).Return(map[string]time.Time{}, nil)
}

// failing is fs, where the call fn fails on a path that ends with suffix,
// also when the path is the new one of a rename.
func failing(
	fs avfs.VFS,
	fn avfs.FnVFS,
	suffix string,
) avfs.VFS {
	vfs := failfs.New(fs)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, p *failfs.FailParam) error {
		if got == fn &&
			(strings.HasSuffix(p.Path, suffix) || strings.HasSuffix(p.NewPath, suffix)) {
			return errors.New("injected")
		}

		return nil
	})

	return vfs
}

func (s *KeyRotationPublicTestSuite) TestStart() {
	tests := []struct {
		name         string
		setup        func()
		wantErr      string
		validateFunc func(keyrotation.Status)
	}{
		{
			name: "when the signer does not sign the record, it writes no record",
			setup: func() {
				pub, _, err := pki.GenerateKey()
				s.Require().NoError(err)
				next, _, err := pki.GenerateKey()
				s.Require().NoError(err)
				held := pkimocks.NewMockHolder(s.ctrl)
				held.EXPECT().Load(gomock.Any(), "controller", true).Return(pub, nil)
				held.EXPECT().Load(gomock.Any(), "controller.next", true).Return(next, nil)
				held.EXPECT().Sign(gomock.Any(), "controller", gomock.Any()).
					Return(nil, errors.New("the signer does not answer"))
				s.keys = pki.New(memfs.New(), "/none", "controller", pki.WithHolder(held))
				s.Require().NoError(s.keys.LoadOrGenerate(context.Background()))
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)
			},
			wantErr: "sign the controller key record: the signer does not answer",
		},
		{
			name: "with no record, it makes the next key and writes the first record",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().KVCreate(gomock.Any(), bucket, key, gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
						var rec pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &rec))
						s.True(rec.SignedBy(s.keys.PublicKey()))
						s.True(rec.Rotating())
						s.Equal(uint64(1), rec.Serial)

						return 1, nil
					})
				s.agents("")
			},
			validateFunc: func(st keyrotation.Status) {
				s.Equal(s.keys.Fingerprint(), st.Current)
				s.NotEmpty(st.Next)
				s.Equal(s.now.Add(time.Hour), st.SwitchBy)
				s.Equal([]keyrotation.Agent{{MachineID: "m-1", Hostname: "web-01"}}, st.Agents)
			},
		},
		{
			name: "after a switch whose record did not write, it writes it, then starts from it",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				first := rec.Current
				s.promote(next)
				s.keys.RotateControllerKey(s.keys.PublicKey())
				var written []byte
				gomock.InOrder(
					s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil),
					s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
						DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
							written = data

							return 3, nil
						}),
					s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
						DoAndReturn(func(context.Context, string, string) (jetstream.KeyValueEntry, error) {
							return s.rawAt(written, 3), nil
						}),
					s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(3)).
						DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
							var got pki.ControllerKeyRecord
							s.Require().NoError(json.Unmarshal(data, &got))
							s.True(got.Rotating())
							s.Equal(uint64(3), got.Serial)
							s.Equal(first, got.Previous)

							return 4, nil
						}),
				)
				s.agents("")
			},
			validateFunc: func(st keyrotation.Status) {
				s.NotEmpty(st.Next)
			},
		},
		{
			name: "after a switch that stopped between its renames, to a key that is not on the host",
			setup: func() {
				next := s.next()
				other, _ := s.foreign()
				rec := s.rotating(other)
				s.halfway(next)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
			},
			wantErr: "finish the switch to the next controller key: ",
		},
		{
			name: "a record of a switch from a key that the controller did not move out is replaced",
			setup: func() {
				s.moved(s.next())
				rec := s.forged(s.keys.PublicKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 3), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(3)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var got pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &got))
						s.Equal(uint64(1), got.Serial)
						s.True(got.Rotating())
						s.Empty(got.Previous)

						return 4, nil
					})
				s.agents("")
			},
			validateFunc: func(st keyrotation.Status) {
				s.NotEmpty(st.Next)
				s.Equal([]pki.PublicKey{s.keys.PublicKey()}, s.keys.StoredRecordKeys())
			},
		},
		{
			name: "a key that moved out and does not read",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.moved(next)
				s.keys = pki.New(
					failing(s.fs, avfs.FnReadFile, ".replaced.pub"),
					"/ctl",
					"controller",
				)
				s.Require().NoError(s.keys.Load())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
			},
			wantErr: "read the key that the controller moved out: ",
		},
		{
			name: "after a switch whose record still does not write",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.promote(next)
				s.keys.RotateControllerKey(s.keys.PublicKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					Return(uint64(0), errors.New("full"))
			},
			wantErr: "write the controller key record: full",
		},
		{
			name: "after a switch whose record wrote and then does not read",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.promote(next)
				s.keys.RotateControllerKey(s.keys.PublicKey())
				gomock.InOrder(
					s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil),
					s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
						Return(uint64(3), nil),
					s.kv.EXPECT().
						KVGet(gomock.Any(), bucket, key).
						Return(nil, errors.New("timeout")),
				)
			},
			wantErr: "timeout",
		},
		{
			name: "after a switch, it updates the record at its revision and keeps its retired keys",
			setup: func() {
				old, _ := s.foreign()
				retired, _ := s.foreign()
				rec := pki.ControllerKeyRecord{
					Serial:   4,
					Current:  s.keys.PublicKey(),
					Previous: old,
					Retired:  []pki.RetiredKey{{Key: retired, RetiredAt: s.now}},
				}
				rec.Sign(s.keys.PrivateKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 7), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(7)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var got pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &got))
						s.Equal(uint64(5), got.Serial)
						s.Equal(old, pki.PublicKey(got.Previous))
						s.Equal([]pki.RetiredKey{{Key: retired, RetiredAt: s.now}}, got.Retired)

						return 8, nil
					})
				s.agents("")
			},
			validateFunc: func(st keyrotation.Status) {
				s.NotEmpty(st.Next)
			},
		},
		{
			name: "it drops a retired key past its lifetime from the record",
			setup: func() {
				old, _ := s.foreign()
				expired, _ := s.foreign()
				rec := pki.ControllerKeyRecord{
					Serial:   4,
					Current:  s.keys.PublicKey(),
					Previous: old,
					Retired: []pki.RetiredKey{
						{
							Key:       expired,
							RetiredAt: s.now.Add(-retiredLifetime),
						},
					},
				}
				rec.Sign(s.keys.PrivateKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 7), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(7)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var got pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &got))
						s.Empty(got.Retired)

						return 8, nil
					})
				s.agents("")
			},
			validateFunc: func(st keyrotation.Status) {
				s.NotEmpty(st.Next)
			},
		},
		{
			name: "a rotation in progress is not started again",
			setup: func() {
				next := s.next()
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.rotating(next.PublicKey()), 2), nil)
				s.agents(next.Fingerprint())
			},
			validateFunc: func(st keyrotation.Status) {
				s.Equal(
					[]keyrotation.Agent{{MachineID: "m-1", Hostname: "web-01", HasNext: true}},
					st.Agents,
				)
			},
		},
		{
			name: "a record that the controller's key did not sign is not the controller's",
			setup: func() {
				pub, priv := s.foreign()
				rec := pki.ControllerKeyRecord{Serial: 9, Current: pub, Next: pub}
				rec.Sign(priv)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 3), nil)
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(3)).
					Return(uint64(4), nil)
				s.agents("")
			},
			validateFunc: func(st keyrotation.Status) {
				s.NotEmpty(st.Next)
			},
		},
		{
			name: "a record that does not read",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, errors.New("timeout"))
			},
			wantErr: "read the controller key record: timeout",
		},
		{
			name: "a record that does not unmarshal is replaced at its revision",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.raw([]byte("{")), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(1)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var got pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &got))
						s.Equal(uint64(1), got.Serial)
						s.True(got.SignedBy(s.keys.PublicKey()))

						return 2, nil
					})
				s.agents("")
			},
			validateFunc: func(st keyrotation.Status) {
				s.NotEmpty(st.Next)
			},
		},
		{
			name: "a record with retired keys of the old shape is replaced at its revision",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.raw([]byte(`{"serial":3,"retired":["AAAA"]}`)), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(1)).
					Return(uint64(2), nil)
				s.agents("")
			},
			validateFunc: func(st keyrotation.Status) {
				s.NotEmpty(st.Next)
			},
		},
		{
			name: "a next key that is not made",
			setup: func() {
				s.keys = pki.New(failing(s.fs, avfs.FnMkdirAll, ""), "/ctl", "controller")
				s.Require().NoError(s.keys.Load())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)
			},
			wantErr: "make the next controller key: ",
		},
		{
			name: "a record that does not write",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVCreate(gomock.Any(), bucket, key, gomock.Any()).
					Return(uint64(0), errors.New("full"))
			},
			wantErr: "write the controller key record: full",
		},
		{
			name: "the agents that do not list",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)
				s.kv.EXPECT().
					KVCreate(gomock.Any(), bucket, key, gomock.Any()).
					Return(uint64(1), nil)
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, errors.New("down"))
			},
			wantErr: "list the admitted agents: down",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			tc.setup()
			st, err := s.rotation().Start(context.Background())
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(st)
		})
	}
}

func (s *KeyRotationPublicTestSuite) TestStatus() {
	tests := []struct {
		name  string
		setup func()
		// noRegistry gives the rotation no registry, as the CLI's has.
		noRegistry   bool
		wantErr      string
		validateFunc func(keyrotation.Status)
	}{
		{
			name: "with no rotation, it is the current key only",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(st keyrotation.Status) {
				s.Equal(keyrotation.Status{Current: s.keys.Fingerprint()}, st)
			},
		},
		{
			name: "the agents that the switch waits for: admitted, and online or seen within the grace period",
			setup: func() {
				next := s.next()
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.rotating(next.PublicKey()), 2), nil)
				s.admitted.EXPECT().List(gomock.Any()).Return([]admission.Record{
					{MachineID: "online", Hostname: "web-01", State: types.AdmissionAdmitted},
					{MachineID: "switched", Hostname: "web-02", State: types.AdmissionAdmitted},
					{MachineID: "recent", Hostname: "web-03", State: types.AdmissionAdmitted},
					{MachineID: "gone", Hostname: "web-04", State: types.AdmissionAdmitted},
					{MachineID: "never", Hostname: "web-05", State: types.AdmissionAdmitted},
					{MachineID: "pending", Hostname: "web-06", State: types.AdmissionPending},
				}, nil)
				s.seen.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{MachineID: "online", ControllerKeyNext: next.Fingerprint()},
					{MachineID: "switched", ControllerKey: next.Fingerprint()},
				}, nil)
				s.seen.EXPECT().AgentsLastSeen(gomock.Any()).Return(map[string]time.Time{
					"recent": s.now.Add(-time.Minute),
					"gone":   s.now.Add(-2 * time.Hour),
				}, nil)
			},
			validateFunc: func(st keyrotation.Status) {
				s.Equal([]keyrotation.Agent{
					{MachineID: "online", Hostname: "web-01", HasNext: true},
					{MachineID: "switched", Hostname: "web-02", HasNext: true},
					{MachineID: "recent", Hostname: "web-03"},
				}, st.Agents)
			},
		},
		{
			name: "a record that does not read",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, errors.New("timeout"))
			},
			wantErr: "timeout",
		},
		{
			name: "the registry that does not list",
			setup: func() {
				next := s.next()
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.rotating(next.PublicKey()), 2), nil)
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, nil)
				s.seen.EXPECT().ListAgents(gomock.Any()).Return(nil, errors.New("down"))
			},
			wantErr: "list the agents: down",
		},
		{
			name: "the last reports that do not read",
			setup: func() {
				next := s.next()
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.rotating(next.PublicKey()), 2), nil)
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, nil)
				s.seen.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.seen.EXPECT().AgentsLastSeen(gomock.Any()).Return(nil, errors.New("down"))
			},
			wantErr: "read when the agents last reported: down",
		},
		{
			name:       "with no registry, as a rotation of the CLI has, it lists no agents",
			noRegistry: true,
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.rotating(s.next().PublicKey()), 2), nil)
			},
			validateFunc: func(st keyrotation.Status) {
				s.Equal(s.next().Fingerprint(), st.Next)
				s.Nil(st.Agents)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			tc.setup()
			r := s.rotation()
			if tc.noRegistry {
				r = keyrotation.New(keyrotation.Config{KV: s.kv, Bucket: bucket, Keys: s.keys})
			}
			st, err := r.Status(context.Background())
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(st)
		})
	}
}

func (s *KeyRotationPublicTestSuite) TestStep() {
	tests := []struct {
		name  string
		setup func()
		// configs expects the scans of the agent configs. Nil is a scan that
		// finds nothing to sign.
		configs func()
		// again is how many more times the rotation steps.
		again int
		// noAudit is a rotation with no audit log and no registry, as the one
		// of the CLI.
		noAudit      bool
		wantSwitched bool
		wantErr      string
		validateFunc func(old pki.PublicKey)
	}{
		{
			name: "it switches when each agent has the next key, and audits the switch with no key",
			setup: func() {
				next := s.next()
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.rotating(next.PublicKey()), 2), nil)
				s.agents(next.Fingerprint())
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var rec pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &rec))
						s.True(rec.SignedBy(next.PublicKey()))
						s.Equal(next.PublicKey(), pki.PublicKey(rec.Current))
						s.False(rec.Rotating())
						s.Equal(uint64(2), rec.Serial)

						return 3, nil
					})
			},
			wantSwitched: true,
			validateFunc: func(old pki.PublicKey) {
				s.NotEqual(old, s.keys.PublicKey())
				s.Equal(s.keys.PublicKey(), s.keys.ControllerPublicKey())
				s.Equal(old, s.keys.PreviousControllerPublicKey())
				s.Require().Len(s.entries, 1)
				e := s.entries[0]
				s.Equal(audit.ActorSystem, e.Actor)
				s.Equal("controller", e.User)
				s.Equal("key.rotate", e.Action)
				s.Equal("controller", e.Target)
				s.Equal(200, e.ResponseCode)
				s.Equal("previous="+pki.FingerprintOf(old)+
					" controller_key="+pki.FingerprintOf(s.keys.PublicKey()), e.RequestSummary)
				data, err := json.Marshal(e)
				s.Require().NoError(err)
				for _, k := range [][]byte{old, s.keys.PublicKey(), s.keys.PrivateKey()} {
					s.NotContains(string(data), base64.StdEncoding.EncodeToString(k))
				}
				// The next key moved in place of the current one.
				reloaded := pki.New(s.fs, "/ctl", "controller")
				s.Require().NoError(reloaded.Load())
				s.Equal(s.keys.PublicKey(), reloaded.PublicKey())
			},
		},
		{
			name: "it switches when the audit entry does not write: the switch is done",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.now = s.now.Add(2 * time.Hour)
				s.auditErr = errors.New("audit stream full")
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					Return(uint64(3), nil)
			},
			wantSwitched: true,
			validateFunc: func(old pki.PublicKey) {
				s.NotEqual(old, s.keys.PublicKey())
				s.Len(s.entries, 1)
			},
		},
		{
			name: "it switches with no audit log, as the rotation of the CLI",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.now = s.now.Add(2 * time.Hour)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					Return(uint64(3), nil)
			},
			noAudit:      true,
			wantSwitched: true,
			validateFunc: func(old pki.PublicKey) {
				s.NotEqual(old, s.keys.PublicKey())
				s.Empty(s.entries)
			},
		},
		{
			name: "it waits while an agent does not have the next key",
			setup: func() {
				next := s.next()
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.rotating(next.PublicKey()), 2), nil)
				s.agents("")
			},
			validateFunc: func(old pki.PublicKey) {
				s.Equal(old, s.keys.PublicKey())
			},
		},
		{
			name: "it switches when the grace period ended, with an agent that does not have it",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.now = s.now.Add(2 * time.Hour)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					Return(uint64(3), nil)
			},
			wantSwitched: true,
			validateFunc: func(old pki.PublicKey) {
				s.NotEqual(old, s.keys.PublicKey())
			},
		},
		{
			name: "a switch whose record did not write is written at the next step",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				// An earlier step moved the keys, and its write failed.
				s.promote(next)
				s.keys.RotateControllerKey(s.keys.PublicKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var done pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &done))
						s.True(done.SignedBy(next.PublicKey()))
						s.Equal(next.PublicKey(), pki.PublicKey(done.Current))
						s.Equal(rec.Current, done.Previous)
						s.Equal(
							pki.PublicKey(rec.Current),
							s.keys.PreviousControllerPublicKey(),
						)
						s.False(done.Rotating())

						return 3, nil
					})
			},
			wantSwitched: true,
			validateFunc: func(old pki.PublicKey) {
				s.Equal(old, s.keys.PublicKey())
			},
		},
		{
			name: "a switch that stopped before its renames runs again",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.Require().NoError(s.keys.KeepReplaced(context.Background()))
				s.restart()
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.agents(next.Fingerprint())
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					Return(uint64(3), nil)
			},
			wantSwitched: true,
			validateFunc: func(old pki.PublicKey) {
				s.NotEqual(old, s.keys.PublicKey())
				s.Equal(old, s.keys.PreviousControllerPublicKey())
				s.noReplaced()
			},
		},
		{
			name: "a step that stopped between its renames writes its record at the next step",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.now = s.now.Add(2 * time.Hour)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(rec, 2), nil).Times(2)
				s.keys = pki.New(failing(s.fs, avfs.FnRename, ".next.pub"), "/ctl", "controller")
				s.Require().NoError(s.keys.Load())
				_, err := s.rotation().Step(context.Background())
				s.Require().ErrorContains(err, ".next.pub")
				s.restart()
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var done pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &done))
						s.True(done.SignedBy(next.PublicKey()))
						s.Equal(rec.Current, done.Previous)

						return 3, nil
					})
			},
			wantSwitched: true,
			validateFunc: func(old pki.PublicKey) {
				s.NotEqual(old, s.keys.PublicKey())
				s.Equal(old, s.keys.PreviousControllerPublicKey())
				s.noReplaced()
			},
		},
		{
			name: "a switch that stopped after its record removes the key that it moved out",
			setup: func() {
				old := s.keys.PublicKey()
				s.moved(s.next())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.switched(old), 3), nil)
			},
			validateFunc: func(old pki.PublicKey) {
				s.Equal(old, s.keys.PublicKey())
				s.noReplaced()
			},
		},
		{
			name: "a switch that stopped between its renames, to a key that is not on the host",
			setup: func() {
				next := s.next()
				other, _ := s.foreign()
				rec := s.rotating(other)
				s.halfway(next)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
			},
			wantErr: "finish the switch to the next controller key: ",
		},
		{
			name: "a switch whose record still does not write",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.promote(next)
				s.keys.RotateControllerKey(s.keys.PublicKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					Return(uint64(0), errors.New("full"))
			},
			wantErr: "write the controller key record: full",
		},
		{
			name: "after the switch, it signs the agent configs again with the next key, and audits each with no key",
			setup: func() {
				next := s.next()
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.rotating(next.PublicKey()), 2), nil)
				s.agents(next.Fingerprint())
				s.kv.EXPECT().
					KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					Return(uint64(3), nil)
			},
			configs: func() {
				next := s.next().PublicKey()
				s.seen.EXPECT().SignAgentConfigs(gomock.Any()).
					DoAndReturn(func(context.Context) ([]string, error) {
						s.Equal(next, s.keys.PublicKey())

						return []string{"m-1", "m-2"}, nil
					})
			},
			wantSwitched: true,
			validateFunc: func(old pki.PublicKey) {
				s.Require().Len(s.entries, 3)
				s.Equal("key.rotate", s.entries[0].Action)
				for i, machineID := range []string{"m-1", "m-2"} {
					e := s.entries[i+1]
					s.Equal(audit.ActorSystem, e.Actor)
					s.Equal("controller", e.User)
					s.Equal("agent.config.sign", e.Action)
					s.Equal(machineID, e.Target)
					s.Equal(200, e.ResponseCode)
					s.Equal("controller_key="+s.keys.Fingerprint(), e.RequestSummary)
					data, err := json.Marshal(e)
					s.Require().NoError(err)
					for _, k := range [][]byte{old, s.keys.PublicKey(), s.keys.PrivateKey()} {
						s.NotContains(string(data), base64.StdEncoding.EncodeToString(k))
					}
				}
			},
		},
		{
			name: "at the first step after a start, it signs the agent configs again, one time",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(nil, jetstream.ErrKeyNotFound).Times(3)
			},
			configs: func() {
				s.seen.EXPECT().SignAgentConfigs(gomock.Any()).Return([]string{"m-1"}, nil)
			},
			again: 2,
			validateFunc: func(pki.PublicKey) {
				s.Require().Len(s.entries, 1)
				s.Equal("m-1", s.entries[0].Target)
			},
		},
		{
			name: "a scan of the agent configs that fails runs again at the next step",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(nil, jetstream.ErrKeyNotFound).Times(3)
			},
			configs: func() {
				gomock.InOrder(
					s.seen.EXPECT().SignAgentConfigs(gomock.Any()).
						Return([]string{"m-1"}, errors.New("down")),
					s.seen.EXPECT().SignAgentConfigs(gomock.Any()).Return([]string{"m-2"}, nil),
				)
			},
			again: 2,
			validateFunc: func(pki.PublicKey) {
				s.Require().Len(s.entries, 2)
				s.Equal("m-1", s.entries[0].Target)
				s.Equal("m-2", s.entries[1].Target)
			},
		},
		{
			name: "the agent configs that do not sign",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)
			},
			configs: func() {
				s.seen.EXPECT().SignAgentConfigs(gomock.Any()).Return(nil, errors.New("down"))
			},
			wantErr: "sign the agent configs again: down",
		},
		{
			name: "a first step before the load has the earlier keys of the record for the agent configs",
			setup: func() {
				previous, _ := s.foreign()
				retired, _ := s.foreign()
				rec := pki.ControllerKeyRecord{
					Serial: 4, Current: s.keys.PublicKey(), Previous: previous,
					Retired: []pki.RetiredKey{{Key: retired, RetiredAt: s.now}},
				}
				rec.Sign(s.keys.PrivateKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.seen.EXPECT().SignAgentConfigs(gomock.Any()).
					DoAndReturn(func(context.Context) ([]string, error) {
						s.Equal(
							[]pki.PublicKey{s.keys.PublicKey(), previous, retired},
							s.keys.StoredRecordKeys(),
						)

						return nil, nil
					})
			},
			configs: func() {},
			validateFunc: func(old pki.PublicKey) {
				s.Equal(old, s.keys.PublicKey())
			},
		},
		{
			name: "a record of a switch from a key that the controller did not move out changes nothing",
			setup: func() {
				s.moved(s.next())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.forged(s.keys.PublicKey()), 2), nil)
			},
			validateFunc: func(old pki.PublicKey) {
				s.Equal([]pki.PublicKey{old}, s.keys.StoredRecordKeys())
			},
		},
		{
			name: "a key that moved out and does not read",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.moved(next)
				s.keys = pki.New(
					failing(s.fs, avfs.FnReadFile, ".replaced.pub"),
					"/ctl",
					"controller",
				)
				s.Require().NoError(s.keys.Load())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
			},
			wantErr: "read the key that the controller moved out: ",
		},
		{
			name: "with no rotation, it does nothing",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(old pki.PublicKey) {
				s.Equal(old, s.keys.PublicKey())
			},
		},
		{
			name: "a record that does not read",
			setup: func() {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, errors.New("timeout"))
			},
			wantErr: "timeout",
		},
		{
			name: "the agents that do not list",
			setup: func() {
				next := s.next()
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.rotating(next.PublicKey()), 2), nil)
				s.admitted.EXPECT().List(gomock.Any()).Return(nil, errors.New("down"))
			},
			wantErr: "list the admitted agents: down",
		},
		{
			name: "a next key on the host that is not the record's",
			setup: func() {
				s.next()
				other, _ := s.foreign()
				rec := s.rotating(other)
				s.now = s.now.Add(2 * time.Hour)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
			},
			wantErr: "the next controller key on the host is not the one of the record",
		},
		{
			name: "a next key that does not read",
			setup: func() {
				other, _ := s.foreign()
				rec := s.rotating(other)
				s.now = s.now.Add(2 * time.Hour)
				s.keys = pki.New(failing(s.fs, avfs.FnMkdirAll, ""), "/ctl", "controller")
				s.Require().NoError(s.keys.Load())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
			},
			wantErr: "read the next controller key: ",
		},
		{
			name: "a key that cannot be kept, so no key moves",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.now = s.now.Add(2 * time.Hour)
				s.keys = pki.New(
					failing(s.fs, avfs.FnRename, ".replaced.pub"),
					"/ctl",
					"controller",
				)
				s.Require().NoError(s.keys.Load())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
			},
			wantErr: "keep the public key that the next one replaces: ",
			validateFunc: func(old pki.PublicKey) {
				reloaded := pki.New(s.fs, "/ctl", "controller")
				s.Require().NoError(reloaded.Load())
				s.Equal(old, reloaded.PublicKey())
			},
		},
		{
			name: "a next key that does not move in place",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.now = s.now.Add(2 * time.Hour)
				s.keys = pki.New(failing(s.fs, avfs.FnRename, ".next.skey"), "/ctl", "controller")
				s.Require().NoError(s.keys.Load())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
			},
			wantErr: "switch to the next controller key: ",
		},
		{
			name: "a switch whose record does not write",
			setup: func() {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.now = s.now.Add(2 * time.Hour)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					Return(uint64(0), errors.New("full"))
			},
			wantErr: "write the controller key record: full",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			tc.setup()
			old := s.keys.PublicKey()
			r := s.rotation()
			if tc.noAudit {
				r = keyrotation.New(keyrotation.Config{
					KV: s.kv, Bucket: bucket, Keys: s.keys, RetiredKeyLifetime: retiredLifetime,
					Grace: time.Hour, Now: func() time.Time { return s.now },
				})
			}
			if tc.configs == nil {
				tc.configs = func() {
					s.seen.EXPECT().SignAgentConfigs(gomock.Any()).Return(nil, nil).AnyTimes()
				}
			}
			tc.configs()
			switched, err := r.Step(context.Background())
			for range tc.again {
				switched, err = r.Step(context.Background())
			}
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Empty(s.entries)
				if tc.validateFunc != nil {
					tc.validateFunc(old)
				}

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantSwitched, switched)
			if !switched {
				for _, e := range s.entries {
					s.NotEqual("key.rotate", e.Action)
				}
			}
			tc.validateFunc(old)
		})
	}
}

func (s *KeyRotationPublicTestSuite) TestLoad() {
	tests := []struct {
		name         string
		setup        func() pki.PublicKey
		wantErr      string
		validateFunc func(want pki.PublicKey)
	}{
		{
			name: "after a switch, the previous key verifies again",
			setup: func() pki.PublicKey {
				old, _ := s.foreign()
				rec := pki.ControllerKeyRecord{
					Serial:   2,
					Current:  s.keys.PublicKey(),
					Previous: old,
				}
				rec.Sign(s.keys.PrivateKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)

				return old
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal(want, s.keys.PreviousControllerPublicKey())
			},
		},
		{
			name: "after a switch, each retired key verifies the stored records again",
			setup: func() pki.PublicKey {
				old, _ := s.foreign()
				retired, _ := s.foreign()
				rec := pki.ControllerKeyRecord{
					Serial:   3,
					Current:  s.keys.PublicKey(),
					Previous: old,
					Retired:  []pki.RetiredKey{{Key: retired, RetiredAt: s.now}},
				}
				rec.Sign(s.keys.PrivateKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 3), nil)

				return retired
			},
			validateFunc: func(want pki.PublicKey) {
				s.Contains(s.keys.StoredRecordKeys(), want)
			},
		},
		{
			name: "a retired key past its lifetime verifies no stored record",
			setup: func() pki.PublicKey {
				old, _ := s.foreign()
				expired, _ := s.foreign()
				rec := pki.ControllerKeyRecord{
					Serial:   3,
					Current:  s.keys.PublicKey(),
					Previous: old,
					Retired: []pki.RetiredKey{{
						Key:       expired,
						RetiredAt: s.now.Add(-retiredLifetime - time.Minute),
					}},
				}
				rec.Sign(s.keys.PrivateKey())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 3), nil)

				return expired
			},
			validateFunc: func(want pki.PublicKey) {
				s.NotContains(s.keys.StoredRecordKeys(), want)
			},
		},
		{
			name: "a stopped switch retires the previous key in its record",
			setup: func() pki.PublicKey {
				next := s.next()
				previous, _ := s.foreign()
				// The previous key stopped signing at the last switch.
				switched := s.now.Add(-time.Hour)
				rec := s.rotating(next.PublicKey())
				rec.Previous, rec.SwitchedAt = previous, switched
				rec.Sign(s.keys.PrivateKey())
				s.moved(next)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 6), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(6)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var done pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &done))
						s.True(done.SignedBy(s.keys.PublicKey()))
						s.Equal(
							[]pki.RetiredKey{{Key: previous, RetiredAt: switched}},
							done.Retired,
						)

						return 7, nil
					})

				return previous
			},
			validateFunc: func(want pki.PublicKey) {
				s.Contains(s.keys.StoredRecordKeys(), want)
			},
		},
		{
			name: "a switch that stopped after its renames writes its record",
			setup: func() pki.PublicKey {
				oldPub, next := s.keys.PublicKey(), s.next()
				rec := s.rotating(next.PublicKey())
				s.moved(next)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 4), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(4)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var done pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &done))
						s.True(done.SignedBy(s.keys.PublicKey()))
						s.Equal(oldPub, pki.PublicKey(done.Previous))

						return 5, nil
					})

				return oldPub
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal(want, s.keys.PreviousControllerPublicKey())
			},
		},
		{
			name: "a record of a switch from a key that the controller did not move out changes nothing",
			setup: func() pki.PublicKey {
				s.moved(s.next())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.forged(s.keys.PublicKey()), 4), nil)

				return s.keys.PublicKey()
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal([]pki.PublicKey{want}, s.keys.StoredRecordKeys())
			},
		},
		{
			name: "a record of a switch, when the controller moved no key out, changes nothing",
			setup: func() pki.PublicKey {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.forged(s.keys.PublicKey()), 4), nil)

				return s.keys.PublicKey()
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal([]pki.PublicKey{want}, s.keys.StoredRecordKeys())
			},
		},
		{
			name: "the record of a rotation, again after its switch has a record, changes nothing",
			setup: func() pki.PublicKey {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.moved(next)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 4), nil).Times(2)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(4)).
					Return(uint64(5), nil)
				s.Require().NoError(s.rotation().Load(context.Background()))
				s.restart()

				return s.keys.PublicKey()
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal([]pki.PublicKey{want}, s.keys.StoredRecordKeys())
			},
		},
		{
			name: "a switch that stopped after its record removes the key that it moved out, so its rotation record, again, changes nothing",
			setup: func() pki.PublicKey {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.moved(next)
				gomock.InOrder(
					s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
						Return(s.entry(s.switched(rec.Current), 5), nil),
					s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 6), nil),
				)
				s.Require().NoError(s.rotation().Load(context.Background()))
				s.Equal(pki.PublicKey(rec.Current), s.keys.PreviousControllerPublicKey())
				s.noReplaced()
				s.restart()

				return s.keys.PublicKey()
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal([]pki.PublicKey{want}, s.keys.StoredRecordKeys())
			},
		},
		{
			name: "a switch that stopped between its renames, with a record from a key that the controller did not move out, finishes only the renames",
			setup: func() pki.PublicKey {
				next := s.next()
				s.halfway(next)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).
					Return(s.entry(s.forged(next.PublicKey()), 4), nil)

				return s.keys.PublicKey()
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal(
					[]pki.PublicKey{s.keys.PublicKey(), want},
					s.keys.StoredRecordKeys(),
				)
			},
		},
		{
			name: "a key that moved out and does not read",
			setup: func() pki.PublicKey {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.moved(next)
				s.keys = pki.New(
					failing(s.fs, avfs.FnReadFile, ".replaced.pub"),
					"/ctl",
					"controller",
				)
				s.Require().NoError(s.keys.Load())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 4), nil)

				return nil
			},
			wantErr: "read the key that the controller moved out: ",
		},
		{
			name: "a key that moved out and is not removed: the switch is done",
			setup: func() pki.PublicKey {
				old, next := s.keys.PublicKey(), s.next()
				rec := s.rotating(next.PublicKey())
				s.moved(next)
				s.keys = pki.New(
					failing(s.fs, avfs.FnRemove, ".replaced.pub"),
					"/ctl",
					"controller",
				)
				s.Require().NoError(s.keys.Load())
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 4), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(4)).
					Return(uint64(5), nil)

				return old
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal(want, s.keys.PreviousControllerPublicKey())
			},
		},
		{
			name: "with no record, it changes nothing",
			setup: func() pki.PublicKey {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, jetstream.ErrKeyNotFound)

				return nil
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal(want, s.keys.PreviousControllerPublicKey())
			},
		},
		{
			name: "a switch that stopped between its renames finishes them and writes its record",
			setup: func() pki.PublicKey {
				next := s.next()
				rec := s.rotating(next.PublicKey())
				s.halfway(next)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)
				s.kv.EXPECT().KVUpdate(gomock.Any(), bucket, key, gomock.Any(), uint64(2)).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte, _ uint64) (uint64, error) {
						var done pki.ControllerKeyRecord
						s.Require().NoError(json.Unmarshal(data, &done))
						s.True(done.SignedBy(next.PublicKey()))

						return 3, nil
					})

				return next.PublicKey()
			},
			validateFunc: func(want pki.PublicKey) {
				s.Equal(want, s.keys.PublicKey())
				got, err := s.keys.PrivateKey().Public()
				s.Require().NoError(err)
				s.Equal(want, got)
				s.Equal(want, s.keys.ControllerPublicKey())
				data := []byte("signed")
				s.True(pki.Verified(s.keys.PublicKey(), data, s.keys.Sign(data)))
			},
		},
		{
			name: "a switch that stopped between its renames, to a key that is not on the host",
			setup: func() pki.PublicKey {
				next := s.next()
				other, _ := s.foreign()
				rec := s.rotating(other)
				s.halfway(next)
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(s.entry(rec, 2), nil)

				return nil
			},
			wantErr: "finish the switch to the next controller key: ",
		},
		{
			name: "a record that does not read",
			setup: func() pki.PublicKey {
				s.kv.EXPECT().KVGet(gomock.Any(), bucket, key).Return(nil, errors.New("timeout"))

				return nil
			},
			wantErr: "timeout",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			want := tc.setup()
			err := s.rotation().Load(context.Background())
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(want)
		})
	}
}

func TestKeyRotationPublicTestSuite(t *testing.T) {
	suite.Run(t, new(KeyRotationPublicTestSuite))
}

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
	"hash/fnv"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/controller/admission"
	admissionMocks "github.com/osapi-io/osapi/internal/controller/admission/mocks"
	"github.com/osapi-io/osapi/internal/job"
	jobMocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// fakeKV is an in-memory enrollment bucket, so a test checks what the store
// leaves in it rather than the calls it makes. It is the second exception of
// CONTRIBUTING's Test doubles: a double with a real implementation of the
// behavior under test, a key-value store.
type fakeKV struct {
	ctrl *gomock.Controller
	// mu guards data, for calls at the same time.
	mu   sync.Mutex
	data map[string][]byte
	// wait is the time of each call: after a read, and before a write. Thus
	// changes that do not wait for each other read the same data.
	wait    time.Duration
	keysErr error
	// failGet, failPut and failDelete fail a read, a write or a delete of a
	// key with this prefix.
	failGet    string
	failPut    string
	failDelete string
	// beforeGet runs at the start of each read, with the key.
	beforeGet func(key string)
	// afterDelete runs at the end of each delete, with the key.
	afterDelete func(key string)
	// beforeDelete runs at the start of each delete at a revision.
	beforeDelete func()
	// beforePut runs at the start of each write, with the key.
	beforePut func(key string)
	// writes counts the writes of each key, so that a write of the same
	// value has a new revision, as in NATS.
	writes map[string]uint64
	// created is the time of the last write of each key, from now. A key that
	// a test sets in data directly has the zero time.
	created map[string]time.Time
	now     func() time.Time
}

// revisionOf is the revision of a value: a hash of it and of the count of the
// writes of its key, so that a value that a test sets in data directly has a
// new revision too. A caller holds mu.
func (f *fakeKV) revisionOf(
	key string,
	value []byte,
) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(value)

	return h.Sum64() + f.writes[key]
}

// KVGet, put and remove fail when ctx ended, as a call of NATS does.
func (f *fakeKV) KVGet(
	ctx context.Context,
	_ string,
	key string,
) (jetstream.KeyValueEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	v, ok := f.data[key]
	revision, created := f.revisionOf(key, v), f.created[key]
	f.mu.Unlock()
	time.Sleep(f.wait)
	if f.beforeGet != nil {
		f.beforeGet(key)
	}
	if f.failGet != "" && strings.HasPrefix(key, f.failGet) {
		return nil, errors.New("kv: down")
	}
	if !ok {
		return nil, jetstream.ErrKeyNotFound
	}
	e := jobMocks.NewMockKeyValueEntry(f.ctrl)
	e.EXPECT().Value().Return(v).AnyTimes()
	e.EXPECT().Revision().Return(revision).AnyTimes()
	e.EXPECT().Created().Return(created).AnyTimes()

	return e, nil
}

// put stores value at key when check, which gets the stored value, passes.
func (f *fakeKV) put(
	ctx context.Context,
	key string,
	value []byte,
	check func(key string, stored []byte, ok bool) error,
) (uint64, error) {
	if f.beforePut != nil {
		f.beforePut(key)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if f.failPut != "" && strings.HasPrefix(key, f.failPut) {
		return 0, errors.New("kv: full")
	}
	time.Sleep(f.wait)
	f.mu.Lock()
	defer f.mu.Unlock()
	stored, ok := f.data[key]
	if err := check(key, stored, ok); err != nil {
		return 0, err
	}
	f.data[key] = value
	if f.writes == nil {
		f.writes, f.created = map[string]uint64{}, map[string]time.Time{}
	}
	f.writes[key]++
	if f.now != nil {
		f.created[key] = f.now()
	}

	return f.revisionOf(key, value), nil
}

// remove deletes key when check, which gets the stored value, passes.
func (f *fakeKV) remove(
	ctx context.Context,
	key string,
	check func(key string, stored []byte, ok bool) error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.failDelete != "" && strings.HasPrefix(key, f.failDelete) {
		return errors.New("kv: down")
	}
	time.Sleep(f.wait)
	f.mu.Lock()
	stored, ok := f.data[key]
	err := check(key, stored, ok)
	if err == nil {
		delete(f.data, key)
	}
	f.mu.Unlock()
	if err == nil && f.afterDelete != nil {
		f.afterDelete(key)
	}

	return err
}

// always is the check of a write that does not look at the stored value.
func always(
	string,
	[]byte,
	bool,
) error {
	return nil
}

// atRevision is the check of a write at revision. It runs with mu held.
func (f *fakeKV) atRevision(
	revision uint64,
) func(string, []byte, bool) error {
	return func(key string, stored []byte, ok bool) error {
		if !ok || f.revisionOf(key, stored) != revision {
			return jetstream.ErrKeyRevisionMismatch
		}

		return nil
	}
}

func (f *fakeKV) KVPut(
	ctx context.Context,
	_ string,
	key string,
	value []byte,
) (uint64, error) {
	return f.put(ctx, key, value, always)
}

func (f *fakeKV) KVCreate(
	ctx context.Context,
	_ string,
	key string,
	value []byte,
) (uint64, error) {
	return f.put(ctx, key, value, func(_ string, _ []byte, ok bool) error {
		if ok {
			return jetstream.ErrKeyExists
		}

		return nil
	})
}

func (f *fakeKV) KVUpdate(
	ctx context.Context,
	_ string,
	key string,
	value []byte,
	revision uint64,
) (uint64, error) {
	return f.put(ctx, key, value, f.atRevision(revision))
}

func (f *fakeKV) KVDelete(
	ctx context.Context,
	_ string,
	key string,
) error {
	return f.remove(ctx, key, always)
}

func (f *fakeKV) KVDeleteRevision(
	ctx context.Context,
	_ string,
	key string,
	revision uint64,
) error {
	if f.beforeDelete != nil {
		f.beforeDelete()
	}

	return f.remove(ctx, key, f.atRevision(revision))
}

func (f *fakeKV) KVKeys(_ context.Context, _ string, _ ...string) ([]string, error) {
	if f.keysErr != nil {
		return nil, f.keysErr
	}
	f.mu.Lock()
	keys := slices.Sorted(maps.Keys(f.data))
	f.mu.Unlock()
	time.Sleep(f.wait)

	return keys, nil
}

type StorePublicTestSuite struct {
	suite.Suite

	ctrl    *gomock.Controller
	kv      *fakeKV
	nc      *admissionMocks.MockNATSSubscriber
	watcher *admission.Watcher
	key     pki.PublicKey
	fp      string
	at      time.Time
}

func TestStorePublicTestSuite(t *testing.T) {
	suite.Run(t, new(StorePublicTestSuite))
}

// SetupTest gives a test the store of a subtest, for a test that uses the
// store in its own body, such as TestRenew, so that it runs alone too.
func (s *StorePublicTestSuite) SetupTest() {
	s.SetupSubTest()
}

func (s *StorePublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.kv = &fakeKV{ctrl: s.ctrl, data: map[string][]byte{}}
	s.nc = admissionMocks.NewMockNATSSubscriber(s.ctrl)
	s.nc.EXPECT().PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	pkiProvider := admissionMocks.NewMockPKIProvider(s.ctrl)
	pkiProvider.EXPECT().
		PublicKey().
		Return(testPublicKey).
		AnyTimes()
	s.watcher = admission.NewWatcher(
		slog.Default(),
		s.nc,
		s.kv,
		"enrollment",
		pkiProvider,
		false,
		"osapi",
	)
	var err error
	s.key, _, err = pki.GenerateKey()
	s.Require().NoError(err)
	s.fp = pki.FingerprintOfKeys(
		s.key,
		testEncryptionKey,
	)
	s.at = time.Date(2026, 11, 19, 1, 0, 0, 0, time.UTC)
	admission.SetNowFn(func() time.Time { return s.at })
}

func (s *StorePublicTestSuite) TearDownSubTest() {
	admission.ResetNowFn()
	admission.ResetMarshalFn()
}

// other is the watcher of a second controller on the same bucket, with a
// cache of its own.
func (s *StorePublicTestSuite) other() *admission.Watcher {
	return s.otherLogger(slog.Default())
}

// otherLogger is other, with logger as its log.
func (s *StorePublicTestSuite) otherLogger(
	logger *slog.Logger,
) *admission.Watcher {
	pkiProvider := admissionMocks.NewMockPKIProvider(s.ctrl)
	pkiProvider.EXPECT().
		PublicKey().
		Return(testPublicKey).
		AnyTimes()

	return admission.NewWatcher(
		logger, s.nc, s.kv, "enrollment", pkiProvider, false, "osapi",
	)
}

// duringRead runs f one time, after read n of key and before its answer: what
// another controller does while this one has an older value.
func (s *StorePublicTestSuite) duringRead(
	key string,
	n int,
	f func(),
) {
	reads := 0
	s.kv.beforeGet = func(got string) {
		if got != key {
			return
		}
		if reads++; reads == n {
			s.kv.beforeGet = nil
			f()
		}
	}
}

// spanAttrs runs call under a request span and gives the attributes of the
// span named name.
func (s *StorePublicTestSuite) spanAttrs(
	name string,
	call func(ctx context.Context),
) []attribute.KeyValue {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	defer otel.SetTracerProvider(previous)
	ctx, request := otel.Tracer("test").Start(context.Background(), "POST /api/admission")
	call(ctx)
	request.End()

	for _, sp := range recorder.Ended() {
		if sp.Name() == name {
			return sp.Attributes()
		}
	}

	return nil
}

// put stores v as JSON under key.
func (s *StorePublicTestSuite) put(
	key string,
	v any,
) {
	data, err := json.Marshal(v)
	s.Require().NoError(err)
	s.kv.data[key] = data
}

// pending stores a request from machineID with s.key.
func (s *StorePublicTestSuite) pending(
	machineID, hostname string,
) {
	s.put(admission.KVPrefix()+machineID, admission.PendingAgent{
		MachineID:     machineID,
		Hostname:      hostname,
		PublicKey:     s.key,
		EncryptionKey: testEncryptionKey,
		Fingerprint:   "SHA256:self-reported",
		RequestedAt:   s.at,
	})
}

func (s *StorePublicTestSuite) TestList() {
	s.Run(
		"when the bucket has each state returns one record per machine in hostname order",
		func() {
			s.pending("m-new", "web-03")
			s.put(admission.AcceptedKVPrefix+"m-ok", admission.AcceptedAgent{
				MachineID: "m-ok", Hostname: "web-01", Fingerprint: "SHA256:ok", AcceptedAt: s.at,
				EncryptionKey: "XADMITTED",
			})
			s.put(
				"rejected.m-no",
				admission.Record{MachineID: "m-no", Hostname: "web-02", Reason: "unknown host"},
			)
			// A machine revoked, then requesting again with a new key.
			s.put(
				"revoked.m-back",
				admission.Record{
					MachineID:   "m-back",
					Hostname:    "web-04",
					Fingerprint: "SHA256:old",
				},
			)
			s.pending("m-back", "web-04")
			// Neither a record nor readable.
			s.kv.data["other.x"] = []byte("{}")
			s.kv.data["accepted.bad"] = []byte("{")
			s.kv.data["enrollment.bad"] = []byte("{")
			s.kv.data["rejected.bad"] = []byte("{")

			got, err := s.watcher.List(context.Background())

			s.Require().NoError(err)
			s.Require().Len(got, 4)
			s.Equal([]string{"web-01", "web-02", "web-03", "web-04"},
				[]string{got[0].Hostname, got[1].Hostname, got[2].Hostname, got[3].Hostname})
			s.Equal(types.AdmissionAdmitted, got[0].State)
			s.Equal(s.at, got[0].AdmittedAt)
			s.Equal("XADMITTED", got[0].EncryptionKey)
			s.Equal(types.AdmissionRejected, got[1].State)
			s.Equal("unknown host", got[1].Reason)
			s.Equal(types.AdmissionPending, got[2].State)
			s.Equal(s.fp, got[2].Fingerprint, "the fingerprint of the keys the request carries")
			s.Equal(
				testEncryptionKey,
				got[2].EncryptionKey,
			)
			s.Empty(got[2].Previous)
			s.Equal(types.AdmissionPending, got[3].State)
			s.Equal(types.AdmissionRevoked, got[3].Previous)
			s.Equal("SHA256:old", got[3].PreviousFingerprint)
		},
	)

	s.Run("when two machines share a hostname orders them by machine ID", func() {
		s.pending("m-b", "web-01")
		s.pending("m-a", "web-01")

		got, err := s.watcher.List(context.Background())

		s.Require().NoError(err)
		s.Equal("m-a", got[0].MachineID)
		s.Equal("m-b", got[1].MachineID)
	})

	s.Run("when the bucket cannot be listed returns the error", func() {
		s.kv.keysErr = errors.New("kv down")

		_, err := s.watcher.List(context.Background())

		s.ErrorContains(err, "list admission keys: kv down")
	})

	s.Run("when a record cannot be read returns the error", func() {
		s.pending("m-new", "web-03")
		s.kv.failGet = admission.KVPrefix()

		_, err := s.watcher.List(context.Background())

		s.ErrorContains(err, "read the admission record enrollment.m-new: kv: down")
	})
}

func (s *StorePublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the machine has a record returns it, and admission.get names its host",
			validateFunc: func() {
				s.put(
					admission.AcceptedKVPrefix+"m-ok",
					admission.AcceptedAgent{MachineID: "m-ok", Hostname: "web-01"},
				)

				var got admission.Record
				var err error
				attrs := s.spanAttrs("admission.get", func(ctx context.Context) {
					got, err = s.watcher.Get(ctx, "m-ok")
				})

				s.Require().NoError(err)
				s.Equal(types.AdmissionAdmitted, got.State)
				s.Contains(attrs, attribute.String("osapi.agent.machine_id", "m-ok"))
				s.Contains(attrs, attribute.String("osapi.agent.hostname", "web-01"))
			},
		},
		{
			name: "when the machine asked again with a different hostname returns each record",
			validateFunc: func() {
				s.put(
					admission.AcceptedKVPrefix+"m-ok",
					admission.AcceptedAgent{MachineID: "m-ok", Hostname: "web-02"},
				)
				s.pending("m-ok", "web-01")

				got, err := s.watcher.Get(context.Background(), "m-ok")

				s.Require().NoError(err)
				s.Equal("web-01", got.Hostname)
				s.Require().Len(got.Records, 2)
				s.Equal("web-01", got.Records[0].Hostname)
				s.Equal(types.AdmissionPending, got.Records[0].State)
				s.Equal("web-02", got.Records[1].Hostname)
				s.Equal(types.AdmissionAdmitted, got.Records[1].State)
			},
		},
		{
			name: "when the machine has no record returns ErrNotFound",
			validateFunc: func() {
				_, err := s.watcher.Get(context.Background(), "m-none")

				s.ErrorIs(err, admission.ErrNotFound)
			},
		},
		{
			name: "when a record cannot be read returns the error, not ErrNotFound",
			validateFunc: func() {
				s.kv.failGet = admission.AcceptedKVPrefix

				_, err := s.watcher.Get(context.Background(), "m-ok")

				s.ErrorContains(err, "kv: down")
				s.NotErrorIs(err, admission.ErrNotFound)
			},
		},
		{
			name: "when a record does not decode returns the error",
			validateFunc: func() {
				s.kv.data[admission.AcceptedKVPrefix+"m-bad"] = []byte("{")

				_, err := s.watcher.Get(context.Background(), "m-bad")

				s.ErrorContains(err, "the admission record does not decode: accepted.m-bad")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *StorePublicTestSuite) TestAdmit() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the fingerprint matches the key admits the machine and clears earlier decisions",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				s.put("rejected.m-1", admission.Record{MachineID: "m-1"})
				s.put("revoked.m-1", admission.Record{MachineID: "m-1"})

				attrs := s.spanAttrs("admission.admit", func(ctx context.Context) {
					s.Require().NoError(s.watcher.Admit(ctx, "m-1", s.fp))
				})

				s.Contains(attrs, attribute.String("osapi.agent.hostname", "web-01"))

				got, err := s.watcher.Get(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Equal(types.AdmissionAdmitted, got.State)
				s.Equal(s.fp, got.Fingerprint)
				s.NotContains(s.kv.data, "rejected.m-1")
				s.NotContains(s.kv.data, "revoked.m-1")
				s.NotContains(s.kv.data, admission.KVPrefix()+"m-1")
			},
		},
		{
			name: "when an earlier decision cannot be cleared, the machine is still admitted",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				s.put("rejected.m-1", admission.Record{MachineID: "m-1"})
				s.kv.failDelete = "rejected."

				s.Require().NoError(s.watcher.Admit(context.Background(), "m-1", s.fp))

				s.Contains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
				s.Contains(s.kv.data, "rejected.m-1")
			},
		},
		{
			name: "when a revoked record cannot be cleared, admits nothing and keeps the request",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				s.put("revoked.m-1", admission.Record{MachineID: "m-1"})
				s.kv.failDelete = "revoked."

				err := s.watcher.Admit(context.Background(), "m-1", s.fp)

				s.ErrorContains(err, "clear the revoked record of m-1: kv: down")
				s.Contains(s.kv.data, admission.KVPrefix()+"m-1")
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
			},
		},
		{
			name: "when the machine is revoked during an admission leaves no revoked record",
			validateFunc: func() {
				s.admitted("m-1", s.at)
				s.pending("m-1", "web-01")
				s.duringRead(admission.RevokedKVPrefix()+"m-1", 1, func() {
					s.Require().NoError(s.other().Revoke(context.Background(), "m-1"))
				})

				s.Require().NoError(s.watcher.Admit(context.Background(), "m-1", s.fp))

				// The revocation ran.
				s.Nil(s.kv.beforeGet)
				got, err := s.watcher.Get(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Equal(types.AdmissionAdmitted, got.State)
				s.NotContains(s.kv.data, admission.RevokedKVPrefix()+"m-1")
			},
		},
		{
			// A request has no NATS user key. The agent keeps the user of its
			// join, so it can renew it, and a removal can revoke it.
			name: "when an admitted machine asks with a new key keeps its NATS user",
			validateFunc: func() {
				s.put(admission.AcceptedKVPrefix+"m-1", admission.AcceptedAgent{
					MachineID: "m-1", Hostname: "web-01", Fingerprint: "SHA256:old",
					AcceptedAt: s.at, NATSUserKey: testUserKey1,
					ReplacedNATSUserKeys: []string{testUserKey0},
				})
				s.pending("m-1", "web-01")

				s.Require().NoError(s.watcher.Admit(context.Background(), "m-1", s.fp))

				got, err := s.watcher.LookupAgentKey(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Equal(s.fp, got.Fingerprint)
				s.Equal(testUserKey1, got.NATSUserKey)
				// It is still to revoke.
				s.Equal([]string{testUserKey0}, got.ReplacedNATSUserKeys)
			},
		},
		{
			name: "when the fingerprint differs admits nothing",
			validateFunc: func() {
				s.pending("m-1", "web-01")

				err := s.watcher.Admit(context.Background(), "m-1", "SHA256:self-reported")

				s.ErrorIs(err, admission.ErrFingerprintMismatch,
					"the request's own fingerprint is not proof; the key's is")
				s.Contains(s.kv.data, admission.KVPrefix()+"m-1")
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
			},
		},
		{
			// Read 1 is of the hostname, for the timeline.
			name: "when a new request replaces the one that it checked admits the checked one",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				s.duringRead(admission.KVPrefix()+"m-1", 2, func() {
					key, _, err := pki.GenerateKey()
					s.Require().NoError(err)
					s.put(admission.KVPrefix()+"m-1", admission.PendingAgent{
						MachineID: "m-1", Hostname: "web-01", PublicKey: key,
						EncryptionKey: testEncryptionKey,
					})
				})

				s.Require().NoError(s.watcher.Admit(context.Background(), "m-1", s.fp))

				got, err := s.watcher.LookupAgentKey(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Equal(s.fp, got.Fingerprint)
				s.Equal(s.key, got.PublicKey)
			},
		},
		{
			name: "when the fingerprint is empty admits nothing",
			validateFunc: func() {
				s.pending("m-1", "web-01")

				s.ErrorIs(
					s.watcher.Admit(context.Background(), "m-1", ""),
					admission.ErrFingerprintMismatch,
				)
			},
		},
		{
			name: "when the machine has no request returns ErrNoPendingAgent",
			validateFunc: func() {
				s.ErrorIs(
					s.watcher.Admit(context.Background(), "m-1", s.fp),
					admission.ErrNoPendingAgent,
				)
			},
		},
		{
			name: "when a different admitted machine has the hostname, the request stays pending",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				s.put(admission.AcceptedKVPrefix+"m-2",
					admission.AcceptedAgent{MachineID: "m-2", Hostname: "web-01"})

				err := s.watcher.Admit(context.Background(), "m-1", s.fp)

				s.ErrorIs(err, job.ErrHostnameHeld)
				s.ErrorContains(err, "web-01 is a name of machine m-2")
				s.Contains(s.kv.data, admission.KVPrefix()+"m-1")
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
			},
		},
		{
			name: "when the hostname is the machine ID of an admitted machine admits nothing",
			validateFunc: func() {
				s.pending("m-1", "m-2")
				s.put(admission.AcceptedKVPrefix+"m-2",
					admission.AcceptedAgent{MachineID: "m-2", Hostname: "web-02"})

				s.ErrorIs(s.watcher.Admit(context.Background(), "m-1", s.fp), job.ErrHostnameHeld)
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
			},
		},
		{
			name: "when the machine was rebuilt admits its new keys with its own name",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				s.put(admission.AcceptedKVPrefix+"m-1", admission.AcceptedAgent{
					MachineID: "m-1", Hostname: "web-01", Fingerprint: "SHA256:old",
				})

				s.Require().NoError(s.watcher.Admit(context.Background(), "m-1", s.fp))

				got, err := s.watcher.Get(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Equal(s.fp, got.Fingerprint)
			},
		},
		{
			name: "when the request cannot be read returns the error, not ErrNoPendingAgent",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				s.kv.failGet = admission.KVPrefix()

				err := s.watcher.Admit(context.Background(), "m-1", s.fp)

				s.ErrorContains(err, "kv: down")
				s.NotErrorIs(err, admission.ErrNoPendingAgent)
			},
		},
		{
			name: "when publishing the answer fails returns the error",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				nc := admissionMocks.NewMockNATSSubscriber(s.ctrl)
				nc.EXPECT().
					PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("nats down"))
				pkiProvider := admissionMocks.NewMockPKIProvider(s.ctrl)
				pkiProvider.EXPECT().
					PublicKey().
					Return(testPublicKey)
				w := admission.NewWatcher(
					slog.Default(),
					nc,
					s.kv,
					"enrollment",
					pkiProvider,
					false,
					"osapi",
				)

				s.ErrorContains(w.Admit(context.Background(), "m-1", s.fp), "nats down")
			},
		},
		{
			name: "when the request has no encryption key it has no fingerprint to admit",
			validateFunc: func() {
				s.put(admission.KVPrefix()+"m-old", admission.PendingAgent{
					MachineID: "m-old",
					Hostname:  "web-09",
					PublicKey: s.key,
				})

				got, err := s.watcher.Get(context.Background(), "m-old")
				s.Require().NoError(err)
				s.Empty(got.Fingerprint)

				err = s.watcher.Admit(context.Background(), "m-old", pki.FingerprintOf(s.key))
				s.ErrorIs(err, admission.ErrFingerprintMismatch)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *StorePublicTestSuite) TestReject() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the machine has a request rejects it and keeps a record",
			validateFunc: func() {
				s.pending("m-1", "web-01")

				attrs := s.spanAttrs("admission.reject", func(ctx context.Context) {
					s.Require().NoError(s.watcher.Reject(ctx, "m-1", "unknown host"))
				})

				s.Contains(attrs, attribute.String("osapi.agent.hostname", "web-01"))

				got, err := s.watcher.Get(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Equal(types.AdmissionRejected, got.State)
				s.Equal("unknown host", got.Reason)
				s.Equal(s.fp, got.Fingerprint)
				s.Equal(s.at, got.DecidedAt)
			},
		},
		{
			name: "when the machine has no request returns ErrNoPendingAgent",
			validateFunc: func() {
				s.ErrorIs(
					s.watcher.Reject(context.Background(), "m-1", "x"),
					admission.ErrNoPendingAgent,
				)
			},
		},
		{
			name: "when the request cannot be read returns the error, not ErrNoPendingAgent",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				s.kv.failGet = admission.KVPrefix()

				err := s.watcher.Reject(context.Background(), "m-1", "x")

				s.ErrorContains(err, "kv: down")
				s.NotErrorIs(err, admission.ErrNoPendingAgent)
			},
		},
		{
			name: "when publishing the answer fails keeps no record",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				nc := admissionMocks.NewMockNATSSubscriber(s.ctrl)
				nc.EXPECT().
					PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("nats down"))
				w := admission.NewWatcher(
					slog.Default(),
					nc,
					s.kv,
					"enrollment",
					nil,
					false,
					"osapi",
				)

				s.ErrorContains(w.Reject(context.Background(), "m-1", "x"), "nats down")
				s.NotContains(s.kv.data, "rejected.m-1")
			},
		},
		{
			name: "when the machine renews its NATS user during it gives no JWT",
			validateFunc: func() {
				s.NoError(s.renewDuring(nil, func() error {
					s.pending("m-1", "web-01")

					return s.watcher.Reject(context.Background(), "m-1", "unknown host")
				}))
			},
		},
		{
			name: "when the record does not marshal returns the error",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				calls := 0
				admission.SetMarshalFn(func(v any) ([]byte, error) {
					calls++
					if calls > 1 {
						return nil, errors.New("bad json")
					}
					return json.Marshal(v)
				})

				s.ErrorContains(
					s.watcher.Reject(context.Background(), "m-1", "x"),
					"marshal rejected record m-1: bad json",
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *StorePublicTestSuite) TestRevoke() {
	// joinsBefore is a join of m-1, which the token joinToken admitted, after
	// the removal read its record and before the revoked record is there.
	joinsBefore := func(joinToken string) func() {
		return func() {
			revoker, cut := s.revoker()
			join := s.rejoin(joinToken, revoker)
			s.watcher.SetRevoker(revoker)
			s.duringRead(admission.AcceptedKVPrefix+"m-1", 3, func() {
				s.Require().NoError(join())
			})

			s.Require().NoError(s.watcher.Revoke(context.Background(), "m-1"))

			// The join ran.
			s.Nil(s.kv.beforeGet)
			s.Subset(*cut, []string{testUserKey1, testUserKey2})
			s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
			s.Contains(s.kv.data, admission.RevokedKVPrefix()+"m-1")
		}
	}
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the machine is admitted removes its key and keeps a record",
			validateFunc: func() {
				s.put(admission.AcceptedKVPrefix+"m-1", admission.AcceptedAgent{
					MachineID: "m-1", Hostname: "web-01", Fingerprint: s.fp, AcceptedAt: s.at,
				})

				attrs := s.spanAttrs("admission.revoke", func(ctx context.Context) {
					s.Require().NoError(s.watcher.Revoke(ctx, "m-1"))
				})

				s.Contains(attrs, attribute.String("osapi.agent.hostname", "web-01"))

				got, err := s.watcher.Get(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Equal(types.AdmissionRevoked, got.State)
				s.Equal(s.fp, got.Fingerprint)
				s.Equal(s.at, got.AdmittedAt)
				s.Equal(s.at, got.DecidedAt)
				_, err = s.watcher.LookupAgentKey(context.Background(), "m-1")
				s.ErrorIs(err, admission.ErrAgentKeyNotFound, "nothing it signs verifies")
			},
		},
		{
			// An admitted machine with a revoked record cannot renew, rotate
			// or rename.
			name: "when another controller admits the machine again during it leaves no revoked record",
			validateFunc: func() {
				s.admitted("m-1", s.at)
				s.pending("m-1", "web-01")
				s.kv.afterDelete = func(key string) {
					if key != admission.AcceptedKVPrefix+"m-1" {
						return
					}
					s.kv.afterDelete = nil
					s.Require().NoError(s.other().Admit(context.Background(), "m-1", s.fp))
				}

				s.Require().NoError(s.watcher.Revoke(context.Background(), "m-1"))

				got, err := s.watcher.Get(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Equal(types.AdmissionAdmitted, got.State)
				s.NotContains(s.kv.data, admission.RevokedKVPrefix()+"m-1")
			},
		},
		{
			name: "when the machine renews its NATS user during it gives no JWT",
			validateFunc: func() {
				s.NoError(s.renewDuring(nil, func() error {
					return s.watcher.Revoke(context.Background(), "m-1")
				}))
			},
		},
		{
			name: "when the NATS user cannot be revoked still gives no JWT to a renewal",
			validateFunc: func() {
				err := s.renewDuring(errors.New("kv: down"), func() error {
					return s.watcher.Revoke(context.Background(), "m-1")
				})

				s.ErrorContains(err, "revoke the NATS user of m-1: kv: down")
			},
		},
		{
			name:         "when the machine joins again before its revoked record is there revokes both NATS users",
			validateFunc: joinsBefore("t0"),
		},
		{
			name:         "when its join is answered again before its revoked record is there revokes both NATS users",
			validateFunc: joinsBefore("t1"),
		},
		{
			name: "when a NATS user that a join replaced is not revoked yet revokes both NATS users",
			validateFunc: func() {
				revoker, cut := s.revoker()
				s.watcher.SetRevoker(revoker)
				s.put(admission.AcceptedKVPrefix+"m-1", admission.AcceptedAgent{
					MachineID: "m-1", Hostname: "web-01", NATSUserKey: testUserKey2,
					ReplacedNATSUserKeys: []string{testUserKey1},
				})

				s.Require().NoError(s.watcher.Revoke(context.Background(), "m-1"))

				s.Equal([]string{testUserKey1, testUserKey2}, *cut)
			},
		},
		{
			name: "when the record has a NATS user key that is not a user public key revokes the other users",
			validateFunc: func() {
				revoker, cut := s.revoker()
				s.watcher.SetRevoker(revoker)
				s.put(admission.AcceptedKVPrefix+"m-1", admission.AcceptedAgent{
					MachineID: "m-1", Hostname: "web-01", NATSUserKey: testUserKey1,
					ReplacedNATSUserKeys: []string{"example"},
				})

				s.Require().NoError(s.watcher.Revoke(context.Background(), "m-1"))

				s.Equal([]string{testUserKey1}, *cut)
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
			},
		},
		{
			name: "when the machine joins again while its NATS user is revoked revokes both NATS users",
			validateFunc: func() {
				revoker, cut := s.revoker()
				join := s.rejoin("t0", revoker)
				during := admissionMocks.NewMockRevoker(s.ctrl)
				during.EXPECT().Revoke(gomock.Any(), testUserKey1).
					DoAndReturn(func(ctx context.Context, key string) error {
						s.Require().NoError(join())

						return revoker.Revoke(ctx, key)
					})
				during.EXPECT().Revoke(gomock.Any(), testUserKey2).DoAndReturn(revoker.Revoke)
				s.watcher.SetRevoker(during)

				s.Require().NoError(s.watcher.Revoke(context.Background(), "m-1"))

				s.Subset(*cut, []string{testUserKey1, testUserKey2})
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
				s.Contains(s.kv.data, admission.RevokedKVPrefix()+"m-1")
			},
		},
		{
			name: "when the machine joins again just before its record is deleted revokes both NATS users",
			validateFunc: func() {
				revoker, cut := s.revoker()
				join := s.rejoin("t0", revoker)
				s.watcher.SetRevoker(revoker)
				s.kv.beforeDelete = func() {
					s.kv.beforeDelete = nil
					s.Require().NoError(join())
				}

				s.Require().NoError(s.watcher.Revoke(context.Background(), "m-1"))

				// The join ran.
				s.Nil(s.kv.beforeDelete)
				s.Subset(*cut, []string{testUserKey1, testUserKey2})
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-1")
				s.Contains(s.kv.data, admission.RevokedKVPrefix()+"m-1")
			},
		},
		{
			name: "when the machine is not admitted returns ErrNoAcceptedAgent",
			validateFunc: func() {
				s.ErrorIs(
					s.watcher.Revoke(context.Background(), "m-1"),
					admission.ErrNoAcceptedAgent,
				)
			},
		},
		{
			name: "when the record cannot be read returns the error, not ErrNoAcceptedAgent",
			validateFunc: func() {
				s.kv.failGet = admission.AcceptedKVPrefix

				err := s.watcher.Revoke(context.Background(), "m-1")

				s.ErrorContains(err, "kv: down")
				s.NotErrorIs(err, admission.ErrNoAcceptedAgent)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *StorePublicTestSuite) TestWriteFailures() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the key cannot be removed revoke returns the error",
			validateFunc: func() {
				kv := &fakeKV{
					ctrl:       s.ctrl,
					data:       map[string][]byte{},
					failDelete: admission.AcceptedKVPrefix,
				}
				data, err := json.Marshal(admission.AcceptedAgent{MachineID: "m-1"})
				s.Require().NoError(err)
				kv.data[admission.AcceptedKVPrefix+"m-1"] = data
				w := admission.NewWatcher(
					slog.Default(),
					s.nc,
					kv,
					"enrollment",
					nil,
					false,
					"osapi",
				)

				s.ErrorContains(w.Revoke(context.Background(), "m-1"), "kv: down")
			},
		},
		{
			name: "when the revoked record cannot be stored revoke returns the error",
			validateFunc: func() {
				kv := &fakeKV{ctrl: s.ctrl, data: map[string][]byte{}, failPut: "revoked."}
				data, err := json.Marshal(admission.AcceptedAgent{MachineID: "m-1"})
				s.Require().NoError(err)
				kv.data[admission.AcceptedKVPrefix+"m-1"] = data
				w := admission.NewWatcher(
					slog.Default(),
					s.nc,
					kv,
					"enrollment",
					nil,
					false,
					"osapi",
				)

				s.ErrorContains(
					w.Revoke(context.Background(), "m-1"),
					"store revoked record m-1: kv: full",
				)
			},
		},
		{
			name: "when the record cannot be stored reject returns the error",
			validateFunc: func() {
				s.pending("m-1", "web-01")
				kv := &fakeKV{ctrl: s.ctrl, data: s.kv.data, failDelete: admission.KVPrefix()}
				w := admission.NewWatcher(
					slog.Default(),
					s.nc,
					kv,
					"enrollment",
					nil,
					false,
					"osapi",
				)

				s.ErrorContains(w.Reject(context.Background(), "m-1", "x"), "kv: down")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestRemovalDuringLookup: a lookup that read the record before a removal,
// and caches it after, must not keep the removed key verifying.
func (s *StorePublicTestSuite) TestRemovalDuringLookup() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a removal between the read and the cache wins",
			validateFunc: func() {
				ctx := context.Background()
				s.put("accepted.m-1", map[string]any{"machine_id": "m-1", "hostname": "web-01"})
				removed := false
				s.kv.beforeGet = func(key string) {
					if key == "accepted.m-1" && !removed {
						removed = true
						// The revocation runs while this read is in flight.
						s.Require().NoError(s.watcher.RemoveAgentKey(ctx, "m-1"))
					}
				}
				_, err := s.watcher.LookupAgentKey(ctx, "m-1")
				s.Require().NoError(err)
				s.kv.beforeGet = nil

				_, err = s.watcher.LookupAgentKey(ctx, "m-1")
				s.Error(err, "the removed key must not verify")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestChangesAtOnce runs changes of the admitted records at the same time, on
// one controller or on two controllers of one bucket. m-1 is admitted as
// web-01 and m-6 as web-06, with no records of their names. Each join and
// rename asks for web-09.
func (s *StorePublicTestSuite) TestChangesAtOnce() {
	ctx := context.Background()
	oldPub, oldPriv, err := pki.GenerateKey()
	s.Require().NoError(err)
	newPub, newPriv, err := pki.GenerateKey()
	s.Require().NoError(err)

	// other is the second controller of each case.
	var other *admission.Watcher
	on := func(second bool) *admission.Watcher {
		if second {
			return other
		}

		return s.watcher
	}
	joinOn := func(second bool, id string) func() error {
		return func() error {
			_, err := on(second).Join(ctx,
				joinRequestOf(id, "web-09", "osapi_jt_t1.secret", testEncryptionKey))

			return err
		}
	}
	renameOn := func(second bool, id string) func() error {
		return func() error { return on(second).RenameAgentKey(ctx, id, "web-09") }
	}
	join := func(id string) func() error { return joinOn(false, id) }
	rename := renameOn(false, "m-1")
	remove := func() error { return s.watcher.RemoveAgentKey(ctx, "m-1") }
	rotate := func() error {
		r := pki.RotateRequest{
			MachineID: "m-1", PublicKey: newPub, EncryptionKey: testEncryptionKey, At: s.at.Unix(),
		}
		r.Sign(oldPriv, newPriv)
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		s.Empty(s.rotate(data).Error)

		return nil
	}

	tests := []struct {
		name    string
		changes []func() error
		// refused is the number of changes that get ErrHostnameHeld, and
		// holders the number of admitted machines that have web-09 after.
		refused int
		holders int
		// wantKey is the key of m-1 after, or nil when it is not admitted.
		wantKey pki.PublicKey
	}{
		{
			name:    "when machines join with one free name, one is admitted",
			changes: []func() error{join("m-2"), join("m-3"), join("m-4"), join("m-5")},
			refused: 3, holders: 1, wantKey: oldPub,
		},
		{
			name:    "when a join and a rename take one free name, one gets it",
			changes: []func() error{join("m-2"), rename},
			refused: 1, holders: 1, wantKey: oldPub,
		},
		{
			name:    "when two machines rename to one free name, one gets it",
			changes: []func() error{rename, renameOn(false, "m-6")},
			refused: 1, holders: 1, wantKey: oldPub,
		},
		{
			name: "when machines join with one free name on two controllers, one is admitted",
			changes: []func() error{
				joinOn(false, "m-2"),
				joinOn(true, "m-3"),
				joinOn(false, "m-4"),
				joinOn(true, "m-5"),
			},
			refused: 3, holders: 1, wantKey: oldPub,
		},
		{
			name:    "when a join and a rename on two controllers take one free name, one gets it",
			changes: []func() error{joinOn(true, "m-2"), rename},
			refused: 1, holders: 1, wantKey: oldPub,
		},
		{
			name:    "when two controllers rename two machines to one free name, one gets it",
			changes: []func() error{rename, renameOn(true, "m-6")},
			refused: 1, holders: 1, wantKey: oldPub,
		},
		{
			name:    "when a rename and a rotation change a machine, it has the name and the key",
			changes: []func() error{rename, rotate},
			holders: 1, wantKey: newPub,
		},
		{
			name:    "when a machine is removed during its rename, it stays removed",
			changes: []func() error{rename, remove},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.watcher.SetJoinTokens(tokensOf{}.mock(s.ctrl))
			other = s.other()
			other.SetJoinTokens(tokensOf{}.mock(s.ctrl))
			s.put(admission.AcceptedKVPrefix+"m-1", admission.AcceptedAgent{
				MachineID: "m-1", Hostname: "web-01", PublicKey: oldPub,
			})
			s.put(admission.AcceptedKVPrefix+"m-6", admission.AcceptedAgent{
				MachineID: "m-6", Hostname: "web-06", PublicKey: newPub,
			})
			s.kv.wait = 5 * time.Millisecond

			errs := make([]error, len(tt.changes))
			var wg sync.WaitGroup
			for i, change := range tt.changes {
				wg.Go(func() { errs[i] = change() })
			}
			wg.Wait()

			refused := 0
			for _, err := range errs {
				if errors.Is(err, job.ErrHostnameHeld) {
					refused++
				}
			}
			s.Equal(tt.refused, refused)

			holders := 0
			var key pki.PublicKey
			var holder string
			for k, data := range s.kv.data {
				if !strings.HasPrefix(k, admission.AcceptedKVPrefix) {
					continue
				}
				var r admission.AcceptedAgent
				s.Require().NoError(json.Unmarshal(data, &r))
				if r.Hostname == "web-09" {
					holders++
					holder = r.MachineID
				}
				if r.MachineID == "m-1" {
					key = r.PublicKey
				}
			}
			s.Equal(tt.holders, holders)
			s.Equal(tt.wantKey, key)
			// The record of the name is of the machine that has it, or of none.
			s.Equal(holder, string(s.kv.data[admission.NameKey("web-09")]))
		})
	}
}

// TestNames checks the record of each name, which makes a name the name of one
// machine on each controller. A machine that s.admitted writes has no record of
// its name.
func (s *StorePublicTestSuite) TestNames() {
	ctx := context.Background()
	join := func(w *admission.Watcher, id string, hostname string) error {
		w.SetJoinTokens(tokensOf{}.mock(s.ctrl))
		_, err := w.Join(ctx, joinRequestOf(id, hostname, "osapi_jt_t1.secret", testEncryptionKey))

		return err
	}
	// holder is the machine that the record of name gives, or "" with none.
	holder := func(name string) string {
		return string(s.kv.data[admission.NameKey(name)])
	}

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a machine has a name with no record, a join of the name on another controller is refused",
			validateFunc: func() {
				s.admitted("m-1", s.at)

				err := join(s.other(), "m-2", "web-m-1")

				s.ErrorIs(err, job.ErrHostnameHeld)
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-2")
				s.Empty(holder("web-m-1"))
			},
		},
		{
			name: "when a machine with a name with no record is renamed, the name is free on another controller",
			validateFunc: func() {
				s.admitted("m-1", s.at)

				s.Require().NoError(s.watcher.RenameAgentKey(ctx, "m-1", "web-09"))
				s.Require().NoError(join(s.other(), "m-2", "web-m-1"))

				s.Equal("m-1", holder("web-09"))
				s.Equal("m-2", holder("web-m-1"))
				s.Equal("m-2", holder("m-2"))
			},
		},
		{
			name: "when a machine is renamed to its own name two times, the name stays its own",
			validateFunc: func() {
				s.admitted("m-1", s.at)

				s.Require().NoError(s.watcher.RenameAgentKey(ctx, "m-1", "web-m-1"))
				s.Require().NoError(s.other().RenameAgentKey(ctx, "m-1", "web-m-1"))

				s.Equal("m-1", holder("web-m-1"))
			},
		},
		{
			name: "when a machine has no hostname, it holds only its machine ID",
			validateFunc: func() {
				s.Require().NoError(join(s.watcher, "m-2", ""))
				s.Equal("m-2", holder("m-2"))
				s.NotContains(s.kv.data, admission.NameKey(""))

				s.Require().NoError(s.watcher.RemoveAgentKey(ctx, "m-2"))
				s.Empty(holder("m-2"))
			},
		},
		{
			name: "when a machine is removed, its names are free for a join on another controller",
			validateFunc: func() {
				s.Require().NoError(join(s.watcher, "m-2", "web-09"))
				s.Equal("m-2", holder("web-09"))

				s.Require().NoError(s.watcher.RemoveAgentKey(ctx, "m-2"))
				s.Empty(holder("web-09"))
				s.Empty(holder("m-2"))

				s.Require().NoError(join(s.other(), "m-3", "web-09"))
				s.Equal("m-3", holder("web-09"))
			},
		},
		{
			name: "when a name has the record of a different machine, a join and a rename of it are refused",
			validateFunc: func() {
				// m-7 has the name and does not have its admitted record yet, as
				// during its join on another controller.
				s.kv.data[admission.NameKey("web-09")] = []byte("m-7")
				s.admitted("m-1", s.at)

				var held *job.HostnameHeldError
				s.Require().ErrorAs(join(s.watcher, "m-2", "web-09"), &held)
				s.Equal("m-7", held.MachineID)
				s.ErrorIs(s.watcher.RenameAgentKey(ctx, "m-1", "web-09"), job.ErrHostnameHeld)

				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-2")
				s.Empty(holder("m-2"))
				s.Equal("m-7", holder("web-09"))
			},
		},
		{
			name: "when a join fails at the write, its names are free",
			validateFunc: func() {
				s.kv.failPut = admission.AcceptedKVPrefix

				s.ErrorContains(join(s.watcher, "m-2", "web-09"), "store accepted agent m-2")

				s.Empty(holder("web-09"))
				s.Empty(holder("m-2"))
			},
		},
		{
			name: "when the context of a join ends at the write, its names are free",
			validateFunc: func() {
				ended, cancel := context.WithCancel(ctx)
				s.kv.beforePut = func(key string) {
					if key == admission.AcceptedKVPrefix+"m-2" {
						cancel()
					}
				}
				s.watcher.SetJoinTokens(tokensOf{}.mock(s.ctrl))

				_, err := s.watcher.Join(ended,
					joinRequestOf("m-2", "web-09", "osapi_jt_t1.secret", testEncryptionKey))

				s.ErrorIs(err, context.Canceled)
				s.Empty(holder("web-09"))
				s.Empty(holder("m-2"))
			},
		},
		{
			name: "when the context of a rename ends at the write, the new name is free",
			validateFunc: func() {
				s.admitted("m-1", s.at)
				ended, cancel := context.WithCancel(ctx)
				s.kv.beforePut = func(key string) {
					if key == admission.AcceptedKVPrefix+"m-1" {
						cancel()
					}
				}

				s.ErrorIs(s.watcher.RenameAgentKey(ended, "m-1", "web-09"), context.Canceled)
				s.Empty(holder("web-09"))
			},
		},
		{
			name: "when a rename fails at the write, the new name is free and the old name is its own",
			validateFunc: func() {
				s.Require().NoError(join(s.watcher, "m-2", "web-02"))
				s.kv.failPut = admission.AcceptedKVPrefix

				s.ErrorContains(
					s.watcher.RenameAgentKey(ctx, "m-2", "web-09"),
					"store accepted agent m-2",
				)

				s.Empty(holder("web-09"))
				// The rename freed the old name before the write, and the check of
				// the admitted records keeps it for m-2.
				s.ErrorIs(join(s.other(), "m-3", "web-02"), job.ErrHostnameHeld)
			},
		},
		{
			name: "when a name cannot be claimed, nothing is admitted",
			validateFunc: func() {
				s.kv.failPut = "name."

				s.ErrorContains(join(s.watcher, "m-2", "web-09"), "claim the name web-09: kv: full")

				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-2")
			},
		},
		{
			name: "when a claimed name cannot be read, nothing is admitted",
			validateFunc: func() {
				s.kv.data[admission.NameKey("web-09")] = []byte("m-2")
				s.kv.failGet = "name."

				s.ErrorContains(join(s.watcher, "m-2", "web-09"), "read the name web-09: kv: down")

				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-2")
			},
		},
		{
			name: "when the old name cannot be read, a rename is an error, and logs the name that it keeps",
			validateFunc: func() {
				var log bytes.Buffer
				w := s.otherLogger(slog.New(slog.NewTextHandler(&log, nil)))
				s.admitted("m-1", s.at)
				s.kv.failGet = "name."

				s.ErrorContains(
					w.RenameAgentKey(ctx, "m-1", "web-09"),
					"read the name web-m-1: kv: down",
				)

				s.Contains(log.String(), "name left claimed after a change that failed")
				s.Contains(log.String(), "name=web-09")
			},
		},
		{
			name: "when the record cannot be read after a change failed, the claimed names stay, and the log says so",
			validateFunc: func() {
				var log bytes.Buffer
				w := s.otherLogger(slog.New(slog.NewTextHandler(&log, nil)))
				s.admitted("m-1", s.at)
				s.kv.failPut = admission.AcceptedKVPrefix
				// The second read of the record is of the release.
				s.duringRead(admission.AcceptedKVPrefix+"m-1", 2, func() {
					s.kv.failGet = admission.AcceptedKVPrefix
				})

				s.Error(w.RenameAgentKey(ctx, "m-1", "web-09"))

				s.Contains(log.String(), "names left claimed after a change that failed")
				s.Equal("m-1", holder("web-09"))
			},
		},
		{
			name: "when an admit gives a machine a new hostname, its old name is free",
			validateFunc: func() {
				s.Require().NoError(join(s.watcher, "m-2", "web-02"))
				s.pending("m-2", "web-09")

				s.Require().NoError(s.other().Admit(ctx, "m-2", s.fp))

				s.Equal("m-2", holder("web-09"))
				s.Empty(holder("web-02"))
				s.Equal("m-2", holder("m-2"))
			},
		},
		{
			name: "when the old name of an admit cannot be read, nothing is admitted",
			validateFunc: func() {
				s.admitted("m-1", s.at)
				s.pending("m-1", "web-09")
				s.kv.failGet = "name."

				s.ErrorContains(
					s.watcher.Admit(ctx, "m-1", s.fp),
					"read the name web-m-1: kv: down",
				)

				s.Contains(s.kv.data, admission.KVPrefix()+"m-1")
			},
		},
		{
			name: "when a name cannot be freed, a removal is an error, and the machine stays",
			validateFunc: func() {
				s.Require().NoError(join(s.watcher, "m-2", "web-09"))
				s.kv.failDelete = "name."

				s.ErrorContains(
					s.watcher.RemoveAgentKey(ctx, "m-2"),
					"free the name web-09: kv: down",
				)

				s.Contains(s.kv.data, admission.AcceptedKVPrefix+"m-2")
				s.Equal("m-2", holder("web-09"))
			},
		},
		{
			name: "when the old name of a rename has the record of a different machine, it stays",
			validateFunc: func() {
				s.admitted("m-1", s.at)
				s.kv.data[admission.NameKey("web-m-1")] = []byte("m-7")

				s.Require().NoError(s.watcher.RenameAgentKey(ctx, "m-1", "web-09"))

				s.Equal("m-7", holder("web-m-1"))
				s.Equal("m-1", holder("web-09"))
			},
		},
		{
			name: "when a machine claims a name that it holds, the record gets a new revision",
			validateFunc: func() {
				s.admitted("m-1", s.at)
				s.kv.data[admission.NameKey("web-m-1")] = []byte("m-1")
				before, err := s.kv.KVGet(ctx, "enrollment", admission.NameKey("web-m-1"))
				s.Require().NoError(err)

				s.Require().NoError(s.watcher.RenameAgentKey(ctx, "m-1", "web-m-1"))

				after, err := s.kv.KVGet(ctx, "enrollment", admission.NameKey("web-m-1"))
				s.Require().NoError(err)
				s.NotEqual(before.Revision(), after.Revision())
				s.Equal("m-1", holder("web-m-1"))
			},
		},
		{
			name: "when a different machine takes a held name between the read and the write of a claim, the claim is refused",
			validateFunc: func() {
				s.kv.data[admission.NameKey("web-09")] = []byte("m-2")
				s.duringRead(admission.NameKey("web-09"), 1, func() {
					s.kv.data[admission.NameKey("web-09")] = []byte("m-7")
				})

				var held *job.HostnameHeldError
				s.Require().ErrorAs(join(s.watcher, "m-2", "web-09"), &held)

				s.Equal("m-7", held.MachineID)
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-2")
				s.Equal("m-7", holder("web-09"))
			},
		},
		{
			name: "when a name changes before it is freed, it stays with its new holder",
			validateFunc: func() {
				s.Require().NoError(join(s.watcher, "m-2", "web-09"))
				// The read of the free gets m-2, and then m-3 takes the name.
				s.kv.beforeGet = func(key string) {
					if key == admission.NameKey("web-09") {
						s.kv.beforeGet = nil
						s.kv.data[key] = []byte("m-3")
					}
				}

				s.Require().NoError(s.watcher.RemoveAgentKey(ctx, "m-2"))

				s.Equal("m-3", holder("web-09"))
				s.NotContains(s.kv.data, admission.AcceptedKVPrefix+"m-2")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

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

package server_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/bus/server/mocks"
	"github.com/osapi-io/osapi/internal/config"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
)

// state is the state bucket of the tests.
const state = "state"

type CertFollowerPublicTestSuite struct {
	suite.Suite

	// dir is the directory of the server's certificate, with nats.crt and
	// nats.key, the certificate that it serves.
	dir              string
	current, curKey  []byte
	next, nextKey    []byte
	pub              pki.PublicKey
	priv             pki.PrivateKey
	store            map[string][]byte
	putErr           error
	entries          []audit.Entry
	events           []string
	spans            *tracetest.SpanRecorder
	previousProvider func()
}

func TestCertFollowerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CertFollowerPublicTestSuite))
}

func (s *CertFollowerPublicTestSuite) SetupSubTest() {
	var err error
	s.dir = s.T().TempDir()
	s.current, s.curKey, err = config.NewSelfSigned()
	s.Require().NoError(err)
	s.next, s.nextKey, err = config.NewSelfSigned()
	s.Require().NoError(err)
	s.pub, s.priv, err = pki.GenerateKey()
	s.Require().NoError(err)
	s.write("nats.crt", s.current)
	s.write("nats.key", s.curKey)
	s.store, s.putErr, s.entries, s.events = map[string][]byte{}, nil, nil, nil
	s.spans = tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)))
	s.previousProvider = func() { otel.SetTracerProvider(previous) }
}

func (s *CertFollowerPublicTestSuite) TearDownSubTest() {
	s.previousProvider()
	server.ResetNewSelfSigned()
}

// write writes data to the file name of the directory of the certificate.
func (s *CertFollowerPublicTestSuite) write(
	name string,
	data []byte,
) {
	s.Require().NoError(os.WriteFile(filepath.Join(s.dir, name), data, 0o600))
}

// read is the file name of the directory of the certificate, or nil when
// it is not there.
func (s *CertFollowerPublicTestSuite) read(
	name string,
) []byte {
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if !errors.Is(err, fs.ErrNotExist) {
		s.Require().NoError(err)
	}

	return data
}

// record puts rec, signed with the controller's key, in the bucket.
func (s *CertFollowerPublicTestSuite) record(
	rec pki.CertRecord,
) {
	rec.Sign(s.priv)
	data, err := json.Marshal(rec)
	s.Require().NoError(err)
	s.store[pki.NATSCertStateKey] = data
}

// offer is the offer in the bucket.
func (s *CertFollowerPublicTestSuite) offer() pki.CertOffer {
	var o pki.CertOffer
	s.Require().NoError(json.Unmarshal(s.store[pki.NATSCertOfferKey], &o))

	return o
}

// follower is the follower of the server, with a bucket that s.store holds
// and an audit log that s.entries holds.
func (s *CertFollowerPublicTestSuite) follower() server.CertFollower {
	ctrl := gomock.NewController(s.T())
	kv := mocks.NewMockCertKV(ctrl)
	kv.EXPECT().KVGet(gomock.Any(), state, gomock.Any()).DoAndReturn(
		func(_ context.Context, _, key string) (jetstream.KeyValueEntry, error) {
			data, ok := s.store[key]
			if !ok {
				return nil, jetstream.ErrKeyNotFound
			}
			e := jobmocks.NewMockKeyValueEntry(ctrl)
			e.EXPECT().Value().Return(data).AnyTimes()

			return e, nil
		}).AnyTimes()
	kv.EXPECT().KVPut(gomock.Any(), state, gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _, key string, data []byte) (uint64, error) {
			if s.putErr != nil {
				return 0, s.putErr
			}
			s.store[key] = data

			return 1, nil
		}).AnyTimes()
	w := auditmocks.NewMockWriter(ctrl)
	w.EXPECT().Write(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, e audit.Entry) error {
			s.entries = append(s.entries, e)

			return nil
		}).AnyTimes()

	return server.CertFollower{
		Log:    slog.New(slog.DiscardHandler),
		KV:     kv,
		Bucket: state,
		Verify: func(data []byte, sig []byte) bool { return pki.Verified(s.pub, data, sig) },
		TLS:    config.ServerTLS{Enabled: true},
		Dir:    s.dir,
		Pending: audit.Pending{
			Dir: s.T().TempDir(), User: "nats", Log: slog.New(slog.DiscardHandler),
		},
		Audit: w,
	}
}

// nothingHolds checks that no audit entry and no span holds a key or a
// certificate.
func (s *CertFollowerPublicTestSuite) nothingHolds() {
	for _, e := range s.entries {
		data, err := json.Marshal(e)
		s.Require().NoError(err)
		s.NotContains(string(data), "BEGIN")
	}
	for _, span := range s.spans.Ended() {
		for _, a := range span.Attributes() {
			s.NotContains(a.Value.String(), "BEGIN")
		}
	}
}

// spanNames are the names of the spans that ended.
func (s *CertFollowerPublicTestSuite) spanNames() []string {
	names := make([]string, 0, len(s.spans.Ended()))
	for _, span := range s.spans.Ended() {
		names = append(names, span.Name())
	}

	return names
}

func (s *CertFollowerPublicTestSuite) TestFollow() {
	request := func() pki.CertRecord {
		return pki.CertRecord{Serial: 4, Name: "nats", Current: s.current, RequestedAt: "t"}
	}
	// switchGrace is a switch at the end of the grace period, with no next.
	switchGrace := pki.CertRecord{Serial: 6, Name: "nats", Switch: pki.SwitchGrace}
	switchTo := func(next []byte) pki.CertRecord {
		return pki.CertRecord{
			Serial: 6, Name: "nats", Current: s.current, Next: next,
			StartedAt: "t", Switch: pki.SwitchTrusted,
		}
	}

	tests := []struct {
		name string
		// setup prepares the bucket, the files and the follower.
		setup func(f *server.CertFollower)
		// wantErr is the error of the pass, which the status of nats-follow
		// has.
		wantErr      string
		validateFunc func()
	}{
		{
			name: "on a request, NATS makes the next certificate and offers it with the key that it serves",
			setup: func(f *server.CertFollower) {
				f.URL = "tls://192.0.2.10:4222"
				s.record(request())
			},
			validateFunc: func() {
				next := s.read("nats.next.crt")
				s.Require().NotEmpty(next)
				block, _ := pem.Decode(next)
				leaf, err := x509.ParseCertificate(block.Bytes)
				s.Require().NoError(err)
				s.NoError(leaf.VerifyHostname("192.0.2.10"))
				info, err := os.Stat(filepath.Join(s.dir, "nats.next.key"))
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o600), info.Mode().Perm())
				o := s.offer()
				s.Equal(uint64(4), o.Serial)
				s.Equal(next, o.Next)
				s.True(o.SignedBy(s.current))
				s.Require().Len(s.entries, 1)
				s.Equal("cert.create", s.entries[0].Action)
				s.Equal("nats", s.entries[0].User)
				s.Equal("nats", s.entries[0].Target)
				s.Contains(s.entries[0].RequestSummary, "next="+pki.CertFingerprint(next))
				s.Contains(s.spanNames(), "nats.tls_cert.next")
				s.nothingHolds()
			},
		},
		{
			name: "on a request, NATS offers the next certificate that it has again, and makes none",
			setup: func(*server.CertFollower) {
				s.write("nats.next.crt", s.next)
				s.write("nats.next.key", s.nextKey)
				s.record(request())
			},
			validateFunc: func() {
				s.Equal(s.next, s.read("nats.next.crt"))
				s.Equal(s.next, s.offer().Next)
				s.Empty(s.entries)
				s.Equal([]string{"nats.tls_cert.next"}, s.spanNames())
			},
		},
		{
			name: "when the bucket has the offer already, NATS writes it no more",
			setup: func(*server.CertFollower) {
				s.write("nats.next.crt", s.next)
				s.write("nats.next.key", s.nextKey)
				s.record(request())
				data, err := json.Marshal(pki.CertOffer{Serial: 4, Next: s.next})
				s.Require().NoError(err)
				s.store[pki.NATSCertOfferKey] = data
			},
			validateFunc: func() {
				s.Empty(s.offer().Signature)
				s.Empty(s.spanNames())
			},
		},
		{
			name: "the request of an earlier rotation makes no certificate",
			setup: func(*server.CertFollower) {
				rec := request()
				rec.Current = s.next
				s.record(rec)
			},
			validateFunc: func() {
				s.Empty(s.read("nats.next.crt"))
				s.NotContains(s.store, pki.NATSCertOfferKey)
			},
		},
		{
			name: "a request that no controller key that NATS trusts signed makes nothing",
			setup: func(*server.CertFollower) {
				_, other, err := pki.GenerateKey()
				s.Require().NoError(err)
				rec := request()
				rec.Sign(other)
				data, err := json.Marshal(rec)
				s.Require().NoError(err)
				s.store[pki.NATSCertStateKey] = data
			},
			wantErr: "is not signed by a controller key that NATS trusts",
			validateFunc: func() {
				s.Empty(s.read("nats.next.crt"))
				s.NotContains(s.store, pki.NATSCertOfferKey)
			},
		},
		{
			name: "NATS refuses a request for the cert_file of the operator",
			setup: func(f *server.CertFollower) {
				f.TLS.CertFile = filepath.Join(s.dir, "nats.crt")
				f.TLS.KeyFile = filepath.Join(s.dir, "nats.key")
				s.record(request())
			},
			validateFunc: func() {
				o := s.offer()
				s.Contains(o.Refused, "cert_file of the operator")
				s.Empty(o.Next)
				s.True(o.SignedBy(s.current))
				s.Empty(s.read("nats.next.crt"))
			},
		},
		{
			name: "on a switch, NATS serves the next certificate: the key, then the certificate",
			setup: func(*server.CertFollower) {
				s.write("nats.next.crt", s.next)
				s.write("nats.next.key", s.nextKey)
				s.record(switchTo(s.next))
			},
			validateFunc: func() {
				s.Equal(s.next, s.read("nats.crt"))
				s.Equal(s.nextKey, s.read("nats.key"))
				s.Empty(s.read("nats.next.crt"))
				s.Empty(s.read("nats.next.key"))
				s.Require().Len(s.entries, 1)
				s.Equal("cert.switch", s.entries[0].Action)
				s.Equal(fmt.Sprintf("previous=%s current=%s reason=trusted",
					pki.CertFingerprint(s.current), pki.CertFingerprint(s.next)),
					s.entries[0].RequestSummary)
				s.Contains(s.spanNames(), "nats.tls_cert.switch")
				s.nothingHolds()
			},
		},
		{
			name: "on a switch, the follower writes the event cert_rotated with the two fingerprints",
			setup: func(f *server.CertFollower) {
				f.Event = func(_ context.Context, event string, message string) {
					s.events = append(s.events, event+" "+message)
				}
				s.write("nats.next.crt", s.next)
				s.write("nats.next.key", s.nextKey)
				s.record(switchTo(s.next))
			},
			validateFunc: func() {
				s.Equal([]string{fmt.Sprintf("cert_rotated previous=%s current=%s",
					pki.CertFingerprint(s.current), pki.CertFingerprint(s.next))}, s.events)
			},
		},
		{
			name: "a switch that stopped between the renames renames the certificate",
			setup: func(*server.CertFollower) {
				s.write("nats.next.crt", s.next)
				s.write("nats.key", s.nextKey)
				s.record(switchTo(s.next))
			},
			validateFunc: func() {
				s.Equal(s.next, s.read("nats.crt"))
				s.Equal(s.nextKey, s.read("nats.key"))
			},
		},
		{
			name: "the switch of an earlier rotation during a second one renames nothing",
			setup: func(*server.CertFollower) {
				// The second rotation made next; the switch of the first
				// names another certificate.
				s.write("nats.next.crt", s.next)
				s.write("nats.next.key", s.nextKey)
				earlier, _, err := config.NewSelfSigned()
				s.Require().NoError(err)
				s.record(switchTo(earlier))
			},
			validateFunc: func() {
				s.Equal(s.current, s.read("nats.crt"))
				s.Equal(s.next, s.read("nats.next.crt"))
				s.Empty(s.entries)
			},
		},
		{
			name:  "a switch to the certificate that NATS serves is done",
			setup: func(*server.CertFollower) { s.record(switchTo(s.current)) },
			validateFunc: func() {
				s.Equal(s.current, s.read("nats.crt"))
				s.Empty(s.entries)
			},
		},
		{
			name: "a rotation in progress asks NATS for nothing",
			setup: func(*server.CertFollower) {
				s.record(pki.CertRecord{Serial: 5, Current: s.current, Next: s.next})
			},
			validateFunc: func() {
				s.NotContains(s.store, pki.NATSCertOfferKey)
				s.Empty(s.spanNames())
			},
		},
		{
			name:         "no record asks NATS for nothing",
			setup:        func(*server.CertFollower) {},
			validateFunc: func() { s.NotContains(s.store, pki.NATSCertOfferKey) },
		},
		{
			name: "a record that does not read asks NATS for nothing",
			setup: func(*server.CertFollower) {
				s.store[pki.NATSCertStateKey] = []byte("{")
			},
			wantErr:      "read the record of the rotation of the NATS certificate: ",
			validateFunc: func() { s.NotContains(s.store, pki.NATSCertOfferKey) },
		},
		{
			name: "when the bucket does not read, NATS makes nothing",
			setup: func(f *server.CertFollower) {
				s.record(request())
				f.Bucket = "other"
				ctrl := gomock.NewController(s.T())
				kv := mocks.NewMockCertKV(ctrl)
				kv.EXPECT().KVGet(gomock.Any(), "other", pki.NATSCertStateKey).
					Return(nil, errors.New("nats: timeout"))
				f.KV = kv
			},
			wantErr:      "nats: timeout",
			validateFunc: func() { s.Empty(s.read("nats.next.crt")) },
		},
		{
			name: "when NATS serves no certificate, it makes nothing",
			setup: func(*server.CertFollower) {
				s.Require().NoError(os.Remove(filepath.Join(s.dir, "nats.crt")))
				s.record(request())
			},
			wantErr:      "read the certificate that NATS serves: ",
			validateFunc: func() { s.Empty(s.read("nats.next.crt")) },
		},
		{
			name: "when the next certificate does not read, NATS makes none",
			setup: func(*server.CertFollower) {
				s.Require().NoError(os.Mkdir(filepath.Join(s.dir, "nats.next.crt"), 0o700))
				s.record(request())
			},
			wantErr:      "read the next certificate: ",
			validateFunc: func() { s.NotContains(s.store, pki.NATSCertOfferKey) },
		},
		{
			name: "when the next certificate cannot be made, NATS offers nothing",
			setup: func(*server.CertFollower) {
				server.SetNewSelfSigned(func(...string) ([]byte, []byte, error) {
					return nil, nil, errors.New("no entropy")
				})
				s.record(request())
			},
			wantErr:      "make the next certificate: no entropy",
			validateFunc: func() { s.NotContains(s.store, pki.NATSCertOfferKey) },
		},
		{
			name: "when the next key does not write, NATS offers nothing",
			setup: func(*server.CertFollower) {
				s.Require().NoError(os.MkdirAll(
					filepath.Join(s.dir, "nats.next.key", "x"), 0o700))
				s.record(request())
			},
			wantErr:      "write ",
			validateFunc: func() { s.NotContains(s.store, pki.NATSCertOfferKey) },
		},
		{
			name: "when the offer does not write, the next pass offers it again",
			setup: func(*server.CertFollower) {
				s.putErr = errors.New("nats: no responders")
				s.record(request())
			},
			wantErr: "write the offer: nats: no responders",
			validateFunc: func() {
				s.NotEmpty(s.read("nats.next.crt"))
				s.NotContains(s.store, pki.NATSCertOfferKey)
			},
		},
		{
			name: "when the key of the operator's certificate does not read, NATS refuses nothing",
			setup: func(f *server.CertFollower) {
				f.TLS.CertFile = filepath.Join(s.dir, "nats.crt")
				f.TLS.KeyFile = filepath.Join(s.dir, "no.key")
				s.record(request())
			},
			wantErr:      "read the key of the certificate that NATS serves: ",
			validateFunc: func() { s.NotContains(s.store, pki.NATSCertOfferKey) },
		},
		{
			name: "when the operator's certificate does not read, NATS refuses nothing",
			setup: func(f *server.CertFollower) {
				f.TLS.CertFile = filepath.Join(s.dir, "no.crt")
				s.record(request())
			},
			wantErr:      "read the certificate that NATS serves: ",
			validateFunc: func() { s.NotContains(s.store, pki.NATSCertOfferKey) },
		},
		{
			name: "when the operator's certificate and key are not a pair, NATS refuses nothing",
			setup: func(f *server.CertFollower) {
				s.write("other.key", s.nextKey)
				f.TLS.CertFile = filepath.Join(s.dir, "nats.crt")
				f.TLS.KeyFile = filepath.Join(s.dir, "other.key")
				s.record(request())
			},
			wantErr:      "load the certificate that NATS serves: ",
			validateFunc: func() { s.NotContains(s.store, pki.NATSCertOfferKey) },
		},
		{
			name: "when the key of the operator's certificate cannot sign a digest, NATS refuses nothing",
			setup: func(f *server.CertFollower) {
				cert, key := ed25519Pair(s.T())
				s.write("ed.crt", cert)
				s.write("ed.key", key)
				f.TLS.CertFile = filepath.Join(s.dir, "ed.crt")
				f.TLS.KeyFile = filepath.Join(s.dir, "ed.key")
				s.record(request())
			},
			wantErr:      "sign the offer: ",
			validateFunc: func() { s.NotContains(s.store, pki.NATSCertOfferKey) },
		},
		{
			name: "when NATS serves no certificate, a switch renames nothing",
			setup: func(*server.CertFollower) {
				s.Require().NoError(os.Remove(filepath.Join(s.dir, "nats.crt")))
				rec := switchGrace
				rec.Next = s.next
				s.record(rec)
			},
			wantErr:      "read the certificate that NATS serves: ",
			validateFunc: func() { s.Empty(s.read("nats.crt")) },
		},
		{
			name: "when the next certificate does not read, a switch renames nothing",
			setup: func(*server.CertFollower) {
				s.Require().NoError(os.Mkdir(filepath.Join(s.dir, "nats.next.crt"), 0o700))
				rec := switchGrace
				rec.Next = s.next
				s.record(rec)
			},
			wantErr:      "read the next certificate: ",
			validateFunc: func() { s.Equal(s.current, s.read("nats.crt")) },
		},
		{
			name: "when the key in place is not the next one, a switch renames nothing",
			setup: func(*server.CertFollower) {
				s.write("nats.next.crt", s.next)
				rec := switchGrace
				rec.Next = s.next
				s.record(rec)
			},
			wantErr:      "switch to the next certificate: ",
			validateFunc: func() { s.Equal(s.current, s.read("nats.crt")) },
		},
		{
			name: "when the key in place does not read, a switch renames nothing",
			setup: func(*server.CertFollower) {
				s.write("nats.next.crt", s.next)
				s.Require().NoError(os.Remove(filepath.Join(s.dir, "nats.key")))
				rec := switchGrace
				rec.Next = s.next
				s.record(rec)
			},
			wantErr:      "switch to the next certificate: ",
			validateFunc: func() { s.Equal(s.current, s.read("nats.crt")) },
		},
		{
			name: "when the pending audit entries do not read, a switch renames nothing",
			setup: func(f *server.CertFollower) {
				s.write("nats.next.crt", s.next)
				s.write("nats.next.key", s.nextKey)
				f.Pending.Dir = s.T().TempDir()
				s.Require().NoError(os.Mkdir(f.Pending.File(), 0o700))
				rec := switchGrace
				rec.Next = s.next
				s.record(rec)
			},
			wantErr:      "follow the rotation of the NATS certificate: ",
			validateFunc: func() { s.Equal(s.current, s.read("nats.crt")) },
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			f := s.follower()
			tc.setup(&f)

			err := f.Follow(context.Background())

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			} else {
				s.NoError(err)
			}
			tc.validateFunc()
			s.nothingHolds()
		})
	}
}

// ed25519Pair is a PEM certificate and key of an Ed25519 key.
func ed25519Pair(
	t *testing.T,
) ([]byte, []byte) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "nats.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})
}

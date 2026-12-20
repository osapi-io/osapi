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
	"cmp"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/pki"
)

// rotate sends data to ServeRotate, and returns the reply.
func (s *StorePublicTestSuite) rotate(
	data []byte,
) pki.RotateReply {
	var (
		handler natsclient.MsgHandler
		got     []byte
	)
	ready := make(chan struct{})
	s.nc.EXPECT().Respond(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ *nats.Msg, d []byte) error {
			// The reply continues the trace of the message.
			s.Equal(messageSpan.TraceID(), trace.SpanContextFromContext(ctx).TraceID())
			got = d

			return errors.New("no reply subject")
		})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- s.watcher.ServeRotate(ctx, func(_ context.Context, subject string, queue string, h natsclient.MsgHandler) (*nats.Subscription, error) {
			s.Equal("osapi.join.rotate", subject)
			s.Equal("osapi-controllers", queue)
			handler = h
			close(ready)

			return &nats.Subscription{}, nil
		})
	}()
	<-ready
	handler(
		trace.ContextWithSpanContext(ctx, messageSpan),
		&nats.Msg{Reply: "_INBOX_agent_UA1.r1", Data: data},
	)
	cancel()
	s.Require().NoError(<-done)
	var reply pki.RotateReply
	s.Require().NoError(json.Unmarshal(got, &reply))

	return reply
}

// encryptionKey is a new public P-256 key in pki.EncryptionKeyEncoding.
func encryptionKey() string {
	//nolint:errcheck // a key from crypto/rand does not fail
	k, _ := ecdh.P256().GenerateKey(rand.Reader)

	return pki.EncodeEncryptionKey(k.PublicKey())
}

func (s *StorePublicTestSuite) TestRotate() {
	oldPub, oldPriv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	newPub, newPriv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	oldEkey, newEkey := encryptionKey(), encryptionKey()
	newFP := pki.FingerprintOfKeys(newPub, newEkey)

	request := func(edit func(r *pki.RotateRequest), current, next ed25519.PrivateKey) []byte {
		r := pki.RotateRequest{
			MachineID: "m-1", PublicKey: newPub, EncryptionKey: newEkey, At: s.at.Unix(),
		}
		if edit != nil {
			edit(&r)
		}
		r.Sign(current, next)
		data, err := json.Marshal(r)
		s.Require().NoError(err)

		return data
	}
	admitted := admission.AcceptedAgent{
		MachineID: "m-1", Hostname: "web-01", PublicKey: oldPub, EncryptionKey: oldEkey,
		Fingerprint: pki.FingerprintOfKeys(oldPub, oldEkey), AcceptedAt: s.at,
		NATSUserKey: testUserKey1,
	}

	tests := []struct {
		name     string
		setup    func()
		grace    time.Duration
		data     []byte
		wantFP   string
		wantErr  string
		wantCode int
		// wantKey is the signing key that the admission holds after, nil when
		// there is no admission, and wantSuperseded the one it keeps for the
		// grace period. wantHostname is its name, or web-01 when it is empty.
		wantKey        ed25519.PublicKey
		wantSuperseded ed25519.PublicKey
		wantHostname   string
	}{
		{
			name:           "an admitted machine moves to its new keys, and keeps the old one for the grace period",
			grace:          time.Hour,
			data:           request(nil, oldPriv, newPriv),
			wantFP:         newFP,
			wantCode:       200,
			wantKey:        newPub,
			wantSuperseded: oldPub,
		},
		{
			name:     "with no grace period the old key stops at once",
			data:     request(nil, oldPriv, newPriv),
			wantFP:   newFP,
			wantCode: 200,
			wantKey:  newPub,
		},
		{
			name: "the same request again, after the admission moved, is the same answer",
			setup: func() {
				moved := admitted
				moved.PublicKey, moved.EncryptionKey, moved.Fingerprint = newPub, newEkey, newFP
				s.put(admission.AcceptedKVPrefix+"m-1", moved)
			},
			data:     request(nil, oldPriv, newPriv),
			wantFP:   newFP,
			wantCode: 200,
			wantKey:  newPub,
		},
		{
			name: "a request for the admitted keys that the new key did not sign",
			setup: func() {
				moved := admitted
				moved.PublicKey, moved.EncryptionKey, moved.Fingerprint = newPub, newEkey, newFP
				s.put(admission.AcceptedKVPrefix+"m-1", moved)
			},
			data:     request(nil, oldPriv, otherPriv),
			wantErr:  "the rotation is not signed by the new key",
			wantCode: 403,
			wantKey:  newPub,
		},
		{
			name:    "a request that is not JSON",
			data:    []byte("{"),
			wantErr: "the rotation is not JSON",
			wantKey: oldPub,
		},
		{
			name: "a request from long ago",
			data: request(func(r *pki.RotateRequest) {
				r.At = s.at.Add(-time.Hour).Unix()
			}, oldPriv, newPriv),
			wantErr:  "the time of the rotation is not now",
			wantCode: 400,
			wantKey:  oldPub,
		},
		{
			name: "a new encryption key that is not a P-256 key",
			data: request(func(r *pki.RotateRequest) {
				r.EncryptionKey = "no"
			}, oldPriv, newPriv),
			wantErr:  "the new encryption key is not a P-256 key",
			wantCode: 400,
			wantKey:  oldPub,
		},
		{
			name: "a machine that is not admitted, such as a revoked one",
			data: request(func(r *pki.RotateRequest) {
				r.MachineID = "m-x"
			}, oldPriv, newPriv),
			wantErr:  "the machine is not admitted",
			wantCode: 403,
			wantKey:  oldPub,
		},
		{
			name:     "a request that a key other than the admitted one signed",
			data:     request(nil, otherPriv, newPriv),
			wantErr:  "not signed by the admitted key and the new key",
			wantCode: 403,
			wantKey:  oldPub,
		},
		{
			name:     "a request that the new key did not sign",
			data:     request(nil, oldPriv, otherPriv),
			wantErr:  "not signed by the admitted key and the new key",
			wantCode: 403,
			wantKey:  oldPub,
		},
		{
			name: "the new record cannot be encoded",
			setup: func() {
				admission.SetMarshalFn(
					func(any) ([]byte, error) { return nil, errors.New("no json") },
				)
			},
			data:     request(nil, oldPriv, newPriv),
			wantErr:  "the controller could not rotate: marshal accepted agent m-1: no json",
			wantCode: 500,
			wantKey:  oldPub,
		},
		{
			name:     "the new record cannot be stored",
			setup:    func() { s.kv.failPut = admission.AcceptedKVPrefix },
			data:     request(nil, oldPriv, newPriv),
			wantErr:  "the controller could not rotate: store accepted agent m-1: kv: full",
			wantCode: 500,
			wantKey:  oldPub,
		},
		{
			name:     "the record cannot be read",
			setup:    func() { s.kv.failGet = admission.AcceptedKVPrefix },
			data:     request(nil, oldPriv, newPriv),
			wantErr:  "the controller could not rotate: agent key store unavailable",
			wantCode: 500,
			wantKey:  oldPub,
		},
		{
			name: "a machine that another controller revoked, with the record in this cache",
			setup: func() {
				_, err := s.watcher.LookupAgentKey(context.Background(), "m-1")
				s.Require().NoError(err)
				s.Require().NoError(s.other().Revoke(context.Background(), "m-1"))
			},
			data:     request(nil, oldPriv, newPriv),
			wantErr:  "the machine is not admitted",
			wantCode: 403,
		},
		{
			name:     "an admitted machine with a revoked record",
			setup:    func() { s.put(admission.RevokedKVPrefix()+"m-1", admission.Record{MachineID: "m-1"}) },
			data:     request(nil, oldPriv, newPriv),
			wantErr:  "the machine is not admitted",
			wantCode: 403,
			wantKey:  oldPub,
		},
		{
			name: "a machine that another controller revokes during the rotation",
			setup: func() {
				s.duringRead(admission.AcceptedKVPrefix+"m-1", 1, func() {
					s.Require().NoError(s.other().Revoke(context.Background(), "m-1"))
				})
			},
			data:     request(nil, oldPriv, newPriv),
			wantErr:  "the machine is not admitted",
			wantCode: 403,
		},
		{
			name: "a machine that another controller renames during the rotation keeps its new name",
			setup: func() {
				s.duringRead(admission.AcceptedKVPrefix+"m-1", 1, func() {
					s.Require().NoError(
						s.other().RenameAgentKey(context.Background(), "m-1", "web-02"))
				})
			},
			data:         request(nil, oldPriv, newPriv),
			wantFP:       newFP,
			wantCode:     200,
			wantKey:      newPub,
			wantHostname: "web-02",
		},
		{
			name: "a record that changes at each try",
			setup: func() {
				tries := 0
				s.kv.beforeGet = func(key string) {
					if key != admission.AcceptedKVPrefix+"m-1" {
						return
					}
					tries++
					changed := admitted
					changed.Hostname = fmt.Sprintf("web-%d", tries)
					s.put(admission.AcceptedKVPrefix+"m-1", changed)
				}
			},
			data:         request(nil, oldPriv, newPriv),
			wantErr:      "store accepted agent m-1: it changed 5 times during the write",
			wantCode:     500,
			wantKey:      oldPub,
			wantHostname: "web-5",
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.put(admission.AcceptedKVPrefix+"m-1", admitted)
			s.watcher.SetRotationGracePeriod(tt.grace)
			log := &joinLog{}
			s.watcher.SetAudit(log.writer(gomock.NewController(s.T())))
			if tt.setup != nil {
				tt.setup()
			}
			reply := s.rotate(tt.data)
			admission.ResetMarshalFn()
			s.Equal(tt.wantFP, reply.Fingerprint)
			if tt.wantErr == "" {
				s.Empty(reply.Error)
			} else {
				s.Contains(reply.Error, tt.wantErr)
			}

			data, ok := s.kv.data[admission.AcceptedKVPrefix+"m-1"]
			s.Equal(tt.wantKey != nil, ok)
			if ok {
				var after admission.AcceptedAgent
				s.Require().NoError(json.Unmarshal(data, &after))
				s.Equal(tt.wantKey, after.PublicKey)
				s.Equal(tt.wantSuperseded, after.SupersededKey)
				s.Equal(testUserKey1, after.NATSUserKey, "the rest of the admission stays")
				s.Equal(cmp.Or(tt.wantHostname, "web-01"), after.Hostname)
				if tt.wantSuperseded != nil {
					s.Equal(s.at.Add(tt.grace), after.SupersededUntil)
				}
			}

			if tt.wantCode == 0 {
				s.Empty(log.entries, "a request that is not JSON names no machine")

				return
			}
			s.Require().Len(log.entries, 1)
			e := log.entries[0]
			s.Equal(audit.ActorAgent, e.Actor)
			s.Equal("agent.key.rotate", e.Action)
			// The rotation continues the trace of its message.
			s.Equal(messageSpan.TraceID().String(), e.TraceID)
			s.Equal(tt.wantCode, e.ResponseCode)
		})
	}
}

func (s *StorePublicTestSuite) TestRotateSubscribe() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a subscription that NATS refuses",
			validateFunc: func() {
				err := s.watcher.ServeRotate(
					context.Background(),
					func(context.Context, string, string, natsclient.MsgHandler) (*nats.Subscription, error) {
						return nil, errors.New("no permission")
					},
				)
				s.ErrorContains(err, "subscribe to rotations: no permission")
			},
		},
		{
			name: "a request whose reply subject is not an inbox gets no answer",
			validateFunc: func() {
				var handler natsclient.MsgHandler
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				s.Require().NoError(s.watcher.ServeRotate(
					ctx,
					func(_ context.Context, _ string, _ string, h natsclient.MsgHandler) (*nats.Subscription, error) {
						handler = h

						return &nats.Subscription{}, nil
					},
				))
				// The mock of the connection fails on a Respond.
				s.NotPanics(
					func() { handler(ctx, &nats.Msg{Reply: "outside.subject.a", Data: []byte("{}")}) },
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

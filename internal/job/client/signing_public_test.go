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

package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/record"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// newSigner returns a generated PKISigner mock backed by a real ed25519 key
// pair. Sign delegates to the real implementation, so a signature it produces
// verifies against the public key returned alongside it.
func newSigner(
	ctrl *gomock.Controller,
) (*jobmocks.MockPKISigner, pki.PublicKey) {
	pub, priv, _ := pki.GenerateKey()

	m := jobmocks.NewMockPKISigner(ctrl)
	m.EXPECT().
		SignContext(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, data []byte) ([]byte, error) {
			return pki.Sign(priv, data), nil
		}).
		AnyTimes()
	m.EXPECT().Fingerprint().Return("SHA256:test-fingerprint").AnyTimes()
	m.EXPECT().ControllerPublicKey().Return(nil).AnyTimes()
	m.EXPECT().StoredRecordKeys().Return(nil).AnyTimes()

	return m, pub
}

// newSignerWithControllerKey is newSigner with the signer's own public key
// reported as the controller's, for paths that verify controller-signed
// messages against it.
func newSignerWithControllerKey(
	ctrl *gomock.Controller,
) (*jobmocks.MockPKISigner, pki.PublicKey) {
	pub, priv, _ := pki.GenerateKey()

	m := jobmocks.NewMockPKISigner(ctrl)
	m.EXPECT().
		SignContext(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, data []byte) ([]byte, error) {
			return pki.Sign(priv, data), nil
		}).
		AnyTimes()
	m.EXPECT().Fingerprint().Return("SHA256:test-fingerprint").AnyTimes()
	m.EXPECT().ControllerPublicKey().Return(pub).AnyTimes()
	m.EXPECT().StoredRecordKeys().Return([]pki.PublicKey{pub}).AnyTimes()

	return m, pub
}

type SigningPublicTestSuite struct {
	suite.Suite

	ctx      context.Context
	mockCtrl *gomock.Controller
	store    *jobmocks.MockAgentKeyStore
}

func (s *SigningPublicTestSuite) TearDownSubTest() {
	client.ResetSigningMarshalFn()
}

func (s *SigningPublicTestSuite) TestWrapInSignedEnvelope() {
	tests := []struct {
		name    string
		payload []byte
		setupFn func()
		// signErr is the error of a signer that does not sign.
		signErr      error
		validateFunc func([]byte, error, pki.PublicKey)
	}{
		{
			name:    "when wrapping valid payload",
			payload: []byte(`{"id":"test-job","operation":{"type":"node.hostname.get"}}`),
			validateFunc: func(result []byte, err error, pubKey pki.PublicKey) {
				s.NoError(err)

				payload := []byte(`{"id":"test-job","operation":{"type":"node.hostname.get"}}`)

				var envelope job.SignedEnvelope
				s.NoError(json.Unmarshal(result, &envelope))
				s.Equal(payload, envelope.Payload)
				s.NotEmpty(envelope.Signature)
				s.Equal("SHA256:test-fingerprint", envelope.Fingerprint)

				s.True(pki.Verified(pubKey, payload, envelope.Signature))
			},
		},
		{
			name:    "when wrapping empty payload",
			payload: []byte{},
			validateFunc: func(result []byte, err error, pubKey pki.PublicKey) {
				s.NoError(err)

				payload := []byte{}

				var envelope job.SignedEnvelope
				s.NoError(json.Unmarshal(result, &envelope))
				s.Equal(payload, envelope.Payload)
				s.NotEmpty(envelope.Signature)
				s.Equal("SHA256:test-fingerprint", envelope.Fingerprint)

				s.True(pki.Verified(pubKey, payload, envelope.Signature))
			},
		},
		{
			name:    "when the signer does not sign, it is the error and no envelope",
			payload: []byte(`{"id":"test"}`),
			signErr: errors.New("the signer does not answer"),
			validateFunc: func(result []byte, err error, _ pki.PublicKey) {
				s.ErrorContains(err, "sign the payload: the signer does not answer")
				s.Nil(result)
			},
		},
		{
			name:    "when marshal fails returns error",
			payload: []byte(`{"id":"test"}`),
			setupFn: func() {
				client.SetSigningMarshalFn(func(_ any) ([]byte, error) {
					return nil, errors.New("marshal error")
				})
			},
			validateFunc: func(_ []byte, err error, _ pki.PublicKey) {
				s.Error(err)
				s.Contains(err.Error(), "marshal signed envelope")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.setupFn != nil {
				tt.setupFn()
			}

			var signer client.PKISigner
			signer, pubKey := newSigner(gomock.NewController(s.T()))
			if tt.signErr != nil {
				failing := jobmocks.NewMockPKISigner(gomock.NewController(s.T()))
				failing.EXPECT().SignContext(gomock.Any(), gomock.Any()).Return(nil, tt.signErr)
				signer = failing
			}

			result, err := client.ExportWrapInSignedEnvelope(signer, "", tt.payload)

			tt.validateFunc(result, err, pubKey)
		})
	}
}

func (s *SigningPublicTestSuite) TestUnwrapSignedEnvelope() {
	signer, pubKey := newSigner(gomock.NewController(s.T()))
	wrapped, err := client.ExportWrapInSignedEnvelope(signer, "", []byte(`{"id":"test"}`))
	s.Require().NoError(err)
	otherPub, _, err := pki.GenerateKey()
	s.Require().NoError(err)

	tests := []struct {
		name    string
		data    []byte
		pubKey  pki.PublicKey
		want    []byte
		wantErr error
		errText string
	}{
		{
			name:   "when the envelope verifies with the key, it is the payload",
			data:   wrapped,
			pubKey: pubKey,
			want:   []byte(`{"id":"test"}`),
		},
		{
			name:    "when there is no key, it is refused",
			data:    wrapped,
			wantErr: client.ErrNoSigner,
		},
		{
			name:    "when the key is a different one, it is refused",
			data:    wrapped,
			pubKey:  otherPub,
			errText: "invalid signature",
		},
		{
			name:    "when the key is of a suite that the table does not have, it is refused",
			data:    wrapped,
			pubKey:  pki.PublicKey("short"),
			errText: "invalid signature on signed envelope: public key: unknown suite ID 115",
		},
		{
			name:    "when the key is not the size of its suite, it is refused",
			data:    wrapped,
			pubKey:  pubKey[:40],
			errText: "public key: 40 bytes, suite hybrid has 1985",
		},
		{
			name:    "when the value is plain JSON, it is refused",
			data:    []byte(`{"id":"test","operation":{"type":"node.hostname.get"}}`),
			pubKey:  pubKey,
			wantErr: client.ErrNotSigned,
		},
		{
			name:    "when the value is not JSON, it is refused",
			data:    []byte(`not json at all`),
			pubKey:  pubKey,
			wantErr: client.ErrNotSigned,
		},
		{
			name:    "when the envelope has empty fields, it is refused",
			data:    []byte(`{"payload":"","signature":"","fingerprint":""}`),
			pubKey:  pubKey,
			wantErr: client.ErrNotSigned,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			payload, err := client.ExportUnwrapSignedEnvelope(tt.data, tt.pubKey)

			switch {
			case tt.wantErr != nil:
				s.ErrorIs(err, tt.wantErr)
				s.Nil(payload)
			case tt.errText != "":
				s.ErrorContains(err, tt.errText)
				s.Nil(payload)
			default:
				s.Require().NoError(err)
				s.Equal(tt.want, payload)
			}
		})
	}
}

func (s *SigningPublicTestSuite) TestRoundTrip() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a payload that is wrapped and signed unwraps to the same payload",
			validateFunc: func() {
				signer, pubKey := newSigner(gomock.NewController(s.T()))
				originalPayload := []byte(`{"id":"round-trip-test","status":"unprocessed"}`)

				wrapped, err := client.ExportWrapInSignedEnvelope(signer, "", originalPayload)
				s.NoError(err)

				unwrapped, err := client.ExportUnwrapSignedEnvelope(wrapped, pubKey)
				s.NoError(err)
				s.Equal(originalPayload, unwrapped)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestSigningPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SigningPublicTestSuite))
}

func (s *SigningPublicTestSuite) SetupTest() {
	s.ctx = context.Background()
	s.mockCtrl = gomock.NewController(s.T())
	s.store = jobmocks.NewMockAgentKeyStore(s.mockCtrl)
}

func (s *SigningPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

// signedResponse returns a response envelope signed by signer and naming
// machineID as the sender.
func (s *SigningPublicTestSuite) signedResponse(
	signer client.PKISigner,
	machineID string,
	payload []byte,
) []byte {
	s.T().Helper()

	wrapped, err := client.ExportWrapInSignedEnvelope(signer, machineID, payload)
	s.Require().NoError(err)

	return wrapped
}

func (s *SigningPublicTestSuite) TestVerifyAgentResponse() {
	// verified is the response payload, signed by the key that the record of
	// machine-001 has.
	verified := func(payload string) func() []byte {
		return func() []byte {
			signer, pub := newSigner(s.mockCtrl)
			s.store.EXPECT().
				LookupAgentKey(gomock.Any(), "machine-001").
				Return(&client.AgentKey{
					MachineID: "machine-001",
					Hostname:  "web-01",
					PublicKey: pub,
				}, nil)

			return s.signedResponse(signer, "machine-001", []byte(payload))
		}
	}
	const answer = `{"job_id":"job-1","status":"completed","hostname":"web-01"}`
	// unread is answer signed by machine-001, whose key is never looked up.
	unread := func() []byte {
		signer, _ := newSigner(s.mockCtrl)

		return s.signedResponse(signer, "machine-001", []byte(answer))
	}
	isAnswer := func(response *job.Response, err error) {
		s.Require().NoError(err)
		s.Equal("job-1", response.JobID)
		s.Equal("machine-001", response.MachineID)
	}
	notForJob := func(response *job.Response, err error) {
		s.Require().ErrorIs(err, client.ErrResponseNotForJob)
		s.NotErrorIs(err, client.ErrResponseSignatureInvalid)
		s.Nil(response)
	}

	tests := []struct {
		name string
		// subject is the subject of the job, which is job-1.
		subject      string
		setupData    func() []byte
		setupMock    func()
		validateFunc func(*job.Response, error)
	}{
		{
			name: "accepts a response signed by the agent's stored key",
			setupData: func() []byte {
				signer, pub := newSigner(s.mockCtrl)
				s.store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "web-01",
						PublicKey: pub,
					}, nil)

				return s.signedResponse(
					signer,
					"machine-001",
					[]byte(`{"job_id":"job-1","status":"completed","hostname":"web-01"}`),
				)
			},
			validateFunc: func(response *job.Response, err error) {
				s.Require().NoError(err)
				s.Require().NotNil(response)
				s.Equal(types.AgentJobStatusCompleted, response.Status)
				s.Equal("web-01", response.Hostname)
			},
		},
		{
			name: "rejects a response signed by a key that is not the agent's",
			setupData: func() []byte {
				signer, _ := newSigner(s.mockCtrl)

				// The stored record holds a different key entirely: this is
				// the forged response the advisory describes.
				otherPub, _, err := pki.GenerateKey()
				s.Require().NoError(err)
				s.store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "web-01",
						PublicKey: otherPub,
					}, nil)

				return s.signedResponse(
					signer,
					"machine-001",
					[]byte(`{"job_id":"job-1","status":"completed","hostname":"web-01"}`),
				)
			},
			validateFunc: func(response *job.Response, err error) {
				s.Require().Error(err)
				s.Nil(response)
				s.Require().ErrorIs(err, client.ErrResponseSignatureInvalid)
			},
		},
		{
			name: "an answer shows under the record's hostname, not the one it claims",
			setupData: func() []byte {
				signer, pub := newSigner(s.mockCtrl)

				// Signature verifies, but this agent enrolled as evil-01
				// and is claiming to be web-01.
				s.store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-evil").
					Return(&client.AgentKey{
						MachineID: "machine-evil",
						Hostname:  "evil-01",
						PublicKey: pub,
					}, nil)

				return s.signedResponse(
					signer,
					"machine-evil",
					[]byte(`{"job_id":"job-1","status":"completed","hostname":"web-01"}`),
				)
			},
			validateFunc: func(response *job.Response, err error) {
				s.Require().NoError(err, "the machine's key signed it: the answer is its own")
				s.Equal("evil-01", response.Hostname, "it cannot put another host's name on it")
				s.Equal("machine-evil", response.MachineID)
			},
		},
		{
			name: "reports an agent with no stored key distinctly",
			setupData: func() []byte {
				signer, _ := newSigner(s.mockCtrl)
				s.store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(nil, client.ErrResponseKeyUnknown)

				return s.signedResponse(
					signer,
					"machine-001",
					[]byte(`{"job_id":"job-1","status":"completed","hostname":"web-01"}`),
				)
			},
			validateFunc: func(response *job.Response, err error) {
				s.Require().Error(err)
				s.Nil(response)
				s.Require().ErrorIs(err, client.ErrResponseKeyUnknown)
				s.NotErrorIs(err, client.ErrResponseSignatureInvalid)
			},
		},
		{
			name: "reports an unreadable store distinctly",
			setupData: func() []byte {
				signer, _ := newSigner(s.mockCtrl)
				s.store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(nil, client.ErrResponseStoreUnavailable)

				return s.signedResponse(
					signer,
					"machine-001",
					[]byte(`{"job_id":"job-1","status":"completed","hostname":"web-01"}`),
				)
			},
			validateFunc: func(response *job.Response, err error) {
				s.Require().Error(err)
				s.Nil(response)
				s.Require().ErrorIs(err, client.ErrResponseStoreUnavailable)
				s.NotErrorIs(err, client.ErrResponseKeyUnknown)
			},
		},
		{
			name: "rejects data that is not JSON",
			setupData: func() []byte {
				return []byte(`not json at all`)
			},
			validateFunc: func(response *job.Response, err error) {
				s.Require().Error(err)
				s.Nil(response)
				s.Require().ErrorIs(err, client.ErrResponseNotSigned)
			},
		},
		{
			name: "rejects an unsigned response",
			setupData: func() []byte {
				return []byte(`{"job_id":"job-1","status":"completed","hostname":"web-01"}`)
			},
			validateFunc: func(response *job.Response, err error) {
				s.Require().Error(err)
				s.Nil(response)
				s.Require().ErrorIs(err, client.ErrResponseNotSigned)
			},
		},
		{
			name: "rejects an envelope that names no machine",
			setupData: func() []byte {
				signer, _ := newSigner(s.mockCtrl)

				// An agent that has not been upgraded signs without
				// stamping its identity: there is nothing to look up.
				return s.signedResponse(
					signer,
					"",
					[]byte(`{"job_id":"job-1","status":"completed","hostname":"web-01"}`),
				)
			},
			validateFunc: func(response *job.Response, err error) {
				s.Require().Error(err)
				s.Nil(response)
				s.Require().ErrorIs(err, client.ErrResponseNotSigned)
			},
		},
		{
			name: "rejects a verified payload that is not a response",
			setupData: func() []byte {
				signer, pub := newSigner(s.mockCtrl)
				s.store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "web-01",
						PublicKey: pub,
					}, nil)

				return s.signedResponse(signer, "machine-001", []byte(`[1,2,3]`))
			},
			validateFunc: func(response *job.Response, err error) {
				s.Require().Error(err)
				s.Nil(response)
				s.Require().ErrorIs(err, client.ErrResponseNotSigned)
				s.Contains(err.Error(), "not a response")
			},
		},
		{
			name:         "refuses a verified response of an older job",
			subject:      "jobs.query.host.machine_001",
			setupData:    verified(`{"job_id":"job-0","status":"completed","hostname":"web-01"}`),
			validateFunc: notForJob,
		},
		{
			name:         "refuses a verified response that names no job",
			subject:      "jobs.query._all",
			setupData:    verified(`{"status":"completed","hostname":"web-01"}`),
			validateFunc: notForJob,
		},
		{
			name:         "accepts the response of the machine that the job is for",
			subject:      "osapi.jobs.modify.host.machine_001",
			setupData:    verified(answer),
			validateFunc: isAnswer,
		},
		{
			name:         "refuses a response of a machine that the job is not for, before it reads its key",
			subject:      "jobs.modify.host.machine_002",
			setupData:    unread,
			validateFunc: notForJob,
		},
		{
			// A machine ID is permanent and a hostname is not, so the name
			// of the host does not make it the target.
			name:         "refuses a machine whose hostname is the machine ID of the target",
			subject:      "jobs.modify.host.web_01",
			setupData:    unread,
			validateFunc: notForJob,
		},
		{
			name:         "accepts each machine for a broadcast",
			subject:      "jobs.modify._all",
			setupData:    verified(answer),
			validateFunc: isAnswer,
		},
		{
			name:         "accepts each machine for a job to any host",
			subject:      "jobs.query._any",
			setupData:    verified(answer),
			validateFunc: isAnswer,
		},
		{
			name:         "accepts each machine for a label, also one with the key host",
			subject:      "jobs.query.label.host.web",
			setupData:    verified(answer),
			validateFunc: isAnswer,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			data := tt.setupData()
			if tt.setupMock != nil {
				tt.setupMock()
			}

			tt.validateFunc(
				client.ExportVerifyAgentResponse(s.ctx, s.store, "job-1", tt.subject, data),
			)
		})
	}

	// Proves the window is honoured end to
	// end, and that an expired key reads as a mismatch rather than as its own
	// outcome.
	now := time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC)

	duringRotationTests := []struct {
		name         string
		until        time.Time
		validateFunc func(*job.Response, error)
	}{
		{
			name:  "a response signed with the replaced key verifies inside the window",
			until: now.Add(time.Hour),
			validateFunc: func(response *job.Response, err error) {
				s.Require().NoError(err)
				s.NotEmpty(response)
			},
		},
		{
			name:  "the same response is a mismatch once the window lapses",
			until: now.Add(-time.Second),
			validateFunc: func(response *job.Response, err error) {
				s.Require().Error(err)
				s.Nil(response)
				s.Require().ErrorIs(err, client.ErrResponseSignatureInvalid)
			},
		},
	}

	for _, tt := range duringRotationTests {
		s.Run(tt.name, func() {
			client.SetNowFn(func() time.Time { return now })
			defer client.ResetNowFn()

			// The agent still signs with the key the rotation replaced.
			oldSigner, oldPub := newSigner(s.mockCtrl)
			currentPub, _, err := pki.GenerateKey()
			s.Require().NoError(err)

			s.store.EXPECT().
				LookupAgentKey(gomock.Any(), "machine-001").
				Return(&client.AgentKey{
					MachineID:       "machine-001",
					Hostname:        "web-01",
					PublicKey:       currentPub,
					SupersededKey:   oldPub,
					SupersededUntil: tt.until,
				}, nil)

			data := s.signedResponse(
				oldSigner,
				"machine-001",
				[]byte(`{"job_id":"job-1","status":"completed","hostname":"web-01"}`),
			)

			tt.validateFunc(client.ExportVerifyAgentResponse(
				s.ctx, s.store, "job-1", "jobs.query.host.machine_001", data,
			))
		})
	}
}

// TestAcceptableKeys covers the rotation window itself: which keys a message
// may be signed with, and when the replaced one stops counting.
func (s *SigningPublicTestSuite) TestAcceptableKeys() {
	now := time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC)
	current, _, err := pki.GenerateKey()
	s.Require().NoError(err)
	old, _, err := pki.GenerateKey()
	s.Require().NoError(err)

	tests := []struct {
		name         string
		key          *client.AgentKey
		validateFunc func([]pki.PublicKey)
	}{
		{
			name: "outside a rotation only the current key counts",
			key:  &client.AgentKey{PublicKey: current},
			validateFunc: func(keys []pki.PublicKey) {
				s.Len(keys, 1)
				s.Equal(current, keys[0])
			},
		},
		{
			name: "inside the window both keys count",
			key: &client.AgentKey{
				PublicKey:       current,
				SupersededKey:   old,
				SupersededUntil: now.Add(time.Hour),
			},
			validateFunc: func(keys []pki.PublicKey) {
				s.Len(keys, 2)
				s.Equal(current, keys[0])
				s.Equal(old, keys[1])
			},
		},
		{
			name: "once the window lapses the replaced key is gone",
			key: &client.AgentKey{
				PublicKey:       current,
				SupersededKey:   old,
				SupersededUntil: now.Add(-time.Second),
			},
			validateFunc: func(keys []pki.PublicKey) {
				s.Len(keys, 1)
				s.Equal(current, keys[0])
			},
		},
		{
			name: "a removed record offers no keys",
			key:  nil,
			validateFunc: func(keys []pki.PublicKey) {
				s.Empty(keys)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(tt.key.AcceptableKeys(now))
		})
	}
}

// TestFollowRename records the new name of a host that a hostname update
// renamed, so its later answers verify; any other answer changes nothing.
func (s *SigningPublicTestSuite) TestFollowRename() {
	update := job.OperationType(job.CategoryBehavior + ".hostname.update")
	renamed, err := json.Marshal(map[string]any{"name": "db-01", "changed": true})
	s.Require().NoError(err)
	// registers is the registration of machine-001, with hostname.
	registers := func(hostname string) func(*jobmocks.MockNATSClient) {
		return func(nc *jobmocks.MockNATSClient) {
			data, err := json.Marshal(job.AgentRegistration{
				MachineID: "machine-001", Hostname: hostname,
			})
			s.Require().NoError(err)
			e := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
			e.EXPECT().Value().Return(data).AnyTimes()
			nc.EXPECT().KVGet(gomock.Any(), "registry", "agents.machine_001").Return(e, nil)
		}
	}
	completed := &job.Response{
		Status: types.AgentJobStatusCompleted, Data: renamed,
		Hostname: "web-01", MachineID: "machine-001",
	}
	tests := []struct {
		name      string
		req       *job.Request
		resp      *job.Response
		registry  func(*jobmocks.MockNATSClient)
		setupMock func(*jobmocks.MockAgentKeyStore)
		// timeline checks the event that a rename writes.
		timeline func(data []byte)
	}{
		{
			name:     "when a hostname update completes and the agent registers the new name, the record takes it",
			req:      &job.Request{Operation: update},
			resp:     completed,
			registry: registers("db-01"),
			setupMock: func(m *jobmocks.MockAgentKeyStore) {
				m.EXPECT().RenameAgentKey(gomock.Any(), "machine-001", "db-01").Return(nil)
			},
			timeline: func(data []byte) {
				r, err := record.Parse(data)
				s.Require().NoError(err)
				var ev job.TimelineEvent
				s.Require().NoError(json.Unmarshal(r.Value, &ev))
				s.Equal("hostname_changed", ev.Event)
				s.Equal(job.Actor{Kind: job.ActorUser, Name: "ops@example.com"}, ev.Actor)
			},
		},
		{
			name:     "when the agent still registers its old name, as one that pins agent.hostname, the record keeps it",
			req:      &job.Request{Operation: update},
			resp:     completed,
			registry: registers("web-01"),
		},
		{
			name:     "when the agent registers a third name, the record keeps its name",
			req:      &job.Request{Operation: update},
			resp:     completed,
			registry: registers("db-02"),
		},
		{
			name: "when the registration cannot be read, the record keeps its name",
			req:  &job.Request{Operation: update},
			resp: completed,
			registry: func(nc *jobmocks.MockNATSClient) {
				nc.EXPECT().KVGet(gomock.Any(), "registry", "agents.machine_001").
					Return(nil, errors.New("kv error"))
			},
		},
		{
			name:     "when the store refuses the rename, the answer still stands",
			req:      &job.Request{Operation: update},
			resp:     completed,
			registry: registers("db-01"),
			setupMock: func(m *jobmocks.MockAgentKeyStore) {
				m.EXPECT().RenameAgentKey(gomock.Any(), "machine-001", "db-01").
					Return(errors.New("kv error"))
			},
		},
		{
			name: "when the job is another operation, nothing changes",
			req: &job.Request{
				Operation: job.OperationType(job.CategoryBehavior + ".hostname.get"),
			},
			resp: &job.Response{Status: types.AgentJobStatusCompleted, Data: renamed},
		},
		{
			name: "when the update failed, nothing changes",
			req:  &job.Request{Operation: update},
			resp: &job.Response{Status: types.AgentJobStatusFailed, Data: renamed},
		},
		{
			name: "when the answer has no name, nothing changes",
			req:  &job.Request{Operation: update},
			resp: &job.Response{Status: types.AgentJobStatusCompleted, Data: json.RawMessage(`{}`)},
		},
		{
			name: "when the name is the one it has, nothing changes",
			req:  &job.Request{Operation: update},
			resp: &job.Response{
				Status: types.AgentJobStatusCompleted, Data: renamed, Hostname: "db-01",
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			store := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
			if tt.setupMock != nil {
				tt.setupMock(store)
			}
			// The registration is of the machine of its key, admitted with
			// the key that signs it.
			store.EXPECT().LookupAgentKey(gomock.Any(), "machine_001").Return(&client.AgentKey{
				MachineID: "machine_001", Hostname: "web-01", PublicKey: testAgentPub,
			}, nil).AnyTimes()
			nc := jobmocks.NewMockNATSClient(s.mockCtrl)
			if tt.registry != nil {
				tt.registry(nc)
			}
			if tt.timeline != nil {
				nc.EXPECT().KVPut(gomock.Any(), "state", gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
						tt.timeline(data)

						return 1, nil
					})
			}
			c, err := newTrusted(nc, &client.Options{
				Timeout: time.Second, JobsBucket: "jobs", StreamName: "JOBS",
				RegistryBucket: "registry", StateBucket: "state",
			})
			s.Require().NoError(err)
			c.SetAgentKeyStore(store)

			ctx := authtoken.WithSubject(context.Background(), "ops@example.com")
			client.ExportFollowRename(ctx, c, tt.req, tt.resp)
		})
	}
}

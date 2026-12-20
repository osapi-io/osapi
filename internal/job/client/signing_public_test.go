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
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// newSigner returns a generated PKISigner mock backed by a real ed25519 key
// pair. Sign delegates to the real implementation, so a signature it produces
// verifies against the public key returned alongside it.
func newSigner(
	ctrl *gomock.Controller,
) (*jobmocks.MockPKISigner, ed25519.PublicKey) {
	//nolint:errcheck // a key from crypto/rand does not fail
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)

	m := jobmocks.NewMockPKISigner(ctrl)
	m.EXPECT().
		Sign(gomock.Any()).
		DoAndReturn(func(data []byte) []byte {
			return ed25519.Sign(priv, data)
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
) (*jobmocks.MockPKISigner, ed25519.PublicKey) {
	//nolint:errcheck // a key from crypto/rand does not fail
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)

	m := jobmocks.NewMockPKISigner(ctrl)
	m.EXPECT().
		Sign(gomock.Any()).
		DoAndReturn(func(data []byte) []byte {
			return ed25519.Sign(priv, data)
		}).
		AnyTimes()
	m.EXPECT().Fingerprint().Return("SHA256:test-fingerprint").AnyTimes()
	m.EXPECT().ControllerPublicKey().Return(pub).AnyTimes()
	m.EXPECT().StoredRecordKeys().Return([]ed25519.PublicKey{pub}).AnyTimes()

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
		name         string
		payload      []byte
		setupFn      func()
		validateFunc func([]byte, error, ed25519.PublicKey)
	}{
		{
			name:    "when wrapping valid payload",
			payload: []byte(`{"id":"test-job","operation":{"type":"node.hostname.get"}}`),
			validateFunc: func(result []byte, err error, pubKey ed25519.PublicKey) {
				s.NoError(err)

				payload := []byte(`{"id":"test-job","operation":{"type":"node.hostname.get"}}`)

				var envelope job.SignedEnvelope
				s.NoError(json.Unmarshal(result, &envelope))
				s.Equal(payload, envelope.Payload)
				s.NotEmpty(envelope.Signature)
				s.Equal("SHA256:test-fingerprint", envelope.Fingerprint)

				s.True(ed25519.Verify(pubKey, payload, envelope.Signature))
			},
		},
		{
			name:    "when wrapping empty payload",
			payload: []byte{},
			validateFunc: func(result []byte, err error, pubKey ed25519.PublicKey) {
				s.NoError(err)

				payload := []byte{}

				var envelope job.SignedEnvelope
				s.NoError(json.Unmarshal(result, &envelope))
				s.Equal(payload, envelope.Payload)
				s.NotEmpty(envelope.Signature)
				s.Equal("SHA256:test-fingerprint", envelope.Fingerprint)

				s.True(ed25519.Verify(pubKey, payload, envelope.Signature))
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
			validateFunc: func(_ []byte, err error, _ ed25519.PublicKey) {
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

			signer, pubKey := newSigner(gomock.NewController(s.T()))

			result, err := client.ExportWrapInSignedEnvelope(signer, "", tt.payload)

			tt.validateFunc(result, err, pubKey)
		})
	}
}

func (s *SigningPublicTestSuite) TestUnwrapSignedEnvelope() {
	signer, pubKey := newSigner(gomock.NewController(s.T()))
	wrapped, err := client.ExportWrapInSignedEnvelope(signer, "", []byte(`{"id":"test"}`))
	s.Require().NoError(err)
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)

	tests := []struct {
		name    string
		data    []byte
		pubKey  ed25519.PublicKey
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
			name:    "when the key is not 32 bytes, it is refused",
			data:    wrapped,
			pubKey:  ed25519.PublicKey("short"),
			errText: "the signer's key is 5 bytes, expected 32",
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
	tests := []struct {
		name         string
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
					[]byte(`{"status":"completed","hostname":"web-01"}`),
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
				otherPub, _, err := ed25519.GenerateKey(rand.Reader)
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
					[]byte(`{"status":"completed","hostname":"web-01"}`),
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
					[]byte(`{"status":"completed","hostname":"web-01"}`),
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
					[]byte(`{"status":"completed","hostname":"web-01"}`),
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
					[]byte(`{"status":"completed","hostname":"web-01"}`),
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
				return []byte(`{"status":"completed","hostname":"web-01"}`)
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
					[]byte(`{"status":"completed","hostname":"web-01"}`),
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
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			data := tt.setupData()
			if tt.setupMock != nil {
				tt.setupMock()
			}

			tt.validateFunc(
				client.ExportVerifyAgentResponse(s.ctx, s.store, data),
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
			currentPub, _, err := ed25519.GenerateKey(rand.Reader)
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
				[]byte(`{"status":"completed","hostname":"web-01"}`),
			)

			tt.validateFunc(client.ExportVerifyAgentResponse(s.ctx, s.store, data))
		})
	}
}

// TestAcceptableKeys covers the rotation window itself: which keys a message
// may be signed with, and when the replaced one stops counting.
func (s *SigningPublicTestSuite) TestAcceptableKeys() {
	now := time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC)
	current, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	old, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)

	tests := []struct {
		name         string
		key          *client.AgentKey
		validateFunc func([]ed25519.PublicKey)
	}{
		{
			name: "outside a rotation only the current key counts",
			key:  &client.AgentKey{PublicKey: current},
			validateFunc: func(keys []ed25519.PublicKey) {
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
			validateFunc: func(keys []ed25519.PublicKey) {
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
			validateFunc: func(keys []ed25519.PublicKey) {
				s.Len(keys, 1)
				s.Equal(current, keys[0])
			},
		},
		{
			name: "a removed record offers no keys",
			key:  nil,
			validateFunc: func(keys []ed25519.PublicKey) {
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
	}{
		{
			name:     "when a hostname update completes and the agent registers the new name, the record takes it",
			req:      &job.Request{Operation: update},
			resp:     completed,
			registry: registers("db-01"),
			setupMock: func(m *jobmocks.MockAgentKeyStore) {
				m.EXPECT().RenameAgentKey(gomock.Any(), "machine-001", "db-01").Return(nil)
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
			nc := jobmocks.NewMockNATSClient(s.mockCtrl)
			if tt.registry != nil {
				tt.registry(nc)
			}
			c, err := newTrusted(nc, &client.Options{
				Timeout: time.Second, JobsBucket: "jobs", StreamName: "JOBS",
				RegistryBucket: "registry",
			})
			s.Require().NoError(err)
			c.SetAgentKeyStore(store)

			client.ExportFollowRename(context.Background(), c, tt.req, tt.resp)
		})
	}
}

// TestCheckRename: a hostname update that gives a host a name of a different
// machine, or one name to more than one host, makes no job. A job that is
// made fails here at its write, which is errMade.
func (s *SigningPublicTestSuite) TestCheckRename() {
	const update = job.OperationHostnameUpdate
	errMade := errors.New("the job is made")
	modify := func(c *client.Client, target string, op job.OperationType, data any) error {
		_, _, err := c.Modify(s.ctx, target, job.CategoryBehavior, op, data)

		return err
	}
	broadcast := func(c *client.Client, target string, op job.OperationType, data any) error {
		_, _, err := c.ModifyBroadcast(s.ctx, target, job.CategoryBehavior, op, data)

		return err
	}
	// create is how a retry makes its job.
	create := func(c *client.Client, target string, op job.OperationType, data any) error {
		_, err := c.CreateJob(s.ctx, types.JobTypeModify,
			map[string]any{"type": string(op), "data": data}, target)

		return err
	}
	rename := map[string]any{"name": "web-01"}
	web := map[string]string{"group": "web"}

	tests := []struct {
		name   string
		send   func(*client.Client, string, job.OperationType, any) error
		target string
		op     job.OperationType
		data   any
		// holder is the machine ID of the admitted machine that has web-01.
		holder string
		// agents are the registered agents, by machine ID, with their labels.
		// nil is a target that reads no registry.
		agents  map[string]map[string]string
		listErr error
		wantErr error
		want    string
	}{
		{
			name: "when no machine has the name, the job is made",
			send: modify, target: "m-1", op: update, data: rename, wantErr: errMade,
		},
		{
			name: "when the host has the name already, the job is made",
			send: modify, target: "m-1", op: update, data: rename, holder: "m-1", wantErr: errMade,
		},
		{
			name: "when a different machine has the name, the error names it",
			send: modify, target: "m-1", op: update, data: rename, holder: "m-2",
			wantErr: job.ErrHostnameHeld, want: "web-01 is a name of machine m-2",
		},
		{
			name:    "when the target is the hostname of the host, it is checked as its machine",
			send:    modify,
			target:  "app-01",
			op:      update,
			data:    rename,
			holder:  "m-1",
			wantErr: errMade,
		},
		{
			name: "when a retry renames to a held name, it is refused too",
			send: create, target: "m-1", op: update, data: rename, holder: "m-2",
			wantErr: job.ErrHostnameHeld,
		},
		{
			name:    "when a retry renames a host by its hostname, it is checked as its machine",
			send:    create,
			target:  "app-01",
			op:      update,
			data:    rename,
			holder:  "m-1",
			wantErr: errMade,
		},
		{
			name: "when _any is the one host that has the name, the job is made",
			send: modify, target: "_any", op: update, data: rename, holder: "m-1",
			agents: map[string]map[string]string{"m-1": nil}, wantErr: errMade,
		},
		{
			name: "when _any can be a host that does not have the held name, it is refused",
			send: modify, target: "_any", op: update, data: rename, holder: "m-1",
			agents:  map[string]map[string]string{"m-1": nil, "m-2": nil},
			wantErr: job.ErrHostnameHeld,
		},
		{
			name: "when _any is no host now, a held name is refused",
			send: modify, target: "_any", op: update, data: rename, holder: "m-1",
			agents: map[string]map[string]string{}, wantErr: job.ErrHostnameHeld,
		},
		{
			name: "when _all is two hosts, it is refused",
			send: broadcast, target: "_all", op: update, data: rename,
			agents:  map[string]map[string]string{"m-1": nil, "m-2": nil},
			wantErr: job.ErrInvalid, want: "target _all is 2 hosts",
		},
		{
			name: "when a label is two hosts, it is refused",
			send: broadcast, target: "group:web", op: update, data: rename,
			agents:  map[string]map[string]string{"m-1": web, "m-2": web, "m-3": nil},
			wantErr: job.ErrInvalid, want: "target group:web is 2 hosts",
		},
		{
			name: "when a label is one host, the job is made",
			send: broadcast, target: "group:web", op: update, data: rename,
			agents: map[string]map[string]string{"m-1": web, "m-2": nil}, wantErr: errMade,
		},
		{
			name: "when the agents cannot be listed, it is an error",
			send: broadcast, target: "_all", op: update, data: rename,
			agents:  map[string]map[string]string{},
			listErr: errors.New("kv down"), want: "list the agents to rename",
		},
		{
			name: "when the data is not an object, it is an error",
			send: modify, target: "m-1", op: update, data: "web-01", want: "read the new hostname",
		},
		{
			name: "when the data does not marshal, it is an error",
			send: modify, target: "m-1", op: update, data: make(chan int), want: "marshal data",
		},
		{
			name: "when the operation is not a rename, nothing is checked",
			send: broadcast, target: "_all",
			op: job.OperationType(job.CategoryBehavior + ".timezone.update"), data: rename,
			holder: "m-9", wantErr: errMade,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			store := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
			store.EXPECT().LookupAgentKey(gomock.Any(), gomock.Any()).
				Return(nil, client.ErrResponseKeyUnknown).AnyTimes()
			store.EXPECT().RefuseHeldHostname(gomock.Any(), gomock.Any(), "web-01").
				DoAndReturn(func(_ context.Context, id string, name string) error {
					if tt.holder == "" || tt.holder == id {
						return nil
					}

					return &job.HostnameHeldError{Hostname: name, MachineID: tt.holder}
				}).AnyTimes()
			nc := jobmocks.NewMockNATSClient(s.mockCtrl)
			if tt.agents != nil {
				keys := []string{}
				for id, labels := range tt.agents {
					keys = append(keys, "agents."+id)
					data, err := json.Marshal(job.AgentRegistration{
						MachineID: id, Hostname: "host-" + id, Labels: labels,
					})
					s.Require().NoError(err)
					e := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
					e.EXPECT().Value().Return(data).AnyTimes()
					nc.EXPECT().KVGet(gomock.Any(), "registry", "agents."+id).Return(e, nil)
				}
				nc.EXPECT().KVKeys(gomock.Any(), "registry").Return(keys, tt.listErr)
			}
			if errors.Is(tt.wantErr, errMade) {
				nc.EXPECT().KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(0), errMade)
			}
			c, err := newTrusted(nc, &client.Options{
				Timeout: time.Second, JobsBucket: "jobs", StreamName: "JOBS",
				RegistryBucket: "registry",
				TargetResolver: func(_ context.Context, target string) string {
					if target == "app-01" {
						return "m-1"
					}

					return target
				},
			})
			s.Require().NoError(err)
			c.SetAgentKeyStore(store)

			err = tt.send(c, tt.target, tt.op, tt.data)

			s.Require().Error(err)
			if tt.wantErr != nil {
				s.ErrorIs(err, tt.wantErr)
			}
			s.ErrorContains(err, tt.want)
		})
	}
}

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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/secret/seal"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// registrationJSON returns a minimal agent registration JSON for the given hostname.
func registrationJSON(
	hostname string,
) []byte {
	return []byte(fmt.Sprintf(
		`{"hostname":%q,"machine_id":"m-%s","registered_at":"2026-01-01T00:00:00Z"}`,
		hostname, hostname,
	))
}

// setupRegistryKV makes the registry bucket of nc return the provided
// hostnames from KVKeys and then registration data for each.
func setupRegistryKV(
	ctrl *gomock.Controller,
	nc *jobmocks.MockNATSClient,
	hostnames []string,
) {
	keys := make([]string, len(hostnames))
	for i, h := range hostnames {
		keys[i] = "agents." + job.SanitizeHostname(h)
	}

	nc.EXPECT().
		KVKeys(gomock.Any(), "registry").
		Return(keys, nil)

	for _, h := range hostnames {
		key := "agents." + job.SanitizeHostname(h)
		entry := jobmocks.NewMockKeyValueEntry(ctrl)
		entry.EXPECT().Value().Return(registrationJSON(h))
		nc.EXPECT().
			KVGet(gomock.Any(), "registry", key).
			Return(entry, nil)
	}
}

type ClientPublicTestSuite struct {
	suite.Suite

	mockCtrl       *gomock.Controller
	mockNATSClient *jobmocks.MockNATSClient
	jobsClient     *client.Client
	ctx            context.Context
	mockNC         *jobmocks.MockNATSClient
	web            pki.EncryptionKey
	db             pki.EncryptionKey
}

func (s *ClientPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNATSClient = jobmocks.NewMockNATSClient(s.mockCtrl)
	s.ctx = context.Background()

	opts := &client.Options{
		Timeout:    30 * time.Second,
		JobsBucket: "jobs",
		StreamName: "JOBS",
	}
	var err error
	s.jobsClient, err = newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)
	s.mockNC = jobmocks.NewMockNATSClient(s.mockCtrl)
	s.web, err = pki.GenerateEncryptionKey()
	s.Require().NoError(err)
	s.db, err = pki.GenerateEncryptionKey()
	s.Require().NoError(err)
}

func (s *ClientPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *ClientPublicTestSuite) TestQuery() {
	const (
		target    = "m-server1"
		category  = "node"
		operation = job.OperationType("node.hostname.get")
		subject   = "jobs.query.host.m_server1"
	)

	successResp := `{"status":"completed","hostname":"server1"}`
	failedResp := `{"status":"failed","error":"provider error","hostname":"server1"}`
	skippedResp := `{"status":"skipped","error":"unsupported","hostname":"server1"}`
	notFoundResp := `{"status":"not_found","error":"host example.com: not found","error_code":"not_found","hostname":"server1"}`

	tests := []struct {
		name      string
		data      any
		withMeter bool
		// timeout, when set, is the client's timeout, so a case that waits
		// for no answer does not wait the suite's 30 seconds.
		timeout time.Duration
		// cancelAfter, when set, ends the caller's ctx this long after the
		// call starts, before the client's timeout.
		cancelAfter  time.Duration
		setupMocks   func()
		expectedErr  string
		validateFunc func(jobID string, resp *job.Response)
	}{
		{
			name:        "when the caller's ctx ends first the error is the cancel, not a timeout",
			timeout:     5 * time.Second,
			cancelAfter: 20 * time.Millisecond,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{closeWatch: true},
				)
			},
			expectedErr: "wait for job response: context canceled",
		},
		{
			name:      "when succeeds with meter provider",
			data:      nil,
			withMeter: true,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					successResp,
					nil,
				)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				s.NotEmpty(jobID)
				s.NotNil(resp)
			},
		},
		{
			name: "when succeeds",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					successResp,
					nil,
				)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				s.NotEmpty(jobID)
				s.NotNil(resp)
				s.Equal(types.AgentJobStatusCompleted, resp.Status)
			},
		},
		{
			name: "when job failed",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					failedResp,
					nil,
				)
			},
			expectedErr: "job failed: provider error",
		},
		{
			name: "when a read finds no item it is the error not found, as for one host",
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					notFoundResp,
					nil,
				)
			},
			expectedErr: "job failed: host example.com: not found",
		},
		{
			name: "when job skipped",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					skippedResp,
					nil,
				)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				s.NotEmpty(jobID)
				s.NotNil(resp)
				s.Equal(types.AgentJobStatusSkipped, resp.Status)
				s.Equal("unsupported", resp.Error)
			},
		},
		{
			name: "when data marshal fails",
			// A channel cannot be marshaled to JSON.
			data:        make(chan int),
			setupMocks:  func() {},
			expectedErr: "marshal data",
		},
		{
			name: "when publish error",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					"",
					errors.New("kv put failed"),
				)
			},
			expectedErr: "failed to publish and wait",
		},
		{
			name: "when nats publish error",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						mockError: errors.New("nats publish failed"),
						errorMode: errorOnPublish,
					},
				)
			},
			expectedErr: "failed to publish and wait",
		},
		{
			name: "when watch error",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						mockError: errors.New("watch failed"),
						errorMode: errorOnWatch,
					},
				)
			},
			expectedErr: "failed to publish and wait",
		},
		{
			name:    "when timeout waiting for response",
			data:    nil,
			timeout: 50 * time.Millisecond,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						mockError: errors.New("timeout"),
						errorMode: errorOnTimeout,
					},
				)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				// The job is sent, and the agent can still run it: the caller
				// gets its ID to follow it.
				s.NotEmpty(jobID)
				s.Equal(&job.Response{
					JobID:     jobID,
					Hostname:  target,
					Status:    types.AgentJobStatusTimeout,
					ErrorCode: job.ErrorCodeTimeout,
					Error:     "timeout: agent did not respond",
				}, resp)
			},
		},
		{
			name: "when unmarshal error on response",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						responseData: string(envelope(testAgentPriv, "m-server1",
							[]byte("not-valid-json"))),
					},
				)
			},
			expectedErr: "payload is not a response",
		},
		{
			name: "when an answer of an older job comes first it waits for the answer of this job",
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						earlier: []string{
							`{"job_id":"job-0","status":"failed","error":"old","hostname":"server1"}`,
						},
						responseData: successResp,
					},
				)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				s.Equal(jobID, resp.JobID)
				s.Equal(types.AgentJobStatusCompleted, resp.Status)
			},
		},
		{
			name: "when a different host answers first it waits for the answer of the target",
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						earlier: []string{
							`{"status":"failed","error":"other","hostname":"server2"}`,
						},
						responseData: successResp,
					},
				)
			},
			validateFunc: func(_ string, resp *job.Response) {
				s.Equal("server1", resp.Hostname)
				s.Equal("m-server1", resp.MachineID)
				s.Equal(types.AgentJobStatusCompleted, resp.Status)
			},
		},
		{
			name: "when an answer of a different host does not verify it waits for the answer of the target",
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						earlier: []string{string(envelope(testControllerPriv, "m-server2",
							[]byte(`{"status":"failed","error":"other","hostname":"server2"}`)))},
						responseData: successResp,
					},
				)
			},
			validateFunc: func(_ string, resp *job.Response) {
				s.Equal("m-server1", resp.MachineID)
				s.Equal(types.AgentJobStatusCompleted, resp.Status)
			},
		},
		{
			name:    "when only a different host answers it is a timeout",
			timeout: 50 * time.Millisecond,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						responseData: `{"status":"completed","hostname":"server2"}`,
						readsStore:   true,
					},
				)
			},
			validateFunc: func(_ string, resp *job.Response) {
				s.Equal(target, resp.Hostname)
				s.Equal(types.AgentJobStatusTimeout, resp.Status)
			},
		},
		{
			name:    "when the watch does not give the answer that the store has it is the answer",
			timeout: 50 * time.Millisecond,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						mockError: errors.New("timeout"),
						errorMode: errorOnTimeout,
						stored:    []string{successResp},
					},
				)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				s.Equal(jobID, resp.JobID)
				s.Equal("m-server1", resp.MachineID)
				s.Equal(types.AgentJobStatusCompleted, resp.Status)
			},
		},
		{
			name:    "when the store cannot list the answers it is an error",
			timeout: 50 * time.Millisecond,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						mockError: errors.New("timeout"),
						errorMode: errorOnTimeout,
						storeErr:  errors.New("store unavailable"),
					},
				)
			},
			expectedErr: "list the stored answers of job",
		},
		{
			name:    "when the store cannot read an answer it is an error",
			timeout: 50 * time.Millisecond,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						mockError: errors.New("timeout"),
						errorMode: errorOnTimeout,
						stored:    []string{""},
						storeErr:  errors.New("read failed"),
					},
				)
			},
			expectedErr: "read the stored answer",
		},
		{
			name:    "when an answer went away after the list it is a timeout",
			timeout: 50 * time.Millisecond,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						mockError: errors.New("timeout"),
						errorMode: errorOnTimeout,
						stored:    []string{""},
						storeErr:  jetstream.ErrKeyNotFound,
					},
				)
			},
			validateFunc: func(_ string, resp *job.Response) {
				s.Equal(types.AgentJobStatusTimeout, resp.Status)
			},
		},
		{
			name:    "when the store has only the answer of a different host it is a timeout",
			timeout: 50 * time.Millisecond,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						mockError: errors.New("timeout"),
						errorMode: errorOnTimeout,
						stored:    []string{`{"status":"completed","hostname":"server2"}`},
					},
				)
			},
			validateFunc: func(_ string, resp *job.Response) {
				s.Equal(target, resp.Hostname)
				s.Equal(types.AgentJobStatusTimeout, resp.Status)
			},
		},
		{
			name:    "when an answer that the store has does not verify it is refused",
			timeout: 50 * time.Millisecond,
			setupMocks: func() {
				setupPublishAndWaitMocksWithOpts(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndWaitMockOpts{
						mockError: errors.New("timeout"),
						errorMode: errorOnTimeout,
						stored: []string{string(envelope(testControllerPriv, "m-server1",
							[]byte(successResp)))},
					},
				)
				// The refusal is the host's status event.
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Cond(func(key string) bool {
						return strings.Contains(key, ".refused.m-server1.")
					}), gomock.Any()).
					Return(uint64(1), nil)
				refusalRecorded(s.mockNATSClient)
			},
			expectedErr: "response verification failed",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.withMeter {
				s.Require().NoError(s.jobsClient.SetMeterProvider(sdkmetric.NewMeterProvider()))
			}

			tt.setupMocks()

			jobs := s.jobsClient
			if tt.timeout != 0 {
				jobs = s.newClient(tt.timeout, "")
			}
			ctx := s.ctx
			if tt.cancelAfter != 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(s.ctx)
				time.AfterFunc(tt.cancelAfter, cancel)
			}
			jobID, resp, err := jobs.Query(
				ctx,
				target,
				category,
				operation,
				tt.data,
			)

			if tt.expectedErr != "" {
				s.Error(err)
				s.Contains(err.Error(), tt.expectedErr)
				if strings.HasPrefix(tt.expectedErr, "job failed") {
					s.Equal(
						strings.HasSuffix(tt.expectedErr, "not found"),
						errors.Is(err, job.ErrNotFound),
					)
					s.NotEmpty(jobID, "a job that ran keeps its ID")
				} else {
					s.Empty(jobID)
				}
				s.Nil(resp)
			} else {
				s.NoError(err)
				if tt.validateFunc != nil {
					tt.validateFunc(jobID, resp)
				}
			}
		})
	}

	s.Run("when the watch ends before a response waits for the timeout", func() {
		c, err := newTrusted(s.mockNATSClient, &client.Options{
			Timeout:    50 * time.Millisecond,
			JobsBucket: "jobs",
			StreamName: "JOBS",
		})
		s.Require().NoError(err)

		setupPublishAndWaitMocksWithOpts(
			s.mockCtrl,
			s.mockNATSClient,
			s.mockNATSClient,
			"jobs.query.host.server1",
			&publishAndWaitMockOpts{closeWatch: true, readsStore: true},
		)

		_, resp, err := c.Query(
			s.ctx,
			"server1",
			"node",
			job.OperationType("node.hostname.get"),
			nil,
		)
		s.Require().NoError(err)
		s.Equal(types.AgentJobStatusTimeout, resp.Status)
	})

	// Covers the single-target response path
	// once the controller holds agents' keys: a response is a result only when it
	// verifies against the key stored for the agent that claims to have sent it.
	const (
		withAgentKeyStoreEnforcingTarget    = "machine-001"
		withAgentKeyStoreEnforcingCategory  = "node"
		withAgentKeyStoreEnforcingOperation = job.OperationType("node.hostname.get")
		withAgentKeyStoreEnforcingSubject   = "jobs.query.host.machine_001"
	)

	withAgentKeyStoreEnforcingTests := []struct {
		name         string
		responseData func(store *jobmocks.MockAgentKeyStore) func(jobID string) []byte
		wantErr      string
		validateFunc func(resp *job.Response)
	}{
		{
			name: "a response signed by the stored key is a result",
			responseData: func(store *jobmocks.MockAgentKeyStore) func(jobID string) []byte {
				signer, pub := newSigner(s.mockCtrl)
				store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "server1",
						PublicKey: pub,
					}, nil)

				return s.answerOf(signer, "machine-001")
			},
			validateFunc: func(resp *job.Response) {
				s.Require().NotNil(resp)
				s.Equal(types.AgentJobStatusCompleted, resp.Status)
			},
		},
		{
			name: "a forged response fails the job rather than returning data",
			responseData: func(store *jobmocks.MockAgentKeyStore) func(jobID string) []byte {
				signer, _ := newSigner(s.mockCtrl)

				// The stored record holds a different key, so the signature
				// does not verify.
				otherPub, _, err := pki.GenerateKey()
				s.Require().NoError(err)
				store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "server1",
						PublicKey: otherPub,
					}, nil)
				refusalRecorded(s.mockNATSClient)

				return s.answerOf(signer, "machine-001")
			},
			wantErr: "response verification failed",
		},
		{
			name: "an agent with no stored key is refused while enforcing",
			responseData: func(store *jobmocks.MockAgentKeyStore) func(jobID string) []byte {
				signer, _ := newSigner(s.mockCtrl)
				store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(nil, client.ErrResponseKeyUnknown)

				return s.answerOf(signer, "machine-001")
			},
			wantErr: "no stored key for responding agent",
		},
	}

	for _, tt := range withAgentKeyStoreEnforcingTests {
		s.Run(tt.name, func() {
			store := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
			answer := tt.responseData(store)

			opts := &client.Options{
				Timeout:    30 * time.Second,
				JobsBucket: "jobs",
				StreamName: "JOBS",
			}
			c, err := newTrusted(s.mockNATSClient, opts)
			s.Require().NoError(err)
			c.SetAgentKeyStore(store)

			s.mockNATSClient.EXPECT().
				KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
				Return(uint64(1), nil)
			// A refused response is recorded as the host's state of the job.
			s.mockNATSClient.EXPECT().
				KVPut(gomock.Any(), "jobs", gomock.Cond(func(k any) bool {
					return strings.HasPrefix(k.(string), "status.") &&
						strings.Contains(k.(string), ".refused.")
				}), gomock.Any()).
				Return(uint64(1), nil).
				AnyTimes()
			s.mockNATSClient.EXPECT().
				Publish(gomock.Any(), withAgentKeyStoreEnforcingSubject, gomock.Any()).
				Return(nil)

			s.expectWatch(answer)

			_, resp, err := c.Query(
				s.ctx,
				withAgentKeyStoreEnforcingTarget,
				withAgentKeyStoreEnforcingCategory,
				withAgentKeyStoreEnforcingOperation,
				nil,
			)
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)

				return
			}

			s.Require().NoError(err)
			tt.validateFunc(resp)
		})
	}

	const (
		withPKISignerTarget    = "m-server1"
		withPKISignerCategory  = "node"
		withPKISignerOperation = job.OperationType("node.hostname.get")
		withPKISignerSubject   = "jobs.query.host.m_server1"
	)

	signer, _ := newSigner(gomock.NewController(s.T()))

	withPKISignerTests := []struct {
		name         string
		setupMocks   func()
		expectedErr  string
		validateFunc func(jobID string, resp *job.Response)
	}{
		{
			name: "when PKI signs job data and unwraps response",
			setupMocks: func() {
				// KV Put should receive a signed envelope.
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ interface{}, _ string, _ string, data []byte) (uint64, error) {
						// Verify the stored data is a valid signed envelope.
						var envelope job.SignedEnvelope
						s.NoError(json.Unmarshal(data, &envelope))
						s.NotEmpty(envelope.Payload)
						s.NotEmpty(envelope.Signature)
						s.Equal("SHA256:test-fingerprint", envelope.Fingerprint)
						return uint64(1), nil
					})

				// Publish succeeds.
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), withPKISignerSubject, gomock.Any()).
					Return(nil)

				// Watch returns a response.
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return(
					[]byte(`{"status":"completed","hostname":"server1"}`),
				)
				ch := make(chan jetstream.KeyValueEntry, 1)
				ch <- mockEntry

				s.mockNATSClient.EXPECT().
					KVWatch(gomock.Any(), "jobs", gomock.Any()).
					Return(ch, nil)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				s.NotEmpty(jobID)
				s.NotNil(resp)
				s.Equal(types.AgentJobStatusCompleted, resp.Status)
			},
		},
		{
			name: "when signing marshal fails returns sign error",
			setupMocks: func() {
				client.SetSigningMarshalFn(func(_ any) ([]byte, error) {
					return nil, errors.New("marshal boom")
				})
			},
			expectedErr: "failed to sign job data",
		},
	}

	for _, tt := range withPKISignerTests {
		s.Run(tt.name, func() {
			// Create a client with PKI signer.
			opts := &client.Options{
				Timeout:    30 * time.Second,
				JobsBucket: "jobs",
				StreamName: "JOBS",
				PKISigner:  signer,
			}
			c, err := newTrusted(s.mockNATSClient, opts)
			s.Require().NoError(err)

			tt.setupMocks()

			jobID, resp, err := c.Query(
				s.ctx,
				withPKISignerTarget,
				withPKISignerCategory,
				withPKISignerOperation,
				nil,
			)

			if tt.expectedErr != "" {
				s.Error(err)
				s.Contains(err.Error(), tt.expectedErr)
				return
			}

			s.NoError(err)
			if tt.validateFunc != nil {
				tt.validateFunc(jobID, resp)
			}
		})
	}

	const (
		hostname                    = "web-01"
		machineID                   = "m-web-01"
		withTargetResolverCategory  = "node"
		withTargetResolverOperation = job.OperationType("node.hostname.get")
	)

	// The resolver translates hostname → machineID.
	resolver := func(_ context.Context, target string) string {
		if target == hostname {
			return machineID
		}
		return target
	}

	// Expect subject to use the resolved machineID, not the hostname.
	expectedSubject := "jobs.query.host.m_web_01"

	s.mockNATSClient.EXPECT().
		KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
		Return(uint64(1), nil)
	s.mockNATSClient.EXPECT().
		Publish(gomock.Any(), expectedSubject, gomock.Any()).
		Return(nil)

	mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
	mockEntry.EXPECT().Value().Return(
		[]byte(`{"status":"completed","hostname":"web-01"}`),
	)
	ch := make(chan jetstream.KeyValueEntry, 1)
	ch <- mockEntry

	s.mockNATSClient.EXPECT().
		KVWatch(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
		Return(ch, nil)

	opts := &client.Options{
		Timeout:        30 * time.Second,
		JobsBucket:     "jobs",
		StreamName:     "JOBS",
		TargetResolver: resolver,
	}
	c, err := newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)

	_, resp, err := c.Query(
		s.ctx,
		hostname,
		withTargetResolverCategory,
		withTargetResolverOperation,
		nil,
	)
	s.NoError(err)
	s.NotNil(resp)
	s.Equal(types.AgentJobStatusCompleted, resp.Status)
}

func (s *ClientPublicTestSuite) TestQueryBroadcast() {
	const (
		target    = "_all"
		category  = "node"
		operation = job.OperationType("node.hostname.get")
		subject   = "jobs.query._all"
	)

	host1Resp := `{"status":"completed","hostname":"server1"}`
	host2FailResp := `{"status":"failed","error":"provider error","hostname":"server2"}`
	// stored is the definition of the job that a case keeps.
	var stored []byte

	tests := []struct {
		name      string
		data      any
		withMeter bool
		// cancelAfter, when set, ends the caller's ctx this long after the
		// call starts, before the client's timeout.
		cancelAfter  time.Duration
		setupMocks   func() *client.Client
		expectedErr  string
		validateFunc func(jobID string, results map[string]*job.Response)
	}{
		{
			name:        "when the caller's ctx ends first the answer is the cancel, with no timeout rows",
			cancelAfter: 20 * time.Millisecond,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
				c, err := newTrusted(s.mockNATSClient, &client.Options{
					Timeout:        5 * time.Second,
					JobsBucket:     "jobs",
					StreamName:     "JOBS",
					RegistryBucket: "registry",
				})
				s.Require().NoError(err)
				setupPublishAndCollectMocks(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp},
						mockError:       errors.New("partial"),
						errorMode:       errorOnTimeoutWithPartialResponse,
					},
				)

				return c
			},
			expectedErr: "wait for broadcast responses: context canceled",
		},
		{
			name: "when two machines have the same hostname each is a row, and the collect waits for both",
			setupMocks: func() *client.Client {
				// The test key store gives the machines m-web-01 and web-01
				// the hostname web-01.
				ids := []string{"m-web-01", "web-01"}
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return([]string{"agents." + ids[0], "agents." + ids[1]}, nil)
				for _, id := range ids {
					entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
					entry.EXPECT().
						Value().
						Return([]byte(`{"hostname":"web-01","machine_id":"` + id +
							`","registered_at":"2026-01-01T00:00:00Z"}`))
					s.mockNATSClient.EXPECT().
						KVGet(gomock.Any(), "registry", "agents."+id).
						Return(entry, nil)
				}
				c := s.newClientWithRegistry()
				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{
							`{"status":"completed","hostname":"web-01"}`,
							`{"status":"completed","hostname":"web-01","machine_id":"web-01"}`,
						},
					},
				)

				return c
			},
			validateFunc: func(_ string, results map[string]*job.Response) {
				s.Len(results, 2)
				for _, id := range []string{"m-web-01", "web-01"} {
					s.Require().Contains(results, id)
					s.Equal(types.AgentJobStatusCompleted, results[id].Status)
					s.Equal("web-01", results[id].Hostname)
				}
			},
		},
		{
			name: "when the registry has two agents, the definition expects them",
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
				c := s.newClientWithRegistry()
				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp, host2FailResp},
						stored:          &stored,
					},
				)

				return c
			},
			validateFunc: func(_ string, _ map[string]*job.Response) {
				var envelope job.SignedEnvelope
				s.Require().NoError(json.Unmarshal(stored, &envelope))
				var record struct {
					Expected []string `json:"expected"`
				}
				s.Require().NoError(json.Unmarshal(envelope.Payload, &record))
				s.Equal([]string{"server1", "server2"}, record.Expected)
			},
		},
		{
			name:      "when succeeds with meter provider",
			data:      nil,
			withMeter: true,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
			},
		},
		{
			name: "when succeeds",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
				s.Contains(results, "m-server1")
				s.Equal(types.AgentJobStatusCompleted, results["m-server1"].Status)
			},
		},
		{
			name: "when data marshal fails in broadcast",
			// A channel cannot be marshaled to JSON.
			data: make(chan int),
			setupMocks: func() *client.Client {
				return s.jobsClient
			},
			expectedErr: "marshal data",
		},
		{
			name: "when job failed",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{
							`{"status":"failed","error":"provider error","hostname":"server1"}`,
						},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
				s.Equal(types.AgentJobStatusFailed, results["m-server1"].Status)
				s.Equal("provider error", results["m-server1"].Error)
			},
		},
		{
			name: "when job skipped",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{
							`{"status":"skipped","hostname":"server1"}`,
						},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
				s.Equal(types.AgentJobStatusSkipped, results["m-server1"].Status)
			},
		},
		{
			name: "when publish error",
			data: nil,
			setupMocks: func() *client.Client {
				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						mockError: errors.New("kv put failed"),
						errorMode: errorOnKVPut,
					},
				)
				return s.jobsClient
			},
			expectedErr: "failed to collect broadcast responses",
		},
		{
			name: "when partial failure",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp, host2FailResp},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 2)
				s.Contains(results, "m-server1")
				s.Equal(types.AgentJobStatusCompleted, results["m-server1"].Status)
				s.Contains(results, "m-server2")
				s.Equal(types.AgentJobStatusFailed, results["m-server2"].Status)
				s.Equal("provider error", results["m-server2"].Error)
			},
		},
		{
			name: "when ListAgents fails falls back to full timeout and collects responses",
			data: nil,
			setupMocks: func() *client.Client {
				// The registry returns an error so ListAgents fails, and the warn path runs.
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return(nil, errors.New("registry unavailable"))
				// It waits the client's whole timeout, so the timeout is short.
				c := s.newClient(50*time.Millisecond, "registry")

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
			},
		},
		{
			name: "when nats publish error in broadcast",
			data: nil,
			setupMocks: func() *client.Client {
				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						mockError: errors.New("nats publish failed"),
						errorMode: errorOnPublish,
					},
				)
				return s.jobsClient
			},
			expectedErr: "failed to collect broadcast responses",
		},
		{
			name: "when an answer of an older job comes first it waits for the answer of this job",
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
				setupPublishAndCollectMocks(
					s.mockCtrl, s.mockNATSClient, s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{responseEntries: []string{
						host1Resp,
						`{"job_id":"job-0","status":"failed","error":"old","hostname":"server2"}`,
						`{"status":"completed","hostname":"server2"}`,
					}},
				)

				return s.newClientWithRegistry()
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.Len(results, 2)
				s.Equal(types.AgentJobStatusCompleted, results["m-server1"].Status)
				s.Equal(types.AgentJobStatusCompleted, results["m-server2"].Status)
				s.Equal(jobID, results["m-server2"].JobID)
			},
		},
		{
			name: "when watch error in broadcast",
			data: nil,
			setupMocks: func() *client.Client {
				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						mockError: errors.New("watch failed"),
						errorMode: errorOnWatch,
					},
				)
				return s.jobsClient
			},
			expectedErr: "failed to collect broadcast responses",
		},
		{
			name: "when the watch ends early waits for the timeout",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
				opts := &client.Options{
					Timeout:        50 * time.Millisecond,
					JobsBucket:     "jobs",
					StreamName:     "JOBS",
					RegistryBucket: "registry",
				}
				c, err := newTrusted(s.mockNATSClient, opts)
				s.Require().NoError(err)

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp},
						closeWatch:      true,
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 2)
				s.Equal(types.AgentJobStatusTimeout, results["m-server2"].Status)
			},
		},
		{
			name: "when an unexpected host answers waits for each expected host",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
				opts := &client.Options{
					Timeout:        50 * time.Millisecond,
					JobsBucket:     "jobs",
					StreamName:     "JOBS",
					RegistryBucket: "registry",
				}
				c, err := newTrusted(s.mockNATSClient, opts)
				s.Require().NoError(err)

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{
							`{"status":"completed","hostname":"server3"}`,
							host1Resp,
						},
						closeWatch: true,
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 3)
				s.Equal(types.AgentJobStatusCompleted, results["m-server1"].Status)
				s.Equal(types.AgentJobStatusTimeout, results["m-server2"].Status)
			},
		},
		{
			name: "when broadcast response has invalid JSON skips entry then collects valid",
			data: nil,
			setupMocks: func() *client.Client {
				// Two agents in registry: expectedCount=2. Send bad JSON first,
				// then one valid response; the bad one is skipped, the valid one
				// counts as 1 of 2 and the second slot stays open until timeout.
				// Use a tiny timeout so this doesn't wait 30s.
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				opts := &client.Options{
					Timeout:        50 * time.Millisecond,
					JobsBucket:     "jobs",
					StreamName:     "JOBS",
					RegistryBucket: "registry",
				}
				c, err := newTrusted(s.mockNATSClient, opts)
				s.Require().NoError(err)

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						// bad JSON followed by valid JSON; bad is skipped,
						// valid gives us 1 response which satisfies expectedCount=1.
						responseEntries: []string{"not-valid-json", host1Resp},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				// The valid response was collected after skipping the bad one.
				s.Len(results, 1)
			},
		},
		{
			name: "when broadcast times out after partial responses returns what was collected",
			data: nil,
			setupMocks: func() *client.Client {
				// No registry so expectedCount=0 (full timeout path).
				// Send one valid response then block. Timeout fires with
				// len(responses)>0 so the non-error timeout branch executes.
				opts := &client.Options{
					Timeout:    50 * time.Millisecond,
					JobsBucket: "jobs",
					StreamName: "JOBS",
				}
				c, err := newTrusted(s.mockNATSClient, opts)
				s.Require().NoError(err)

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp},
						mockError:       errors.New("partial"),
						errorMode:       errorOnTimeoutWithPartialResponse,
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
			},
		},
		{
			name: "when broadcast response has empty hostname uses unknown",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				// server1 does not answer, so the client waits its whole
				// timeout, and the timeout is short.
				c := s.newClient(50*time.Millisecond, "registry")

				// Response has no hostname field, so it falls back to the "unknown" key.
				noHostnameResp := `{"status":"completed"}`
				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{noHostnameResp},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Equal("unknown", results["m-"].Hostname)
			},
		},
		{
			name: "when broadcast times out injects timeout entries for missing agents",
			data: nil,
			setupMocks: func() *client.Client {
				// Registry reports 2 agents but only server1 responds.
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
				opts := &client.Options{
					Timeout:        50 * time.Millisecond,
					JobsBucket:     "jobs",
					StreamName:     "JOBS",
					RegistryBucket: "registry",
				}
				c, err := newTrusted(s.mockNATSClient, opts)
				s.Require().NoError(err)

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp},
						mockError:       errors.New("partial"),
						errorMode:       errorOnTimeoutWithPartialResponse,
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 2)
				s.Contains(results, "m-server1")
				s.Equal(types.AgentJobStatusCompleted, results["m-server1"].Status)
				s.Contains(results, "m-server2")
				// An agent that never answered is a timeout, not a failure:
				// nobody knows whether the operation ran.
				s.Equal(types.AgentJobStatusTimeout, results["m-server2"].Status)
				s.Equal(job.ErrorCodeTimeout, results["m-server2"].ErrorCode)
				s.Equal("timeout: agent did not respond", results["m-server2"].Error)
			},
		},
		{
			name: "when nobody answers and no agent is expected the target is one timeout row",
			data: nil,
			setupMocks: func() *client.Client {
				opts := &client.Options{
					Timeout:    50 * time.Millisecond,
					JobsBucket: "jobs",
					StreamName: "JOBS",
				}
				c, err := newTrusted(s.mockNATSClient, opts)
				s.Require().NoError(err)

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						mockError: errors.New("timeout"),
						errorMode: errorOnTimeout,
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Equal(map[string]*job.Response{target: {
					JobID:     jobID,
					Hostname:  target,
					Status:    types.AgentJobStatusTimeout,
					ErrorCode: job.ErrorCodeTimeout,
					Error:     "timeout: agent did not respond",
				}}, results)
			},
		},
		{
			name: "when nobody answers each expected agent is a timeout row",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						mockError: errors.New("timeout"),
						errorMode: errorOnTimeout,
					},
				)

				return s.newClient(50*time.Millisecond, "registry")
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 2)
				for _, host := range []string{"server1", "server2"} {
					s.Require().Contains(results, "m-"+host)
					s.Equal(types.AgentJobStatusTimeout, results["m-"+host].Status)
					s.Equal(host, results["m-"+host].Hostname)
				}
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// The bubble has its own clock: the client's timeout and the
			// cancel of a row fire only when the client waits, thus after it
			// read each answer that the watch holds. Each channel that the
			// client waits on is made in the bubble, by setupMocks.
			synctest.Test(s.T(), func(*testing.T) {
				c := tt.setupMocks()
				if tt.withMeter {
					s.Require().NoError(c.SetMeterProvider(sdkmetric.NewMeterProvider()))
				}

				ctx := s.ctx
				if tt.cancelAfter != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithCancel(s.ctx)
					time.AfterFunc(tt.cancelAfter, cancel)
				}
				jobID, results, err := c.QueryBroadcast(
					ctx,
					target,
					category,
					operation,
					tt.data,
				)

				if tt.expectedErr != "" {
					s.Error(err)
					s.Contains(err.Error(), tt.expectedErr)
					s.Empty(jobID)
					s.Nil(results)
				} else {
					s.NoError(err)
					if tt.validateFunc != nil {
						tt.validateFunc(jobID, results)
					}
				}
			})
		})
	}
}

func (s *ClientPublicTestSuite) TestModify() {
	const (
		target    = "m-server1"
		category  = "node"
		operation = job.OperationType("node.hostname.set")
		subject   = "jobs.modify.host.m_server1"
	)

	successResp := `{"status":"completed","hostname":"server1","changed":true}`
	failedResp := `{"status":"failed","error":"permission denied","hostname":"server1"}`
	skippedResp := `{"status":"skipped","error":"unsupported","hostname":"server1"}`
	pendingResp := `{"status":"pending","hostname":"server1"}`
	migratedResp := `{"status":"completed","hostname":"server1","changed":true,` +
		`"data":{"migrations":[{"number":5,"name":"move-audit-log","module":"osapi",` +
		`"state":"ran","build":"v0.7.0"}]}}`
	var entries []audit.Entry

	tests := []struct {
		name         string
		operation    job.OperationType
		data         any
		withMeter    bool
		setupMocks   func()
		expectedErr  string
		validateFunc func(jobID string, resp *job.Response)
	}{
		{
			name:      "when succeeds with meter provider",
			data:      nil,
			withMeter: true,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					successResp,
					nil,
				)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				s.NotEmpty(jobID)
				s.NotNil(resp)
			},
		},
		{
			name: "when succeeds",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					successResp,
					nil,
				)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				s.NotEmpty(jobID)
				s.NotNil(resp)
				s.Equal(types.AgentJobStatusCompleted, resp.Status)
			},
		},
		{
			name: "when job failed",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					failedResp,
					nil,
				)
			},
			expectedErr: "job failed: permission denied",
		},
		{
			name: "when job skipped",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					skippedResp,
					nil,
				)
			},
			validateFunc: func(jobID string, resp *job.Response) {
				s.NotEmpty(jobID)
				s.NotNil(resp)
				s.Equal(types.AgentJobStatusSkipped, resp.Status)
				s.Equal("unsupported", resp.Error)
			},
		},
		{
			// The agent writes the marker of a pending change beside its
			// result: the request writes nothing more.
			name: "when the agent answers that the change is pending, the request returns it",
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					pendingResp,
					nil,
				)
			},
			validateFunc: func(_ string, resp *job.Response) {
				s.Equal(types.AgentJobStatusPending, resp.Status)
			},
		},
		{
			name:        "when data marshal fails",
			data:        make(chan int),
			setupMocks:  func() {},
			expectedErr: "marshal data",
		},
		{
			name: "when publish error",
			data: nil,
			setupMocks: func() {
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					"",
					errors.New("kv put failed"),
				)
			},
			expectedErr: "failed to publish and wait",
		},
		{
			name:      "when an install update ran a migration, the job client audits it",
			operation: job.OperationType(job.CategoryBehavior + ".install.update"),
			setupMocks: func() {
				s.jobsClient.SetAudit(auditLog(s.mockCtrl, &entries, nil))
				setupPublishAndWaitMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					migratedResp,
					nil,
				)
			},
			validateFunc: func(_ string, _ *job.Response) {
				s.Require().Len(entries, 1)
				s.Equal("install.migrate", entries[0].Action)
				s.Equal("move-audit-log", entries[0].Target)
				s.Equal("host=server1 number=5 module=osapi build=v0.7.0 changes=0",
					entries[0].RequestSummary)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			if tt.withMeter {
				s.Require().NoError(s.jobsClient.SetMeterProvider(sdkmetric.NewMeterProvider()))
			}

			tt.setupMocks()

			jobID, resp, err := s.jobsClient.Modify(
				s.ctx,
				target,
				category,
				cmp.Or(tt.operation, operation),
				tt.data,
			)

			if tt.expectedErr != "" {
				s.Error(err)
				s.Contains(err.Error(), tt.expectedErr)
				if strings.HasPrefix(tt.expectedErr, "job failed") {
					s.NotEmpty(jobID, "a job that ran keeps its ID")
				} else {
					s.Empty(jobID)
				}
				s.Nil(resp)
			} else {
				s.NoError(err)
				if tt.validateFunc != nil {
					tt.validateFunc(jobID, resp)
				}
			}
		})
	}
}

// TestPublish sends a job that a request does not wait for: the job is
// stored and announced, and nothing watches for its answer.
func (s *ClientPublicTestSuite) TestPublish() {
	tests := []struct {
		name        string
		jobType     types.JobType
		target      string
		subject     string
		data        any
		putErr      error
		publishErr  error
		expectedErr string
		// registry, when set, are the hostnames of the registry.
		registry     []string
		wantExpected []string
	}{
		{
			name:        "when the data does not marshal, nothing is sent",
			jobType:     types.JobTypeModify,
			target:      "m-server1",
			data:        make(chan int),
			expectedErr: "marshal data",
		},
		{
			name:    "when a write to one host is sent, it is not collected",
			jobType: types.JobTypeModify,
			target:  "m-server1",
			subject: "jobs.modify.host.m_server1",
		},
		{
			name:    "when a read of _all is sent, it goes to the broadcast subject",
			jobType: types.JobTypeQuery,
			target:  "_all",
			subject: "jobs.query._all",
		},
		{
			name:         "when a write to _all is sent, its definition has the agents that it expects",
			jobType:      types.JobTypeModify,
			target:       "_all",
			subject:      "jobs.modify._all",
			registry:     []string{"server1", "server2"},
			wantExpected: []string{"server1", "server2"},
		},
		{
			name:        "when the job cannot be stored, it is an error",
			jobType:     types.JobTypeModify,
			target:      "m-server1",
			putErr:      errors.New("kv put failed"),
			expectedErr: "failed to store job in KV",
		},
		{
			name:        "when the job cannot be announced, it is an error",
			jobType:     types.JobTypeQuery,
			target:      "m-server1",
			subject:     "jobs.query.host.m_server1",
			publishErr:  errors.New("publish failed"),
			expectedErr: "failed to publish notification",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var record struct {
				Expected []string `json:"expected"`
			}
			if tt.data == nil {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
						var envelope job.SignedEnvelope
						s.Require().NoError(json.Unmarshal(data, &envelope))
						s.Require().NoError(json.Unmarshal(envelope.Payload, &record))

						return uint64(1), tt.putErr
					})
			}
			if tt.data == nil && tt.putErr == nil {
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), tt.subject, gomock.Any()).
					Return(tt.publishErr)
			}
			jobs := s.jobsClient
			if tt.registry != nil {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, tt.registry)
				jobs = s.newClientWithRegistry()
			}

			jobID, err := jobs.Publish(
				s.ctx,
				tt.jobType,
				tt.target,
				"node",
				job.OperationType("node.hostname.get"),
				tt.data,
			)

			if tt.expectedErr != "" {
				s.ErrorContains(err, tt.expectedErr)
				s.Empty(jobID)

				return
			}
			s.Require().NoError(err)
			s.NotEmpty(jobID)
			s.Equal(tt.wantExpected, record.Expected)
		})
	}
}

func (s *ClientPublicTestSuite) TestModifyBroadcast() {
	const (
		target    = "_all"
		category  = "node"
		operation = job.OperationType("node.hostname.set")
		subject   = "jobs.modify._all"
	)

	host1Resp := `{"status":"completed","hostname":"server1","changed":true}`
	host2FailResp := `{"status":"failed","error":"permission denied","hostname":"server2"}`
	host1Migrated := `{"status":"completed","hostname":"server1","changed":true,` +
		`"data":{"migrations":[{"number":5,"name":"move-audit-log","module":"osapi",` +
		`"state":"ran","build":"v0.7.0"}]}}`
	var entries []audit.Entry

	tests := []struct {
		name         string
		operation    job.OperationType
		data         any
		withMeter    bool
		setupMocks   func() *client.Client
		expectedErr  string
		validateFunc func(jobID string, results map[string]*job.Response)
	}{
		{
			name:      "when succeeds with meter provider",
			data:      nil,
			withMeter: true,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
			},
		},
		{
			name: "when succeeds",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
				s.Contains(results, "m-server1")
				s.Equal(types.AgentJobStatusCompleted, results["m-server1"].Status)
			},
		},
		{
			name: "when data marshal fails in modify broadcast",
			// A channel cannot be marshaled to JSON.
			data: make(chan int),
			setupMocks: func() *client.Client {
				return s.jobsClient
			},
			expectedErr: "marshal data",
		},
		{
			name: "when job failed",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{
							`{"status":"failed","error":"permission denied","hostname":"server1"}`,
						},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
				s.Equal(types.AgentJobStatusFailed, results["m-server1"].Status)
				s.Equal("permission denied", results["m-server1"].Error)
			},
		},
		{
			name: "when job skipped",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{
							`{"status":"skipped","hostname":"server1"}`,
						},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 1)
				s.Equal(types.AgentJobStatusSkipped, results["m-server1"].Status)
			},
		},
		{
			name: "when publish error",
			data: nil,
			setupMocks: func() *client.Client {
				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						mockError: errors.New("kv put failed"),
						errorMode: errorOnKVPut,
					},
				)
				return s.jobsClient
			},
			expectedErr: "failed to collect broadcast responses",
		},
		{
			name: "when partial failure",
			data: nil,
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
				c := s.newClientWithRegistry()

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Resp, host2FailResp},
					},
				)
				return c
			},
			validateFunc: func(jobID string, results map[string]*job.Response) {
				s.NotEmpty(jobID)
				s.Len(results, 2)
				s.Contains(results, "m-server1")
				s.Equal(types.AgentJobStatusCompleted, results["m-server1"].Status)
				s.Contains(results, "m-server2")
				s.Equal(types.AgentJobStatusFailed, results["m-server2"].Status)
				s.Equal("permission denied", results["m-server2"].Error)
			},
		},
		{
			name:      "when an install update ran a migration on a host, the job client audits it",
			operation: job.OperationType(job.CategoryBehavior + ".install.update"),
			setupMocks: func() *client.Client {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})
				c := s.newClientWithRegistry()
				c.SetAudit(auditLog(s.mockCtrl, &entries, nil))

				setupPublishAndCollectMocks(
					s.mockCtrl,
					s.mockNATSClient,
					s.mockNATSClient,
					subject,
					&publishAndCollectMockOpts{
						responseEntries: []string{host1Migrated},
					},
				)
				return c
			},
			validateFunc: func(_ string, _ map[string]*job.Response) {
				s.Require().Len(entries, 1)
				s.Equal("install.migrate", entries[0].Action)
				s.Equal("move-audit-log", entries[0].Target)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := tt.setupMocks()
			if tt.withMeter {
				s.Require().NoError(c.SetMeterProvider(sdkmetric.NewMeterProvider()))
			}

			jobID, results, err := c.ModifyBroadcast(
				s.ctx,
				target,
				category,
				cmp.Or(tt.operation, operation),
				tt.data,
			)

			if tt.expectedErr != "" {
				s.Error(err)
				s.Contains(err.Error(), tt.expectedErr)
				s.Empty(jobID)
				s.Nil(results)
			} else {
				s.NoError(err)
				if tt.validateFunc != nil {
					tt.validateFunc(jobID, results)
				}
			}
		})
	}

	// Covers the broadcast path: a
	// response that does not verify is not that agent's reply, so the agent shows
	// as not having answered rather than as answered by whoever sent it.
	const (
		withAgentKeyStoreEnforcingTarget    = "_all"
		withAgentKeyStoreEnforcingCategory  = "node"
		withAgentKeyStoreEnforcingOperation = job.OperationType("node.hostname.get")
		withAgentKeyStoreEnforcingSubject   = "jobs.modify._all"
	)

	withAgentKeyStoreEnforcingTests := []struct {
		name         string
		responseData func(store *jobmocks.MockAgentKeyStore) func(jobID string) []byte
		expectedErr  string
		validateFunc func(responses map[string]*job.Response)
	}{
		{
			name: "a verified broadcast response counts as the agent's reply",
			responseData: func(store *jobmocks.MockAgentKeyStore) func(jobID string) []byte {
				signer, pub := newSigner(s.mockCtrl)
				store.EXPECT().
					LookupAgentKey(gomock.Any(), "m-server1").
					Return(&client.AgentKey{
						MachineID: "m-server1",
						Hostname:  "server1",
						PublicKey: pub,
					}, nil).
					AnyTimes()

				return s.answerOf(signer, "m-server1")
			},
			validateFunc: func(responses map[string]*job.Response) {
				s.Len(responses, 1)
				s.Equal(types.AgentJobStatusCompleted, responses["m-server1"].Status)
			},
		},
		{
			name: "a response that the admitted key did not sign is a refused row",
			responseData: func(store *jobmocks.MockAgentKeyStore) func(jobID string) []byte {
				signer, _ := newSigner(s.mockCtrl)
				otherPub, _, err := pki.GenerateKey()
				s.Require().NoError(err)
				store.EXPECT().
					LookupAgentKey(gomock.Any(), "m-server1").
					Return(&client.AgentKey{
						MachineID: "m-server1",
						Hostname:  "server1",
						PublicKey: otherPub,
					}, nil).
					AnyTimes()
				refusalRecorded(s.mockNATSClient)
				return s.answerOf(signer, "m-server1")
			},
			validateFunc: func(responses map[string]*job.Response) {
				s.Require().Contains(responses, "m-server1")
				s.Equal(types.AgentJobStatusRefused, responses["m-server1"].Status,
					"not completed, and not a timeout later")
				s.Contains(responses["m-server1"].Error, "refused the result")
			},
		},
		{
			name: "a response from an agent that claims another host's name is its own",
			responseData: func(store *jobmocks.MockAgentKeyStore) func(jobID string) []byte {
				signer, pub := newSigner(s.mockCtrl)

				// Signature verifies, but this agent enrolled as evil-01.
				store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-evil").
					Return(&client.AgentKey{
						MachineID: "machine-evil",
						Hostname:  "evil-01",
						PublicKey: pub,
					}, nil).
					AnyTimes()

				return s.answerOf(signer, "machine-evil")
			},
			validateFunc: func(responses map[string]*job.Response) {
				// It cannot answer for server1: server1 never answered, so
				// its row is a timeout.
				s.Require().Contains(responses, "m-server1")
				s.Equal(types.AgentJobStatusTimeout, responses["m-server1"].Status)
				s.Equal(
					"evil-01",
					responses["machine-evil"].Hostname,
					"its answer is under its own name",
				)
			},
		},
	}

	for _, tt := range withAgentKeyStoreEnforcingTests {
		s.Run(tt.name, func() {
			store := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
			answer := tt.responseData(store)

			// The broadcast path also lists agents to learn who is expected to
			// answer, and that now verifies each registration. Those lookups
			// are not what this test asserts, and the registry agent was never
			// accepted, so they report no stored key.
			store.EXPECT().
				LookupAgentKey(gomock.Any(), gomock.Any()).
				Return(nil, client.ErrResponseKeyUnknown).
				AnyTimes()

			setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1"})

			opts := &client.Options{
				Timeout:        1 * time.Second,
				JobsBucket:     "jobs",
				StreamName:     "JOBS",
				RegistryBucket: "registry",
			}
			c, err := newTrusted(s.mockNATSClient, opts)
			s.Require().NoError(err)
			c.SetAgentKeyStore(store)

			s.mockNATSClient.EXPECT().
				KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
				Return(uint64(1), nil)
			// A refused response is recorded as the host's state of the job.
			s.mockNATSClient.EXPECT().
				KVPut(gomock.Any(), "jobs", gomock.Cond(func(k any) bool {
					return strings.HasPrefix(k.(string), "status.") &&
						strings.Contains(k.(string), ".refused.")
				}), gomock.Any()).
				Return(uint64(1), nil).
				AnyTimes()
			s.mockNATSClient.EXPECT().
				Publish(gomock.Any(), withAgentKeyStoreEnforcingSubject, gomock.Any()).
				Return(nil)

			s.expectWatch(answer)

			_, responses, err := c.ModifyBroadcast(
				s.ctx,
				withAgentKeyStoreEnforcingTarget,
				withAgentKeyStoreEnforcingCategory,
				withAgentKeyStoreEnforcingOperation,
				nil,
			)
			if tt.expectedErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.expectedErr)

				return
			}

			s.Require().NoError(err)
			tt.validateFunc(responses)
		})
	}

	const (
		withPKISignerTarget    = "_all"
		withPKISignerCategory  = "node"
		withPKISignerOperation = job.OperationType("node.hostname.get")
		withPKISignerSubject   = "jobs.modify._all"
	)

	signer, _ := newSigner(gomock.NewController(s.T()))

	withPKISignerTests := []struct {
		name         string
		setupMocks   func()
		expectedErr  string
		validateFunc func(responses map[string]*job.Response)
	}{
		{
			name: "when PKI signing marshal fails returns error",
			setupMocks: func() {
				client.SetSigningMarshalFn(func(_ any) ([]byte, error) {
					return nil, errors.New("marshal boom")
				})

				opts := &client.Options{
					Timeout:    30 * time.Second,
					JobsBucket: "jobs",
					StreamName: "JOBS",
					PKISigner:  signer,
				}
				c, err := newTrusted(s.mockNATSClient, opts)
				s.Require().NoError(err)
				s.jobsClient = c
			},
			expectedErr: "failed to sign job data",
		},
	}

	for _, tt := range withPKISignerTests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			_, responses, err := s.jobsClient.ModifyBroadcast(
				s.ctx, withPKISignerTarget, withPKISignerCategory, withPKISignerOperation, nil,
			)

			if tt.expectedErr != "" {
				s.Error(err)
				s.Contains(err.Error(), tt.expectedErr)
				return
			}

			s.NoError(err)
			if tt.validateFunc != nil {
				tt.validateFunc(responses)
			}
		})
	}
}

// answerOf is the completed response of server1 to a job, which signer signs
// as machineID.
func (s *ClientPublicTestSuite) answerOf(
	signer client.PKISigner,
	machineID string,
) func(jobID string) []byte {
	return func(jobID string) []byte {
		wrapped, err := client.ExportWrapInSignedEnvelope(signer, machineID,
			[]byte(`{"job_id":"`+jobID+`","status":"completed","hostname":"server1"}`))
		s.Require().NoError(err)

		return wrapped
	}
}

// expectWatch expects the watch of the responses of a job, and gives it
// answer, signed for the job that the pattern names.
func (s *ClientPublicTestSuite) expectWatch(
	answer func(jobID string) []byte,
) {
	s.mockNATSClient.EXPECT().
		KVWatch(gomock.Any(), "jobs", gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ string, pattern string, _ ...jetstream.WatchOpt,
		) (<-chan jetstream.KeyValueEntry, error) {
			entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
			entry.EXPECT().Value().Return(answer(strings.Split(pattern, ".")[1]))
			ch := make(chan jetstream.KeyValueEntry, 1)
			ch <- entry

			return ch, nil
		})
}

// newClientWithRegistry creates a new client using the suite's existing mocks
// and the registry bucket.
func (s *ClientPublicTestSuite) newClientWithRegistry() *client.Client {
	return s.newClient(30*time.Second, "registry")
}

// newClient is a client with timeout, and with registry as its registry
// bucket when it is not empty.
func (s *ClientPublicTestSuite) newClient(
	timeout time.Duration,
	registry string,
) *client.Client {
	opts := &client.Options{
		Timeout:        timeout,
		JobsBucket:     "jobs",
		StreamName:     "JOBS",
		RegistryBucket: registry,
	}
	c, err := newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)

	return c
}

func (s *ClientPublicTestSuite) TearDownSubTest() {
	client.ResetSigningMarshalFn()
}

func TestClientPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ClientPublicTestSuite))
}

// publishAndWaitErrorMode controls which step of the publishAndWait flow fails.
type publishAndWaitErrorMode int

const (
	// errorOnKVPut makes kv.Put return the error.
	errorOnKVPut publishAndWaitErrorMode = iota
	// errorOnPublish makes natsClient.Publish return the error.
	errorOnPublish
	// errorOnWatch makes kv.Watch return the error.
	errorOnWatch
	// errorOnTimeout simulates a timeout by providing a channel that never sends.
	errorOnTimeout
	// errorOnTimeoutWithPartialResponse sends one valid response then blocks,
	// simulating a timeout after partial collection. Only valid for
	// publishAndCollect (broadcast) flows.
	errorOnTimeoutWithPartialResponse
)

// publishAndWaitMockOpts configures the mock behavior for publishAndWait tests.
type publishAndWaitMockOpts struct {
	// earlier are the JSON responses that the watcher returns before
	// responseData.
	earlier []string
	// responseData is the JSON response to return from the watcher entry.
	responseData string
	// mockError is the error to inject (used with errorMode).
	mockError error
	// errorMode controls which step fails when mockError is set.
	errorMode publishAndWaitErrorMode
	// closeWatch ends the watch with no response, so the client waits for
	// its timeout.
	closeWatch bool
	// readsStore is a client that reads the store at its timeout, and
	// stored are the answers that the store has then. A timeout of
	// errorOnTimeout reads it too. storeErr, when set, is the error of the
	// list of the answers when stored is empty, else of the read of each
	// empty answer of stored.
	readsStore bool
	stored     []string
	storeErr   error
}

// setupPublishAndWaitMocks configures mocks for the publishAndWait flow.
func setupPublishAndWaitMocks(
	ctrl *gomock.Controller,
	mockKV *jobmocks.MockNATSClient,
	mockNATSClient *jobmocks.MockNATSClient,
	subject string,
	responseData string,
	mockError error,
) {
	setupPublishAndWaitMocksWithOpts(ctrl, mockKV, mockNATSClient, subject, &publishAndWaitMockOpts{
		responseData: responseData,
		mockError:    mockError,
		errorMode:    errorOnKVPut,
	})
}

// publishAndCollectMockOpts configures mock behavior for publishAndCollect tests.
type publishAndCollectMockOpts struct {
	// responseEntries is a list of JSON response strings to send on the watcher.
	responseEntries []string
	// mockError is the error to inject (used with errorMode).
	mockError error
	// errorMode controls which step fails when mockError is set.
	errorMode publishAndWaitErrorMode
	// closeWatch ends the watch after the response entries.
	closeWatch bool
	// stored, when set, keeps the definition of the job.
	stored *[]byte
}

// setupPublishAndCollectMocks configures mocks for the publishAndCollect flow.
func setupPublishAndCollectMocks(
	ctrl *gomock.Controller,
	mockKV *jobmocks.MockNATSClient,
	mockNATSClient *jobmocks.MockNATSClient,
	subject string,
	opts *publishAndCollectMockOpts,
) {
	if opts.mockError != nil && opts.errorMode == errorOnKVPut {
		mockKV.EXPECT().
			KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
			Return(uint64(0), opts.mockError)
		return
	}

	// kv.Put succeeds
	mockKV.EXPECT().
		KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _, _ string, data []byte) (uint64, error) {
			if opts.stored != nil {
				*opts.stored = data
			}

			return uint64(1), nil
		})

	if opts.mockError != nil && opts.errorMode == errorOnPublish {
		mockNATSClient.EXPECT().
			Publish(gomock.Any(), subject, gomock.Any()).
			Return(opts.mockError)
		return
	}

	// natsClient.Publish succeeds
	mockNATSClient.EXPECT().
		Publish(gomock.Any(), subject, gomock.Any()).
		Return(nil)

	if opts.mockError != nil && opts.errorMode == errorOnWatch {
		mockKV.EXPECT().
			KVWatch(gomock.Any(), "jobs", gomock.Any()).
			Return(nil, opts.mockError)
		return
	}

	if opts.mockError != nil && opts.errorMode == errorOnTimeout {
		// Return a channel that never sends anything, causing timeout with 0 responses
		ch := make(chan jetstream.KeyValueEntry)

		expectResponseWatch(mockKV, ch, false)
		return
	}

	if opts.mockError != nil && opts.errorMode == errorOnTimeoutWithPartialResponse {
		// Send one valid response then block so the timeout fires with partial results.
		// The first responseEntry provides the partial response data.
		ch := make(chan jetstream.KeyValueEntry, 1)
		mockEntry := jobmocks.NewMockKeyValueEntry(ctrl)
		responseData := ""
		if len(opts.responseEntries) > 0 {
			responseData = opts.responseEntries[0]
		}
		mockEntry.EXPECT().Value().Return([]byte(responseData))
		ch <- mockEntry

		expectResponseWatch(mockKV, ch, false)
		return
	}

	// Create buffered channel with all response entries
	ch := make(chan jetstream.KeyValueEntry, len(opts.responseEntries))
	for _, data := range opts.responseEntries {
		if data == "" {
			continue
		}
		mockEntry := jobmocks.NewMockKeyValueEntry(ctrl)
		mockEntry.EXPECT().Value().Return([]byte(data))
		ch <- mockEntry
	}
	if opts.closeWatch {
		close(ch)
	}
	expectResponseWatch(mockKV, ch, opts.closeWatch)
}

// expectResponseWatch expects the watch of the responses, and gives it ch.
// Unless ch is closed, the watch ends when its ctx ends, as a watch of
// nats-client does, thus the copy of signingNATS ends with the call.
func expectResponseWatch(
	mockKV *jobmocks.MockNATSClient,
	ch chan jetstream.KeyValueEntry,
	closed bool,
) {
	mockKV.EXPECT().
		KVWatch(gomock.Any(), "jobs", gomock.Any()).
		DoAndReturn(func(
			ctx context.Context, _, _ string, _ ...jetstream.WatchOpt,
		) (<-chan jetstream.KeyValueEntry, error) {
			if !closed {
				context.AfterFunc(ctx, func() { close(ch) })
			}

			return ch, nil
		})
}

// setupPublishAndWaitMocksWithOpts configures mocks with fine-grained control.
func setupPublishAndWaitMocksWithOpts(
	ctrl *gomock.Controller,
	mockKV *jobmocks.MockNATSClient,
	mockNATSClient *jobmocks.MockNATSClient,
	subject string,
	opts *publishAndWaitMockOpts,
) {
	if opts.mockError != nil && opts.errorMode == errorOnKVPut {
		mockKV.EXPECT().
			KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
			Return(uint64(0), opts.mockError)
		return
	}

	// kv.Put succeeds
	mockKV.EXPECT().
		KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
		Return(uint64(1), nil)

	if opts.mockError != nil && opts.errorMode == errorOnPublish {
		mockNATSClient.EXPECT().
			Publish(gomock.Any(), subject, gomock.Any()).
			Return(opts.mockError)
		return
	}

	// natsClient.Publish succeeds
	mockNATSClient.EXPECT().
		Publish(gomock.Any(), subject, gomock.Any()).
		Return(nil)

	if opts.mockError != nil && opts.errorMode == errorOnWatch {
		mockKV.EXPECT().
			KVWatch(gomock.Any(), "jobs", gomock.Any()).
			Return(nil, opts.mockError)
		return
	}

	if opts.mockError != nil && opts.errorMode == errorOnTimeout {
		// Return a channel that never sends anything, causing timeout
		ch := make(chan jetstream.KeyValueEntry)

		mockKV.EXPECT().
			KVWatch(gomock.Any(), "jobs", gomock.Any()).
			Return(ch, nil)
		expectStored(ctrl, mockKV, opts.stored, opts.storeErr)
		return
	}

	if opts.closeWatch {
		ch := make(chan jetstream.KeyValueEntry)
		close(ch)

		mockKV.EXPECT().
			KVWatch(gomock.Any(), "jobs", gomock.Any()).
			Return(ch, nil)
		if opts.readsStore {
			expectStored(ctrl, mockKV, opts.stored, opts.storeErr)
		}
		return
	}

	// Create a mock entry for each response
	responses := append(slices.Clone(opts.earlier), opts.responseData)
	ch := make(chan jetstream.KeyValueEntry, len(responses))
	for _, data := range responses {
		mockEntry := jobmocks.NewMockKeyValueEntry(ctrl)
		mockEntry.EXPECT().Value().Return([]byte(data))
		ch <- mockEntry
	}

	mockKV.EXPECT().
		KVWatch(gomock.Any(), "jobs", gomock.Any()).
		Return(ch, nil)
	if opts.readsStore {
		expectStored(ctrl, mockKV, opts.stored, opts.storeErr)
	}
}

// expectStored expects the read of the store at the timeout of a client: the
// keys of the answers of the job, and each answer of stored. storeErr is the
// error of the list when stored is empty, else of each empty answer.
func expectStored(
	ctrl *gomock.Controller,
	mockKV *jobmocks.MockNATSClient,
	stored []string,
	storeErr error,
) {
	if len(stored) == 0 {
		if storeErr == nil {
			storeErr = jetstream.ErrNoKeysFound
		}
		mockKV.EXPECT().
			KVKeys(gomock.Any(), "jobs", gomock.Any()).
			Return(nil, storeErr)

		return
	}
	mockKV.EXPECT().
		KVKeys(gomock.Any(), "jobs", gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, filters ...string) ([]string, error) {
			prefix := strings.TrimSuffix(filters[0], ">")
			keys := make([]string, 0, len(stored))
			for i := range stored {
				keys = append(keys, prefix+"server1."+strconv.Itoa(i))
			}

			return keys, nil
		})
	for i, data := range stored {
		get := mockKV.EXPECT().
			KVGet(gomock.Any(), "jobs", gomock.Cond(func(key string) bool {
				return strings.HasSuffix(key, ".server1."+strconv.Itoa(i))
			}))
		// An empty answer is one that the store cannot read.
		if data == "" {
			get.Return(nil, storeErr)

			continue
		}
		entry := jobmocks.NewMockKeyValueEntry(ctrl)
		entry.EXPECT().Value().Return([]byte(data))
		get.Return(entry, nil)
	}
}

// TestRefused holds that a refusal is the host's row also when its status
// event cannot be stored, and that an error that is not a refusal is none.
// refusalRecorded expects the marker of the first refusal of a machine, which
// a different controller made first.
func refusalRecorded(
	m *jobmocks.MockNATSClient,
) {
	m.EXPECT().
		KVCreate(gomock.Any(), gomock.Any(), gomock.Cond(func(key string) bool {
			return strings.HasPrefix(key, "refused.")
		}), gomock.Any()).
		Return(uint64(0), jetstream.ErrKeyExists)
}

func (s *ClientPublicTestSuite) TestRefused() {
	// refusal is a result of m with the admitted key of fingerprint fp.
	refusal := func(m string, fp string) *client.RefusedError {
		return &client.RefusedError{MachineID: m, Hostname: "web-01", Fingerprint: "SHA256:" + fp}
	}
	// cause is the refusal of the row that checks its error.
	cause := refusal("m-1", "aa")
	// marker expects the create of the marker of the first refusal of key.
	marker := func(key string, err error) any {
		return s.mockNATSClient.EXPECT().
			KVCreate(gomock.Any(), "reconcile", key, []byte("web-01")).
			Return(uint64(1), err)
	}
	// timeline expects the refused event on the timeline of machine m.
	timeline := func(m string, err error) {
		s.mockNATSClient.EXPECT().
			KVPut(gomock.Any(), "state", gomock.Cond(func(k any) bool {
				return strings.HasPrefix(k.(string), "timeline."+m+".refused.")
			}), gomock.Any()).
			Return(uint64(1), err)
	}

	tests := []struct {
		name string
		// refusals are the errors of the verify of each result, in order.
		refusals   []error
		setupMocks func()
		auditErr   error
		// validateFunc gets the rows and whether each is a refusal, and the
		// audit entries that the refusals wrote.
		validateFunc func(rows []*job.Response, oks []bool, entries []audit.Entry)
	}{
		{
			name: "a status event that cannot be stored still refuses the row, and the row " +
				"and the error name the cause",
			refusals: []error{cause},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(0), errors.New("nats: timeout"))
				marker("refused.m-1.aa", jetstream.ErrKeyExists)
			},
			validateFunc: func(rows []*job.Response, oks []bool, entries []audit.Entry) {
				s.Equal([]bool{true}, oks)
				s.Equal(types.AgentJobStatusRefused, rows[0].Status)
				s.Equal("web-01", rows[0].Hostname)
				s.Contains(rows[0].Error, "not the key that the controller admitted for web-01")
				s.ErrorIs(cause, client.ErrResponseSignatureInvalid)
				s.EqualError(cause, client.ErrResponseSignatureInvalid.Error()+": machine m-1")
				s.Empty(entries)
			},
		},
		{
			name: "the first refusal of a machine and its key is on its timeline and in " +
				"the audit log, once",
			refusals: []error{
				refusal("m-1", "aa"), refusal("m-1", "aa"), refusal("m-2", "bb"),
			},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).Times(3)
				gomock.InOrder(
					marker("refused.m-1.aa", nil),
					marker("refused.m-1.aa", jetstream.ErrKeyExists),
				)
				marker("refused.m-2.bb", nil)
				timeline("m-1", nil)
				// A timeline that cannot be written still leaves the audit
				// entry, and deletes the marker, so the next refusal of m-2
				// writes the event.
				timeline("m-2", errors.New("nats: timeout"))
				s.mockNATSClient.EXPECT().KVDelete(gomock.Any(), "reconcile", "refused.m-2.bb").
					Return(nil)
			},
			validateFunc: func(_ []*job.Response, oks []bool, entries []audit.Entry) {
				s.NotContains(oks, false)
				s.Require().Len(entries, 2)
				s.Equal(audit.ActorSystem, entries[0].Actor)
				s.Equal("agent.refuse", entries[0].Action)
				s.Equal("m-1", entries[0].Target)
				s.Contains(entries[0].RequestSummary, "not the key that the controller admitted")
				s.Equal("m-2", entries[1].Target)
			},
		},
		{
			name: "a machine with a new admitted key has a new first refusal",
			refusals: []error{
				refusal("m-1", "aa"), refusal("m-1", "cc"),
			},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).Times(2)
				marker("refused.m-1.aa", nil)
				marker("refused.m-1.cc", nil)
				timeline("m-1", nil)
				timeline("m-1", nil)
			},
			validateFunc: func(_ []*job.Response, oks []bool, entries []audit.Entry) {
				s.NotContains(oks, false)
				s.Len(entries, 2)
			},
		},
		{
			name:     "a marker that cannot be written records nothing, so the next refusal tries again",
			refusals: []error{refusal("m-1", "aa"), refusal("m-1", "aa")},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).Times(2)
				gomock.InOrder(
					marker("refused.m-1.aa", errors.New("nats: timeout")),
					marker("refused.m-1.aa", nil),
				)
				timeline("m-1", nil)
			},
			validateFunc: func(_ []*job.Response, oks []bool, entries []audit.Entry) {
				s.NotContains(oks, false)
				s.Len(entries, 1)
			},
		},
		{
			name: "an audit entry that cannot be written deletes the marker, so the next " +
				"refusal writes it again",
			refusals: []error{refusal("m-1", "aa"), refusal("m-1", "aa")},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).Times(2)
				marker("refused.m-1.aa", nil)
				marker("refused.m-1.aa", nil)
				timeline("m-1", nil)
				timeline("m-1", nil)
				// The second delete fails too: the log has it.
				gomock.InOrder(
					s.mockNATSClient.EXPECT().
						KVDelete(gomock.Any(), "reconcile", "refused.m-1.aa").Return(nil),
					s.mockNATSClient.EXPECT().
						KVDelete(gomock.Any(), "reconcile", "refused.m-1.aa").
						Return(errors.New("nats: timeout")),
				)
			},
			auditErr: errors.New("stream down"),
			validateFunc: func(_ []*job.Response, oks []bool, entries []audit.Entry) {
				s.NotContains(oks, false)
				s.Len(entries, 2)
			},
		},
		{
			name:     "an error that is not a refusal is no row",
			refusals: []error{client.ErrResponseNotSigned},
			validateFunc: func(rows []*job.Response, oks []bool, entries []audit.Entry) {
				s.Equal([]bool{false}, oks)
				s.Nil(rows[0])
				s.Empty(entries)
			},
		},
		{
			name:     "a refusal that has no admitted hostname is no row",
			refusals: []error{&client.RefusedError{MachineID: "m-1"}},
			validateFunc: func(_ []*job.Response, oks []bool, _ []audit.Entry) {
				s.Equal([]bool{false}, oks)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c, err := newTrusted(s.mockNATSClient, &client.Options{
				JobsBucket: "jobs", StateBucket: "state", ConfigBucket: "reconcile",
				StreamName: "JOBS",
			})
			s.Require().NoError(err)
			var entries []audit.Entry
			c.SetAudit(auditLog(s.mockCtrl, &entries, tt.auditErr))
			if tt.setupMocks != nil {
				tt.setupMocks()
			}

			var (
				rows []*job.Response
				oks  []bool
			)
			for _, r := range tt.refusals {
				row, ok := client.ExportRefused(s.ctx, c, "j-1", r)
				rows, oks = append(rows, row), append(oks, ok)
			}

			tt.validateFunc(rows, oks, entries)
		})
	}
}

// TestAuditRecordsSteps covers the steps that a dispatch gives the audit
// entry of its request: the steps of each host that answers, also when the job
// failed on the host.
func (s *ClientPublicTestSuite) TestAuditRecordsSteps() {
	failedResp := `{"status":"failed","error":"permission denied","hostname":"server1",` +
		`"steps":[{"behavior":"managedfile","method":"update","error":"denied","duration_ms":3}]}`
	host1Resp := `{"status":"completed","hostname":"server1",` +
		`"steps":[{"behavior":"managedfile","method":"update","duration_ms":3}]}`
	host2Resp := `{"status":"completed","hostname":"server2"}`

	s.Run("a job that failed on its host", func() {
		setupPublishAndWaitMocks(
			s.mockCtrl,
			s.mockNATSClient,
			s.mockNATSClient,
			"jobs.modify.host.m_server1",
			failedResp,
			nil,
		)
		ctx := audit.WithJobIDSink(s.ctx)

		_, _, err := s.jobsClient.Modify(
			ctx, "m-server1", "node", job.OperationType("node.sysctl.update"), nil,
		)

		s.Error(err)
		s.Equal([]audit.HostSteps{{
			Hostname: "server1",
			Steps: []types.Step{
				{Behavior: "managedfile", Method: "update", Error: "denied", DurationMS: 3},
			},
		}}, audit.StepsFrom(ctx))
	})

	s.Run("a broadcast records the steps of each host that made a call", func() {
		setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"server1", "server2"})
		c := s.newClientWithRegistry()
		setupPublishAndCollectMocks(
			s.mockCtrl,
			s.mockNATSClient,
			s.mockNATSClient,
			"jobs.modify._all",
			&publishAndCollectMockOpts{responseEntries: []string{host1Resp, host2Resp}},
		)
		ctx := audit.WithJobIDSink(s.ctx)

		_, _, err := c.ModifyBroadcast(
			ctx, "_all", "node", job.OperationType("node.sysctl.update"), nil,
		)

		s.NoError(err)
		s.Equal([]audit.HostSteps{{
			Hostname: "server1",
			Steps: []types.Step{
				{Behavior: "managedfile", Method: "update", DurationMS: 3},
			},
		}}, audit.StepsFrom(ctx))
	})
}

type createInput struct {
	Name string                  `json:"name"`
	Env  map[string]secret.Value `json:"env,omitempty"`
}

// registry makes the registry hold an agent for each registration.
func (s *ClientPublicTestSuite) registry(
	regs ...job.AgentRegistration,
) {
	keys := make([]string, 0, len(regs))
	for _, reg := range regs {
		keys = append(keys, "agents."+reg.MachineID)
		data, err := json.Marshal(reg)
		s.Require().NoError(err)
		entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
		entry.EXPECT().Value().Return(data)
		s.mockNC.EXPECT().
			KVGet(gomock.Any(), "registry", "agents."+reg.MachineID).
			Return(entry, nil)
	}
	s.mockNC.EXPECT().KVKeys(gomock.Any(), "registry").Return(keys, nil)
}

// store gives each machine ID its encryption key, and no record for any
// other.
func (s *ClientPublicTestSuite) store(
	keys map[string]string,
) *jobmocks.MockAgentKeyStore {
	st := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
	st.EXPECT().LookupAgentKey(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id string) (*client.AgentKey, error) {
			key, ok := keys[id]
			if !ok {
				return nil, client.ErrResponseKeyUnknown
			}

			return &client.AgentKey{MachineID: id, EncryptionKey: key}, nil
		}).AnyTimes()

	return st
}

// joinedStore gives each machine ID its encryption key, the admitted key
// testAgentPub and the labels of its join token in joins.
func (s *ClientPublicTestSuite) joinedStore(
	keys map[string]string,
	joins map[string]map[string]string,
) *jobmocks.MockAgentKeyStore {
	st := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
	st.EXPECT().LookupAgentKey(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id string) (*client.AgentKey, error) {
			return &client.AgentKey{
				MachineID: id, Hostname: strings.TrimPrefix(id, "m-") + "-01",
				PublicKey: testAgentPub, EncryptionKey: keys[id], JoinLabels: joins[id],
			}, nil
		}).AnyTimes()

	return st
}

// signedReg is reg, signed with the key testAgentPriv.
func signedReg(
	reg job.AgentRegistration,
) job.AgentRegistration {
	reg.Signature = pki.Sign(testAgentPriv, job.RegistrationSigningBytes(&reg))

	return reg
}

// newClientSeal is a job client with store, whose config bucket holds no
// config.
func (s *ClientPublicTestSuite) newClientSeal(
	store client.AgentKeyStore,
) *client.Client {
	c, err := client.New(slog.Default(), s.mockNC, &client.Options{
		Timeout:        30 * time.Second,
		JobsBucket:     "jobs",
		RegistryBucket: "registry",
		ConfigBucket:   "config",
		StreamName:     "JOBS",
	})
	s.Require().NoError(err)
	c.SetPKISigner(testSigner{})
	s.mockNC.EXPECT().KVGet(gomock.Any(), "config", gomock.Any()).
		Return(nil, jetstream.ErrKeyNotFound).AnyTimes()
	if store != nil {
		c.SetAgentKeyStore(store)
	}

	return c
}

func (s *ClientPublicTestSuite) pub(
	kp pki.EncryptionKey,
) string {
	pub, err := kp.Public()
	s.Require().NoError(err)

	return pub
}

// opened is the env of req's data, opened by own, the key of the agent id.
func (s *ClientPublicTestSuite) opened(
	req *job.Request,
	id string,
	own pki.EncryptionKey,
) map[string]secret.Value {
	o, err := seal.Open(req.JobID, req.SealedKeys[id], own)
	s.Require().NoError(err)
	var in createInput
	s.Require().NoError(json.Unmarshal(req.Data, &in))
	s.Require().NoError(secret.Map(&in, o.Value))

	return in.Env
}

func (s *ClientPublicTestSuite) TestRequest() {
	web := job.AgentRegistration{
		MachineID: "m-web",
		Hostname:  "web-01",
		Labels:    map[string]string{"group": "web"},
	}
	db := job.AgentRegistration{MachineID: "m-db", Hostname: "db-01"}
	old := job.AgentRegistration{MachineID: "m-old", Hostname: "old-01"}
	// A signed registration of m-db that reports the label group=db.
	dbLabeled := signedReg(job.AgentRegistration{
		MachineID: "m-db", Hostname: "db-01", Labels: map[string]string{"group": "db"},
	})
	input := createInput{Name: "app", Env: map[string]secret.Value{"TOKEN": "hunter2"}}

	tests := []struct {
		name         string
		store        func() client.AgentKeyStore
		setup        func()
		target       string
		resolved     string
		data         any
		subject      string
		match        string
		limit        int
		wantErr      string
		validateFunc func(req *job.Request)
	}{
		{
			name:   "when the request is a list, the job has its match and its limit",
			store:  func() client.AgentKeyStore { return nil },
			target: "_all",
			data:   createInput{Name: "app"},
			match:  "nginx*",
			limit:  20,
			validateFunc: func(req *job.Request) {
				s.Equal("nginx*", req.Match)
				s.Equal(20, req.Limit)
				op := client.ExportOperation(req)
				s.Equal("nginx*", op["match"])
				s.Equal(20, op["limit"])
			},
		},
		{
			name:     "when the request has a token, the job names its subject",
			store:    func() client.AgentKeyStore { return nil },
			target:   "web-01",
			resolved: "m-web",
			data:     createInput{Name: "app"},
			subject:  "ops@example.com",
			validateFunc: func(req *job.Request) {
				s.Equal("ops@example.com", req.RequestedBy)
				s.Equal("ops@example.com", client.ExportOperation(req)["requested_by"])
			},
		},
		{
			name:     "when the job client has no agent keys, a job with a secret is refused",
			store:    func() client.AgentKeyStore { return nil },
			target:   "web-01",
			resolved: "m-web",
			data:     input,
			wantErr:  client.ErrNoAgentKeys.Error(),
		},
		{
			name: "when the data has no secret value, nothing is sealed",
			store: func() client.AgentKeyStore {
				return s.store(nil)
			},
			target:   "web-01",
			resolved: "m-web",
			data:     createInput{Name: "app"},
			validateFunc: func(req *job.Request) {
				s.JSONEq(`{"name":"app"}`, string(req.Data))
				s.Empty(req.SealedKeys)
				s.Empty(req.RequestedBy)
				s.NotContains(client.ExportOperation(req), "requested_by")
				s.NotContains(client.ExportOperation(req), "match")
				s.NotContains(client.ExportOperation(req), "limit")
			},
		},
		{
			name: "when the target is _all, the job key is sealed to each agent with a key",
			store: func() client.AgentKeyStore {
				return s.store(map[string]string{"m-web": s.pub(s.web), "m-db": s.pub(s.db)})
			},
			setup:  func() { s.registry(web, db, old) },
			target: "_all",
			data:   input,
			validateFunc: func(req *job.Request) {
				s.NotContains(string(req.Data), "hunter2", "the job never has the value")
				s.Contains(string(req.Data), seal.Prefix)
				s.Len(req.SealedKeys, 2, "an agent with no key gets none")
				s.Equal(map[string]secret.Value{"TOKEN": "hunter2"}, s.opened(req, "m-web", s.web))
				s.Equal(map[string]secret.Value{"TOKEN": "hunter2"}, s.opened(req, "m-db", s.db))
				op := client.ExportOperation(req)
				s.Equal(req.SealedKeys, op["sealed_keys"])
				s.NotContains(op, "sealed_from")
			},
		},
		{
			name: "when the job is sealed to more agents than one NATS message holds, it is refused",
			store: func() client.AgentKeyStore {
				keys := map[string]string{}
				for i := range 500 {
					keys[fmt.Sprintf("m-%03d", i)] = s.pub(s.web)
				}

				return s.store(keys)
			},
			setup: func() {
				regs := make([]job.AgentRegistration, 0, 500)
				for i := range 500 {
					regs = append(regs, job.AgentRegistration{
						MachineID: fmt.Sprintf("m-%03d", i),
						Hostname:  fmt.Sprintf("host-%03d", i),
					})
				}
				s.registry(regs...)
			},
			target:  "_all",
			data:    input,
			wantErr: "the sealed job is too large: the job is sealed to 500 agents",
		},
		{
			name: "when the target is one host, the job key is sealed only to it",
			store: func() client.AgentKeyStore {
				return s.store(map[string]string{"m-web": s.pub(s.web), "m-db": s.pub(s.db)})
			},
			setup:    func() { s.registry(web, db) },
			target:   "web-01",
			resolved: "m-web",
			data:     input,
			validateFunc: func(req *job.Request) {
				s.Equal([]string{"m-web"}, keysOf(req.SealedKeys))
				s.Equal(map[string]secret.Value{"TOKEN": "hunter2"}, s.opened(req, "m-web", s.web))
			},
		},
		{
			name: "when a signed registration reports a label that its join does not give, no job key is sealed to it",
			store: func() client.AgentKeyStore {
				return s.joinedStore(
					map[string]string{"m-db": s.pub(s.db)},
					map[string]map[string]string{"m-db": {"group": "web"}},
				)
			},
			setup:  func() { s.registry(dbLabeled) },
			target: "group:db",
			data:   input,
			validateFunc: func(req *job.Request) {
				s.Empty(req.SealedKeys)
			},
		},
		{
			name: "when the join gives the label, the job key is sealed to the signed registration",
			store: func() client.AgentKeyStore {
				return s.joinedStore(
					map[string]string{"m-db": s.pub(s.db)},
					map[string]map[string]string{"m-db": {"group": "db"}},
				)
			},
			setup:  func() { s.registry(dbLabeled) },
			target: "group:db",
			data:   input,
			validateFunc: func(req *job.Request) {
				s.Equal([]string{"m-db"}, keysOf(req.SealedKeys))
				s.Equal(map[string]secret.Value{"TOKEN": "hunter2"}, s.opened(req, "m-db", s.db))
			},
		},
		{
			name: "when the agents cannot be listed, it is an error",
			store: func() client.AgentKeyStore {
				return s.store(nil)
			},
			setup: func() {
				s.mockNC.EXPECT().
					KVKeys(gomock.Any(), "registry").
					Return(nil, errors.New("nats: timeout"))
			},
			target:  "_all",
			data:    input,
			wantErr: "list the agents to seal the job to",
		},
		{
			name: "when the key of an agent is not a key of a suite, it is an error",
			store: func() client.AgentKeyStore {
				return s.store(map[string]string{"m-web": "not-a-key"})
			},
			setup:    func() { s.registry(web) },
			target:   "web-01",
			resolved: "m-web",
			data:     input,
			wantErr:  "seal the job key",
		},
		{
			name: "when the job key cannot be made, it is an error",
			store: func() client.AgentKeyStore {
				return s.store(nil)
			},
			setup: func() {
				client.SetNewSealer(func(string) (*seal.Sealer, error) {
					return nil, errors.New("no entropy")
				})
			},
			target:  "web-01",
			data:    input,
			wantErr: "no entropy",
		},
		{
			name:    "when the data does not marshal, it is an error",
			store:   func() client.AgentKeyStore { return nil },
			target:  "web-01",
			data:    map[string]any{"bad": make(chan int)},
			wantErr: "marshal data",
		},
		{
			name: "when sealed data does not marshal, it is an error",
			store: func() client.AgentKeyStore {
				return s.store(nil)
			},
			target: "web-01",
			data: struct {
				Token secret.Value `json:"token"`
				Bad   chan int     `json:"bad"`
			}{Token: "hunter2", Bad: make(chan int)},
			wantErr: "marshal data",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			defer client.ResetNewSealer()
			if tc.setup != nil {
				tc.setup()
			}
			c := s.newClientSeal(tc.store())

			ctx := s.ctx
			if tc.subject != "" {
				ctx = authtoken.WithSubject(ctx, tc.subject)
			}
			if tc.match != "" || tc.limit != 0 {
				ctx = job.WithList(ctx, tc.match, tc.limit)
			}
			req, err := c.ExportRequest(ctx, types.JobTypeModify, tc.target, tc.resolved,
				job.CategoryBehavior, "docker.create", tc.data)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(types.JobTypeModify, req.Type)
			tc.validateFunc(req)
		})
	}
}

func keysOf(
	m map[string]string,
) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}

	return out
}

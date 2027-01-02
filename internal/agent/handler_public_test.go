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

package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	natstest "github.com/nats-io/nats-server/v2/test"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"
	"k8s.io/utils/ptr"

	"github.com/osapi-io/osapi/internal/agent"
	agentmocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/provider"
	diskMocks "github.com/osapi-io/osapi/internal/provider/node/disk/mocks"
	hostMocks "github.com/osapi-io/osapi/internal/provider/node/host/mocks"
	loadMocks "github.com/osapi-io/osapi/internal/provider/node/load/mocks"
	memoryMocks "github.com/osapi-io/osapi/internal/provider/node/memory/mocks"
	"github.com/osapi-io/osapi/internal/secret/seal"
	"github.com/osapi-io/osapi/internal/telemetry/instruments"
	"github.com/osapi-io/osapi/internal/telemetry/metrics"
	processMocks "github.com/osapi-io/osapi/internal/telemetry/process/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// newTestMsg creates a jetstream.Msg mock that returns the given subject,
// data, and nil headers. All three methods are expected any number of times,
// mirroring how the handler accesses message fields.
func newTestMsg(
	ctrl *gomock.Controller,
	subject string,
	data []byte,
) jetstream.Msg {
	m := agentmocks.NewMockMsg(ctrl)
	m.EXPECT().Subject().Return(subject).AnyTimes()
	m.EXPECT().Data().Return(data).AnyTimes()
	m.EXPECT().Metadata().Return(&jetstream.MsgMetadata{NumDelivered: 1}, nil).AnyTimes()
	m.EXPECT().Headers().Return(nil).AnyTimes()
	// InProgress fires only if a test's operation outlives the (very long,
	// default-derived) keepalive interval; TermWithReason fires only for
	// pre-execution failures the handler decides can never be fixed by
	// redelivery. AnyTimes() permits both zero and multiple calls.
	m.EXPECT().InProgress().Return(nil).AnyTimes()
	m.EXPECT().TermWithReason(gomock.Any()).Return(nil).AnyTimes()
	return m
}

// expectNotAnswered sets up the standard "no prior response from this
// agent" HasJobResponse expectation shared by most handleJobMessage cases.
func (s *HandlerPublicTestSuite) expectNotAnswered(
	jobKey string,
) {
	s.mockJobClient.EXPECT().
		HasJobResponse(gomock.Any(), jobKey, gomock.Any()).
		Return(false, nil)
}

// refusedMsg is the notification of job jobKey on subject, which the agent
// must terminate with reason.
func refusedMsg(
	ctrl *gomock.Controller,
	subject string,
	jobKey string,
	reason string,
) jetstream.Msg {
	m := agentmocks.NewMockMsg(ctrl)
	m.EXPECT().Subject().Return(subject).AnyTimes()
	m.EXPECT().Data().Return([]byte(jobKey)).AnyTimes()
	m.EXPECT().Metadata().Return(&jetstream.MsgMetadata{NumDelivered: 1}, nil).AnyTimes()
	m.EXPECT().TermWithReason(reason).Return(nil)

	return m
}

type HandlerPublicTestSuite struct {
	suite.Suite

	mockCtrl      *gomock.Controller
	mockJobClient *mocks.MockJobClient
	testAgent     *agent.Agent
	// trusted is the PKI manager of the test agent, which trusts the key
	// that signedJob signs with. A row that gives the agent its own puts
	// it back.
	trusted *pki.Manager
	// appConfig is the config of the test agent, which a row that changes
	// it puts back.
	appConfig config.Config
}

func (s *HandlerPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockJobClient = mocks.NewMockJobClient(s.mockCtrl)

	s.testAgent = newTestAgent(newTestAgentParams{
		jobClient:       s.mockJobClient,
		streamName:      "test-stream",
		hostProvider:    hostMocks.NewDefaultMockProvider(s.mockCtrl),
		diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
		memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
		loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
		processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
	})
	s.trusted = agent.GetAgentPKIManager(s.testAgent)
	s.appConfig = agent.GetAgentAppConfig(s.testAgent)

	// Set up a real MeterProvider so the instrumentation nil-guards are exercised.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		port := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		srv, err := metrics.New("127.0.0.1", port, slog.Default())
		s.Require().NoError(err)
		s.testAgent.SetMeterProvider(srv.MeterProvider())
	}
}

func (s *HandlerPublicTestSuite) TearDownSubTest() {
	agent.ResetJobTimeoutFn()
	agent.ResetInProgressInterval()
	agent.ResetAgentProcessorFn(s.testAgent)
	agent.SetAgentPKIManager(s.testAgent, s.trusted)
	agent.SetAgentAppConfig(s.testAgent, s.appConfig)
}

func (s *HandlerPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

// sealedJobs is a controller key pair, and an agent PKI manager with an
// encryption key that the controller seals job keys to.
type sealedJobs struct {
	controllerPub  pki.PublicKey
	controllerPriv pki.PrivateKey
	agentPKI       *pki.Manager
}

// newSealedJobs makes the keys of sealedJobs.
func (s *HandlerPublicTestSuite) newSealedJobs() sealedJobs {
	pub, priv, err := pki.GenerateKey()
	s.Require().NoError(err)
	m := pki.New(memfs.New(), "/tmp/pki", "agent", pki.WithEncryptionKey())
	s.Require().NoError(m.LoadOrGenerate(context.Background()))
	m.SetControllerPublicKey(pub)

	return sealedJobs{controllerPub: pub, controllerPriv: priv, agentPKI: m}
}

// jobData is the signed job jobID with its job key sealed to the agent of
// k, as machine m-1.
func (s *HandlerPublicTestSuite) sealedJobData(
	k sealedJobs,
	jobID string,
) []byte {
	sealer, err := seal.New(jobID)
	s.Require().NoError(err)
	key, err := sealer.KeyFor(k.agentPKI.EncryptionPublicKey())
	s.Require().NoError(err)
	payload, err := json.Marshal(map[string]any{
		"id":      jobID,
		"subject": "jobs.query.host.test-agent",
		"operation": map[string]any{
			"type":        "network.ping.do",
			"data":        map[string]any{"address": "1.1.1.1"},
			"sealed_keys": map[string]string{"m-1": key},
		},
	})
	s.Require().NoError(err)
	envelope, err := json.Marshal(job.SignedEnvelope{
		Payload:     payload,
		Signature:   pki.Sign(k.controllerPriv, payload),
		Fingerprint: "SHA256:ctrl",
	})
	s.Require().NoError(err)

	return envelope
}

// expectSealedJob gives the agent the PKI of k as machine m-1, and expects
// the job jobID, sealed to it, to end in status.
func (s *HandlerPublicTestSuite) expectSealedJob(
	k sealedJobs,
	jobID string,
	status types.AgentJobStatus,
) {
	agent.SetAgentPKIManager(s.testAgent, k.agentPKI)
	agent.SetAgentMachineID(s.testAgent, "m-1")
	s.expectNotAnswered(jobID)
	s.mockJobClient.EXPECT().
		GetJobData(gomock.Any(), "jobs."+jobID).
		Return(s.sealedJobData(k, jobID), nil)
	for _, event := range []types.AgentJobStatus{
		types.AgentJobStatusAcknowledged, types.AgentJobStatusStarted, status,
	} {
		s.mockJobClient.EXPECT().
			WriteStatusEvent(gomock.Any(), jobID, event, gomock.Any(), gomock.Any()).
			Return(nil)
	}
	s.mockJobClient.EXPECT().
		WriteJobResponse(gomock.Any(), jobID, gomock.Any(), gomock.Any(), status, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil)
}

// enrolled gives the agent a PKI manager that has the controller's public
// key.
func (s *HandlerPublicTestSuite) enrolled(
	controllerPub pki.PublicKey,
) {
	m := pki.New(memfs.New(), "/tmp/pki", "agent")
	s.Require().NoError(m.LoadOrGenerate(context.Background()))
	m.SetControllerPublicKey(controllerPub)
	agent.SetAgentPKIManager(s.testAgent, m)
}

func (s *HandlerPublicTestSuite) TestHandleJobMessage() {
	sealed := s.newSealedJobs()
	// expectCompleted expects the stored record of job id, which the agent
	// runs to its end.
	expectCompleted := func(id string, record string) {
		s.expectNotAnswered(id)
		s.mockJobClient.EXPECT().
			GetJobData(gomock.Any(), "jobs."+id).
			Return(signedJob(record), nil)
		s.mockJobClient.EXPECT().
			WriteStatusEvent(gomock.Any(), id, gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil).
			Times(3)
		s.mockJobClient.EXPECT().
			WriteJobResponse(gomock.Any(), id, gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil)
	}
	// recorder has the spans of the row that traces, refused has the spans of
	// the row of a refused job, publish is the span
	// that the controller opened when it published its job, and headers
	// carry it to the agent.
	recorder := tracetest.NewSpanRecorder()
	refused := tracetest.NewSpanRecorder()
	var publish trace.Span
	headers := nats.Header{}
	// notFound and failedWrite record the spans and the metrics of the rows
	// of a read and of a write that find no item.
	type observed struct {
		spans   *tracetest.SpanRecorder
		metrics *sdkmetric.ManualReader
	}
	notFound := observed{tracetest.NewSpanRecorder(), sdkmetric.NewManualReader()}
	failedWrite := observed{tracetest.NewSpanRecorder(), sdkmetric.NewManualReader()}
	redelivered := observed{tracetest.NewSpanRecorder(), sdkmetric.NewManualReader()}
	cut := observed{tracetest.NewSpanRecorder(), sdkmetric.NewManualReader()}
	// givenBack has the spans of the row of a job of _any that the agent
	// gives back.
	givenBack := tracetest.NewSpanRecorder()
	// running has the spans of the row of a second delivery of a job that
	// runs.
	running := tracetest.NewSpanRecorder()
	// state sets the state of the agent for the row, and puts it back after.
	state := func(st types.AgentState) {
		agent.SetAgentState(s.testAgent, st)
		s.T().Cleanup(func() { agent.SetAgentState(s.testAgent, "") })
	}

	tests := []struct {
		name       string
		setupMsg   func(ctrl *gomock.Controller) jetstream.Msg
		setupMocks func()
		// handle, when set, handles the messages of the row in place of
		// the one of setupMsg.
		handle       func() error
		validateFunc func(error)
	}{
		{
			name: "when successful job processing",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("test-job-123"))
			},
			setupMocks: func() {
				s.expectNotAnswered("test-job-123")
				agent.SetAgentHostname(s.testAgent, "web-01")

				// Mock job data retrieval
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.test-job-123").
					Return(signedJob(`{
						"id": "test-job-123",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)

				// Each status event names the host of the agent.
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-123", types.AgentJobStatusAcknowledged, "web-01", gomock.Any()).
					Return(nil)

				// The version of the agent is in its registration, not in each
				// started event.
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-123", types.AgentJobStatusStarted, "web-01", gomock.Any()).
					DoAndReturn(func(_ context.Context, _ string, _ types.AgentJobStatus, _ string, data map[string]interface{}) error {
						s.NotContains(data, "agent_version")
						s.Contains(data, "pid")

						return nil
					})

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-123", types.AgentJobStatusCompleted, "web-01", gomock.Any()).
					Return(nil)

				// Mock response write
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "test-job-123", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the job names who made it, its method has the job, the person and the time in its context",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("test-job-by"))
			},
			setupMocks: func() {
				var gotID, gotBy string
				var gotCreated time.Time
				agent.SetAgentProcessorFn(
					s.testAgent,
					"node",
					func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
						gotID, gotBy = behavior.JobOf(ctx)
						gotCreated = behavior.JobCreated(ctx)

						return json.RawMessage(`{}`), nil
					},
				)
				s.expectNotAnswered("test-job-by")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.test-job-by").
					Return(signedJob(`{
						"id": "test-job-by",
						"created": "2026-12-20T08:57:42Z",
						"subject": "jobs.query.host.test-agent",
						"operation": {"type": "node.hostname.get", "data": {}, "requested_by": "ops@example.com"}
					}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-by", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(3)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "test-job-by", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(context.Context, string, string, []byte, types.AgentJobStatus, string, job.ErrorCode, *bool, []types.Step, bool) error {
						s.Equal("test-job-by", gotID)
						s.Equal("ops@example.com", gotBy)
						s.Equal(time.Date(2026, 12, 20, 8, 57, 42, 0, time.UTC), gotCreated)

						return nil
					})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the job names nobody, its method has the job and no person",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("test-job-noby"))
			},
			setupMocks: func() {
				var gotID, gotBy string
				agent.SetAgentProcessorFn(
					s.testAgent,
					"node",
					func(ctx context.Context, _ job.Request) (json.RawMessage, error) {
						gotID, gotBy = behavior.JobOf(ctx)

						return json.RawMessage(`{}`), nil
					},
				)
				s.expectNotAnswered("test-job-noby")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.test-job-noby").
					Return(signedJob(`{
						"id": "test-job-noby",
						"subject": "jobs.query.host.test-agent",
						"operation": {"type": "node.hostname.get", "data": {}}
					}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-noby", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(3)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "test-job-noby", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(context.Context, string, string, []byte, types.AgentJobStatus, string, job.ErrorCode, *bool, []types.Step, bool) error {
						s.Equal("test-job-noby", gotID)
						s.Equal("", gotBy)

						return nil
					})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when job processing fails",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("test-job-456"))
			},
			setupMocks: func() {
				s.expectNotAnswered("test-job-456")

				// Mock job data retrieval
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.test-job-456").
					Return(signedJob(`{
						"id": "test-job-456",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "node.unsupported.get",
							"data": {}
						}
					}`), nil)

				// Mock status event writes
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-456", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-456", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-456", types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).
					Return(nil)

				// Mock response write for failed job
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "test-job-456", gomock.Any(), gomock.Any(), types.AgentJobStatusFailed, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				// The operation ran and its failure is already recorded in
				// the response and status event, so the message is acked
				// (nil) rather than left to redeliver.
				s.NoError(err)
			},
		},
		{
			// The operation ignores its context, as a read of a hung mount
			// does. The job still ends at its deadline, and its failure is
			// recorded.
			name: "when the operation runs past the job's time",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("test-job-hung"))
			},
			setupMocks: func() {
				// The processor blocks until the row ends. TearDownSubTest
				// puts back the timeout and the node processor.
				release, entered := make(chan struct{}), make(chan struct{})
				s.T().Cleanup(func() { close(release) })
				agent.SetJobTimeoutFn(50 * time.Millisecond)
				agent.SetAgentProcessorFn(
					s.testAgent,
					"node",
					func(context.Context, job.Request) (json.RawMessage, error) {
						close(entered)
						<-release

						return nil, nil
					},
				)
				s.expectNotAnswered("test-job-hung")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.test-job-hung").
					Return(signedJob(`{
						"id": "test-job-hung",
						"subject": "jobs.query.host.test-agent",
						"operation": {"type": "node.hostname.get", "data": {}}
					}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-hung", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(3)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "test-job-hung", gomock.Any(), gomock.Any(), types.AgentJobStatusFailed, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						_ string,
						_ string,
						_ []byte,
						_ types.AgentJobStatus,
						errMsg string,
						_ job.ErrorCode,
						_ *bool,
						_ []types.Step,
						_ bool,
					) error {
						// The job's goroutine read the processor before it
						// blocked, so TearDownSubTest may put it back.
						<-entered
						s.Contains(errMsg, "the job ran past 50ms")

						return nil
					})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the deadline of the job does not parse, the job fails",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("test-job-deadline"))
			},
			setupMocks: func() {
				cfg := s.appConfig
				cfg.Agent.Broker.Runtime = "soon"
				agent.SetAgentAppConfig(s.testAgent, cfg)
				s.expectNotAnswered("test-job-deadline")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.test-job-deadline").
					Return(signedJob(`{
						"id": "test-job-deadline",
						"subject": "jobs.query.host.test-agent",
						"operation": {"type": "node.hostname.get", "data": {}}
					}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-deadline", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(3)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "test-job-deadline", gomock.Any(), gomock.Any(), types.AgentJobStatusFailed, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						_ string,
						_ string,
						_ []byte,
						_ types.AgentJobStatus,
						errMsg string,
						_ job.ErrorCode,
						_ *bool,
						_ []types.Step,
						_ bool,
					) error {
						s.Contains(errMsg, "the job has no deadline: agent.broker.runtime")

						return nil
					})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			// A panic in the operation fails the job and does not end the
			// agent.
			name: "when the operation panics",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("test-job-panic"))
			},
			setupMocks: func() {
				agent.SetAgentProcessorFn(
					s.testAgent,
					"node",
					func(context.Context, job.Request) (json.RawMessage, error) {
						var p *struct{ name string }

						return json.RawMessage(p.name), nil
					},
				)
				s.expectNotAnswered("test-job-panic")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.test-job-panic").
					Return(signedJob(`{
						"id": "test-job-panic",
						"subject": "jobs.query.host.test-agent",
						"operation": {"type": "node.hostname.get", "data": {}}
					}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "test-job-panic", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(3)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "test-job-panic", gomock.Any(), gomock.Any(), types.AgentJobStatusFailed, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						_ string,
						_ string,
						_ []byte,
						_ types.AgentJobStatus,
						errMsg string,
						_ job.ErrorCode,
						_ *bool,
						_ []types.Step,
						_ bool,
					) error {
						s.Contains(errMsg, "the operation panicked")

						return nil
					})
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when invalid subject format",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "invalid", []byte("test-job-789"))
			},
			setupMocks: func() {
				s.expectNotAnswered("test-job-789")
				// No further mocks needed: an unparsable subject is
				// terminated (msg.TermWithReason, stubbed in newTestMsg)
				// rather than retried.
			},
			validateFunc: func(err error) {
				s.Error(err)
				if "failed to parse subject" != "" {
					s.Contains(err.Error(), "failed to parse subject")
				}
			},
		},
		{
			name: "when the job data does not read, NATS delivers it again after a wait",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				// No TermWithReason: the message is not terminated.
				m := agentmocks.NewMockMsg(ctrl)
				m.EXPECT().Subject().Return("jobs.query.host.test-agent").AnyTimes()
				m.EXPECT().Data().Return([]byte("nonexistent-job")).AnyTimes()
				m.EXPECT().
					Metadata().
					Return(&jetstream.MsgMetadata{NumDelivered: 1}, nil).
					AnyTimes()
				// TestRedeliverLater checks the wait.
				m.EXPECT().NakWithDelay(gomock.Any()).Return(nil)

				return m
			},
			setupMocks: func() {
				s.expectNotAnswered("nonexistent-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.nonexistent-job").
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "job not found")
			},
		},
		{
			name: "when the job record is gone, the message ends at once with no status event",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return refusedMsg(ctrl, "jobs.query.host.test-agent", "expired-job",
					"job record is gone")
			},
			setupMocks: func() {
				s.expectNotAnswered("expired-job")
				// No WriteStatusEvent: the job store has no job to write it to.
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.expired-job").
					Return(nil, fmt.Errorf("failed to get job data for key jobs.expired-job: %w",
						jetstream.ErrKeyNotFound))
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, jetstream.ErrKeyNotFound)
			},
		},
		{
			name: "when invalid job data format",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("invalid-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("invalid-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.invalid-job").
					Return(signedJob(`invalid json`), nil)
			},
			validateFunc: func(err error) {
				s.Error(err)
				if "failed to parse job data" != "" {
					s.Contains(err.Error(), "failed to parse job data")
				}
			},
		},
		{
			name: "when missing job ID",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("missing-id-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("missing-id-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.missing-id-job").
					Return(signedJob(`{
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)
			},
			validateFunc: func(err error) {
				s.Error(err)
				if "invalid job format: missing id" != "" {
					s.Contains(err.Error(), "invalid job format: missing id")
				}
			},
		},
		{
			name: "when missing operation",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("missing-op-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("missing-op-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.missing-op-job").
					Return(signedJob(`{
						"id": "missing-op-job",
						"subject": "jobs.query.host.test-agent"
					}`), nil)
			},
			validateFunc: func(err error) {
				s.Error(err)
				if "invalid job format: missing operation" != "" {
					s.Contains(err.Error(), "invalid job format: missing operation")
				}
			},
		},
		{
			name: "when missing operation type",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("missing-type-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("missing-type-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.missing-type-job").
					Return(signedJob(`{
						"id": "missing-type-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"data": {}
						}
					}`), nil)
			},
			validateFunc: func(err error) {
				s.Error(err)
				if "invalid operation format: missing type field" != "" {
					s.Contains(err.Error(), "invalid operation format: missing type field")
				}
			},
		},
		{
			name: "when invalid operation type format",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("invalid-type-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("invalid-type-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.invalid-type-job").
					Return(signedJob(`{
						"id": "invalid-type-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "invalid",
							"data": {}
						}
					}`), nil)
			},
			validateFunc: func(err error) {
				s.Error(err)
				if "invalid operation type format" != "" {
					s.Contains(err.Error(), "invalid operation type format")
				}
			},
		},
		{
			name: "when a field of the operation has the wrong type",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("bad-field-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("bad-field-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.bad-field-job").
					Return(signedJob(`{
						"id": "bad-field-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "node.hostname.get",
							"limit": "ten"
						}
					}`), nil)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "invalid operation format: json: cannot unmarshal")
			},
		},
		{
			name: "when the created time of the job does not parse",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("bad-created-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("bad-created-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.bad-created-job").
					Return(signedJob(`{
						"id": "bad-created-job",
						"subject": "jobs.query.host.test-agent",
						"created": "yesterday",
						"operation": {
							"type": "node.hostname.get"
						}
					}`), nil)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "invalid job format: created: ")
			},
		},
		{
			name: "when acknowledged write error logged",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("ack-err-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("ack-err-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.ack-err-job").
					Return(signedJob(`{
						"id": "ack-err-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "ack-err-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(errors.New("ack write failed"))

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "ack-err-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "ack-err-job", types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "ack-err-job", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when started write error logged",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("start-err-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("start-err-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.start-err-job").
					Return(signedJob(`{
						"id": "start-err-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "start-err-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "start-err-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(errors.New("started write failed"))

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "start-err-job", types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "start-err-job", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when completed write error logged",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("comp-err-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("comp-err-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.comp-err-job").
					Return(signedJob(`{
						"id": "comp-err-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "comp-err-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "comp-err-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "comp-err-job", types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(errors.New("completed write failed"))

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "comp-err-job", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when failed write error logged",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("fail-err-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("fail-err-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.fail-err-job").
					Return(signedJob(`{
						"id": "fail-err-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "node.unsupported.get",
							"data": {}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fail-err-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fail-err-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fail-err-job", types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).
					Return(errors.New("failed write failed"))

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "fail-err-job", gomock.Any(), gomock.Any(), types.AgentJobStatusFailed, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				// The response was persisted despite the failed-event write
				// error (which is only logged), so the job is still terminal.
				s.NoError(err)
			},
		},
		{
			name: "when NATS gives a job again, it counts the redelivery, and the job runs",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				m := agentmocks.NewMockMsg(ctrl)
				m.EXPECT().Subject().Return("jobs.query.host.test-agent").AnyTimes()
				m.EXPECT().Data().Return([]byte("again-job")).AnyTimes()
				m.EXPECT().
					Metadata().
					Return(&jetstream.MsgMetadata{NumDelivered: 2}, nil).
					AnyTimes()
				m.EXPECT().Headers().Return(nil).AnyTimes()
				m.EXPECT().InProgress().Return(nil).AnyTimes()

				return m
			},
			setupMocks: func() {
				s.traceAndCount(redelivered.spans, redelivered.metrics)
				expectCompleted("again-job", `{
					"id": "again-job",
					"subject": "jobs.query.host.test-agent",
					"operation": {"type": "network.ping.do", "data": {"address": "192.0.2.1"}}
				}`)
			},
			validateFunc: func(err error) {
				s.NoError(err)
				process := endedSpan(redelivered.spans, "job.process")
				s.Require().NotNil(process)
				var deliveries []int64
				for _, e := range process.Events() {
					if e.Name == "job.redelivered" {
						deliveries = append(deliveries, e.Attributes[0].Value.AsInt64())
					}
				}
				s.Equal([]int64{2}, deliveries)
				var rm metricdata.ResourceMetrics
				s.Require().NoError(redelivered.metrics.Collect(context.Background(), &rm))
				count := int64(0)
				for _, sm := range rm.ScopeMetrics {
					for _, m := range sm.Metrics {
						if sum, ok := m.Data.(metricdata.Sum[int64]); ok &&
							m.Name == instruments.JobsRedelivered.Name {
							count += sum.DataPoints[0].Value
						}
					}
				}
				s.Equal(int64(1), count)
			},
		},
		{
			name: "when a read finds no item it is not_found, with no error status and its metric",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("nf-read"))
			},
			setupMocks: func() {
				s.traceAndCount(notFound.spans, notFound.metrics)
				s.registerProbe()
				agent.SetAgentProcessorOnce(s.testAgent, "behavior",
					fmt.Errorf(`interface "eth9": %w`, provider.ErrNotFound))
				s.expectNotAnswered("nf-read")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.nf-read").
					Return(signedJob(`{"id":"nf-read","subject":"jobs.query.host.test-agent","operation":{"type":"behavior.probe.get","data":{}}}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "nf-read", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "nf-read", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "nf-read", gomock.Any(), gomock.Any(), types.AgentJobStatusNotFound, `interface "eth9": not found`, job.ErrorCodeNotFound, gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "nf-read", types.AgentJobStatusNotFound, gomock.Any(), gomock.Any()).
					Return(errors.New("the event was not written"))
			},
			validateFunc: func(err error) {
				s.NoError(err)
				process := endedSpan(notFound.spans, "job.process")
				s.Require().NotNil(process)
				s.Equal("not_found", attrs(process.Attributes())["job.status"])
				s.Equal(codes.Unset, process.Status().Code)
				s.Equal(map[string]int64{"not_found": 1}, processedByStatus(notFound.metrics))
			},
		},
		{
			name: "when a list has more items that match than its limit, the host keeps the first and says truncated",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("cut-list"))
			},
			setupMocks: func() {
				s.traceAndCount(cut.spans, cut.metrics)
				s.registerProbe()
				agent.SetAgentProcessorFn(s.testAgent, "behavior",
					func(context.Context, job.Request) (json.RawMessage, error) {
						return json.RawMessage(
							`[{"name":"web-1"},{"name":"db-1"},{"name":"web-2"}]`,
						), nil
					})
				s.T().Cleanup(func() { agent.ResetAgentProcessorFn(s.testAgent) })
				s.expectNotAnswered("cut-list")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.cut-list").
					Return(signedJob(`{"id":"cut-list","subject":"jobs.query.host.test-agent","operation":{"type":"behavior.probe.list","data":{},"match":"web*","limit":1}}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "cut-list", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(3)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "cut-list", gomock.Any(), []byte(`[{"name":"web-1"}]`), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), true).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
				process := endedSpan(cut.spans, "job.process")
				s.Require().NotNil(process)
				got := attrs(process.Attributes())
				s.Equal("web*", got["job.match"])
				s.Equal("1", got["job.limit"])
				s.Equal("true", got["job.truncated"])
			},
		},
		{
			name: "when a write finds no item it fails, with the error status and its metric",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.modify.host.test-agent", []byte("nf-write"))
			},
			setupMocks: func() {
				s.traceAndCount(failedWrite.spans, failedWrite.metrics)
				s.registerProbe()
				agent.SetAgentProcessorOnce(s.testAgent, "behavior",
					fmt.Errorf(`interface "eth9": %w`, provider.ErrNotFound))
				s.expectNotAnswered("nf-write")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.nf-write").
					Return(signedJob(`{"id":"nf-write","subject":"jobs.modify.host.test-agent","operation":{"type":"behavior.probe.delete","data":{}}}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "nf-write", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "nf-write", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "nf-write", gomock.Any(), gomock.Any(), types.AgentJobStatusFailed, `interface "eth9": not found`, job.ErrorCodeNotFound, gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "nf-write", types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
				process := endedSpan(failedWrite.spans, "job.process")
				s.Require().NotNil(process)
				s.Equal("failed", attrs(process.Attributes())["job.status"])
				s.Equal(codes.Error, process.Status().Code)
				s.Equal(map[string]int64{"failed": 1}, processedByStatus(failedWrite.metrics))
			},
		},
		{
			name: "when processor returns ErrUnsupported sets skipped status",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("skip-job"))
			},
			setupMocks: func() {
				// The node processor returns ErrUnsupported for this one job.
				agent.SetAgentProcessorOnce(s.testAgent, "node",
					fmt.Errorf("linux: %w", provider.ErrUnsupported))

				s.expectNotAnswered("skip-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.skip-job").
					Return(signedJob(`{
						"id": "skip-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "node.ntp.get",
							"data": {}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "skip-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "skip-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "skip-job", types.AgentJobStatusSkipped, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "skip-job", gomock.Any(), gomock.Any(), types.AgentJobStatusSkipped, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when skipped write error logged",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("skip-err-job"))
			},
			setupMocks: func() {
				agent.SetAgentProcessorOnce(s.testAgent, "node",
					fmt.Errorf("linux: %w", provider.ErrUnsupported))

				s.expectNotAnswered("skip-err-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.skip-err-job").
					Return(signedJob(`{
						"id": "skip-err-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "node.ntp.get",
							"data": {}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "skip-err-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "skip-err-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "skip-err-job", types.AgentJobStatusSkipped, gomock.Any(), gomock.Any()).
					Return(errors.New("skipped write failed"))

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "skip-err-job", gomock.Any(), gomock.Any(), types.AgentJobStatusSkipped, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when fact reference resolved in job data",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("fact-resolve-job"))
			},
			setupMocks: func() {
				agent.SetAgentCachedFacts(s.testAgent, &types.Facts{
					PrimaryInterface: "eth0",
				})

				s.expectNotAnswered("fact-resolve-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.fact-resolve-job").
					Return(signedJob(`{
						"id": "fact-resolve-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "@fact.interface.primary"}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fact-resolve-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fact-resolve-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fact-resolve-job", types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "fact-resolve-job", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when fact reference with nil cached facts writes error to KV",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("fact-nil-job"))
			},
			setupMocks: func() {
				agent.SetAgentCachedFacts(s.testAgent, nil)

				s.expectNotAnswered("fact-nil-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.fact-nil-job").
					Return(signedJob(`{
						"id": "fact-nil-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "@fact.interface.primary"}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fact-nil-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fact-nil-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fact-nil-job", types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "fact-nil-job", gomock.Any(), gomock.Any(), types.AgentJobStatusFailed, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				// Fact resolution fails before the operation executes, but
				// the failure is still recorded via WriteJobResponse above,
				// so the message is acked rather than retried.
				s.NoError(err)
			},
		},
		{
			name: "when unresolvable fact reference writes error to KV",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("fact-fail-job"))
			},
			setupMocks: func() {
				agent.SetAgentCachedFacts(s.testAgent, &types.Facts{})

				s.expectNotAnswered("fact-fail-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.fact-fail-job").
					Return(signedJob(`{
						"id": "fact-fail-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "@fact.nonexistent"}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fact-fail-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fact-fail-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "fact-fail-job", types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "fact-fail-job", gomock.Any(), gomock.Any(), types.AgentJobStatusFailed, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				// Same as the nil-facts case: recorded, so acked.
				s.NoError(err)
			},
		},
		{
			name: "when response storage failure",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("storage-fail-job"))
			},
			setupMocks: func() {
				s.expectNotAnswered("storage-fail-job")

				// Mock successful job processing
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.storage-fail-job").
					Return(signedJob(`{
						"id": "storage-fail-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "storage-fail-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "storage-fail-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				// Response is written before the status event; failure
				// here prevents the completed event from being written.
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "storage-fail-job", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("storage failure"))

				// The handler falls back to recording the storage failure
				// itself as a failed status event, rather than leaving the
				// message unacked (which would redeliver and re-execute
				// the already-completed operation).
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "storage-fail-job", types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				// The operation ran exactly once (enforced by the mock
				// expectations above having no AnyTimes()/extra calls); a
				// storage failure after execution must still ack rather
				// than trigger redelivery and a second execution.
				s.NoError(err)
			},
		},
		{
			name: "when response storage failure and the failed-event write also fails",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(
					ctrl,
					"jobs.query.host.test-agent",
					[]byte("storage-fail-double-job"),
				)
			},
			setupMocks: func() {
				s.expectNotAnswered("storage-fail-double-job")

				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.storage-fail-double-job").
					Return(signedJob(`{
						"id": "storage-fail-double-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "storage-fail-double-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "storage-fail-double-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "storage-fail-double-job", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("storage failure"))

				// Even the fallback failed-event write fails; this is only
				// logged, and the message is still acked rather than
				// redelivered for a second execution.
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "storage-fail-double-job", types.AgentJobStatusFailed, gomock.Any(), gomock.Any()).
					Return(errors.New("status write also failed"))
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the message cannot be terminated the original error still propagates",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				m := agentmocks.NewMockMsg(ctrl)
				m.EXPECT().Subject().Return("invalid").AnyTimes()
				m.EXPECT().Data().Return([]byte("term-err-job")).AnyTimes()
				m.EXPECT().
					Metadata().
					Return(&jetstream.MsgMetadata{NumDelivered: 1}, nil).
					AnyTimes()
				m.EXPECT().Headers().Return(nil).AnyTimes()
				m.EXPECT().TermWithReason(gomock.Any()).Return(errors.New("term failed"))
				return m
			},
			setupMocks: func() {
				s.expectNotAnswered("term-err-job")
			},
			validateFunc: func(err error) {
				// TermWithReason failing is only logged; the original
				// parse error is still returned so the message is neither
				// silently dropped nor mistaken for success.
				s.Error(err)
				s.Contains(err.Error(), "failed to parse subject")
			},
		},
		{
			name: "when job already answered by this agent skips redelivered execution",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(
					ctrl,
					"jobs.query.host.test-agent",
					[]byte("already-answered-job"),
				)
			},
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					HasJobResponse(gomock.Any(), "already-answered-job", gomock.Any()).
					Return(true, nil)
				// No GetJobData, WriteStatusEvent, or WriteJobResponse call
				// is expected: the operation must not run a second time.
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			// NATS gives a job again while it runs when the keepalive of the
			// run did not reach NATS in time. The agent does not run it a
			// second time, and does not ack it: the run answers it.
			name: "when the job runs already on this agent, it does not run a second time",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				m := agentmocks.NewMockMsg(ctrl)
				m.EXPECT().Subject().Return("jobs.modify.host.test-agent").AnyTimes()
				m.EXPECT().Data().Return([]byte("running-job")).AnyTimes()
				m.EXPECT().
					Metadata().
					Return(&jetstream.MsgMetadata{NumDelivered: 2}, nil).
					AnyTimes()
				// No Ack, Term or plain Nak: a Nak with a wait keeps the
				// message for the run.
				m.EXPECT().NakWithDelay(gomock.Any()).Return(nil)

				return m
			},
			setupMocks: func() {
				previous := otel.GetTracerProvider()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(running)),
				)
				s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
				s.Require().True(agent.ExportClaim(s.testAgent, "running-job"))
				agent.ExportTrack(s.testAgent, "running-job", "command.exec.do", false)
				s.T().Cleanup(func() { agent.ExportUntrack(s.testAgent, "running-job") })
				// No HasJobResponse, GetJobData, WriteStatusEvent or
				// WriteJobResponse call is expected.
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "the job runs already on this agent")
				s.False(agent.ExportClaim(s.testAgent, "running-job"))
				spans := running.Ended()
				s.Require().Len(spans, 1)
				s.Equal(codes.Unset, spans[0].Status().Code)
				events := make([]string, 0, len(spans[0].Events()))
				for _, e := range spans[0].Events() {
					events = append(events, e.Name)
				}
				s.Equal(
					[]string{"job.redelivered", "job.already_running", "job.redelivery_delayed"},
					events,
				)
			},
		},
		{
			name: "when checking for an existing response fails proceeds with execution",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("check-err-job"))
			},
			setupMocks: func() {
				s.mockJobClient.EXPECT().
					HasJobResponse(gomock.Any(), "check-err-job", gomock.Any()).
					Return(false, errors.New("kv unavailable"))

				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.check-err-job").
					Return(signedJob(`{
						"id": "check-err-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "check-err-job", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "check-err-job", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "check-err-job", types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(nil)

				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "check-err-job", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the job comes with a trace, job.process is a child of job.publish",
			setupMocks: func() {
				previous, previousProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)),
				)
				otel.SetTextMapPropagator(propagation.TraceContext{})
				s.T().Cleanup(func() {
					otel.SetTracerProvider(previous)
					otel.SetTextMapPropagator(previousProp)
				})
				var pubCtx context.Context
				pubCtx, publish = otel.Tracer("test").Start(context.Background(), "job.publish")
				propagation.TraceContext{}.Inject(pubCtx, propagation.HeaderCarrier(headers))
				publish.End()
				agent.ExportIdentityAttrs(s.testAgent, "web-01", "abc123", nil)

				s.expectNotAnswered("trace-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.trace-job").
					Return(signedJob(`{
					"id": "trace-job",
					"subject": "jobs.query.host.web-01",
					"operation": {"type": "network.ping.do", "data": {"address": "1.1.1.1"}}
				}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "trace-job", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "trace-job", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			handle: func() error {
				msg := newTestMsg(s.mockCtrl, "jobs.query.host.web-01", []byte("trace-job"))

				return agent.ExportHandleJobMessage(
					natsclient.MessageContext(context.Background(), headers),
					s.testAgent,
					msg,
				)
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				var process sdktrace.ReadOnlySpan
				for _, sp := range recorder.Ended() {
					if sp.Name() == "job.process" {
						process = sp
					}
				}
				s.Require().NotNil(process)
				s.Equal(publish.SpanContext().TraceID(), process.SpanContext().TraceID())
				s.Equal(publish.SpanContext().SpanID(), process.Parent().SpanID())
				got := attrs(process.Attributes())
				s.Equal("web-01", got["osapi.agent.hostname"])
				s.Equal("abc123", got["osapi.agent.machine_id"])
				s.Equal("completed", got["job.status"])
				s.Equal("ping.do", got["job.operation"])
			},
		},
		{
			name: "when a modify job runs it answers as completed",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.modify.host.test-agent", []byte("modify-job-123"))
			},
			setupMocks: func() {
				s.expectNotAnswered("modify-job-123")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.modify-job-123").
					Return(signedJob(`{
						"id": "modify-job-123",
						"subject": "jobs.modify.host.test-agent",
						"operation": {
							"type": "network.ping.do",
							"data": {"address": "1.1.1.1"}
						}
					}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "modify-job-123", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				s.mockJobClient.EXPECT().
					WriteJobResponse(
						gomock.Any(),
						"modify-job-123",
						gomock.Any(),
						gomock.Any(),
						types.AgentJobStatusCompleted,
						gomock.Any(),
						gomock.Any(),
						gomock.Any(),
						gomock.Any(),
						gomock.Any(),
					).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			// The jobs of one consumer run at once, as MaxInFlight
			// (agent.max_jobs) lets nats-client run them: each one
			// answers, and -race finds no state that the jobs share
			// without a lock.
			name: "when ten jobs run at once each one answers",
			setupMocks: func() {
				for i := range 10 {
					id := fmt.Sprintf("concurrent-job-%d", i)
					s.expectNotAnswered(id)
					s.mockJobClient.EXPECT().
						GetJobData(gomock.Any(), "jobs."+id).
						Return(signedJob(`{"id": "`+id+`", "subject": "jobs.query.host.test-agent", "operation": {"type": "node.unsupported.get", "data": {}}}`), nil)
					s.mockJobClient.EXPECT().
						WriteStatusEvent(gomock.Any(), id, gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil).
						Times(3)
					s.mockJobClient.EXPECT().
						WriteJobResponse(gomock.Any(), id, gomock.Any(), gomock.Any(), types.AgentJobStatusFailed, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
						Return(nil)
				}
			},
			handle: func() error {
				errs := make([]error, 10)
				var wg sync.WaitGroup
				for i := range 10 {
					msg := newTestMsg(
						s.mockCtrl,
						"jobs.query.host.test-agent",
						[]byte(fmt.Sprintf("concurrent-job-%d", i)),
					)
					wg.Add(1)
					go func() {
						defer wg.Done()
						errs[i] = agent.ExportHandleJobMessage(
							context.Background(),
							s.testAgent,
							msg,
						)
					}()
				}
				wg.Wait()

				return errors.Join(errs...)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the job key is sealed to this agent, the job runs",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("sealed-ok"))
			},
			setupMocks: func() {
				s.expectSealedJob(sealed, "sealed-ok", types.AgentJobStatusCompleted)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the agent has no encryption key, the sealed job fails and does not run",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("sealed-none"))
			},
			setupMocks: func() {
				s.expectSealedJob(sealed, "sealed-none", types.AgentJobStatusFailed)
				// An enrolled agent with no encryption key.
				noXKey := pki.New(memfs.New(), "/tmp/pki", "agent")
				s.Require().NoError(noXKey.LoadOrGenerate(context.Background()))
				noXKey.SetControllerPublicKey(sealed.controllerPub)
				agent.SetAgentPKIManager(s.testAgent, noXKey)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when signed job data is processed it answers as completed",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("signed-job-ok"))
			},
			setupMocks: func() {
				s.enrolled(sealed.controllerPub)
				payload := []byte(
					`{"id":"signed-job-ok","subject":"jobs.query.host.test-agent","operation":{"type":"network.ping.do","data":{"address":"1.1.1.1"}}}`,
				)
				envelopeJSON, err := json.Marshal(job.SignedEnvelope{
					Payload:     payload,
					Signature:   pki.Sign(sealed.controllerPriv, payload),
					Fingerprint: "SHA256:ctrl",
				})
				s.Require().NoError(err)

				s.expectNotAnswered("signed-job-ok")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.signed-job-ok").
					Return(envelopeJSON, nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "signed-job-ok", types.AgentJobStatusAcknowledged, gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "signed-job-ok", types.AgentJobStatusStarted, gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "signed-job-ok", types.AgentJobStatusCompleted, gomock.Any(), gomock.Any()).
					Return(nil)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "signed-job-ok", gomock.Any(), gomock.Any(), types.AgentJobStatusCompleted, "", gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when signed job data has a signature that is not valid it fails",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("bad-sig-job"))
			},
			setupMocks: func() {
				s.enrolled(sealed.controllerPub)
				envelopeJSON, err := json.Marshal(job.SignedEnvelope{
					Payload: []byte(
						`{"id":"bad-sig-job","subject":"jobs.query.host.test-agent","operation":{"type":"network.ping.do","data":{"address":"1.1.1.1"}}}`,
					),
					Signature: []byte(
						"bad-signature-data-that-is-at-least-64-bytes-long-for-ed25519!!!",
					),
					Fingerprint: "SHA256:bad",
				})
				s.Require().NoError(err)

				s.expectNotAnswered("bad-sig-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.bad-sig-job").
					Return(envelopeJSON, nil)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "job signature verification failed")
			},
		},
		{
			name: "when the agent has not completed enrollment it refuses distinctly",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("not-enrolled-job"))
			},
			setupMocks: func() {
				// No controller public key: the agent is pending, not
				// enrolled.
				m := pki.New(memfs.New(), "/tmp/pki", "agent")
				s.Require().NoError(m.LoadOrGenerate(context.Background()))
				agent.SetAgentPKIManager(s.testAgent, m)
				payload := []byte(
					`{"id":"not-enrolled-job","subject":"jobs.query.host.test-agent","operation":{"type":"network.ping.do","data":{"address":"1.1.1.1"}}}`,
				)
				envelopeJSON, err := json.Marshal(job.SignedEnvelope{
					Payload:     payload,
					Signature:   pki.Sign(sealed.controllerPriv, payload),
					Fingerprint: "SHA256:ctrl",
				})
				s.Require().NoError(err)

				s.expectNotAnswered("not-enrolled-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.not-enrolled-job").
					Return(envelopeJSON, nil)
				// No WriteStatusEvent or WriteJobResponse: an agent that
				// is not enrolled refuses before it touches the operation,
				// distinctly from a bad signature.
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "no cached controller public key")
			},
		},
		{
			name: "when job data is not a signed envelope it refuses distinctly",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("unwrapped-job"))
			},
			setupMocks: func() {
				// Plain job data with no signature: PKI is on, so the
				// agent refuses it for its missing envelope, and does not
				// parse it.
				s.enrolled(sealed.controllerPub)
				s.expectNotAnswered("unwrapped-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.unwrapped-job").
					Return([]byte(`{"id":"unwrapped-job","subject":"jobs.query.host.test-agent","operation":{"type":"network.ping.do","data":{"address":"1.1.1.1"}}}`), nil)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "job data is not a signed envelope")
			},
		},
		{
			// No status event and no response: the operation does not run.
			name: "when the signed ID is not the job of the notification, the job does not run",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return refusedMsg(ctrl, "jobs.query.host.test-agent", "new-job",
					"job id does not match the notification")
			},
			setupMocks: func() {
				s.expectNotAnswered("new-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.new-job").
					Return(signedJob(`{"id":"old-job","subject":"jobs.query.host.test-agent","operation":{"type":"network.ping.do","data":{"address":"192.0.2.1"}}}`), nil)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, agent.ErrJobNotBound)
				s.ErrorContains(err, `signed id "old-job", job key "new-job"`)
			},
		},
		{
			name: "when the signed subject is of a different host, the job does not run, and its span has the reason",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return refusedMsg(ctrl, "jobs.modify.host.test-agent", "other-host-job",
					"job subject does not match the notification")
			},
			setupMocks: func() {
				previous := otel.GetTracerProvider()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(refused)),
				)
				s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
				agent.ExportIdentityAttrs(s.testAgent, "web-01", "abc123", nil)

				s.expectNotAnswered("other-host-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.other-host-job").
					Return(signedJob(`{"id":"other-host-job","subject":"jobs.modify.host.db_01","operation":{"type":"network.ping.do","data":{"address":"192.0.2.1"}}}`), nil)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, agent.ErrJobNotBound)
				s.ErrorContains(err, `signed subject "jobs.modify.host.db_01"`)
				spans := refused.Ended()
				s.Require().Len(spans, 1)
				s.Equal("job.process", spans[0].Name())
				s.Equal(codes.Error, spans[0].Status().Code)
				s.Equal(err.Error(), spans[0].Status().Description)
				got := attrs(spans[0].Attributes())
				s.Equal("other-host-job", got["job.id"])
				s.Equal("web-01", got["osapi.agent.hostname"])
				s.Equal("abc123", got["osapi.agent.machine_id"])
				s.NotContains(got, "job.status")
			},
		},
		{
			name: "when the signed job has no subject, the job does not run",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return refusedMsg(ctrl, "jobs.query._any", "no-subject-job",
					"job subject does not match the notification")
			},
			setupMocks: func() {
				s.expectNotAnswered("no-subject-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.no-subject-job").
					Return(signedJob(`{"id":"no-subject-job","operation":{"type":"network.ping.do","data":{"address":"192.0.2.1"}}}`), nil)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, agent.ErrJobNotBound)
			},
		},
		{
			// A retry is a new job with its own ID and the subject of its
			// own target, as CreateJob writes it.
			name: "when the job is a retry of an old one, it runs",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.modify._any", []byte("retry-job"))
			},
			setupMocks: func() {
				expectCompleted("retry-job", `{
					"id": "retry-job",
					"subject": "jobs.modify._any",
					"target": "_any",
					"status_history": [{"status": "submitted"}],
					"operation": {"type": "network.ping.do", "data": {"address": "192.0.2.1"}}
				}`)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the job is to a machine ID in a namespace, it runs",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "osapi.jobs.query.host.m_0001", []byte("machine-job"))
			},
			setupMocks: func() {
				expectCompleted("machine-job", `{
					"id": "machine-job",
					"subject": "osapi.jobs.query.host.m_0001",
					"target": "web-01",
					"operation": {"type": "network.ping.do", "data": {"address": "192.0.2.1"}}
				}`)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			// No status event and no response: the consumer gives the job
			// back, and NATS gives it to another agent.
			name: "when a job of _any comes while the agent drains, it gives the job back, and its span has the reason",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query._any", []byte("any-drained"))
			},
			setupMocks: func() {
				previous := otel.GetTracerProvider()
				otel.SetTracerProvider(
					sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(givenBack)),
				)
				s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
				state(types.AgentDraining)
				s.expectNotAnswered("any-drained")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.any-drained").
					Return(signedJob(`{"id":"any-drained","subject":"jobs.query._any","operation":{"type":"network.ping.do","data":{"address":"192.0.2.1"}}}`), nil)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, agent.ErrGivenBack)
				s.ErrorContains(err, "the agent is draining")
				spans := givenBack.Ended()
				s.Require().Len(spans, 1)
				s.Equal(codes.Unset, spans[0].Status().Code)
				s.Require().Len(spans[0].Events(), 1)
				s.Equal("job.given_back", spans[0].Events()[0].Name)
				s.Equal(
					"the agent is draining",
					attrs(spans[0].Events()[0].Attributes)["job.reason"],
				)
			},
		},
		{
			name: "when a job of _any comes while the agent is cordoned, it gives the job back",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.modify._any", []byte("any-cordoned"))
			},
			setupMocks: func() {
				state(types.AgentCordoned)
				s.expectNotAnswered("any-cordoned")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.any-cordoned").
					Return(signedJob(`{"id":"any-cordoned","subject":"jobs.modify._any","operation":{"type":"network.ping.do","data":{"address":"192.0.2.1"}}}`), nil)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, agent.ErrGivenBack)
				s.ErrorContains(err, "the agent is cordoned")
			},
		},
		{
			name: "when a job of _any is of an operation that the agent does not have, it gives the job back",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query._any", []byte("any-unknown"))
			},
			setupMocks: func() {
				s.expectNotAnswered("any-unknown")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.any-unknown").
					Return(signedJob(`{"id":"any-unknown","subject":"jobs.query._any","operation":{"type":"acme.hello.get","data":{}}}`), nil)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, agent.ErrGivenBack)
				s.ErrorContains(err, "unsupported job category: acme")
			},
		},
		{
			name: "when the agent is cordoned for its upgrade, it skips a job that a person sent",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("person-job"))
			},
			setupMocks: func() {
				state(types.AgentDraining)
				agent.SetAgentCordoned(s.testAgent, true)
				s.T().Cleanup(func() { agent.SetAgentCordoned(s.testAgent, false) })
				s.expectNotAnswered("person-job")
				s.mockJobClient.EXPECT().
					GetJobData(gomock.Any(), "jobs.person-job").
					Return(signedJob(`{
						"id": "person-job",
						"subject": "jobs.query.host.test-agent",
						"operation": {
							"type": "network.ping.do", "requested_by": "ops@example.com",
							"data": {"address": "192.0.2.1"}
						}
					}`), nil)
				s.mockJobClient.EXPECT().
					WriteStatusEvent(gomock.Any(), "person-job", gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(3)
				s.mockJobClient.EXPECT().
					WriteJobResponse(gomock.Any(), "person-job", gomock.Any(), gomock.Any(),
						types.AgentJobStatusSkipped,
						"the host is cordoned for its upgrade: send the job again when its agent is Ready",
						gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the agent is cordoned for its upgrade, it runs a job of the system",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("system-job"))
			},
			setupMocks: func() {
				state(types.AgentDraining)
				agent.SetAgentCordoned(s.testAgent, true)
				s.T().Cleanup(func() { agent.SetAgentCordoned(s.testAgent, false) })
				expectCompleted("system-job", `{
					"id": "system-job",
					"subject": "jobs.query.host.test-agent",
					"operation": {"type": "network.ping.do", "data": {"address": "192.0.2.1"}}
				}`)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			// The agent gives back only a job of _any: the job of its
			// machine ID is for it, and waits for it.
			name: "when the agent is cordoned, a job to its machine ID runs",
			setupMsg: func(ctrl *gomock.Controller) jetstream.Msg {
				return newTestMsg(ctrl, "jobs.query.host.test-agent", []byte("direct-cordoned"))
			},
			setupMocks: func() {
				state(types.AgentCordoned)
				expectCompleted("direct-cordoned", `{
					"id": "direct-cordoned",
					"subject": "jobs.query.host.test-agent",
					"operation": {"type": "network.ping.do", "data": {"address": "192.0.2.1"}}
				}`)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			handle := tt.handle
			if handle == nil {
				handle = func() error {
					return agent.ExportHandleJobMessage(
						context.Background(),
						s.testAgent,
						tt.setupMsg(s.mockCtrl),
					)
				}
			}
			tt.validateFunc(handle())
		})
	}
}

func (s *HandlerPublicTestSuite) TestExtractChanged() {
	tests := []struct {
		name         string
		data         json.RawMessage
		validateFunc func(*bool)
	}{
		{
			name: "when empty data returns nil",
			data: nil,
			validateFunc: func(got *bool) {
				s.Equal((*bool)(nil), got)
			},
		},
		{
			name: "when invalid JSON returns nil",
			data: json.RawMessage(`not json`),
			validateFunc: func(got *bool) {
				s.Equal((*bool)(nil), got)
			},
		},
		{
			name: "when changed key missing returns nil",
			data: json.RawMessage(`{"success":true}`),
			validateFunc: func(got *bool) {
				s.Equal((*bool)(nil), got)
			},
		},
		{
			name: "when changed is non-bool returns nil",
			data: json.RawMessage(`{"changed":"yes"}`),
			validateFunc: func(got *bool) {
				s.Equal((*bool)(nil), got)
			},
		},
		{
			name: "when changed is true returns true",
			data: json.RawMessage(`{"changed":true}`),
			validateFunc: func(got *bool) {
				s.Equal(ptr.To(true), got)
			},
		},
		{
			name: "when changed is false returns false",
			data: json.RawMessage(`{"changed":false}`),
			validateFunc: func(got *bool) {
				s.Equal(ptr.To(false), got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := agent.ExportExtractChanged(tt.data)

			tt.validateFunc(got)
		})
	}
}

func (s *HandlerPublicTestSuite) TestUnwrapJobEnvelope() {
	// Generate a keypair for signing.
	controllerPub, controllerPriv, err := pki.GenerateKey()
	s.Require().NoError(err)

	tests := []struct {
		name         string
		setupPKI     func() *pki.Manager
		data         func() []byte
		expectError  bool
		errorMsg     string
		validateFunc func(string)
	}{
		{
			name: "when the agent has no keys refuses each job",
			setupPKI: func() *pki.Manager {
				return nil
			},
			data: func() []byte {
				return signedJob(`{"id":"test"}`)
			},
			expectError: true,
			errorMsg:    "agent not enrolled",
		},
		{
			name: "when valid signed envelope with correct controller key",
			setupPKI: func() *pki.Manager {
				m := pki.New(memfs.New(), "/tmp/pki", "agent")
				s.Require().NoError(m.LoadOrGenerate(context.Background()))
				m.SetControllerPublicKey(controllerPub)
				return m
			},
			data: func() []byte {
				payload := []byte(`{"id":"signed-test"}`)
				sig := pki.Sign(controllerPriv, payload)
				envelope := job.SignedEnvelope{
					Payload:     payload,
					Signature:   sig,
					Fingerprint: "SHA256:controller-fp",
				}
				data, err := json.Marshal(envelope)
				s.Require().NoError(err)
				return data
			},
			expectError: false,
			validateFunc: func(got string) {
				s.Equal(`{"id":"signed-test"}`, got)
			},
		},
		{
			name: "when signed envelope with invalid signature",
			setupPKI: func() *pki.Manager {
				m := pki.New(memfs.New(), "/tmp/pki", "agent")
				s.Require().NoError(m.LoadOrGenerate(context.Background()))
				m.SetControllerPublicKey(controllerPub)
				return m
			},
			data: func() []byte {
				payload := []byte(`{"id":"bad-sig"}`)
				envelope := job.SignedEnvelope{
					Payload: payload,
					Signature: []byte(
						"invalid-signature-data-that-is-long-enough-for-ed25519-64-bytes!!",
					),
					Fingerprint: "SHA256:bad-fp",
				}
				data, err := json.Marshal(envelope)
				s.Require().NoError(err)
				return data
			},
			expectError: true,
			errorMsg:    "invalid controller signature",
			validateFunc: func(got string) {
				s.Equal("", got)
			},
		},
		{
			name: "when signed envelope without cached controller key is rejected distinctly",
			setupPKI: func() *pki.Manager {
				m := pki.New(memfs.New(), "/tmp/pki", "agent")
				s.Require().NoError(m.LoadOrGenerate(context.Background()))
				// No controller public key: the agent has not enrolled.
				return m
			},
			data: func() []byte {
				payload := []byte(`{"id":"no-ctrl-key"}`)
				sig := pki.Sign(controllerPriv, payload)
				envelope := job.SignedEnvelope{
					Payload:     payload,
					Signature:   sig,
					Fingerprint: "SHA256:controller-fp",
				}
				data, err := json.Marshal(envelope)
				s.Require().NoError(err)
				return data
			},
			expectError: true,
			errorMsg:    "no cached controller public key",
			validateFunc: func(got string) {
				s.Equal("", got)
			},
		},
		{
			name: "when raw JSON with PKI enabled is rejected as unsigned",
			setupPKI: func() *pki.Manager {
				m := pki.New(memfs.New(), "/tmp/pki", "agent")
				s.Require().NoError(m.LoadOrGenerate(context.Background()))
				m.SetControllerPublicKey(controllerPub)
				return m
			},
			data: func() []byte {
				return []byte(
					`{"id":"raw-job","operation":{"type":"network.ping.do","data":{"address":"1.1.1.1"}}}`,
				)
			},
			expectError: true,
			errorMsg:    "not a signed envelope",
			validateFunc: func(got string) {
				s.Equal("", got)
			},
		},
		{
			name: "when invalid JSON with PKI enabled is rejected as unsigned",
			setupPKI: func() *pki.Manager {
				m := pki.New(memfs.New(), "/tmp/pki", "agent")
				s.Require().NoError(m.LoadOrGenerate(context.Background()))
				return m
			},
			data: func() []byte {
				return []byte(`not json at all`)
			},
			expectError: true,
			errorMsg:    "not a signed envelope",
			validateFunc: func(got string) {
				s.Equal("", got)
			},
		},
		{
			name: "when signed with the previous controller key during rotation grace",
			setupPKI: func() *pki.Manager {
				m := pki.New(memfs.New(), "/tmp/pki", "agent")
				s.Require().NoError(m.LoadOrGenerate(context.Background()))
				// Simulate a rotation: controllerPub is now "previous",
				// and a freshly generated key is current.
				m.SetControllerPublicKey(controllerPub)
				newPub, _, genErr := pki.GenerateKey()
				s.Require().NoError(genErr)
				m.RotateControllerKey(newPub)
				return m
			},
			data: func() []byte {
				payload := []byte(`{"id":"rotation-grace"}`)
				// Signed with the now-previous key.
				sig := pki.Sign(controllerPriv, payload)
				envelope := job.SignedEnvelope{
					Payload:     payload,
					Signature:   sig,
					Fingerprint: "SHA256:controller-fp",
				}
				data, err := json.Marshal(envelope)
				s.Require().NoError(err)
				return data
			},
			expectError: false,
			validateFunc: func(got string) {
				s.Equal(`{"id":"rotation-grace"}`, got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			pkiMgr := tt.setupPKI()
			agent.SetAgentPKIManager(s.testAgent, pkiMgr)
			defer agent.SetAgentPKIManager(s.testAgent, nil)

			data := tt.data()
			result, err := agent.ExportUnwrapJobEnvelope(s.testAgent, data)

			if tt.expectError {
				s.Error(err)
				if tt.errorMsg != "" {
					s.Contains(err.Error(), tt.errorMsg)
				}
				return
			}

			s.NoError(err)
			tt.validateFunc(string(result))
		})
	}
}

// TestKeepAliveInterval is the keepalive of a job: it pings before the
// server delivers the job again, which with a back_off is back_off[0], not
// ack_wait.
func (s *HandlerPublicTestSuite) TestKeepAliveInterval() {
	tests := []struct {
		name     string
		consumer config.AgentConsumer
		want     time.Duration
		wantErr  string
	}{
		{
			name:     "when there is no back_off, half of ack_wait",
			consumer: config.AgentConsumer{AckWait: "2m"},
			want:     time.Minute,
		},
		{
			name: "when back_off is shorter than ack_wait, half of its shortest entry",
			consumer: config.AgentConsumer{
				AckWait: "2m",
				BackOff: []string{"30s", "2m", "5m"},
			},
			want: 15 * time.Second,
		},
		{
			name:     "when back_off is longer than ack_wait, half of ack_wait",
			consumer: config.AgentConsumer{AckWait: "20s", BackOff: []string{"30s"}},
			want:     10 * time.Second,
		},
		{
			name:     "when an entry does not parse, it is not the wait",
			consumer: config.AgentConsumer{AckWait: "2m", BackOff: []string{"soon", "0s", "40s"}},
			want:     20 * time.Second,
		},
		{
			name:     "when ack_wait does not parse, returns its error",
			consumer: config.AgentConsumer{AckWait: "soon"},
			wantErr:  "agent.consumer.ack_wait:",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, err := agent.ExportKeepAliveInterval(tt.consumer)
			if tt.wantErr != "" {
				s.ErrorContains(err, tt.wantErr)

				return
			}
			s.NoError(err)
			s.Equal(tt.want, got)
		})
	}
}

// TestJobDeadline is the longest that a job runs: it outlasts each bound of
// the work inside the job, so it never stops a root call in its runtime.
func (s *HandlerPublicTestSuite) TestJobDeadline() {
	tests := []struct {
		name         string
		broker       string
		exec         string
		timeout      time.Duration
		declare      func()
		validateFunc func(time.Duration, error)
	}{
		{
			name:   "when agent.broker.runtime is the longest bound, it and the grace",
			broker: "100h",
			exec:   "1s",
			validateFunc: func(got time.Duration, err error) {
				s.NoError(err)
				s.Equal(100*time.Hour+2*privileged.StopGrace, got)
			},
		},
		{
			name:   "when agent.exec.timeout is the longest bound, it and the grace",
			broker: "1s",
			exec:   "200h",
			validateFunc: func(got time.Duration, err error) {
				s.NoError(err)
				s.Equal(200*time.Hour+2*privileged.StopGrace, got)
			},
		},
		{
			name:   "when a declared runtime is the longest bound, it and the grace",
			broker: "1s",
			exec:   "1s",
			declare: func() {
				behavior.Register(behavior.Define("longcall", "Runs long", behavior.Node,
					behavior.Root("sleep").MaxRuntime(300*time.Hour)))
				s.T().Cleanup(func() { behavior.Unregister("longcall") })
			},
			validateFunc: func(got time.Duration, err error) {
				s.NoError(err)
				s.Equal(300*time.Hour+2*privileged.StopGrace, got)
			},
		},
		{
			name:   "when the runtime of a step is the longest bound, it and the grace",
			broker: "1s",
			exec:   "1s",
			declare: func() {
				behavior.Register(behavior.Define(
					"longstep",
					"Runs long",
					behavior.Node,
					behavior.Privileged("long", func(context.Context, any, struct{}) (struct{}, error) {
						return struct{}{}, nil
					}).
						MaxRuntime(400*time.Hour),
				))
				s.T().Cleanup(func() { behavior.Unregister("longstep") })
			},
			validateFunc: func(got time.Duration, err error) {
				s.NoError(err)
				s.Equal(400*time.Hour+2*privileged.StopGrace, got)
			},
		},
		{
			name:    "when a test sets the timeout, the timeout",
			broker:  "100h",
			timeout: time.Second,
			validateFunc: func(got time.Duration, err error) {
				s.NoError(err)
				s.Equal(time.Second, got)
			},
		},
		{
			name:   "when agent.broker.runtime does not parse, an error",
			broker: "soon",
			exec:   "1s",
			validateFunc: func(_ time.Duration, err error) {
				s.ErrorContains(err, "agent.broker.runtime")
			},
		},
		{
			name:   "when agent.exec.timeout does not parse, an error",
			broker: "1s",
			exec:   "soon",
			validateFunc: func(_ time.Duration, err error) {
				s.ErrorContains(err, "agent.exec.timeout")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			cfg := s.appConfig
			cfg.Agent.Broker.Runtime = tt.broker
			cfg.Agent.Exec.Timeout = tt.exec
			agent.SetAgentAppConfig(s.testAgent, cfg)
			if tt.timeout > 0 {
				agent.SetJobTimeoutFn(tt.timeout)
			}
			if tt.declare != nil {
				tt.declare()
			}

			got, err := agent.ExportJobDeadline(s.testAgent)
			tt.validateFunc(got, err)
		})
	}
}

// TestRedeliverLater is the wait before NATS delivers a job again after an
// error that a later delivery can fix: the back_off entry of the delivery,
// not a Nak with no delay.
func (s *HandlerPublicTestSuite) TestRedeliverLater() {
	backOff := config.AgentConsumer{AckWait: "2m", BackOff: []string{"30s", "2m"}}
	tests := []struct {
		name      string
		consumer  config.AgentConsumer
		delivered uint64
		metaErr   error
		nakErr    error
		// live runs the row on a NATS server of the test, which delivers the
		// job again: a mock cannot show when NATS does.
		live bool
		// delay is the delay of the Nak, and wait is the wait of the event
		// and of the next delivery. wantErr is the error of a setting that
		// does not parse, which sends no Nak and no event.
		delay   time.Duration
		wait    time.Duration
		wantErr string
	}{
		{
			name:      "when there is no back_off, ack_wait",
			consumer:  config.AgentConsumer{AckWait: "2m"},
			delivered: 3,
			delay:     2 * time.Minute,
			wait:      2 * time.Minute,
		},
		{
			name:      "when it is the first delivery, the first back_off entry",
			consumer:  backOff,
			delivered: 1,
			delay:     30 * time.Second,
			wait:      30 * time.Second,
		},
		{
			name:      "when it is the second delivery, the second back_off entry",
			consumer:  backOff,
			delivered: 2,
			delay:     30 * time.Second,
			wait:      2 * time.Minute,
		},
		{
			name:      "when the deliveries pass the list, the last back_off entry",
			consumer:  backOff,
			delivered: 5,
			delay:     30 * time.Second,
			wait:      2 * time.Minute,
		},
		{
			name:     "when the metadata does not read, the first back_off entry",
			consumer: backOff,
			metaErr:  errors.New("no reply subject"),
			delay:    30 * time.Second,
			wait:     30 * time.Second,
		},
		{
			name:      "when the Nak fails, the error of the job",
			consumer:  config.AgentConsumer{AckWait: "2m"},
			delivered: 1,
			nakErr:    errors.New("nats: connection closed"),
			delay:     2 * time.Minute,
			wait:      2 * time.Minute,
		},
		{
			name:      "when NATS delivers the job again, after the back_off entry of the delivery",
			consumer:  config.AgentConsumer{AckWait: "1s", BackOff: []string{"100ms", "1s"}},
			delivered: 2,
			live:      true,
			wait:      time.Second,
		},
		{
			name:      "when ack_wait does not parse, no Nak and the error",
			consumer:  config.AgentConsumer{AckWait: "soon"},
			delivered: 1,
			wantErr:   "agent.consumer.ack_wait",
		},
		{
			name:      "when the first back_off entry does not parse, no Nak and the error",
			consumer:  config.AgentConsumer{AckWait: "2m", BackOff: []string{"soon", "2m"}},
			delivered: 2,
			wantErr:   "agent.consumer.back_off",
		},
		{
			name:      "when the back_off entry of the delivery does not parse, no Nak and the error",
			consumer:  config.AgentConsumer{AckWait: "2m", BackOff: []string{"30s", "soon"}},
			delivered: 2,
			wantErr:   "agent.consumer.back_off",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			cfg := s.appConfig
			cfg.Agent.Consumer = tt.consumer
			agent.SetAgentAppConfig(s.testAgent, cfg)
			var msg jetstream.Msg
			var next func() time.Time
			if tt.live {
				msg, next = s.delivery(tt.consumer, tt.delivered)
			} else {
				m := agentmocks.NewMockMsg(s.mockCtrl)
				m.EXPECT().
					Metadata().
					Return(&jetstream.MsgMetadata{NumDelivered: tt.delivered}, tt.metaErr).
					AnyTimes()
				if tt.wantErr == "" {
					m.EXPECT().NakWithDelay(tt.delay).Return(tt.nakErr)
				}
				msg = m
			}
			recorder := tracetest.NewSpanRecorder()
			ctx, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)).
				Tracer("test").Start(context.Background(), "job.process")
			jobErr := errors.New("job not found")

			gaveBack := time.Now()
			err := agent.ExportRedeliverLater(ctx, s.testAgent, msg, jobErr)
			span.End()

			events := recorder.Ended()[0].Events()
			if tt.wantErr != "" {
				s.ErrorIs(err, jobErr)
				s.ErrorContains(err, tt.wantErr)
				s.Empty(events)

				return
			}
			s.Equal(jobErr, err)
			s.Require().Len(events, 1)
			s.Equal("job.redelivery_delayed", events[0].Name)
			s.Equal(
				attribute.Int64("job.delay_ms", tt.wait.Milliseconds()),
				events[0].Attributes[0],
			)
			if next != nil {
				// A Nak with the entry as its delay, in place of back_off[0],
				// makes NATS wait the entry less back_off[0] more: 1.9s.
				took := next().Sub(gaveBack)
				s.GreaterOrEqual(took, tt.wait)
				s.Less(took, tt.wait+tt.wait/2)
			}
		})
	}
}

// delivery is delivery n of a job on a consumer of c, on a NATS server of the
// test, and a func that waits for the next delivery and gives its time.
func (s *HandlerPublicTestSuite) delivery(
	c config.AgentConsumer,
	n uint64,
) (jetstream.Msg, func() time.Time) {
	opts := natstest.DefaultTestOptions
	opts.Port = -1
	opts.JetStream = true
	opts.StoreDir = s.T().TempDir()
	srv := natstest.RunServer(&opts)
	s.T().Cleanup(srv.Shutdown)
	nc, err := nats.Connect(srv.ClientURL())
	s.Require().NoError(err)
	s.T().Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	s.Require().NoError(err)
	ctx := context.Background()
	_, err = js.CreateStream(
		ctx,
		jetstream.StreamConfig{Name: "JOBS", Subjects: []string{"jobs.>"}},
	)
	s.Require().NoError(err)
	ackWait, err := time.ParseDuration(c.AckWait)
	s.Require().NoError(err)
	backOff := make([]time.Duration, 0, len(c.BackOff))
	for _, b := range c.BackOff {
		d, err := time.ParseDuration(b)
		s.Require().NoError(err)
		backOff = append(backOff, d)
	}
	cons, err := js.CreateOrUpdateConsumer(ctx, "JOBS", jetstream.ConsumerConfig{
		Durable:    "agent",
		AckPolicy:  jetstream.AckExplicitPolicy,
		AckWait:    ackWait,
		BackOff:    backOff,
		MaxDeliver: 10,
	})
	s.Require().NoError(err)
	_, err = js.Publish(ctx, "jobs.query.host.test-agent", []byte("test-job"))
	s.Require().NoError(err)
	fetch := func() jetstream.Msg {
		msg, err := cons.Next(jetstream.FetchMaxWait(5 * time.Second))
		s.Require().NoError(err)

		return msg
	}
	// A Nak with no delay gives the next delivery at once.
	msg := fetch()
	for range n - 1 {
		s.Require().NoError(msg.Nak())
		msg = fetch()
	}

	return msg, func() time.Time {
		fetch()

		return time.Now()
	}
}

func (s *HandlerPublicTestSuite) TestStartInProgressKeepAlive() {
	tests := []struct {
		name         string
		inProgressFn func() error
		// ackWait is the ack_wait of the consumer of a row with no interval
		// of its own: the keepalive takes its interval from it.
		ackWait      string
		validateFunc func(calls *atomic.Int32)
	}{
		{
			name:         "when the operation outlives the interval it extends the ack deadline",
			inProgressFn: func() error { return nil },
			validateFunc: func(calls *atomic.Int32) {
				s.GreaterOrEqual(calls.Load(), int32(1))
			},
		},
		{
			name:         "when stopped no further InProgress calls are made",
			inProgressFn: func() error { return nil },
			validateFunc: func(calls *atomic.Int32) {
				// stop() waits until the keepalive goroutine exits: no call
				// comes after it, in some intervals on the clock of the
				// bubble.
				afterStop := calls.Load()
				time.Sleep(30 * time.Millisecond)
				synctest.Wait()
				s.Equal(afterStop, calls.Load())
			},
		},
		{
			name:         "when ack_wait does not parse there is no keepalive",
			inProgressFn: func() error { return nil },
			ackWait:      "soon",
			validateFunc: func(calls *atomic.Int32) {
				s.Zero(calls.Load())
			},
		},
		{
			name:         "when InProgress fails the keepalive logs and keeps ticking",
			inProgressFn: func() error { return errors.New("ack deadline extend failed") },
			validateFunc: func(calls *atomic.Int32) {
				s.GreaterOrEqual(calls.Load(), int32(1))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			agent.SetInProgressInterval(5 * time.Millisecond)
			if tt.ackWait != "" {
				agent.SetInProgressInterval(0)
				cfg := s.appConfig
				cfg.Agent.Consumer.AckWait = tt.ackWait
				agent.SetAgentAppConfig(s.testAgent, cfg)
			}

			// The bubble has its own clock: a wait moves it on at once,
			// and synctest.Wait returns when the keepalive goroutine waits
			// or has returned. Each channel that the row waits on is made
			// in the bubble.
			synctest.Test(s.T(), func(*testing.T) {
				var calls atomic.Int32
				first := make(chan struct{})
				var once sync.Once
				mockMsg := agentmocks.NewMockMsg(s.mockCtrl)
				mockMsg.EXPECT().InProgress().DoAndReturn(func() error {
					calls.Add(1)
					once.Do(func() { close(first) })

					return tt.inProgressFn()
				}).AnyTimes()

				stop := agent.ExportStartInProgressKeepAlive(
					context.Background(),
					s.testAgent,
					mockMsg,
				)
				if tt.ackWait == "" {
					select {
					case <-first:
					case <-time.After(5 * time.Second):
						s.Fail("the keepalive made no InProgress call")
					}
				}
				// The stop comes at a tick: the keepalive can take the tick
				// or the stop, and stop() must wait until it returns.
				time.Sleep(5 * time.Millisecond)
				stop()

				tt.validateFunc(&calls)
			})
		})
	}
}

func (s *HandlerPublicTestSuite) TestKeepAlive() {
	tests := []struct {
		name      string
		cancelCtx bool
		closeStop bool
	}{
		{name: "when the context is canceled it returns with no call", cancelCtx: true},
		{name: "when stop is closed it returns with no call", closeStop: true},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// No InProgress call is expected: the mock fails on one.
			mockMsg := agentmocks.NewMockMsg(s.mockCtrl)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancelCtx {
				cancel()
			}
			stop := make(chan struct{})
			if tt.closeStop {
				close(stop)
			}

			// Only one of the two is ready, so the loop takes that case.
			agent.ExportKeepAlive(ctx, s.testAgent, mockMsg, time.Hour, stop)
		})
	}
}

func TestHandlerPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HandlerPublicTestSuite))
}

func (s *HandlerPublicTestSuite) TestClassifyProviderError() {
	tests := []struct {
		name string
		err  error
		want job.ErrorCode
	}{
		{
			name: "a thing the host does not have",
			err:  fmt.Errorf(`user "nobody": %w`, provider.ErrNotFound),
			want: job.ErrorCodeNotFound,
		},
		{
			name: "a thing osapi did not deploy",
			err:  fmt.Errorf("schedule %q: %w", "backup", provider.ErrNotManaged),
			want: job.ErrorCodeNotManaged,
		},
		{
			name: "a program the host does not have",
			err:  fmt.Errorf("package %q: %w", "nginx", provider.ErrNotInstalled),
			want: job.ErrorCodeNotInstalled,
		},
		{
			name: "an input the host refuses",
			err:  fmt.Errorf("/tmp: a directory, not a file: %w", provider.ErrInvalid),
			want: job.ErrorCodeInvalid,
		},
		{
			name: "an operation this OS family does not have",
			err:  fmt.Errorf("timezone: %w", provider.ErrUnsupported),
			want: job.ErrorCodeUnsupported,
		},
		{
			name: "a failure with no cause the API distinguishes",
			err:  errors.New("apt-get returned 100"),
			want: "",
		},
		{
			name: "a cause wrapped two errors deep",
			err:  fmt.Errorf("get user: %w", fmt.Errorf("read passwd: %w", provider.ErrNotFound)),
			want: job.ErrorCodeNotFound,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, agent.ExportClassifyProviderError(tt.err))
		})
	}
}

// In order for `go test` to run this suite, we need to create
// a normal test function and pass our suite to suite.Run.

// TestOpenJob: a running agent opens a job sealed to its keys, also after
// a rotation moved the keys on disk.
func (s *HandlerPublicTestSuite) TestReadJob() {
	tests := []struct {
		name         string
		req          job.Request
		validateFunc func(read bool)
	}{
		{
			name: "when the method of the behavior reads, it is a read",
			req:  job.Request{Category: job.CategoryBehavior, Operation: "probe.get"},
			validateFunc: func(read bool) {
				s.True(read)
			},
		},
		{
			name: "when the method of the behavior writes, it is not",
			req:  job.Request{Category: job.CategoryBehavior, Operation: "probe.delete"},
			validateFunc: func(read bool) {
				s.False(read)
			},
		},
		{
			name: "when the behavior has no such method, it is not",
			req:  job.Request{Category: job.CategoryBehavior, Operation: "probe.status"},
			validateFunc: func(read bool) {
				s.False(read)
			},
		},
		{
			name: "when the binary has no such behavior, it is not",
			req:  job.Request{Category: job.CategoryBehavior, Operation: "nosuch.get"},
			validateFunc: func(read bool) {
				s.False(read)
			},
		},
		{
			name: "when the job is not a behavior, it is not",
			req:  job.Request{Category: "node", Operation: "probe.get"},
			validateFunc: func(read bool) {
				s.False(read)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.registerProbe()

			tc.validateFunc(agent.ExportReadJob(tc.req))
		})
	}
}

func (s *HandlerPublicTestSuite) TestOpenJob() {
	// sealedTo is a job sealed to the public encryption key pub.
	sealedTo := func(pub string) job.Request {
		sealer, err := seal.New("job-1")
		s.Require().NoError(err)
		key, err := sealer.KeyFor(pub)
		s.Require().NoError(err)

		return job.Request{
			JobID:      "job-1",
			SealedKeys: map[string]string{"m-1": key},
		}
	}
	// rotate moves new keys in place on disk, as osapi pki key rotate
	// does, and returns their public encryption key.
	rotate := func(fs avfs.VFS) string {
		disk := pki.New(fs, keyDir, "agent", pki.WithEncryptionKey())
		s.Require().NoError(disk.Load())
		next, err := disk.Next(context.Background())
		s.Require().NoError(err)
		s.Require().NoError(disk.Promote(context.Background(), next))

		return next.EncryptionPublicKey()
	}

	tests := []struct {
		name string
		// arrange changes the disk after the agent loaded its keys, and
		// returns the job to open.
		arrange      func(fs avfs.VFS, m *pki.Manager) job.Request
		validateFunc func(err error, before string, m *pki.Manager)
	}{
		{
			name: "a job sealed to the new key opens: the agent reads the new keys",
			arrange: func(fs avfs.VFS, _ *pki.Manager) job.Request {
				return sealedTo(rotate(fs))
			},
			validateFunc: func(err error, before string, m *pki.Manager) {
				s.Require().NoError(err)
				s.NotEqual(before, m.Fingerprint())
			},
		},
		{
			name: "a job sealed to the old key just before the rotation opens",
			arrange: func(fs avfs.VFS, m *pki.Manager) job.Request {
				req := sealedTo(m.EncryptionPublicKey())
				rotate(fs)

				return req
			},
			validateFunc: func(err error, _ string, _ *pki.Manager) {
				s.Require().NoError(err)
			},
		},
		{
			name: "a job sealed to a key that is neither does not open",
			arrange: func(fs avfs.VFS, _ *pki.Manager) job.Request {
				rotate(fs)
				other := pki.New(fs, "/other", "agent", pki.WithEncryptionKey())
				s.Require().NoError(other.LoadOrGenerate(context.Background()))

				return sealedTo(other.EncryptionPublicKey())
			},
			validateFunc: func(err error, _ string, _ *pki.Manager) {
				s.Error(err)
			},
		},
		{
			name: "keys that are gone from the disk: the agent keeps the keys it has",
			arrange: func(fs avfs.VFS, m *pki.Manager) job.Request {
				req := sealedTo(m.EncryptionPublicKey())
				s.Require().NoError(fs.Remove(keyDir + "/agent.pub"))

				return req
			},
			validateFunc: func(err error, _ string, _ *pki.Manager) {
				s.Require().NoError(err)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			fs := memfs.New()
			a := newTestAgent(newTestAgentParams{
				appFs:           fs,
				jobClient:       s.mockJobClient,
				streamName:      "test-stream",
				hostProvider:    hostMocks.NewDefaultMockProvider(s.mockCtrl),
				diskProvider:    diskMocks.NewDefaultMockProvider(s.mockCtrl),
				memoryProvider:  memoryMocks.NewDefaultMockProvider(s.mockCtrl),
				loadProvider:    loadMocks.NewDefaultMockProvider(s.mockCtrl),
				processProvider: processMocks.NewDefaultMockProvider(s.mockCtrl),
			})
			agent.SetAgentMachineID(a, "m-1")
			m := pki.New(fs, keyDir, "agent", pki.WithEncryptionKey())
			s.Require().NoError(m.LoadOrGenerate(context.Background()))
			agent.SetAgentPKIManager(a, m)
			before := m.Fingerprint()

			req := tt.arrange(fs, m)
			_, err := agent.ExportOpenJob(a, req)
			tt.validateFunc(err, before, m)
		})
	}
}

// traceAndCount records the spans of the row in spans, and the metrics of
// the agent in metrics.
func (s *HandlerPublicTestSuite) traceAndCount(
	spans *tracetest.SpanRecorder,
	metrics *sdkmetric.ManualReader,
) {
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	s.T().Cleanup(func() { otel.SetTracerProvider(previous) })
	s.testAgent.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics)))
}

// endedSpan is the span named name that recorder ended, or nil.
func endedSpan(
	recorder *tracetest.SpanRecorder,
	name string,
) sdktrace.ReadOnlySpan {
	for _, sp := range recorder.Ended() {
		if sp.Name() == name {
			return sp
		}
	}

	return nil
}

// processedByStatus is the count of osapi_jobs_processed_total by its label
// status.
func processedByStatus(
	reader *sdkmetric.ManualReader,
) map[string]int64 {
	var rm metricdata.ResourceMetrics
	_ = reader.Collect(context.Background(), &rm)
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != instruments.JobsProcessed.Name || !ok {
				continue
			}
			for _, dp := range sum.DataPoints {
				status, _ := dp.Attributes.Value("status")
				out[status.AsString()] += dp.Value
			}
		}
	}

	return out
}

// probeIO is the input and the output of the probe behavior.
type probeIO struct {
	Changed bool `json:"changed"`
}

// probe is a method of the probe behavior. The rows that use it replace the
// processor, so it does not run.
func probe(
	context.Context,
	any,
	probeIO,
) (probeIO, error) {
	return probeIO{}, nil
}

// probeItem is an item of the list of the probe behavior.
type probeItem struct {
	Name string `json:"name"`
}

// probeList is the list of the probe behavior. The rows that use it replace
// the processor, so it does not run.
func probeList(
	context.Context,
	any,
	probeIO,
) ([]probeItem, error) {
	return nil, nil
}

// registerProbe registers the probe behavior, with a read, a list and a
// write, for the row, as the agent finds the verb of a job in the registry.
// Other tests of the package empty the registry.
func (s *HandlerPublicTestSuite) registerProbe() {
	behavior.Register(behavior.Define("probe", "Finds nothing", behavior.Node,
		behavior.Read("get", probe),
		behavior.Read("list", probeList),
		behavior.Write("delete", probe),
	))
	s.T().Cleanup(behavior.Reset)
}

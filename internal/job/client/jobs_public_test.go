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
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	jobmocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type JobsPublicTestSuite struct {
	suite.Suite

	mockCtrl       *gomock.Controller
	mockNATSClient *jobmocks.MockNATSClient
	jobsClient     *client.Client
	ctx            context.Context
}

func (s *JobsPublicTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockNATSClient = jobmocks.NewMockNATSClient(s.mockCtrl)
	s.ctx = context.Background()

	opts := &client.Options{
		Timeout:        30 * time.Second,
		JobsBucket:     "jobs",
		StreamName:     "JOBS",
		RegistryBucket: "registry",
		TargetResolver: func(_ context.Context, target string) string {
			if target == "app-01" {
				return "m-1"
			}

			return target
		},
	}
	var err error
	s.jobsClient, err = newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)
}

func (s *JobsPublicTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *JobsPublicTestSuite) TearDownSubTest() {
	client.ResetSigningMarshalFn()
}

func (s *JobsPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		opts         *client.Options
		validateFunc func(*client.Client, error)
	}{
		{
			name: "nil options",
			opts: nil,
			validateFunc: func(c *client.Client, err error) {
				s.Error(err)
				s.Contains(err.Error(), "options cannot be nil")
				s.Nil(c)
			},
		},
		{
			name: "no jobs bucket",
			opts: &client.Options{},
			validateFunc: func(c *client.Client, err error) {
				s.Error(err)
				s.Contains(err.Error(), "jobs bucket cannot be empty")
				s.Nil(c)
			},
		},
		{
			name: "valid options",
			opts: &client.Options{
				JobsBucket: "jobs",
				Timeout:    30 * time.Second,
			},
			validateFunc: func(c *client.Client, err error) {
				s.NoError(err)
				s.NotNil(c)
				s.Equal(30*time.Second, client.TimeoutOf(c))
			},
		},
		{
			name: "no timeout waits the default, not zero",
			opts: &client.Options{JobsBucket: "jobs"},
			validateFunc: func(c *client.Client, err error) {
				s.Require().NoError(err)
				s.Equal(client.DefaultTimeout, client.TimeoutOf(c))
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(newTrusted(s.mockNATSClient, tt.opts))
		})
	}
}

func (s *JobsPublicTestSuite) TestGetJobStatus() {
	now := time.Now().Format(time.RFC3339)
	// responsesOf sets up job-p with no status events and the responses of
	// agent1 at their keys, which KVKeys lists in the order of keys. The job
	// is a broadcast, unless values has its record.
	responsesOf := func(keys []string, values map[string]string) {
		record, ok := values["jobs.job-p"]
		if !ok {
			record = `{"id":"job-p","subject":"jobs.modify._all",` +
				`"operation":{"type":"behavior.interface.create"},"created":"2024-01-01T00:00:00Z"}`
		}
		entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
		entry.EXPECT().Value().Return([]byte(record))
		s.mockNATSClient.EXPECT().KVGet(gomock.Any(), "jobs", "jobs.job-p").Return(entry, nil)
		s.mockNATSClient.EXPECT().
			KVKeys(gomock.Any(), "jobs", "status.job-p.>").
			Return([]string{}, nil)
		s.mockNATSClient.EXPECT().
			KVKeys(gomock.Any(), "jobs", "responses.job-p.>").
			Return(keys, nil)
		for _, key := range keys {
			resp := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
			resp.EXPECT().Value().Return([]byte(values[key]))
			s.mockNATSClient.EXPECT().KVGet(gomock.Any(), "jobs", key).Return(resp, nil)
		}
	}
	const pendingResp = `{"status":"pending","error":"pending: the rescue rolls it back",` +
		`"steps":[{"behavior":"netconfig","method":"update","changed":true,"duration_ms":4}]}`

	tests := []struct {
		name           string
		jobID          string
		expectedErr    string
		expectedStatus types.JobStatus
		expectedError  string
		agentCount     int
		responseCount  int
		setupMocks     func()
		validateFunc   func(qj *job.QueuedJob)
	}{
		{
			name:  "successful job status retrieval",
			jobID: "job-123",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(`{
					"id": "job-123",
					"status": "completed",
					"created": "2024-01-01T00:00:00Z",
					"subject": "jobs.query.host.server1",
					"operation": {"type": "node.hostname.get"}
				}`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-123").
					Return(mockEntry, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-123.>").
					Return([]string{}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-123.>").
					Return([]string{}, nil)
			},
			expectedStatus: "submitted",
		},
		{
			name:        "job not found",
			jobID:       "nonexistent",
			expectedErr: "job nonexistent: not found",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.nonexistent").
					Return(nil, jetstream.ErrKeyNotFound)
			},
		},
		{
			name:        "a failed read is the error, not a missing job",
			jobID:       "job-1",
			expectedErr: "read job job-1: nats: timeout",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(nil, errors.New("nats: timeout"))
			},
		},
		{
			name:        "invalid job data",
			jobID:       "job-invalid",
			expectedErr: "failed to parse job data",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(`invalid json`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-invalid").
					Return(mockEntry, nil)
			},
		},
		{
			name:        "the record of a different job",
			jobID:       "job-2",
			expectedErr: `the record is not of this job: signed id "job-1", job "job-2"`,
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"}}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(mockEntry, nil)
			},
		},
		{
			name:  "completed agent with response",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z","subject":"jobs.query.host.m_agent1"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.acknowledged.agent1.100",
						"status.job-1.started.agent1.200",
						"status.job-1.completed.agent1.300",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{
						"responses.job-1.agent1.400",
					}, nil)

				ackEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				ackEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"acknowledged","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.acknowledged.agent1.100").
					Return(ackEntry, nil)

				startEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				startEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"started","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.started.agent1.200").
					Return(startEntry, nil)

				compEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				compEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"completed","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.completed.agent1.300").
					Return(compEntry, nil)

				respEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				respEntry.EXPECT().Value().Return([]byte(
					`{"status":"completed","data":"eyJ0ZXN0IjogdHJ1ZX0="}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "responses.job-1.agent1.400").
					Return(respEntry, nil)
			},
			expectedStatus: "completed",
			agentCount:     1,
			responseCount:  1,
		},
		{
			name:  "completed agent response propagates changed to queued job",
			jobID: "job-changed",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-changed","operation":{"type":"file.deploy.execute"},"created":"2024-01-01T00:00:00Z","subject":"jobs.modify.host.m_agent1"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-changed").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-changed.>").
					Return([]string{
						"status.job-changed.completed.agent1.100",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-changed.>").
					Return([]string{
						"responses.job-changed.agent1.200",
					}, nil)

				compEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				compEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-changed","event":"completed","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-changed.completed.agent1.100").
					Return(compEntry, nil)

				respEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				respEntry.EXPECT().Value().Return([]byte(
					`{"status":"completed","data":"eyJ0ZXN0IjogdHJ1ZX0=","changed":true,"hostname":"agent1"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "responses.job-changed.agent1.200").
					Return(respEntry, nil)
			},
			expectedStatus: "completed",
			agentCount:     1,
			responseCount:  1,
			validateFunc: func(qj *job.QueuedJob) {
				s.NotNil(qj.Changed, "QueuedJob.Changed should be set from response")
				s.True(*qj.Changed)
			},
		},
		{
			name:  "failed agent with error",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.started.agent1.100",
						"status.job-1.failed.agent1.200",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				startEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				startEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"started","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.started.agent1.100").
					Return(startEntry, nil)

				failEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				failEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"failed","hostname":"agent1","timestamp":"%s","data":{"error":"disk full"}}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.failed.agent1.200").
					Return(failEntry, nil)
			},
			expectedStatus: "failed",
			expectedError:  "disk full",
			agentCount:     1,
		},
		{
			name:  "partial failure with multiple agents",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.completed.agent1.100",
						"status.job-1.failed.agent2.200",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				compEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				compEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"completed","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.completed.agent1.100").
					Return(compEntry, nil)

				failEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				failEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"failed","hostname":"agent2","timestamp":"%s","data":{"error":"timeout"}}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.failed.agent2.200").
					Return(failEntry, nil)
			},
			expectedStatus: "partial_failure",
			agentCount:     2,
		},
		{
			name:  "processing state",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.acknowledged.agent1.100",
						"status.job-1.started.agent1.200",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				ackEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				ackEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"acknowledged","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.acknowledged.agent1.100").
					Return(ackEntry, nil)

				startEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				startEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"started","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.started.agent1.200").
					Return(startEntry, nil)
			},
			expectedStatus: "processing",
			agentCount:     1,
		},
		{
			name:  "event get error skipped gracefully",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.completed.agent1.100",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.completed.agent1.100").
					Return(nil, errors.New("kv error"))
			},
			expectedStatus: "submitted",
		},
		{
			name:  "invalid event JSON skipped gracefully",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.completed.agent1.100",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				invalidEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				invalidEntry.EXPECT().Value().Return([]byte(`invalid json`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.completed.agent1.100").
					Return(invalidEntry, nil)
			},
			expectedStatus: "submitted",
		},
		{
			name:        "status keys error returns error",
			jobID:       "job-1",
			expectedErr: "failed to get status events",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return(nil, errors.New("connection failed"))
			},
		},
		{
			name:  "response parse error skipped",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{
						"responses.job-1.agent1.100",
					}, nil)

				respEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				respEntry.EXPECT().Value().Return([]byte(`not json`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "responses.job-1.agent1.100").
					Return(respEntry, nil)
			},
			expectedStatus: "submitted",
			responseCount:  0,
		},
		{
			name:  "response get error skipped",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{
						"responses.job-1.agent1.100",
					}, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "responses.job-1.agent1.100").
					Return(nil, errors.New("kv error"))
			},
			expectedStatus: "submitted",
			responseCount:  0,
		},
		{
			name:  "when events are out of order completed wins over started",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.completed.agent1.300",
						"status.job-1.started.agent1.100",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				compEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				compEntry.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"completed","hostname":"agent1","timestamp":"2024-01-01T00:00:05Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.completed.agent1.300").
					Return(compEntry, nil)

				startEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				startEntry.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"started","hostname":"agent1","timestamp":"2024-01-01T00:00:01Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.started.agent1.100").
					Return(startEntry, nil)
			},
			expectedStatus: "completed",
			agentCount:     1,
		},
		{
			name:  "acknowledged only agent shows processing",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.acknowledged.agent1.100",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				ackEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				ackEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-1","event":"acknowledged","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.acknowledged.agent1.100").
					Return(ackEntry, nil)
			},
			expectedStatus: "processing",
			agentCount:     1,
		},
		{
			name:  "redelivered job has positive duration",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				// Simulate NATS redelivery: two started/failed cycles
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.started.agent1.100",
						"status.job-1.failed.agent1.200",
						"status.job-1.started.agent1.300",
						"status.job-1.failed.agent1.400",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				// First attempt: started at T+0, failed at T+1s
				start1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				start1.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"started","hostname":"agent1","timestamp":"2024-01-01T00:00:01Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.started.agent1.100").
					Return(start1, nil)

				fail1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				fail1.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"failed","hostname":"agent1","timestamp":"2024-01-01T00:00:02Z","data":{"error":"attempt 1"}}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.failed.agent1.200").
					Return(fail1, nil)

				// Second attempt (redelivery): started at T+60s, failed at T+61s
				start2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				start2.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"started","hostname":"agent1","timestamp":"2024-01-01T00:01:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.started.agent1.300").
					Return(start2, nil)

				fail2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				fail2.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"failed","hostname":"agent1","timestamp":"2024-01-01T00:01:01Z","data":{"error":"attempt 2"}}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.failed.agent1.400").
					Return(fail2, nil)
			},
			expectedStatus: "failed",
			expectedError:  "attempt 2",
			agentCount:     1,
			validateFunc: func(qj *job.QueuedJob) {
				ws := qj.AgentStates["agent1"]
				// Duration should span from first start to last failure (60s)
				// and must be positive (not negative like the old bug)
				s.Equal("1m0s", ws.Duration)
				s.False(ws.StartTime.IsZero())
				s.False(ws.EndTime.IsZero())
				s.True(ws.EndTime.After(ws.StartTime))
			},
		},
		{
			name:  "completed job has sub-second duration with RFC3339Nano",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.started.agent1.100",
						"status.job-1.completed.agent1.200",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				startEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				startEntry.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"started","hostname":"agent1","timestamp":"2024-01-01T00:00:01.000000000Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.started.agent1.100").
					Return(startEntry, nil)

				compEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				compEntry.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"completed","hostname":"agent1","timestamp":"2024-01-01T00:00:01.045000000Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.completed.agent1.200").
					Return(compEntry, nil)
			},
			expectedStatus: "completed",
			agentCount:     1,
			validateFunc: func(qj *job.QueuedJob) {
				ws := qj.AgentStates["agent1"]
				s.Equal("45ms", ws.Duration)
			},
		},
		{
			name:  "invalid timestamp skipped",
			jobID: "job-1",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{
						"status.job-1.completed.agent1.100",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return([]string{}, nil)

				badEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				badEntry.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"completed","hostname":"agent1","timestamp":"not-a-date"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.completed.agent1.100").
					Return(badEntry, nil)
			},
			expectedStatus: "submitted",
		},
		{
			name:        "response keys collection error returns error",
			jobID:       "job-1",
			expectedErr: "failed to get response keys",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-1.>").
					Return([]string{}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-1.>").
					Return(nil, errors.New("connection failed"))
			},
		},
		{
			name:  "single agent skipped sets overall skipped status",
			jobID: "job-skip",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-skip","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-skip").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-skip.>").
					Return([]string{
						"status.job-skip.started.agent1.100",
						"status.job-skip.skipped.agent1.200",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-skip.>").
					Return([]string{}, nil)

				startEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				startEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-skip","event":"started","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-skip.started.agent1.100").
					Return(startEntry, nil)

				skipEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				skipEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-skip","event":"skipped","hostname":"agent1","timestamp":"%s","data":{"error":"operation not supported on this OS family"}}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-skip.skipped.agent1.200").
					Return(skipEntry, nil)
			},
			expectedStatus: "skipped",
			agentCount:     1,
			validateFunc: func(qj *job.QueuedJob) {
				ws := qj.AgentStates["agent1"]
				s.Equal(types.AgentJobStatusSkipped, ws.Status)

				// Verify timeline includes skipped event with message
				found := false
				for _, ev := range qj.Timeline {
					if ev.Event == "skipped" {
						found = true
						s.Contains(ev.Message, "unsupported OS family")
						s.Equal("operation not supported on this OS family", ev.Error)
					}
				}
				s.True(found, "timeline should contain skipped event")
			},
		},
		{
			name:  "a read that found no item is not_found with its message",
			jobID: "job-nf",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-nf","operation":{"type":"behavior.sysctl.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-nf").
					Return(mockJobEntry, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-nf.>").
					Return([]string{
						"status.job-nf.started.agent1.100",
						"status.job-nf.not_found.agent1.200",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-nf.>").
					Return([]string{}, nil)
				startEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				startEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-nf","event":"started","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-nf.started.agent1.100").
					Return(startEntry, nil)
				nfEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				nfEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-nf","event":"not_found","hostname":"agent1","timestamp":"%s","data":{"error":"key \"vm.example\": not found"}}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-nf.not_found.agent1.200").
					Return(nfEntry, nil)
			},
			expectedStatus: "not_found",
			expectedError:  `key "vm.example": not found`,
			agentCount:     1,
			validateFunc: func(qj *job.QueuedJob) {
				ws := qj.AgentStates["agent1"]
				s.Equal(types.AgentJobStatusNotFound, ws.Status)
				s.Equal(`key "vm.example": not found`, ws.Error)
				s.False(ws.EndTime.IsZero())
				s.Equal("agent1", qj.Hostname)
				s.Require().Len(qj.Timeline, 2)
				s.Equal("Not found on agent1", qj.Timeline[1].Message)
				s.Equal(`key "vm.example": not found`, qj.Timeline[1].Error)
			},
		},
		{
			name:  "multi-agent all skipped sets overall skipped",
			jobID: "job-allskip",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-allskip","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-allskip").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-allskip.>").
					Return([]string{
						"status.job-allskip.skipped.agent1.100",
						"status.job-allskip.skipped.agent2.200",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-allskip.>").
					Return([]string{}, nil)

				skip1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				skip1.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-allskip","event":"skipped","hostname":"agent1","timestamp":"%s","data":{"error":"unsupported"}}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-allskip.skipped.agent1.100").
					Return(skip1, nil)

				skip2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				skip2.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-allskip","event":"skipped","hostname":"agent2","timestamp":"%s","data":{"error":"unsupported"}}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-allskip.skipped.agent2.200").
					Return(skip2, nil)
			},
			expectedStatus: "skipped",
			agentCount:     2,
		},
		{
			name:  "broadcast aggregates Changed from multiple responses",
			jobID: "job-bc",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-bc","operation":{"type":"file.deploy.execute"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-bc").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-bc.>").
					Return([]string{
						"status.job-bc.completed.agent1.100",
						"status.job-bc.completed.agent2.200",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-bc.>").
					Return([]string{
						"responses.job-bc.agent1.300",
						"responses.job-bc.agent2.400",
					}, nil)

				comp1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				comp1.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-bc","event":"completed","hostname":"agent1","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-bc.completed.agent1.100").
					Return(comp1, nil)

				comp2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				comp2.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-bc","event":"completed","hostname":"agent2","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-bc.completed.agent2.200").
					Return(comp2, nil)

				resp1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				resp1.EXPECT().Value().Return([]byte(
					`{"status":"completed","data":"eyJ0ZXN0IjogdHJ1ZX0=","changed":true,"hostname":"agent1"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "responses.job-bc.agent1.300").
					Return(resp1, nil)

				resp2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				resp2.EXPECT().Value().Return([]byte(
					`{"status":"completed","data":"eyJ0ZXN0IjogdHJ1ZX0=","changed":false,"hostname":"agent2"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "responses.job-bc.agent2.400").
					Return(resp2, nil)
			},
			expectedStatus: "completed",
			agentCount:     2,
			responseCount:  2,
			validateFunc: func(qj *job.QueuedJob) {
				s.NotNil(qj.Changed, "broadcast Changed should be set")
				s.True(*qj.Changed, "broadcast Changed should be true when any host changed")
			},
		},
		{
			name:  "a confirmed pending change keeps its steps and has the confirm",
			jobID: "job-p",
			setupMocks: func() {
				// The keys are not in the order of time: the final one is
				// the later time.
				responsesOf(
					[]string{"responses.job-p.agent1.200", "responses.job-p.agent1.100"},
					map[string]string{
						"responses.job-p.agent1.100": pendingResp,
						"responses.job-p.agent1.200": `{"status":"completed","changed":true}`,
					},
				)
			},
			responseCount: 1,
			validateFunc: func(qj *job.QueuedJob) {
				r := qj.Responses["agent1"]
				s.Equal(types.AgentJobStatusCompleted, r.Status)
				s.Equal(
					"(netconfig update (changed), pending confirm (changed))",
					types.FormatSteps(r.Steps),
				)
			},
		},
		{
			name:  "a confirmed repeat of a pending change has an unchanged confirm",
			jobID: "job-p",
			setupMocks: func() {
				responsesOf(
					[]string{"responses.job-p.agent1.100", "responses.job-p.agent1.200"},
					map[string]string{
						"responses.job-p.agent1.100": `{"status":"pending","changed":false,` +
							`"error":"pending: the rescue rolls it back"}`,
						"responses.job-p.agent1.200": `{"status":"completed","changed":false}`,
					},
				)
			},
			responseCount: 1,
			validateFunc: func(qj *job.QueuedJob) {
				r := qj.Responses["agent1"]
				s.Equal(types.AgentJobStatusCompleted, r.Status)
				s.Equal("pending confirm", types.FormatSteps(r.Steps))
			},
		},
		{
			name:  "a pending change that the rescue rolled back has the rollback",
			jobID: "job-p",
			setupMocks: func() {
				responsesOf(
					[]string{"responses.job-p.agent1.100", "responses.job-p.agent1.200"},
					map[string]string{
						"responses.job-p.agent1.100": pendingResp,
						"responses.job-p.agent1.200": `{"status":"failed","error_code":"rolled_back",` +
							`"error":"rolled back within 30s"}`,
					},
				)
			},
			responseCount: 1,
			validateFunc: func(qj *job.QueuedJob) {
				r := qj.Responses["agent1"]
				s.Equal(types.AgentJobStatusFailed, r.Status)
				s.Len(r.Steps, 2)
				s.Equal("rollback", r.Steps[1].Method)
				s.Equal("rolled back within 30s", r.Steps[1].Error)
			},
		},
		{
			name:  "a change that is still pending has the steps of its last answer",
			jobID: "job-p",
			setupMocks: func() {
				responsesOf(
					[]string{"responses.job-p.agent1.100", "responses.job-p.agent1.200"},
					map[string]string{
						"responses.job-p.agent1.100": pendingResp,
						"responses.job-p.agent1.200": pendingResp,
					},
				)
			},
			responseCount: 1,
			validateFunc: func(qj *job.QueuedJob) {
				r := qj.Responses["agent1"]
				s.Equal(types.AgentJobStatusPending, r.Status)
				s.Equal("netconfig update (changed)", types.FormatSteps(r.Steps))
			},
		},
		{
			name:  "a failed response after a pending one keeps its own steps",
			jobID: "job-p",
			setupMocks: func() {
				responsesOf(
					[]string{"responses.job-p.agent1.100", "responses.job-p.agent1.200"},
					map[string]string{
						"responses.job-p.agent1.100": pendingResp,
						"responses.job-p.agent1.200": `{"status":"failed","error":"boom",` +
							`"steps":[{"behavior":"dns","method":"update","error":"boom","duration_ms":1}]}`,
					},
				)
			},
			responseCount: 1,
			validateFunc: func(qj *job.QueuedJob) {
				s.Equal("dns update (failed)", types.FormatSteps(qj.Responses["agent1"].Steps))
			},
		},
		{
			name:  "a response key with no time is read",
			jobID: "job-p",
			setupMocks: func() {
				responsesOf(
					[]string{"responses.job-p.agent1"},
					map[string]string{"responses.job-p.agent1": `{"status":"completed"}`},
				)
			},
			responseCount: 1,
		},
		{
			name:  "an answer of an older job is not an answer of this one",
			jobID: "job-p",
			setupMocks: func() {
				responsesOf(
					[]string{"responses.job-p.agent1.100", "responses.job-p.agent1.200"},
					map[string]string{
						"responses.job-p.agent1.100": `{"status":"completed"}`,
						"responses.job-p.agent1.200": `{"job_id":"job-0","status":"failed","error":"old"}`,
					},
				)
			},
			responseCount: 1,
			validateFunc: func(qj *job.QueuedJob) {
				s.Equal(types.AgentJobStatusCompleted, qj.Responses["agent1"].Status)
			},
		},
		{
			name:  "a job to one host has only the answer of that host",
			jobID: "job-p",
			setupMocks: func() {
				responsesOf(
					[]string{"responses.job-p.agent1.100", "responses.job-p.agent1.200"},
					map[string]string{
						"jobs.job-p": `{"id":"job-p","subject":"jobs.modify.host.m_agent1",` +
							`"operation":{"type":"behavior.interface.create"}}`,
						"responses.job-p.agent1.100": `{"status":"completed"}`,
						"responses.job-p.agent1.200": `{"status":"failed","hostname":"agent2"}`,
					},
				)
			},
			responseCount: 1,
			validateFunc: func(qj *job.QueuedJob) {
				s.Equal(types.AgentJobStatusCompleted, qj.Responses["agent1"].Status)
			},
		},
		{
			name:  "an answer of a broadcast is of the host that signed it, not of the host in its key",
			jobID: "job-p",
			setupMocks: func() {
				responsesOf(
					[]string{"responses.job-p.agent1.100", "responses.job-p.agent1.200"},
					map[string]string{
						"responses.job-p.agent1.100": `{"status":"completed"}`,
						"responses.job-p.agent1.200": `{"status":"failed","hostname":"agent2"}`,
					},
				)
			},
			responseCount: 2,
			validateFunc: func(qj *job.QueuedJob) {
				s.Equal(types.AgentJobStatusCompleted, qj.Responses["agent1"].Status)
				s.Equal(types.AgentJobStatusFailed, qj.Responses["agent2"].Status)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			jobStatus, err := s.jobsClient.GetJobStatus(s.ctx, tt.jobID)

			if tt.expectedErr != "" {
				s.Error(err)
				s.Contains(err.Error(), tt.expectedErr)
			} else {
				s.NoError(err)
				s.NotNil(jobStatus)
				if tt.expectedStatus != "" {
					s.Equal(tt.expectedStatus, jobStatus.Status)
				}
				if tt.expectedError != "" {
					s.Equal(tt.expectedError, jobStatus.Error)
				}
				if tt.agentCount > 0 {
					s.Len(jobStatus.AgentStates, tt.agentCount)
				}
				if tt.responseCount > 0 {
					s.Len(jobStatus.Responses, tt.responseCount)
				}
				if tt.validateFunc != nil {
					tt.validateFunc(jobStatus)
				}
			}
		})
	}

	// Covers the stored-response path:
	// a recorded response is only reported once it verifies against the key held
	// for the agent that claims to have written it.
	jobID := "enforce-job-123"

	setupJobAndKeys := func(responseKey string) {
		jobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
		jobEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
			`{"id":"%s","status":"submitted","created":"2026-01-01T00:00:00Z","subject":"jobs.query.host.machine_001","operation":{"type":"node.hostname.get"}}`,
			jobID,
		)))
		s.mockNATSClient.EXPECT().
			KVGet(gomock.Any(), "jobs", "jobs."+jobID).
			Return(jobEntry, nil)

		statusLister := []string{}
		s.mockNATSClient.EXPECT().
			KVKeys(gomock.Any(), "jobs", "status."+jobID+".>").
			Return(statusLister, nil)

		responseLister := []string{responseKey}
		s.mockNATSClient.EXPECT().
			KVKeys(gomock.Any(), "jobs", "responses."+jobID+".>").
			Return(responseLister, nil)
	}

	// forgedResponse is a response at responseKey that machine-001 signed
	// with a key that is not the one the controller admitted.
	forgedResponse := func(store *jobmocks.MockAgentKeyStore, responseKey string) {
		signer, _ := newSigner(s.mockCtrl)
		otherPub, _, err := pki.GenerateKey()
		s.Require().NoError(err)
		store.EXPECT().
			LookupAgentKey(gomock.Any(), "machine-001").
			Return(&client.AgentKey{
				MachineID: "machine-001", Hostname: "server1", PublicKey: otherPub,
			}, nil)
		wrapped, err := client.ExportWrapInSignedEnvelope(
			signer, "machine-001", []byte(`{"status":"completed","hostname":"server1"}`))
		s.Require().NoError(err)
		respEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
		respEntry.EXPECT().Value().Return(wrapped)
		s.mockNATSClient.EXPECT().KVGet(gomock.Any(), "jobs", responseKey).Return(respEntry, nil)
	}
	// refusedEvent lists the refused event status.<suffix> as the job's
	// one status event.
	refusedEvent := func(suffix string) {
		key := "status." + suffix
		s.mockNATSClient.EXPECT().
			KVKeys(gomock.Any(), "jobs", "status."+jobID+".>").
			Return([]string{key}, nil)
		entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
		entry.EXPECT().Value().Return([]byte(`{"job_id":"` + jobID + `","event":"refused",` +
			`"hostname":"server1","timestamp":"2026-01-01T00:00:01Z","data":{"error":"refused"}}`))
		s.mockNATSClient.EXPECT().KVGet(gomock.Any(), "jobs", key).Return(entry, nil)
	}

	withAgentKeyStoreEnforcingTests := []struct {
		name         string
		setupMocks   func(store *jobmocks.MockAgentKeyStore)
		wantErr      string
		validateFunc func(qj *job.QueuedJob)
	}{
		{
			name: "a response verified against the stored key is reported",
			setupMocks: func(store *jobmocks.MockAgentKeyStore) {
				responseKey := "responses." + jobID + ".server1.12345"
				setupJobAndKeys(responseKey)

				signer, pub := newSigner(s.mockCtrl)
				store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(&client.AgentKey{
						MachineID: "machine-001",
						Hostname:  "server1",
						PublicKey: pub,
					}, nil)

				inner := []byte(
					`{"job_id":"` + jobID + `","status":"completed","hostname":"server1","data":{"hostname":"web-01"}}`,
				)
				wrapped, err := client.ExportWrapInSignedEnvelope(
					signer, "machine-001", inner,
				)
				s.Require().NoError(err)

				respEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				respEntry.EXPECT().Value().Return(wrapped)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", responseKey).
					Return(respEntry, nil)
			},
			validateFunc: func(qj *job.QueuedJob) {
				s.Require().NotNil(qj)
				s.Len(qj.Responses, 1)
				resp, ok := qj.Responses["server1"]
				s.True(ok)
				s.Equal("completed", string(resp.Status))
			},
		},
		{
			name: "a response from an agent with no stored key is skipped",
			setupMocks: func(store *jobmocks.MockAgentKeyStore) {
				responseKey := "responses." + jobID + ".server1.12345"
				setupJobAndKeys(responseKey)

				signer, _ := newSigner(s.mockCtrl)
				store.EXPECT().
					LookupAgentKey(gomock.Any(), "machine-001").
					Return(nil, client.ErrResponseKeyUnknown)

				inner := []byte(`{"status":"completed","hostname":"server1"}`)
				wrapped, err := client.ExportWrapInSignedEnvelope(
					signer, "machine-001", inner,
				)
				s.Require().NoError(err)

				respEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				respEntry.EXPECT().Value().Return(wrapped)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", responseKey).
					Return(respEntry, nil)
			},
			validateFunc: func(qj *job.QueuedJob) {
				// Not reported as a result: an unverified response is not
				// this agent's answer.
				s.Require().NotNil(qj)
				s.Len(qj.Responses, 0)
			},
		},
		{
			name: "a response that the admitted key did not sign is the refusal of its host, recorded once",
			setupMocks: func(store *jobmocks.MockAgentKeyStore) {
				responseKey := "responses." + jobID + ".server1.12345"
				setupJobAndKeys(responseKey)
				forgedResponse(store, responseKey)
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Cond(func(k any) bool {
						return strings.HasPrefix(k.(string), "status."+jobID+".refused.server1.")
					}), gomock.Any()).
					Return(uint64(1), nil)
				// The status reads the events again, with the refusal.
				refusedEvent(jobID + ".refused.server1.100")
			},
			validateFunc: func(qj *job.QueuedJob) {
				s.Require().NotNil(qj)
				s.Len(qj.Responses, 0)
				s.Equal(types.AgentJobStatusRefused, qj.AgentStates["server1"].Status)
			},
		},
		{
			name: "when the events cannot be read again after a refusal, it is an error",
			setupMocks: func(store *jobmocks.MockAgentKeyStore) {
				responseKey := "responses." + jobID + ".server1.12345"
				setupJobAndKeys(responseKey)
				forgedResponse(store, responseKey)
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status."+jobID+".>").
					Return(nil, errors.New("nats: timeout"))
			},
			wantErr: "failed to get status events: nats: timeout",
		},
		{
			name: "a refused response of a host that has its refusal is not recorded again",
			setupMocks: func(store *jobmocks.MockAgentKeyStore) {
				responseKey := "responses." + jobID + ".server1.12345"
				jobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				jobEntry.EXPECT().Value().Return([]byte(`{"id":"` + jobID +
					`","created":"2026-01-01T00:00:00Z","subject":"jobs.query.host.machine_001",` +
					`"operation":{"type":"node.hostname.get"}}`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs."+jobID).
					Return(jobEntry, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses."+jobID+".>").
					Return([]string{responseKey}, nil)
				forgedResponse(store, responseKey)
				refusedEvent(jobID + ".refused.server1.100")
			},
			validateFunc: func(qj *job.QueuedJob) {
				s.Require().NotNil(qj)
				s.Equal(types.AgentJobStatusRefused, qj.AgentStates["server1"].Status)
			},
		},
	}

	for _, tt := range withAgentKeyStoreEnforcingTests {
		s.Run(tt.name, func() {
			store := jobmocks.NewMockAgentKeyStore(s.mockCtrl)
			tt.setupMocks(store)

			opts := &client.Options{
				Timeout:    30 * time.Second,
				JobsBucket: "jobs",
				StreamName: "JOBS",
			}
			c, err := newTrusted(s.mockNATSClient, opts)
			s.Require().NoError(err)
			c.SetAgentKeyStore(store)

			qj, err := c.GetJobStatus(s.ctx, jobID)
			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)

				return
			}
			s.NoError(err)
			tt.validateFunc(qj)
		})
	}
}

func (s *JobsPublicTestSuite) TestListJobs() {
	tests := []struct {
		name         string
		statusFilter types.JobStatus
		writes       bool
		// namespace, when set, is the namespace of the subjects.
		namespace    string
		limit        int
		offset       int
		keep         func(string) bool
		setupMocks   func()
		validateFunc func(*client.ListJobsResult, error)
	}{
		{
			name: "when keep rejects a target, the job is not in the page or the counts",
			keep: func(target string) bool { return target == "group:web" },
			setupMocks: func() {
				s.mockNATSClient.EXPECT().KVKeys(gomock.Any(), "jobs").Return(
					[]string{
						"jobs.job-1",
						"jobs.job-2",
						"status.job-2.failed.db-01.1",
						"jobs.job-3",
						"jobs.job-4",
					},
					nil,
				)

				kept := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				kept.EXPECT().Value().Return([]byte(
					`{"id":"job-1","target":"group:web","created":"2024-01-01T00:00:00Z"}`,
				)).Times(2)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(kept, nil).Times(2)

				other := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				other.EXPECT().Value().Return([]byte(
					`{"id":"job-2","target":"_all","created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(other, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-3").
					Return(nil, errors.New("kv error"))

				bad := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				bad.EXPECT().Value().Return([]byte(`not json`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-4").
					Return(bad, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.Require().NoError(err)
				s.Require().Len(result.Jobs, 1)
				s.Equal("job-1", result.Jobs[0].ID)
				s.Equal(1, result.TotalCount)
				s.Equal(1, result.StatusCounts["submitted"], "job-3 and job-4 are not counted")
				s.Equal(0, result.StatusCounts["failed"], "job-2 is not counted")
			},
		},
		{
			name:   "when writes is true, a read is not in the page or the counts",
			writes: true,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().KVKeys(gomock.Any(), "jobs").Return(
					[]string{"jobs.job-1", "jobs.job-2", "jobs.job-3"},
					nil,
				)
				write := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				write.EXPECT().Value().Return([]byte(
					`{"id":"job-1","subject":"jobs.modify._all","created":"2024-01-01T00:00:00Z"}`,
				)).Times(2)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(write, nil).Times(2)
				read := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				read.EXPECT().Value().Return([]byte(
					`{"id":"job-2","subject":"jobs.query._all","created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(read, nil)
				none := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				none.EXPECT().Value().Return([]byte(`{"id":"job-3","subject":"other"}`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-3").
					Return(none, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.Require().NoError(err)
				s.Require().Len(result.Jobs, 1)
				s.Equal("job-1", result.Jobs[0].ID)
				s.Equal(1, result.TotalCount)
				s.Equal(1, result.StatusCounts["submitted"])
			},
		},
		{
			name:      "when writes is true with a namespace, the modify queue of the namespace is a write",
			writes:    true,
			namespace: "osapi",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().KVKeys(gomock.Any(), "jobs").Return(
					[]string{"jobs.job-1", "jobs.job-2"},
					nil,
				)
				write := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				write.EXPECT().Value().Return([]byte(
					`{"id":"job-1","subject":"osapi.jobs.modify._all","created":"2024-01-01T00:00:00Z"}`,
				)).Times(2)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(write, nil).Times(2)
				read := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				read.EXPECT().Value().Return([]byte(
					`{"id":"job-2","subject":"osapi.jobs.query._all","created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(read, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.Require().NoError(err)
				s.Require().Len(result.Jobs, 1)
				s.Equal("job-1", result.Jobs[0].ID)
				s.Equal(1, result.TotalCount)
			},
		},
		{
			name:         "no jobs found",
			statusFilter: "",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().KVKeys(gomock.Any(), "jobs").Return([]string{}, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 0)
				s.Equal(0, result.TotalCount)
			},
		},
		{
			name: "kv error",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return(nil, errors.New("connection failed"))
			},
			validateFunc: func(_ *client.ListJobsResult, err error) {
				s.Error(err)
				s.Contains(err.Error(), "error fetching jobs")
			},
		},
		{
			name: "returns all jobs default limit",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-1", "jobs.job-2"}, nil)

				mockEntry1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry1.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockEntry1, nil)

				mockEntry2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry2.EXPECT().Value().Return([]byte(
					`{"id":"job-2","operation":{"type":"node.status.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(mockEntry2, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 2)
				s.Equal(2, result.TotalCount)
			},
		},
		{
			name:         "filters out non matching status",
			statusFilter: "completed",
			setupMocks: func() {
				// No status keys → default "submitted", doesn't match "completed"
				// Two-pass: no kv.Get needed for filtering
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-1"}, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 0)
				s.Equal(0, result.TotalCount)
			},
		},
		{
			name: "empty job ID after trim skipped",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs."}, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 0)
				s.Equal(0, result.TotalCount)
			},
		},
		{
			name: "a job that cannot be read is listed with its error",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-bad"}, nil)

				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-bad").
					Return(nil, errors.New("kv error"))
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.Require().Len(result.Jobs, 1)
				s.Equal(1, result.TotalCount)
				s.Equal("job-bad", result.Jobs[0].ID)
				s.Equal(types.JobStatusSubmitted, result.Jobs[0].Status)
				s.Contains(result.Jobs[0].Error, "the job's record cannot be read")
			},
		},
		{
			name: "only processes jobs prefix keys",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().KVKeys(gomock.Any(), "jobs").Return(
					[]string{
						"status.job-1.submitted._api.123",
						"jobs.job-1",
						"responses.job-1.host.123",
					},
					nil,
				)

				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockJobEntry, nil)

				mockStatusEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockStatusEntry.EXPECT().Value().Return([]byte(
					`{"job_id":"job-1","event":"submitted","hostname":"_api","timestamp":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-1.submitted._api.123").
					Return(mockStatusEntry, nil)

				mockRespEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockRespEntry.EXPECT().Value().Return([]byte(
					`{"status":"completed","data":"{}"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "responses.job-1.host.123").
					Return(mockRespEntry, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 1)
				s.Equal(1, result.TotalCount)
			},
		},
		{
			name:  "limit restricts returned jobs",
			limit: 1,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-1", "jobs.job-2"}, nil)

				// Only job-2 is fetched (newest-first, limit 1)
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-2","operation":{"type":"node.status.get"},"created":"2024-01-02T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(mockEntry, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 1)
				s.Equal(2, result.TotalCount)
			},
		},
		{
			name:   "offset skips jobs",
			offset: 1,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-1", "jobs.job-2"}, nil)

				// After reversing: [job-2, job-1], offset 1 skips job-2, returns job-1
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockEntry, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 1)
				s.Equal(2, result.TotalCount)
			},
		},
		{
			name:   "offset beyond total returns empty",
			offset: 10,
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-1", "jobs.job-2"}, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 0)
				s.Equal(2, result.TotalCount)
			},
		},
		{
			name:         "filter with offset skips matching jobs",
			statusFilter: "submitted",
			offset:       1,
			setupMocks: func() {
				// No status keys → all default "submitted"
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-1", "jobs.job-2", "jobs.job-3"}, nil)

				// Reversed: job-3, job-2, job-1. Offset 1 → page = [job-2, job-1]
				// Only page items get kv.Get in Pass 2
				mockEntry2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry2.EXPECT().Value().Return([]byte(
					`{"id":"job-2","operation":{"type":"node.status.get"},"created":"2024-01-02T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(mockEntry2, nil)

				mockEntry1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry1.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockEntry1, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 2)
				s.Equal(3, result.TotalCount)
			},
		},
		{
			name:         "filter with limit restricts results",
			statusFilter: "submitted",
			limit:        1,
			setupMocks: func() {
				// No status keys → both default "submitted"
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-1", "jobs.job-2"}, nil)

				// Reversed: job-2, job-1. Limit 1 → page = [job-2]
				// Only page item gets kv.Get in Pass 2
				mockEntry2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry2.EXPECT().Value().Return([]byte(
					`{"id":"job-2","operation":{"type":"node.status.get"},"created":"2024-01-02T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(mockEntry2, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 1)
				s.Equal(2, result.TotalCount)
			},
		},
		{
			name:         "a failed job that no key verifies is listed as failed, with its error",
			statusFilter: "failed",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-old", "status.job-old.failed.agent1.200"}, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-old").
					Return(nil, errors.New("kv error"))
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.Require().Len(result.Jobs, 1)
				s.Equal(1, result.TotalCount)
				s.Equal("job-old", result.Jobs[0].ID)
				s.Equal(types.JobStatusFailed, result.Jobs[0].Status)
				s.Contains(result.Jobs[0].Error, "the job's record cannot be read")
			},
		},
		{
			name:         "the filter lists a job that cannot be read, with its error",
			statusFilter: "submitted",
			setupMocks: func() {
				// No status keys → both default "submitted"
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-bad", "jobs.job-good"}, nil)

				// Reversed: job-good, job-bad. Both match filter.
				// Pass 2: job-good Get fails, job-bad Get succeeds
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-good").
					Return(nil, errors.New("kv error"))

				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-bad","operation":{"type":"node.status.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-bad").
					Return(mockEntry, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.Require().Len(result.Jobs, 2)
				s.Equal(2, result.TotalCount)
			},
		},
		{
			name: "a job whose record is not JSON is listed with its error",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-1"}, nil)

				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(`not valid json`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockEntry, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.Require().Len(result.Jobs, 1)
				s.Equal(1, result.TotalCount)
				s.Contains(result.Jobs[0].Error, "the job's record cannot be read")
			},
		},
		{
			name:  "limit exceeding max capped to max",
			limit: 200,
			setupMocks: func() {
				keys := make([]string, 0, client.MaxPageSize+5)
				for i := range client.MaxPageSize + 5 {
					keys = append(keys, fmt.Sprintf("jobs.job-%03d", i))
				}
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return(keys, nil)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", gomock.Any()).
					DoAndReturn(func(_ context.Context, _, key string) (jetstream.KeyValueEntry, error) {
						entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
						entry.EXPECT().Value().Return([]byte(fmt.Sprintf(
							`{"id":%q,"operation":{"type":"node.status.get"},"created":"2024-01-01T00:00:00Z"}`,
							key[len("jobs."):],
						)))

						return entry, nil
					}).
					Times(client.MaxPageSize)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.Len(result.Jobs, client.MaxPageSize)
				s.Equal(client.MaxPageSize+5, result.TotalCount)
			},
		},
		{
			name: "a job to one host has only the answer of that host",
			setupMocks: func() {
				values := map[string]string{
					"jobs.job-1": `{"id":"job-1","subject":"jobs.modify.host.m_agent1",` +
						`"operation":{"type":"node.hostname.get"}}`,
					"responses.job-1.agent1.100": `{"status":"completed"}`,
					"responses.job-1.agent1.200": `{"status":"failed","hostname":"agent2"}`,
				}
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return(slices.Sorted(maps.Keys(values)), nil)
				for key, value := range values {
					entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
					entry.EXPECT().Value().Return([]byte(value))
					s.mockNATSClient.EXPECT().
						KVGet(gomock.Any(), "jobs", key).
						Return(entry, nil)
				}
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.Require().NoError(err)
				s.Require().Len(result.Jobs, 1)
				s.Require().Len(result.Jobs[0].Responses, 1)
				s.Equal(types.AgentJobStatusCompleted, result.Jobs[0].Responses["agent1"].Status)
			},
		},
		{
			name: "newest first ordering",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{"jobs.job-1", "jobs.job-2", "jobs.job-3"}, nil)

				// Reversed: job-3, job-2, job-1
				mockEntry3 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry3.EXPECT().Value().Return([]byte(
					`{"id":"job-3","operation":{"type":"node.status.get"},"created":"2024-01-03T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-3").
					Return(mockEntry3, nil)

				mockEntry2 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry2.EXPECT().Value().Return([]byte(
					`{"id":"job-2","operation":{"type":"node.status.get"},"created":"2024-01-02T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(mockEntry2, nil)

				mockEntry1 := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry1.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(mockEntry1, nil)
			},
			validateFunc: func(result *client.ListJobsResult, err error) {
				s.NoError(err)
				s.NotNil(result)
				s.Len(result.Jobs, 3)
				s.Equal(3, result.TotalCount)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			job.Init(tt.namespace)
			defer job.Init("")
			tt.setupMocks()

			tt.validateFunc(s.jobsClient.ListJobs(
				s.ctx,
				tt.statusFilter,
				tt.writes,
				tt.limit,
				tt.offset,
				tt.keep,
			))
		})
	}
}

func (s *JobsPublicTestSuite) TestDeleteJob() {
	tests := []struct {
		name         string
		jobID        string
		setupMocks   func()
		validateFunc func(error)
	}{
		{
			name:  "successful deletion",
			jobID: "job-123",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(`{"id":"job-123"}`)).AnyTimes()
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-123").
					Return(mockEntry, nil)
				s.mockNATSClient.EXPECT().KVDelete(gomock.Any(), "jobs", "jobs.job-123").Return(nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-123.>", "responses.job-123.>").
					Return([]string{
						"status.job-123.submitted._api.100",
						"responses.job-123.web-01.101",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVDelete(gomock.Any(), "jobs", "status.job-123.submitted._api.100").
					Return(nil)
				s.mockNATSClient.EXPECT().
					KVDelete(gomock.Any(), "jobs", "responses.job-123.web-01.101").
					Return(nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:  "when the events cannot be listed returns the error",
			jobID: "job-123",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-123").
					Return(jobmocks.NewMockKeyValueEntry(s.mockCtrl), nil)
				s.mockNATSClient.EXPECT().KVDelete(gomock.Any(), "jobs", "jobs.job-123").Return(nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-123.>", "responses.job-123.>").
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "failed to list the events of job job-123: nats: timeout")
			},
		},
		{
			name:  "when an event cannot be deleted returns the error",
			jobID: "job-123",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-123").
					Return(jobmocks.NewMockKeyValueEntry(s.mockCtrl), nil)
				s.mockNATSClient.EXPECT().KVDelete(gomock.Any(), "jobs", "jobs.job-123").Return(nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-123.>", "responses.job-123.>").
					Return([]string{"status.job-123.submitted._api.100"}, nil)
				s.mockNATSClient.EXPECT().
					KVDelete(gomock.Any(), "jobs", "status.job-123.submitted._api.100").
					Return(errors.New("storage failure"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(
					err,
					"failed to delete status.job-123.submitted._api.100: storage failure",
				)
			},
		},
		{
			name:  "job not found",
			jobID: "nonexistent",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.nonexistent").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "job nonexistent: not found")
			},
		},
		{
			name:  "a failed read is the error, not a missing job",
			jobID: "job-1",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "read job job-1: nats: timeout")
				s.NotErrorIs(err, job.ErrNotFound)
			},
		},
		{
			name:  "delete error",
			jobID: "job-456",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(`{"id":"job-456"}`)).AnyTimes()
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-456").
					Return(mockEntry, nil)
				s.mockNATSClient.EXPECT().
					KVDelete(gomock.Any(), "jobs", "jobs.job-456").
					Return(errors.New("storage failure"))
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to delete job")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			tt.validateFunc(s.jobsClient.DeleteJob(s.ctx, tt.jobID))
		})
	}
}

func (s *JobsPublicTestSuite) TestRetriedEventInTimeline() {
	now := time.Now().Format(time.RFC3339)

	tests := []struct {
		name         string
		jobID        string
		setupMocks   func()
		validateFunc func(qj *job.QueuedJob)
	}{
		{
			name:  "retried event appears in timeline with new job ID",
			jobID: "job-original",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-original","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-original").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-original.>").
					Return([]string{
						"status.job-original.submitted._api.100",
						"status.job-original.failed.agent1.200",
						"status.job-original.retried._api.300",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-original.>").
					Return([]string{}, nil)

				submitEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				submitEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-original","event":"submitted","hostname":"_api","timestamp":"%s"}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-original.submitted._api.100").
					Return(submitEntry, nil)

				failEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				failEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-original","event":"failed","hostname":"agent1","timestamp":"%s","data":{"error":"timeout"}}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-original.failed.agent1.200").
					Return(failEntry, nil)

				retriedEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				retriedEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-original","event":"retried","hostname":"_api","timestamp":"%s","data":{"new_job_id":"job-new-123","target_hostname":"_any"}}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-original.retried._api.300").
					Return(retriedEntry, nil)
			},
			validateFunc: func(qj *job.QueuedJob) {
				s.Equal(types.JobStatusFailed, qj.Status)
				s.Len(qj.Timeline, 3)

				// Find retried event in timeline
				var found bool
				for _, te := range qj.Timeline {
					if te.Event == "retried" {
						s.Contains(te.Message, "job-new-123")
						found = true
					}
				}
				s.True(found, "retried event should appear in timeline")
			},
		},
		{
			name:  "retried event without new_job_id shows fallback message",
			jobID: "job-original-2",
			setupMocks: func() {
				mockJobEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockJobEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-original-2","operation":{"type":"node.hostname.get"},"created":"2024-01-01T00:00:00Z"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-original-2").
					Return(mockJobEntry, nil)

				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status.job-original-2.>").
					Return([]string{
						"status.job-original-2.retried._api.100",
					}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses.job-original-2.>").
					Return([]string{}, nil)

				retriedEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				retriedEntry.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"job_id":"job-original-2","event":"retried","hostname":"_api","timestamp":"%s","data":{}}`,
					now,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "status.job-original-2.retried._api.100").
					Return(retriedEntry, nil)
			},
			validateFunc: func(qj *job.QueuedJob) {
				s.Len(qj.Timeline, 1)
				s.Equal("retried", qj.Timeline[0].Event)
				s.Equal("Job retried", qj.Timeline[0].Message)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			qj, err := s.jobsClient.GetJobStatus(s.ctx, tt.jobID)
			s.NoError(err)
			s.NotNil(qj)
			tt.validateFunc(qj)
		})
	}
}

func (s *JobsPublicTestSuite) TestCreateJob() {
	// expected is the expected of the definition that record stored.
	var expected []string
	record := func() {
		expected = nil
		s.mockNATSClient.EXPECT().
			KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _, key string, data []byte) (uint64, error) {
				if strings.HasPrefix(key, "jobs.") {
					var envelope job.SignedEnvelope
					s.Require().NoError(json.Unmarshal(data, &envelope))
					var definition struct {
						Expected []string `json:"expected"`
					}
					s.Require().NoError(json.Unmarshal(envelope.Payload, &definition))
					expected = definition.Expected
				}

				return uint64(1), nil
			}).
			Times(2)
		s.mockNATSClient.EXPECT().Publish(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
	}

	tests := []struct {
		name       string
		jobType    types.JobType
		opData     map[string]interface{}
		target     string
		setupMocks func()
		// validateFunc gets the job ID that the audit trail of the
		// request recorded.
		validateFunc func(*client.CreateJobResult, string, error)
	}{
		{
			name: "missing type field returns error",
			opData: map[string]interface{}{
				"data": "no-type",
			},
			target:     "_any",
			setupMocks: func() {},
			validateFunc: func(_ *client.CreateJobResult, _ string, err error) {
				s.Error(err)
				s.Contains(err.Error(), "invalid operation format: missing type field")
			},
		},
		{
			name: "marshal failure returns error",
			opData: map[string]interface{}{
				"type":          "node.hostname.get",
				"unmarshalable": make(chan int),
			},
			target: "_any",
			setupMocks: func() {
			},
			validateFunc: func(_ *client.CreateJobResult, _ string, err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to marshal job with status")
			},
		},
		{
			name:    "a job type that is neither query nor modify returns error",
			jobType: types.JobType("other"),
			opData: map[string]interface{}{
				"type": "network.dns.update",
			},
			target:     "web-01",
			setupMocks: func() {},
			validateFunc: func(_ *client.CreateJobResult, _ string, err error) {
				s.ErrorContains(err, `invalid job type "other"`)
			},
		},
		{
			name: "a hostname goes to the subject of its machine ID",
			opData: map[string]interface{}{
				"type": "behavior.hostname.update",
				"data": map[string]interface{}{"name": "web-01"},
			},
			target: "app-01",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					Times(2)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), job.BuildSubjectFromTarget(job.JobsModifyPrefix, "m-1"), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(_ *client.CreateJobResult, _ string, err error) {
				s.NoError(err)
			},
		},
		{
			name:    "a query goes to the query queue, whatever its name",
			jobType: types.JobTypeQuery,
			opData: map[string]interface{}{
				"type": "behavior.sysctl.list",
				"data": map[string]interface{}{},
			},
			target: "web-01",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					Times(2)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), job.BuildSubjectFromTarget(job.JobsQueryPrefix, "web-01"), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(_ *client.CreateJobResult, _ string, err error) {
				s.NoError(err)
			},
		},
		{
			name: "modify operation uses modify prefix",
			opData: map[string]interface{}{
				"type": "network.dns.update",
				"data": map[string]interface{}{},
			},
			target: "web-01",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					Times(2)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), job.BuildSubjectFromTarget(job.JobsModifyPrefix, "web-01"), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(result *client.CreateJobResult, recorded string, err error) {
				s.NoError(err)
				s.NotEmpty(result.JobID)
				s.Equal(types.JobStatusSubmitted, result.Status)
				s.Equal(result.JobID, recorded)
			},
		},
		{
			name: "status event put failure is logged not returned",
			opData: map[string]interface{}{
				"type": "node.hostname.get",
				"data": map[string]interface{}{},
			},
			target: "_any",
			setupMocks: func() {
				// First put succeeds (job storage)
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil)
				// Second put fails (status event)
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(0), errors.New("status event write failed"))
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(result *client.CreateJobResult, _ string, err error) {
				s.NoError(err)
				s.NotEmpty(result.JobID)
				s.Equal(types.JobStatusSubmitted, result.Status)
			},
		},
		{
			name: "publish failure returns error",
			opData: map[string]interface{}{
				"type": "node.hostname.get",
				"data": map[string]interface{}{},
			},
			target: "_any",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					Times(2)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errors.New("publish failed"))
			},
			validateFunc: func(_ *client.CreateJobResult, _ string, err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to send notification")
			},
		},
		{
			name:   "when a retry goes to _all, its definition has the agents that it expects",
			opData: map[string]interface{}{"type": "node.hostname.get"},
			target: "_all",
			setupMocks: func() {
				setupRegistryKV(s.mockCtrl, s.mockNATSClient, []string{"web-01", "web-02"})
				record()
			},
			validateFunc: func(_ *client.CreateJobResult, _ string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"web-01", "web-02"}, expected)
			},
		},
		{
			name:       "when a retry goes to one host, its definition has no expected",
			opData:     map[string]interface{}{"type": "node.hostname.get"},
			target:     "web-01",
			setupMocks: record,
			validateFunc: func(_ *client.CreateJobResult, _ string, err error) {
				s.Require().NoError(err)
				s.Nil(expected)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			jobType := tt.jobType
			if jobType == "" {
				jobType = types.JobTypeModify
			}
			ctx := audit.WithJobIDSink(s.ctx)
			result, err := s.jobsClient.CreateJob(ctx, jobType, tt.opData, tt.target)
			tt.validateFunc(result, audit.JobIDFrom(ctx), err)
		})
	}

	signer, _ := newSigner(gomock.NewController(s.T()))

	withPKISignerTests := []struct {
		name         string
		opData       map[string]interface{}
		target       string
		setupFn      func()
		setupMocks   func()
		validateFunc func(*client.CreateJobResult, error)
	}{
		{
			name: "when PKI signs job data successfully",
			opData: map[string]interface{}{
				"type": "node.hostname.get",
				"data": map[string]interface{}{},
			},
			target:  "_any",
			setupFn: func() {},
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					Times(2)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(result *client.CreateJobResult, err error) {
				s.NoError(err)
				s.NotEmpty(result.JobID)
				s.Equal(types.JobStatusSubmitted, result.Status)
			},
		},
		{
			name: "when PKI signing marshal fails returns error",
			opData: map[string]interface{}{
				"type": "node.hostname.get",
				"data": map[string]interface{}{},
			},
			target: "_any",
			setupFn: func() {
				client.SetSigningMarshalFn(func(_ any) ([]byte, error) {
					return nil, errors.New("marshal boom")
				})
			},
			setupMocks: func() {
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to sign job data")
			},
		},
	}

	for _, tt := range withPKISignerTests {
		s.Run(tt.name, func() {
			tt.setupFn()
			tt.setupMocks()

			opts := &client.Options{
				Timeout:    30 * time.Second,
				JobsBucket: "jobs",
				StreamName: "JOBS",
				PKISigner:  signer,
			}
			c, err := newTrusted(s.mockNATSClient, opts)
			s.Require().NoError(err)

			tt.validateFunc(c.CreateJob(s.ctx, types.JobTypeModify, tt.opData, tt.target))
		})
	}
}

func (s *JobsPublicTestSuite) TestCountHosts() {
	done := func(statuses ...types.AgentJobStatus) map[string]job.AgentState {
		states := map[string]job.AgentState{}
		for i, st := range statuses {
			states[fmt.Sprintf("web-%02d", i+1)] = job.AgentState{Status: st}
		}

		return states
	}
	expected := []interface{}{"web-01", "web-02", "web-03"}

	tests := []struct {
		name         string
		target       string
		data         map[string]interface{}
		states       map[string]job.AgentState
		wantDone     int
		wantExpected int
	}{
		{
			name:         "when one host answered, it is 1 of 1",
			target:       "web-01",
			states:       done(types.AgentJobStatusCompleted),
			wantDone:     1,
			wantExpected: 1,
		},
		{
			name:         "when _any has no answer yet, it expects one host",
			target:       "_any",
			wantExpected: 1,
		},
		{
			name:   "when a host timed out, it is not done",
			target: "_all",
			data:   map[string]interface{}{"expected": expected},
			states: done(types.AgentJobStatusCompleted, types.AgentJobStatusFailed,
				types.AgentJobStatusStarted),
			wantDone:     2,
			wantExpected: 3,
		},
		{
			name:         "when the controller refused a host, the host is done",
			target:       "_all",
			data:         map[string]interface{}{"expected": expected[:2]},
			states:       done(types.AgentJobStatusCompleted, types.AgentJobStatusRefused),
			wantDone:     2,
			wantExpected: 2,
		},
		{
			name:         "when a label target expects three hosts, one answer is 1 of 3",
			target:       "group:web",
			data:         map[string]interface{}{"expected": expected},
			states:       done(types.AgentJobStatusSkipped),
			wantDone:     1,
			wantExpected: 3,
		},
		{
			name:         "when a broadcast has no expected, it expects the hosts with a state",
			target:       "_all",
			states:       done(types.AgentJobStatusNotFound, types.AgentJobStatusAcknowledged),
			wantDone:     1,
			wantExpected: 2,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			qj := &job.QueuedJob{Target: tt.target, AgentStates: tt.states}

			client.ExportCountHosts(qj, tt.data)

			s.Equal(tt.wantDone, qj.HostsDone)
			s.Equal(tt.wantExpected, qj.HostsExpected)
		})
	}
}

func (s *JobsPublicTestSuite) TestRetryJob() {
	tests := []struct {
		name         string
		jobID        string
		target       string
		setupMocks   func()
		validateFunc func(*client.CreateJobResult, error)
	}{
		{
			name:   "successful retry",
			jobID:  "job-123",
			target: "_any",
			setupMocks: func() {
				// Read original job
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-123","operation":{"type":"node.hostname.get","data":{}},"subject":"jobs.query._any"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-123").
					Return(mockEntry, nil)

				// CreateJob: store new job + status event + publish
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					Times(2)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)

				// Write retried event on original job
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(2), nil)
			},
			validateFunc: func(result *client.CreateJobResult, err error) {
				s.NoError(err)
				s.NotEmpty(result.JobID)
				s.Equal(types.JobStatusSubmitted, result.Status)
			},
		},
		{
			name:   "job not found",
			jobID:  "nonexistent",
			target: "_any",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.nonexistent").
					Return(nil, jetstream.ErrKeyNotFound)
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.Error(err)
				s.Contains(err.Error(), "job nonexistent: not found")
			},
		},
		{
			// No new job is stored or sent.
			name:   "the record of a different job is not sent again",
			jobID:  "job-2",
			target: "_any",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-1","operation":{"type":"node.hostname.get","data":{}},"subject":"jobs.query._any"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-2").
					Return(mockEntry, nil)
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.ErrorIs(err, client.ErrRecordNotForJob)
			},
		},
		{
			name:   "a failed read is the error, not a missing job",
			jobID:  "job-1",
			target: "_any",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-1").
					Return(nil, errors.New("nats: timeout"))
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.ErrorContains(err, "read job job-1: nats: timeout")
				s.NotErrorIs(err, job.ErrNotFound)
			},
		},
		{
			name:   "invalid job JSON",
			jobID:  "job-bad",
			target: "_any",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(`not json`))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-bad").
					Return(mockEntry, nil)
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to parse job data")
			},
		},
		{
			name:   "missing operation field",
			jobID:  "job-no-op",
			target: "_any",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-no-op","subject":"jobs.query._any"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-no-op").
					Return(mockEntry, nil)
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.Error(err)
				s.Contains(err.Error(), "job has no operation data")
			},
		},
		{
			name:   "a read that the old guess sent to the modify queue goes to the query queue",
			jobID:  "job-list",
			target: "_any",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-list","operation":{"type":"behavior.sysctl.list","data":{}},"subject":"jobs.query._any"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-list").
					Return(mockEntry, nil)
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					Times(3)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), job.BuildSubjectFromTarget(job.JobsQueryPrefix, "_any"), gomock.Any()).
					Return(nil)
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.NoError(err)
			},
		},
		{
			name:   "a job with sealed secrets is refused",
			jobID:  "job-sealed",
			target: "_any",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-sealed","operation":{"type":"behavior.user.create","data":{},"sealed_keys":{"m-1":"k"},"sealed_from":"f"},"subject":"jobs.modify._any"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-sealed").
					Return(mockEntry, nil)
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.ErrorIs(err, job.ErrSealedJob)
			},
		},
		{
			name:   "a job whose subject names no queue is refused",
			jobID:  "job-nosubject",
			target: "_any",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-nosubject","operation":{"type":"node.hostname.get","data":{}}}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-nosubject").
					Return(mockEntry, nil)
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.ErrorIs(err, job.ErrUnknownQueue)
			},
		},
		{
			name:   "create job fails",
			jobID:  "job-456",
			target: "_any",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-456","operation":{"type":"network.dns.update","data":{}},"subject":"jobs.modify._any"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-456").
					Return(mockEntry, nil)

				// CreateJob fails on KV put
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(0), errors.New("kv error"))
			},
			validateFunc: func(_ *client.CreateJobResult, err error) {
				s.Error(err)
				s.Contains(err.Error(), "failed to create retry job")
			},
		},
		{
			name:   "retried event put error is logged not returned",
			jobID:  "job-789",
			target: "_any",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-789","operation":{"type":"node.hostname.get","data":{}},"subject":"jobs.query._any"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-789").
					Return(mockEntry, nil)

				// CreateJob succeeds
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					Times(2)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)

				// Retried event put fails (should be logged, not returned)
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(0), errors.New("event put failed"))
			},
			validateFunc: func(result *client.CreateJobResult, err error) {
				s.NoError(err)
				s.NotEmpty(result.JobID)
				s.Equal(types.JobStatusSubmitted, result.Status)
			},
		},
		{
			name:   "empty target defaults to any",
			jobID:  "job-empty-target",
			target: "",
			setupMocks: func() {
				mockEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				mockEntry.EXPECT().Value().Return([]byte(
					`{"id":"job-empty-target","operation":{"type":"node.hostname.get","data":{}},"subject":"jobs.query._any"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-empty-target").
					Return(mockEntry, nil)

				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(1), nil).
					Times(2)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil)

				// Retried event
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
					Return(uint64(2), nil)
			},
			validateFunc: func(result *client.CreateJobResult, err error) {
				s.NoError(err)
				s.NotEmpty(result.JobID)
				s.Equal(types.JobStatusSubmitted, result.Status)
			},
		},
		{
			// The agent runs the new job only when its signed ID and subject
			// are the ones of the notification.
			name:   "a retry to a host goes to its machine ID, signed for its own ID and subject",
			jobID:  "job-123",
			target: "web-01",
			setupMocks: func() {
				c, err := newTrusted(s.mockNATSClient, &client.Options{
					JobsBucket: "jobs",
					StreamName: "JOBS",
					TargetResolver: func(_ context.Context, target string) string {
						return map[string]string{"web-01": "m-web-01"}[target]
					},
				})
				s.Require().NoError(err)
				s.jobsClient = c

				old := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				old.EXPECT().Value().Return([]byte(
					`{"id":"job-123","operation":{"type":"node.hostname.get","data":{}},"subject":"jobs.query.host.m_db_01"}`,
				))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs.job-123").
					Return(old, nil)

				var record struct {
					ID      string `json:"id"`
					Subject string `json:"subject"`
					Target  string `json:"target"`
				}
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Cond(func(key string) bool {
						return strings.HasPrefix(key, "jobs.")
					}), gomock.Any()).
					DoAndReturn(func(_ context.Context, _, key string, value []byte) (uint64, error) {
						var envelope job.SignedEnvelope
						s.Require().NoError(json.Unmarshal(value, &envelope))
						s.Require().NoError(json.Unmarshal(envelope.Payload, &record))
						s.Equal("jobs."+record.ID, key)
						s.Equal("web-01", record.Target)

						return uint64(1), nil
					})
				s.mockNATSClient.EXPECT().
					KVPut(gomock.Any(), "jobs", gomock.Cond(func(key string) bool {
						return strings.HasPrefix(key, "status.")
					}), gomock.Any()).
					Return(uint64(1), nil).
					Times(2)
				s.mockNATSClient.EXPECT().
					Publish(gomock.Any(), "jobs.query.host.m_web_01", gomock.Any()).
					DoAndReturn(func(_ context.Context, subject string, data []byte) error {
						s.Equal(record.Subject, subject)
						s.Equal(record.ID, string(data))

						return nil
					})
			},
			validateFunc: func(result *client.CreateJobResult, err error) {
				s.Require().NoError(err)
				s.NotEqual("job-123", result.JobID)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			tt.validateFunc(s.jobsClient.RetryJob(s.ctx, tt.jobID, tt.target))
		})
	}
}

// TestJobKeys: the list of the jobs, the summary of the queue and their
// copies read the keys of the jobs bucket one at a time, so the reads do
// not pass what the connection to NATS holds.
func (s *JobsPublicTestSuite) TestJobKeys() {
	const calls = 4
	var now, most atomic.Int32
	s.mockNATSClient.EXPECT().
		KVKeys(gomock.Any(), "jobs").
		DoAndReturn(func(context.Context, string, ...string) ([]string, error) {
			n := now.Add(1)
			defer now.Add(-1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			time.Sleep(20 * time.Millisecond)

			return []string{}, nil
		}).
		Times(calls * 2)
	s.mockNATSClient.EXPECT().
		StreamInfo(gomock.Any(), gomock.Any()).
		Return(nil, errors.New("stream not found")).
		Times(calls)

	var wg sync.WaitGroup
	for range calls {
		wg.Go(func() {
			_, err := s.jobsClient.ListJobs(s.ctx, "", false, 10, 0, nil)
			s.NoError(err)
		})
		wg.Go(func() {
			_, err := s.jobsClient.GetQueueSummary(s.ctx)
			s.NoError(err)
		})
	}
	wg.Wait()

	s.Equal(int32(1), most.Load())
}

func (s *JobsPublicTestSuite) TestGetQueueSummary() {
	tests := []struct {
		name         string
		setupMocks   func()
		validateFunc func(*job.QueueStats, error)
	}{
		{
			name: "when the bucket is empty returns empty stats",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return([]string{}, nil)
				s.mockNATSClient.EXPECT().
					StreamInfo(gomock.Any(), gomock.Any()).
					Return(nil, errors.New("stream not found"))
			},
			validateFunc: func(stats *job.QueueStats, err error) {
				s.NoError(err)
				s.NotNil(stats)
				s.Equal(0, stats.TotalJobs)
				s.Equal(0, stats.StatusCounts["submitted"])
				s.Equal(0, stats.StatusCounts["processing"])
				s.Equal(0, stats.StatusCounts["completed"])
				s.Equal(0, stats.StatusCounts["failed"])
				s.Equal(0, stats.DLQCount)
			},
		},
		{
			name: "when keys error returns error",
			setupMocks: func() {
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return(nil, errors.New("connection failed"))
			},
			validateFunc: func(_ *job.QueueStats, err error) {
				s.Error(err)
				s.Contains(err.Error(), "error fetching keys")
			},
		},
		{
			name: "when jobs exist returns correct status counts",
			setupMocks: func() {
				keys := []string{
					// Job 1: submitted + acknowledged + started + completed → completed
					"status.job-1.submitted._api.100",
					"status.job-1.acknowledged.agent1.101",
					"status.job-1.started.agent1.102",
					"status.job-1.completed.agent1.103",
					// Job 2: submitted + acknowledged + started → processing
					"status.job-2.submitted._api.200",
					"status.job-2.acknowledged.agent1.201",
					"status.job-2.started.agent1.202",
					// Job 3: submitted + failed → failed
					"status.job-3.submitted._api.300",
					"status.job-3.failed.agent1.301",
					// Job 4: submitted only → submitted
					"status.job-4.submitted._api.400",
					// Job 5: retried → completed
					"status.job-5.submitted._api.500",
					"status.job-5.retried.agent1.501",
					// Each job's own key; responses are not counted
					"jobs.job-1",
					"jobs.job-2",
					"jobs.job-3",
					"jobs.job-4",
					"jobs.job-5",
					"responses.job-1.agent1.103",
				}
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return(keys, nil)
				s.mockNATSClient.EXPECT().
					StreamInfo(gomock.Any(), "JOBS-DLQ").
					Return(nil, errors.New("no stream"))
			},
			validateFunc: func(stats *job.QueueStats, err error) {
				s.NoError(err)
				s.NotNil(stats)
				s.Equal(5, stats.TotalJobs)
				s.Equal(1, stats.StatusCounts["submitted"])
				s.Equal(1, stats.StatusCounts["processing"])
				s.Equal(2, stats.StatusCounts["completed"])
				s.Equal(1, stats.StatusCounts["failed"])
				s.Equal(0, stats.DLQCount)
			},
		},
		{
			name: "when DLQ has messages includes DLQ count",
			setupMocks: func() {
				keys := []string{
					"jobs.job-1",
					"status.job-1.submitted._api.100",
				}
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return(keys, nil)
				s.mockNATSClient.EXPECT().
					StreamInfo(gomock.Any(), "JOBS-DLQ").
					Return(&jetstream.StreamInfo{
						State: jetstream.StreamState{Msgs: 3},
					}, nil)
			},
			validateFunc: func(stats *job.QueueStats, err error) {
				s.NoError(err)
				s.NotNil(stats)
				s.Equal(1, stats.TotalJobs)
				s.Equal(1, stats.StatusCounts["submitted"])
				s.Equal(0, stats.StatusCounts["processing"])
				s.Equal(0, stats.StatusCounts["completed"])
				s.Equal(0, stats.StatusCounts["failed"])
				s.Equal(3, stats.DLQCount)
			},
		},
		{
			name: "when malformed status key is skipped",
			setupMocks: func() {
				keys := []string{
					"jobs.job-1",
					"status.incomplete",
					"status.job-1.submitted._api.100",
					"status.job-1.completed.agent1.101",
				}
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return(keys, nil)
				s.mockNATSClient.EXPECT().
					StreamInfo(gomock.Any(), "JOBS-DLQ").
					Return(nil, errors.New("no stream"))
			},
			validateFunc: func(stats *job.QueueStats, err error) {
				s.NoError(err)
				s.NotNil(stats)
				s.Equal(1, stats.TotalJobs)
				s.Equal(0, stats.StatusCounts["submitted"])
				s.Equal(0, stats.StatusCounts["processing"])
				s.Equal(1, stats.StatusCounts["completed"])
				s.Equal(0, stats.StatusCounts["failed"])
				s.Equal(0, stats.DLQCount)
			},
		},
		{
			name: "when DLQ error returns zero DLQ count",
			setupMocks: func() {
				keys := []string{
					"jobs.job-1",
					"status.job-1.submitted._api.100",
					"status.job-1.completed.agent1.101",
				}
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return(keys, nil)
				s.mockNATSClient.EXPECT().
					StreamInfo(gomock.Any(), "JOBS-DLQ").
					Return(nil, errors.New("stream not found"))
			},
			validateFunc: func(stats *job.QueueStats, err error) {
				s.NoError(err)
				s.NotNil(stats)
				s.Equal(1, stats.TotalJobs)
				s.Equal(0, stats.StatusCounts["submitted"])
				s.Equal(0, stats.StatusCounts["processing"])
				s.Equal(1, stats.StatusCounts["completed"])
				s.Equal(0, stats.StatusCounts["failed"])
				s.Equal(0, stats.DLQCount)
			},
		},
		{
			name: "when a job has no event yet it is submitted, and a deleted job's events count for nothing",
			setupMocks: func() {
				keys := []string{
					// job-1 was just sent: no agent wrote an event yet.
					"jobs.job-1",
					// job-2 was deleted, and its events stayed.
					"status.job-2.submitted._api.100",
					"status.job-2.failed.agent1.101",
				}
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs").
					Return(keys, nil)
				s.mockNATSClient.EXPECT().
					StreamInfo(gomock.Any(), "JOBS-DLQ").
					Return(nil, errors.New("no stream"))
			},
			validateFunc: func(stats *job.QueueStats, err error) {
				s.NoError(err)
				s.Equal(1, stats.TotalJobs)
				s.Equal(1, stats.StatusCounts["submitted"])
				s.Equal(0, stats.StatusCounts["failed"])
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			tt.validateFunc(s.jobsClient.GetQueueSummary(s.ctx))
		})
	}
}

func (s *JobsPublicTestSuite) TestComputeStatusFromKeyNames() {
	tests := []struct {
		name             string
		keys             []string
		expectedOrderIDs []string
		validateFunc     func(map[string]string)
	}{
		{
			name:             "empty keys",
			keys:             []string{},
			expectedOrderIDs: nil,
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{}, got)
			},
		},
		{
			name:             "only jobs keys no status events",
			keys:             []string{"jobs.job-1", "jobs.job-2"},
			expectedOrderIDs: []string{"job-2", "job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{}, got)
			},
		},
		{
			name: "single agent completed",
			keys: []string{
				"jobs.job-1",
				"status.job-1.submitted._api.100",
				"status.job-1.acknowledged.agent1.101",
				"status.job-1.started.agent1.102",
				"status.job-1.completed.agent1.103",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "completed",
				}, got)
			},
		},
		{
			name: "single agent failed",
			keys: []string{
				"jobs.job-1",
				"status.job-1.submitted._api.100",
				"status.job-1.acknowledged.agent1.101",
				"status.job-1.started.agent1.102",
				"status.job-1.failed.agent1.103",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "failed",
				}, got)
			},
		},
		{
			name: "single agent processing",
			keys: []string{
				"jobs.job-1",
				"status.job-1.submitted._api.100",
				"status.job-1.acknowledged.agent1.101",
				"status.job-1.started.agent1.102",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "processing",
				}, got)
			},
		},
		{
			name: "submitted only via api",
			keys: []string{
				"jobs.job-1",
				"status.job-1.submitted._api.100",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "submitted",
				}, got)
			},
		},
		{
			name: "acknowledged only agent shows processing",
			keys: []string{
				"jobs.job-1",
				"status.job-1.submitted._api.100",
				"status.job-1.acknowledged.agent1.101",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "processing",
				}, got)
			},
		},
		{
			name: "multi-agent partial failure",
			keys: []string{
				"jobs.job-1",
				"status.job-1.submitted._api.100",
				"status.job-1.completed.agent1.101",
				"status.job-1.failed.agent2.102",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "partial_failure",
				}, got)
			},
		},
		{
			name: "multi-agent all completed",
			keys: []string{
				"jobs.job-1",
				"status.job-1.completed.agent1.101",
				"status.job-1.completed.agent2.102",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "completed",
				}, got)
			},
		},
		{
			name: "multi-agent one still processing",
			keys: []string{
				"jobs.job-1",
				"status.job-1.completed.agent1.101",
				"status.job-1.started.agent2.102",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "processing",
				}, got)
			},
		},
		{
			name: "retried counts as completed",
			keys: []string{
				"jobs.job-1",
				"status.job-1.submitted._api.100",
				"status.job-1.retried.agent1.101",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "completed",
				}, got)
			},
		},
		{
			name: "multiple jobs mixed statuses",
			keys: []string{
				"jobs.job-1",
				"jobs.job-2",
				"jobs.job-3",
				"status.job-1.completed.agent1.101",
				"status.job-2.started.agent1.201",
				"status.job-3.failed.agent1.301",
			},
			expectedOrderIDs: []string{"job-3", "job-2", "job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "completed",
					"job-2": "processing",
					"job-3": "failed",
				}, got)
			},
		},
		{
			name: "malformed status key skipped",
			keys: []string{
				"jobs.job-1",
				"status.incomplete",
				"status.job-1.completed.agent1.101",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "completed",
				}, got)
			},
		},
		{
			name: "non-job non-status keys ignored",
			keys: []string{
				"jobs.job-1",
				"responses.job-1.agent1.100",
				"status.job-1.completed.agent1.101",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "completed",
				}, got)
			},
		},
		{
			name:             "empty job ID after trim skipped",
			keys:             []string{"jobs."},
			expectedOrderIDs: nil,
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{}, got)
			},
		},
		{
			name: "single agent skipped",
			keys: []string{
				"jobs.job-1",
				"status.job-1.submitted._api.100",
				"status.job-1.acknowledged.agent1.101",
				"status.job-1.started.agent1.102",
				"status.job-1.skipped.agent1.103",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "skipped",
				}, got)
			},
		},
		{
			name: "multi-agent all skipped",
			keys: []string{
				"jobs.job-1",
				"status.job-1.skipped.agent1.101",
				"status.job-1.skipped.agent2.102",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "skipped",
				}, got)
			},
		},
		{
			name: "a result that the controller refused outranks the agent's completed",
			keys: []string{
				"jobs.job-1",
				"status.job-1.completed.agent1.101",
				"status.job-1.refused.agent1.102",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{"job-1": "failed"}, got)
			},
		},
		{
			name: "multi-agent skipped and completed shows completed",
			keys: []string{
				"jobs.job-1",
				"status.job-1.skipped.agent1.101",
				"status.job-1.completed.agent2.102",
			},
			expectedOrderIDs: []string{"job-1"},
			validateFunc: func(got map[string]string) {
				s.Equal(map[string]string{
					"job-1": "completed",
				}, got)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			orderedIDs, statuses := client.ExportComputeStatusFromKeyNames(tt.keys)

			s.Equal(tt.expectedOrderIDs, orderedIDs)
			tt.validateFunc(statuses)
		})
	}
}

// TestJobStatusOf runs the same rows through the two paths of the status of
// a job: the list, from the key names, and the status of one job, from the
// events. The two give one status, by one rule (osapi-io/osapi#2278).
func (s *JobsPublicTestSuite) TestJobStatusOf() {
	tests := []struct {
		name         string
		hosts        map[string]types.AgentJobStatus
		validateFunc func(list types.JobStatus, get types.JobStatus)
	}{
		{
			name: "when no host has an event, it is submitted",
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusSubmitted, list)
				s.Equal(types.JobStatusSubmitted, get)
			},
		},
		{
			name: "when only the controller has events, it is submitted",
			hosts: map[string]types.AgentJobStatus{
				"_api": types.AgentJobStatusSubmitted,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusSubmitted, list)
				s.Equal(types.JobStatusSubmitted, get)
			},
		},
		{
			name: "when a host started and one completed, it is processing",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusStarted,
				"web-02": types.AgentJobStatusCompleted,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusProcessing, list)
				s.Equal(types.JobStatusProcessing, get)
			},
		},
		{
			name: "when a host was refused and one completed, it is partial_failure",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusRefused,
				"web-02": types.AgentJobStatusCompleted,
				"web-03": types.AgentJobStatusPending,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusPartialFailure, list)
				s.Equal(types.JobStatusPartialFailure, get)
			},
		},
		{
			name: "when a host completed and one is pending, it is processing",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusCompleted,
				"web-02": types.AgentJobStatusPending,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusProcessing, list)
				s.Equal(types.JobStatusProcessing, get)
			},
		},
		{
			name: "when a host failed and one is pending, it is processing",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusFailed,
				"web-02": types.AgentJobStatusPending,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusProcessing, list)
				s.Equal(types.JobStatusProcessing, get)
			},
		},
		{
			name: "when the one host is pending, it is processing",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusPending,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusProcessing, list)
				s.Equal(types.JobStatusProcessing, get)
			},
		},
		{
			name: "when a host failed and none completed, it is failed",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusFailed,
				"web-02": types.AgentJobStatusNotFound,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusFailed, list)
				s.Equal(types.JobStatusFailed, get)
			},
		},
		{
			name: "when a host completed and the rest skipped or found nothing, it is completed",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusCompleted,
				"web-02": types.AgentJobStatusSkipped,
				"web-03": types.AgentJobStatusNotFound,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusCompleted, list)
				s.Equal(types.JobStatusCompleted, get)
			},
		},
		{
			name: "when a host found nothing and the rest skipped, it is not_found",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusNotFound,
				"web-02": types.AgentJobStatusSkipped,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusNotFound, list)
				s.Equal(types.JobStatusNotFound, get)
			},
		},
		{
			name: "when each host skipped, it is skipped",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusSkipped,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusSkipped, list)
				s.Equal(types.JobStatusSkipped, get)
			},
		},
		{
			name: "when a host has only an event that is not its own, it is submitted",
			hosts: map[string]types.AgentJobStatus{
				"web-01": types.AgentJobStatusSubmitted,
			},
			validateFunc: func(list types.JobStatus, get types.JobStatus) {
				s.Equal(types.JobStatusSubmitted, list)
				s.Equal(types.JobStatusSubmitted, get)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			keys := []string{}
			for host, st := range tc.hosts {
				keys = append(keys, fmt.Sprintf("status.job-s.%s.%s.1", st, host))
			}

			_, light := client.ExportComputeStatusFromKeyNames(
				append([]string{"jobs.job-s"}, keys...),
			)
			list := types.JobStatusSubmitted
			if st, ok := light["job-s"]; ok {
				list = types.JobStatus(st)
			}

			record := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
			record.EXPECT().Value().Return([]byte(
				`{"id":"job-s","operation":{"type":"behavior.sysctl.get"},"created":"2024-01-01T00:00:00Z"}`,
			))
			s.mockNATSClient.EXPECT().KVGet(gomock.Any(), "jobs", "jobs.job-s").Return(record, nil)
			s.mockNATSClient.EXPECT().
				KVKeys(gomock.Any(), "jobs", "status.job-s.>").
				Return(keys, nil)
			s.mockNATSClient.EXPECT().
				KVKeys(gomock.Any(), "jobs", "responses.job-s.>").
				Return([]string{}, nil)
			for host, st := range tc.hosts {
				event := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				event.EXPECT().Value().Return([]byte(fmt.Sprintf(
					`{"hostname":%q,"event":%q,"timestamp":"2024-01-01T00:00:01Z"}`, host, st,
				)))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", fmt.Sprintf("status.job-s.%s.%s.1", st, host)).
					Return(event, nil)
			}
			got, err := s.jobsClient.GetJobStatus(s.ctx, "job-s")
			s.Require().NoError(err)

			tc.validateFunc(list, got.Status)
		})
	}
}

// TestSetPKISigner verifies that wiring the signer after construction, the
// path cmd/ uses once the controller or agent keypair finishes loading,
// turns signing on or off exactly like passing it via Options at
// construction time.
func (s *JobsPublicTestSuite) TestSetPKISigner() {
	signer, _ := newSigner(gomock.NewController(s.T()))

	opData := map[string]interface{}{
		"type": "node.hostname.get",
		"data": map[string]interface{}{},
	}

	tests := []struct {
		name         string
		signer       client.PKISigner
		wantErr      error
		validateFunc func(storedJobData []byte)
	}{
		{
			name:   "when signer is set after construction signing turns on",
			signer: signer,
			validateFunc: func(storedJobData []byte) {
				var envelope job.SignedEnvelope
				s.NoError(json.Unmarshal(storedJobData, &envelope))
				s.NotEmpty(envelope.Signature)
				s.Equal("SHA256:test-fingerprint", envelope.Fingerprint)
			},
		},
		{
			name:    "when signer is cleared after construction the job client writes no job",
			wantErr: client.ErrNoSigner,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c, err := newTrusted(s.mockNATSClient, &client.Options{
				Timeout:    30 * time.Second,
				JobsBucket: "jobs",
				StreamName: "JOBS",
			})
			s.Require().NoError(err)
			c.SetPKISigner(tt.signer)

			if tt.wantErr != nil {
				_, err = c.CreateJob(s.ctx, types.JobTypeModify, opData, "_any")
				s.ErrorIs(err, tt.wantErr)

				return
			}

			var storedJobData []byte
			s.mockNATSClient.EXPECT().
				KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, _ string, key string, data []byte) (uint64, error) {
					if strings.HasPrefix(key, "jobs.") {
						storedJobData = data
					}
					return uint64(1), nil
				}).
				Times(2)
			s.mockNATSClient.EXPECT().
				Publish(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil)

			_, err = c.CreateJob(s.ctx, types.JobTypeModify, opData, "_any")
			s.Require().NoError(err)

			tt.validateFunc(storedJobData)
		})
	}
}

// TestSignedJobRecord reads a job record that the controller signed, as it
// does with PKI on: the created time, the operation and the target are the
// envelope's payload, and a record whose signature fails is an error.
func (s *JobsPublicTestSuite) TestSignedJobRecord() {
	signer, _ := newSignerWithControllerKey(gomock.NewController(s.T()))
	jobID := "signed-job-1"
	record := []byte(fmt.Sprintf(
		`{"id":"%s","status":"submitted","created":"2026-11-18T20:57:13Z","subject":"jobs.query._all","target":"_all","operation":{"type":"node.hostname.get"}}`,
		jobID,
	))
	signed, err := client.ExportWrapInSignedEnvelope(signer, "", record)
	s.Require().NoError(err)
	var envelope job.SignedEnvelope
	s.Require().NoError(json.Unmarshal(signed, &envelope))
	envelope.Signature[0] ^= 0xFF
	tampered, err := json.Marshal(envelope)
	s.Require().NoError(err)

	tests := []struct {
		name         string
		value        []byte
		validateFunc func(qj *job.QueuedJob, err error)
	}{
		{
			name:  "when the record is signed, its fields are the payload's",
			value: signed,
			validateFunc: func(qj *job.QueuedJob, err error) {
				s.Require().NoError(err)
				s.Equal("2026-11-18T20:57:13Z", qj.Created)
				s.Equal("_all", qj.Target)
				s.Equal("node.hostname.get", qj.Operation["type"])
			},
		},
		{
			name:  "when the record's signature fails, it is an error",
			value: tampered,
			validateFunc: func(_ *job.QueuedJob, err error) {
				s.ErrorContains(err, "failed to verify job data")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
			entry.EXPECT().Value().Return(tt.value)
			s.mockNATSClient.EXPECT().
				KVGet(gomock.Any(), "jobs", "jobs."+jobID).
				Return(entry, nil)
			s.mockNATSClient.EXPECT().
				KVKeys(gomock.Any(), "jobs", gomock.Any()).
				Return([]string{}, nil).
				AnyTimes()

			c, err := newTrusted(s.mockNATSClient, &client.Options{
				Timeout:    30 * time.Second,
				JobsBucket: "jobs",
				StreamName: "JOBS",
				PKISigner:  signer,
			})
			s.Require().NoError(err)

			tt.validateFunc(c.GetJobStatus(s.ctx, jobID))
		})
	}
}

// TestJobSignedBeforeARotation reads a job that a controller key signed
// before a rotation: each key that the controller still holds for its stored
// records verifies it, and a key that it no longer holds does not.
func (s *JobsPublicTestSuite) TestJobSignedBeforeARotation() {
	old, oldPub := newSignerWithControllerKey(gomock.NewController(s.T()))
	_, currentPub := newSignerWithControllerKey(gomock.NewController(s.T()))
	jobID := "rotated-job-1"
	record := []byte(fmt.Sprintf(
		`{"id":"%s","created":"2026-11-18T20:57:13Z","target":"_all","operation":{"type":"node.hostname.get"}}`,
		jobID,
	))
	signedByOld, err := client.ExportWrapInSignedEnvelope(old, "", record)
	s.Require().NoError(err)

	tests := []struct {
		name         string
		value        []byte
		keys         []pki.PublicKey
		validateFunc func(qj *job.QueuedJob, err error)
	}{
		{
			name:  "when a key that a rotation replaced signed it, it reads",
			value: signedByOld,
			keys:  []pki.PublicKey{currentPub, oldPub},
			validateFunc: func(qj *job.QueuedJob, err error) {
				s.Require().NoError(err)
				s.Equal("_all", qj.Target)
			},
		},
		{
			name:  "when no key that the controller holds signed it, it is an error",
			value: signedByOld,
			keys:  []pki.PublicKey{currentPub},
			validateFunc: func(_ *job.QueuedJob, err error) {
				s.ErrorContains(err, "invalid signature on signed envelope")
			},
		},
		{
			name:  "when the controller holds no key, it is an error",
			value: signedByOld,
			validateFunc: func(_ *job.QueuedJob, err error) {
				s.ErrorIs(err, client.ErrNoSigner)
			},
		},
		{
			name:  "when the record is not signed, no key is tried",
			value: record,
			keys:  []pki.PublicKey{currentPub, oldPub},
			validateFunc: func(_ *job.QueuedJob, err error) {
				s.ErrorIs(err, client.ErrNotSigned)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			signer := jobmocks.NewMockPKISigner(s.mockCtrl)
			signer.EXPECT().StoredRecordKeys().Return(tt.keys).AnyTimes()
			signer.EXPECT().ControllerPublicKey().Return(currentPub).AnyTimes()
			signer.EXPECT().Fingerprint().Return("SHA256:current").AnyTimes()
			entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
			entry.EXPECT().Value().Return(tt.value)
			s.mockNATSClient.EXPECT().
				KVGet(gomock.Any(), "jobs", "jobs."+jobID).
				Return(entry, nil)
			s.mockNATSClient.EXPECT().
				KVKeys(gomock.Any(), "jobs", gomock.Any()).
				Return([]string{}, nil).
				AnyTimes()

			// client.New, not newTrusted: newTrusted signs each value that
			// is not signed, and this test reads one that is not.
			c, err := client.New(slog.Default(), s.mockNATSClient, &client.Options{
				Timeout:    30 * time.Second,
				JobsBucket: "jobs",
				StreamName: "JOBS",
				PKISigner:  signer,
			})
			s.Require().NoError(err)

			tt.validateFunc(c.GetJobStatus(s.ctx, jobID))
		})
	}
}

// TestWithoutKeys reads with a job client that is missing a key: with no
// signer it reads no job record, and with no agent keys it reports no
// response, so no value is read unverified.
func (s *JobsPublicTestSuite) TestWithoutKeys() {
	jobID := "no-keys-1"
	record := []byte(fmt.Sprintf(
		`{"id":"%s","status":"unprocessed","created":"2026-11-18T20:57:13Z","subject":"jobs.query.host.server1","operation":{"type":"node.hostname.get"}}`,
		jobID,
	))
	responseKey := "responses." + jobID + ".server1.12345"

	tests := []struct {
		name         string
		signer       client.PKISigner
		setupMocks   func()
		validateFunc func(qj *job.QueuedJob, err error)
	}{
		{
			name: "when the job client has no signer, it reads no job record",
			setupMocks: func() {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(controllerSigned(record))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs."+jobID).
					Return(entry, nil)
			},
			validateFunc: func(_ *job.QueuedJob, err error) {
				s.ErrorIs(err, client.ErrNoSigner)
			},
		},
		{
			name:   "when the job client has no agent keys, it reports no response",
			signer: testSigner{},
			setupMocks: func() {
				entry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				entry.EXPECT().Value().Return(controllerSigned(record))
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", "jobs."+jobID).
					Return(entry, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "status."+jobID+".>").
					Return([]string{}, nil)
				s.mockNATSClient.EXPECT().
					KVKeys(gomock.Any(), "jobs", "responses."+jobID+".>").
					Return([]string{responseKey}, nil)
				respEntry := jobmocks.NewMockKeyValueEntry(s.mockCtrl)
				respEntry.EXPECT().Value().Return(
					agentSigned(responseKey, []byte(`{"status":"completed","hostname":"server1"}`)),
				)
				s.mockNATSClient.EXPECT().
					KVGet(gomock.Any(), "jobs", responseKey).
					Return(respEntry, nil)
			},
			validateFunc: func(qj *job.QueuedJob, err error) {
				s.Require().NoError(err)
				s.Empty(qj.Responses)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.setupMocks()

			c, err := client.New(slog.Default(), s.mockNATSClient, &client.Options{
				Timeout:    30 * time.Second,
				JobsBucket: "jobs",
				StreamName: "JOBS",
			})
			s.Require().NoError(err)
			c.SetPKISigner(tt.signer)

			tt.validateFunc(c.GetJobStatus(s.ctx, jobID))
		})
	}
}

func TestJobsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(JobsPublicTestSuite))
}

// createWired creates a job with a client that wire sets up, and returns
// the record of the job that the client stored.
func (s *JobsPublicTestSuite) createWired(
	wire func(c *client.Client),
) []byte {
	opts := &client.Options{
		Timeout:    30 * time.Second,
		JobsBucket: "jobs",
		StreamName: "JOBS",
	}
	c, err := newTrusted(s.mockNATSClient, opts)
	s.Require().NoError(err)
	wire(c)

	var stored []byte
	s.mockNATSClient.EXPECT().
		KVPut(gomock.Any(), "jobs", gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, key string, data []byte) (uint64, error) {
			if strings.HasPrefix(key, "jobs.") {
				stored = data
			}

			return uint64(1), nil
		}).
		Times(2)
	s.mockNATSClient.EXPECT().
		Publish(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil)

	_, err = c.CreateJob(s.ctx, types.JobTypeModify, map[string]interface{}{
		"type": "node.hostname.get",
		"data": map[string]interface{}{},
	}, "_any")
	s.Require().NoError(err)

	return stored
}

// TestSetMachineID: the agent stamps its machine ID on what it signs, so
// the controller knows which stored key to check it against.
func (s *JobsPublicTestSuite) TestSetMachineID() {
	signer, _ := newSigner(gomock.NewController(s.T()))

	tests := []struct {
		name         string
		machineID    string
		validateFunc func(envelope job.SignedEnvelope)
	}{
		{
			name:      "when a machine ID is set it is stamped on signed payloads",
			machineID: "machine-001",
			validateFunc: func(envelope job.SignedEnvelope) {
				s.Equal("machine-001", envelope.MachineID)
			},
		},
		{
			name: "when no machine ID is set the envelope carries none",
			validateFunc: func(envelope job.SignedEnvelope) {
				s.Empty(envelope.MachineID)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			stored := s.createWired(func(c *client.Client) {
				c.SetPKISigner(signer)
				if tt.machineID != "" {
					c.SetMachineID(tt.machineID)
				}
			})

			var envelope job.SignedEnvelope
			s.Require().NoError(json.Unmarshal(stored, &envelope))
			tt.validateFunc(envelope)
		})
	}
}

// TestSetAgentKeyStore: the controller hands the client the store that
// verifies agent responses.
func (s *JobsPublicTestSuite) TestSetAgentKeyStore() {
	signer, _ := newSigner(gomock.NewController(s.T()))

	tests := []struct {
		name         string
		wire         func(c *client.Client)
		validateFunc func(envelope job.SignedEnvelope)
	}{
		{
			// Nothing to verify against: the job still signs as before,
			// which is the pre-enforcement behaviour.
			name: "when the key store is cleared responses are not verified",
			wire: func(c *client.Client) {
				c.SetAgentKeyStore(jobmocks.NewMockAgentKeyStore(s.mockCtrl))
				c.SetAgentKeyStore(nil)
			},
			validateFunc: func(envelope job.SignedEnvelope) {
				s.NotEmpty(envelope.Signature)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			stored := s.createWired(func(c *client.Client) {
				c.SetPKISigner(signer)
				tt.wire(c)
			})

			var envelope job.SignedEnvelope
			s.Require().NoError(json.Unmarshal(stored, &envelope))
			tt.validateFunc(envelope)
		})
	}
}

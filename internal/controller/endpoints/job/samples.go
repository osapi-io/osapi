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

package job

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The values of the samples: a status, a time and an agent, and an ID that
// is not a UUID, which the refusals give.
const (
	sampleStatus   = "completed"
	sampleCreated  = "2026-01-15T09:58:12Z"
	sampleHostname = "web-01"
	sampleUpdated  = "2026-01-15T09:58:13Z"
	invalidID      = "not-a-uuid"
)

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them.
var (
	sampleID      = "550e8400-e29b-41d4-a716-446655440000"
	sampleChanged = true

	sampleDetail = DetailResponse{
		ID:      sampleID,
		Status:  sampleStatus,
		Created: sampleCreated,
		Target:  sampleHostname,
		Operation: &Operation{
			Type:  "behavior.sysctl.update",
			Words: "sysctl · update",
			Data:  map[string]any{"key": "net.ipv4.ip_forward", "value": "1"},
		},
		HostsDone:     1,
		HostsExpected: 1,
		Hostname:      sampleHostname,
		UpdatedAt:     sampleUpdated,
		Changed:       &sampleChanged,
		Responses: []Response{{
			Hostname: sampleHostname, Status: sampleStatus, Changed: &sampleChanged,
			Data: map[string]any{"key": "net.ipv4.ip_forward", "changed": true},
			Steps: []types.Step{{
				Behavior: "managedfile", Method: "update", Changed: &sampleChanged, DurationMS: 1,
			}},
		}},
		Chain: []string{"web-01: managedfile update (changed)"},
		AgentStates: []AgentState{
			{Hostname: sampleHostname, Status: sampleStatus, Duration: "184ms"},
		},
		Timeline: []TimelineEvent{
			{Timestamp: sampleCreated, Event: "submitted", Message: "job created"},
			{Timestamp: sampleCreated, Event: "acknowledged", Hostname: sampleHostname},
			{Timestamp: sampleUpdated, Event: sampleStatus, Hostname: sampleHostname},
		},
	}

	sampleList = ListJobsResponse{
		TotalItems: 2,
		StatusCounts: map[types.JobStatus]int{
			types.JobStatusCompleted: 1,
			types.JobStatusFailed:    1,
		},
		// An item of the list has no answer, state or event of a host: only
		// a get reads them.
		Items: []DetailResponse{
			{
				ID:            sampleID,
				Status:        sampleStatus,
				Created:       sampleCreated,
				Target:        sampleHostname,
				Operation:     sampleDetail.Operation,
				HostsDone:     1,
				HostsExpected: 1,
				Hostname:      sampleHostname,
				UpdatedAt:     sampleUpdated,
				Changed:       &sampleChanged,
			},
			{
				ID:        "7c9e6679-7425-40de-944b-e07fc1f90ae7",
				Status:    "failed",
				Created:   "2026-01-15T09:41:03Z",
				Target:    string(types.TargetAll),
				Operation: &Operation{Type: "behavior.package.update", Words: "package · update"},
				// One host of three timed out.
				HostsDone:     2,
				HostsExpected: 3,
				Error:         "apt-get: unable to lock the administration directory",
			},
		},
	}

	sampleRetry = CreateJobResponse{
		JobID:     "9b2e4c6a-8d0f-4a1b-b3c5-d7e9f1a2b4c6",
		Status:    types.JobStatusSubmitted,
		Revision:  42,
		Timestamp: "2026-01-15T10:00:00Z",
	}
)

var sampleDeadLetters = DeadLetterList{
	TotalItems: 654,
	Items: []DeadLetter{{
		Seq: 654, Time: time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC),
		JobID: "550e8400-e29b-41d4-a716-446655440000", Target: "_all",
		Operation:  &Operation{Type: "behavior.hostname.get", Words: "hostname · get"},
		JobStatus:  types.JobStatusSubmitted,
		Error:      "agent did not answer",
		Deliveries: 5, Consumer: "jobs-agent",
	}},
}

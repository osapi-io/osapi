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

package audit

import (
	"time"

	auditstore "github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them.
var (
	sampleSinks = SinksResponse{
		TotalItems: 2,
		Items: []Sink{
			{
				Name: "siem", Type: "webhook", Destination: "https://siem.example.com/osapi",
				Reconciler: "audit-sink-siem",
				Position:   1287, Backlog: 0,
				DeliveredAt: time.Date(2026, time.January, 15, 9, 58, 13, 0, time.UTC),
			},
			{
				Name: "logs", Type: "syslog", Destination: "syslog.example.com:6514",
				Reconciler: "audit-sink-logs",
				Position:   1040, Backlog: 247,
				DeliveredAt: time.Date(2026, time.January, 15, 9, 41, 2, 0, time.UTC),
				Error:       "connect to syslog.example.com:6514: connection refused",
				ErrorAt:     time.Date(2026, time.January, 15, 9, 58, 10, 0, time.UTC),
			},
		},
	}

	sampleEntry = Entry{
		ID:           "550e8400-e29b-41d4-a716-446655440000",
		Timestamp:    time.Date(2026, time.January, 15, 9, 58, 12, 0, time.UTC),
		User:         "ops@example.com",
		What:         "Update sysctl",
		Actor:        string(auditstore.ActorUser),
		Roles:        []types.Role{types.RoleAdmin},
		Method:       "PUT",
		Path:         "/api/node/web-01/sysctl/net.ipv4.ip_forward",
		ResponseCode: 200,
		Result:       auditstore.ResultOK,
		DurationMs:   184,
		SourceIP:     "192.0.2.5",
		OperationID:  "UpdateSysctl",
		TraceID:      "26e448c9dbe1c4a8d216a98c675079c9",
		JobID:        "7c9e6679-7425-40de-944b-e07fc1f90ae7",
		Steps: []HostSteps{{
			Hostname: "web-01",
			Steps: []types.Step{{
				Behavior:   "managedfile",
				Method:     "update",
				Changed:    &sampleChanged,
				DurationMS: 31,
			}},
		}},
		Chain: []string{"web-01: managedfile update (changed)"},
		Hosts: map[string]int{auditstore.HostChanged: 1},
	}

	sampleChanged = true

	sampleList = ListAuditResponse{
		TotalItems:   2,
		Writes:       1,
		Reads:        1,
		ResultCounts: map[string]int{"ok": 2, "refused": 0, "rejected": 0, "failed": 0},
		Items: []Entry{
			sampleEntry,
			{
				ID:           "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				Timestamp:    time.Date(2026, time.January, 15, 9, 41, 3, 0, time.UTC),
				User:         "ci@example.com",
				What:         "Get agents",
				Actor:        string(auditstore.ActorUser),
				Roles:        []types.Role{types.RoleRead},
				Method:       "GET",
				Path:         "/api/agent",
				ResponseCode: 200,
				Result:       auditstore.ResultOK,
				DurationMs:   12,
				SourceIP:     "192.0.2.9",
				OperationID:  "GetAgents",
			},
		},
	}

	sampleExport = ExportAuditResponse{Items: sampleList.Items}

	sampleGet = EntryResponse{Entry: sampleEntry}
)

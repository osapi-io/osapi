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

package health

import (
	"time"

	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The version, the uptime and the host of the samples.
const (
	sampleVersion = "v1.4.0"
	sampleUptime  = "51h3m"
	sampleHost    = "osapi-01"
)

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them. Their times are relative to the time that the
// docs generator fixes, 2026-01-15 10:00 UTC.
var (
	sampleAt = time.Date(2026, time.January, 15, 9, 59, 30, 0, time.UTC)

	sampleLiveness = Response{Status: "ok"}
	sampleReady    = ReadyResponse{Status: "ready"}

	// sampleTimeline is a controller that took a lease after its start, with
	// a part that failed.
	sampleTimeline = TimelineResponse{Items: []ComponentEvent{
		{
			Time:      sampleAt,
			Component: string(types.ComponentController),
			Host:      sampleHost,
			Event:     "health_changed",
			Message:   "controller.pki: ok → error: authcallout: no account",
		},
		{
			Time: sampleAt.Add(
				-time.Minute,
			),
			Component: string(types.ComponentController),
			Host:      sampleHost,
			Event:     "lease_taken",
			Message:   "hostname",
		},
		{
			Time: sampleAt.Add(
				-time.Minute,
			),
			Component: string(types.ComponentController),
			Host:      sampleHost,
			Event:     "started",
			Message:   "Started version " + sampleVersion,
		},
	}}

	sampleStatus = StatusResponse{
		Status:  "ok",
		Version: sampleVersion,
		Uptime:  sampleUptime,
		Checks: []Check{
			{Name: "nats", Status: "ok"},
			{Name: "kv", Status: "ok"},
			{Name: "job_store", Status: "ok"},
			{Name: "reconcilers", Status: "ok"},
		},
		Registry: []ComponentEntry{
			{
				Type:         "controller",
				Hostname:     sampleHost,
				Status:       "ok",
				Health:       "ok",
				Age:          sampleUptime,
				CPUPercent:   1.2,
				MemBytes:     52428800,
				Version:      sampleVersion,
				Build:        "release " + sampleVersion,
				BinarySHA256: "9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809",
				Address:      "0.0.0.0:8080",
				FIPS:         "off",
				FIPSMode:     types.FIPSOff,
				FIPSApproved: &sampleNotApproved,
				NATS:         &sampleNATS,
				Extensions: []types.Extension{
					{
						Name: "acme.backup", Kind: types.ExtensionEndpoint,
						Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.5.0",
						SumStatus: types.SumPrivate,
					},
					{
						Name: "acme.disk", Kind: types.ExtensionBehavior,
						Module: "github.com/acme/osapi-disk", ModuleVersion: "v0.2.0",
						SumStatus: types.SumVerified,
					},
				},
			},
			{
				Type:         "nats",
				Hostname:     sampleHost,
				Status:       "ok",
				Health:       "ok",
				Age:          sampleUptime,
				Version:      "2.11.4",
				URL:          "nats://localhost:4222",
				FIPS:         "off",
				FIPSMode:     types.FIPSOff,
				FIPSApproved: &sampleNotApproved,
			},
			{
				Type:       "agent",
				Hostname:   "web-01",
				Status:     "ok",
				Health:     "ok",
				Age:        "51h2m",
				CPUPercent: 0.4,
				MemBytes:   31457280,
				Version:    sampleVersion,
				NATS: &natsconn.Connection{
					ServerName: sampleHost,
					Addr:       "192.0.2.10:4222",
				},
			},
		},
		Jobs: &JobStats{
			Total:      128,
			Completed:  120,
			Failed:     3,
			NotFound:   1,
			Processing: 1,
			Submitted:  3,
		},
		Streams: []StreamInfo{{Name: "JOBS", Messages: 128, Bytes: 262144, Consumers: 2}},
		KVBuckets: []KVBucketInfo{
			{Name: "job-queue", Keys: 128, Bytes: 524288},
			{Name: "agent-registry", Keys: 2, Bytes: 4096},
		},
		ObjectStores: []ObjectStoreInfo{{Name: "file-objects", Size: 1048576}},
		Consumers:    2,
		NATS:         &sampleNATS,
		Agents:       &AgentStats{Total: 1, Ready: 1, Admitted: 1, Tone: "ok"},
		FIPS:         &FIPSStats{Approved: 0, Total: 2, Tone: "warn"},
		Certificates: &CertStats{Tone: "ok"},
	}

	// sampleNATS is the NATS server of the controller: the embedded server
	// on its own host.
	sampleNATS = natsconn.Connection{
		Configured: []string{"tls://localhost:4222"},
		URL:        "tls://localhost:4222",
		ServerName: sampleHost,
		ServerID:   "NAIW73FSLTWVL7QVSBFSL3JY6R5FOOLCAB2ZLOATNGI2BEGHKZAFB267",
		Addr:       "127.0.0.1:4222",
		Version:    "2.15.3",
	}
)

// sampleNotApproved is the FIPS approval of a sample process that is not in
// FIPS 140-3 mode.
var sampleNotApproved = false

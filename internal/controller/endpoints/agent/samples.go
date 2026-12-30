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

package agent

import (
	"time"

	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/natsconn"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// sampleHostname is the agent of the samples, and sampleLabel the key of
// its label that the cluster file owns.
const (
	sampleHostname = "web-01"
	sampleLabel    = "group"
)

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them. Their times are relative to the time that
// the docs generator fixes, 2026-01-15 10:00 UTC.
var (
	sampleStarted = time.Date(2026, time.January, 13, 7, 0, 0, 0, time.UTC)
	sampleSeen    = time.Date(2026, time.January, 15, 9, 59, 52, 0, time.UTC)

	sampleWeb01 = Info{
		Hostname:       sampleHostname,
		MachineID:      "d530664edc1c431eb5ef1e9dfd6617a5",
		State:          types.AgentReady,
		Labels:         map[string]string{sampleLabel: "web"},
		LabelOwners:    map[string]types.LabelOwner{sampleLabel: types.LabelOwnerFile},
		ReportedLabels: map[string]string{"env": "dev"},
		StartedAt:      sampleStarted,
		RegisteredAt:   sampleSeen,
		LoadAverage:    &LoadAverageResponse{OneMin: 0.32, FiveMin: 0.28, FifteenMin: 0.25},
		OSInfo: &OSInfoResponse{
			Distribution: "Ubuntu",
			Version:      "24.04",
			Family:       "debian",
		},
		Version:          "v1.4.0",
		Build:            "built by this fleet, key 2",
		BinarySHA256:     "9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809",
		GohaiVersion:     "v1.33.0",
		ExtensionCount:   "3 differs",
		ExtensionsDiffer: true,
		Extensions:       sampleExtensions,
		Facts: map[string]any{"acme.raid": map[string]any{
			"disks": 2, "level": "raid1", "members": []any{"sda", "sdb"},
		}},
		Uptime:           "2 days, 3 hours",
		Memory:           &MemoryResponse{Total: 8589934592, Used: 3221225472, Free: 5368709120},
		Architecture:     "amd64",
		KernelVersion:    "6.8.0-51-generic",
		CPUCount:         4,
		FQDN:             "web-01.example.com",
		ServiceMgr:       "systemd",
		PackageMgr:       "apt",
		PrimaryInterface: "eth0",
		FIPS:             "off",
		FIPSMode:         types.FIPSOff,
		FIPSApproved:     &sampleNotApproved,
		PendingChanges:   new(1),
		Crypto:           &sampleCrypto,
		NATS: &natsconn.Connection{
			Configured: []string{"tls://nats.example.com:4222"},
			URL:        "tls://nats.example.com:4222",
			ServerName: "nats-1",
			ServerID:   "NAIW73FSLTWVL7QVSBFSL3JY6R5FOOLCAB2ZLOATNGI2BEGHKZAFB267",
			Addr:       "192.0.2.11:4222",
			Version:    "2.15.3",
		},
	}
	sampleDB01 = Info{
		Hostname:     "db-01",
		State:        types.AgentDraining,
		StartedAt:    time.Date(2026, time.January, 15, 8, 30, 0, 0, time.UTC),
		RegisteredAt: sampleSeen,
		LoadAverage:  &LoadAverageResponse{OneMin: 1.12, FiveMin: 0.94, FifteenMin: 0.88},
		OSInfo: &OSInfoResponse{
			Distribution: "Rocky Linux",
			Version:      "9.4",
			Family:       "rhel",
		},
		Version:        "v1.4.0",
		Build:          "release v1.4.0",
		BinarySHA256:   "5d0f6c1e2a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5",
		GohaiVersion:   "v1.33.0",
		ExtensionCount: "3",
		// 0: the host has none. Absent is an agent that could not read them.
		PendingChanges: new(0),
	}

	// sampleGet is web-01 as agent get gives it, with the limits of its
	// host, which the list leaves out.
	sampleGet = func() Info {
		i := sampleWeb01
		i.Limits = &sampleLimits

		return i
	}()
	sampleLimits = limits.Host{
		Applies: true, CgroupVersion: "v2", SystemdVersion: 255,
		Directives: []limits.Directive{
			{
				Component: "agent", Unit: "osapi-agent.service", Directive: "MemoryHigh",
				Set: "512M", Read: "536870912",
			},
			{
				Component: "nats", Unit: "osapi-nats.service", Directive: "IOWeight",
				Set: "200", Read: "200",
				NoEffect: "vda has the scheduler mq-deadline: IOWeight needs BFQ or io.cost",
			},
			{
				Component: "broker", Unit: "osapi-work.slice", Directive: "TasksMax",
				Set: "512", Read: "512",
			},
		},
		Slice: &limits.SliceUse{
			Name: "osapi.slice", MemoryCurrent: new(uint64(734003200)),
			MemoryPeak: new(uint64(1073741824)), Tasks: new(uint64(37)), CPUSeconds: new(5120.5),
			IOReadBytes: 10485760, IOWriteBytes: 524288000,
		},
		Pressure: []limits.Pressure{
			{Resource: "cpu", SomeAvg10: 1.5, SomeAvg60: 0.8},
			{Resource: "memory", SomeAvg10: 0.5, SomeAvg60: 0.2, FullAvg60: new(0.1)},
			{Resource: "io", SomeAvg10: 2.1, SomeAvg60: 1.4, FullAvg60: new(0.9)},
		},
	}
	sampleList = ListAgentsResponse{Items: []Info{sampleWeb01, sampleDB01}, TotalItems: 2}
)

// sampleExtensions are the extensions of the sample agent, as the API
// compares them with the extensions of the controller.
var sampleExtensions = []types.Extension{
	{
		Name: "acme.raid", Kind: types.ExtensionCollector,
		Module: "github.com/acme/gohai-raid", ModuleVersion: "v1.2.0",
		Sum: "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=", SumStatus: types.SumVerified,
	},
	{
		Name: "acme.backup", Kind: types.ExtensionBehavior,
		Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0",
		Sum: "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=", SumStatus: types.SumPrivate,
		Differs: "the controller has v0.5.0",
		Disabled: &types.ExtensionDenial{
			Name: "acme.backup", Version: "v0.4.0", Reason: "it deletes the wrong backups",
			By: "alice", At: time.Date(2026, time.January, 15, 9, 0, 0, 0, time.UTC),
		},
	},
	{
		Name: "acme.tape", Kind: types.ExtensionCollector,
		Module: "github.com/acme/gohai-tape", ModuleVersion: "v0.1.0", SumStatus: types.SumDevel,
		Differs: "only on this agent",
	},
	{
		Name: "acme.disk", Kind: types.ExtensionBehavior,
		Module: "github.com/acme/osapi-disk", Differs: "only on the controller",
	},
}

// sampleConfig is the config of an agent, as the CLI prints it.
var sampleConfig = ConfigResponse{
	Version:       2,
	Labels:        map[string]string{sampleLabel: "web", "dc": "east"},
	MaxJobs:       4,
	LogLevel:      types.LogDebug,
	FactsInterval: "5m",
	UpdatedAt: func() *time.Time {
		t := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

		return &t
	}(),
}

// sampleCrypto is the crypto of an agent that runs with no FIPS 140-3 mode.
var sampleCrypto = cryptoreport.Report{
	Go: "go1.27.3", Module: "v1.0.0", Mode: types.FIPSOff, Enforceable: false,
	Listeners: []cryptoreport.Listener{{
		Name: "metrics", TLS: true, MinVersion: "TLS 1.2",
		Suites: []string{"TLS_AES_128_GCM_SHA256", "TLS_CHACHA20_POLY1305_SHA256"},
		Groups: []string{"crypto/tls default"},
	}},
	Algorithms: []cryptoreport.Algorithm{
		cryptoreport.Signatures, cryptoreport.Seal, cryptoreport.NATSAuth,
	},
	Gaps: []string{
		"FIPS 140-3 mode is off: GODEBUG=fips140=off of the process turns it off; remove it",
		"metrics: crypto/tls may negotiate a suite or group that is not approved",
	},
}

// sampleNotApproved is the FIPS approval of a sample process that is not in
// FIPS 140-3 mode.
var sampleNotApproved = false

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

package extension

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The values of the samples: the vendor of the extensions, their modules, a
// version, the subject of a token and the ID of a pending entry.
const (
	sampleVendor   = "acme"
	sampleBackup   = "github.com/acme/osapi-backup"
	sampleRaid     = "github.com/acme/gohai-raid"
	sampleV4       = "v0.4.0"
	sampleSubject  = "alice"
	sampleApproval = "3f2a9c1d0b7e4a56"
)

// The sample answer of the example, which the docs page of the command
// shows as the CLI prints it.
var sampleList = ListResponse{
	Items: []Item{
		{
			Name: sampleName, Kind: types.ExtensionBehavior, Vendor: sampleVendor,
			Module: sampleBackup, ModuleVersion: sampleV4,
			Sum:       "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
			SumStatus: types.SumVerified, Hosts: []string{"web-01"},
			Disabled: &types.ExtensionDenial{
				Name: sampleName, Version: sampleV4, Reason: sampleReason, By: sampleSubject,
				At: time.Date(2026, time.January, 15, 9, 0, 0, 0, time.UTC),
			},
		},
		{
			Name: sampleName, Kind: types.ExtensionBehavior, Vendor: sampleVendor,
			Module: sampleBackup, ModuleVersion: "v0.5.0",
			Sum:       "h1:Lr5Eq0M7Yf4rT3m6bQ2s8uV1wX9yZ0aB4cD6eF8gH1i=",
			SumStatus: types.SumVerified, Hosts: []string{"web-02", "web-03"},
			Controllers: []string{"controller-1"},
		},
		{
			Name: "acme.raid", Kind: types.ExtensionCollector, Vendor: sampleVendor,
			Module: sampleRaid, ModuleVersion: "v1.2.0",
			Sum:       "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=",
			SumStatus: types.SumPrivate, Hosts: []string{"web-01", "web-02", "web-03"},
			Controllers: []string{"controller-1"},
		},
	},
	TotalItems: 3,
}

// The sample entries of the approval list: a pending module with the
// powers of its extensions, a behavior and a sink type, an approved module,
// and an extension that a person disabled.
var (
	samplePending = types.ExtensionApproval{
		ID: sampleApproval, State: types.ExtensionPending,
		Module: sampleBackup, ModuleVersion: "v0.5.0",
		Sum: "h1:Lr5Eq0M7Yf4rT3m6bQ2s8uV1wX9yZ0aB4cD6eF8gH1i=",
		Parts: []types.ExtensionPart{{
			Name: sampleName, Kind: types.ExtensionBehavior, Module: sampleBackup,
			Powers: types.ExtensionPowers{
				ReadsFiles: []string{"/etc/backup.conf"}, Runs: []string{"tar"},
				RunsAsRoot:      []string{"mount"},
				Capabilities:    []string{"CAP_SYS_ADMIN"},
				Relaxes:         []string{"PrivateDevices"},
				PrivilegedSteps: []string{"snapshot"},
				RootEquivalent:  []string{"snapshot"},
				Confined: []string{
					"mount: osapi_call_acme_backup_mount_t, osapi-call-acme.backup-mount",
				},
				Routes:      []string{"POST /api/node/{hostname}/acme.backup/run"},
				Permissions: []string{"acme.backup:execute"},
			},
		}, {
			Name: "acme.relay", Kind: types.ExtensionSink, Module: sampleBackup,
			Powers: types.ExtensionPowers{SendsAuditLog: []string{"acme.relay"}},
		}, {
			Name: "acme.store", Kind: types.ExtensionVault, Module: sampleBackup,
			Powers: types.ExtensionPowers{
				StoresSecrets: []string{"acme.store: Each secret in the store of Acme."},
			},
		}},
		RequestedBy: sampleSubject,
		RequestedAt: time.Date(2026, time.January, 15, 8, 0, 0, 0, time.UTC),
	}
	sampleApprovals = ApprovalList{
		TotalItems: 3,
		StateCounts: map[types.ExtensionApprovalState]int{
			types.ExtensionPending: 1, types.ExtensionApproved: 1, types.ExtensionDenied: 1,
		},
		Items: []types.ExtensionApproval{
			samplePending,
			{
				ID: "a81c0f3e9d2b4c67", State: types.ExtensionApproved,
				Module: sampleRaid, ModuleVersion: "v1.2.0",
				Sum: "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=",
				Parts: []types.ExtensionPart{{
					Name: "acme.raid", Kind: types.ExtensionCollector,
					Module: sampleRaid,
					Powers: types.ExtensionPowers{ReadsFiles: []string{"/proc/mdstat"}},
				}},
				RequestedBy: sampleSubject,
				RequestedAt: time.Date(2026, time.January, 10, 9, 0, 0, 0, time.UTC),
				DecidedBy:   "bob",
				DecidedAt:   time.Date(2026, time.January, 10, 10, 0, 0, 0, time.UTC),
			},
			{
				ID: "752c9bf7f5fa52d3", State: types.ExtensionDenied, ModuleVersion: sampleV4,
				Parts:     []types.ExtensionPart{{Name: sampleName}},
				DecidedBy: sampleSubject,
				DecidedAt: time.Date(2026, time.January, 15, 9, 0, 0, 0, time.UTC),
				Reason:    sampleReason,
			},
		},
	}
)

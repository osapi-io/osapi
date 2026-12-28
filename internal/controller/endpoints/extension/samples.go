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

// sampleVendor is the vendor of the extensions of the sample.
const sampleVendor = "acme"

// The sample answer of the example, which the docs page of the command
// shows as the CLI prints it.
var sampleList = ListResponse{
	Items: []Item{
		{
			Name: sampleName, Kind: types.ExtensionBehavior, Vendor: sampleVendor,
			Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0",
			Sum:       "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
			SumStatus: types.SumVerified, Hosts: []string{"web-01"},
			Disabled: &types.ExtensionDenial{
				Name: sampleName, Version: "v0.4.0", Reason: sampleReason, By: "alice",
				At: time.Date(2026, time.January, 15, 9, 0, 0, 0, time.UTC),
			},
		},
		{
			Name: sampleName, Kind: types.ExtensionBehavior, Vendor: sampleVendor,
			Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.5.0",
			Sum:       "h1:Lr5Eq0M7Yf4rT3m6bQ2s8uV1wX9yZ0aB4cD6eF8gH1i=",
			SumStatus: types.SumVerified, Hosts: []string{"web-02", "web-03"},
			Controllers: []string{"controller-1"},
		},
		{
			Name: "acme.raid", Kind: types.ExtensionCollector, Vendor: sampleVendor,
			Module: "github.com/acme/gohai-raid", ModuleVersion: "v1.2.0",
			Sum:       "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=",
			SumStatus: types.SumPrivate, Hosts: []string{"web-01", "web-02", "web-03"},
			Controllers: []string{"controller-1"},
		},
	},
	TotalItems: 3,
}

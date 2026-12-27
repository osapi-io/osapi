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

package timeline

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The sample answer of the examples, which the docs page of the command
// shows as the CLI prints it.
var sampleList = ListResponse{
	Items: []Item{
		{
			Time:    time.Date(2026, time.January, 15, 9, 58, 12, 0, time.UTC),
			Kind:    types.EventAgent,
			Host:    "web-01",
			Reason:  "drain",
			Message: "Drain initiated",
			Actor:   Actor{Kind: "user", Name: "ops@example.com"},
			Object:  "4c1f9e2a7b3d4e5f8a9b0c1d2e3f4a5b",
		},
		{
			Time:    time.Date(2026, time.January, 15, 9, 41, 3, 0, time.UTC),
			Kind:    types.EventJob,
			Host:    "_all",
			Reason:  "partial_failure",
			Message: "node.package.update: apt-get: unable to lock the administration directory",
			Actor:   Actor{Kind: "agent", Name: "web-02"},
			Object:  "7c9e6679-7425-40de-944b-e07fc1f90ae7",
		},
		{
			Time:    time.Date(2026, time.January, 15, 9, 30, 0, 0, time.UTC),
			Kind:    types.EventAudit,
			Reason:  "cert.switch",
			Message: "Switched a certificate tls",
			Actor:   Actor{Kind: "system", Name: "controller"},
			Object:  "a3f7c2d1-5b8e-4f6a-9c0d-1e2f3a4b5c6d",
		},
	},
	Next: "1768469400000000000.48213",
}

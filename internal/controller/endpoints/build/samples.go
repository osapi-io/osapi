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

package build

import (
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The values of the examples and of the inputs that fail.
const (
	sampleSHA256 = "9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809"
	sampleModule = "github.com/acme/osapi-backup"
)

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints it.
var (
	sampleKey = types.BuildKey{
		Number: 2, Fingerprint: "3f9a0c1d5e7b2a4c6e8f0a1b3c5d7e9f1a2b4c6d8e0f2a3b5c7d9e1f3a5b7c9d",
		Controller: "ops-01", Signs: true,
		CreatedAt: time.Date(2026, time.January, 15, 9, 0, 0, 0, time.UTC),
	}
	sampleRevoked = types.BuildKey{
		Number: 1, Fingerprint: "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90",
		Controller: "ops-01",
		CreatedAt:  time.Date(2026, time.January, 2, 9, 0, 0, 0, time.UTC),
		RevokedAt:  time.Date(2026, time.January, 15, 8, 0, 0, 0, time.UTC),
		RevokedBy:  "alice",
	}
	sampleKeys      = KeyList{Items: []types.BuildKey{sampleRevoked, sampleKey}, TotalItems: 2}
	sampleSignature = types.BuildSignature{
		Key: 2, SHA256: sampleSHA256,
		Extensions: []types.BuildModule{{
			Module: sampleModule, ModuleVersion: "v0.4.0",
			Sum: "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
		}},
		SignedBy: "alice", SignedAt: time.Date(2026, time.January, 15, 9, 30, 0, 0, time.UTC),
	}
)

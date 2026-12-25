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

package admission

import (
	"bytes"
	"time"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// sampleKey is a public encryption key of the samples: of the hybrid suite,
// from the seed of 32 bytes of n.
func sampleKey(
	n byte,
) string {
	seed := pki.EncryptionKey(append([]byte{1}, bytes.Repeat([]byte{n}, 32)...))
	//nolint:errcheck // a seed of the size of its suite opens
	pub, _ := seed.Public()

	return pub
}

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them. Their times are relative to the time that
// the docs generator fixes, 2026-01-15 10:00 UTC.
var (
	sampleRequested = time.Date(2026, time.January, 15, 9, 40, 0, 0, time.UTC)
	sampleSeen      = time.Date(2026, time.January, 15, 9, 59, 52, 0, time.UTC)

	samplePending = Admission{
		MachineID:     "eccbc87e4b5ce2fe28308fd9f2a7baf3",
		Hostname:      "web-03",
		State:         "pending",
		Online:        true,
		LastSeen:      &sampleSeen,
		Fingerprint:   "SHA256:1f53dea6dba17ae38388b931df5c6370076c8236018d6e8a2adecc8474ae93ef",
		EncryptionKey: sampleKey(3),
		RequestedAt:   &sampleRequested,
	}

	sampleList = ListAdmissionResponse{
		TotalItems: 2,
		StateCounts: map[types.AdmissionState]int{
			types.AdmissionPending:  1,
			types.AdmissionAdmitted: 1,
		},
		Items: []Admission{
			samplePending,
			{
				MachineID:     "d530664edc1c431eb5ef1e9dfd6617a5",
				Hostname:      "web-01",
				State:         "admitted",
				Online:        true,
				LastSeen:      &sampleSeen,
				Fingerprint:   "SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
				EncryptionKey: sampleKey(1),
				AdmittedAt:    &sampleRequested,
			},
		},
	}
)

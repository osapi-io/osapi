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
	"context"

	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Deps is what the health group's handlers use.
type Deps struct {
	// Health checks the controller's dependencies and reports the status
	// of each component.
	Health Reporter
	// Timeline reads the timeline of the controllers and the NATS servers:
	// the job client.
	Timeline TimelineReader
	// Certs are the certificates that expire soon or that expired, of each
	// host that the token of the request sees: the pki group's list. Nil,
	// as in a test, gives none.
	Certs func(ctx context.Context) ([]Cert, error)
	// Extensions say what the Go checksum database says of the hash of each
	// extension of a controller. Nil leaves the status out.
	Extensions Extensions
	// Denials read the deny list of the extensions, which marks each
	// extension of a controller that a person disabled. Nil marks none.
	Denials Denials
	// Builds read the signatures of the fleet, which say who built the
	// binary of each controller. Nil leaves the words out.
	Builds buildkey.Signatures
	// Records count the records of each admitted machine that the
	// controller ignored: the job client. Nil gives no line.
	Records Records
}

// Records count the records of the admitted machines that the controller
// ignored, such as a registration with a bad signature.
type Records interface {
	IgnoredRecords() []job.IgnoredRecord
}

// Denials read the deny list of the extensions.
type Denials interface {
	ExtensionDenials(ctx context.Context) ([]types.ExtensionDenial, error)
}

// Extensions say what the Go checksum database says of the hash of each
// extension.
type Extensions interface {
	Verify(ctx context.Context, items []types.Extension) []types.Extension
}

// Cert is a certificate that expires soon or that expired, for its line in
// the attention.
type Cert struct {
	Hostname string
	Name     string
	DaysLeft int
	Expired  bool
}

// TimelineReader reads the events that the controllers and the NATS servers write to
// the state bucket.
type TimelineReader interface {
	// ComponentTimeline is the timeline, newest first, of the type component
	// and the host hostname, or of each one that is "".
	ComponentTimeline(
		ctx context.Context,
		component string,
		hostname string,
	) ([]job.ComponentEvent, error)
}

// Reporter checks the controller's health. internal/controller/health is
// the controller's.
type Reporter interface {
	// Ready is nil when the controller can take traffic.
	Ready(ctx context.Context) error
	// Status is the health of each component. Its status is degraded when
	// one is not healthy.
	Status(ctx context.Context) StatusResponse
}

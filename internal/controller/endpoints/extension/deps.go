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
	"context"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Deps is what the extension group's handlers use. The controller gives it
// at startup; a test gives the mocks.
type Deps struct {
	// Jobs reads the registry: the agents and the controllers, with the
	// extensions that each reports. It reads and writes the approval list
	// of the extensions, whose denied side is the deny list.
	Jobs Jobs
	// Extensions say what the Go checksum database says of the hash of
	// each extension.
	Extensions Extensions
}

// Jobs is the part of the job client that the group uses: the registry,
// and the approval list and the deny list of the extensions.
type Jobs interface {
	ListAgents(ctx context.Context) ([]job.AgentInfo, error)
	ListComponents(ctx context.Context) ([]job.ComponentRegistration, error)
	ExtensionDenials(ctx context.Context) ([]types.ExtensionDenial, error)
	ExtensionApprovals(ctx context.Context) ([]types.ExtensionApproval, error)
	DecideExtensionApproval(
		ctx context.Context,
		d types.ExtensionApproval,
	) (types.ExtensionApproval, error)
	DisableExtension(ctx context.Context, d types.ExtensionDenial) error
	EnableExtension(ctx context.Context, name string, version string) error
}

// Extensions say what the Go checksum database says of the hash of each
// extension.
type Extensions interface {
	Verify(ctx context.Context, items []types.Extension) []types.Extension
}

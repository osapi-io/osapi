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
	"context"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Deps is what the build group's handlers use. The controller gives it at
// startup; a test gives the mocks.
type Deps struct {
	// Key is the build key of this controller.
	Key Key
	// Jobs reads and writes the build keys of the fleet, and the signature
	// of each build. It reads the deny list of the extensions, and the
	// extensions that the agents and the controllers report. It reads the
	// approval list, and puts a pending request on it.
	Jobs Jobs
	// Controller signs with the controller key: the endorsement of a build
	// key.
	Controller Signer
	// Hostname is the hostname of this controller.
	Hostname string
}

// Key is the build key of this controller, in its key directory.
type Key interface {
	// PublicKey is the public key of the build key.
	PublicKey() pki.PublicKey
	// Sign signs data with the build key, which the signer holds.
	Sign(ctx context.Context, data []byte) ([]byte, error)
	// Make makes a new build key in place of the key that signs now.
	Make(ctx context.Context) error
}

// Jobs is the part of the job client that the group uses: the build keys
// of the fleet, the signature of each build, the approval list and the deny
// list of the extensions, and the registry, whose extensions give the
// module of each extension.
type Jobs interface {
	BuildKeys(ctx context.Context) ([]types.BuildKey, error)
	ChangeBuildKeys(
		ctx context.Context,
		change func([]types.BuildKey) ([]types.BuildKey, error),
	) error
	BuildSignature(ctx context.Context, sha256 string) (types.BuildSignature, error)
	PutBuildSignature(ctx context.Context, s types.BuildSignature) error
	ExtensionDenials(ctx context.Context) ([]types.ExtensionDenial, error)
	ExtensionApprovals(ctx context.Context) ([]types.ExtensionApproval, error)
	RequestExtensionApprovals(
		ctx context.Context,
		requests []types.ExtensionApproval,
	) ([]types.ExtensionApproval, error)
	ListAgents(ctx context.Context) ([]job.AgentInfo, error)
	ListComponents(ctx context.Context) ([]job.ComponentRegistration, error)
}

// Signer signs with the controller key, which the signer holds.
type Signer interface {
	SignContext(ctx context.Context, data []byte) ([]byte, error)
}

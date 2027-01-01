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
	"context"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Deps is what the agent group's handlers use. The controller gives it at
// startup; a test gives fakes.
type Deps struct {
	// Jobs reads the registry and writes the drain flag and the timeline.
	Jobs Jobs
	// Joiner admits an agent that joins with a token. Nil on a controller
	// that takes no join.
	Joiner Joiner
	// Admissions are the admission records, which say the keys that the
	// controller admitted for each machine. Nil checks no keys.
	Admissions Admissions
	// Extensions are the extensions of the binary of the controller, which
	// the extensions of each agent are compared with. Nil compares none.
	Extensions Extensions
	// Spec is the stored Cluster spec, the record of the owner of each label
	// key of an agent. Nil is a controller that keeps no spec: each key
	// belongs to a person.
	Spec Spec
	// Migrations are the migrations of the build of the controller, and
	// Build its version as a row of the ledger names it, whose state on each
	// host the agent gives: migration.All. Nil gives none.
	Migrations func() []*migration.Migration
	Build      string
}

// Spec reads the stored Cluster spec.
type Spec interface {
	Get(ctx context.Context) (clusterspec.Spec, uint64, error)
}

// Extensions are the extensions of the binary of the controller, and what
// the Go checksum database says of the hash of each extension.
type Extensions interface {
	List() []types.Extension
	Verify(ctx context.Context, items []types.Extension) []types.Extension
}

// Admissions reads the admission record of a machine.
type Admissions interface {
	Get(ctx context.Context, machineID string) (admission.Record, error)
}

// Joiner admits the machine of a join request whose token admits, and
// returns the controller's public key.
type Joiner interface {
	Join(ctx context.Context, req pki.JoinRequest) (pki.PublicKey, error)
}

// Jobs is the part of the job client the agent group uses.
type Jobs interface {
	ListAgents(ctx context.Context) ([]job.AgentInfo, error)
	GetAgent(ctx context.Context, hostname string) (*job.AgentInfo, error)
	ListComponents(ctx context.Context) ([]job.ComponentRegistration, error)
	SetDrainFlag(ctx context.Context, hostname string) error
	DeleteDrainFlag(ctx context.Context, hostname string) error
	WriteAgentTimelineEvent(
		ctx context.Context,
		machineID, hostname, event, message string,
		actor job.Actor,
	) error
	GetAgentConfig(ctx context.Context, machineID, hostname string) (job.AgentConfig, error)
	ExtensionDenials(ctx context.Context) ([]types.ExtensionDenial, error)
	BuildKeys(ctx context.Context) ([]types.BuildKey, error)
	BuildSignature(ctx context.Context, sha256 string) (types.BuildSignature, error)
	SetAgentConfig(
		ctx context.Context,
		machineID string,
		set job.AgentConfig,
	) (job.AgentConfig, error)
}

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

package cluster

import (
	"context"

	"github.com/osapi-io/osapi/internal/behavior/dispatch"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// Deps is what the group's handlers use.
type Deps struct {
	// Store keeps the spec. It is nil when the config names no bucket for
	// it, nats.cluster.bucket.
	Store Store
	// Components reads the registry, which has the machine ID of the host of
	// NATS: the job client.
	Components Components
	// MachineID is the machine ID of the host of this controller, or "" when
	// it does not read.
	MachineID string
	// Agents reads the agents of the registry, whose hostnames the rollout
	// names: the job client.
	Agents Agents
	// Migrations are the migrations of the build of this controller, whose
	// state on each host that upgrades the rollout gives: migration.All. Nil
	// gives none.
	Migrations func() []*migration.Migration
	// Jobs sends install get, the read of the plan of the install, to the
	// agent of a host where a migration is pending: the job client.
	Jobs dispatch.Deps
}

// Agents lists the agents of the registry.
type Agents interface {
	ListAgents(ctx context.Context) ([]job.AgentInfo, error)
}

// Components lists the components of the registry that are not agents.
type Components interface {
	ListComponents(ctx context.Context) ([]job.ComponentRegistration, error)
}

// Store is the part of a clusterspec.Store that the group uses: the spec, and
// the record of its rollout.
type Store interface {
	Get(ctx context.Context) (clusterspec.Spec, uint64, error)
	Put(ctx context.Context, spec clusterspec.Spec, read uint64) (uint64, error)
	Delete(ctx context.Context, read uint64) error
	Progress(ctx context.Context) (clusterspec.Progress, uint64, error)
	ChangeProgress(
		ctx context.Context,
		change func(p *clusterspec.Progress) (bool, error),
	) (clusterspec.Progress, error)
}

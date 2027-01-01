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
	"time"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Deps is what the Cluster reconciler uses.
type Deps struct {
	// Spec reads the Cluster spec: the store of the controller.
	Spec Spec
	// Agents reads the agent of a machine ID: the job client.
	Agents Agents
	// Install runs install on the agent of a host: Install{}.
	Install Installer
	// Admission keeps the admission record of the agent of a host: the
	// admission watcher.
	Admission Admission
	// Build is the binary that this controller runs: BuildOf. With none, the
	// reconciler sends the binary of each spec.
	Build Build
	// Rollout keeps the record of the rollout of the spec: the store of the
	// controller.
	Rollout Rollout
	// Audit writes the entries of the rollout. With none, it writes none.
	Audit audit.Writer
	// Cordon cordons a host for the upgrade of its binary, and takes the
	// cordon back: the job client. With none, the reconciler cordons no host.
	Cordon Cordon
	// QuietTimeout is controller.cluster.quiet_timeout: how long a host that
	// the reconciler cordoned gets for the jobs that it runs.
	QuietTimeout time.Duration
	// Metrics record the upgrades of the hosts: NewMetrics. With none, it
	// records none.
	Metrics *Metrics
}

// Cordon cordons the agent of a machine ID for its upgrade, and is whether the
// flag is a cordon: a drain of a person stays. Uncordon takes back only a
// cordon, and is whether it took one back.
type Cordon interface {
	Cordon(ctx context.Context, machineID string) (bool, error)
	Uncordon(ctx context.Context, machineID string) (bool, error)
}

// Rollout reads and changes the record of the rollout of the spec. A bucket
// with no record is an empty record at revision 0.
type Rollout interface {
	Progress(ctx context.Context) (clusterspec.Progress, uint64, error)
	ChangeProgress(
		ctx context.Context,
		change func(p *clusterspec.Progress) (bool, error),
	) (clusterspec.Progress, error)
}

// Gate is a kind of gate of a batch: whether g, a gate of the batch batch of
// the record p, lets the batch start. g has the fields of the gate of the
// plan, such as the time of a condition, and p has the hosts of the batch
// and their ends. A kind reads the hosts in the registry with d.Agents. It
// can change g, such as to mark it pending, and the rollout then writes the
// record. A new kind of gate is a new Gate in gates, with no change to the
// batches.
type Gate interface {
	Open(
		ctx context.Context,
		d Deps,
		p clusterspec.Progress,
		batch int,
		g *clusterspec.GateProgress,
	) (bool, error)
}

// Build is a binary of osapi on this host.
type Build struct {
	// SHA256 is its SHA-256, in hex.
	SHA256 string
	// Installed is when it was written.
	Installed time.Time
}

// Admission reads and deletes the admission record of a machine ID. A
// machine with no record is admission.ErrNotFound.
type Admission interface {
	Get(ctx context.Context, machineID string) (admission.Record, error)
	DeleteBy(ctx context.Context, principal string, machineID string) error
}

// Spec reads the Cluster spec and its revision.
type Spec interface {
	Get(ctx context.Context) (clusterspec.Spec, uint64, error)
}

// Agents reads one agent of the registry by its hostname or its machine ID.
// An agent that is not there is job.ErrNotFound.
type Agents interface {
	GetAgent(ctx context.Context, target string) (*job.AgentInfo, error)
}

// Installer runs install update, or install delete, with in on the agent of
// machineID, for the reconcile r. Update gives the row of the host.
type Installer interface {
	Update(
		ctx context.Context,
		r reconciler.Request,
		machineID string,
		in install.UpdateInput,
	) (reconciler.Fixed, error)
	Delete(
		ctx context.Context,
		r reconciler.Request,
		machineID string,
		in install.DeleteInput,
	) error
}

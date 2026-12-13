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

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
)

// Deps is what the Cluster reconciler uses.
type Deps struct {
	// Spec reads the Cluster spec: the store of the controller.
	Spec Spec
	// Agents reads the agent of a machine ID: the job client.
	Agents Agents
	// Install runs install update on the agent of a host: Install{}.
	Install Installer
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

// Installer runs install update with in on the agent of machineID, for the
// reconcile r.
type Installer interface {
	Update(
		ctx context.Context,
		r reconciler.Request,
		machineID string,
		in install.UpdateInput,
	) error
}

// Install is the Installer of the controller: reconciler.Fix, which checks
// the permission of the reconciler, validates the input, writes the audit
// entry and runs the job.
type Install struct{}

// Update runs install update through reconciler.Fix.
func (Install) Update(
	ctx context.Context,
	r reconciler.Request,
	machineID string,
	in install.UpdateInput,
) error {
	_, err := reconciler.Fix(ctx, r, install.Behavior, "update", machineID, in)

	return err
}

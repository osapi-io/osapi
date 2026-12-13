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
	"errors"
	"slices"
	"time"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconciler"
)

// notAdmitted is the wait before a host whose agent is not admitted runs
// again: osapi cluster apply installs it.
const notAdmitted = time.Minute

// Reconcile runs install update on the host of the spec whose machine ID is
// r.Key, with its roles, its labels, its enabled list and, when its agent
// reports another version, the binary of its platform. The install changes
// only what differs, so a run that changes nothing is a job with changed
// false. A machine ID that the spec does not name goes from the resync: the
// first build removes nothing from the host.
func Reconcile(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
) (reconciler.Result, error) {
	// A key that no spec names goes from the resync.
	spec, _, err := d.Spec.Get(ctx)
	if errors.Is(err, clusterspec.ErrNotFound) {
		return reconciler.Result{Forget: true}, nil
	}
	if err != nil {
		return reconciler.Result{}, err
	}
	i := slices.IndexFunc(spec.Hosts, func(h clusterspec.Host) bool {
		return !h.External && h.MachineID == r.Key
	})
	if i < 0 {
		return reconciler.Result{Forget: true}, nil
	}
	agent, err := d.Agents.GetAgent(ctx, r.Key)
	if errors.Is(err, job.ErrNotFound) || err == nil && !agent.Verified {
		return reconciler.Result{RequeueAfter: notAdmitted}, nil
	}
	if err != nil {
		return reconciler.Result{}, err
	}

	return reconciler.Result{}, d.Install.Update(ctx, r, r.Key, Input(spec, spec.Hosts[i], *agent))
}

// Input is the input of install update for host h of spec s, whose agent
// is a: with the keys of the config of each component of the host.
func Input(
	s clusterspec.Spec,
	h clusterspec.Host,
	a job.AgentInfo,
) install.UpdateInput {
	// The host is of the spec, so the file of each component is its NATS
	// settings and the keys of the spec.
	in := install.UpdateInput{Binary: install.Binary, Labels: h.Labels, Managed: true}
	for _, p := range install.Part("").Values() {
		if !slices.Contains(h.Roles, clusterspec.HostRole(p)) {
			continue
		}
		in.Components = append(in.Components, p)
		switch p {
		case install.NATS:
			in.NATSKeys = s.Config.NATS
		case install.Controller:
			in.ControllerKeys = s.Config.Controller
		case install.Agent:
			in.AgentKeys = s.Config.Agent
		}
	}
	if slices.Contains(h.Roles, clusterspec.RoleController) {
		in.URL = s.URL
	}
	// The enabled list comes from the spec. It keeps install, or the next
	// reconcile of the host is refused.
	in.Privileged = slices.Clone(h.Enabled)
	if !slices.Contains(in.Privileged, install.Behavior.Name) {
		in.Privileged = append(in.Privileged, install.Behavior.Name)
	}
	// The version is text, in the one form that the spec and the agent
	// report it. A platform with no binary gets no upgrade.
	if a.AgentVersion != s.Version {
		for _, b := range s.Binaries {
			if b.Platform == platform(a.Architecture) {
				in.Object, in.SHA256 = b.Object, b.SHA256
			}
		}
	}

	return in
}

// platform is the platform of the binary for arch, the architecture that
// an agent reports, as uname or Go names it: the install runs on Linux.
func platform(
	arch string,
) clusterspec.Platform {
	switch arch {
	case "x86_64", "amd64":
		return clusterspec.PlatformLinuxAMD64
	case "aarch64", "arm64":
		return clusterspec.PlatformLinuxARM64
	}

	return ""
}

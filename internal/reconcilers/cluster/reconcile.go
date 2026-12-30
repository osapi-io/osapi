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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// notAdmitted is the wait before a host whose agent is not admitted runs
// again: osapi cluster apply installs it. It is also the wait for the agent
// of a host that leaves.
const notAdmitted = time.Minute

// The notes of a host.
const (
	// NotePending is a host with remove whose agent did not answer yet.
	NotePending = "pending removal"
	// NoteRemoved is a host that osapi left: a person can delete its line.
	NoteRemoved = "removed"
	// NoteNewer is a host that keeps its binary, because the spec is older than
	// this controller.
	NoteNewer = "no upgrade: the controller is newer than the spec"
)

// Reconcile runs install update on the host of the spec whose machine ID is
// r.Key, with its roles, its enabled list and the binary of its platform.
// The install changes only what differs, so a run that changes nothing is
// a job with changed false. When the update restarts the agent,
// the host is done only when the registry has the new process of the agent.
// A machine ID that the spec does not name goes from the resync, and its host
// keeps osapi: only remove takes a host out.
func Reconcile(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
) (reconciler.Result, error) {
	spec, revision, err := d.Spec.Get(ctx)
	if err != nil {
		return reconciler.Result{}, err
	}
	res, err := host(ctx, d, r, spec, revision)
	res.Revision = revision

	return res, err
}

// host is Reconcile with the spec that it read, at revision. A host of the
// plan of a rollout takes its turn in its batch.
func host(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
	spec clusterspec.Spec,
	revision uint64,
) (reconciler.Result, error) {
	// A key that the spec does not name goes from the resync, also when the
	// controller has no spec.
	i := slices.IndexFunc(spec.Hosts, func(h clusterspec.Host) bool {
		return h.MachineID == r.Key
	})
	switch {
	case i < 0:
		return reconciler.Result{Forget: true}, nil
	case spec.Hosts[i].Remove:
		return remove(ctx, d, r)
	case spec.Rollout != nil && spec.Hosts[i].Staged():
		return staged(ctx, d, r, spec, revision, i)
	}

	return fix(ctx, d, r, spec, i)
}

// fix runs install update on the host i of spec when the registry has its
// admitted agent, and else waits for it.
func fix(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
	spec clusterspec.Spec,
	i int,
) (reconciler.Result, error) {
	agent, err := d.Agents.GetAgent(ctx, r.Key)
	if offline(agent, err) {
		return reconciler.Result{RequeueAfter: notAdmitted}, nil
	}
	if err != nil {
		return reconciler.Result{}, err
	}

	return update(ctx, d, r, spec, i, *agent)
}

// offline reports whether a read of the registry, agent and err, found no
// admitted agent: none, or one that is not verified.
func offline(
	agent *job.AgentInfo,
	err error,
) bool {
	return errors.Is(err, job.ErrNotFound) || err == nil && !agent.Verified
}

// update runs install update on the host i of spec, whose agent is agent.
func update(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
	spec clusterspec.Spec,
	i int,
	agent job.AgentInfo,
) (reconciler.Result, error) {
	res := reconciler.Result{}
	if d.Build.newer(spec) {
		spec.Binaries, res.Note = nil, NoteNewer
	}
	fixed, err := d.Install.Update(ctx, r, r.Key, Input(spec, spec.Hosts[i], agent))
	if err != nil {
		return res, err
	}
	if restartsAgent(fixed) {
		if err := started(ctx, d.Agents, r.Key, agent.StartedAt); err != nil {
			return res, err
		}
	}
	if res.Note == "" && alone(spec.Hosts[i]) && agent.AgentVersion != spec.Version {
		return res, fmt.Errorf("the host runs osapi %s, and the spec has %s: "+
			"run osapi cluster apply, which also carries the NATS credentials of the new version",
			agent.AgentVersion, spec.Version)
	}

	return res, nil
}

// restartWait is how long a reconcile waits for the new process of an agent
// that its update restarts, and restartEvery how often it reads the registry.
// Tests replace them.
var (
	restartWait  = time.Minute
	restartEvery = time.Second
)

// restartsAgent is whether a row of fixed restarts the agent of its host. A
// row is the install.Result of its host, with its hostname and its status.
func restartsAgent(
	fixed reconciler.Fixed,
) bool {
	for _, row := range fixed.Results {
		var res install.Result
		data, err := json.Marshal(row)
		if err == nil && json.Unmarshal(data, &res) == nil &&
			slices.Contains(res.Restarted, install.Service(install.Agent)) {
			return true
		}
	}

	return false
}

// started waits until the registry has the agent of machineID with a start
// other than before. The update restarts the agent some seconds after the
// answer of its job, and until then the registry has the old process, Ready.
// Thus the result of the host is done only when the new process runs.
func started(
	ctx context.Context,
	agents Agents,
	machineID string,
	before time.Time,
) error {
	ctx, cancel := context.WithTimeout(ctx, restartWait)
	defer cancel()
	for {
		a, err := agents.GetAgent(ctx, machineID)
		if err == nil && !a.StartedAt.Equal(before) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the agent did not start again in %s: %w", restartWait, ctx.Err())
		case <-time.After(restartEvery):
		}
	}
}

// alone is whether h has only one of nats and controller. A new build on the
// two hosts needs the credentials that NATS makes for it, which only osapi
// cluster apply carries to the host of the controller.
func alone(
	h clusterspec.Host,
) bool {
	return slices.Contains(h.Roles, clusterspec.RoleNATS) !=
		slices.Contains(h.Roles, clusterspec.RoleController)
}

// newer is whether b was installed after s was written, and s does not name it.
// osapi cluster apply is then at work: it installs the host of the controller
// first, and writes the spec of the new build at its end. The spec of the
// earlier build would put back the earlier binary on each host.
func (b Build) newer(
	s clusterspec.Spec,
) bool {
	return b.Installed.After(s.Written) &&
		!slices.ContainsFunc(s.Binaries, func(named clusterspec.Binary) bool {
			return named.SHA256 == b.SHA256
		})
}

// BuildOf is the binary at path of fs.
func BuildOf(
	fs avfs.VFS,
	path string,
) (Build, error) {
	fail := func(err error) (Build, error) {
		return Build{}, fmt.Errorf("read the binary of the controller: %w", err)
	}
	f, err := fs.Open(path)
	if err != nil {
		return fail(err)
	}
	//nolint:errcheck // a close of a file that was only read loses nothing
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	sum := sha256.New()
	if err == nil {
		_, err = io.Copy(sum, f)
	}
	if err != nil {
		return fail(err)
	}

	return Build{SHA256: hex.EncodeToString(sum.Sum(nil)), Installed: info.ModTime()}, nil
}

// remove takes osapi off the host with the machine ID r.Key, with install
// delete on its agent, and then deletes the admission record of the agent,
// which ends its access. The uninstall starts after the answer of the job.
// A host whose agent is not in the registry waits for it. A host with no
// admitted record is removed. An admitted host that asked again is pending,
// with the admitted record as the previous one.
func remove(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
) (reconciler.Result, error) {
	pending := reconciler.Result{Note: NotePending}
	record, err := d.Admission.Get(ctx, r.Key)
	if errors.Is(err, admission.ErrNotFound) ||
		err == nil && record.State != types.AdmissionAdmitted &&
			record.Previous != types.AdmissionAdmitted {
		return reconciler.Result{Note: NoteRemoved}, nil
	}
	if err != nil {
		return pending, err
	}
	agent, err := d.Agents.GetAgent(ctx, r.Key)
	if offline(agent, err) {
		pending.RequeueAfter = notAdmitted

		return pending, nil
	}
	if err != nil {
		return pending, err
	}
	if err := d.Install.Delete(ctx, r, r.Key, install.DeleteInput{
		Components: install.Part("").Values(), Purge: true,
	}); err != nil {
		return pending, err
	}
	if err := d.Admission.DeleteBy(ctx, principal, r.Key); err != nil {
		return pending, err
	}

	return reconciler.Result{Note: NoteRemoved}, nil
}

// Input is the input of install update for host h of spec s, whose agent
// is a: with the keys of the config of each component of the host.
func Input(
	s clusterspec.Spec,
	h clusterspec.Host,
	a job.AgentInfo,
) install.UpdateInput {
	// The host is of the spec, so the file of each component is its NATS
	// settings and the keys of the spec. The file has no labels: the signed
	// config has them, and a label of the file that the spec no longer has
	// would get the jobs of a label that the controller does not count.
	in := install.UpdateInput{Binary: install.Binary, Managed: true}
	for _, p := range install.Part("").Values() {
		if !slices.Contains(h.Roles, clusterspec.HostRole(p)) {
			continue
		}
		in.Components = append(in.Components, p)
		// The keys of the host replace the same keys of the spec.
		keys := s.KeysOf(h, clusterspec.HostRole(p))
		switch p {
		case install.NATS:
			in.NATSKeys = keys
		case install.Controller:
			in.ControllerKeys = keys
		case install.Agent:
			in.AgentKeys = keys
		}
	}
	if slices.Contains(h.Roles, clusterspec.RoleController) {
		in.URL = s.URL
	}
	// The enabled list comes from the spec. It keeps install, or the next
	// reconcile of the host is refused.
	in.Privileged = slices.Clone(h.Enabled)
	if !slices.Contains(in.Privileged, install.Behavior.Name()) {
		in.Privileged = append(in.Privileged, install.Behavior.Name())
	}
	// The input has the binary also when the agent reports the version of the
	// spec: a job of an earlier spec, which the host did not run yet, can still
	// put an older one there. The agent gets the object only when its host has
	// another binary, and checks its signature unless the spec allows a
	// development build. A platform with no binary gets no upgrade.
	if alone(h) {
		return in
	}
	for _, b := range s.Binaries {
		if b.Platform == platform(a.Architecture) {
			in.Object, in.SHA256, in.AllowUnsigned = b.Object, b.SHA256, s.AllowUnsigned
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

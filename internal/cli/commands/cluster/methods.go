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
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sigstore/sigstore-go/pkg/verify"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/sshexec"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// sudoProgram is the program that runs each command of a host as root,
// with -n so that it never asks for a password.
const sudoProgram = "sudo"

// sha256sum is the program that sums a binary on a host.
const sha256sum = "sha256sum"

// flagNATSURL is the flag of osapi install that names the URL of NATS.
const flagNATSURL = "--nats-url"

// tracerName names the spans of the cluster commands.
const tracerName = "osapi-cluster"

// binary is where the command puts osapi on a host.
const binary = "/usr/local/bin/osapi"

// adminSubject is the subject of the admin token that the command makes.
const adminSubject = "osapi-cluster-apply"

// The phases of apply and of status, as the live view names them.
const (
	// phaseCheck reads the cluster file and checks it.
	phaseCheck = "check"
	// phaseConnect connects to each host over SSH.
	phaseConnect = "connect"
	// phaseInstall copies the build to each host and runs its install.
	phaseInstall = "install"
	// phaseSpec uploads the binaries, writes the Cluster spec, the labels and
	// the config of the CLI.
	phaseSpec = "spec"
	// phaseWait waits for the Cluster reconciler and the rollout.
	phaseWait = "wait"
	// phaseReady waits for the agents to be Ready.
	phaseReady = "ready"
)

// connected is the state of a host that the run reached over SSH.
const connected = "connected"

// Apply installs osapi on each host of the cluster file, over SSH: osapi
// install --url on the host of NATS and the controller, and osapi install
// --agent with a join token of one use on each other host. With NATS and the
// controller on two hosts, it installs NATS first, and gives the controller
// what it takes from NATS. A role that moves to a different host is refused
// before the run changes a host. A host that has the
// config of an agent gets the install again, with no join token: the build
// of this run, and the values of the file. It gives the URL and an admin
// token, and writes them to the config of the CLI beside the cluster file,
// unless that is the config of an agent that the run installed here. A host
// with remove gets no connection: the Cluster reconciler removes it. With a
// rollout, a host of the plan that has an agent gets nothing over SSH: the
// spec has the plan, and the reconciler updates the host in its batch. At the
// end it waits until the Cluster reconciler gave each other host its config.
func Apply(
	ctx context.Context,
	d Deps,
	in ApplyInput,
) (out ApplyOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return ApplyOutput{}, err
	}
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := otel.Tracer(tracerName).Start(ctx, "cluster.apply")
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	every, err := time.ParseDuration(in.Interval)
	if err != nil {
		return ApplyOutput{}, fmt.Errorf("parse the interval: %w", err)
	}
	var timeout time.Duration
	if in.Wait {
		if timeout, err = time.ParseDuration(in.WaitTimeout); err != nil {
			return ApplyOutput{}, fmt.Errorf("parse the wait timeout: %w", err)
		}
	}
	live := d.live("Cluster apply")
	defer func() {
		live.End(err)
		out.tally()
	}()
	live.Start(phaseCheck, 0)

	path := cmp.Or(in.File, filepath.Join(filepath.Dir(d.File()), defaultFile))
	f, err := Load(ctx, d.FS, path)
	if err != nil {
		return ApplyOutput{}, err
	}
	clientPath := filepath.Join(filepath.Dir(path), clientFile)
	if err := checkClient(d.FS, path, clientPath); err != nil {
		return ApplyOutput{}, err
	}
	stored, err := checkStored(ctx, d, f, clientPath)
	if err != nil {
		return ApplyOutput{}, err
	}
	if in.DryRun {
		return dryRun(ctx, d, f, in, stored)
	}
	// The entry of the run, with its result, goes to the controller that
	// answered, or waits for the next run, with the entry of each migration
	// that the install of a host ran.
	var c *client.Client
	var st *store
	defer func() {
		record(ctx, d, types.LocalActionClusterApply, filepath.Dir(path), f, err)
		if st != nil {
			recordMigrations(ctx, d, filepath.Dir(path), f.URL, st.migrated)
		}
		send(ctx, d, cmp.Or(c, stored), filepath.Dir(path), f.URL)
	}()
	key, via, err := keys(d, f.SSH)
	if err != nil {
		return ApplyOutput{}, err
	}

	out = ApplyOutput{URL: f.URL, Hosts: []HostResult{}}
	order := f.ordered()
	shells := map[string]Shell{}
	live.Start(phaseConnect, f.Hosts.staying())
	for _, h := range order {
		if h.Remove {
			continue
		}
		sh, err := dial(ctx, d, h.Address, f.SSH.User, key, via)
		if err != nil {
			return out, err
		}
		defer func() { _ = sh.Close() }()
		if err := checkSudo(ctx, sh, h.Address); err != nil {
			return out, err
		}
		shells[h.Address] = sh
		live.Host(h.Address, connected, "")
	}
	if err := checkKeys(ctx, f, shells); err != nil {
		return out, err
	}
	live.Start(phaseInstall, len(order))
	st = newStore(d, f)
	st.unsigned = in.AllowUnsigned
	if !in.AllowUnsigned {
		st.pre = stored
	}
	// auth is what a controller with no NATS on its host takes from NATS, and
	// natsChanged whether its install changed the host of NATS.
	var auth []byte
	var natsChanged bool
	if f.split() {
		// The install of NATS restarts it at once: each agent loses its
		// connection.
		nats := order[0].Address
		live.HostAt(nats, cli.HostView{State: cli.PhaseRunning, Restarts: string(RoleNATS)})
		auth, natsChanged, err = startNATS(ctx, f, st, order[0], shells[nats])
		st.show(live, nats)
		if err != nil {
			return out, err
		}
		// The agent of the host of NATS joins the controller as each other.
		order[0], order[1] = order[1], order[0]
	}
	// The host of the controller is first: each other host joins it.
	var controller *host
	// agents are the hosts that had an agent before the run.
	var agents, hosts []joined
	var m members
	for _, h := range order {
		if h.Remove {
			out.Hosts = append(out.Hosts,
				HostResult{Address: h.Address, Roles: h.Roles, State: HostLeaving})
			live.Host(h.Address, string(HostLeaving), "")

			continue
		}
		sh := shells[h.Address]
		// The install restarts NATS and the controller of the host at once:
		// each agent loses its connection, and each request the API.
		var restarts []string
		for _, r := range []Role{RoleNATS, RoleController} {
			// The NATS of a split cluster started before the loop.
			if h.has(r) && (r != RoleNATS || !f.split()) {
				restarts = append(restarts, string(r))
			}
		}
		live.HostAt(h.Address, cli.HostView{
			State: cli.PhaseRunning, Restarts: strings.Join(restarts, ","),
		})
		state, err := apply(ctx, f, st, h, sh, controller, auth)
		st.show(live, h.Address)
		if err != nil {
			return out, err
		}
		if state == HostUnchanged && natsChanged && h.has(RoleNATS) {
			state = HostUpdated
		}
		if controller == nil {
			controller = &host{address: h.Address, sh: sh}
			if f.split() {
				nats := f.Hosts.with(RoleNATS).Address
				if err := trustKey(
					ctx,
					&host{address: nats, sh: shells[nats]},
					controller,
				); err != nil {
					return out, err
				}
			}
			token, err := adminToken(ctx, d, f.URL, clientPath, controller)
			if err != nil {
				return out, err
			}
			out.Token = token
			if c, err = controllerClient(ctx, d, f.URL, token, controller); err != nil {
				return out, err
			}
			if m, err = readMembers(ctx, c, f); err != nil {
				return out, err
			}
		}
		if state != HostInstalled {
			agents = append(agents, joined{Host: h, sh: sh})
		}
		hosts = append(hosts, joined{Host: h, sh: sh})
		out.Hosts = append(out.Hosts, HostResult{Address: h.Address, Roles: h.Roles, State: state})
		live.Host(h.Address, string(state), "")
	}
	live.Start(phaseSpec, 0)
	keep := m.binaries
	for p := range st.sums {
		keep = append(keep, objectName(d.Version, p))
	}
	if out.Removed, err = prune(ctx, c, keep); err != nil {
		return out, err
	}
	if out.Revision, out.Dropped, err = writeSpec(ctx, d, c, f, st, hosts, m); err != nil {
		return out, err
	}
	// The labels follow the spec: the controller adds the keys of the file
	// from the spec that it holds.
	relabeled, err := setLabels(ctx, c, agents, m.old)
	if err != nil {
		return out, err
	}
	for i, h := range out.Hosts {
		if h.State == HostUnchanged && slices.Contains(relabeled, h.Address) {
			out.Hosts[i].State = HostUpdated
			live.Host(h.Address, string(HostUpdated), "")
		}
	}
	out.Binaries = st.results()
	// This computer is a host of the file, and the run installed its agent:
	// clientPath is the config of that agent now, and the output has the token.
	if !agentIn(d.FS, filepath.Dir(clientPath)) {
		if err := writeClient(ctx, d.FS, clientPath, f.URL, controller.pin, out.Token); err != nil {
			return out, err
		}
		out.Config = clientPath
	}
	live.Start(phaseWait, f.Hosts.staying())
	err = waitHosts(ctx, c, &out, every, live)
	if err == nil && in.Wait {
		live.Start(phaseReady, f.Hosts.staying())
		err = waitReady(ctx, c, &out, timeout, every, live)
	}

	return out, err
}

// Validate checks the cluster file with each rule that osapi cluster apply
// checks first: the rules of the file, then each key of config and the
// config of each component of each host, with the rules of osapi config
// validate. It changes nothing and connects to no host. An invalid file is
// its output and command.Fail, so the command exits 1 after it prints.
func Validate(
	ctx context.Context,
	d Deps,
	in ValidateInput,
) (ValidateOutput, error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return ValidateOutput{}, err
	}
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	path := cmp.Or(in.File, filepath.Join(filepath.Dir(d.File()), defaultFile))
	_, problems, err := check(ctx, d.FS, path)
	if err != nil {
		problems = []clusterspec.Problem{{
			Rule: clusterspec.RuleCluster, Message: err.Error(),
			Fix: clusterspec.Checks.Fix(clusterspec.RuleCluster),
		}}
	}
	out := ValidateOutput{File: path, Valid: len(problems) == 0, Problems: problems}
	if out.Valid {
		out.Problems = []clusterspec.Problem{}

		return out, nil
	}
	out.Fixes = map[string]any{}
	for _, p := range problems {
		out.Fixes[p.Rule] = p.Fix
	}

	return out, command.Fail()
}

// Reset removes osapi from each host of the cluster file over SSH, with
// osapi uninstall --purge: the agents first, then the host of the
// controller, and that of NATS last. It needs no controller. A host with no
// osapi is skipped, and a host with remove that it cannot connect to is
// unreachable.
func Reset(
	ctx context.Context,
	d Deps,
	in ResetInput,
) (out ResetOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return ResetOutput{}, err
	}
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := otel.Tracer(tracerName).Start(ctx, "cluster.reset")
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()

	f, err := Load(ctx, d.FS, in.File)
	if err != nil {
		return ResetOutput{}, err
	}
	key, via, err := keys(d, f.SSH)
	if err != nil {
		return ResetOutput{}, err
	}
	// The entry goes before the reset removes the controller that keeps the
	// log, when the controller of the config of the CLI answers.
	dir := filepath.Dir(in.File)
	c, _ := storedClient(d, filepath.Join(dir, clientFile))
	record(ctx, d, types.LocalActionClusterReset, dir, f, nil)
	send(ctx, d, c, dir, f.URL)

	out = ResetOutput{Hosts: []HostResult{}}
	hosts := f.ordered()
	slices.Reverse(hosts)
	for _, h := range hosts {
		state, err := reset(ctx, d, f, h, key, via)
		res := HostResult{Address: h.Address, Roles: h.Roles, State: state}
		if h.Remove && state == HostUnreachable {
			// A host that leaves can be gone.
			res.Error, err = err.Error(), nil
		}
		if err != nil {
			// The agents go first, so the controller still answers for the
			// entry of the failure when an agent fails.
			record(ctx, d, types.LocalActionClusterReset, dir, f, err)
			send(ctx, d, c, dir, f.URL)

			return out, err
		}
		out.Hosts = append(out.Hosts, res)
	}

	return out, nil
}

// reset removes osapi from h, with its configs and its state. With an error,
// the state is HostUnreachable when it cannot connect to h.
func reset(
	ctx context.Context,
	d Deps,
	f File,
	h Host,
	key []byte,
	via []sshexec.Hop,
) (HostState, error) {
	sh, err := dial(ctx, d, h.Address, f.SSH.User, key, via)
	if err != nil {
		return HostUnreachable, err
	}
	defer func() { _ = sh.Close() }()
	if err := checkSudo(ctx, sh, h.Address); err != nil {
		return "", err
	}
	res, err := try(ctx, sh, h.Address, []string{sudoProgram, "-n", "test", "-x", binary}, nil)
	if err != nil {
		return "", err
	}
	if res.Code != 0 {
		return HostSkipped, nil
	}
	if _, err := run(ctx, sh, h.Address,
		[]string{sudoProgram, "-n", binary, "uninstall", "--purge"}, nil); err != nil {
		return "", err
	}
	// The install did not write the drop-ins of apply, so its purge keeps them.
	if _, err := run(ctx, sh, h.Address, []string{
		sudoProgram,
		"-n",
		"sh",
		"-c",
		removeDropIns,
		"sh",
		dropIn(RoleNATS),
		dropIn(RoleController),
	}, nil); err != nil {
		return "", err
	}

	return HostRemoved, nil
}

// checkSudo fails when the user of the file needs a password for sudo on
// the host at address.
func checkSudo(
	ctx context.Context,
	sh Shell,
	address string,
) error {
	if _, err := run(ctx, sh, address, []string{sudoProgram, "-n", "true"}, nil); err != nil {
		return fmt.Errorf("%w: the user of the file needs sudo with no password", err)
	}

	return nil
}

// dial connects to the host at address, through each jump host of via, with
// key and the keys of the SSH agent. Its span has the host, the jump hosts,
// whether the SSH agent gave keys, and why not, and never a key.
func dial(
	ctx context.Context,
	d Deps,
	address string,
	user string,
	key []byte,
	via []sshexec.Hop,
) (sh Shell, err error) {
	jumps := make([]string, 0, len(via))
	for _, h := range via {
		jumps = append(jumps, h.Address)
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.dial",
		trace.WithAttributes(
			attribute.String("osapi.host", address),
			attribute.StringSlice("osapi.jump_hosts", jumps),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	ag, closeAgent := d.Agent()
	defer func() { _ = closeAgent() }()
	// An SSH agent that gives no keys, such as a locked one or one at a
	// socket that nothing listens at, is not used.
	used := ag != nil
	if used {
		if _, err := ag.Signers(); err != nil {
			used = false
			span.SetAttributes(attribute.String("osapi.ssh_agent_error", err.Error()))
		}
	}
	span.SetAttributes(attribute.Bool("osapi.ssh_agent", used))

	return d.Dial(ctx, address, user, key, ag, via...)
}

// keys are the private key of ssh, or none, and the jump host of ssh as a
// hop, or none: its user and its key are those of ssh when the file gives
// none. With no key, a connection uses the keys of the SSH agent.
func keys(
	d Deps,
	s SSH,
) ([]byte, []sshexec.Hop, error) {
	var key []byte
	if s.Key != "" {
		var err error
		if key, err = readKey(d, s.Key); err != nil {
			return nil, nil, fmt.Errorf("read the private key: %w", err)
		}
	}
	if s.Jump == nil {
		return key, nil, nil
	}
	hop := sshexec.Hop{Address: s.Jump.Address, User: cmp.Or(s.Jump.User, s.User), Key: key}
	if s.Jump.Key != "" {
		var err error
		if hop.Key, err = readKey(d, s.Jump.Key); err != nil {
			return nil, nil, fmt.Errorf("read the private key of the jump host: %w", err)
		}
	}

	return key, []sshexec.Hop{hop}, nil
}

// apply puts osapi of this build on h, through sh, and runs its install:
// on the host of the controller, with --url, and on another host, as an
// agent, with a join token from controller, nil for the host of the
// controller. A controller with no NATS on its host gets auth, what
// startNATS gave. A host that has the config of an agent gets no join token.
// A host of the plan of a rollout that has the config of an agent gets no copy
// and no install: it is planned, and the Cluster reconciler updates it.
func apply(
	ctx context.Context,
	f File,
	st *store,
	h Host,
	sh Shell,
	controller *host,
	auth []byte,
) (HostState, error) {
	res, err := try(
		ctx,
		sh,
		h.Address,
		[]string{sudoProgram, "-n", "test", "-e", install.AgentConfig},
		nil,
	)
	if err != nil {
		return "", err
	}
	joined := res.Code == 0
	if joined && f.Rollout != nil && h.staged() {
		// The Cluster reconciler updates it in its batch. The run still sums the
		// binary of its platform, which writeSpec uploads for the reconciler.
		_, _, err := summed(ctx, st, sh, h.Address)
		st.planned[h.Address] = true

		return HostPlanned, err
	}
	copied, err := put(ctx, st, sh, h.Address)
	if err != nil {
		return "", err
	}
	var args, again []string
	var stdin []byte
	var dropped bool
	switch {
	case controller == nil && auth != nil:
		if args, again, dropped, err = credentials(ctx, f, h, sh, RoleController); err != nil {
			return "", err
		}
		args = append(args, "--controller", "--url", f.URL, flagNATSURL, f.natsURL(),
			"--nats-auth", "-")
		stdin = auth
	case controller == nil:
		args, again, dropped, err = credentials(ctx, f, h, sh, RoleNATS, RoleController)
		if err != nil {
			return "", err
		}
		args = append(args, "--url", f.URL)
	case joined:
		// The agent has its keys: the install refuses a join string.
		args = append(args, "--agent")
	default:
		join, err := joinToken(ctx, controller, h.Labels)
		if err != nil {
			return "", err
		}
		args = append(args, "--agent", "--join", "-")
		stdin = []byte(join)
	}
	if len(h.Privileged) > 0 {
		// With install, as the spec has it, so that a second run keeps the list.
		args = append(args, "--privileged", strings.Join(enabledOf(h), ","))
	}
	args = append(args, tracingArgs(f.Tracing)...)
	args = append(args, st.unsignedArgs()...)
	installed, err := st.install(ctx, sh, h.Address, args, stdin, again, controller != nil)
	switch {
	case err != nil:
		return "", err
	case !joined:
		return HostInstalled, nil
	case copied || dropped || installed:
		return HostUpdated, nil
	}

	return HostUnchanged, nil
}

// tracingArgs are the flags of osapi install for t, none for nil.
func tracingArgs(
	t *Tracing,
) []string {
	if t == nil {
		return nil
	}
	args := []string{"--tracing", t.OTLPEndpoint}
	if t.TLS.Enabled {
		args = append(args, "--tracing-tls")
	}
	if t.TLS.ServerName != "" {
		args = append(args, "--tracing-server-name", t.TLS.ServerName)
	}
	if t.TLS.CAFile != "" {
		args = append(args, "--tracing-ca-file", t.TLS.CAFile)
	}

	return args
}

// runInstall runs osapi install with args as root on host, with stdin, and then
// starts each unit of again again, so that its process loads the TLS files of
// the host.
// It gives whether the install changed the host: its configs, its units or the
// binary that a component runs, and the migrations that the install ran.
func runInstall(
	ctx context.Context,
	sh Shell,
	host string,
	args []string,
	stdin []byte,
	again []string,
) (bool, []install.Migration, error) {
	res, err := run(ctx, sh, host,
		append([]string{sudoProgram, "-n", binary, "install", "--json"}, args...), stdin)
	if err != nil {
		return false, nil, err
	}
	var out struct {
		Changed    *bool               `json:"changed"`
		Migrations []install.Migration `json:"migrations"`
	}
	if err := json.Unmarshal(res.Stdout, &out); err != nil || out.Changed == nil {
		return false, nil, fmt.Errorf("on %s, the result of the install: %w", host, errOutput)
	}
	for _, unit := range again {
		if _, err := run(ctx, sh, host,
			[]string{sudoProgram, "-n", "systemctl", "try-restart", unit}, nil); err != nil {
			return false, out.Migrations, err
		}
	}

	return *out.Changed, out.Migrations, nil
}

// put copies osapi of this build to h, through sh, when the binary of the
// host does not have its SHA-256: this binary, or for a host of another OS
// or CPU the binary of binaries in the file, or of the release of this
// binary. The SHA-256, not the version, tells them apart: two builds of one
// commit with changes have the same version. It gives whether it copied.
//
// The install of a host that has osapi takes another binary only as a
// release whose attestation verifies, or with its signature beside it. A
// controller that answers signs the binary, and put copies the signature
// also to a host that has the binary, whose install refused it before. With
// no controller, put refuses the copy of a build to a host that has osapi,
// unless the run allows an unsigned build.
func put(
	ctx context.Context,
	st *store,
	sh Shell,
	host string,
) (bool, error) {
	p, want, err := summed(ctx, st, sh, host)
	if err != nil {
		return false, err
	}
	res, err := try(ctx, sh, host, []string{sha256sum, binary}, nil)
	if err != nil {
		return false, err
	}
	have, _, _ := strings.Cut(string(res.Stdout), " ")
	same := res.Code == 0 && have == want
	if res.Code == 0 && !same && st.pre == nil && !st.unsigned && !st.from[p].Verified {
		return false, fmt.Errorf("the host %s, %s: %w", host, p, errUnsigned)
	}
	var sig []byte
	if st.pre != nil {
		s, err := st.sign(ctx, st.pre, p)
		if err != nil {
			return false, fmt.Errorf("the host %s: %w", host, err)
		}
		sig, _ = json.Marshal(s)
	}
	if !same {
		data, err := st.binary(ctx, p)
		if err != nil {
			return false, fmt.Errorf("the host %s, %s: %w", host, p, err)
		}
		if _, err = run(ctx, sh, host, []string{
			sudoProgram, "-n", "sh", "-c",
			"umask 022 && cat > " + binary + ".new && chmod 0755 " + binary + ".new && " +
				"mv -f " + binary + ".new " + binary,
		}, data); err != nil {
			return false, err
		}
	}
	if sig != nil {
		if err := copySignature(ctx, st, sh, host, sig); err != nil {
			return false, err
		}
	}

	return !same, nil
}

// copySignature writes sig as root beside the binary of host, through sh. The
// step install of the host then takes the binary of an upgrade that its build
// key signed.
func copySignature(
	ctx context.Context,
	st *store,
	sh Shell,
	host string,
	sig []byte,
) error {
	if _, err := run(ctx, sh, host, []string{
		sudoProgram, "-n", "sh", "-c",
		"umask 022 && cat > " + binary + ".sig.new && mv -f " + binary + ".sig.new " +
			binary + ".sig",
	}, sig); err != nil {
		return err
	}
	st.pinned[host] = true

	return nil
}

// pin gives each host of hosts, as root, what its step install checks for the
// binary of the next upgrade, before the spec asks for one. A host that put
// gave no signature gets the signature of the run, as on the first run. A host
// of the plan of a rollout gets no install: it gets the setting of a
// development build for a run with --allow-unsigned, and else loses it.
func pin(
	ctx context.Context,
	st *store,
	hosts []joined,
) error {
	for _, h := range hosts {
		if sig, ok := st.signatures[st.platforms[h.Address]]; ok && !st.pinned[h.Address] {
			// A signature has no value that JSON cannot hold.
			data, _ := json.Marshal(sig)
			if err := copySignature(ctx, st, h.sh, h.Address, data); err != nil {
				return err
			}
		}
		if !st.planned[h.Address] {
			continue
		}
		cmd := []string{sudoProgram, "-n", "rm", "-f", install.UnsignedSetting}
		if st.unsigned {
			cmd = []string{sudoProgram, "-n", "touch", install.UnsignedSetting}
		}
		if _, err := run(ctx, h.sh, h.Address, cmd, nil); err != nil {
			return err
		}
	}

	return nil
}

// summed is the platform of host, from uname -sm through sh, and the SHA-256
// of the binary of this build for that platform, which st keeps for the
// upload of writeSpec.
func summed(
	ctx context.Context,
	st *store,
	sh Shell,
	host string,
) (string, string, error) {
	res, err := run(ctx, sh, host, []string{"uname", "-sm"}, nil)
	if err != nil {
		return "", "", err
	}
	p := platform(string(res.Stdout))
	st.platforms[host] = p
	want, err := st.sum(ctx, p)
	if err != nil {
		return "", "", fmt.Errorf("the host %s, %s: %w", host, p, err)
	}

	return p, want, nil
}

// unsignedArgs are the flags of osapi install for a run that installs a
// development build, with no signature of the fleet.
func (s *store) unsignedArgs() []string {
	if !s.unsigned {
		return nil
	}

	return []string{"--allow-unsigned"}
}

// natsAuth is where NATS keeps its keys and the credentials of each role,
// which it makes at its first start.
var natsAuth = config.NATSAuthDir(install.NATSKeyDir)

// asNATS are words that run as the user of NATS, which owns natsAuth.
func asNATS(
	words ...string,
) []string {
	return append([]string{sudoProgram, "-n", "-u", initsys.NATSUser}, words...)
}

// maxKeyFile is the most bytes that the command reads of a file of a component:
// a key, a credential and a certificate are a few KiB.
const maxKeyFile = 1 << 20

// store is the binary of osapi of this build for each platform of a run,
// and its SHA-256: the path of binaries in the file, this binary on its own
// platform, or else the binary of the release of this binary. It reads or
// downloads each binary, and checksums.txt of the release, at most one
// time in a run, and verifies each file that it downloads. A host whose
// binary has the SHA-256 of checksums.txt needs no download of the binary.
type store struct {
	d Deps
	f File
	// from are where the binary of each platform is from, by platform.
	from map[string]BinaryResult
	// sums are the SHA-256 of the binary of each platform, as hex.
	sums map[string]string
	// data are the binaries that the run read or downloaded, by platform.
	data map[string][]byte
	// checksums is checksums.txt of the release, when the run got it.
	checksums []byte
	// attestations is attestations.jsonl of the release, when the run got it,
	// and verifier checks each one of them.
	attestations []byte
	verifier     *verify.Verifier
	// unsigned is a run that installs a development build: it signs nothing.
	// pre is the controller that answered at the start of the run, which
	// signs a binary before its copy, and signatures are the signatures of
	// the run, by platform.
	unsigned bool
	pre      *client.Client
	// migrated are the migrations that the install of each host with no
	// controller ran, for their audit entries, and shown those of the view:
	// each one that ran, and each one that failed or waits on a host whose
	// install failed.
	migrated   []hostMigrations
	shown      []hostMigrations
	signatures map[string]types.BuildSignature
	// platforms are the platform of each host, by address, pinned the hosts
	// that have the signature of the run beside the binary, and planned the
	// hosts of the plan of a rollout, which get no install.
	platforms map[string]string
	pinned    map[string]bool
	planned   map[string]bool
}

// newStore is the store of a run with the deps d and the file f.
func newStore(
	d Deps,
	f File,
) *store {
	return &store{
		d: d, f: f, from: map[string]BinaryResult{}, sums: map[string]string{},
		data: map[string][]byte{}, signatures: map[string]types.BuildSignature{},
		platforms: map[string]string{}, pinned: map[string]bool{}, planned: map[string]bool{},
	}
}

// results are where the binary of each platform of the run is from, in the
// order of the platforms.
func (s *store) results() []BinaryResult {
	return slices.SortedFunc(maps.Values(s.from), func(a, b BinaryResult) int {
		return cmp.Compare(a.Platform, b.Platform)
	})
}

// local is the path of the binary of platform on this computer, what it
// is, and whether there is one: the path of binaries, or this binary.
func (s *store) local(
	platform string,
) (path string, what string, ok bool, err error) {
	if path, ok := s.f.Binaries[platform]; ok {
		path, err := expand(path, s.d.Home)

		return path, "the binary of binaries", true, err
	}
	if platform != s.d.Platform {
		return "", "", false, nil
	}
	if path, err = s.d.Binary(); err != nil {
		return "", "", false, fmt.Errorf("find this binary: %w", err)
	}

	return path, "this binary", true, nil
}

// sum is the SHA-256 of the binary of platform, as hex: of a binary on
// this computer, or from checksums.txt of the release, which it verifies.
// A binary with extensions has no release, so it needs a binary on this
// computer for each platform.
func (s *store) sum(
	ctx context.Context,
	platform string,
) (string, error) {
	if sum, ok := s.sums[platform]; ok {
		return sum, nil
	}
	path, what, ok, err := s.local(platform)
	if err != nil {
		return "", err
	}
	if ok {
		data, err := s.d.FS.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", what, err)
		}
		s.data[platform] = data
		sum := sha256.Sum256(data)
		s.sums[platform] = hex.EncodeToString(sum[:])
		s.from[platform] = BinaryResult{Platform: platform, Source: path}

		return s.sums[platform], nil
	}
	if exts := s.d.Extensions(); len(exts) > 0 {
		return "", fmt.Errorf("this binary has the extensions %s, which a release does not "+
			"have: give the binary of %s that osapi xbuild built in binaries of the cluster file",
			strings.Join(exts, ", "), platform)
	}
	if s.checksums == nil {
		sums, err := s.get(ctx, checksumsFile)
		if err == nil {
			err = s.verify(ctx, checksumsFile, sums)
		}
		if err != nil {
			return "", giveBinary(err, platform)
		}
		s.checksums = sums
	}
	name := s.name(platform)
	for line := range strings.SplitSeq(string(s.checksums), "\n") {
		if sum, file, ok := strings.Cut(strings.TrimSpace(line), "  "); ok && file == name {
			s.sums[platform] = sum
			s.from[platform] = BinaryResult{
				Platform: platform, Source: "release " + s.tag(), Verified: true,
			}

			return sum, nil
		}
	}

	return "", giveBinary(fmt.Errorf("the release %s has no %s", s.tag(), name), platform)
}

// giveBinary is err, a release that the run cannot use, with what to do.
func giveBinary(
	err error,
	platform string,
) error {
	return fmt.Errorf("%w: give the binary of %s in binaries of the cluster file", err, platform)
}

// binary is the binary of platform, after sum of it: read from this
// computer, or downloaded from the release. A download must have the SHA-256
// of its name in checksums.txt, as an attestation alone also passes for the
// binary of another CPU, and an attestation of its own.
func (s *store) binary(
	ctx context.Context,
	platform string,
) ([]byte, error) {
	if data, ok := s.data[platform]; ok {
		return data, nil
	}
	name := s.name(platform)
	data, err := s.get(ctx, name)
	if err != nil {
		return nil, giveBinary(err, platform)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != s.sums[platform] {
		return nil, giveBinary(fmt.Errorf("%s does not have the SHA-256 of %s of the release %s",
			name, checksumsFile, s.tag()), platform)
	}
	if err := s.verify(ctx, name, data); err != nil {
		return nil, giveBinary(err, platform)
	}
	s.data[platform] = data

	return data, nil
}

// get downloads the file name of the release. Its span has the URL and the
// size of the file.
func (s *store) get(
	ctx context.Context,
	name string,
) (data []byte, err error) {
	url := s.release() + name
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.download",
		trace.WithAttributes(
			attribute.String("osapi.url", url),
		),
	)
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.Int("osapi.size", len(data)))
		err = opspan.Status(span, err)
	}()

	if data, err = s.d.Get(ctx, url); err != nil {
		return nil, fmt.Errorf("download %s of the release %s: %w", name, s.tag(), err)
	}

	return data, nil
}

// releases is where the binaries of each release of osapi are.
const releases = "https://github.com/osapi-io/osapi/releases/download/"

// release is the URL of the release of this binary.
func (s *store) release() string {
	return releases + s.tag() + "/"
}

// tag is the tag of the release of this binary, such as v1.2.0: the version
// of the binary, which has its v.
func (s *store) tag() string {
	return "v" + strings.TrimPrefix(s.d.Version, "v")
}

// name is the name of the binary of platform in the release. The name of an
// asset has the version with no v, as goreleaser writes it.
func (s *store) name(
	platform string,
) string {
	return "osapi_" + strings.TrimPrefix(s.d.Version, "v") + "_" +
		strings.ReplaceAll(platform, "/", "_")
}

// platform is the OS and the CPU of uname -sm, such as linux/amd64.
func platform(
	uname string,
) string {
	os, cpu, _ := strings.Cut(strings.TrimSpace(uname), " ")
	switch cpu {
	case "x86_64":
		cpu = "amd64"
	case "aarch64":
		cpu = "arm64"
	}

	return strings.ToLower(os) + "/" + cpu
}

// controllerWords are the words that run osapi with words as root, with the
// config of the controller that the install wrote.
func controllerWords(
	words ...string,
) []string {
	return append([]string{sudoProgram, "-n", binary, "-f", install.ControllerConfig}, words...)
}

// adminToken is the admin token of the config of the CLI at path, when the
// controller at url accepts it. Else it makes one with the keys of the
// controller, on its host.
func adminToken(
	ctx context.Context,
	d Deps,
	url string,
	path string,
	c *host,
) (string, error) {
	if token := savedToken(d.FS, path, url); token != "" {
		saved, err := controllerClient(ctx, d, url, token, c)
		if err != nil {
			return "", err
		}
		_, _, err = readSpec(ctx, saved)
		if refused := new(client.AuthError); !errors.As(err, &refused) {
			return token, err
		}
	}
	res, err := run(ctx, c.sh, c.address, controllerWords(
		"controller", "token", "generate", "--roles", "admin", "--subject", adminSubject,
		"--json"), nil)
	if err != nil {
		return "", err
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(res.Stdout, &out); err != nil || out.Token == "" {
		return "", fmt.Errorf("on %s, the admin token: %w", c.address, errOutput)
	}

	return out.Token, nil
}

// joinToken makes a join token of one use with the config of the
// controller, on its host, and gives its join string.
func joinToken(
	ctx context.Context,
	c *host,
	l map[string]string,
) (string, error) {
	words := controllerWords(
		"controller", "join", "token", "create", "--uses", "1", "--expires", "10m", "--json")
	if len(l) > 0 {
		// The agent that joins with the token gets its labels.
		words = append(words, "--labels", labels(l))
	}
	res, err := run(ctx, c.sh, c.address, words, nil)
	if err != nil {
		return "", err
	}
	var out struct {
		Join string `json:"join"`
	}
	if err := json.Unmarshal(res.Stdout, &out); err != nil || out.Join == "" {
		return "", fmt.Errorf("on %s, the join token: %w", c.address, errOutput)
	}

	return out.Join, nil
}

// errOutput is the output of a command that the command cannot read.
var errOutput = errors.New("the output of osapi is not what this binary reads: " +
	"run osapi cluster apply with the same version as the host")

// errUnsigned is a build that the run would copy to a host that has osapi,
// with no signature: the install of the host refuses it after the copy.
var errUnsigned = errors.New("the host has osapi, and the controller of the config of the " +
	"CLI did not answer, so this build has no signature of the fleet: start the controller, " +
	"or give --allow-unsigned for a development build")

// run runs the words of a command on host through sh, and fails on a code
// that is not zero, with its standard error.
func run(
	ctx context.Context,
	sh Shell,
	host string,
	words []string,
	stdin []byte,
) (sshexec.Result, error) {
	res, err := try(ctx, sh, host, words, stdin)
	if err != nil {
		return res, err
	}
	if res.Code != 0 {
		return res, fmt.Errorf("on %s, %s exited %d: %s", host, strings.Join(words, " "),
			res.Code, strings.TrimSpace(string(res.Stderr)))
	}

	return res, nil
}

// try runs the words of a command on host through sh, with stdin when it
// is not nil, and gives its exit code. Its span has the host, the words and
// the exit code, and never the standard input.
func try(
	ctx context.Context,
	sh Shell,
	host string,
	words []string,
	stdin []byte,
) (res sshexec.Result, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.ssh",
		trace.WithAttributes(
			attribute.String("osapi.host", host),
			attribute.String("osapi.command", strings.Join(words, " ")),
		),
	)
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.Int("osapi.exit_code", res.Code))
		err = opspan.Status(span, err)
	}()

	return sh.Run(ctx, quote(words), stdin)
}

// quote is words as one command line of a POSIX shell: each word in single
// quotes, when it has more than letters, digits and -_./:=,@.
func quote(
	words []string,
) string {
	out := make([]string, 0, len(words))
	for _, w := range words {
		if w != "" && strings.Trim(w, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"+
			"0123456789-_./:=,@") == "" {
			out = append(out, w)

			continue
		}
		out = append(out, "'"+strings.ReplaceAll(w, "'", `'\''`)+"'")
	}

	return strings.Join(out, " ")
}

// labels are the labels of a host as the --labels flag of osapi install
// takes them: key=value, in the order of the keys.
func labels(
	m map[string]string,
) string {
	keys := slices.Sorted(maps.Keys(m))
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+m[k])
	}

	return strings.Join(out, ",")
}

// expand is path with ~/ as the home directory.
func expand(
	path string,
	home func() (string, error),
) (string, error) {
	rest, ok := strings.CutPrefix(path, "~/")
	if !ok {
		return path, nil
	}
	dir, err := home()
	if err != nil {
		return "", fmt.Errorf("read the home directory: %w", err)
	}

	return dir + "/" + rest, nil
}

// readKey reads the private key at path, which can start with ~/.
func readKey(
	d Deps,
	path string,
) ([]byte, error) {
	path, err := expand(path, d.Home)
	if err != nil {
		return nil, err
	}

	return d.FS.ReadFile(path)
}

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
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// planDir is the directory of the copy of this build that a dry run runs on
// a host: only root can write it, so no user changes the copy after its
// check.
const planDir, planCopy = install.PlanDir, install.PlanCopy

// errNoMigration is a name that no migration of this build has.
var errNoMigration = errors.New("no migration of this build has the name: " +
	"osapi dsl migration list has each one")

// hostPlan is what the install of this build would do on a host, from the
// install --dry-run of a copy of this build.
type hostPlan struct {
	Changed    bool                `json:"changed"`
	Steps      []install.Step      `json:"steps"`
	Migrations []install.Migration `json:"migrations"`
}

// planOn copies the binary of this build for host to planCopy, which only
// root can write, as root, checks its SHA-256, runs its install --dry-run
// with args, and removes it. A host that has another osapi needs a build
// that apply would install: a release whose attestation verifies, a
// controller that signs it, or --allow-unsigned. Thus the plan comes from
// the new build, which has the new migrations.
func planOn(
	ctx context.Context,
	st *store,
	sh Shell,
	host string,
	args []string,
	stdin []byte,
) (hostPlan, error) {
	p, want, err := summed(ctx, st, sh, host)
	if err != nil {
		return hostPlan{}, err
	}
	res, err := try(ctx, sh, host, []string{sha256sum, binary}, nil)
	if err != nil {
		return hostPlan{}, err
	}
	have, _, _ := strings.Cut(string(res.Stdout), " ")
	if res.Code == 0 && have != want && st.pre == nil && !st.unsigned && !st.from[p].Verified {
		return hostPlan{}, fmt.Errorf("the host %s, %s: %w", host, p, errUnsigned)
	}
	data, err := st.binary(ctx, p)
	if err != nil {
		return hostPlan{}, fmt.Errorf("the host %s, %s: %w", host, p, err)
	}
	defer func() {
		_, _ = try(context.WithoutCancel(ctx), sh, host,
			[]string{sudoProgram, "-n", "rm", "-rf", planDir}, nil)
	}()
	if _, err := run(ctx, sh, host, []string{
		sudoProgram, "-n", "sh", "-c",
		"umask 077 && rm -rf " + planDir + " && mkdir -m 0700 " + planDir + " && cat > " +
			planCopy + " && chmod 0700 " + planCopy,
	}, data); err != nil {
		return hostPlan{}, err
	}
	res, err = run(ctx, sh, host, []string{sudoProgram, "-n", sha256sum, planCopy}, nil)
	if err != nil {
		return hostPlan{}, err
	}
	if got, _, _ := strings.Cut(string(res.Stdout), " "); got != want {
		return hostPlan{}, fmt.Errorf("on %s, the copy of this build has the SHA-256 %s, not %s",
			host, got, want)
	}
	res, err = run(ctx, sh, host,
		append([]string{sudoProgram, "-n", planCopy, "install", "--json", "--dry-run"}, args...),
		stdin)
	if err != nil {
		return hostPlan{}, err
	}
	var out hostPlan
	if err := json.Unmarshal(res.Stdout, &out); err != nil {
		return hostPlan{}, fmt.Errorf("on %s, the plan of the install: %w", host, errOutput)
	}

	return out, nil
}

// planArgs are the flags of the install --dry-run of h in f: of NATS and of
// the controller, or of an agent.
func planArgs(
	f File,
	h Host,
) ([]string, []byte) {
	var args []string
	var stdin []byte
	switch {
	case f.split() && h.has(RoleNATS):
		args = []string{"--nats", flagNATSURL, f.natsURL()}
	case f.split() && h.has(RoleController):
		args = []string{
			"--controller",
			"--url",
			f.URL,
			flagNATSURL,
			f.natsURL(),
			"--nats-auth",
			"-",
		}
		stdin = []byte("{}")
	case h.has(RoleController):
		args = []string{"--url", f.URL}
	default:
		args = []string{"--agent"}
	}
	if len(h.Privileged) > 0 {
		args = append(args, "--privileged", strings.Join(enabledOf(h), ","))
	}

	return append(args, tracingArgs(f.Tracing)...), stdin
}

// changes are the words of each step of steps that changes the host.
func changes(
	steps []install.Step,
) []string {
	var out []string
	for _, s := range steps {
		if s.Changed {
			out = append(out, s.Behavior+" "+s.Method+" "+s.Item)
		}
	}

	return out
}

// hostMigrations are the migrations that the install of a host ran.
type hostMigrations struct {
	host       string
	migrations []install.Migration
}

// recordMigrations keeps, with d.Audit, the entry install.migrate of each
// migration that the install of a host with no controller ran, as the user
// of this computer, in dir, the directory of the cluster file. Its summary
// starts with url, the URL of the cluster, so send gives it to the
// controller of url with the entry of the run. Such a host keeps no audit
// log, and the host of the controller writes its own.
func recordMigrations(
	ctx context.Context,
	d Deps,
	dir string,
	url string,
	ran []hostMigrations,
) {
	if d.Audit == nil {
		return
	}
	ctx = withDir(context.WithoutCancel(ctx), dir)
	for _, h := range ran {
		for _, m := range h.migrations {
			summary := fmt.Sprintf("%s%s host=%s number=%d module=%s build=%s changes=%d",
				clusterKey, url, h.host, m.Number, m.Module, m.Build, len(m.Changes))
			if m.State == string(migration.StateFailed) {
				audit.RecordLocalFailure(ctx, d.Audit, string(types.LocalActionInstallMigrate),
					m.Name, summary, errors.New(m.Why))

				continue
			}
			audit.RecordLocal(ctx, d.Audit, string(types.LocalActionInstallMigrate), m.Name,
				summary)
		}
	}
}

// shellsOf is a shell of each host of f that stays, after the check of its
// sudo, and what closes them.
func shellsOf(
	ctx context.Context,
	d Deps,
	f File,
) (map[string]Shell, func(), error) {
	shells := map[string]Shell{}
	closeAll := func() {
		for _, sh := range shells {
			_ = sh.Close()
		}
	}
	key, via, err := keys(d, f.SSH)
	if err != nil {
		return nil, closeAll, err
	}
	for _, h := range f.ordered() {
		if h.Remove {
			continue
		}
		sh, err := dial(ctx, d, h.Address, f.SSH.User, key, via)
		if err != nil {
			return nil, closeAll, err
		}
		shells[h.Address] = sh
		if err := checkSudo(ctx, sh, h.Address); err != nil {
			return nil, closeAll, err
		}
	}

	return shells, closeAll, nil
}

// load is the cluster file of path, or of the directory of the config file.
func load(
	ctx context.Context,
	d Deps,
	path string,
) (File, error) {
	return Load(ctx, d.FS, cmp.Or(path, filepath.Join(filepath.Dir(d.File()), defaultFile)))
}

// MigrationStatus is the state of each migration of this build on each host
// of the cluster file that stays, from the ledger of the host, by module.
func MigrationStatus(
	ctx context.Context,
	d Deps,
	in MigrationStatusInput,
) (MigrationStatusOutput, error) {
	f, err := load(ctx, d, in.File)
	if err != nil {
		return MigrationStatusOutput{}, err
	}
	shells, closeAll, err := shellsOf(ctx, d, f)
	defer closeAll()
	if err != nil {
		return MigrationStatusOutput{}, err
	}
	out := MigrationStatusOutput{Hosts: []MigrationHost{}}
	for _, h := range f.ordered() {
		sh, ok := shells[h.Address]
		if !ok {
			continue
		}
		l, err := ledgerOf(ctx, sh, h.Address)
		if err != nil {
			return out, err
		}
		host := MigrationHost{Address: h.Address, Migrations: []install.Migration{}}
		for _, s := range migration.StatusOf(d.Migrations(), l) {
			host.Migrations = append(host.Migrations, install.MigrationOf(s))
		}
		out.Hosts = append(out.Hosts, host)
	}

	return out, nil
}

// ledgerOf is the ledger of the migrations of host, through sh. A host with
// no ledger, or an empty one, ran no migration.
func ledgerOf(
	ctx context.Context,
	sh Shell,
	host string,
) (migration.Ledger, error) {
	res, err := try(ctx, sh, host, []string{"cat", migration.LedgerFile}, nil)
	if err != nil {
		return migration.Ledger{}, err
	}
	var l migration.Ledger
	if res.Code != 0 || len(bytes.TrimSpace(res.Stdout)) == 0 {
		return l, nil
	}
	if err := json.Unmarshal(res.Stdout, &l); err != nil {
		return migration.Ledger{}, fmt.Errorf("on %s, the ledger of the migrations: %w", host, err)
	}

	return l, nil
}

// MigrationGet is what the migration of in changes on each host of the
// cluster file where it is pending, from the install --dry-run of a copy of
// this build on the host.
func MigrationGet(
	ctx context.Context,
	d Deps,
	in MigrationGetInput,
) (MigrationGetOutput, error) {
	if _, ok := lookup(d.Migrations(), in.Name); !ok {
		return MigrationGetOutput{}, fmt.Errorf("%w: %s", errNoMigration, in.Name)
	}
	f, err := load(ctx, d, in.File)
	if err != nil {
		return MigrationGetOutput{}, err
	}
	shells, closeAll, err := shellsOf(ctx, d, f)
	defer closeAll()
	if err != nil {
		return MigrationGetOutput{}, err
	}
	st := newStore(d, f)
	st.unsigned = in.AllowUnsigned
	out := MigrationGetOutput{Name: in.Name, Hosts: []MigrationHost{}}
	for _, h := range f.ordered() {
		sh, ok := shells[h.Address]
		if !ok {
			continue
		}
		args, stdin := planArgs(f, h)
		p, err := planOn(ctx, st, sh, h.Address, args, stdin)
		if err != nil {
			return out, err
		}
		host := MigrationHost{Address: h.Address, Migrations: []install.Migration{}}
		for _, m := range p.Migrations {
			if m.Name == in.Name && m.State != string(migration.StateRan) {
				host.Migrations = append(host.Migrations, m)
			}
		}
		out.Hosts = append(out.Hosts, host)
	}

	return out, nil
}

// lookup is the migration name of ms.
func lookup(
	ms []*migration.Migration,
	name string,
) (*migration.Migration, bool) {
	for _, m := range ms {
		if m.Name == name {
			return m, true
		}
	}

	return nil, false
}

// dryRun is the plan of the install of this build on each host of f that
// stays, from the install --dry-run of a copy of this build on the host. It
// changes no host.
func dryRun(
	ctx context.Context,
	d Deps,
	f File,
	in ApplyInput,
	pre *client.Client,
) (ApplyOutput, error) {
	shells, closeAll, err := shellsOf(ctx, d, f)
	defer closeAll()
	if err != nil {
		return ApplyOutput{}, err
	}
	st := newStore(d, f)
	st.unsigned = in.AllowUnsigned
	st.pre = pre
	out := ApplyOutput{URL: f.URL, Hosts: []HostResult{}}
	for _, h := range f.ordered() {
		sh, ok := shells[h.Address]
		if !ok {
			out.Hosts = append(out.Hosts,
				HostResult{Address: h.Address, Roles: h.Roles, State: HostLeaving})

			continue
		}
		args, stdin := planArgs(f, h)
		p, err := planOn(ctx, st, sh, h.Address, args, stdin)
		if err != nil {
			return out, err
		}
		state := HostUnchanged
		if p.Changed {
			state = HostChanges
		}
		out.Hosts = append(out.Hosts, HostResult{
			Address: h.Address, Roles: h.Roles, State: state,
			Changes: changes(p.Steps), Migrations: p.Migrations,
		})
	}

	return out, nil
}

// show gives live each migration that the install of host ran, and each
// one that stopped or waits after its install failed, with its state and
// why it did not run.
func (s *store) show(
	live *cli.Live,
	host string,
) {
	for _, h := range s.shown {
		if h.host != host {
			continue
		}
		for _, m := range h.migrations {
			live.Migration(host, cli.MigrationView{
				Number: m.Number, Name: m.Name, State: m.State, Reason: m.Why,
			})
		}
	}
}

// install runs osapi install on host with runInstall, and keeps the
// migrations that it ran with ran, or with stop when it fails. audit is
// whether host has no controller, as ran has it: for such a host, install
// first reads how many rows the ledger of host has.
func (s *store) install(
	ctx context.Context,
	sh Shell,
	host string,
	args []string,
	stdin []byte,
	again []string,
	audit bool,
) (bool, error) {
	from := -1
	if audit && s.d.Migrations != nil {
		l, err := ledgerOf(ctx, sh, host)
		if err != nil {
			return false, err
		}
		from = len(l.Rows)
	}
	installed, ran, err := runInstall(ctx, sh, host, args, stdin, again)
	s.ran(host, ran, audit)
	if err == nil {
		return installed, nil
	}
	if len(ran) > 0 {
		// The install printed its result: ran kept the entry of each migration.
		from = -1
	}

	return false, errors.Join(err, s.stop(ctx, sh, host, from))
}

// stop keeps, for the view, the migration that failed on host and each one
// that waits, from the ledger of the host, whose install failed: an install
// that fails prints no result. The install of the host of the controller
// writes the audit entry of each migration that it ran. A host with no
// controller keeps no audit log: from is the number of rows of its ledger
// before the install, and stop keeps, for their audit entries, the
// migration of each row after from, which the install ran or that failed.
// A from below 0 keeps none. It is the error of a ledger that does not read.
func (s *store) stop(
	ctx context.Context,
	sh Shell,
	host string,
	from int,
) error {
	if s.d.Migrations == nil {
		return nil
	}
	l, err := ledgerOf(ctx, sh, host)
	if err != nil {
		return err
	}
	var ms []install.Migration
	for _, st := range migration.StatusOf(s.d.Migrations(), l) {
		if !st.Done() {
			ms = append(ms, install.MigrationOf(st))
		}
	}
	if len(ms) > 0 {
		s.shown = append(s.shown, hostMigrations{host: host, migrations: ms})
	}
	if from < 0 {
		return nil
	}
	var ran []install.Migration
	run := migration.Ledger{Rows: l.Rows[min(from, len(l.Rows)):]}
	for _, st := range migration.StatusOf(s.d.Migrations(), run) {
		if st.State != migration.StatePending {
			ran = append(ran, install.MigrationOf(st))
		}
	}
	if len(ran) > 0 {
		s.migrated = append(s.migrated, hostMigrations{host: host, migrations: ran})
	}

	return nil
}

// ran keeps the migrations that the install of host ran, for the view, and
// for their audit entries when audit: the install of the host of the
// controller writes the entry of each of its migrations to the audit log of
// that controller.
func (s *store) ran(
	host string,
	ms []install.Migration,
	audit bool,
) {
	if len(ms) == 0 {
		return
	}
	s.shown = append(s.shown, hostMigrations{host: host, migrations: ms})
	if audit {
		s.migrated = append(s.migrated, hostMigrations{host: host, migrations: ms})
	}
}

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

package install

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/atomicfile"
	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	// The migrations of osapi register themselves, so the install runs them.
	_ "github.com/osapi-io/osapi/internal/behaviors/install/migrations"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/securitypolicy"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// The attributes of the span install.migrate. None holds a secret.
const (
	AttrMigration = "osapi.install.migration"
	AttrNumber    = "osapi.install.migration_number"
	AttrChanges   = "osapi.install.migration_changes"
)

// methodMigrate and methodStop are the methods of the steps of a migration.
const (
	methodMigrate = "migrate"
	methodStop    = "stop"
)

// ErrMigrationThroughAgent is a pending migration that stops the agent, the
// broker or NATS, in an install that the agent runs: the agent waits for the
// step, the broker runs it and NATS carries its result.
var ErrMigrationThroughAgent = errors.New("a pending migration stops the agent, the broker " +
	"or NATS, which carry this install: run sudo osapi install on the host")

// carriers are the units that carry an install that the agent runs, as bare
// names them: the agent, the broker and NATS.
var carriers = []string{
	agentUnit, natsUnit, bare(initsys.BrokerSocketName), bare(initsys.BrokerServiceName),
	strings.TrimSuffix(bare(initsys.BrokerSocketName), ".socket"),
}

// carries is whether the unit u carries an install that the agent runs.
func carries(
	u string,
) bool {
	return slices.Contains(carriers, bare(u))
}

// migrations are the migrations of the build, which a test replaces.
var migrations = migration.All

// readBuildInfo is debug.ReadBuildInfo, which a test replaces.
var readBuildInfo = debug.ReadBuildInfo

// BuildVersion is the version of the build that runs, as a row of the
// ledger names it.
func BuildVersion() string {
	info, _ := readBuildInfo()

	return cmp.Or(info, &debug.BuildInfo{}).Main.Version
}

// failedMigration is the error of a migration that failed, as migrate writes
// it, in the error of an install: the number, the name and the error.
var failedMigration = pattern.New(`(?s)the migration (\d+) ([^\s:]+): (.+)$`)

// FailedMigration is the migration that failed in msg, the error of an
// install that the controller gets in place of its result.
func FailedMigration(
	msg string,
) (Migration, bool) {
	m := failedMigration.FindStringSubmatch(msg)
	if m == nil {
		return Migration{}, false
	}
	// The pattern gives only digits, so the number parses.
	n, _ := strconv.Atoi(m[1])

	return Migration{Number: n, Name: m[2], State: string(migration.StateFailed), Why: m[3]}, true
}

// Stops is whether a pending migration of the statuses names a unit that
// carries an install through the agent: the old broker refuses such an
// upgrade before it puts the binary in place.
func Stops(
	statuses []Migration,
) []string {
	var out []string
	for _, s := range statuses {
		if s.State == string(migration.StateRan) {
			continue
		}
		if slices.ContainsFunc(s.Stops, carries) {
			out = append(out, s.Name)
		}
	}

	return out
}

// MigrationOf is s as the result of the install has it.
func MigrationOf(
	s migration.Status,
) Migration {
	out := Migration{
		Number: s.Number, Name: s.Name, Module: s.Module, Doc: s.Doc, Stops: s.Stops,
		State: string(s.State), Build: s.Build, Why: s.Why,
	}
	if s.Time != nil {
		out.Time = s.Time.UTC().Format(time.RFC3339)
	}
	for _, c := range s.Changes {
		out.Changes = append(out.Changes, c.Path+": "+c.Does)
	}

	return out
}

// planMigrations is the state of each migration of the build on the host,
// with what each pending one would change, from its plan. A plan that fails
// is the why of its migration.
func (r *run) planMigrations(
	ctx context.Context,
) error {
	ms := migrations()
	if len(ms) == 0 {
		return nil
	}
	l, err := migration.ReadLedger(r.l.fs, migration.LedgerFile)
	if err != nil {
		return err
	}
	h := migration.Host{FS: r.l.fs}
	for i, s := range migration.StatusOf(ms, l) {
		if !s.Done() {
			changes, err := ms[i].Plan(ctx, h)
			if err != nil {
				s.Why = err.Error()
			}
			s.Changes = changes
			r.result.Changed = r.result.Changed || len(changes) > 0
		}
		r.result.Migrations = append(r.result.Migrations, MigrationOf(s))
	}

	return nil
}

// migrate runs each pending migration of the build one time, in order, as
// root, before the install starts the services. Each run is a row of the
// ledger. A migration that fails stops the install, and the next run
// continues from it. Each unit that a migration stopped and that no pending
// migration names starts again.
func (r *run) migrate(
	ctx context.Context,
	bin string,
) error {
	ms := migrations()
	if len(ms) == 0 {
		return nil
	}
	l, err := migration.ReadLedger(r.l.fs, migration.LedgerFile)
	if err != nil {
		return err
	}
	var stopped []string
	for _, m := range ms {
		if l.Done(m.Name) {
			continue
		}
		if r.l.later && slices.ContainsFunc(m.Stops, carries) {
			return fmt.Errorf("%w: %s", ErrMigrationThroughAgent, m.Name)
		}
		changes, units, err := r.migrateOne(ctx, m, bin)
		stopped = append(stopped, units...)
		row := migration.Row{
			Name: m.Name, Number: m.Number, Module: m.Module(), Time: r.l.now().UTC(),
			Build: BuildVersion(), Result: migration.ResultOK,
		}
		if err != nil {
			row.Result = err.Error()
		}
		l.Rows = append(l.Rows, row)
		werr := r.writeLedger(ctx, l)
		s := migration.Status{
			Number: m.Number, Name: m.Name, Module: row.Module, Doc: m.Doc, Stops: m.Stops,
			State: migration.StateRan, Time: &row.Time, Build: row.Build, Changes: changes,
		}
		if err != nil {
			s.State, s.Why = migration.StateFailed, err.Error()
		}
		r.result.Migrations = append(r.result.Migrations, MigrationOf(s))
		r.step(name, methodMigrate, m.Name, len(changes) > 0)
		if err = errors.Join(err, werr); err != nil {
			r.startAgain(ctx, ms, l, stopped)

			return fmt.Errorf("the migration %04d %s: %w", m.Number, m.Name, err)
		}
	}

	return nil
}

// migrateOne stops each active unit that m names, and applies m, in the span
// install.migrate: a migration of osapi in this process, which runs in the
// trust domain of the install, and one of an extension in its own unit. It
// gives the changes and the units that it stopped.
func (r *run) migrateOne(
	ctx context.Context,
	m *migration.Migration,
	bin string,
) (changes []migration.Change, stopped []string, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "install.migrate",
		trace.WithAttributes(
			attribute.String(AttrMigration, m.Name),
			attribute.Int(AttrNumber, m.Number),
		),
	)
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.Int(AttrChanges, len(changes)))
		err = opspan.Status(span, err)
	}()
	for _, u := range m.Stops {
		res, err := behavior.Call(ctx, service.Behavior, service.Stop, r.l.units,
			service.StopInput{Name: bare(u)})
		if err != nil {
			return nil, stopped, fmt.Errorf("stop %s: %w", u, err)
		}
		r.step(service.Name, methodStop, u, res.Changed)
		if res.Changed {
			stopped = append(stopped, u)
		}
	}
	if m.Module() == migration.Module {
		changes, err = m.Apply(ctx, migration.Host{FS: r.l.fs})
	} else {
		changes, err = r.confined(ctx, m, bin)
	}

	return changes, stopped, err
}

// confined runs the apply of m, a migration of an extension, as root in a
// transient unit of its own SELinux domain and AppArmor profile, which write
// only the paths that m declares: osapi agent privileged migrate of bin, the
// binary of this build. The policy of the build has the domain and the
// profile: the install loads it before the first migration of an extension.
func (r *run) confined(
	ctx context.Context,
	m *migration.Migration,
	bin string,
) ([]migration.Change, error) {
	if !r.policyLoaded {
		if err := r.l.fs.MkdirAll(filepath.Dir(PolicyFile), 0o755); err != nil {
			return nil, fmt.Errorf("make the directory of the policy: %w", err)
		}
		if err := r.selinux(ctx); err != nil {
			return nil, err
		}
		if err := r.apparmor(ctx); err != nil {
			return nil, err
		}
		r.policyLoaded = true
	}
	c := securitypolicy.MigrationConfinement(m.Name)
	args := []string{
		"--wait", "--pipe", "--quiet", "--service-type=exec",
		"--property=CollectMode=inactive-or-failed",
		"--description=osapi migration " + m.Name,
		"--property=ProtectSystem=strict", "--property=PrivateTmp=yes",
		"--property=PrivateNetwork=yes", "--property=NoNewPrivileges=yes",
		"--property=CapabilityBoundingSet=" + strings.Join(securitypolicy.MigrationCaps(), " "),
	}
	// systemd skips a ReadWritePaths= with - that does not exist, and the
	// policy does not let the domain make a directory, so the install makes
	// each new directory that the migration writes.
	for _, d := range writeDirs(m.Writes) {
		if err := r.l.fs.MkdirAll(d, 0o750); err != nil {
			return nil, fmt.Errorf("make the directory %s of the migration: %w", d, err)
		}
	}
	for _, d := range writeDirs(securitypolicy.MigrationWrites(m)) {
		args = append(args, "--property=ReadWritePaths=-"+d)
	}
	if securitypolicy.Mode(ctx, r.l.fs) != securitypolicy.Absent {
		args = append(args, "--property=SELinuxContext=system_u:system_r:"+c.Domain+":s0")
	}
	if securitypolicy.AppArmorEnabled(ctx, r.l.fs) {
		args = append(args, "--property=AppArmorProfile="+c.Profile)
	}
	args = append(args, bin, "agent", "privileged", methodMigrate, m.Name)
	out, err := r.l.exec.RunReadCmd(ctx, "systemd-run", args)
	if err != nil {
		return nil, fmt.Errorf("run the migration in its unit: %w", err)
	}
	var changes []migration.Change
	if err := json.Unmarshal(out, &changes); err != nil {
		return nil, fmt.Errorf("read the changes of the migration: %w", err)
	}

	return changes, nil
}

// writeDirs are the directories that the unit of a migration writes, for
// patterns, the paths that it declares: the WriteDir of each, as the unit
// of a call has, so "*" is the root.
func writeDirs(
	patterns []string,
) []string {
	var out []string
	for _, p := range patterns {
		if d := internalbehavior.WriteDir(p); !slices.Contains(out, d) {
			out = append(out, d)
		}
	}

	return out
}

// migrationDirs are the directories that confined makes for the migrations
// of the extensions of the build: the step install declares them, so its
// guard lets it make them, and no file below them. "/" is always there.
func migrationDirs() []string {
	var out []string
	for _, m := range migrations() {
		if m.Module() == migration.Module {
			continue
		}
		for _, d := range writeDirs(m.Writes) {
			if d != "/" && !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}

	return out
}

// The step install reads migrationDirs at each run: an extension registers
// its migrations in the init of its own package, which can come after this
// one.
func init() {
	internalbehavior.Lookup(Behavior.Name()).PrivilegedStep(stepInstall).WritesOf(migrationDirs)
}

// startAgain starts each unit of stopped that no pending migration of ms
// names in l. An error of a start is in the log of the unit: the install
// already fails with the error of the migration.
func (r *run) startAgain(
	ctx context.Context,
	ms []*migration.Migration,
	l migration.Ledger,
	stopped []string,
) {
	for _, u := range stopped {
		blocked := false
		for _, m := range ms {
			if !l.Done(m.Name) && slices.Contains(m.Stops, u) {
				blocked = true
			}
		}
		if blocked {
			continue
		}
		// The install fails with the error of the migration.
		_ = r.act(ctx, methodStart, bare(u))
	}
}

// writeLedger writes l, in the state directory of osapi, which a fresh host
// does not have yet: the directory step gives it its owner and its mode.
func (r *run) writeLedger(
	ctx context.Context,
	l migration.Ledger,
) error {
	if err := r.l.fs.MkdirAll(filepath.Dir(migration.LedgerFile), 0o755); err != nil {
		return fmt.Errorf("make the directory of the ledger: %w", err)
	}

	return migration.WriteLedger(ctx, r.l.fs, migration.LedgerFile, l)
}

// bare is the unit u as the service behavior names a unit of osapi: with no
// osapi- and no .service, such as controller for osapi-controller.
func bare(
	u string,
) string {
	return strings.TrimSuffix(strings.TrimPrefix(u, "osapi-"), ".service")
}

// PlanDir is the directory of the copy of the binary of an upgrade that the
// old broker plans with, and of the copy of this build that osapi cluster
// plans with on a host: only root can write it.
const PlanDir = "/run/osapi-plan"

// PlanCopy is the copy in PlanDir.
const PlanCopy = PlanDir + "/osapi"

// ErrUpgradeStops is the binary of an upgrade through the agent with a
// pending migration that stops the agent, the broker or NATS. The broker
// does not put it in place, and keeps running.
var ErrUpgradeStops = errors.New("a pending migration of the binary of the upgrade stops the " +
	"agent, the broker or NATS, which carry this install: the binary stays, and sudo osapi " +
	"install of the new binary on the host runs the migration")

// checkUpgrade writes data, the bytes of the binary of an upgrade that the
// step checked, to PlanCopy, which only root can write, and runs its
// install --dry-run. Thus the agent cannot change the binary after the
// check. It is ErrUpgradeStops when a pending migration of the new build
// names the agent, the broker or NATS. It removes the copy.
func (r *run) checkUpgrade(
	ctx context.Context,
	data []byte,
) error {
	// A directory that stays from a stop goes, so the new one has this mode:
	// MkdirAll keeps the mode of a directory that is there.
	if err := r.l.fs.RemoveAll(PlanDir); err != nil {
		return fmt.Errorf("remove the directory of the plan of the upgrade: %w", err)
	}
	if err := r.l.fs.MkdirAll(PlanDir, 0o700); err != nil {
		return fmt.Errorf("make the directory of the plan of the upgrade: %w", err)
	}
	// A copy that stays is in /run, which a boot clears.
	defer func() { _ = r.l.fs.RemoveAll(PlanDir) }()
	if err := atomicfile.Write(ctx, r.l.fs, PlanCopy, data, 0o700); err != nil {
		return fmt.Errorf("copy the binary of the upgrade to plan it: %w", err)
	}
	out, err := r.l.exec.RunReadCmd(ctx, PlanCopy,
		[]string{cmdInstall, "--dry-run", "--json", "--agent"})
	if err != nil {
		return fmt.Errorf("the plan of the binary of the upgrade: %w", err)
	}
	var p struct {
		Migrations []Migration `json:"migrations"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return fmt.Errorf("the plan of the binary of the upgrade: %w", err)
	}
	if names := Stops(p.Migrations); len(names) > 0 {
		return fmt.Errorf("%w: %s", ErrUpgradeStops, strings.Join(names, ", "))
	}

	return nil
}

// Copyright (c) 2027 John Dewey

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
	"errors"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/sync/errgroup"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrNoMigration is a name that no migration of the build of the
// controller has.
var ErrNoMigration = errors.New("no migration of the build of the controller has the name: " +
	"osapi dsl migration list has each one")

// installRead is the permission of the plan of a migration: that of install
// get, which it sends to the agent of each host. The plan also names the
// hosts of the spec, so the token needs clusterRead too.
var (
	installRead = types.PermInstallRead
	clusterRead = types.PermClusterRead
)

// ErrNotPermitted is a token with no cluster:read, which the plan of a
// migration needs for the hosts of the spec that it names.
var ErrNotPermitted = errors.New("the token does not have cluster:read, which the hosts " +
	"of the plan need")

// planLimit is the most reads of a plan that one request sends at a time.
const planLimit = 16

// planWindow is the longest that one request of a plan reads its hosts:
// the longest call of the API, so the CLI, which waits longer, gets the
// answer. It is a limit of the design, not a setting. planBudget is it,
// which a test sets.
const planWindow = 5 * time.Minute

var planBudget = planWindow

// The notes of a host with no state or no plan of a migration.
const (
	NoteNoRows = "the agent sends no row of the ledger: the host ran no migration, or the " +
		"agent cannot read the ledger"
	NoteNotInBuild = "the build of the agent does not have the migration: osapi cluster apply " +
		"--dry-run plans the new build over SSH"
	NoteNotRead = "the request reached its limit of 5 minutes before it read the host: a " +
		"token with a scope reads fewer hosts"
)

// fleetHost is a host of the fleet: its row, and its agent, nil when the
// registry has none.
type fleetHost struct {
	row   MigrationHost
	agent *job.AgentInfo
}

// fleet is each host that stays in the spec, in its order, with its agent,
// then each other agent of the registry, by hostname and by machine ID. A
// host that the token of ctx may not see is not in it: a scoped token sees
// only the agents of its scope, and no host with no agent. The agents that
// the spec does not name need agent:read, as the list of the agents does.
func fleet(
	ctx context.Context,
	d Deps,
) ([]fleetHost, error) {
	if d.Store == nil {
		return nil, ErrOff
	}
	spec, _, err := d.Store.Get(ctx)
	if err != nil {
		return nil, err
	}
	agents, err := d.Agents.ListAgents(ctx)
	if err != nil {
		return nil, err
	}
	// The registry lists the agents in no order, so a poll keeps its rows in
	// place only by this sort.
	slices.SortFunc(agents, func(a, b job.AgentInfo) int {
		return cmp.Or(cmp.Compare(a.Hostname, b.Hostname), cmp.Compare(a.MachineID, b.MachineID))
	})
	byID := map[string]*job.AgentInfo{}
	for i := range agents {
		byID[agents[i].MachineID] = &agents[i]
	}
	var out []fleetHost
	named := map[string]bool{}
	for _, h := range spec.Hosts {
		if h.Remove {
			continue
		}
		named[h.MachineID] = true
		row := MigrationHost{Host: h.Address, Address: h.Address, MachineID: h.MachineID}
		// A scope reads the labels of the agent of the row by its machine ID:
		// two agents can claim one hostname.
		id := ""
		a := byID[h.MachineID]
		if a != nil {
			id = a.MachineID
			row.Host, row.Agent = a.Hostname, true
		}
		if authtoken.Sees(ctx, id) {
			out = append(out, fleetHost{row: row, agent: a})
		}
	}
	others := authtoken.Granted(ctx, types.PermAgentRead)
	for i := range agents {
		if others && !named[agents[i].MachineID] && authtoken.Sees(ctx, agents[i].MachineID) {
			out = append(out, fleetHost{
				row: MigrationHost{
					Host: agents[i].Hostname, MachineID: agents[i].MachineID, Agent: true,
				},
				agent: &agents[i],
			})
		}
	}

	return out, nil
}

// buildOf is the migrations of the build of this controller.
func buildOf(
	d Deps,
) []*migration.Migration {
	if d.Migrations == nil {
		return nil
	}

	return d.Migrations()
}

// statusOf is the state of each migration of ms on the host of a, from the
// ledger that a sends with its registration.
func statusOf(
	ms []*migration.Migration,
	a *job.AgentInfo,
) []install.Migration {
	out := make([]install.Migration, 0, len(ms))
	for _, s := range migration.StatusOf(ms, migration.Ledger{Rows: a.Migrations}) {
		out = append(out, install.MigrationOf(s))
	}

	return out
}

// Migrations is the state of each migration of the build of this controller
// on each host, from the ledger that the agent of the host sends with its
// registration: the same rows that the rollout and the agent give. It sends
// no job, and changes nothing.
func Migrations(
	ctx context.Context,
	d Deps,
	_ MigrationsInput,
) (MigrationList, error) {
	hosts, err := fleet(ctx, d)
	if err != nil {
		return MigrationList{}, err
	}
	ms := buildOf(d)
	out := MigrationList{Items: []MigrationHost{}}
	for _, h := range hosts {
		row := h.row
		row.Migrations = []install.Migration{}
		if h.agent != nil {
			if len(h.agent.Migrations) == 0 {
				row.Note = NoteNoRows
			}
			row.Migrations = statusOf(ms, h.agent)
		}
		out.Items = append(out.Items, row)
	}
	out.TotalItems = len(out.Items)

	return out, nil
}

// planAnswer is the answer of install get on one host: the row of the host,
// with the migrations of its plan.
type planAnswer struct {
	Results []struct {
		Error      *string             `json:"error,omitempty"`
		Migrations []install.Migration `json:"migrations,omitempty"`
	} `json:"results"`
}

// Migration is what the migration of in changes on each host where it did
// not run, from the ledger that the agent of the host sends. To each such
// agent, by its machine ID, it sends install get, the read of the plan of
// the install, with the build of the agent, at most planLimit at a time and
// for at most planBudget: a host that it did not read has NoteNotRead. A
// build of the agent that does not have the migration has no plan of it:
// osapi cluster apply --dry-run plans the new build over SSH. A host of the
// spec with no agent has no plan. It changes nothing.
func Migration(
	ctx context.Context,
	d Deps,
	in MigrationInput,
) (MigrationPlan, error) {
	if !authtoken.Granted(ctx, clusterRead) {
		return MigrationPlan{}, ErrNotPermitted
	}
	hosts, err := fleet(ctx, d)
	if err != nil {
		return MigrationPlan{}, err
	}
	ms := buildOf(d)
	i := slices.IndexFunc(ms, func(m *migration.Migration) bool { return m.Name == in.Name })
	if i < 0 {
		return MigrationPlan{}, ErrNoMigration
	}
	out := MigrationPlan{Name: in.Name, Hosts: []MigrationHost{}}
	for _, h := range hosts {
		if h.agent != nil && statusOf(ms, h.agent)[i].State == string(migration.StateRan) {
			continue
		}
		row := h.row
		row.Migrations = []install.Migration{}
		out.Hosts = append(out.Hosts, row)
	}
	ctx, cancel := context.WithTimeout(ctx, planBudget)
	defer cancel()
	var g errgroup.Group
	g.SetLimit(planLimit)
	for i := range out.Hosts {
		if !out.Hosts[i].Agent {
			continue
		}
		g.Go(func() error {
			planOn(ctx, d, in.Name, &out.Hosts[i])

			return nil
		})
	}
	// planOn gives each error to the note of its host.
	_ = g.Wait()

	return out, nil
}

// planOn gives row the migration name of the plan of the install on its
// host, which install get reads through the agent, or the note of why it
// has none.
func planOn(
	ctx context.Context,
	d Deps,
	name string,
	row *MigrationHost,
) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.migration.plan",
		trace.WithAttributes(attribute.String("osapi.install.migration", name)))
	defer span.End()
	if ctx.Err() != nil {
		row.Note = NoteNotRead

		return
	}
	// The rule of the target of a job refuses an agent that is pending, or
	// whose registration does not verify: such an agent gets no job.
	if msg, ok := validation.Var(ctx, row.MachineID, "valid_target"); !ok {
		row.Note = msg

		return
	}
	answer, err := dispatch.Run[planAnswer](ctx, d.Jobs,
		behavior.Lookup(install.Behavior.Name()), "get", row.MachineID, false,
		install.GetInput{Components: []install.Part{install.Agent}})
	if err == nil && len(answer.Results) > 0 && answer.Results[0].Error != nil {
		err = errors.New(*answer.Results[0].Error)
	}
	if err != nil {
		// The note is what the caller may see. The span keeps the cause of a job
		// that could not be sent, which the note does not give.
		span.RecordError(cmp.Or(errors.Unwrap(err), err))
		row.Note = opspan.Status(span, err).Error()
		if ctx.Err() != nil {
			row.Note = NoteNotRead
		}

		return
	}
	row.Note = NoteNotInBuild
	for _, r := range answer.Results {
		for _, m := range r.Migrations {
			if m.Name != name {
				continue
			}
			row.Note = ""
			if m.State != string(migration.StateRan) {
				row.Migrations = append(row.Migrations, m)
			}
		}
	}
}

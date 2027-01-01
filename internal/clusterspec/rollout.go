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

package clusterspec

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// NewProgress is the record of the rollout of r, the plan of the spec at
// revision, before its first batch starts.
func NewProgress(
	revision uint64,
	r Rollout,
) Progress {
	p := Progress{Revision: revision, MaxFailures: r.MaxFailures}
	for _, b := range r.Batches {
		bp := BatchProgress{Hosts: slices.Clone(b.Hosts)}
		for _, g := range b.Gates {
			bp.Gates = append(bp.Gates, GateProgress{Gate: g})
		}
		p.Batches = append(p.Batches, bp)
	}

	return p
}

// GateID is the ID of the gates of batch, from 0, of the rollout of the spec
// at revision: the revision and the number of the batch, such as 7-2.
func GateID(
	revision uint64,
	batch int,
) string {
	return fmt.Sprintf("%d-%d", revision, batch+1)
}

// ParseGateID is the revision and the batch, from 0, of id, and whether id
// has the form of GateID.
func ParseGateID(
	id string,
) (uint64, int, bool) {
	rev, num, ok := strings.Cut(id, "-")
	revision, err := strconv.ParseUint(rev, 10, 64)
	n, nerr := strconv.Atoi(num)
	if !ok || err != nil || nerr != nil || n < 1 {
		return 0, 0, false
	}

	return revision, n - 1, true
}

// BatchOf is the batch of the host with machineID, from 0, or -1 when the
// plan of p does not have it.
func (p Progress) BatchOf(
	machineID string,
) int {
	return slices.IndexFunc(p.Batches, func(b BatchProgress) bool {
		return slices.Contains(b.Hosts, machineID)
	})
}

// Failures is the count of failed hosts of p.
func (p Progress) Failures() int {
	n := 0
	for _, end := range p.Hosts {
		if end.State == HostFailed {
			n++
		}
	}

	return n
}

// Stopped reports whether no other host of p starts: it has more failed
// hosts than it allows, or an admin denied a gate.
func (p Progress) Stopped() bool {
	for _, b := range p.Batches {
		if slices.ContainsFunc(
			b.Gates,
			func(g GateProgress) bool { return g.State == GateDenied },
		) {
			return true
		}
	}

	return p.Failures() > p.MaxFailures
}

// Ended reports whether each host of batch i of p has an end.
func (p Progress) Ended(
	i int,
) bool {
	return !slices.ContainsFunc(p.Batches[i].Hosts, func(id string) bool {
		_, ok := p.Hosts[id]

		return !ok
	})
}

// Next is the batch, from 0, that starts next: the first batch that did not
// start, or the count of the batches when each started.
func (p Progress) Next() int {
	i := slices.IndexFunc(p.Batches, func(b BatchProgress) bool { return b.Started.IsZero() })
	if i < 0 {
		return len(p.Batches)
	}

	return i
}

// Turn reports whether batch i of p can start: each host of each batch before
// it has an end.
func (p Progress) Turn(
	i int,
) bool {
	for j := range i {
		if !p.Ended(j) {
			return false
		}
	}

	return true
}

// Done reports whether each batch of p started and each of its hosts has an
// end.
func (p Progress) Done() bool {
	return p.Next() == len(p.Batches) && p.Turn(len(p.Batches))
}

// Queue is each host of p whose turn it can be: each host with no end of each
// batch that started, and each host of the next batch. A change of the record
// puts them in the queue of the Cluster reconciler.
func (p Progress) Queue() []string {
	var out []string
	next := p.Next()
	for i, b := range p.Batches {
		for _, id := range b.Hosts {
			_, ended := p.Hosts[id]
			if i == next || !b.Started.IsZero() && !ended {
				out = append(out, id)
			}
		}
	}

	return out
}

// Agent is what the status of a rollout reads of the agent of a host from
// the registry: its hostname, the count of the jobs that it runs, and the
// ledger of the migrations of its host.
type Agent struct {
	Hostname    string
	RunningJobs *int
	Migrations  []migration.Row
}

// StatusOf is the status of the rollout of s at revision, from p, its record,
// with each agent of agents, by machine ID. A record of another revision is a
// rollout that did not start yet. A spec with no plan has the state none. A
// host that runs has the step, the versions and the start of its upgrade,
// and, while the drain waits, the count of the jobs of its agent. A host
// that upgrades, or did, and whose agent is in agents has the migrations of
// its upgrade: each one of ms, the migrations of the build of the
// controller, that did not run on it before its upgrade started. An agent
// that is not in the registry, as between the stop of the old process and
// the first heartbeat of the new one, has no ledger to read.
func StatusOf(
	s Spec,
	revision uint64,
	p Progress,
	agents map[string]Agent,
	ms []*migration.Migration,
) Status {
	if s.Rollout == nil {
		return Status{State: RolloutNone, Batches: []BatchStatus{}}
	}
	if p.Revision != revision {
		p = NewProgress(revision, *s.Rollout)
	}
	addresses := map[string]string{}
	for _, h := range s.Hosts {
		addresses[h.MachineID] = h.Address
	}
	out := Status{
		Revision: int(revision), State: RolloutRunning, Failures: p.Failures(),
		MaxFailures: p.MaxFailures, StateCounts: map[HostState]int{}, Batches: []BatchStatus{},
	}
	next := p.Next()
	for i, b := range p.Batches {
		bs := BatchStatus{Number: i + 1, Started: b.Started, State: batchState(p, i, next)}
		for _, g := range b.Gates {
			gs := GateStatus{
				ID: GateID(revision, i), Kind: g.Kind, State: g.State,
				By: g.By, At: g.At, Reason: g.Reason,
			}
			if gs.State == "" {
				gs.State = GateWaiting
			}
			if gs.State == GatePending && out.Gate == "" {
				out.Gate = gs.ID
			}
			out.Resumable = out.Resumable || gs.State == GateDenied
			bs.Gates = append(bs.Gates, gs)
		}
		for _, id := range b.Hosts {
			a, registered := agents[id]
			hs := HostStatus{
				MachineID: id, Address: addresses[id], Hostname: a.Hostname, State: HostWaiting,
			}
			if end, ok := p.Hosts[id]; ok {
				hs.State, hs.Error, hs.At = end.State, end.Error, end.At
				hs.From, hs.To, hs.Started = end.From, end.To, end.Started
				if registered && !end.Started.IsZero() {
					hs.Migrations = migrationsOf(ms, a.Migrations, end.Ledger)
				}
				if bs.State == BatchDone && end.At.After(bs.Ended) {
					bs.Ended = end.At
				}
			} else if run, ok := p.Runs[id]; ok && !b.Started.IsZero() {
				hs.State, hs.Step, hs.From, hs.To, hs.Started = HostRunning, run.Step, run.From,
					run.To, run.Started
				if run.Step == StepQuiet {
					hs.Jobs = a.RunningJobs
				}
				if registered {
					hs.Migrations = migrationsOf(ms, a.Migrations, run.Ledger)
				}
			} else if !b.Started.IsZero() {
				hs.State = HostRunning
			}
			out.StateCounts[hs.State]++
			out.Resumable = out.Resumable || hs.State == HostFailed || hs.State == HostHeld
			bs.Hosts = append(bs.Hosts, hs)
		}
		out.Batches = append(out.Batches, bs)
	}
	switch {
	case p.Stopped():
		out.State = RolloutStopped
	case p.Done():
		out.State = RolloutDone
	case out.Gate != "":
		out.State = RolloutWaiting
	}

	return out
}

// migrationsOf is the migrations of the upgrade of a host: each migration of
// ms that had not run in the first n rows of rows, the ledger of the host when
// its upgrade started, with its state in rows. A migration of another build,
// which ms does not have, is not in it.
func migrationsOf(
	ms []*migration.Migration,
	rows []migration.Row,
	n int,
) []HostMigration {
	before := migration.Ledger{Rows: rows[:min(n, len(rows))]}

	return hostMigrations(ms, rows, func(s migration.Status) bool { return !before.Done(s.Name) })
}

// BuildMigrations is the state of each migration of ms, the migrations of
// the build build, on a host whose ledger is rows: each one that did not
// run, and each one that build ran. A migration that an earlier build ran
// is not in it.
func BuildMigrations(
	ms []*migration.Migration,
	rows []migration.Row,
	build string,
) []HostMigration {
	return hostMigrations(ms, rows, func(s migration.Status) bool {
		return !s.Done() || s.Build == build
	})
}

// hostMigrations is each migration of ms that keep takes, with its state in
// the ledger rows.
func hostMigrations(
	ms []*migration.Migration,
	rows []migration.Row,
	keep func(s migration.Status) bool,
) []HostMigration {
	var out []HostMigration
	for _, s := range migration.StatusOf(ms, migration.Ledger{Rows: rows}) {
		if !keep(s) {
			continue
		}
		m := HostMigration{
			Number: s.Number, Name: s.Name, Module: s.Module, State: string(s.State), Why: s.Why,
		}
		if s.Time != nil {
			m.Time = *s.Time
		}
		out = append(out, m)
	}

	return out
}

// batchState is the state of batch i of p, whose next batch is next.
func batchState(
	p Progress,
	i int,
	next int,
) BatchState {
	b := p.Batches[i]
	switch {
	case !b.Started.IsZero() && p.Ended(i):
		return BatchDone
	case !b.Started.IsZero():
		return BatchRunning
	case i == next && slices.ContainsFunc(b.Gates, func(g GateProgress) bool {
		return g.State == GatePending
	}):
		return BatchPending
	}

	return BatchWaiting
}

// Current is the number of the batch of s that runs or waits, from 1: the
// first that is not done, or the last when each is done, or 0 with no batch.
// It is also how long the gate of s that is pending has waited at now, or 0
// when no gate waits.
func (s Status) Current(
	now time.Time,
) (int, time.Duration) {
	number := 0
	for _, b := range s.Batches {
		number = b.Number
		if b.State != BatchDone {
			break
		}
	}
	for _, b := range s.Batches {
		for _, g := range b.Gates {
			if g.ID == s.Gate {
				return number, now.Sub(g.At)
			}
		}
	}

	return number, 0
}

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

package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/termtext"
)

// The kinds of an event of the live view, in its event field.
const (
	// EventPhase is a step of a long command that starts or ends.
	EventPhase = "phase"
	// EventHost is a host whose state changed.
	EventHost = "host"
	// EventRollout is a rollout whose state, batch or gate changed.
	EventRollout = "rollout"
	// EventMigration is a migration of a host whose state changed.
	EventMigration = "migration"
)

// The states of a phase.
const (
	// PhaseRunning is a phase that started and has no end.
	PhaseRunning = "running"
	// PhaseDone is a phase that ended with no error.
	PhaseDone = "done"
	// PhaseFailed is a phase that ended with an error.
	PhaseFailed = "failed"
)

// Event is one change in a long command, as the live view gets it, and as
// --json prints it: one object on its own line.
type Event struct {
	// Event is the kind of the event: phase, host, rollout or migration.
	Event string `json:"event"`
	// Time is when the live view got the event.
	Time time.Time `json:"time"`
	// Phase is the step of the command that the event is in, such as install.
	Phase string `json:"phase"`
	// Host is the host whose state changed, for a host event.
	Host string `json:"host,omitempty"`
	// State is the state after the event: of the phase, the host or the
	// rollout.
	State string `json:"state"`
	// Error is why the phase or the host failed, why the host is late or
	// held, or why the migration did not run.
	Error string `json:"error,omitempty"`
	// Hosts is the count of the hosts of a phase, at its start.
	Hosts int `json:"hosts,omitempty"`
	// Batch is the batch of the rollout that runs or waits, from 1.
	Batch int `json:"batch,omitempty"`
	// Batches is the count of the batches of the rollout.
	Batches int `json:"batches,omitempty"`
	// Gate is the ID of the gate that waits for an admin.
	Gate string `json:"gate,omitempty"`
	// Restarts are the services, such as nats,controller, that the install
	// of the host restarts at once, with a comma between two.
	Restarts string `json:"restarts,omitempty"`
	// From and To are the versions of osapi of the upgrade of the host.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// Step is the step of the upgrade of a host that runs: quiet, sent or
	// restart.
	Step string `json:"step,omitempty"`
	// Jobs is the count of the jobs that run on a host whose upgrade waits
	// for them.
	Jobs *int `json:"jobs,omitempty"`
	// Started and Ended are when the upgrade of the host, or the batch of the
	// rollout, started and ended.
	Started time.Time `json:"started,omitzero"`
	Ended   time.Time `json:"ended,omitzero"`
	// Migration and Number are the name and the order of the migration of a
	// migration event.
	Migration string `json:"migration,omitempty"`
	Number    int    `json:"number,omitempty"`
}

// HostView is what the live view shows of a host: its state, the reason of
// a host that needs attention, the services that its install restarts at
// once, and its upgrade.
type HostView struct {
	State    string
	Reason   string
	Restarts string
	From     string
	To       string
	Step     string
	Jobs     *int
	Started  time.Time
	Ended    time.Time
}

// MigrationView is what the live view shows of a migration of a host: its
// order and its name, its state, ran, pending or failed, and why it did not
// run.
type MigrationView struct {
	Number int
	Name   string
	State  string
	Reason string
}

// label is the order and the name of m, such as "0005 move-audit-log".
func (m MigrationView) label() string {
	return fmt.Sprintf("%04d %s", m.Number, m.Name)
}

// RolloutView is what the live view shows of a rollout: its state, the batch
// that runs or waits, of batches, the gate that waits for an admin, and when
// the batch started and ended.
type RolloutView struct {
	State   string
	Batch   int
	Batches int
	Gate    string
	Started time.Time
	Ended   time.Time
}

// isTerminal and termSize are those of x/term, which a test replaces.
var (
	isTerminal = term.IsTerminal
	termSize   = term.GetSize
)

// The forms of the live view.
const (
	formLines = iota
	formBoard
	formJSON
)

// attentionStates are the states of a host that the board names: a person
// must act on such a host.
var attentionStates = []string{PhaseFailed, "held", "late"}

// unended are the states of a host that has no end in its phase yet.
var unended = []string{"waiting", PhaseRunning, "late"}

// Live is the live view of a long command, such as osapi cluster apply. On a
// terminal it is a board that it draws again in place at each event: a line
// for each phase, the count of the hosts in each state, and the hosts that
// need attention by name. Off a terminal, with NO_COLOR, or on a terminal
// that is too narrow or too short for the board, it prints one plain line for
// each event. With --json it prints each event as one JSON object on its own
// line, and the command prints its result after them. The view writes no span
// and no audit entry: the steps that send the events write their own. A nil
// *Live shows nothing.
type Live struct {
	w     io.Writer
	form  int
	title string
	// size is the width and the height of the terminal of a board.
	size func() (int, int, error)
	now  func() time.Time
	// heading and attention are the styles of the two headings of the board,
	// which keep their colors at each draw.
	heading, attention lipgloss.Style
	phases             []*livePhase
	// hosts are the last state of each host, by its name, and states each
	// state of a host, in the order of its first use.
	hosts  map[string]liveHost
	states []string
	// order is each host in the order of its first event.
	order []string
	// migrations are the migrations of each host, by its name, in the order
	// of their first event.
	migrations map[string][]MigrationView
	// drawn is the count of the lines that the board drew last.
	drawn int
}

// livePhase is what the board shows of one phase.
type livePhase struct {
	name  string
	state string
	err   string
	hosts int
	// last is the last state of each host in the phase, and rollout the
	// last rollout event of the phase.
	last    map[string]liveHost
	rollout *Event
}

// liveHost is the state of a host, why it needs attention, and what the
// board shows of its upgrade after its state, with its start and end.
type liveHost struct {
	state   string
	err     string
	detail  string
	started time.Time
	ended   time.Time
}

// NewLive is the live view of the command title on w: the JSON events with
// json, the board when w is a terminal with color, and else the plain lines.
func NewLive(
	w io.Writer,
	title string,
	json bool,
) *Live {
	l := &Live{
		w: w, title: title, now: time.Now, hosts: map[string]liveHost{},
		migrations: map[string][]MigrationView{},
	}
	f, ok := w.(*os.File)
	switch {
	case json:
		l.form = formJSON
	case ok && colorEnabled(w) && isTerminal(int(f.Fd())):
		l.board(func() (int, int, error) { return termSize(int(f.Fd())) })
	}

	return l
}

// board makes l the board on a terminal of size, with the colors of its
// headings fixed for each draw.
func (l *Live) board(
	size func() (int, int, error),
) {
	l.form, l.size = formBoard, size
	l.heading, l.attention = titleStyle(), titleStyle()
}

// Start ends the phase that runs as done, and starts phase, of hosts hosts,
// or of none.
func (l *Live) Start(
	phase string,
	hosts int,
) {
	if l == nil {
		return
	}
	l.end(PhaseDone, "")
	l.phases = append(l.phases, &livePhase{
		name: phase, state: PhaseRunning, hosts: hosts, last: map[string]liveHost{},
	})
	l.send(Event{Event: EventPhase, Phase: phase, State: PhaseRunning, Hosts: hosts})
}

// Host gives the state of host in the phase that runs, with the reason of a
// host that failed, is held, is late or waits. A host whose state and reason
// did not change in the phase sends no event, so a caller can give each host
// at each read.
func (l *Live) Host(
	host string,
	state string,
	reason string,
) {
	l.HostAt(host, HostView{State: state, Reason: reason})
}

// HostAt is Host with the upgrade of the host: the services that its
// install restarts at once, its versions, its step and its times. A host
// whose state, reason and upgrade did not change sends no event.
func (l *Live) HostAt(
	host string,
	v HostView,
) {
	p := l.current()
	if p == nil {
		return
	}
	host = termtext.Clean(host)
	v.State, v.Reason, v.Restarts = termtext.Clean(v.State), termtext.Clean(v.Reason),
		termtext.Clean(v.Restarts)
	v.From, v.To, v.Step = termtext.Clean(v.From), termtext.Clean(v.To), termtext.Clean(v.Step)
	now := liveHost{
		state: v.State, err: v.Reason, detail: v.detail(), started: v.Started, ended: v.Ended,
	}
	if was, ok := p.last[host]; ok && was == now {
		return
	}
	if _, ok := l.hosts[host]; !ok {
		l.order = append(l.order, host)
	}
	p.last[host], l.hosts[host] = now, now
	if !slices.Contains(l.states, v.State) {
		l.states = append(l.states, v.State)
	}
	l.send(Event{
		Event: EventHost, Phase: p.name, Host: host, State: v.State, Error: v.Reason,
		Restarts: v.Restarts, From: v.From, To: v.To, Step: v.Step, Jobs: v.Jobs,
		Started: v.Started, Ended: v.Ended,
	})
}

// Migration gives the state of the migration m of host, with why it did not
// run, in the phase that runs. A migration whose state and reason did not
// change sends no event.
func (l *Live) Migration(
	host string,
	m MigrationView,
) {
	p := l.current()
	if p == nil {
		return
	}
	host = termtext.Clean(host)
	m.Name, m.State, m.Reason = termtext.Clean(m.Name), termtext.Clean(m.State),
		termtext.Clean(m.Reason)
	ms := l.migrations[host]
	i := slices.IndexFunc(ms, func(was MigrationView) bool {
		return was.Number == m.Number && was.Name == m.Name
	})
	switch {
	case i < 0:
		l.migrations[host] = append(ms, m)
	case ms[i] == m:
		return
	default:
		ms[i] = m
	}
	l.send(Event{
		Event: EventMigration, Phase: p.name, Host: host, State: m.State, Error: m.Reason,
		Migration: m.Name, Number: m.Number,
	})
}

// detail is what the view shows of the upgrade of v after its state, such
// as "0.2.0 to 0.3.0, waits for 2 jobs", with no time.
func (v HostView) detail() string {
	var parts []string
	if v.Restarts != "" {
		parts = append(parts, "restarts "+strings.ReplaceAll(v.Restarts, ",", " and ")+" at once")
	}
	if v.To != "" {
		parts = append(parts, cmp.Or(v.From, "unknown")+" to "+v.To)
	}
	switch v.Step {
	case "quiet":
		jobs := "waits for its jobs"
		if v.Jobs != nil {
			jobs = "waits for " + plural(*v.Jobs, "job")
		}
		parts = append(parts, jobs)
	case "sent":
		parts = append(parts, "install update sent")
	case "restart":
		parts = append(parts, "waits for the new agent")
	}

	return strings.Join(parts, ", ")
}

// took is how long the work of started and ended took, at now when it did
// not end: "in 2m0s" or "for 1m5s", or "" with no start.
func took(
	started time.Time,
	ended time.Time,
	now time.Time,
) string {
	switch {
	case started.IsZero():
		return ""
	case ended.IsZero():
		return "for " + now.Sub(started).Round(time.Second).String()
	}

	return "in " + ended.Sub(started).Round(time.Second).String()
}

// Rollout gives the state of the rollout in the phase that runs: the batch
// that runs or waits, of batches, and the gate that waits for an admin, or
// "". A rollout that did not change sends no event.
func (l *Live) Rollout(
	state string,
	batch int,
	batches int,
	gate string,
) {
	l.RolloutAt(RolloutView{State: state, Batch: batch, Batches: batches, Gate: gate})
}

// RolloutAt is Rollout with when the batch started and ended.
func (l *Live) RolloutAt(
	r RolloutView,
) {
	p := l.current()
	if p == nil {
		return
	}
	e := Event{
		Event: EventRollout, Phase: p.name, State: termtext.Clean(r.State),
		Batch: r.Batch, Batches: r.Batches, Gate: termtext.Clean(r.Gate),
		Started: r.Started, Ended: r.Ended,
	}
	if p.rollout != nil && *p.rollout == e {
		return
	}
	p.rollout = &e
	l.send(e)
}

// End ends the phase that runs: done with no error, and else failed with
// err. The error of a command whose output says what failed is not repeated.
func (l *Live) End(
	err error,
) {
	if l == nil {
		return
	}
	switch {
	case err == nil:
		l.end(PhaseDone, "")
	case errors.Is(err, command.FailedError{}):
		l.end(PhaseFailed, "")
	default:
		l.end(PhaseFailed, termtext.Clean(err.Error()))
	}
}

// current is the phase that runs, or nil.
func (l *Live) current() *livePhase {
	if l == nil || len(l.phases) == 0 || l.phases[len(l.phases)-1].state != PhaseRunning {
		return nil
	}

	return l.phases[len(l.phases)-1]
}

// end ends the phase that runs with state and err.
func (l *Live) end(
	state string,
	err string,
) {
	p := l.current()
	if p == nil {
		return
	}
	p.state, p.err = state, err
	l.send(Event{Event: EventPhase, Phase: p.name, State: state, Error: err})
}

// send shows e in the form of l.
func (l *Live) send(
	e Event,
) {
	e.Time = l.now()
	switch l.form {
	case formJSON:
		b, _ := json.Marshal(e)
		_, _ = fmt.Fprintln(l.w, string(b))
	case formBoard:
		l.draw(e)
	default:
		_, _ = fmt.Fprintln(l.w, line(e))
	}
}

// line is e as one plain line, such as "install: 192.0.2.11 installed".
func line(
	e Event,
) string {
	var s string
	switch e.Event {
	case EventHost:
		s = e.Phase + ": " + e.Host + " " + e.State
		v := HostView{Restarts: e.Restarts, From: e.From, To: e.To, Step: e.Step, Jobs: e.Jobs}
		for _, part := range []string{v.detail(), took(e.Started, e.Ended, e.Time)} {
			if part != "" {
				s += ", " + part
			}
		}
	case EventMigration:
		s = e.Phase + ": " + e.Host + " migration " +
			MigrationView{Number: e.Number, Name: e.Migration}.label() + " " + e.State
	case EventRollout:
		s = fmt.Sprintf("%s: rollout %s, batch %d of %d", e.Phase, e.State, e.Batch, e.Batches)
		if t := took(e.Started, e.Ended, e.Time); t != "" {
			s += ", " + t
		}
		if e.Gate != "" {
			s += ", gate " + e.Gate
		}
	default:
		s = e.Phase + ": " + e.State
		if e.Hosts > 0 {
			s += ", " + plural(e.Hosts, "host")
		}
	}
	if e.Error != "" {
		s += ": " + e.Error
	}

	return s
}

// draw draws the board again in place of the last one. A terminal that is
// too small for the board gets the plain line of e, and of each event after
// it.
func (l *Live) draw(
	e Event,
) {
	width, height, err := l.size()
	lines, ok := l.frame(width, height, e.Time)
	if err != nil || !ok {
		l.form = formLines
		_, _ = fmt.Fprintln(l.w, line(e))

		return
	}
	var b strings.Builder
	if l.drawn > 0 {
		// Up to the first line of the last board, and clear it to the end.
		fmt.Fprintf(&b, "\x1b[%dA\x1b[J", l.drawn)
	}
	for _, s := range lines {
		b.WriteString(s + "\n")
	}
	l.drawn = len(lines)
	_, _ = fmt.Fprint(l.w, b.String())
}

// frame is each line of the board at the time at, and whether the board fits
// a terminal of width and height: each line of the phases and the counts fits
// the width, and the board has fewer lines than the height. The hosts that
// upgrade and the hosts that need attention are cut to the room that is
// left, with their count.
func (l *Live) frame(
	width int,
	height int,
	at time.Time,
) ([]string, bool) {
	w := l.w
	lines := []string{"", render(w, l.heading, l.title+":")}
	name, state := 0, 0
	for _, p := range l.phases {
		name, state = max(name, len(p.name)), max(state, len(p.state))
	}
	for _, p := range l.phases {
		s := "  " + render(w, NameStyle, pad(p.name, name)) + "  " +
			render(w, statusStyle(p.state), p.state)
		if d := p.detail(at); d != "" {
			s += strings.Repeat(" ", state-len(p.state)) + "  " + d
		}
		lines = append(lines, s)
	}
	if len(l.hosts) > 0 {
		lines = append(lines, "  "+l.counts())
	}
	for _, s := range lines {
		if lipgloss.Width(s) > width {
			return nil, false
		}
	}
	names := l.attending()
	up := l.upgrading()
	migs := l.migrating()
	// A section after another keeps the blank line, the heading, one line and
	// the count of its own.
	var rest int
	if len(names) > 0 {
		rest = 4
	}
	var ok bool
	if len(up) > 0 {
		reserve := rest
		if len(migs) > 0 {
			reserve += 4
		}
		if lines, ok = l.upgrades(lines, up, reserve, width, height, at); !ok {
			return nil, false
		}
	}
	if len(migs) > 0 {
		if lines, ok = l.migrationRows(lines, migs, rest, width, height); !ok {
			return nil, false
		}
	}
	if len(names) == 0 {
		return lines, len(lines) < height
	}
	// The blank line and the heading of the hosts, and one line of them.
	room := height - 1 - len(lines) - 2
	if room < 1 {
		return nil, false
	}
	lines = append(lines, "", render(w, l.attention, fmt.Sprintf("Attention (%d):", len(names))))
	shown := names
	if len(names) > room {
		shown = names[:room-1]
	}
	host, state := 0, 0
	for _, n := range shown {
		host, state = max(host, len(n)), max(state, len(l.hosts[n].state))
	}
	for _, n := range shown {
		h := l.hosts[n]
		s := "  " + render(
			w,
			NameStyle,
			pad(n, host),
		) + "  " + render(
			w,
			statusStyle(h.state),
			h.state,
		)
		if h.err != "" {
			s += strings.Repeat(" ", state-len(h.state)) + "  "
			s += cut(h.err, width-lipgloss.Width(s))
		}
		if lipgloss.Width(s) > width {
			return nil, false
		}
		lines = append(lines, s)
	}
	if len(shown) < len(names) {
		lines = append(lines, "  "+Mute(w, fmt.Sprintf("and %d more", len(names)-len(shown))))
	}

	return lines, true
}

// upgrades is lines with the section of the hosts of up, which upgrade,
// each with its upgrade and its time at at, cut to the room that the height
// leaves after reserve lines of the sections after it. It is false when the
// section does not fit.
func (l *Live) upgrades(
	lines []string,
	up []string,
	reserve int,
	width int,
	height int,
	at time.Time,
) ([]string, bool) {
	room := height - 1 - len(lines) - 2 - reserve
	if room < 1 {
		return nil, false
	}
	lines = append(lines, "", render(l.w, l.heading, fmt.Sprintf("Upgrading (%d):", len(up))))
	shown := up
	if len(up) > room {
		shown = up[:room-1]
	}
	host := 0
	for _, n := range shown {
		host = max(host, len(n))
	}
	for _, n := range shown {
		h := l.hosts[n]
		d := h.detail
		if t := took(h.started, h.ended, at); t != "" {
			d += ", " + t
		}
		s := "  " + render(l.w, NameStyle, pad(n, host)) + "  "
		if lipgloss.Width(s) > width {
			return nil, false
		}
		lines = append(lines, s+cut(d, width-lipgloss.Width(s)))
	}
	if len(shown) < len(up) {
		lines = append(lines, "  "+Mute(l.w, fmt.Sprintf("and %d more", len(up)-len(shown))))
	}

	return lines, true
}

// hostMigration is a migration of a host, as a line of the board shows it.
type hostMigration struct {
	host string
	m    MigrationView
}

// migrating is each migration of each host that runs or needs attention, in
// the order of the first event of the host and of the migration.
func (l *Live) migrating() []hostMigration {
	var out []hostMigration
	for _, n := range l.order {
		if s := l.hosts[n].state; s == PhaseRunning || slices.Contains(attentionStates, s) {
			for _, m := range l.migrations[n] {
				out = append(out, hostMigration{host: n, m: m})
			}
		}
	}

	return out
}

// migrationRows is lines with the section of the migrations of migs: each
// with its host, its state and why it did not run, cut to the width and to
// the room that the height leaves after reserve lines of the section after
// it. It is false when the section does not fit.
func (l *Live) migrationRows(
	lines []string,
	migs []hostMigration,
	reserve int,
	width int,
	height int,
) ([]string, bool) {
	room := height - 1 - len(lines) - 2 - reserve
	if room < 1 {
		return nil, false
	}
	lines = append(lines, "", render(l.w, l.heading, fmt.Sprintf("Migrations (%d):", len(migs))))
	shown := migs
	if len(migs) > room {
		shown = migs[:room-1]
	}
	host, name, state := 0, 0, 0
	for _, r := range shown {
		host, name = max(host, len(r.host)), max(name, len(r.m.label()))
		state = max(state, len(r.m.State))
	}
	for _, r := range shown {
		s := "  " + render(l.w, NameStyle, pad(r.host, host)) + "  " + pad(r.m.label(), name) +
			"  " + render(l.w, statusStyle(r.m.State), r.m.State)
		if r.m.Reason != "" {
			s += strings.Repeat(" ", state-len(r.m.State)) + "  "
			s += cut(r.m.Reason, width-lipgloss.Width(s))
		}
		if lipgloss.Width(s) > width {
			return nil, false
		}
		lines = append(lines, s)
	}
	if len(shown) < len(migs) {
		lines = append(lines, "  "+Mute(l.w, fmt.Sprintf("and %d more", len(migs)-len(shown))))
	}

	return lines, true
}

// upgrading is each host that runs and has an upgrade to show, in the order
// of its first event.
func (l *Live) upgrading() []string {
	var names []string
	for _, n := range l.order {
		if h := l.hosts[n]; h.state == PhaseRunning && h.detail != "" {
			names = append(names, n)
		}
	}

	return names
}

// detail is what the board shows after the state of p at the time at: its
// error, the rollout with the time of its batch, or the count of its hosts
// that have an end.
func (p *livePhase) detail(
	at time.Time,
) string {
	switch {
	case p.err != "":
		return p.err
	case p.rollout != nil:
		r := p.rollout
		s := fmt.Sprintf("batch %d of %d, %s", r.Batch, r.Batches, r.State)
		if r.Gate != "" {
			s = fmt.Sprintf("batch %d of %d, waiting for the approval of gate %s",
				r.Batch, r.Batches, r.Gate)
		}
		if t := took(r.Started, r.Ended, at); t != "" {
			s += ", " + t
		}

		return s
	case p.hosts > 0:
		ended := 0
		for _, h := range p.last {
			if !slices.Contains(unended, h.state) {
				ended++
			}
		}

		return fmt.Sprintf("%d of %s", ended, plural(p.hosts, "host"))
	}

	return ""
}

// counts is the count of the hosts in each state, such as "1000 hosts: 412
// done, 3 failed". The count of all is the most hosts of a phase, or of the
// hosts with an event.
func (l *Live) counts() string {
	total := len(l.hosts)
	for _, p := range l.phases {
		total = max(total, p.hosts)
	}
	by := map[string]int{}
	for _, h := range l.hosts {
		by[h.state]++
	}
	parts := make([]string, 0, len(l.states))
	for _, s := range l.states {
		if by[s] > 0 {
			parts = append(parts, render(l.w, statusStyle(s), fmt.Sprintf("%d %s", by[s], s)))
		}
	}

	return plural(total, "host") + ": " + strings.Join(parts, ", ")
}

// attending is the name of each host whose state needs attention, in name
// order.
func (l *Live) attending() []string {
	var names []string
	for n, h := range l.hosts {
		if slices.Contains(attentionStates, h.state) {
			names = append(names, n)
		}
	}
	slices.Sort(names)

	return names
}

// plural is n and noun, with an s for a count that is not 1.
func plural(
	n int,
	noun string,
) string {
	if n == 1 {
		return "1 " + noun
	}

	return fmt.Sprintf("%d %ss", n, noun)
}

// pad is s with spaces after it to n columns.
func pad(
	s string,
	n int,
) string {
	return s + strings.Repeat(" ", max(0, n-len(s)))
}

// cut is s in n columns at most, with an ellipsis at the end of a cut.
func cut(
	s string,
	n int,
) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n < 1 {
		return ""
	}

	return string(r[:n-1]) + "…"
}

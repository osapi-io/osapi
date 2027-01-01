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

package cli_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
)

type LivePublicTestSuite struct {
	suite.Suite
}

func (suite *LivePublicTestSuite) TearDownSubTest() {
	cli.ResetTerminal()
}

// clock is a clock that starts at 09:00 UTC on 30 December 2026 and moves
// one second at each read, so the times of the events are the same each run.
func clock() func() time.Time {
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

	return func() time.Time {
		at = at.Add(time.Second)

		return at
	}
}

// rollout is the events of osapi cluster apply with a rollout of three
// hosts: the host of NATS and the controller updates over SSH, which
// restarts them at once, and the reconciler upgrades the two hosts of the
// plan in their batch. One goes through each step of its upgrade, runs one
// migration, fails in the next, and fails; one is held, and the rollout waits
// at the gate of its second batch.
func rollout(
	l *cli.Live,
) {
	batch := time.Date(2026, 12, 30, 9, 0, 10, 0, time.UTC)
	up := cli.HostView{State: "running", From: "0.2.0", To: "0.3.0", Started: batch}
	step := func(step string, jobs *int) cli.HostView {
		v := up
		v.Step, v.Jobs = step, jobs

		return v
	}
	failed := up
	failed.State, failed.Reason = "failed", "install update exited 1: the unit did not start"
	failed.Ended = batch.Add(90 * time.Second)
	hosts := []string{"192.0.2.10", "192.0.2.11", "192.0.2.12"}
	moved := cli.MigrationView{Number: 5, Name: "move-audit-log", State: "ran"}
	pending := func(m cli.MigrationView) cli.MigrationView {
		m.State, m.Reason = "pending", "the install did not run it yet"

		return m
	}
	store := cli.MigrationView{Number: 6, Name: "move-store", State: "failed"}
	store.Reason = "the files of /var/lib/osapi/store differ"
	l.Start("check", 0)
	l.Start("connect", 3)
	for _, h := range hosts {
		l.Host(h, "connected", "")
	}
	l.Start("install", 3)
	l.HostAt(hosts[0], cli.HostView{State: "running", Restarts: "nats,controller"})
	l.Migration(hosts[0], moved)
	l.Host(hosts[0], "updated", "")
	l.Host(hosts[1], "planned", "")
	l.Host(hosts[2], "planned", "")
	l.Start("spec", 0)
	l.Start("wait", 3)
	l.RolloutAt(cli.RolloutView{State: "running", Batch: 1, Batches: 3, Started: batch})
	for _, h := range hosts {
		l.Host(h, "waiting", "")
	}
	// The same state again sends no event.
	l.Host(hosts[0], "waiting", "")
	l.Host(hosts[0], "done", "")
	l.HostAt(hosts[1], step("quiet", new(2)))
	l.Migration(hosts[1], pending(moved))
	l.Migration(hosts[1], pending(store))
	// The same migration again sends no event.
	l.Migration(hosts[1], pending(store))
	l.HostAt(hosts[1], step("sent", nil))
	l.Migration(hosts[1], moved)
	l.HostAt(hosts[1], step("restart", nil))
	l.HostAt(hosts[1], failed)
	l.Migration(hosts[1], store)
	l.Host(
		hosts[2],
		"held",
		"the registry had no admitted agent for it one minute after its batch started",
	)
	l.Rollout("waiting", 2, 3, "7-2")
	l.Rollout("waiting", 2, 3, "7-2")
	l.End(nil)
}

// upgrading is a wait of 8 hosts of a batch, of which 6 upgrade and 2
// failed.
func upgrading(
	l *cli.Live,
) {
	started := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	l.Start("wait", 8)
	for i := range 8 {
		h := fmt.Sprintf("192.0.2.%d", 30+i)
		if i < 6 {
			l.HostAt(h, cli.HostView{
				State: "running", From: "0.2.0", To: "0.3.0", Step: "sent", Started: started,
			})
		} else {
			l.Host(h, "failed", "boom")
		}
	}
	l.End(command.Fail())
}

// migrating is a wait of a host that upgrades with 6 migrations, and of one
// whose migration failed.
func migrating(
	l *cli.Live,
) {
	l.Start("wait", 2)
	l.HostAt("192.0.2.40", cli.HostView{State: "running", To: "0.3.0", Step: "sent"})
	for i := range 6 {
		l.Migration("192.0.2.40", cli.MigrationView{
			Number: i + 1, Name: fmt.Sprintf("move-%d", i+1), State: "pending",
		})
	}
	failed(l)
	l.End(command.Fail())
}

// failed is a host whose migration failed.
func failed(
	l *cli.Live,
) {
	l.Host("192.0.2.41", "failed", "install update exited 1")
	l.Migration("192.0.2.41", cli.MigrationView{
		Number: 1, Name: "move-1", State: "failed", Reason: "the files differ",
	})
}

// many is a wait of 12 hosts, of which 8 are late.
func many(
	l *cli.Live,
) {
	l.Start("wait", 12)
	for i := range 12 {
		h := fmt.Sprintf("192.0.2.%d", 20+i)
		if i < 8 {
			l.Host(h, "late", "the registry has no admitted agent for it")
		} else {
			l.Host(h, "done", "")
		}
	}
	l.End(command.Fail())
}

func (suite *LivePublicTestSuite) TestLive() {
	tests := []struct {
		name   string
		form   string
		width  int
		height int
		events func(*cli.Live)
	}{
		{
			name: "the board of a rollout", form: "board", width: 100, height: 40,
			events: rollout,
		},
		{
			name: "the plain lines of a rollout", form: "lines",
			events: rollout,
		},
		{
			name: "the json events of a rollout", form: "json",
			events: rollout,
		},
		{
			name: "a board on a narrow terminal", form: "board", width: 30, height: 40,
			events: rollout,
		},
		{
			name: "a board on a short terminal", form: "board", width: 100, height: 12,
			events: many,
		},
		{
			name:   "a board on a terminal too short for one host",
			form:   "board",
			width:  100,
			height: 6,
			events: many,
		},
		{
			name: "a board with more upgrading hosts than its room", form: "board", width: 100,
			height: 15, events: upgrading,
		},
		{
			name: "a board on a terminal too short for the upgrading hosts", form: "board",
			width: 100, height: 9, events: upgrading,
		},
		{
			name: "a board with more migrations than its room", form: "board", width: 100,
			height: 17, events: migrating,
		},
		{
			name: "a board on a terminal too short for the migrations", form: "board",
			width: 100, height: 10, events: func(l *cli.Live) {
				l.Start("wait", 1)
				failed(l)
				l.End(command.Fail())
			},
		},
		{
			name:   "a migration whose name is too wide for the board",
			form:   "board",
			width:  40,
			height: 40,
			events: func(l *cli.Live) {
				l.Start("wait", 1)
				l.HostAt("192.0.2.11", cli.HostView{State: "running", Step: "sent"})
				l.Migration("192.0.2.11", cli.MigrationView{
					Number: 1, Name: "a-migration-with-a-long-name-of-its-own", State: "pending",
				})
				l.End(nil)
			},
		},
		{
			name:   "an upgrading host whose name is too wide for the board",
			form:   "board",
			width:  40,
			height: 40,
			events: func(l *cli.Live) {
				l.Start("wait", 1)
				l.HostAt("a-host-with-a-long-name.fleet.example.com", cli.HostView{
					State: "running", Step: "restart",
				})
				l.End(nil)
			},
		},
		{
			name:   "a long reason is cut to the width of the terminal",
			form:   "board",
			width:  60,
			height: 40,
			events: func(l *cli.Live) {
				l.Start("wait", 1)
				l.Host(
					"192.0.2.11",
					"failed",
					"install update exited 1: the unit osapi-agent.service did not start",
				)
				l.End(command.Fail())
			},
		},
		{
			name:   "a host whose name is too wide for the board",
			form:   "board",
			width:  40,
			height: 40,
			events: func(l *cli.Live) {
				l.Start("wait", 1)
				l.Host("a-host-with-a-long-name.fleet.example.com", "failed", "boom")
				l.End(command.Fail())
			},
		},
		{
			name: "a phase that failed", form: "board", width: 100, height: 40,
			events: func(l *cli.Live) {
				l.Start("check", 0)
				l.Start("connect", 2)
				l.Host("192.0.2.10", "connected", "")
				l.End(errors.New("dial 192.0.2.11: connection refused"))
			},
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			got := cli.Capture(func() {
				tt.events(
					cli.ExportNewLive(
						os.Stdout,
						"Cluster apply",
						tt.form,
						tt.width,
						tt.height,
						clock(),
					),
				)
			})
			path := filepath.Join("testdata", "golden", "live", filepath.Clean(tt.name)+".ansi")

			if *update {
				suite.Require().NoError(os.MkdirAll(filepath.Dir(path), 0o755))
				suite.Require().NoError(os.WriteFile(path, []byte(got), 0o644))

				return
			}

			want, err := os.ReadFile(path)
			suite.Require().NoError(err)
			suite.Equal(string(want), got)
		})
	}
}

func (suite *LivePublicTestSuite) TestNewLive() {
	// send sends a phase, a host, a migration and a rollout to l.
	send := func(l *cli.Live) {
		l.Migration("192.0.2.10", cli.MigrationView{Number: 5, Name: "move-audit-log"})
		l.Start("check", 0)
		l.Host("192.0.2.10", "connected", "")
		l.Migration("192.0.2.10", cli.MigrationView{
			Number: 5, Name: "move-audit-log", State: "ran",
		})
		l.Rollout("running", 1, 1, "")
		l.End(nil)
	}
	// onFile is what send prints to a live view on a file, which lipgloss
	// renders with the color of the environment.
	onFile := func(send func(l *cli.Live)) string {
		f, err := os.CreateTemp(suite.T().TempDir(), "live")
		suite.Require().NoError(err)
		send(cli.NewLive(f, "Cluster apply", false))
		suite.Require().NoError(f.Close())
		got, err := os.ReadFile(f.Name())
		suite.Require().NoError(err)

		return string(got)
	}
	tests := []struct {
		name string
		// run makes a live view, sends to it, and is what it printed.
		run  func() string
		want string
	}{
		{
			name: "json prints each event as one object on its own line",
			run: func() string {
				var b bytes.Buffer
				send(cli.NewLive(&b, "Cluster apply", true))

				return b.String()
			},
			want: `"event":"phase","time":`,
		},
		{
			name: "a writer that is not a terminal gets the plain lines",
			run: func() string {
				var b bytes.Buffer
				send(cli.NewLive(&b, "Cluster apply", false))

				return b.String()
			},
			want: "check: running\ncheck: 192.0.2.10 connected\n",
		},
		{
			name: "a terminal with color gets the board, which it draws again in place",
			run: func() string {
				cli.SetTerminal(80, 24)

				return cli.Capture(func() { send(cli.NewLive(os.Stdout, "Cluster apply", false)) })
			},
			want: "\x1b[3A\x1b[J\n",
		},
		{
			name: "a terminal that CLICOLOR_FORCE gives color gets the board",
			run: func() string {
				suite.T().Setenv("CLICOLOR_FORCE", "1")
				cli.SetTerminal(80, 24)

				return onFile(send)
			},
			want: "\x1b[3A\x1b[J\n",
		},
		{
			name: "a terminal with NO_COLOR gets the plain lines, as a screen reader needs",
			run: func() string {
				suite.T().Setenv("CLICOLOR_FORCE", "1")
				suite.T().Setenv("NO_COLOR", "1")
				cli.SetTerminal(80, 24)

				return onFile(send)
			},
			want: "check: running\ncheck: 192.0.2.10 connected\n",
		},
		{
			name: "a control character of the controller shows as its escape",
			run: func() string {
				var b bytes.Buffer
				l := cli.NewLive(&b, "Cluster apply", false)
				l.Start("wait", 1)
				l.Host("192.0.2.10\x1b[2J", "done\x1b[2J", "late\x1b[2J")
				l.Rollout("running\x1b[2J", 1, 1, "7-1\x1b[2J")

				return b.String()
			},
			want: "wait: 192.0.2.10\\x1b[2J done\\x1b[2J: late\\x1b[2J\n" +
				"wait: rollout running\\x1b[2J, batch 1 of 1, gate 7-1\\x1b[2J\n",
		},
		{
			name: "a nil view shows nothing",
			run: func() string {
				var l *cli.Live
				send(l)

				return ""
			},
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.Contains(tt.run(), tt.want)
		})
	}
}

func TestLivePublicTestSuite(t *testing.T) {
	suite.Run(t, new(LivePublicTestSuite))
}

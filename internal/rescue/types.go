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

// Package rescue keeps a change that can cut the host off from osapi as
// pending: a snapshot of what the change replaces, and a systemd timer that
// puts the snapshot back when the controller does not confirm the change in
// time. The design is in specs, components/osapi/pending-changes.md.
package rescue

import (
	"context"
	"time"
)

// Dir is where each pending change keeps its snapshot, one directory for
// each job.
const Dir = "/var/lib/osapi/agent/pending"

// DefaultDelay is how long a change stays pending before the rescue rolls it
// back, when the agent's config does not set agent.pending.rescue_after.
const DefaultDelay = 90 * time.Second

// File is one file that a change touches.
type File struct {
	// Path is the file.
	Path string `json:"path"`
	// Existed is whether the file was there before the change, which the
	// list of pending changes shows. The rescue does not read it: it puts
	// back the copy that its unit kept.
	Existed bool `json:"existed"`
}

// Change is a pending change, as its change.json holds it.
type Change struct {
	// JobID is the job that made the change.
	JobID string `json:"job_id"`
	// Hostname is the host the change is on.
	Hostname string `json:"hostname"`
	// Behavior is the behavior that made the change. It decides the command
	// that the rescue runs after it puts the files back.
	Behavior string `json:"behavior"`
	// Requester is the behavior whose method made the change, such as dns.
	// The confirm, which runs outside that method, names it to the broker
	// when it stops the rescue unit.
	Requester string `json:"requester,omitempty"`
	// Summary tells what the change does, such as update /etc/netplan/osapi-dns.yaml.
	Summary string `json:"summary"`
	// Started is when the change was made.
	Started time.Time `json:"started"`
	// RescueAt is when the rescue rolls the change back.
	RescueAt time.Time `json:"rescue_at"`
	// Files is each file that the change touches.
	Files []File `json:"files"`
}

// Outcome is what the rescue did, as its rolled-back.json holds it.
type Outcome struct {
	// At is when the rescue ran.
	At time.Time `json:"at"`
	// Reason is why the change was rolled back.
	Reason string `json:"reason"`
	// Errors is each step of the rescue that failed. The rescue does each
	// step that it can.
	Errors []string `json:"errors,omitempty"`
}

// Follower is a job that repeated the change of a pending job, so it waits
// for that job: it is completed when the controller confirms the change, and
// failed when the rescue rolls it back.
type Follower struct {
	// Job is the job that repeated the change.
	Job string
	// Result is what the repeat returned.
	Result []byte
}

// RolledBack is a change that the rescue rolled back, and what it did.
type RolledBack struct {
	Change    Change
	Outcome   Outcome
	Followers []Follower
}

// Checkpoints makes, rolls back and destroys the checkpoints of
// NetworkManager. networkmanager.Checkpoints is one.
type Checkpoints interface {
	// Create makes a checkpoint of the device of each interface, which
	// rolls back after timeout, and gives its path: "" when NetworkManager
	// has a device of no interface.
	Create(ctx context.Context, ifaces []string, timeout time.Duration) (string, error)
	// Rollback rolls the devices of the checkpoint back. A checkpoint that
	// NetworkManager does not have is networkmanager.ErrNoCheckpoint.
	Rollback(ctx context.Context, checkpoint string) error
	// Destroy destroys the checkpoint, so that it does not roll back.
	Destroy(ctx context.Context, checkpoint string) error
}

// Escalator runs a privileged step of a behavior through the root broker.
// privileged.Client is one.
type Escalator interface {
	Escalate(ctx context.Context, behavior string, step string, in any) ([]byte, error)
}

// CheckpointInput is the input of the step that destroys the checkpoint of
// a confirmed change: the job, whose rescue directory has the checkpoint.
type CheckpointInput struct {
	Job string `json:"job"`
}

// CheckpointResult is the output of that step.
type CheckpointResult struct {
	// Destroyed is false when the job had no checkpoint.
	Destroyed bool `json:"destroyed"`
}

// Runner runs a command as root. host.Exec is one, and the
// rescue gives the command's own runner.
type Runner interface {
	RunPrivilegedCmd(
		ctx context.Context,
		name string,
		args []string,
	) (string, error)
}

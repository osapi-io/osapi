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

package managedfile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// marshalJSON is a package-level variable for testing the marshal error path.
var marshalJSON = json.Marshal

// debian keeps managed files on the host's filesystem and their records in
// the file state store, keyed by the machine ID of the host and the path.
type debian struct {
	fs     avfs.VFS
	state  behavior.FileState
	bucket string
	exec   behavior.Exec
	// machineID is the host's machine ID, which keys each record. A rename
	// does not change it.
	machineID func() string
	// h is the host whose Escalator runs the steps of owner, the behavior
	// that writes through this provider. With no Escalator, the steps run
	// in the agent.
	h     behavior.Host
	owner string
	// now is the host's clock, which the times of a record read, so that an
	// example has one answer.
	now func() time.Time
}

// NewDebian is the provider for a filesystem and a file state store. The
// hand-written domains that write managed files build one with it.
func NewDebian(
	fs avfs.VFS,
	state behavior.FileState,
	bucket string,
	exec behavior.Exec,
	machineID func() string,
) Provider {
	return &debian{
		fs: fs, state: state, bucket: bucket, exec: exec, machineID: machineID,
		owner: Name, now: time.Now,
	}
}

// newDebian is the provider on Debian and its family. It needs the file state
// store, and declines a host without one.
func newDebian(
	h behavior.Host,
) (Provider, error) {
	if h.FileState == nil {
		return nil, behavior.ErrUnsupported
	}

	d := NewDebian(h.FS, h.FileState, h.FileStateBucket, h.Exec, h.ID).(*debian)
	d.h, d.now = h, h.Time

	return d, nil
}

// Write makes f.Path hold f.Content with its mode and ownership, and records
// it. Whether it changes anything is decided by the file on disk rather than
// by the record, so a file edited by hand is rewritten instead of reported
// unchanged.
//
// A path that osapi does not manage, with no record or an undeployed one,
// gets its record before the file, marked Unapplied, and the record is
// marked deployed after the file. A write that stops between the two, or
// whose last record fails, thus leaves a record that the behaviors accept
// as their own, and that the next write finishes. A write of the file that
// fails puts the earlier record back, so a file that the write did not
// change is not recorded.
func (d *debian) Write(
	ctx context.Context,
	f File,
) (bool, error) {
	// No mode keeps the mode of a file that is there: 0644 could give more
	// access than somebody set. Only a new file gets 0644.
	mode := f.Mode
	if mode == 0 {
		mode = 0o644
		if info, err := d.fs.Stat(f.Path); err == nil {
			mode = info.Mode().Perm()
		}
	}

	state := State{
		ObjectName:  f.Object,
		ContentType: f.ContentType,
		Path:        f.Path,
		Mode:        fmt.Sprintf("%04o", mode.Perm()),
		Owner:       f.Owner,
		Group:       f.Group,
		DeployedAt:  d.now().UTC().Format(time.RFC3339),
		Metadata:    f.Metadata,
	}
	switch {
	case f.Staged != nil && f.Secret:
		return false, ErrSecretStaged
	case f.Staged != nil:
		state.SHA256 = f.Staged.SHA256
		state.ObjectSHA256 = f.ObjectSHA256
	case !f.Secret:
		state.SHA256 = Checksum(f.Content)
		state.ObjectSHA256 = f.ObjectSHA256
	}
	entry, err := d.record(ctx, f.Path)
	if err != nil {
		return false, err
	}
	prev := decode(entry)
	j := rescue.FromContext(ctx)
	pending := j != nil && j.Began()
	first := !pending && prev.unmanaged()
	before := prev.raw
	if first && before == nil {
		// A write of the file that fails leaves the path with an
		// undeployed record, which no behavior accepts as its own.
		if before, err = marshalJSON(
			State{Path: f.Path, UndeployedAt: state.DeployedAt},
		); err != nil {
			return false, fmt.Errorf("marshal state: %w", err)
		}
	}
	if first {
		if err := d.put(ctx, unapplied(state)); err != nil {
			return false, err
		}
	}

	changed, err := d.change(ctx, f, behavior.FileMode(mode.Perm()))
	if err != nil {
		if first {
			err = d.restore(ctx, f.Path, before, err)
		}

		return false, err
	}
	if !changed && !first && !prev.stale(f) {
		return false, nil
	}

	if pending {
		state = pendingWrite(state, prev, j)
	}
	if err := d.put(ctx, state); err != nil {
		return false, err
	}

	return true, nil
}

// ErrSecretStaged is the error of a secret in a staged file: a secret stays
// inline, so its SHA-256 is never in the audit entry of a copy.
var ErrSecretStaged = errors.New("a secret is never staged: its content goes inline")

// change writes the file of f with mode through the write step, or copies
// its staged file through the copy step. The copy is the span file.copy,
// with the path, the size, the SHA-256 and whether it changed the file.
func (d *debian) change(
	ctx context.Context,
	f File,
	mode behavior.FileMode,
) (bool, error) {
	if f.Staged == nil {
		return d.step(ctx, "write", WriteInput{
			Path: f.Path, Content: f.Content, Mode: mode, Owner: f.Owner, Group: f.Group,
		})
	}
	ctx, span := otel.Tracer("osapi-managedfile").Start(ctx, "file.copy",
		trace.WithAttributes(
			attribute.String("file.path", f.Path),
			attribute.Int64("file.size", f.Staged.Size),
			attribute.String("file.sha256", f.Staged.SHA256),
		))
	defer span.End()
	changed, err := d.step(ctx, "copy", CopyInput{
		Path: f.Path, Name: f.Staged.Name, Size: f.Staged.Size, SHA256: f.Staged.SHA256,
		Mode: mode, Owner: f.Owner, Group: f.Group, FreeDisk: settings().FreeDisk,
	})
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}
	span.SetAttributes(attribute.Bool("file.changed", changed))

	return changed, err
}

// put writes state as the record of its path.
func (d *debian) put(
	ctx context.Context,
	state State,
) error {
	data, err := marshalJSON(state)
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	if _, err := d.state.KVPut(
		ctx,
		d.bucket,
		StateKey(d.machineID(), state.Path),
		data,
	); err != nil {
		return fmt.Errorf("update state: %w", err)
	}

	return nil
}

// restore puts back before as the record of path, after a write of the file
// that failed with cause. The answer is cause, and a record that could not
// be put back.
func (d *debian) restore(
	ctx context.Context,
	path string,
	before []byte,
	cause error,
) error {
	if _, err := d.state.KVPut(ctx, d.bucket, StateKey(d.machineID(), path), before); err != nil {
		return errors.Join(cause, fmt.Errorf("put back the record of %s: %w", path, err))
	}

	return cause
}

// unapplied is state with Unapplied in its metadata.
func unapplied(
	state State,
) State {
	metadata := maps.Clone(state.Metadata)
	if metadata == nil {
		metadata = map[string]string{}
	}
	metadata[Unapplied] = "true"
	state.Metadata = metadata

	return state
}

// prior is the record of a path before a write: raw is nil when the path
// has none, and state is the record when it can be read.
type prior struct {
	raw      []byte
	state    State
	readable bool
}

// decode is the prior record that entry holds; entry is nil for none.
func decode(
	entry jetstream.KeyValueEntry,
) prior {
	if entry == nil {
		return prior{}
	}
	p := prior{raw: entry.Value()}
	p.readable = json.Unmarshal(p.raw, &p.state) == nil

	return p
}

// unmanaged reports whether p is no record, or an undeployed one. A record
// that cannot be read is managed: Read reports it, and a write does not
// replace it.
func (p prior) unmanaged() bool {
	return p.raw == nil || (p.readable && p.state.UndeployedAt != "")
}

// stale reports whether osapi deployed the path with a record, p, that does
// not describe f: other metadata, such as a schedule whose calendar
// changed and whose file did not, or another object, such as a template
// whose object changed and renders the same file. The write then changes
// the record, so that a read gives the new metadata and the stale check the
// new object. A path with no record, an undeployed one or one that cannot
// be read is not stale; Read reports a record that cannot be read.
func (p prior) stale(
	f File,
) bool {
	if !p.readable || p.state.UndeployedAt != "" {
		return false
	}
	objectSHA := f.ObjectSHA256
	if f.Secret {
		objectSHA = ""
	}

	return !maps.Equal(p.state.Metadata, f.Metadata) ||
		p.state.ObjectName != f.Object || p.state.ContentType != f.ContentType ||
		p.state.ObjectSHA256 != objectSHA
}

// record is the stored entry of path, or nil when the store has no record of
// it. Any other failure of the store is an error.
func (d *debian) record(
	ctx context.Context,
	path string,
) (jetstream.KeyValueEntry, error) {
	entry, err := d.state.KVGet(ctx, d.bucket, StateKey(d.machineID(), path))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}

	return entry, nil
}

// Remove deletes path when its record says osapi manages it. A file osapi
// has no record of, or has already stopped managing, is left alone. A record
// that cannot be read, or a store that cannot be read, is an error: the file
// may be managed, and a success would leave it in place.
func (d *debian) Remove(
	ctx context.Context,
	path string,
) (bool, error) {
	key := StateKey(d.machineID(), path)
	entry, err := d.record(ctx, path)
	if err != nil {
		return false, err
	}
	if entry == nil {
		return false, nil
	}

	var state State
	if err := json.Unmarshal(entry.Value(), &state); err != nil {
		return false, fmt.Errorf("%s: %w", path, ErrUnreadable)
	}
	if state.UndeployedAt != "" {
		return false, nil
	}

	changed, err := d.step(ctx, "remove", RemoveInput{Path: path})
	if err != nil {
		return false, err
	}

	if j := rescue.FromContext(ctx); j != nil && j.Began() {
		state.Pending = &PendingState{
			Removal: true, JobID: j.ID, RescueAt: j.RescueAt().Format(time.RFC3339),
		}
	} else {
		state.UndeployedAt = d.now().UTC().Format(time.RFC3339)
	}
	data, err := marshalJSON(state)
	if err != nil {
		return false, fmt.Errorf("marshal state: %w", err)
	}
	if _, err := d.state.KVPut(ctx, d.bucket, key, data); err != nil {
		return false, fmt.Errorf("update state: %w", err)
	}

	return changed, nil
}

// Read is the record of path.
func (d *debian) Read(
	ctx context.Context,
	path string,
) (Record, error) {
	entry, err := d.record(ctx, path)
	if err != nil {
		return Record{}, err
	}
	if entry == nil {
		return Record{}, fmt.Errorf("%s: %w", path, ErrNotManaged)
	}

	var state State
	if err := json.Unmarshal(entry.Value(), &state); err != nil {
		return Record{}, fmt.Errorf("%s: %w", path, ErrUnreadable)
	}

	r := Record{
		Path:         path,
		SHA256:       state.SHA256,
		Metadata:     state.Metadata,
		Undeployed:   state.UndeployedAt != "",
		ObjectSHA256: state.ObjectSHA256,
		Mode:         state.Mode,
		Owner:        state.Owner,
		Group:        state.Group,
	}
	if p := state.Pending; p != nil {
		r.PendingJob = p.JobID
		r.PendingSHA256 = p.SHA256
		r.PendingRemoval = p.Removal
		r.PendingRescueAt = p.RescueAt
	}

	return r, nil
}

// Exists is whether anything is at path, as the agent sees it. A path that
// the agent cannot look at is an error, not a path with nothing at it.
func (d *debian) Exists(
	_ context.Context,
	path string,
) (bool, error) {
	_, err := d.fs.Lstat(path)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	}

	return false, fmt.Errorf("stat %s: %w", path, err)
}

// pendingWrite is the record of a write in a pending change: the managed
// version stays as the record had it, and next holds the new content as
// pending. A file with no record is not managed until the controller
// confirms it.
func pendingWrite(
	next State,
	p prior,
	j *rescue.Job,
) State {
	ps := &PendingState{
		SHA256:   next.SHA256,
		Metadata: next.Metadata,
		JobID:    j.ID,
		RescueAt: j.RescueAt().Format(time.RFC3339),
	}
	if !p.readable {
		next.SHA256 = ""
		next.ObjectSHA256 = ""
		next.Metadata = nil
		next.UndeployedAt = next.DeployedAt
		next.Pending = ps

		return next
	}
	prev := p.state
	prev.Pending = ps

	return prev
}

// Checksum is the SHA-256 of data, in hex: the checksum that a Record keeps
// of the content that osapi wrote.
func Checksum(
	data []byte,
) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

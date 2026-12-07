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
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/provider"
	"github.com/osapi-io/osapi/internal/rescue"
)

// marshalJSON is a package-level variable for testing the marshal error path.
var marshalJSON = json.Marshal

// debian keeps managed files on the host's filesystem and their records in
// the file state store, keyed by host and path.
type debian struct {
	fs       avfs.VFS
	state    provider.FileState
	bucket   string
	exec     host.Exec
	hostname string
	// h is the host whose Escalator runs the steps of owner, the behavior
	// that writes through this provider. With no Escalator, the steps run
	// in the agent.
	h     host.Host
	owner string
}

// NewDebian is the provider for a filesystem and a file state store. The
// hand-written domains that write managed files build one with it.
func NewDebian(
	fs avfs.VFS,
	state provider.FileState,
	bucket string,
	exec host.Exec,
	hostname string,
) Provider {
	return &debian{
		fs: fs, state: state, bucket: bucket, exec: exec, hostname: hostname,
		owner: Name,
	}
}

// newDebian is the provider on Debian and its family. It needs the file state
// store, and declines a host without one.
func newDebian(
	h host.Host,
) (Provider, error) {
	if h.FileState == nil {
		return nil, behavior.ErrUnsupported
	}

	d := NewDebian(h.FS, h.FileState, h.FileStateBucket, h.Exec, h.Hostname).(*debian)
	d.h = h

	return d, nil
}

// Write makes f.Path hold f.Content with its mode and ownership. Whether it
// changes anything is decided by the file on disk rather than by the record,
// so a file edited by hand is rewritten instead of reported unchanged.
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

	changed, err := d.step(ctx, "write", WriteInput{
		Path: f.Path, Content: f.Content, Mode: behavior.FileMode(mode.Perm()),
		Owner: f.Owner, Group: f.Group,
	})
	if err != nil {
		return false, err
	}
	if !changed {
		stale, err := d.stale(ctx, f)
		if err != nil {
			return false, err
		}
		if !stale {
			return false, nil
		}
	}

	state := State{
		ObjectName:  f.Object,
		ContentType: f.ContentType,
		Path:        f.Path,
		Mode:        fmt.Sprintf("%04o", mode.Perm()),
		Owner:       f.Owner,
		Group:       f.Group,
		DeployedAt:  time.Now().UTC().Format(time.RFC3339),
		Metadata:    f.Metadata,
	}
	if !f.Secret {
		state.SHA256 = checksum(f.Content)
		state.ObjectSHA256 = f.ObjectSHA256
	}
	if j := rescue.FromContext(ctx); j != nil && j.Began() {
		if state, err = d.pendingWrite(ctx, state, j); err != nil {
			return false, err
		}
	}
	data, err := marshalJSON(state)
	if err != nil {
		return false, fmt.Errorf("marshal state: %w", err)
	}
	if _, err := d.state.KVPut(ctx, d.bucket, StateKey(d.hostname, f.Path), data); err != nil {
		return false, fmt.Errorf("update state: %w", err)
	}

	return true, nil
}

// stale reports whether osapi deployed f.Path with a record that does not
// describe f: other metadata, such as a cron entry whose schedule changed and
// whose file did not, or another object, such as a template whose object
// changed and renders the same file. The write then changes the record, so
// that a read gives the new metadata and the stale check the new object. A
// path that has no record, or an undeployed one, is not stale: a file with
// the content that osapi did not deploy stays as it is. A record that
// cannot be read is not stale either; Read reports it. A failed read of the
// store is an error, so that a store outage does not pass for no record.
func (d *debian) stale(
	ctx context.Context,
	f File,
) (bool, error) {
	entry, err := d.record(ctx, f.Path)
	if err != nil || entry == nil {
		return false, err
	}
	var state State
	if err := json.Unmarshal(entry.Value(), &state); err != nil {
		return false, nil
	}

	objectSHA := f.ObjectSHA256
	if f.Secret {
		objectSHA = ""
	}

	return state.UndeployedAt == "" && (!maps.Equal(state.Metadata, f.Metadata) ||
		state.ObjectName != f.Object || state.ContentType != f.ContentType ||
		state.ObjectSHA256 != objectSHA), nil
}

// record is the stored entry of path, or nil when the store has no record of
// it. Any other failure of the store is an error.
func (d *debian) record(
	ctx context.Context,
	path string,
) (jetstream.KeyValueEntry, error) {
	entry, err := d.state.KVGet(ctx, d.bucket, StateKey(d.hostname, path))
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
	key := StateKey(d.hostname, path)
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
		state.UndeployedAt = time.Now().UTC().Format(time.RFC3339)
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

// pendingWrite is the record of a write in a pending change: the managed
// version stays as the record had it, and next holds the new content as
// pending. A file with no record is not managed until the controller
// confirms it.
func (d *debian) pendingWrite(
	ctx context.Context,
	next State,
	j *rescue.Job,
) (State, error) {
	ps := &PendingState{
		SHA256:   next.SHA256,
		Metadata: next.Metadata,
		JobID:    j.ID,
		RescueAt: j.RescueAt().Format(time.RFC3339),
	}
	entry, err := d.record(ctx, next.Path)
	if err != nil {
		return State{}, err
	}
	var prev State
	if entry == nil || json.Unmarshal(entry.Value(), &prev) != nil {
		next.SHA256 = ""
		next.ObjectSHA256 = ""
		next.Metadata = nil
		next.UndeployedAt = next.DeployedAt
		next.Pending = ps

		return next, nil
	}
	prev.Pending = ps

	return prev, nil
}

func checksum(
	data []byte,
) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

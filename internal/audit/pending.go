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

package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// hostFS is the filesystem of the host, where Pending keeps its file.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// Pending is the audit entries of one process that wait for its audit log:
// the file audit.pending in Dir, with the entries of the actor system and
// User. The log is a stream of NATS, which is not up at a first start, and a
// start can fail after a write: the next start sends its entry. Pending with
// no Dir keeps no entry, for a process that has no audit log, such as an
// agent: its writes have their spans only.
type Pending struct {
	Dir  string
	User string
	Log  *slog.Logger
}

// pendingEntry is the audit entry of a write, and the file that the write
// makes.
type pendingEntry struct {
	Path  string `json:"path"`
	Entry Entry  `json:"entry"`
}

// File is the pending file of p.
func (p Pending) File() string {
	return filepath.Join(p.Dir, "audit.pending")
}

// Make runs write, a write that makes path, such as a certificate at a
// first start, in the root span name, which names path and never a key or a
// credential. Before the
// write, it keeps the audit entry of action on target in the pending file:
// a stop between the two loses no entry, and Send sends an entry only when
// its file is there. An entry of path from a start that failed is not kept
// two times.
func (p Pending) Make(
	ctx context.Context,
	name string,
	path string,
	action string,
	target string,
	summary string,
	write func(ctx context.Context) error,
) (err error) {
	ctx, span := opspan.Root(ctx, tracerName, name, attribute.String("osapi.path", path))
	defer func() { _ = opspan.End(span, err) }()
	if p.Dir != "" {
		if err := p.keep(ctx, path, action, target, summary); err != nil {
			return err
		}
	}
	if err := write(ctx); err != nil {
		return err
	}
	p.Log.Info("made", slog.String("action", action), slog.String("path", path))

	return nil
}

// keep adds the audit entry of action on target, for the write of path, to
// the pending file, when the file has none for path.
func (p Pending) keep(
	ctx context.Context,
	path string,
	action string,
	target string,
	summary string,
) error {
	entries, err := p.read()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(entries, func(e pendingEntry) bool { return e.Path == path }) {
		return nil
	}
	entries = append(entries, pendingEntry{
		Path: path,
		Entry: Change(ctx, ActorSystem, p.User, action, target,
			http.StatusOK, summary),
	})
	_ = hostFS.MkdirAll(p.Dir, 0o700)
	if err := p.write(ctx, entries); err != nil {
		return fmt.Errorf("keep the audit entry of %s: %w", path, err)
	}

	return nil
}

// read is the entries in the pending file, or none when there is no file.
// A file that does not parse goes to audit.pending.bad, with a warning: it
// does not stop the next write, and a person can read it.
func (p Pending) read() ([]pendingEntry, error) {
	file := p.File()
	b, err := avfs.ReadFile(hostFS, file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the pending audit entries %s: %w", file, err)
	}
	var entries []pendingEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		p.Log.Warn("the pending audit entries do not parse: they go to "+file+".bad",
			slog.String("path", file),
			slog.String("error", err.Error()))
		// A file that does not move is written over by the next entry.
		_ = hostFS.Rename(file, file+".bad")

		return nil, nil
	}

	return entries, nil
}

// write writes entries to the pending file.
func (p Pending) write(
	ctx context.Context,
	entries []pendingEntry,
) error {
	// A slice of entries marshals with no error.
	b, _ := json.Marshal(entries)

	return atomicfile.Write(ctx, hostFS, p.File(), b, 0o600)
}

// Send writes to w each pending entry whose file is there, then removes the
// pending file. An entry whose write did not make its file is dropped. When
// w is nil, the process keeps no audit log, and the entries are dropped.
// When an entry is not written, the file keeps it and the entries after it,
// for the next start, and the log has a warning: an entry that is written
// is not written again.
func (p Pending) Send(
	ctx context.Context,
	w Writer,
) {
	if p.Dir == "" {
		return
	}
	entries, err := p.read()
	if err != nil {
		p.Log.Warn("the pending audit entries are not in the audit log",
			slog.String("error", err.Error()))

		return
	}
	if len(entries) == 0 {
		return
	}
	if w != nil {
		ctx, span := opspan.Root(ctx, tracerName, "audit.pending",
			attribute.Int("osapi.audit.count", len(entries)))
		for i, e := range entries {
			if _, err := hostFS.Stat(e.Path); err != nil {
				continue
			}
			if err := w.Write(ctx, e.Entry); err != nil {
				// A file that is not written keeps each entry: the next start
				// writes the entries before i again.
				_ = p.write(ctx, entries[i:])
				_ = opspan.End(span, err)
				p.Log.Warn("a pending audit entry is not in the audit log yet",
					slog.String("action", e.Entry.Action),
					slog.String("path", e.Path),
					slog.String("error", err.Error()))

				return
			}
		}
		span.End()
	}
	_ = hostFS.Remove(p.File())
}

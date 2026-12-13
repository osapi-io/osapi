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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"sync"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// hostFS is the filesystem of the host, where Pending keeps its file.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// pendingMu keeps one Rewrite or Send at a time in the process: a Send
// between the keep of an entry and its write would find no file, and drop
// the entry.
var pendingMu sync.Mutex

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

// pendingEntry is the audit entry of a write, the file that the write
// makes, and, for a write of a file that a process writes again, the
// fingerprint of the file after the write. Written is true when the write
// succeeded: Send sends only such an entry.
type pendingEntry struct {
	Path        string `json:"path"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Entry       Entry  `json:"entry"`
	Written     bool   `json:"written,omitempty"`
}

// Fingerprint is the fingerprint of the content data of a file, as a
// pending entry names it: SHA256 and its hex.
func Fingerprint(
	data []byte,
) string {
	sum := sha256.Sum256(data)

	return "SHA256:" + hex.EncodeToString(sum[:])
}

// File is the pending file of p.
func (p Pending) File() string {
	return filepath.Join(p.Dir, "audit.pending")
}

// Make runs write, a write that makes path, such as a certificate at a
// first start, in the root span name, which names path and never a key or a
// credential. Before the
// write, it keeps the audit entry of action on target in the pending file,
// and after the write it marks the entry written, or drops it when the
// write failed: Send sends an entry that is marked. A stop between the
// write and its mark leaves the entry in the file, not marked, and Send
// checks its file.
func (p Pending) Make(
	ctx context.Context,
	name string,
	path string,
	action string,
	target string,
	summary string,
	write func(ctx context.Context) error,
) error {
	return p.Rewrite(ctx, name, path, "", action, target, summary, write)
}

// Rewrite is Make for a file that a process writes again after its first
// start, such as a certificate that rotates: fingerprint is the fingerprint
// of the file after the write. The key of the entry is the file and the
// fingerprint, so each write of the file keeps its own entry, also when a
// later write changes the file before Send. A running process sends the
// entry with Send right after the write, and the next start sends an entry
// that did not go.
func (p Pending) Rewrite(
	ctx context.Context,
	name string,
	path string,
	fingerprint string,
	action string,
	target string,
	summary string,
	write func(ctx context.Context) error,
) (err error) {
	ctx, span := opspan.Root(ctx, tracerName, name, attribute.String("osapi.path", path))
	defer func() { err = opspan.End(span, err) }()
	if p.Dir != "" {
		pendingMu.Lock()
		defer pendingMu.Unlock()
		if err := p.keep(ctx, path, fingerprint, action, target, summary); err != nil {
			return err
		}
	}
	err = write(ctx)
	if p.Dir != "" {
		// An entry that is not marked waits in the file, and the log says
		// so: the write is done or failed in any case.
		if merr := p.mark(ctx, path, fingerprint, err == nil); merr != nil {
			p.Log.Warn("the audit entry of a write is not marked",
				slog.String("path", path), slog.String("error", merr.Error()))
		}
	}
	if err != nil {
		return err
	}
	p.Log.Info("made", slog.String("action", action), slog.String("path", path))

	return nil
}

// mark marks the entry of the write of path with fingerprint written when
// ok, or drops it when the write failed and no earlier write marked it.
// The pending file goes when it has no entry left.
func (p Pending) mark(
	ctx context.Context,
	path string,
	fingerprint string,
	ok bool,
) error {
	entries, err := p.read()
	if err != nil {
		return err
	}
	kept := entries[:0]
	for _, e := range entries {
		if e.Path == path && e.Fingerprint == fingerprint {
			if !ok && !e.Written {
				continue
			}
			e.Written = e.Written || ok
		}
		kept = append(kept, e)
	}
	if len(kept) == 0 {
		return hostFS.Remove(p.File())
	}

	return p.write(ctx, kept)
}

// keep adds the audit entry of action on target, for the write of path
// with fingerprint, to the pending file, when the file has none for path
// and fingerprint.
func (p Pending) keep(
	ctx context.Context,
	path string,
	fingerprint string,
	action string,
	target string,
	summary string,
) error {
	entries, err := p.read()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(entries, func(e pendingEntry) bool {
		return e.Path == path && e.Fingerprint == fingerprint
	}) {
		return nil
	}
	entries = append(entries, pendingEntry{
		Path:        path,
		Fingerprint: fingerprint,
		Entry: Change(ctx, ActorSystem, p.User, action, target,
			http.StatusOK, summary),
	})
	//nolint:errcheck // the write below reports a directory that is not there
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
		//nolint:errcheck // a file that does not move is written over by the next entry
		_ = hostFS.Rename(file, file+".bad")

		return nil, nil
	}

	return entries, nil
}

// holds is whether the file of e holds the content of its write: the file
// is there, with the fingerprint of e when e names one.
func holds(
	e pendingEntry,
) bool {
	if e.Fingerprint == "" {
		_, err := hostFS.Stat(e.Path)

		return err == nil
	}
	data, err := avfs.ReadFile(hostFS, e.Path)

	return err == nil && Fingerprint(data) == e.Fingerprint
}

// write writes entries to the pending file.
func (p Pending) write(
	ctx context.Context,
	entries []pendingEntry,
) error {
	// A slice of entries marshals with no error.
	//nolint:errcheck // a slice of entries always marshals
	b, _ := json.Marshal(entries)

	return atomicfile.Write(ctx, hostFS, p.File(), b, 0o600)
}

// Send writes to w each pending entry that is marked written, then removes
// the pending file. An entry that is not marked is of a stop between its
// write and its mark: Send writes it when its file holds the content of
// the write, and drops it when not. Send waits for a Rewrite that runs,
// so it sees no entry between its keep and its write. When w is nil,
// the process keeps no audit log, and the entries are dropped. When an
// entry is not written to w, the file keeps it and the entries after it,
// for the next start, and the log has a warning: an entry that is written
// is not written again.
func (p Pending) Send(
	ctx context.Context,
	w Writer,
) {
	if p.Dir == "" {
		return
	}
	pendingMu.Lock()
	defer pendingMu.Unlock()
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
			if !e.Written && !holds(e) {
				continue
			}
			if err := w.Write(ctx, e.Entry); err != nil {
				// A file that is not written keeps each entry: the next start
				// writes the entries before i again.
				//nolint:errcheck // a file that is not written keeps each entry, and the next start sends them again
				_ = p.write(ctx, entries[i:])
				err = opspan.End(span, err)
				p.Log.Warn("a pending audit entry is not in the audit log yet",
					slog.String("action", e.Entry.Action),
					slog.String("path", e.Path),
					slog.String("error", err.Error()))

				return
			}
		}
		//nolint:errcheck // End returns the nil that it gets
		_ = opspan.End(span, nil)
	}
	// A file that stays has the entries that were sent, so the next start
	// sends them again.
	if err := hostFS.Remove(p.File()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.Log.Warn("the pending audit file stays, so its entries are sent again",
			slog.String("path", p.File()),
			slog.String("error", err.Error()))
	}
}

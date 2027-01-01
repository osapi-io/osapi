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

package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// keptFile is the file of the audit entries of the runs of this computer
// that wait for the controller of their cluster, in the directory of the
// cluster file, beside the config of the CLI that apply writes. The person
// who runs osapi can write there, also when the osapi config file is in
// /etc/osapi.
const keptFile = "osapi-cluster.audit"

// maxSummary is the longest summary that the controller takes in an entry
// of a run.
const maxSummary = 2048

// clusterKey starts the summary of an entry whose target is not the URL of
// its cluster, such as install.migrate, before that URL.
const clusterKey = "cluster="

// dirKey is the key of the directory of the cluster file of a run in the
// context of its entry.
type dirKey struct{}

// withDir is ctx with dir, the directory of the cluster file of the run,
// where Keep keeps the entry.
func withDir(
	ctx context.Context,
	dir string,
) context.Context {
	return context.WithValue(ctx, dirKey{}, dir)
}

// Keep is the audit.Recorder of the runs of this computer: it adds the
// entry to osapi-cluster.audit in the directory of the cluster file of the
// run, with the mode 0600, until a run gives it to the controller of its
// cluster. A file that does not parse goes to osapi-cluster.audit.bad.
func Keep(
	vfs avfs.VFS,
) audit.Recorder {
	return func(ctx context.Context, e audit.Entry) error {
		dir, ok := ctx.Value(dirKey{}).(string)
		if !ok {
			return errors.New("the run gave no directory of its cluster file")
		}
		path := filepath.Join(dir, keptFile)

		return writeKept(ctx, vfs, path, append(readKept(ctx, vfs, path), e))
	}
}

// record keeps, with d.Audit, the entry of action on the cluster of f in
// dir, the directory of the cluster file, as the user of this computer:
// the machine, the version of osapi, the hosts, and the error of a run that
// failed. The error holds no secret. A nil d.Audit keeps nothing.
func record(
	ctx context.Context,
	d Deps,
	action types.LocalAction,
	dir string,
	f File,
	failed error,
) {
	if d.Audit == nil {
		return
	}
	// The run made its change, so its entry is kept also after ctx ended.
	ctx = withDir(context.WithoutCancel(ctx), dir)
	machine, err := d.Hostname()
	if err != nil {
		machine = "unknown"
	}
	addresses := make([]string, 0, len(f.Hosts))
	for _, h := range f.Hosts {
		addresses = append(addresses, h.Address)
	}
	summary := "machine=" + machine + " version=" + d.Version +
		" hosts=" + strings.Join(addresses, ",")
	if failed != nil {
		audit.RecordLocalFailure(ctx, d.Audit, string(action), f.URL, summary, failed)

		return
	}
	audit.RecordLocal(ctx, d.Audit, string(action), f.URL, summary)
}

// send gives each kept entry of url in dir, the directory of the cluster
// file, to c, the client of the controller of url, and keeps each entry of
// a different cluster and each one that c does not take. An entry of url
// has url as its target, or its summary starts with clusterKey, url and a
// space, as install.migrate does. A nil c, or a controller that did not
// answer, keeps each entry. It waits at most
// storedWait, also after ctx ended: the run made its change.
func send(
	ctx context.Context,
	d Deps,
	c *client.Client,
	dir string,
	url string,
) {
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storedWait)
	defer cancel()
	path := filepath.Join(dir, keptFile)
	kept := readKept(ctx, d.FS, path)
	if len(kept) == 0 {
		return
	}
	left := make([]audit.Entry, 0, len(kept))
	for _, e := range kept {
		if e.Target != url && !strings.HasPrefix(e.RequestSummary, clusterKey+url+" ") {
			left = append(left, e)

			continue
		}
		err := c.Audit.Local(ctx, client.AuditLocalInput{
			ID: e.ID, Timestamp: e.Timestamp, User: e.User, Action: types.LocalAction(e.Action),
			Target: e.Target, ResponseCode: e.ResponseCode,
			// shortcut: a cut in bytes can end in a part of a rune, which JSON
			// gives as U+FFFD; cut at a rune when a summary has more than ASCII.
			Summary: e.RequestSummary[:min(len(e.RequestSummary), maxSummary)],
		})
		if err != nil {
			slog.WarnContext(ctx, "the audit entry of a run waits for the controller",
				slog.String("subsystem", "cluster"),
				slog.String("action", e.Action),
				slog.String("error", err.Error()),
			)
			left = append(left, e)
		}
	}
	if len(left) == len(kept) {
		return
	}
	if err := writeKept(ctx, d.FS, path, left); err != nil {
		slog.WarnContext(ctx, "the audit entries that the controller took stay in the file",
			slog.String("subsystem", "cluster"), slog.String("path", path),
			slog.String("error", err.Error()))
	}
}

// readKept is the entries of the file at path, or none when there is no
// file. A file that does not parse goes to path.bad, with a warning, so the
// next entry does not write over it.
func readKept(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
) []audit.Entry {
	b, err := avfs.ReadFile(vfs, path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var out []audit.Entry
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil {
		slog.WarnContext(ctx, "the kept audit entries do not read: they go to the .bad file",
			slog.String("subsystem", "cluster"), slog.String("path", path+".bad"),
			slog.String("error", err.Error()))
		_ = vfs.Rename(path, path+".bad")

		return nil
	}

	return out
}

// writeKept writes entries to the file at path, with the mode 0600, or
// removes the file when there is no entry.
func writeKept(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
	entries []audit.Entry,
) error {
	if len(entries) == 0 {
		return atomicfile.Remove(ctx, vfs, path)
	}
	b, _ := json.Marshal(entries)

	return atomicfile.Write(ctx, vfs, path, b, 0o600)
}

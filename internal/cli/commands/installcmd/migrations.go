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

package installcmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// keptFile is the file of the audit entries of the migrations that the
// audit log did not take, such as when NATS is not up. The next install
// sends them.
const keptFile = "/var/lib/osapi/install.audit"

// recordMigrations writes the audit entry install.migrate of each migration
// that r ran, of the actor local, with its name as the target: the code
// 200, or 500 with the error. The audit log gets the kept entries first. An
// entry that the log does not take stays in keptFile.
func recordMigrations(
	ctx context.Context,
	d Deps,
	r install.Result,
) {
	kept := readKept(ctx, d.FS)
	entries := kept
	for _, m := range r.Migrations {
		code, summary := http.StatusOK, fmt.Sprintf("number=%d module=%s build=%s changes=%d",
			m.Number, m.Module, m.Build, len(m.Changes))
		if m.State == string(migration.StateFailed) {
			code, summary = http.StatusInternalServerError, summary+" error="+m.Why
		}
		entries = append(entries, audit.Change(ctx, audit.ActorLocal, audit.LocalUser(),
			auditMigrate, m.Name, code, summary))
	}
	if len(entries) == 0 {
		return
	}
	left := make([]audit.Entry, 0, len(entries))
	for _, e := range entries {
		if d.Audit == nil || d.Audit(ctx, e) != nil {
			left = append(left, e)
		}
	}
	if len(kept) == 0 && len(left) == 0 {
		return
	}
	if err := writeKept(ctx, d.FS, left); err != nil {
		slog.WarnContext(ctx, "the audit entries of the migrations are not kept",
			slog.String("subsystem", "install"), slog.String("path", keptFile),
			slog.String("error", err.Error()))
	}
}

// readKept is the entries of keptFile, or none when there is no file or it
// does not parse.
func readKept(
	ctx context.Context,
	vfs avfs.VFS,
) []audit.Entry {
	if vfs == nil {
		return nil
	}
	b, err := avfs.ReadFile(vfs, keptFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var out []audit.Entry
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil {
		slog.WarnContext(ctx, "the kept audit entries of the migrations do not read",
			slog.String("subsystem", "install"), slog.String("path", keptFile),
			slog.String("error", err.Error()))

		return nil
	}

	return out
}

// writeKept writes entries to keptFile, with the mode 0600, or removes the
// file when there is no entry.
func writeKept(
	ctx context.Context,
	vfs avfs.VFS,
	entries []audit.Entry,
) error {
	if vfs == nil {
		return nil
	}
	if len(entries) == 0 {
		return atomicfile.Remove(ctx, vfs, keptFile)
	}
	//nolint:errcheck // a slice of entries always marshals
	b, _ := json.Marshal(entries)

	return atomicfile.Write(ctx, vfs, keptFile, b, 0o600)
}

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

package agentprivileged

import (
	"context"
	"log/slog"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/privileged"
)

// Deps is what the commands use: the file system, the platform, the user
// that runs the command, the path of the enabled list, how to apply the
// groups of the enabled behaviors to the agent's unit, and the records of
// a change of the list.
type Deps struct {
	FS      avfs.VFS
	GOOS    string
	EUID    func() int
	Enabled string
	// Groups applies the groups of the enabled behaviors to the agent's
	// unit, and restarts the agent when they changed. It reports whether
	// they changed.
	Groups func(ctx context.Context, groups []string) (bool, error)
	// SudoUser is the person who ran the command with sudo, $SUDO_USER.
	SudoUser func() string
	// Record writes the journal entry of a change of the list, as the
	// broker writes one of each request: privileged.Record. The journal
	// keeps the record on a host that has no connection to the audit log.
	Record func(e privileged.Entry)
	// Audit writes the audit entry of a change of the list. It is required:
	// enable and disable declare Audits. The recorder of the process,
	// localAudit in cmd, writes nothing on a host that keeps no audit log,
	// so a change never fails for the log.
	Audit func(ctx context.Context, e audit.Entry) error
	// Tracer starts the tracer of the service name, and returns what
	// stops it, as agent start does.
	Tracer func(ctx context.Context, name string) (func(context.Context) error, error)
	Logger *slog.Logger
}

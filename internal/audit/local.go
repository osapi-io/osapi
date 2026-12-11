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
	"log/slog"
	"time"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
)

// Local is the audit log of a command that runs in the CLI with no API,
// such as osapi pki key rotate. It writes each entry to the audit stream of
// the controller, with a connection to NATS as the controller makes it.
type Local struct {
	// Logger gets the line that says why an entry is not in the audit log.
	Logger *slog.Logger
	// Config is the config that osapi read.
	Config config.Config
	// Controller is whether the config file sets the controller. An agent
	// host's file sets only agent: its join gives it the agent's NATS
	// connection, and no controller.nats to write an entry with
	// (osapi-io/osapi#1552).
	Controller bool
	// Timeout bounds the write of an entry.
	Timeout time.Duration
}

// Write writes e to the audit log of the controller. The controller keeps
// no audit log when nats.audit.stream is empty. An agent host keeps no
// local audit log: the controller audits what reaches it, such as
// agent.key.rotate.
func (l Local) Write(
	ctx context.Context,
	e Entry,
) error {
	if !l.Controller {
		l.Logger.Info(
			"an agent host keeps no local audit log: the controller audits what reaches it",
			slog.String("action", e.Action),
		)

		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, l.Timeout)
	defer cancel()
	err := l.write(ctx, e)
	if err != nil {
		// The change was made. Say that the audit log does not have it,
		// such as for nats auth create before NATS starts.
		l.Logger.Warn("the change is not in the audit log: NATS could not be reached",
			slog.String("action", e.Action),
			slog.String("error", err.Error()),
		)
	}

	return err
}

// write is Write without the warning.
func (l Local) write(
	ctx context.Context,
	e Entry,
) error {
	a := l.Config.NATS.Audit
	if a.Stream == "" {
		return nil
	}
	n := l.Config.Controller.NATS
	opts, err := bus.ConnectionOptions(n, "osapi-audit")
	if err != nil {
		return err
	}
	nc, err := bus.Dial(ctx, l.Logger, opts)
	if err != nil {
		return err
	}
	defer bus.Close(nc)
	store := NewStreamStore(l.Logger, nc,
		job.ApplyNamespaceToInfraName(n.Namespace, a.Stream),
		job.ApplyNamespaceToSubjects(n.Namespace, a.Subject))

	return store.Write(ctx, e)
}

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

// Package agentcmd is the agent group: osapi agent start, which runs the
// agent on a managed host. The package is not named agent, which is the
// agent itself.
package agentcmd

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// bootReason is why the boot rolls back each pending change.
const bootReason = "the host started again before the controller confirmed the change"

// Rescue rolls back the pending change of in.Job, or each one with in.All.
// A change that the controller confirmed first has nothing to roll back. It
// starts the tracer of the agent, as agent start does, so its span gets to
// the exporter of telemetry.tracing. A tracer that does not start is a
// warning: a rollback does not wait on its telemetry.
func Rescue(
	ctx context.Context,
	d Deps,
	in RescueInput,
) (out RescueOutput, err error) {
	target := in.Job
	if in.All {
		target = "all"
	}
	if stop, err := d.Tracer(ctx, "osapi-agent"); err != nil {
		d.Logger.Warn("the rescue sends no span: the tracer did not start",
			slog.String("error", err.Error()))
	} else {
		// This runs after the span ends, so the tracer sends it.
		//nolint:errcheck // the rescue is done: a flush that fails loses only its span
		defer func() { _ = stop(ctx) }()
	}
	ctx, span := opspan.Root(ctx, "osapi-agent", "pending.rescue_command",
		attribute.String("osapi.job.id", target))
	defer func() { err = opspan.End(span, err) }()

	out, err = rescueJobs(ctx, d, in)
	// The agent host keeps no audit log of its own, so Audit writes the entry
	// where the controller keeps it, and the controller audits the result
	// that the agent reports.
	if len(out.RolledBack) > 0 {
		audit.RecordLocal(ctx, d.Audit, "pending.rescue", target,
			"rolled back: "+strings.Join(out.RolledBack, ","))
	}

	return out, err
}

// rescueJobs rolls back the changes that in names.
func rescueJobs(
	ctx context.Context,
	d Deps,
	in RescueInput,
) (RescueOutput, error) {
	// The rescue looks for the conf files of sysctl where the agent wrote
	// them: the directory of behaviors.sysctl.dir in the config of the agent.
	store := rescue.New(d.FS, d.Runner).OnPlatform(d.Platform).
		OnConfigDir(sysctl.Name, behavior.Settings[sysctl.Settings](behavior.Lookup(sysctl.Name)).Dir)
	if in.All {
		jobs, err := store.RescueAll(ctx, bootReason)

		return RescueOutput{RolledBack: nonNil(jobs)}, err
	}
	if in.Job == "" {
		return RescueOutput{}, errors.New(
			"name the job with --job, or roll back each change with --all",
		)
	}
	if in.Check {
		return RescueOutput{RolledBack: []string{}}, store.RunCheck(ctx, in.Job)
	}
	if in.Wait {
		// The unit is Type=notify: ready tells systemd that the job is loaded
		// and checked, which is when its start returns.
		ready := func() {
			if d.Notify != nil {
				//nolint:errcheck // a unit that does not wait for READY has no notify socket
				_ = d.Notify("READY=1")
			}
		}
		rolled, err := store.RescueWhenDue(ctx, in.Job, ready)
		if err != nil {
			if errors.Is(err, rescue.ErrNotPending) {
				return RescueOutput{RolledBack: []string{}}, nil
			}

			return RescueOutput{}, err
		}
		if !rolled {
			return RescueOutput{RolledBack: []string{}}, nil
		}

		return RescueOutput{RolledBack: []string{in.Job}}, nil
	}
	if _, err := store.Rescue(ctx, in.Job, ""); err != nil {
		if errors.Is(err, rescue.ErrNotPending) {
			return RescueOutput{RolledBack: []string{}}, nil
		}

		return RescueOutput{}, err
	}

	return RescueOutput{RolledBack: []string{in.Job}}, nil
}

func nonNil(
	jobs []string,
) []string {
	if jobs == nil {
		return []string{}
	}

	return jobs
}

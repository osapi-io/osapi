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

package behaviordsl

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/verify"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// Verify runs the reads and the write examples of one behavior on the agent
// of this host, with the commands of this binary, and reports each that
// failed or that the agent's policy recorded, with the declaration that its
// evidence points to. When one did, or an interrupt stopped the run, it is
// the report with command.Fail.
// The run has the root span behavior.verify, and each command that it runs
// is a child span. Each command is a request of the API, with its own
// audit entry, so the run writes none.
func Verify(
	ctx context.Context,
	d Deps,
	in VerifyInput,
) (out verify.Report, err error) {
	b, err := find(d, in.Name)
	if err != nil {
		return out, err
	}
	if !b.CLI {
		return out, fmt.Errorf("%s has no commands, so verify cannot run it: verify the "+
			"behaviors that require it", b.Name)
	}
	if stop, err := d.Tracer(ctx, "osapi-cli"); err != nil {
		slog.WarnContext(ctx, "the run sends no span: the tracer did not start",
			slog.String("error", err.Error()))
	} else {
		// This runs after the span ends, so the tracer sends it.
		defer func() { _ = stop(ctx) }()
	}
	ctx, span := otel.Tracer("osapi-cli").Start(ctx, "behavior.verify",
		trace.WithAttributes(
			attribute.String("osapi.behavior", b.Name),
		),
	)
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.Int("osapi.verify.examples", out.Examples),
			attribute.Int("osapi.verify.problems", len(out.Problems)))
		err = opspan.Status(span, err)
	}()

	machineID, err := d.MachineID()
	if err != nil {
		return out, fmt.Errorf("read the machine ID of this host: %w", err)
	}
	r := verify.Runner{
		Run: d.Run, Target: machineID, Writes: true,
		Prefix: fmt.Sprintf("verify-%d-%06d-", os.Getpid(), time.Now().UnixNano()%1_000_000),
	}
	agent, err := r.Agent(ctx, machineID)
	if err != nil {
		return out, fmt.Errorf("verify runs on the host of an agent: %w", err)
	}
	r.Platform = behavior.PlatformName(agent.OSInfo.Family)
	since := time.Now()
	findings := r.Behavior(ctx, b)
	records, from := d.Records(ctx, since)
	out = verify.NewReport(b.Name, agent.Hostname, from, findings, records)
	if err := ctx.Err(); err != nil {
		out = out.Interrupted(err)
	}
	if !out.Valid {
		return out, command.Fail()
	}

	return out, nil
}

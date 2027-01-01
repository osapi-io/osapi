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

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/dispatch"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// fixEnv is what reconciler.Fix uses: the job client, and the audit log,
// which can be nil.
type fixEnv struct {
	jobs  dispatch.JobClient
	audit audit.Writer
	log   *slog.Logger
}

// Fixed is the answer of a fix: its job, and the row of each host.
type Fixed struct {
	JobID   string           `json:"job_id"`
	Results []map[string]any `json:"results"`
}

// Fix runs method of b on target with input, for the reconcile r, as the
// API runs it for a person. dispatch.Run alone checks no permission,
// validates no input and writes no audit entry: the route and the
// middleware of the API do these. Thus Fix does them itself:
//
//   - It refuses a method whose permission the reconciler does not have in
//     Allows, and a method whose action, <behavior>.<method>, it does not
//     name in Audits.
//   - It validates input with the validate tags of the behavior.
//   - It writes an audit entry with the reconciler's principal.
//
// An input that the behavior refuses, a thing that is not found or not
// managed, and a host that skips the method end the key (ErrEnded). A job
// that cannot be sent, an input that could not be checked, and a host that
// fails or does not answer, are an error that runs the key again after a
// backoff. A host whose change is
// pending is ErrPending.
func Fix(
	ctx context.Context,
	r Request,
	b *behavior.Behavior,
	method string,
	target string,
	input any,
) (Fixed, error) {
	out, err := fix(ctx, r, b, method, target, input)
	r.record(ctx, b.Name+"."+method, target, err)

	return out, err
}

// fix is Fix with no audit entry.
func fix(
	ctx context.Context,
	r Request,
	b *behavior.Behavior,
	method string,
	target string,
	input any,
) (Fixed, error) {
	m := b.Method(method)
	if m == nil {
		return Fixed{}, Ended(fmt.Errorf("%s has no method %s", b.Name, method))
	}
	if r.def == nil || r.env == nil || r.env.jobs == nil {
		return Fixed{}, fmt.Errorf("%w: the request has no reconciler or no job client", ErrDeps)
	}
	perm := b.Permission(m.PermissionVerb())
	if !slices.Contains(r.def.Allows, perm) {
		return Fixed{}, Ended(fmt.Errorf("%w: %s needs %s", ErrNotAllowed, r.def.Principal(), perm))
	}
	if action := b.Name + "." + method; !slices.Contains(r.def.Audits, action) {
		return Fixed{}, Ended(fmt.Errorf("%w: %s does not name %s in Audits",
			ErrNotDeclared, r.def.Principal(), action))
	}
	if input != nil {
		// The input has no target, and a rule such as free_hostname needs it.
		err := validation.Check(validation.WithTarget(ctx, target), input)
		if errors.Is(err, validation.ErrUnread) {
			return Fixed{}, err
		}
		if err != nil {
			return Fixed{}, Ended(fmt.Errorf("%w: %w", behavior.ErrInvalid, err))
		}
	}
	// The job has no token: the entries that its answer makes name the
	// reconciler.
	ctx = job.WithActor(ctx, job.Actor{Kind: job.ActorReconciler, Name: r.def.Principal()})
	out, err := dispatch.Run[Fixed](
		ctx,
		dispatch.Deps{JobClient: r.env.jobs},
		b,
		method,
		target,
		false,
		input,
	)
	switch {
	case errors.Is(err, behavior.ErrInvalid),
		errors.Is(err, behavior.ErrNotFound),
		errors.Is(err, behavior.ErrNotManaged),
		errors.Is(err, behavior.ErrNotInstalled):
		return out, Ended(err)
	case err != nil:
		return out, err
	}

	return out, rowsError(out)
}

// rowsError is the error of the rows of a fix: each host that failed or
// did not answer, then each host that skipped the method, then each host
// whose change is pending.
func rowsError(
	out Fixed,
) error {
	var failed, skipped, pending []string
	for _, row := range out.Results {
		host, _ := row["hostname"].(string)
		status, _ := row["status"].(string)
		msg, _ := row["error"].(string)
		switch types.RowStatus(status) {
		case types.RowStatusFailed, types.RowStatusTimeout:
			failed = append(failed, fmt.Sprintf("%s: %s: %s", host, status, msg))
		case types.RowStatusSkipped:
			skipped = append(skipped, host)
		case types.RowStatusPending:
			pending = append(pending, host)
		}
	}
	switch {
	case len(failed) > 0:
		return fmt.Errorf("the fix failed on %s", strings.Join(failed, "; "))
	case len(skipped) > 0:
		return Ended(
			fmt.Errorf("the host does not support the fix: %s", strings.Join(skipped, ", ")),
		)
	case len(pending) > 0:
		return fmt.Errorf("%w on %s", ErrPending, strings.Join(pending, ", "))
	}

	return nil
}

// record writes the audit entry of a fix, with the principal of the
// reconciler. A write that fails does not fail the fix, which already ran:
// it is a warning in the log.
func (r Request) record(
	ctx context.Context,
	action string,
	target string,
	err error,
) {
	if r.def == nil || r.env == nil || r.env.audit == nil {
		return
	}
	code, summary := http.StatusOK, "fixed"
	switch {
	case errors.Is(err, ErrPending):
		code, summary = http.StatusAccepted, err.Error()
	case errors.Is(err, ErrEnded):
		code, summary = http.StatusConflict, err.Error()
	case err != nil:
		code, summary = http.StatusInternalServerError, err.Error()
	}
	entry := audit.Change(ctx, audit.ActorReconciler, r.def.Principal(), action, target, code,
		r.Key+": "+summary)
	// The fix already ran, so its entry is written also when the
	// reconcile's context ends.
	if werr := r.env.audit.Write(
		context.WithoutCancel(ctx),
		entry,
	); werr != nil &&
		r.env.log != nil {
		r.env.log.WarnContext(ctx, "failed to write an audit entry",
			slog.String("action", action),
			slog.String("error", werr.Error()),
		)
	}
}

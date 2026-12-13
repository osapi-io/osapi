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

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/osapi-io/osapi/internal/behaviors/managedfile"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/provider"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// pendingReportInterval is how often the agent reports the pending changes
// that the controller does not have yet, and the rescues that ran.
var pendingReportInterval = 5 * time.Second

// ConfirmInput is the data of a confirm job: the job whose change to confirm.
type ConfirmInput struct {
	JobID string `json:"job_id"`
}

// ConfirmResult is the answer of a confirm job.
type ConfirmResult struct {
	JobID     string `json:"job_id"`
	Confirmed bool   `json:"confirmed"`
}

// SetPending gives the agent the store of its pending changes, how long a
// change stays pending, and the file-state store whose records a confirm or
// a rescue settles. Without it, no change is pending.
func (a *Agent) SetPending(
	store *rescue.Store,
	delay time.Duration,
	state provider.FileState,
	bucket string,
) {
	a.pending = store
	a.pendingDelay = delay
	a.fileState = state
	a.fileStateBucket = bucket
	a.registry.Register(job.PendingCategory, a.processPending)
}

// pendingJob is the pending job of a job, which a behavior whose change can
// cut the host off uses, or nil when the agent has no store.
func (a *Agent) pendingJob(
	jobID string,
	onBegin func(),
) *rescue.Job {
	if a.pending == nil {
		return nil
	}
	delay := a.pendingDelay
	if delay <= 0 {
		delay = rescue.DefaultDelay
	}

	return &rescue.Job{
		ID:       jobID,
		Hostname: a.currentHostname(),
		Delay:    delay,
		Store:    a.pending,
		OnBegin:  onBegin,
	}
}

// pendingMessage is the message of a pending result.
func pendingMessage(
	rescueAt time.Time,
) string {
	return fmt.Sprintf(
		"pending: the rescue rolls the change back at %s unless the controller confirms it",
		rescueAt.UTC().Format(time.RFC3339),
	)
}

// settle ends the pending records of files that job changed.
func (a *Agent) settle(
	ctx context.Context,
	files []rescue.File,
	job string,
	confirmed bool,
) error {
	if a.fileState == nil {
		return nil
	}
	var errs []error
	for _, f := range files {
		if err := managedfile.Settle(
			ctx, a.fileState, a.fileStateBucket, a.machineID, f.Path, job, confirmed,
			time.Now(),
		); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// processPending runs the controller's confirm of a pending change: it stops
// the rescue unit, makes the records managed, and writes the final result
// of the job that made the change.
func (a *Agent) processPending(
	ctx context.Context,
	req job.Request,
) (json.RawMessage, error) {
	if req.Operation != job.PendingConfirm {
		return nil, fmt.Errorf("unsupported pending operation: %s", req.Operation)
	}
	var in ConfirmInput
	if err := json.Unmarshal(req.Data, &in); err != nil || in.JobID == "" {
		return nil, errors.New("a confirm needs the job_id of the pending change")
	}
	_, _, err := a.pending.Confirm(ctx, in.JobID)
	if errors.Is(err, rescue.ErrNotPending) || errors.Is(err, rescue.ErrRolledBack) {
		// A confirm that came again finds the change confirmed and finished.
		// A confirm that comes after the rescue, as the controller sent it
		// before the agent lost NATS, finds the change rolled back: the job
		// that made the change has the failure, so the confirm has nothing
		// to add and does not fail.
		//nolint:errcheck // a ConfirmResult always marshals
		out, _ := json.Marshal(ConfirmResult{JobID: in.JobID})

		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("confirm %s: %w", in.JobID, err)
	}
	if err := a.finishConfirm(ctx, in.JobID); err != nil {
		return nil, err
	}
	//nolint:errcheck // a ConfirmResult always marshals
	out, _ := json.Marshal(ConfirmResult{JobID: in.JobID, Confirmed: true})

	return out, nil
}

// finishConfirm finishes the confirm of job that the store keeps: it makes
// the records managed, writes the final result of the job that made the
// change, and only then removes the snapshot. A step that fails leaves the
// snapshot, so a confirm that comes again, or the reporter, finishes it.
func (a *Agent) finishConfirm(
	ctx context.Context,
	jobID string,
) error {
	a.finishing.Lock()
	defer a.finishing.Unlock()
	c, result, err := a.pending.Confirmed(jobID)
	if errors.Is(err, rescue.ErrNotPending) {
		// Another caller finished it.
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the confirm of %s: %w", jobID, err)
	}
	if err := a.settle(ctx, c.Files, jobID, true); err != nil {
		return fmt.Errorf("settle the records of %s: %w", jobID, err)
	}
	changed := true
	if err := a.jobClient.WriteJobResponse(ctx, jobID, a.currentHostname(),
		result, types.AgentJobStatusCompleted, "", "", &changed, nil); err != nil {
		return fmt.Errorf("write the result of %s: %w", jobID, err)
	}
	if err := a.writeStatusEvent(ctx, jobID, types.AgentJobStatusCompleted,
		map[string]interface{}{"confirmed": true}); err != nil {
		a.logger.ErrorContext(ctx, "failed to write completed event",
			slog.String("job_id", jobID), slog.String("error", err.Error()))
	}
	for _, f := range a.pending.ConfirmFollowers(jobID) {
		// A repeat of the change is done with it, and changed nothing itself.
		unchanged := false
		if err := a.jobClient.WriteJobResponse(ctx, f.Job, a.currentHostname(),
			f.Result, types.AgentJobStatusCompleted, "", "", &unchanged, nil); err != nil {
			return fmt.Errorf("write the result of %s: %w", f.Job, err)
		}
		if err := a.writeStatusEvent(ctx, f.Job, types.AgentJobStatusCompleted,
			map[string]interface{}{"confirmed": true}); err != nil {
			a.logger.ErrorContext(ctx, "failed to write the confirmed event of a repeat",
				slog.String("job_id", f.Job), slog.String("error", err.Error()))
		}
	}
	if err := a.pending.FinishConfirm(jobID); err != nil {
		return err
	}
	a.logger.InfoContext(ctx, "pending change confirmed", slog.String("job_id", jobID))

	return nil
}

// startPendingReporter reports, until ctx ends, each pending change that the
// controller does not have yet, and each rescue that ran.
func (a *Agent) startPendingReporter(
	ctx context.Context,
) {
	if a.pending == nil {
		return
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ticker := time.NewTicker(pendingReportInterval)
		defer ticker.Stop()
		for {
			a.reportPending(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// reportPending finishes each confirm that did not finish, writes the
// pending result of each change whose first write of it failed, such as a
// change that cut NATS for a time, and the final result of each change that
// the rescue rolled back. A step that fails is a warning, and it marks the
// span of the pass as failed.
func (a *Agent) reportPending(
	ctx context.Context,
) {
	ctx, span := opspan.Root(ctx, "osapi-agent", "pending.report")
	var errs []error
	//nolint:errcheck // End gives back the error that it records
	defer func() { _ = opspan.End(span, errors.Join(errs...)) }()
	confirming, err := a.pending.Confirming()
	if err != nil {
		a.logger.WarnContext(ctx, "the confirms were not read", slog.String("error", err.Error()))
		errs = append(errs, err)
	}
	for _, id := range confirming {
		if err := a.finishConfirm(ctx, id); err != nil {
			a.logger.WarnContext(ctx, "a confirm was not finished",
				slog.String("job_id", id), slog.String("error", err.Error()))
			errs = append(errs, err)
		}
	}
	changes, err := a.pending.List()
	if err != nil {
		a.logger.WarnContext(
			ctx,
			"the pending changes were not read",
			slog.String("error", err.Error()),
		)
		errs = append(errs, err)
	}
	for _, c := range changes {
		// A change whose job runs still writes its own pending result.
		if a.pending.Announced(c.JobID) || !a.pending.Handled(c.JobID) {
			continue
		}
		//nolint:errcheck // a result that the handler did not keep, which it logged, is announced with no data
		result, _ := a.pending.Result(c.JobID)
		if err := a.jobClient.WriteJobResponse(ctx, c.JobID, a.currentHostname(), result,
			types.AgentJobStatusPending, pendingMessage(c.RescueAt), "", nil, nil); err != nil {
			errs = append(errs, err)

			continue
		}
		//nolint:errcheck // a change that is not marked is announced again by the reporter, which changes nothing
		_ = a.pending.MarkAnnounced(c.JobID)
	}

	// A repeat of a change is recorded under this lock, after its pending
	// result: the list of the followers is read under it too.
	a.finishing.Lock()
	defer a.finishing.Unlock()
	rolled, err := a.pending.RolledBack()
	if err != nil {
		a.logger.WarnContext(ctx, "the rescues were not read", slog.String("error", err.Error()))
		errs = append(errs, err)
	}
	for _, r := range rolled {
		if err := a.reportRolledBack(ctx, r); err != nil {
			errs = append(errs, err)
		}
	}
}

// reportRolledBack writes the final result of a change that the rescue rolled
// back, one time: the agent marks the job as reported in the store directory,
// which it owns, so a rescue that it cannot remove is not reported again.
func (a *Agent) reportRolledBack(
	ctx context.Context,
	r rescue.RolledBack,
) error {
	id := r.Change.JobID
	if !a.pending.Reported(id) {
		reason := r.Outcome.Reason
		if reason == "" {
			reason = fmt.Sprintf("the controller did not hear from %s within %s",
				r.Change.Hostname, r.Change.RescueAt.Sub(r.Change.Started).Round(time.Second))
		}
		msg := "rolled back: " + reason
		for _, e := range r.Outcome.Errors {
			msg += "; " + e
		}
		if err := a.settle(ctx, r.Change.Files, id, false); err != nil {
			return err
		}
		if err := a.jobClient.WriteJobResponse(ctx, id, a.currentHostname(), nil,
			types.AgentJobStatusFailed, msg, job.ErrorCodeRolledBack, nil, nil); err != nil {
			return err
		}
		for _, f := range r.Followers {
			if err := a.jobClient.WriteJobResponse(ctx, f.Job, a.currentHostname(), nil,
				types.AgentJobStatusFailed, msg, job.ErrorCodeRolledBack, nil, nil); err != nil {
				return err
			}
			if err := a.writeStatusEvent(ctx, f.Job, types.AgentJobStatusFailed,
				map[string]interface{}{eventError: msg}); err != nil {
				a.logger.ErrorContext(ctx, "failed to write the rolled back event",
					slog.String("job_id", f.Job), slog.String("error", err.Error()))
			}
		}
		if err := a.pending.MarkReported(id); err != nil {
			a.logger.ErrorContext(ctx, "the report of a rollback was not marked, so it can repeat",
				slog.String("job_id", id), slog.String("error", err.Error()))
		}
		if err := a.writeStatusEvent(ctx, id, types.AgentJobStatusFailed,
			map[string]interface{}{eventError: msg}); err != nil {
			a.logger.ErrorContext(ctx, "failed to write the rolled back event",
				slog.String("job_id", id), slog.String("error", err.Error()))
		}
		a.logger.WarnContext(ctx, "pending change rolled back",
			slog.String("job_id", id), slog.String("error", msg))
	}
	if err := a.pending.Forget(id); err != nil {
		a.logger.WarnContext(ctx, "what the rescue kept was not removed",
			slog.String("job_id", id), slog.String("error", err.Error()))

		return err
	}

	return nil
}

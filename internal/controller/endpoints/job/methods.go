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

package job

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/controller/api/apierr"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// List is a page of the job queue, newest first, with the count of each
// status.
func List(
	ctx context.Context,
	d Deps,
	in ListInput,
) (ListJobsResponse, error) {
	limit := in.Limit

	// A scoped token sees only the jobs whose target is in its scope, and
	// the totals count only those.
	var keep func(string) bool
	if len(authtoken.TargetsFrom(ctx)) > 0 {
		keep = func(target string) bool { return authtoken.Sees(ctx, target) }
	}

	result, err := d.Jobs.ListJobs(ctx, in.Status, in.Writes, limit, in.Offset, keep)
	if err != nil {
		return ListJobsResponse{}, endpoint.Internal("failed to list jobs", err)
	}

	items := make([]DetailResponse, 0, len(result.Jobs))
	names := hostnames(ctx, d, len(result.Jobs))
	for _, qj := range result.Jobs {
		item := summary(qj)
		item.TargetHost = names[item.Target]
		if item.Result, err = decode(qj.Result); err != nil {
			return ListJobsResponse{}, endpoint.Internal(
				"failed to read the result of job "+qj.ID,
				err,
			)
		}
		items = append(items, item)
	}

	return ListJobsResponse{
		TotalItems:   result.TotalCount,
		StatusCounts: result.StatusCounts,
		Items:        items,
	}, nil
}

// Get is one job, with what each agent did with it.
func Get(
	ctx context.Context,
	d Deps,
	in GetInput,
) (DetailResponse, error) {
	qj, err := visible(ctx, d, in.ID)
	if err != nil {
		return DetailResponse{}, err
	}

	out := summary(qj)
	out.TargetHost = hostnames(ctx, d, 1)[out.Target]
	if out.Result, err = decode(qj.Result); err != nil {
		return DetailResponse{}, endpoint.Internal("failed to read the result of job "+qj.ID, err)
	}
	// The responses and the states are by machine ID: two machines can have
	// the same hostname. They go in hostname order, then in machine ID order.
	for _, id := range byHostname(qj.Responses, func(r job.Response) string { return r.Hostname }) {
		r := qj.Responses[id]
		hostname := r.Hostname
		data, err := decode(r.Data)
		if err != nil {
			return DetailResponse{}, endpoint.Internal(
				"failed to read the response of "+hostname+" to job "+qj.ID, err)
		}
		out.Responses = append(out.Responses, Response{
			Hostname: hostname,
			Status:   r.Status,
			Changed:  r.Changed,
			Error:    r.Error,
			Data:     data,
			Steps:    r.Steps,
		})
		if len(r.Steps) > 0 {
			out.Chain = append(out.Chain, hostname+": "+types.FormatSteps(r.Steps))
		}
	}
	for _, te := range qj.Timeline {
		out.Timeline = append(out.Timeline, TimelineEvent{
			Timestamp: te.Timestamp.Format(time.RFC3339),
			Event:     types.AgentJobStatus(te.Event),
			Hostname:  te.Hostname,
			Message:   te.Message,
			Error:     te.Error,
		})
	}
	for _, id := range byHostname(qj.AgentStates, func(s job.AgentState) string { return s.Hostname }) {
		s := qj.AgentStates[id]
		out.AgentStates = append(out.AgentStates, AgentState{
			Hostname: s.Hostname,
			Status:   s.Status,
			Duration: s.Duration,
			Error:    s.Error,
		})
	}
	if out.DeadLetter, err = deadLettered(ctx, d, out); err != nil {
		return DetailResponse{}, endpoint.Internal("failed to list the dead letters", err)
	}

	return out, nil
}

// byHostname is the keys of m, the machine IDs, in the order of the hostname
// that hostname gives for each value, then of the machine ID.
func byHostname[V any](
	m map[string]V,
	hostname func(V) string,
) []string {
	return slices.SortedFunc(maps.Keys(m), func(a, b string) int {
		return cmp.Or(cmp.Compare(hostname(m[a]), hostname(m[b])), cmp.Compare(a, b))
	})
}

// hostnames is the hostname of each machine ID that osapi knows, read when n,
// the count of the items to name, is more than 0. It is empty when d names
// none.
func hostnames(
	ctx context.Context,
	d Deps,
	n int,
) map[string]string {
	if d.Hostnames == nil || n == 0 {
		return nil
	}

	return d.Hostnames(ctx)
}

// deadLettered reports whether a dead letter carries the job j. It reads each
// dead letter, as the stream has no key by job. A completed job was delivered,
// so it reads none.
func deadLettered(
	ctx context.Context,
	d Deps,
	j DetailResponse,
) (bool, error) {
	if j.Status == types.JobStatusCompleted {
		return false, nil
	}
	dls, _, err := d.Jobs.ListDeadLetters(ctx, math.MaxInt, 0)
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(dls, func(dl job.DeadLetter) bool { return dl.JobID == j.ID }), nil
}

// Delete removes a job from the queue.
func Delete(
	ctx context.Context,
	d Deps,
	in DeleteInput,
) (struct{}, error) {
	// A job outside the scope of the token does not exist for it.
	if len(authtoken.TargetsFrom(ctx)) > 0 {
		if _, err := visible(ctx, d, in.ID); err != nil {
			return struct{}{}, err
		}
	}

	err := d.Jobs.DeleteJob(ctx, in.ID)
	if apierr.IsMissing(err) {
		return struct{}{}, endpoint.Errorf(ErrNotFound, "job %s not found", in.ID)
	}
	if err != nil {
		return struct{}{}, endpoint.Internal("failed to delete job", err)
	}

	return struct{}{}, nil
}

// Retry sends a new job with the operation of an old one, when the token may
// send that operation itself. The old job stays.
func Retry(
	ctx context.Context,
	d Deps,
	in RetryInput,
) (CreateJobResponse, error) {
	// A retry without a target goes to _any, which a scoped token cannot
	// reach.
	target := in.Body.TargetHostname
	if target == "" {
		target = job.AnyHost
	}
	if !authtoken.InScope(ctx, target) {
		return CreateJobResponse{}, endpoint.Errorf(ErrOutOfScope,
			"target %s is outside the token's target scope %v", target, authtoken.TargetsFrom(ctx))
	}

	// A job outside the scope of the token does not exist for it.
	qj, err := visible(ctx, d, in.ID)
	if err != nil {
		return CreateJobResponse{}, err
	}
	// The rule retry_job refused a job with no operation data, and a stored
	// input that a rule of its method refuses now.
	if _, err := Sendable(ctx, qj); err != nil {
		return CreateJobResponse{}, err
	}
	if err := enabled(ctx, d, qj); err != nil {
		return CreateJobResponse{}, err
	}

	result, err := d.Jobs.RetryJob(ctx, in.ID, in.Body.TargetHostname)
	if apierr.IsMissing(err) {
		return CreateJobResponse{}, endpoint.Errorf(ErrNotFound, "job %s not found", in.ID)
	}
	if errors.Is(err, job.ErrSealedJob) {
		return CreateJobResponse{}, endpoint.Errorf(ErrSealed,
			"job %s holds secrets sealed to its own ID: send the request again", in.ID)
	}
	if err != nil {
		return CreateJobResponse{}, endpoint.Internal("failed to retry job", err)
	}

	return CreateJobResponse{
		JobID:     result.JobID,
		Status:    result.Status,
		Revision:  int64(result.Revision),
		Timestamp: result.Timestamp,
	}, nil
}

// visible is job id when it exists and the token of ctx sees it, and the
// error that a job that does not exist gets otherwise.
func visible(
	ctx context.Context,
	d Deps,
	id string,
) (*job.QueuedJob, error) {
	qj, err := d.Jobs.GetJobStatus(ctx, id)
	if apierr.IsMissing(err) || (err == nil && !authtoken.Sees(ctx, qj.Target)) {
		return nil, endpoint.Errorf(ErrNotFound, "job %s not found", id)
	}
	if err != nil {
		return nil, endpoint.Internal("failed to get job", err)
	}

	return qj, nil
}

// enabled refuses qj when it runs a behavior of an extension that a person
// disabled in the fleet, at the module version of this controller, as the
// route of the behavior refuses it.
func enabled(
	ctx context.Context,
	d Deps,
	qj *job.QueuedJob,
) error {
	op, _ := qj.Operation["type"].(string)
	name, _, _ := behavior.SplitOperation(strings.TrimPrefix(op, job.CategoryBehavior+"."))
	if !strings.Contains(name, ".") {
		return nil
	}
	denials, err := d.Jobs.ExtensionDenials(ctx)
	if err != nil {
		return endpoint.Internal("the deny list of the extensions does not read", err)
	}
	if why := extensions.Refusal(denials, name, extensions.VersionOf(name)); why != "" {
		return endpoint.Errorf(ErrDisabled, "job %s: %s", qj.ID, why)
	}

	return nil
}

// Sendable is the method of the operation of qj, when the token of ctx may
// send that operation itself.
func Sendable(
	ctx context.Context,
	qj *job.QueuedJob,
) (*behavior.Method, error) {
	op, _ := qj.Operation["type"].(string)
	rest, ok := strings.CutPrefix(op, job.CategoryBehavior+".")
	// The name of an extension's behavior has a dot: cut at the last one.
	name, method, _ := behavior.SplitOperation(rest)
	var m *behavior.Method
	b := behavior.Lookup(name)
	if ok && b != nil {
		m = b.Method(method)
	}
	if m == nil {
		return nil, endpoint.Errorf(ErrNotPermitted,
			"job %s runs %q, which is not an operation that a token can send", qj.ID, op)
	}
	if perm := b.Permission(m.PermissionVerb()); !authtoken.Granted(ctx, perm) {
		return nil, endpoint.Errorf(ErrNotPermitted,
			"Insufficient permissions. Job %s runs %s, which needs %s", qj.ID, op, perm)
	}

	return m, nil
}

// summary is the fields of a job that list and get both have, with the
// secrets of its operation masked. List and Get decode its result.
func summary(
	qj *job.QueuedJob,
) DetailResponse {
	// A job stored before targets were kept has only the host that
	// answered.
	target := qj.Target
	if target == "" {
		target = qj.Hostname
	}

	return DetailResponse{
		ID:        qj.ID,
		Status:    qj.Status,
		Created:   qj.Created,
		Target:    target,
		Operation: operation(qj.Operation),
		HostsDone: qj.HostsDone,
		Hostname:  qj.Hostname,
		UpdatedAt: qj.UpdatedAt,
		Changed:   qj.Changed,
		Error:     qj.Error,

		HostsExpected: qj.HostsExpected,
	}
}

// operation is the stored operation of a job, with its secrets masked, as
// its type and its data. It is nil for a job with no operation.
func operation(
	stored map[string]any,
) *Operation {
	redacted := redactOperation(stored)
	if redacted == nil {
		return nil
	}
	kind, _ := redacted["type"].(string)
	// A field tagged audit:"digest", such as args of command exec, is its
	// length and its SHA-256: job:read is in the read role.
	op := strings.TrimPrefix(kind, job.CategoryBehavior+".")
	if data, ok := redacted["data"].(map[string]any); ok {
		for _, name := range behavior.DigestFields()[op] {
			if v, ok := data[name]; ok {
				data[name] = behavior.Digest(v)
			}
		}
	}

	return &Operation{Type: kind, Words: strings.ReplaceAll(op, ".", " · "), Data: redacted["data"]}
}

// decode is the value of raw JSON, or nil when there is none.
func decode(
	raw json.RawMessage,
) (any, error) {
	if raw == nil {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}

	return v, nil
}

// DeadLetterGet is one dead letter, with its job. A dead letter whose target
// is outside the scope of the token is not found.
func DeadLetterGet(
	ctx context.Context,
	d Deps,
	in DeadLetterGetInput,
) (DeadLetter, error) {
	dl, err := d.Jobs.GetDeadLetter(ctx, uint64(in.Seq))
	if errors.Is(err, job.ErrNotFound) {
		return DeadLetter{}, endpoint.Errorf(ErrNotFound, "dead letter %d not found", in.Seq)
	}
	if err != nil {
		return DeadLetter{}, endpoint.Internal("failed to read the dead letter", err)
	}
	item, err := deadLetterItem(ctx, d, dl, hostnames(ctx, d, 1))
	if err != nil {
		return DeadLetter{}, endpoint.Internal("failed to read the dead letter", err)
	}
	if len(authtoken.TargetsFrom(ctx)) > 0 &&
		(item.Target == "" || !authtoken.Sees(ctx, item.Target)) {
		return DeadLetter{}, endpoint.Errorf(ErrNotFound, "dead letter %d not found", in.Seq)
	}

	return item, nil
}

// deadLetterItem is the dead letter dl as the API gives it. The operation,
// the target and the error come from the record that the controller kept of
// the job, or from the job when it kept none. job_status is the status of
// the job while the job store has it. A job store that does not answer is
// the error, not a job that is gone.
func deadLetterItem(
	ctx context.Context,
	d Deps,
	dl job.DeadLetter,
	names map[string]string,
) (DeadLetter, error) {
	item := DeadLetter{
		Seq: dl.Seq, Time: dl.Time, JobID: dl.JobID,
		Deliveries: dl.Deliveries, Consumer: dl.Consumer,
	}
	if r := dl.Record; r != nil {
		item.Target, item.Error = r.Target, r.Error
		if r.Operation != "" {
			item.Operation = operation(map[string]any{"type": r.Operation})
		}
	}
	if dl.JobID != "" {
		qj, err := d.Jobs.GetJobStatus(ctx, dl.JobID)
		switch {
		case err == nil:
			item.JobStatus = qj.Status
			if dl.Record == nil {
				s := summary(qj)
				item.Operation, item.Target, item.Error = s.Operation, s.Target, s.Error
			}
		case !errors.Is(err, job.ErrNotFound):
			return DeadLetter{}, err
		}
	}
	item.TargetHost = names[item.Target]

	return item, nil
}

// DeadLetters is a page of the dead letters, newest first, each with its
// job. A scoped token sees only the dead letters of the jobs whose target
// is in its scope, and the total counts only those.
func DeadLetters(
	ctx context.Context,
	d Deps,
	in DeadLetterListInput,
) (DeadLetterList, error) {
	limit := in.Limit
	scoped := len(authtoken.TargetsFrom(ctx)) > 0
	// A scoped token sees only some of the dead letters, so a page of them
	// all can hold fewer than a page of its own, or none. It reads them all
	// from the newest, and the scope filter then takes its page.
	offset := in.Offset
	if scoped {
		offset = 0
	}
	dls, total, err := d.Jobs.ListDeadLetters(ctx, limit, offset)
	if err == nil && scoped && total > len(dls) {
		dls, total, err = d.Jobs.ListDeadLetters(ctx, total, 0)
	}
	if err != nil {
		return DeadLetterList{}, endpoint.Internal("failed to list the dead letters", err)
	}
	out := DeadLetterList{TotalItems: total, Items: []DeadLetter{}}
	names := hostnames(ctx, d, len(dls))
	for _, dl := range dls {
		item, err := deadLetterItem(ctx, d, dl, names)
		if err != nil {
			return DeadLetterList{}, endpoint.Internal("failed to list the dead letters", err)
		}
		if scoped && (item.Target == "" || !authtoken.Sees(ctx, item.Target)) {
			continue
		}
		out.Items = append(out.Items, item)
	}
	if scoped {
		out.TotalItems = len(out.Items)
		out.Items = out.Items[min(in.Offset, len(out.Items)):]
		if len(out.Items) > limit {
			out.Items = out.Items[:limit]
		}
	}

	return out, nil
}

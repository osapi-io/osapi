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

package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// PendingMarkers is the pattern of the marker of each pending change in the
// jobs bucket, pending.<job>.<machine ID>, which the agent writes beside each
// pending result, and which the pending-confirm reconciler watches.
const PendingMarkers = pendingPrefix + ">"

// pendingPrefix is the prefix of the key of a marker.
const pendingPrefix = "pending."

// pendingRecheck is how long a change that has no final result waits before
// its marker is read again. Tests shorten it.
var pendingRecheck = 15 * time.Second

// marker is the value of the marker of a pending change.
type marker struct {
	// Tried is the key of the pending result whose confirm was sent, so the
	// confirm is sent one time for each pending result.
	Tried string `json:"tried,omitempty"`
}

// confirmFn sends the confirm of a pending change. A test replaces it. It is
// set in init, because sendConfirm reaches SettlePending, which reads
// confirmFn.
var confirmFn func(ctx context.Context, c *Client, machineID string, jobID string) error

func init() {
	confirmFn = sendConfirm
}

// sendConfirm sends the confirm job of jobID to the agent of machineID. An
// agent that does not answer in time is an error: nobody knows if the change
// is confirmed.
func sendConfirm(
	ctx context.Context,
	c *Client,
	machineID string,
	jobID string,
) error {
	_, resp, err := c.Modify(
		ctx,
		machineID,
		job.PendingCategory,
		job.OperationType(job.PendingCategory+"."+job.PendingConfirm),
		map[string]string{keyJobID: jobID},
	)
	if err == nil && resp.Status == types.AgentJobStatusTimeout {
		return job.NewResponseError(resp)
	}

	return err
}

// SettlePending settles the pending change of the marker key,
// pending.<job>.<machine ID>. A change with a pending result gets its confirm, one
// time for each pending result, and the marker records the result that it
// tried. A change whose final result is a rollback has its audit entry. The
// marker is deleted only at the final result, ok or rolled back: a confirm
// that the agent answers after its rescue is followed by the rollback that
// it reports. Until then it returns when to look again.
func (c *Client) SettlePending(
	ctx context.Context,
	key string,
) (time.Duration, error) {
	jobID, keyHost, ok := strings.Cut(strings.TrimPrefix(key, pendingPrefix), ".")
	if !strings.HasPrefix(key, pendingPrefix) || !ok {
		return 0, nil
	}
	entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read the marker %s: %w", key, err)
	}
	var m marker
	if err := json.Unmarshal(entry.Value(), &m); err != nil {
		return 0, fmt.Errorf("read the marker %s: %w", key, err)
	}
	final, pendingAt, pending, err := c.results(ctx, jobID, keyHost)
	if err != nil {
		return 0, err
	}
	switch {
	case final != nil:
		if final.Status == types.AgentJobStatusFailed &&
			final.ErrorCode == job.ErrorCodeRolledBack {
			if err := c.auditRollback(ctx, jobID, keyHost, final); err != nil {
				return 0, err
			}
		}

		return 0, c.unmark(ctx, key)
	case pending == nil || m.Tried == pendingAt:
		return pendingRecheck, nil
	}
	// The marker stays until the final result, also after a confirm that
	// was sent: a confirm that comes after the rescue has its answer, and
	// the rollback that the agent reports after it needs its entry.
	c.confirm(ctx, jobID, pending)
	data, _ := json.Marshal(marker{Tried: pendingAt})
	if _, err := c.natsClient.KVPut(ctx, c.jobsBucket, key, data); err != nil {
		return 0, fmt.Errorf("write the marker %s: %w", key, err)
	}

	return pendingRecheck, nil
}

// results are the final result of the change of jobID on the host, and its
// last pending result with its key. A result that is gone or does not
// verify is left out: the agent signs each result that it writes. A read
// that fails is the error, so an outage does not look like a missing final
// result.
func (c *Client) results(
	ctx context.Context,
	jobID string,
	keyHost string,
) (*job.Response, string, *job.Response, error) {
	keys, err := c.natsClient.KVKeys(ctx, c.jobsBucket, "responses."+jobID+"."+keyHost+".>")
	if errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil, "", nil, nil
	}
	if err != nil {
		return nil, "", nil, fmt.Errorf("list the results of %s: %w", jobID, err)
	}
	subject, err := c.subjectOf(ctx, jobID)
	if err != nil || subject == "" {
		return nil, "", nil, err
	}
	var pendingAt string
	var pending *job.Response
	for _, key := range keys {
		entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			// The result expired after the list.
			continue
		}
		if err != nil {
			return nil, "", nil, readError("result", key, err)
		}
		resp, err := c.verifyResponse(ctx, jobID, subject, entry.Value())
		if err != nil {
			continue
		}
		if resp.Status != types.AgentJobStatusPending {
			return resp, "", nil, nil
		}
		if key > pendingAt {
			pendingAt, pending = key, resp
		}
	}

	return nil, pendingAt, pending, nil
}

// subjectOf is the subject in the record of the job jobID, which names the
// machine that can answer it, or "" for a job whose record is gone.
func (c *Client) subjectOf(
	ctx context.Context,
	jobID string,
) (string, error) {
	entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, "jobs."+jobID)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return "", nil
	}
	if err != nil {
		return "", readError("job", jobID, err)
	}
	jobData, err := c.jobRecord(jobID, entry.Value())
	if err != nil {
		return "", err
	}

	return getStringField(jobData, keySubject), nil
}

// unmark deletes the marker key: its change is settled.
func (c *Client) unmark(
	ctx context.Context,
	key string,
) error {
	if err := c.natsClient.KVDelete(ctx, c.jobsBucket, key); err != nil {
		return fmt.Errorf("delete the marker %s: %w", key, err)
	}

	return nil
}

// confirm sends the confirm of the pending change of jobID to the machine
// of resp, in a pending.send_confirm span, and writes its audit entry. The
// machine ID verified the response and does not change on a rename, so the
// confirm reaches the agent also when its hostname is not the name that the
// registry resolves. The hostname is only for the log and the audit.
func (c *Client) confirm(
	ctx context.Context,
	jobID string,
	resp *job.Response,
) {
	hostname := resp.Hostname
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "pending.send_confirm",
		trace.WithAttributes(
			attribute.String("osapi.job.id", jobID),
			attribute.String("osapi.agent.hostname", hostname),
			attribute.String("osapi.agent.machine_id", resp.MachineID),
		),
	)
	defer span.End()
	err := confirmFn(ctx, c, resp.MachineID, jobID)
	err = opspan.Status(span, err)
	if err != nil {
		c.logger.WarnContext(ctx, "a pending change was not confirmed",
			slog.String(keyJobID, jobID),
			slog.String(keyHostname, hostname),
			slog.String("machine_id", resp.MachineID),
			slog.String("error", err.Error()))
		_ = c.recordChange(ctx, audit.ActorSystem, "controller", "pending.confirm", jobID,
			http.StatusInternalServerError, "the confirm of "+hostname+" failed: "+err.Error())

		return
	}
	c.logger.InfoContext(ctx, "pending change confirmed",
		slog.String(keyJobID, jobID), slog.String(keyHostname, hostname))
	_ = c.recordChange(ctx, audit.ActorSystem, "controller", "pending.confirm", jobID,
		http.StatusOK, "the confirm of "+hostname+" was sent")
}

// auditRollback records the rollback that the agent of resp reported, one
// time: no request made it, and the agent host keeps no audit log of its own.
// Two controllers can hold the lease of the reconciler for a short time, so
// a controller claims the rollback of the job on the host with a key,
// audited.<job>.<host>, that it creates. A host rolls a job back once, so the
// key has no time, and only the controller that created it writes the entry.
// An entry that cannot be written gives the claim back, and the marker
// stays, so the next reconcile of the marker writes it.
func (c *Client) auditRollback(
	ctx context.Context,
	jobID string,
	keyHost string,
	resp *job.Response,
) (err error) {
	if c.auditLog == nil {
		return nil
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "pending.audit_rollback",
		trace.WithAttributes(
			attribute.String("osapi.job.id", jobID),
			attribute.String("osapi.agent.machine_id", resp.MachineID),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()

	claim := "audited." + jobID + "." + keyHost
	if _, err = c.natsClient.KVCreate(
		ctx,
		c.jobsBucket,
		claim,
		[]byte(resp.MachineID),
	); err != nil {
		if kvconflict.Is(err) {
			// Another controller, or an earlier pass of this one, wrote it.
			return nil
		}

		return fmt.Errorf("claim the audit entry of the rollback of %s: %w", jobID, err)
	}
	if err = c.recordChange(ctx, audit.ActorAgent, resp.MachineID, "pending.rollback", jobID,
		http.StatusOK, resp.Error); err != nil {
		err = fmt.Errorf("audit the rollback of %s: %w", jobID, err)
		// A claim that stays makes each later pass skip the entry, so the
		// error says so.
		if delErr := c.natsClient.KVDelete(ctx, c.jobsBucket, claim); delErr != nil {
			return errors.Join(
				err,
				fmt.Errorf("give back the claim %s, which stays: %w", claim, delErr),
			)
		}

		return err
	}

	return nil
}

// recordChange writes the audit entry of a change that no request made. A
// write that fails does not fail the change: it is a warning.
func (c *Client) recordChange(
	ctx context.Context,
	actor audit.Actor,
	name string,
	action string,
	target string,
	code int,
	summary string,
) error {
	if c.auditLog == nil {
		return nil
	}
	if err := c.auditLog.Write(context.WithoutCancel(ctx),
		audit.Change(ctx, actor, name, action, target, code, summary)); err != nil {
		c.logger.WarnContext(ctx, "failed to write an audit entry",
			slog.String("action", action), slog.String("error", err.Error()))

		return err
	}

	return nil
}

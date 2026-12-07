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
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// confirmFn sends the confirm of a pending change. A test replaces it. It is
// set in init, because sendConfirm reaches confirm, which reads confirmFn.
var confirmFn func(ctx context.Context, c *Client, machineID string, jobID string) error

func init() {
	confirmFn = sendConfirm
}

// sendConfirm sends the confirm job of jobID to the agent of machineID.
func sendConfirm(
	ctx context.Context,
	c *Client,
	machineID string,
	jobID string,
) error {
	_, _, err := c.Modify(
		ctx,
		machineID,
		job.PendingCategory,
		job.OperationType(job.PendingCategory+"."+job.PendingConfirm),
		map[string]string{"job_id": jobID},
	)

	return err
}

// ConfirmPending confirms each pending change, until ctx ends. A pending
// result shows that the agent writes to NATS after the change, and the
// confirm job shows that the controller reaches the agent. The agent then
// makes the change managed and writes its final result. A change that has
// its final result is not confirmed again.
func (c *Client) ConfirmPending(
	ctx context.Context,
) error {
	updates, err := c.natsClient.KVWatch(ctx, c.jobsBucket, "responses.>")
	if err != nil {
		return fmt.Errorf("watch the responses: %w", err)
	}
	// The watch returns after each confirm that it started.
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return nil
		case entry, ok := <-updates:
			if !ok {
				return nil
			}
			if entry == nil {
				continue
			}
			resp, err := c.verifyResponse(ctx, entry.Value())
			if err != nil {
				continue
			}
			jobID, keyHost, ok := pendingKey(entry.Key())
			if !ok {
				continue
			}
			if resp.Status == types.AgentJobStatusFailed &&
				resp.ErrorCode == job.ErrorCodeRolledBack {
				c.auditRollback(ctx, jobID, keyHost, resp)

				continue
			}
			c.startConfirm(ctx, jobID, resp, &wg)
		}
	}
}

// startConfirm confirms the change of resp in the background when it is
// pending: the request that gets the pending result starts it at once, and
// the watch starts it for a result that the agent writes later. A change
// whose confirm runs is not confirmed again. wg, when not nil, waits for it.
func (c *Client) startConfirm(
	ctx context.Context,
	jobID string,
	resp *job.Response,
	wg *sync.WaitGroup,
) {
	if resp.Status != types.AgentJobStatusPending {
		return
	}
	key := jobID + "/" + resp.MachineID
	if _, busy := c.confirming.LoadOrStore(key, true); busy {
		return
	}
	if wg != nil {
		wg.Add(1)
	}
	go func() {
		if wg != nil {
			defer wg.Done()
		}
		defer c.confirming.Delete(key)
		c.confirm(context.WithoutCancel(ctx), jobID, sanitizeKeyForNATS(resp.Hostname), resp)
	}()
}

// confirm sends the confirm of the pending change of jobID to the machine
// of resp, unless the change already has its final result. The machine ID
// verified the response and does not change on a rename, so the confirm
// reaches the agent also when its hostname is not the name that the
// registry resolves. The hostname is only for the log and the audit.
func (c *Client) confirm(
	ctx context.Context,
	jobID string,
	keyHost string,
	resp *job.Response,
) {
	if c.settled(ctx, jobID, keyHost) {
		return
	}
	hostname := resp.Hostname
	ctx, span := opspan.Root(ctx, tracerName, "pending.send_confirm",
		attribute.String("osapi.job.id", jobID),
		attribute.String("osapi.agent.hostname", hostname),
		attribute.String("osapi.agent.machine_id", resp.MachineID))
	err := confirmFn(ctx, c, resp.MachineID, jobID)
	_ = opspan.End(span, err)
	if err != nil {
		c.logger.WarnContext(ctx, "a pending change was not confirmed",
			slog.String("job_id", jobID),
			slog.String("hostname", hostname),
			slog.String("machine_id", resp.MachineID),
			slog.String("error", err.Error()))
		_ = c.recordChange(ctx, audit.ActorSystem, "controller", "pending.confirm", jobID,
			http.StatusInternalServerError, "the confirm of "+hostname+" failed: "+err.Error())

		return
	}
	c.logger.InfoContext(ctx, "pending change confirmed",
		slog.String("job_id", jobID), slog.String("hostname", hostname))
	_ = c.recordChange(ctx, audit.ActorSystem, "controller", "pending.confirm", jobID,
		http.StatusOK, "the confirm of "+hostname+" was sent")
}

// auditRollback records the rollback that the agent of resp reported, one
// time: no request made it, and the agent host keeps no audit log of its own.
// The watch replays each response of the bucket when a controller starts, and
// each controller sees each response, so a controller claims the rollback of
// the job on the host with a key, audited.<job>.<host>, that it creates. A
// host rolls a job back once, so the key has no time, and only the controller
// that created it writes the entry. A rollback that came while no controller
// ran gets its entry at the next start. An entry that cannot be written gives
// the claim back, so the next replay writes it.
func (c *Client) auditRollback(
	ctx context.Context,
	jobID string,
	keyHost string,
	resp *job.Response,
) {
	if c.auditLog == nil {
		return
	}
	ctx, span := opspan.Root(ctx, tracerName, "pending.audit_rollback",
		attribute.String("osapi.job.id", jobID),
		attribute.String("osapi.agent.machine_id", resp.MachineID))
	var err error
	defer func() { _ = opspan.End(span, err) }()

	claim := "audited." + jobID + "." + keyHost
	if _, err = c.natsClient.KVCreate(
		ctx,
		c.jobsBucket,
		claim,
		[]byte(resp.MachineID),
	); err != nil {
		if errors.Is(err, jetstream.ErrKeyExists) {
			// Another controller, or an earlier pass of this one, wrote it.
			err = nil

			return
		}
		c.logger.WarnContext(ctx, "a rollback was not claimed for its audit entry",
			slog.String("job_id", jobID), slog.String("error", err.Error()))

		return
	}
	if err = c.recordChange(ctx, audit.ActorAgent, resp.MachineID, "pending.rollback", jobID,
		http.StatusOK, resp.Error); err != nil {
		_ = c.natsClient.KVDelete(ctx, c.jobsBucket, claim)
	}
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

// settled is whether the change of jobID on the host already has its final
// result: a response that is not pending. The agent can write more than one
// pending result, so a count of the responses does not tell.
func (c *Client) settled(
	ctx context.Context,
	jobID string,
	keyHost string,
) bool {
	keys, err := c.natsClient.KVKeys(ctx, c.jobsBucket, "responses."+jobID+"."+keyHost+".>")
	if err != nil {
		return false
	}
	for _, key := range keys {
		entry, err := c.natsClient.KVGet(ctx, c.jobsBucket, key)
		if err != nil {
			continue
		}
		resp, err := c.verifyResponse(ctx, entry.Value())
		if err == nil && resp.Status != types.AgentJobStatusPending {
			return true
		}
	}

	return false
}

// pendingKey is the job and the host of a response key,
// responses.<job>.<host>.<time>.
func pendingKey(
	key string,
) (string, string, bool) {
	parts := strings.Split(key, ".")
	if len(parts) != 4 || parts[0] != "responses" {
		return "", "", false
	}

	return parts[1], parts[2], true
}

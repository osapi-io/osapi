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
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// getIdentityFn dispatches to the identity resolution function.
// Overridable in tests via export_test.go.
var getIdentityFn = identity.GetIdentity

// Start starts the agent without blocking. Call Stop to shut down. An error
// is a start that did not work: the identity, the PKI enrollment or a fatal
// preflight check failed. The agent then runs nothing, and the process exits,
// so that its supervisor starts it again.
func (a *Agent) Start() error {
	if a.meterErr != nil {
		return fmt.Errorf("the job metrics: %w", a.meterErr)
	}
	// IsReady reads the context from the health server's goroutine.
	a.lifecycleMu.Lock()
	a.ctx, a.cancel = context.WithCancel(context.Background())
	a.lifecycleMu.Unlock()
	a.startedAt = time.Now()
	a.binarySum = binarySum(a.appFs)
	a.setState(types.AgentReady)

	a.logger.Info("starting node agent")

	// Resolve agent identity (machine ID + hostname).
	ident, err := getIdentityFn(a.appFs, a.appConfig.Agent.Hostname)
	if err != nil {
		a.cancel()

		return fmt.Errorf("resolve the agent's identity: %w", err)
	}
	a.machineID = ident.MachineID
	a.setHostname(ident.Hostname)
	if ident.HostnameErr != nil {
		a.logger.Warn("the agent starts with no name of the host",
			slog.String("hostname", ident.Hostname),
			slog.String("error", ident.HostnameErr.Error()))
	}

	a.logger.Info(
		"agent configuration",
		slog.String("machine_id", a.machineID),
		slog.String("hostname", a.currentHostname()),
		slog.Int("max_jobs", a.appConfig.Agent.MaxJobs),
		slog.Any("labels", a.appConfig.Agent.Labels),
	)

	// PKI enrollment: the agent is always admitted before it takes a job.
	if err := a.handlePKIEnrollment(a.ctx); err != nil {
		a.cancel()

		return fmt.Errorf("PKI enrollment: %w", err)
	}

	a.refreshPrograms()

	// The staged file of a write that the last run did not end is stale.
	if err := managedfile.Sweep(a.appFs, time.Now()); err != nil {
		a.logger.Warn("remove the stale staged files", slog.String("error", err.Error()))
	}

	// The agent has no path to root but the root broker.
	{
		results, ok := RunPreflight(a.ctx, a.appFs,
			privileged.NewClient(behavior.PlatformName(detectFn())), detectFn())
		for _, r := range results {
			if r.Passed {
				continue
			}
			level := slog.LevelWarn
			if r.Fatal {
				level = slog.LevelError
			}
			a.logger.Log(
				a.ctx,
				level,
				"preflight check failed",
				slog.String("check", r.Name),
				slog.String("error", r.Error),
			)
		}

		if !ok {
			a.cancel()

			return errors.New("a preflight check failed, so the agent cannot start")
		}

		a.logger.Info("preflight checks done")
	}

	// The first job and the first facts obey the deny list of the
	// extensions, so the agent reads it before the consumers and the loops.
	if err := a.followDenied(a.ctx); err != nil {
		a.logger.Warn("the agent runs no extension until it reads the deny list",
			slog.String("error", err.Error()))
	}

	// Start consuming messages only when not pending enrollment, and
	// before the first heartbeat: the consumers deliver only the jobs sent
	// after they exist, so an agent that shows Ready must have them
	// (osapi-io/osapi#1560). Pending agents are visible (heartbeat) but
	// don't process jobs.
	pending := a.State() == types.AgentPending
	if !pending {
		// The first consumer of the agent filters on the labels of the
		// controller's config of the agent too. One that filtered on the
		// labels of the file only would pass the jobs of the other labels
		// that came while the agent was away, and they would be lost.
		if err := a.applyConfig(a.ctx); err != nil {
			a.logger.Warn("the first job consumers filter on the labels of the file only",
				slog.String("error", err.Error()))
		}
		a.startConsumers()
	}

	// The loops run also in Pending, so the agent is visible.
	if err := a.startLoops(a.ctx); err != nil {
		a.cancel()

		return err
	}
	a.lifecycle(a.ctx, "started", "started, version "+a.versionOrUnknown())

	if pending {
		a.logger.Info(
			"waiting for admission; run osapi pki key get --name agent on this machine, and give its fingerprint to osapi client admission admit",
			slog.String("machine_id", a.machineID),
			slog.String("fingerprint", a.pkiManager.Fingerprint()),
		)
	}

	a.started = true
	a.logger.Info("node agent started successfully")

	return nil
}

// Stop gracefully shuts down the agent. It takes no new job, and waits up to
// agent.shutdown_timeout for the jobs that run, so that each one sends its
// answer before the agent leaves the registry. A job that still runs then is
// cut: the agent writes its marker, which the controller audits as job.cut,
// and its message comes back to the next start. Then Stop stops the loops,
// deletes the registration, and waits for the rest of its work until ctx
// ends: the consumers too when it cut no job. The caller closes the
// connection to NATS after it.
func (a *Agent) Stop(
	ctx context.Context,
) {
	a.logger.Info("node agent shutting down")
	if a.started {
		a.lifecycle(ctx, "stopped", "stopped")
	}
	a.stopIntake()
	cut := a.waitJobs(ctx)
	a.cancel()
	if a.loops != nil {
		a.loops.Stop(ctx)
	}
	if a.started && a.registryBucket != "" {
		a.deregister(ctx)
	}

	done := make(chan struct{})
	go func() {
		// NATS gives a cut job to the next start, so the stop does not
		// wait for its consumer.
		if !cut {
			a.consumerWg.Wait()
		}
		a.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		a.logger.Info("node agent stopped gracefully")
	case <-ctx.Done():
		a.logger.Warn("node agent shutdown timed out")
	}
}

// stopIntake stops the job consumers, so that the agent takes no new job. A
// job that runs goes on.
func (a *Agent) stopIntake() {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	a.cancelConsumersLocked()
}

// waitJobs waits until each consumer stopped, which it does after its jobs
// end, up to agent.shutdown_timeout or the end of ctx. It cuts each job that
// still runs then, and tells whether it cut one.
func (a *Agent) waitJobs(
	ctx context.Context,
) bool {
	done := make(chan struct{})
	go func() {
		a.consumerWg.Wait()
		close(done)
	}()
	limit, err := configDuration("agent.shutdown_timeout", a.appConfig.Agent.ShutdownTimeout)
	if err != nil {
		// The config validates the duration: a stop with none cuts at once.
		a.logger.Warn("the stop does not wait for the jobs", slog.String("error", err.Error()))
	}
	wait, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	select {
	case <-done:
		return false
	case <-wait.Done():
		return a.cut(ctx)
	}
}

// runningJob is a job that the agent runs: its operation, and whether it is
// a job of the system, which no API token made.
type runningJob struct {
	operation string
	system    bool
}

// claim records that the agent takes the job id, before it reads the job,
// and tells whether the agent did not run it already. A second delivery of a
// job that the agent runs gets false. track then names the job.
func (a *Agent) claim(
	id string,
) bool {
	a.runningMu.Lock()
	defer a.runningMu.Unlock()
	if _, ok := a.running[id]; ok {
		return false
	}
	if a.running == nil {
		a.running = map[string]runningJob{}
	}
	a.running[id] = runningJob{}

	return true
}

// track records that the agent runs the job id, of operation, a job of the
// system or not, and signals a cordon that waits: a claimed job counted as a
// job of a user until track named it.
func (a *Agent) track(
	id string,
	operation string,
	system bool,
) {
	a.runningMu.Lock()
	defer a.runningMu.Unlock()
	if a.running == nil {
		a.running = map[string]runningJob{}
	}
	a.running[id] = runningJob{operation: operation, system: system}
	select {
	case a.endedLocked() <- struct{}{}:
	default:
	}
}

// untrack records that the job id ended, and signals a cordon that waits.
func (a *Agent) untrack(
	id string,
) {
	a.runningMu.Lock()
	defer a.runningMu.Unlock()
	delete(a.running, id)
	select {
	case a.endedLocked() <- struct{}{}:
	default:
	}
}

// endedLocked is the channel that the end of a job signals. The caller holds
// runningMu.
func (a *Agent) endedLocked() chan struct{} {
	if a.ended == nil {
		a.ended = make(chan struct{}, 1)
	}

	return a.ended
}

// userJobs is the count of the jobs that run and are not of the system, and
// the channel that the end of a job signals.
func (a *Agent) userJobs() (int, chan struct{}) {
	a.runningMu.Lock()
	defer a.runningMu.Unlock()
	n := 0
	for _, j := range a.running {
		if !j.system {
			n++
		}
	}

	return n, a.endedLocked()
}

// cut writes the marker of each job that still runs, in the cut.<job>.<host>
// key of the jobs bucket: the agent stops before the job ends. The
// controller writes its audit entry and counts it. A marker that does not
// write is logged. It tells whether a job still ran.
func (a *Agent) cut(
	ctx context.Context,
) bool {
	a.runningMu.Lock()
	jobs := maps.Clone(a.running)
	a.runningMu.Unlock()
	// A job that the agent claimed and did not start has no operation: the
	// stop does not cut it, and NATS gives it again.
	maps.DeleteFunc(jobs, func(_ string, j runningJob) bool { return j.operation == "" })
	for _, id := range slices.Sorted(maps.Keys(jobs)) {
		a.logger.Warn("the agent stops before the job ends",
			slog.String("job_id", id), slog.String("operation", jobs[id].operation))
		// The ctx of the stop can be over when the cut runs: the marker still
		// writes.
		if err := a.jobClient.WriteCut(
			context.WithoutCancel(ctx), id, a.machineID, jobs[id].operation,
		); err != nil {
			a.logger.Warn("the cut of the job is not recorded",
				slog.String("job_id", id), slog.String("error", err.Error()))
		}
	}

	return len(jobs) > 0
}

// lifecycle writes an event of the agent's own lifecycle to its timeline. A
// failed write is logged: the agent runs without it.
func (a *Agent) lifecycle(
	ctx context.Context,
	event string,
	message string,
) {
	a.timelineEvent(context.WithoutCancel(ctx), a.currentHostname(), event, message)
}

// timelineEvent writes event of the agent as hostname to its timeline, and
// logs a write that fails: a missing event loses no work.
func (a *Agent) timelineEvent(
	ctx context.Context,
	hostname string,
	event string,
	message string,
) {
	if err := a.jobClient.WriteAgentTimelineEvent(
		ctx, a.machineID, hostname, event, message,
		job.Actor{Kind: job.ActorAgent, Name: a.machineID},
	); err != nil {
		a.logger.Warn("failed to write a timeline event",
			slog.String("event", event),
			slog.String("error", err.Error()),
		)
	}
}

// versionOrUnknown is the agent's version, or "unknown" when SetVersion did
// not set one.
func (a *Agent) versionOrUnknown() string {
	if a.version == "" {
		return "unknown"
	}

	return a.version
}

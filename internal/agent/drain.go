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
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/reconcilers/agentheartbeat"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// checkDrainFlag reads the drain flag via the job client: "" with none,
// job.CordonFlag for the cordon of an upgrade, and else a drain. Drain flags
// are stored in the main KV bucket (longer TTL than registry).
func (a *Agent) checkDrainFlag(
	ctx context.Context,
	machineID string,
) (string, error) {
	return a.jobClient.CheckDrainFlag(ctx, machineID)
}

// drainStuckAfter is how long a drain waits for its consumers before it
// reports the DrainStuck condition. A consumer stops once its fetch ends,
// so a healthy drain takes well under this.
var drainStuckAfter = time.Minute

// handleDrainDetection checks the drain flag on each run of agent-config. On
// a drain of a Ready agent it cancels the consumers and moves to Draining at
// once; finishDrain waits for them in its own goroutine and moves to
// Cordoned. No loop waits for a consumer, so a slow or stuck consumer cannot
// stop the agent from heartbeating (#876). On an undrain of a Cordoned agent
// it starts the consumers and moves to Ready. An undrain that comes while the
// agent is still Draining waits for the drain to finish, and applies at the
// next run.
//
// The cordon of an upgrade, job.CordonFlag, keeps the consumers: the agent
// moves to Draining, takes only the jobs of the system, and finishCordon
// moves it to Cordoned when the other jobs ended. The end of the flag moves
// it to Ready. A drain of a person while it is cordoned stops its consumers.
func (a *Agent) handleDrainDetection(
	ctx context.Context,
	machineID string,
	hostname string,
) error {
	flag, err := a.checkDrainFlag(ctx, machineID)
	drainRequested, cordon := flag != "" && flag != job.CordonFlag, flag == job.CordonFlag
	if err != nil {
		// The flag is unknown, not absent: keep the state until a read
		// answers, so an outage does not undrain a cordoned agent.
		return fmt.Errorf("read the drain flag, the state stays: %w", err)
	}

	// The transition is taken under the lock: reading the state, moving the
	// consumers, and recording the new state are one step, so an enrollment
	// acceptance arriving now waits rather than interleaving with it. The
	// timeline event, a call to NATS, is written after the lock, so a slow
	// NATS does not hold State and the enrollment for its length.
	a.lifecycleMu.Lock()
	var event, message string
	var drained *sync.WaitGroup
	switch {
	case drainRequested && (a.state == types.AgentReady || a.cordoned):
		a.logger.Info("drain detected, stopping job consumption")
		drained = a.cancelConsumersLocked()
		a.state, a.cordoned = types.AgentDraining, false
		event, message = "drain", "Drain initiated"
		// Counted under the lock, so a Stop that waits on wg now waits for
		// finishDrain, which starts after the unlock.
		a.wg.Add(1)

	case cordon && a.state == types.AgentReady:
		a.logger.Info("cordon detected, taking only the jobs of the system")
		a.state, a.cordoned = types.AgentDraining, true
		event, message = "cordon", "Cordoned for its upgrade: takes only the jobs of the system"
		a.wg.Add(1)

	case flag == "" && a.cordoned:
		a.logger.Info("uncordon detected, taking each job again")
		a.state, a.cordoned = types.AgentReady, false
		event, message = "uncordon", "Resumed accepting jobs"

	case !drainRequested && !a.cordoned && a.state == types.AgentCordoned:
		a.logger.Info("undrain detected, resuming job consumption")
		a.startConsumersLocked()
		a.state = types.AgentReady
		event, message = "undrain", "Resumed accepting jobs"
	}
	a.lifecycleMu.Unlock()

	if event == "" {
		return nil
	}
	a.timelineEvent(ctx, hostname, event, message)
	switch event {
	case "drain":
		go a.finishDrain(drained, hostname)
	case "cordon":
		go a.finishCordon(hostname)
	}

	return nil
}

// finishCordon waits until no job that is not of the system runs, then moves
// a cordoned agent from Draining to Cordoned: the Cluster reconciler then
// sends the install update. An agent that a person drained, or that the end
// of the cordon moved, stays as it is.
func (a *Agent) finishCordon(
	hostname string,
) {
	defer a.wg.Done()

	// The ctx of the agent, not of the run: a job can take longer than the
	// deadline of the run.
	ctx := a.ctx
	for {
		n, ended := a.userJobs()
		if n == 0 {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-ended:
		}
	}

	a.lifecycleMu.Lock()
	cordoned := a.cordoned && a.state == types.AgentDraining
	if cordoned {
		a.state = types.AgentCordoned
	}
	a.lifecycleMu.Unlock()

	if cordoned {
		a.logger.Info("all jobs ended, agent cordoned for its upgrade")
		a.timelineEvent(ctx, hostname, "cordoned", "All jobs completed")
		a.wake(ctx, agentheartbeat.Reconciler.Name())
	}
}

// isCordoned is whether the agent is cordoned for its upgrade.
func (a *Agent) isCordoned() bool {
	a.lifecycleMu.RLock()
	defer a.lifecycleMu.RUnlock()

	return a.cordoned
}

// finishDrain waits for the consumers of a drained set to stop, then moves
// the agent from Draining to Cordoned. When they take longer than
// drainStuckAfter it logs a warning and sets drainStuck, which the
// heartbeat reports as the DrainStuck condition, and goes on waiting. A
// stop ends the wait: the stop does not wait for a job that it cut.
func (a *Agent) finishDrain(
	set *sync.WaitGroup,
	hostname string,
) {
	defer a.wg.Done()

	// The ctx of the agent, not of the run: a job can take longer than the
	// deadline of the run.
	ctx := a.ctx

	if set != nil {
		done := make(chan struct{})
		go func() {
			set.Wait()
			close(done)
		}()

		select {
		case <-done:
		case <-ctx.Done():
			return
		case <-time.After(drainStuckAfter):
			a.logger.Warn(
				"drain stuck: job consumers have not stopped",
				slog.Duration("after", drainStuckAfter),
			)
			a.lifecycleMu.Lock()
			a.drainStuck = true
			a.lifecycleMu.Unlock()
			select {
			case <-done:
			case <-ctx.Done():
				return
			}
		}
	}

	a.lifecycleMu.Lock()
	a.drainStuck = false
	cordoned := a.state == types.AgentDraining
	if cordoned {
		a.state = types.AgentCordoned
	}
	a.lifecycleMu.Unlock()

	if cordoned {
		a.logger.Info("all consumers stopped, agent cordoned")
		a.timelineEvent(ctx, hostname, "cordoned", "All jobs completed")
		a.wake(ctx, agentheartbeat.Reconciler.Name())
	}
}

// drainCondition is the DrainStuck condition of the agent, for the
// heartbeat.
func (a *Agent) drainCondition() job.Condition {
	a.lifecycleMu.RLock()
	stuck := a.drainStuck
	a.lifecycleMu.RUnlock()

	c := job.Condition{
		Type:               types.ConditionDrainStuck,
		Status:             stuck,
		LastTransitionTime: transitionTime(types.ConditionDrainStuck, stuck, a.prevConditions),
	}
	if stuck {
		c.Reason = "job consumers have not stopped since the drain"
	}

	return c
}

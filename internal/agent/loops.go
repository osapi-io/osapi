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
	"time"

	"github.com/nats-io/nats.go"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/agentconfig"
	"github.com/osapi-io/osapi/internal/reconcilers/agentenroll"
	"github.com/osapi-io/osapi/internal/reconcilers/agentfacts"
	"github.com/osapi-io/osapi/internal/reconcilers/agentfollow"
	"github.com/osapi-io/osapi/internal/reconcilers/agentheartbeat"
	"github.com/osapi-io/osapi/internal/reconcilers/agentpending"
	"github.com/osapi-io/osapi/internal/reconcilers/agentrenew"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// newManagerFn makes the manager of the loops (injectable for testing).
var newManagerFn = reconciler.NewSteps

// startLoops starts the loops of the agent, which its reconcilers run until
// ctx, the ctx of the agent, ends. A loop with nothing to keep does not run:
// agent-enroll in an agent that is admitted, agent-renew in an agent whose NATS
// user has no JWT, and agent-heartbeat with no registry.
func (a *Agent) startLoops(
	ctx context.Context,
) error {
	steps := map[*reconciler.Definition]reconciler.Step{
		reconciler.Lookup(agentconfig.Reconciler.Name()): a.followConfig,
		reconciler.Lookup(agentfollow.Reconciler.Name()): a.follow,
	}
	if a.registryBucket != "" {
		steps[reconciler.Lookup(agentheartbeat.Reconciler.Name())] = a.heartbeat
	}
	if a.State() == types.AgentPending {
		answer := reconciler.Keep(
			func(context.Context) (*nats.Subscription, error) { return a.serveEnrollment(ctx) },
			a.natsClient.Refusal,
		)
		steps[reconciler.Lookup(agentenroll.Reconciler.Name())] = func(ctx context.Context) error {
			return a.enroll(ctx, answer)
		}
	}
	if a.pending != nil {
		steps[reconciler.Lookup(agentpending.Reconciler.Name())] = a.reportPending
	}
	if s, err := readJoin(a.appFs, a.appConfig.Agent.PKI.KeyDir); err == nil && s.CredsFile != "" {
		steps[reconciler.Lookup(agentrenew.Reconciler.Name())] = func(ctx context.Context) error {
			return a.renewIfDue(ctx, s)
		}
	}
	err := reconciler.Provide(reconciler.Lookup(agentfacts.Reconciler.Name()),
		func() agentfacts.Deps { return agentfacts.Deps{Collect: a.collectFacts} })
	//nolint:errcheck // the rule positive_duration of the key makes it a duration
	resync, _ := time.ParseDuration(a.appConfig.Agent.Reconcilers.Resync)
	loops, merr := newManagerFn(reconciler.Config{
		Resync:      resync,
		Workers:     a.appConfig.Agent.Reconcilers.Workers,
		Process:     reconciler.ProcessAgent,
		Definitions: []*reconciler.Definition{reconciler.Lookup(agentfacts.Reconciler.Name())},
		Log:         a.logger,
	}, steps)
	if err := errors.Join(err, merr); err != nil {
		return fmt.Errorf("make the loops of the agent: %w", err)
	}
	a.loops = loops
	loops.Start(ctx)
	a.wg.Go(func() { a.wakeForRenames(ctx) })

	return nil
}

// wake runs the loop name now, for a new value that does not wait for the
// interval. It does not wait for the run: a ctx that ended ends the wait at
// once, and the run goes on.
func (a *Agent) wake(
	ctx context.Context,
	name string,
) {
	if a.loops == nil {
		return
	}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	//nolint:errcheck // the error is the end of the ctx, or a loop that does not run
	_ = a.loops.Wake(ended, name)
}

// wakeForRenames registers the agent again for each job that renamed its host,
// until ctx ends. noteRename waits for the registration, so that the next
// request finds the host under its new name.
func (a *Agent) wakeForRenames(
	ctx context.Context,
) {
	for {
		select {
		case <-ctx.Done():
			return
		case done := <-a.renamed:
			//nolint:errcheck // the error is the end of ctx, or an agent with no registry
			_ = a.loops.Wake(ctx, agentheartbeat.Reconciler.Name())
			close(done)
		}
	}
}

// follow follows the rotation of the controller's key, then of the certificate
// of the NATS server, one time. A part that fails does not hold the other one.
// The registration reports the next key and the next certificate, which the
// controller waits for, so a change of them registers again at once.
func (a *Agent) follow(
	ctx context.Context,
) error {
	current, next := a.controllerKeys()
	cert := a.natsCertNext.Load()
	keyErr := a.followControllerKey(ctx)
	nextCert, certErr := a.followNATSCert(ctx)
	a.natsCertNext.Store(&nextCert)
	nowCurrent, nowNext := a.controllerKeys()
	if nowCurrent != current || nowNext != next || cert == nil || *cert != nextCert {
		a.wake(ctx, agentheartbeat.Reconciler.Name())
	}

	return errors.Join(keyErr, certErr)
}

// followConfig applies what a person asks of the agent, one time: its drain
// state, the keys in its files, the config that the controller signed and
// the deny list of the extensions. A part that fails does not hold the other
// ones. A change registers the agent again at once.
func (a *Agent) followConfig(
	ctx context.Context,
) error {
	state, fingerprint := a.State(), a.pkiFingerprint()
	_, version := a.settings()
	drainErr := a.handleDrainDetection(ctx, a.machineID, a.currentHostname())
	a.reloadKeys()
	configErr := a.applyConfig(ctx)
	deniedErr := a.followDenied(ctx)
	_, applied := a.settings()
	if a.State() != state || a.pkiFingerprint() != fingerprint || applied != version {
		a.wake(ctx, agentheartbeat.Reconciler.Name())
	}

	return errors.Join(drainErr, configErr, deniedErr)
}

// enroll asks the controller to admit the agent, while it is pending. answer
// is the subscription to the answer: it is there before the request, so the
// answer finds it, and it stops when the agent is admitted.
//
// The request goes over core NATS, with no delivery guarantee: a controller
// that was down, or a broker that dropped it, would leave the agent pending
// for ever. A request that comes again is safe, because the controller keeps
// one for each machine ID.
func (a *Agent) enroll(
	ctx context.Context,
	answer *reconciler.Subscription,
) error {
	if a.State() != types.AgentPending {
		answer.Stop()

		return nil
	}
	if err := answer.Check(ctx); err != nil {
		return err
	}

	return a.publishEnrollmentRequest(ctx)
}

// settings are the config of the agent now, and the version of the
// controller's config that is in it. agent-config changes them while the other
// loops read them.
func (a *Agent) settings() (config.Config, int) {
	a.lifecycleMu.RLock()
	defer a.lifecycleMu.RUnlock()

	return a.appConfig, a.configVersion
}

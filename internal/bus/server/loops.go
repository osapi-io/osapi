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

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/heartbeat"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/limits"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerkeyrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/natsfollow"
	"github.com/osapi-io/osapi/internal/reconcilers/natsheartbeat"
	"github.com/osapi-io/osapi/internal/telemetry/process"
)

// hostnameFn returns the name of the host (injectable for testing).
var hostnameFn = os.Hostname

// newManagerFn makes the manager of the loops (injectable for testing).
var newManagerFn = reconciler.NewSteps

// identityFn reads the machine ID of the host (injectable for testing).
var identityFn = identity.GetIdentity

// StartLoops starts the loops of the server, which its reconcilers run until
// ctx ends or Stop: its registration, with version, the build version of the
// binary, and crypto, the crypto of the process; the follow of the
// controller's key and of the server's certificate; and the answer to the key
// of a controller on a different host. A loop whose bucket the config does not
// name does not run.
func (s *Server) StartLoops(
	ctx context.Context,
	version string,
	conditions config.ProcessConditions,
	crypto *cryptoreport.Report,
) error {
	steps := map[*reconciler.Definition]reconciler.Step{}
	if s.registryBucket == "" {
		s.log.Warn("no registry KV bucket, NATS heartbeat skipped")
	} else {
		s.heartbeat = heartbeat.New(s.log, s.registration(version, conditions, crypto))
		steps[reconciler.Lookup(natsheartbeat.Reconciler.Name())] = s.heartbeat.Write
		// A switch of the certificate is an event of the timeline of the server.
		s.certs.Event = s.heartbeat.Event
	}
	if s.followKey {
		steps[reconciler.Lookup(natsfollow.Reconciler.Name())] = s.followControllerKey
		steps[reconciler.Lookup(controllerkeyrequests.Reconciler.Name())] = reconciler.Keep(
			func(context.Context) (*nats.Subscription, error) { return s.serveControllerKey(ctx) },
			s.nc.Refusal,
		).Check
	}
	//nolint:errcheck // the rule min_duration of the key makes it a duration
	resync, _ := time.ParseDuration(s.cfg.Reconcilers.Resync)
	loops, err := newManagerFn(reconciler.Config{
		Resync:  resync,
		Workers: s.cfg.Reconcilers.Workers,
		Process: reconciler.ProcessNATS,
		KV:      s.nc,
		Buckets: map[reconciler.Bucket]string{reconciler.BucketState: s.certs.Bucket},
		Log:     s.log,
	}, steps)
	if err != nil {
		return fmt.Errorf("make the loops of NATS: %w", err)
	}
	s.loops = loops
	s.loops.Start(ctx)
	if s.followKey {
		// The server subscribes to the keys of a controller before StartLoops
		// returns, and NATS has the subscription when the client flushes it, a
		// moment later. A ctx that ended subscribes to none.
		//nolint:errcheck // see above
		_ = s.loops.Wake(ctx, controllerkeyrequests.Reconciler.Name())
	}

	return nil
}

// registration is what the heartbeat of the server writes. A host with no name
// is unknown, and one whose machine ID does not read has none: the cluster
// group then refuses a spec, which it cannot compare with the host of NATS.
func (s *Server) registration(
	version string,
	conditions config.ProcessConditions,
	crypto *cryptoreport.Report,
) heartbeat.Options {
	hostname, err := hostnameFn()
	if err != nil {
		s.log.Warn(
			"failed to resolve hostname for NATS heartbeat, using 'unknown'",
			slog.String("error", err.Error()),
		)
		hostname = "unknown"
	}
	machineID := ""
	if id, err := identityFn(hostFS, ""); err == nil {
		machineID = id.MachineID
	} else {
		s.log.Warn("the registration of NATS has no machine ID",
			slog.String("error", err.Error()))
	}

	return heartbeat.Options{
		KV:             s.nc,
		RegistryBucket: s.registryBucket,
		Hostname:       hostname,
		MachineID:      machineID,
		Version:        version,
		Component:      componentNATS,
		Process:        process.New(),
		Thresholds: process.ConditionThresholds{
			MemoryPressureBytes: conditions.MemoryPressureBytes,
			HighCPUPercent:      conditions.HighCPUPercent,
		},
		SubComponents: func() map[string]job.SubComponentInfo { return SubComponents(s.cfg) },
		Loops:         func() []job.Loop { return s.loops.Loops() },
		Crypto:        crypto,
		StateBucket:   s.stateBucket,
		Limits:        func() ([]job.Limit, error) { return limits.Read(hostFS, initsys.NATSLimits) },
		Unapplied: limits.Unapplied(runtime.GOOS, map[string]int{
			"nats.resources.systemd": len(s.resources.Systemd),
		}),
		NearPercent: s.resources.NearPercent,
	}
}

// followControllerKey follows the rotation of the controller's key, and then
// the rotation of the server's certificate, one time. It reads controller.pub
// again each time, also when it has a key: the install copies the key after the
// controller starts, and osapi cluster apply gives a server that missed a
// rotation its key again. A part that fails does not hold the other ones.
func (s *Server) followControllerKey(
	ctx context.Context,
) error {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()

	return errors.Join(s.follower.Load(ctx), s.follower.Follow(ctx), s.certs.Follow(ctx))
}

// serveControllerKey subscribes to the keys that a controller on a different
// host from NATS sends, and answers each one, with its credential for one use,
// until ctx ends.
func (s *Server) serveControllerKey(
	ctx context.Context,
) (*nats.Subscription, error) {
	return s.nc.Subscribe(ctx, bus.ControllerKeySubject(s.cfg.Namespace),
		func(ctx context.Context, msg *nats.Msg) {
			s.keyMu.Lock()
			reply, answer := s.taker.Reply(ctx, msg.Data, msg.Reply)
			s.keyMu.Unlock()
			if !answer {
				return
			}
			//nolint:errcheck // a reply of two strings always marshals
			data, _ := json.Marshal(reply)
			if err := respondFn(ctx, s.nc, msg, data); err != nil {
				s.log.Warn("failed to reply with the keys of a controller",
					slog.String("error", err.Error()))
			}
		})
}

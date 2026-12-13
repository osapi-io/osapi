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
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controllerkey"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/pki"
)

// followInterval is the time between two reads of the record of the
// controller's key, as each agent reads it at each heartbeat.
var followInterval = 10 * time.Second

// respondFn sends the reply of a request of a controller key.
var respondFn = func(
	ctx context.Context,
	nc *natsclient.Client,
	msg *nats.Msg,
	data []byte,
) error {
	return nc.Respond(ctx, msg, data)
}

// takeGrace is how long a key that a controller on another host sent waits
// for the record of the rotation to it: the install of the host starts the
// controller, which sends its key, and the controller that moves writes
// the record when it reads the result of the install, in either order.
const takeGrace = time.Hour

// controllerKeyMode is the mode of each controller key file of the server:
// a public key, which a client on the host may read.
const controllerKeyMode = 0o644

// keyFollower is the follower of the controller's key of the server, with
// its files in nats.server.key_dir and the record in the state bucket. It
// writes the audit entry of each change of a key file to w. It gives the
// keys that it keeps too, and is false when the config names no state
// bucket.
func keyFollower(
	log *slog.Logger,
	sc config.NATSServer,
	cfg config.NATS,
	nc jobclient.NATSClient,
	w audit.Writer,
) (controllerkey.Follower, *pki.Manager, bool) {
	if cfg.State.Bucket == "" {
		return controllerkey.Follower{}, nil, false
	}
	// The record needs only the state bucket of the client.
	//nolint:errcheck // the options give both buckets, so New gives no error
	record, _ := jobclient.New(log, nc, &jobclient.Options{
		JobsBucket:  bus.JobKV(sc.Namespace, cfg.KV).Bucket,
		StateBucket: bus.StateKV(sc.Namespace, cfg.State).Bucket,
	})

	keys := pki.New(hostFS, sc.KeyDir, "nats")

	return controllerkey.Follower{
		Log:         log,
		FS:          hostFS,
		Keys:        keys,
		Record:      record,
		CurrentFile: config.NATSControllerKey(sc.KeyDir),
		NextFile:    config.NATSControllerNextKey(sc.KeyDir),
		Mode:        controllerKeyMode,
		Pending:     Pending(sc, log),
		Audit:       w,
		TakeGrace:   takeGrace,
	}, keys, true
}

// followControllerKey follows the rotation of the controller's key, and
// then the rotation of the server's certificate, until ctx ends, one time
// at once and then at each followInterval. Before each pass it reads
// controller.pub again while it has no key, because the install copies the
// key after the controller starts.
func (s *Server) followControllerKey(
	ctx context.Context,
) {
	if !s.followKey {
		return
	}
	ticker := time.NewTicker(followInterval)
	defer ticker.Stop()
	for {
		s.keyMu.Lock()
		if err := s.follower.Load(); err != nil {
			s.log.Warn("failed to read the controller's key",
				slog.String("error", err.Error()))
		}
		s.follower.Follow(ctx)
		s.certs.Follow(ctx)
		s.keyMu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// serveControllerKey answers each key that a controller on a different
// host from NATS sends, with its credential for one use, until ctx ends.
func (s *Server) serveControllerKey(
	ctx context.Context,
) {
	if !s.followKey {
		return
	}
	subject := bus.ControllerKeySubject(s.cfg.Namespace)
	if _, err := s.nc.Subscribe(ctx, subject, func(ctx context.Context, msg *nats.Msg) {
		s.keyMu.Lock()
		reply, answer := s.taker.Reply(ctx, msg.Data, msg.Reply)
		s.keyMu.Unlock()
		if !answer {
			return
		}
		// A reply of two strings always marshals.
		//nolint:errcheck // see above
		data, _ := json.Marshal(reply)
		if err := respondFn(ctx, s.nc, msg, data); err != nil {
			s.log.Warn("failed to reply with the keys of a controller",
				slog.String("error", err.Error()))
		}
	}); err != nil {
		s.log.Warn("failed to take the keys of a controller",
			slog.String("subject", subject), slog.String("error", err.Error()))
	}
}

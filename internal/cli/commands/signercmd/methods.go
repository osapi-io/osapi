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

package signercmd

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/signer"
)

// Start makes the socket of the signer, and gives the signer to Serve,
// which answers the controller on it until the command stops.
func Start(
	_ context.Context,
	d Deps,
) (command.Running, error) {
	s := d.Config.Signer
	config.WarnUnknown(d.Logger, d.ConfigFile)
	// The config check refuses a timeout that does not parse.
	//nolint:errcheck // a checked duration parses
	timeout, _ := time.ParseDuration(s.Timeout)
	peer, err := d.LookupUID(s.Peer)
	if err != nil {
		return command.Running{}, fmt.Errorf("the user of the controller, %s: %w", s.Peer, err)
	}
	log := d.Logger.With(slog.String("subsystem", "signer"))
	srv := &signer.Server{
		FS: d.FS, Dir: s.KeyDir, Peer: peer, PeerOf: signer.PeerUID,
		Timeout: timeout, Logger: log,
	}
	if err := srv.Listen(s.Socket); err != nil {
		return command.Running{}, err
	}
	log.Info("signer listening",
		slog.String("socket", s.Socket),
		slog.String("key_dir", s.KeyDir),
		slog.String("peer", s.Peer),
	)
	// Its unit is Type=notify: the controller starts after the signer
	// listens.
	if err := d.Notify("READY=1"); err != nil {
		log.Warn("systemd does not know that the signer is ready",
			slog.String("error", err.Error()))
	}

	return command.Running{Components: []command.Component{srv}}, nil
}

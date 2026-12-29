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

package controller

import (
	"log/slog"
	"time"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/signer"
)

// newSigner is the client of the signer of cfg, which holds the controller
// key, the build key and the key of each vault. It writes the audit entry of
// each request to auditLog, when the controller keeps one.
func newSigner(
	log *slog.Logger,
	cfg config.Config,
	auditLog audit.Writer,
) *signer.Client {
	// The config check refuses a timeout that does not parse.
	//nolint:errcheck // a checked duration parses
	timeout, _ := time.ParseDuration(cfg.Signer.Timeout)

	return &signer.Client{
		Socket:  cfg.Signer.Socket,
		Timeout: timeout,
		Audit:   auditLog,
		Logger:  log.With(slog.String("subsystem", "controller.signer")),
	}
}

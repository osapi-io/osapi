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

package audit

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/user"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Actor is the kind of who made a change that did not go through the API.
type Actor string

// The actors of a change. The store keeps none for a request through the
// API, and the audit log answers ActorUser for it: its User is the subject
// of its token. The kinds of an agent's timeline are the same values.
const (
	// ActorUser is a request through the API, named by the subject of its
	// token. The store keeps it as none.
	ActorUser Actor = job.ActorUser
	// ActorSystem is osapi itself: auto_admit, delete_after.
	ActorSystem Actor = job.ActorSystem
	// ActorJoinToken is a join token that admitted a machine.
	ActorJoinToken Actor = job.ActorJoinToken
	// ActorLocal is a person who ran a command on the controller's host, or
	// osapi cluster on a computer, named by the user of the operating system.
	ActorLocal Actor = "local"
	// ActorAgent is a machine that asked for a change itself, named by its
	// machine ID: an enrollment request, a renewal of its NATS user, or a
	// hostname that it reported.
	ActorAgent Actor = job.ActorAgent
	// ActorReconciler is a reconciler of the controller, named by its
	// principal, reconciler:<name>: a fix that it ran.
	ActorReconciler Actor = job.ActorReconciler
)

// Writer is where an entry goes: the audit stream. A *StreamStore is one.
type Writer interface {
	Write(ctx context.Context, entry Entry) error
}

// Change is the entry of a change that did not go through the API: actor
// and name (user) did action on target, with the outcome code, an HTTP
// status such as 200 or 403, and summary, which holds no secret.
func Change(
	ctx context.Context,
	actor Actor,
	name string,
	action string,
	target string,
	code int,
	summary string,
) Entry {
	e := Entry{
		ID:             uuid.New().String(),
		Timestamp:      time.Now(),
		User:           name,
		Roles:          []types.Role{},
		Actor:          actor,
		Action:         action,
		Target:         target,
		OperationID:    action,
		ResponseCode:   code,
		RequestSummary: summary,
	}
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() {
		e.TraceID = sc.TraceID().String()
	}

	return e
}

// currentUser is the user of the operating system, and lookupEnv reads a
// variable of the environment. Tests swap them.
var (
	currentUser = user.Current
	lookupEnv   = os.LookupEnv
)

// LocalUser is the name of the user of the operating system who runs a
// local command, or "unknown". Under sudo the process is root, so it is
// the user that sudo names in SUDO_USER: the person who ran the command.
func LocalUser() string {
	u, err := currentUser()
	if err != nil || u.Username == "" {
		return "unknown"
	}
	if name, ok := lookupEnv("SUDO_USER"); ok && name != "" && u.Uid == "0" {
		return name
	}

	return u.Username
}

// Recorder writes an entry to the audit log of the controller. A local
// command gets one from its deps, or nil when the controller keeps no log.
type Recorder func(ctx context.Context, e Entry) error

// RecordLocal writes, with record, the entry of a change that a local
// command made, with the user of the operating system as the actor. A write
// that fails does not fail the command, which already made the change: it is
// a warning in the log. A nil record writes nothing.
func RecordLocal(
	ctx context.Context,
	record Recorder,
	action string,
	target string,
	summary string,
) {
	recordLocal(ctx, record, action, target, http.StatusOK, summary)
}

// RecordLocalFailure is RecordLocal for a change that a local command
// tried and that failed: the entry has the code 500, and the error after
// summary. The error holds no secret.
func RecordLocalFailure(
	ctx context.Context,
	record Recorder,
	action string,
	target string,
	summary string,
	failed error,
) {
	recordLocal(ctx, record, action, target, http.StatusInternalServerError,
		summary+" error="+failed.Error())
}

// recordLocal writes the entry of a local command with the code.
func recordLocal(
	ctx context.Context,
	record Recorder,
	action string,
	target string,
	code int,
	summary string,
) {
	if record == nil {
		return
	}
	err := record(ctx, Change(ctx, ActorLocal, LocalUser(), action, target, code, summary))
	if err != nil {
		slog.WarnContext(ctx, "the audit entry of a local command was not written",
			slog.String("subsystem", "audit"),
			slog.String("action", action),
			slog.String("error", err.Error()),
		)
	}
}

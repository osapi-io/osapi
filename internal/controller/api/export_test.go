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

package api

import (
	"context"
	"log/slog"
	"net"
	"os"
	"time"

	"github.com/labstack/echo/v5"
	"go.opentelemetry.io/otel/metric"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
)

// ExportAuditMiddleware exposes the private auditMiddleware for testing,
// with the writer, whose writes wait at most timeout.
func ExportAuditMiddleware(
	store audit.Store,
	logger *slog.Logger,
	timeout time.Duration,
	meter metric.Meter,
) (echo.MiddlewareFunc, *AuditWriter, error) {
	w, err := newAuditWriter(context.Background(), store, logger, timeout, meter)
	if err != nil {
		return nil, nil, err
	}

	return auditMiddleware(w), &AuditWriter{w: w}, nil
}

// ExportAuditUnavailable is the message of the 503 of a refused write.
const ExportAuditUnavailable = auditUnavailable

// ExportAuditQueueSize is the size of the audit queue.
const ExportAuditQueueSize = auditQueueSize

// ExportScopeMiddleware exposes ScopeMiddleware for testing.
func ExportScopeMiddleware(
	next StrictHandlerFunc,
	tokenManager *authtoken.Token,
	signingKeys authtoken.Keys,
	contextKey string,
	customRoles authtoken.CustomRoles,
) StrictHandlerFunc {
	return ScopeMiddleware(next, tokenManager, signingKeys, contextKey, customRoles)
}

// ExportUntraced exposes untraced for testing.
var ExportUntraced = untraced

// ExportTraceResponse exposes traceResponse for testing.
var ExportTraceResponse = traceResponse

// SetHostnameFn replaces the hostname of a self-signed certificate.
func SetHostnameFn(
	fn func() (string, error),
) {
	config.SelfSignedHostname = fn
}

// SetWriteFileFn replaces how a self-signed certificate is written.
func SetWriteFileFn(
	fn func(string, []byte, os.FileMode) error,
) {
	config.SelfSignedWrite = fn
}

// ResetTLSFns restores hostnameFn and writeFileFn.
func ResetTLSFns() {
	config.SelfSignedHostname = os.Hostname
	config.SelfSignedWrite = selfSignedWrite
}

// SetListenFn replaces how Start opens its listener.
func SetListenFn(
	fn func(ctx context.Context, network string, addr string) (net.Listener, error),
) {
	listenFn = fn
}

// defaultListenFn is how Start opens its listener, which ResetListenFn
// puts back.
var defaultListenFn = listenFn

// ResetListenFn restores how Start opens its listener.
func ResetListenFn() {
	listenFn = defaultListenFn
}

// selfSignedWrite is config's write of a self-signed certificate, which
// ResetTLSFns puts back.
var selfSignedWrite = config.SelfSignedWrite

// AuditWriter exposes the private auditWriter for testing.
type AuditWriter struct{ w *auditWriter }

// ExportNewAuditWriter starts an audit writer of store, whose writes wait
// at most timeout.
func ExportNewAuditWriter(
	ctx context.Context,
	store audit.Store,
	logger *slog.Logger,
	timeout time.Duration,
	meter metric.Meter,
) (*AuditWriter, error) {
	w, err := newAuditWriter(ctx, store, logger, timeout, meter)
	if err != nil {
		return nil, err
	}

	return &AuditWriter{w: w}, nil
}

// Save writes the entry of a write, and keeps it when the store does not
// take it.
func (a *AuditWriter) Save(
	entry audit.Entry,
) {
	a.w.save(entry)
}

// Available is true when no entry of a write waits.
func (a *AuditWriter) Available() bool {
	return a.w.available()
}

// Conditions are the conditions of the writer.
func (a *AuditWriter) Conditions(
	ctx context.Context,
) []job.Condition {
	return a.w.conditions(ctx)
}

// Enqueue gives entry to the writer.
func (a *AuditWriter) Enqueue(
	entry audit.Entry,
) {
	a.w.enqueue(entry)
}

// Close drains the writer until ctx ends.
func (a *AuditWriter) Close(
	ctx context.Context,
) {
	a.w.close(ctx)
}

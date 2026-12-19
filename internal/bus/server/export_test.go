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
	"log/slog"
	"os"
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/natsauth"
)

// SetRespondFn replaces how the server sends the reply of a request of a
// controller key.
func SetRespondFn(
	fn func(context.Context, *natsclient.Client, *nats.Msg, []byte) error,
) {
	respondFn = fn
}

// ResetRespondFn puts back how the server sends that reply.
func ResetRespondFn() {
	respondFn = origRespondFn
}

// origRespondFn is the reply of the package, which ResetRespondFn puts
// back.
var origRespondFn = respondFn

// SetWatchFn replaces how the server watches the record of the controller's
// key.
func SetWatchFn(
	fn func(context.Context, *natsclient.Client, string, string) (<-chan jetstream.KeyValueEntry, error),
) {
	watchFn = fn
}

// ResetWatchFn puts back how the server watches that record.
func ResetWatchFn() {
	watchFn = origWatchFn
}

// origWatchFn is the watch of the package, which ResetWatchFn puts back.
var origWatchFn = watchFn

// SetHostnameFn replaces the function that returns the name of the host.
func SetHostnameFn(
	fn func() (string, error),
) {
	hostnameFn = fn
}

// ResetHostnameFn puts back the function that returns the name of the host.
func ResetHostnameFn() {
	hostnameFn = os.Hostname
}

// SetDialFn replaces the function that connects to NATS.
func SetDialFn(
	fn func(context.Context, *slog.Logger, *natsclient.Options) (*natsclient.Client, error),
) {
	dialFn = fn
}

// ResetDialFn puts back the function that connects to NATS.
func ResetDialFn() {
	dialFn = bus.Dial
}

// SetNatsauthOperator swaps how the server makes its operator.
func SetNatsauthOperator(
	fn func(context.Context, avfs.VFS, string, string, config.NATS) (natsauth.Result, error),
) {
	natsauthOperator = fn
}

// ResetNatsauthOperator puts back how the server makes its operator.
func ResetNatsauthOperator() {
	natsauthOperator = natsauth.Operator
}

// SetNatsauthUpdateOperator swaps how the server signs its operator again.
func SetNatsauthUpdateOperator(
	fn func(context.Context, avfs.VFS, string, string, config.NATS) (natsauth.Result, error),
) {
	natsauthUpdateOperator = fn
}

// ResetNatsauthUpdateOperator puts back how the server signs its operator
// again.
func ResetNatsauthUpdateOperator() {
	natsauthUpdateOperator = natsauth.UpdateOperator
}

// SetNatsauthSignUpdate swaps how the server signs its operator again in
// memory.
func SetNatsauthSignUpdate(
	fn func(avfs.VFS, string, string, config.NATS) (natsauth.Signed, error),
) {
	natsauthSignUpdate = fn
}

// ResetNatsauthSignUpdate puts back how the server signs its operator again
// in memory.
func ResetNatsauthSignUpdate() {
	natsauthSignUpdate = natsauth.SignUpdate
}

// SetResigned sets what runs after the server signed its operator again,
// before the audit entry of the write is marked.
func SetResigned(
	fn func(),
) {
	resigned = fn
}

// ResetResigned puts back what runs after the server signed its operator
// again.
func ResetResigned() {
	resigned = func() {}
}

// ExportWait exposes wait, on a Server that logs to log, for testing.
func ExportWait(
	ctx context.Context,
	log *slog.Logger,
	done <-chan struct{},
	what string,
) {
	(&Server{log: log}).wait(ctx, done, what)
}

// ExportCerts exposes what follows the rotation of the certificate of s, for
// testing.
func ExportCerts(
	s *Server,
) CertFollower {
	return s.certs
}

// SetFollowInterval replaces the time between two reads of the record of
// the controller's key.
func SetFollowInterval(
	d time.Duration,
) {
	followInterval = d
}

// ResetFollowInterval puts back the time between two reads of the record of
// the controller's key.
func ResetFollowInterval() {
	followInterval = 10 * time.Second
}

// SetNewSelfSigned replaces how the server makes a next certificate.
func SetNewSelfSigned(
	fn func(urls ...string) ([]byte, []byte, error),
) {
	newSelfSigned = fn
}

// ResetNewSelfSigned puts back how the server makes a next certificate.
func ResetNewSelfSigned() {
	newSelfSigned = config.NewSelfSigned
}

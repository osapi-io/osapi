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
	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/natsfollow"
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

// SetFollowInterval replaces the interval of nats-follow.
func SetFollowInterval(
	d time.Duration,
) {
	for i, src := range reconciler.Lookup(natsfollow.Reconciler.Name()).Sources {
		if src.Every > 0 {
			reconciler.Lookup(natsfollow.Reconciler.Name()).Sources[i].Every = d
		}
	}
}

// ResetFollowInterval puts back the interval of nats-follow.
func ResetFollowInterval() {
	SetFollowInterval(10 * time.Second)
}

// SetNewManagerFn replaces how the server makes the manager of its loops.
func SetNewManagerFn(
	fn func(
		reconciler.Config,
		map[*reconciler.Definition]reconciler.Step,
	) (*reconciler.Manager, error),
) {
	newManagerFn = fn
}

// ResetNewManagerFn puts back how the server makes that manager.
func ResetNewManagerFn() {
	newManagerFn = reconciler.NewSteps
}

// SetIdentityFn replaces how the server reads the machine ID of its host.
func SetIdentityFn(
	fn func(avfs.VFS, string) (*identity.Identity, error),
) {
	identityFn = fn
}

// ResetIdentityFn puts back how the server reads that machine ID.
func ResetIdentityFn() {
	identityFn = identity.GetIdentity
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

// ExportWithCaps is withCaps, for a test.
var ExportWithCaps = withCaps

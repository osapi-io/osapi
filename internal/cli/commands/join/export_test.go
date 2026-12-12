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

package join

import (
	"context"
	"crypto/x509"

	natsclient "github.com/osapi-io/nats-client/pkg/client"
)

// SetNATSRoots sets the roots that create checks a chain against when the
// controller has no ca_file, in place of the system's, and returns a func
// that puts them back.
func SetNATSRoots(
	roots *x509.CertPool,
) func() {
	old := natsRoots
	natsRoots = roots

	return func() { natsRoots = old }
}

// NATSChain is how create reads the certificate of the NATS server, which
// SetNATSChain does not change.
var NATSChain = natsChain

// SetNATSChain swaps how create reads the certificate of the NATS server,
// and returns a func that puts it back.
func SetNATSChain(
	fn func(ctx context.Context, opts *natsclient.Options) ([]*x509.Certificate, error),
) func() {
	old := natsChain
	natsChain = fn

	return func() { natsChain = old }
}

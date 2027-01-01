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

package bus

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the work of this package.
const tracerName = "osapi-bus"

// servedCertTimeout is the longest that ServedCert waits for the server.
const servedCertTimeout = 10 * time.Second

// ErrNoTLS is a connection to NATS with no TLS: the server serves no
// certificate.
var ErrNoTLS = errors.New("the connection to NATS has no TLS, so NATS serves no certificate")

// ServedCert is the PEM certificate that the NATS server of conn serves,
// read with a handshake, in a pki.nats_cert.served span. The connection
// checks the server as conn does, so it reads only a certificate that conn
// trusts.
func ServedCert(
	ctx context.Context,
	conn config.NATSConnection,
) (cert []byte, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "pki.nats_cert.served")
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	opts, err := ConnectionOptions(conn, "osapi-nats-cert")
	if err != nil {
		return nil, err
	}
	if opts.TLS == nil {
		return nil, ErrNoTLS
	}
	verify := opts.TLS.VerifyConnection
	opts.TLS.VerifyConnection = func(cs tls.ConnectionState) error {
		if verify != nil {
			if err := verify(cs); err != nil {
				return err
			}
		}
		cert = pem.EncodeToMemory(
			&pem.Block{Type: "CERTIFICATE", Bytes: cs.PeerCertificates[0].Raw},
		)

		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, servedCertTimeout)
	defer cancel()
	nc, err := Dial(ctx, slog.New(slog.DiscardHandler), opts)
	if err != nil {
		return nil, fmt.Errorf("read the certificate that NATS serves: %w", err)
	}
	Close(nc)

	return cert, nil
}

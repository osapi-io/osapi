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

package agent

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/natspin"
)

// natsCertSerial is the file in key_dir of the serial of the last NATS
// certificate record that the agent took.
const natsCertSerial = "nats-cert-serial"

// followNATSCert follows the rotation of the NATS server's certificate, from
// the record in the state bucket, at each heartbeat. The agent pins that
// certificate in its join's CA file, so the file holds what a record that
// a controller key signed names: during a rotation the current certificate
// and the next one, and after the switch the new one alone. The agent's
// NATS connection reads the file again at each handshake, so it trusts the
// new certificate when the server switches, with no restart. An agent on
// the NATS server's host that trusts the server's own nats.crt trusts what
// the switch renames into place, so it only reports the next certificate. A
// CA file of the agent's own config is the operator's, and the agent leaves
// it alone. The agent takes a record only when its serial is not lower than
// the serial of the last one that it took, and, for its CA file, only when
// the record names a certificate that the file holds now.
func (a *Agent) followNATSCert(
	ctx context.Context,
) {
	a.natsCertNext = ""
	file := filepath.Join(a.appConfig.Agent.PKI.KeyDir, natsJoinCA)
	serverCert, _ := config.SelfSignedFiles(
		config.NATSTLSDir(a.appConfig.NATS.Server.KeyDir),
		"nats",
	)
	ca := a.appConfig.Agent.NATS.TLS.CAFile
	if ca != file && ca != serverCert {
		return
	}
	rec, ok, err := a.jobClient.NATSCert(ctx)
	if err != nil {
		a.pkiLogger.Warn(
			"failed to read the NATS certificate record",
			slog.String("error", err.Error()),
		)

		return
	}
	if !ok {
		return
	}
	a.natsCertNext = natspin.Pin{
		FS: a.appFs, File: ca, Own: ca == serverCert,
		Serial: filepath.Join(a.appConfig.Agent.PKI.KeyDir, natsCertSerial),
		Verify: a.pkiManager.VerifyWithGrace, Log: a.pkiLogger,
	}.Take(ctx, rec)
}

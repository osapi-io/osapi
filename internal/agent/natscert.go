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
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pki"
)

// natsCertSerial is the file in key_dir of the serial of the last NATS
// certificate record that the agent took.
const natsCertSerial = "nats-cert-serial"

// followNATSCert follows the rotation of the NATS server's certificate, from
// the record in the state bucket, one time. It gives the fingerprint of the next
// certificate that the agent trusts, or "". The agent pins that
// certificate in its join's CA file, so the file holds what a record that
// a controller key signed names: during a rotation the current certificate
// and the next one, and after the switch the new one alone. The agent's
// NATS connection reads the file again at each handshake, so it trusts the
// new certificate when the server switches, with no restart. An agent on
// the NATS server's host that trusts the server's own nats.crt trusts what
// the switch renames into place, so it only reports the next certificate. A
// CA file of the agent's own config is the operator's, and the agent leaves
// it alone. So is a fingerprint, with which the connection trusts no next
// certificate, so the agent reports none. The agent takes a record only when
// its serial is not lower than the serial of the last one that it took, and,
// for its CA file, only when the record names a certificate that the file
// holds now.
func (a *Agent) followNATSCert(
	ctx context.Context,
) (string, error) {
	file := filepath.Join(a.appConfig.Agent.PKI.KeyDir, natsJoinCA)
	serverCert, _ := config.SelfSignedFiles(
		config.NATSTLSDir(a.appConfig.NATS.Server.KeyDir),
		"nats",
	)
	ca := a.appConfig.Agent.NATS.TLS.CAFile
	if a.appConfig.Agent.NATS.TLS.Fingerprint != "" || ca != file && ca != serverCert {
		return "", nil
	}
	rec, ok, err := a.jobClient.NATSCert(ctx)
	if err != nil {
		return "", fmt.Errorf("read the NATS certificate record: %w", err)
	}
	if !ok {
		return "", nil
	}
	if !rec.SignedWith(a.pkiManager.VerifyWithGrace) {
		return "", errCertNotSigned
	}
	serialFile := filepath.Join(a.appConfig.Agent.PKI.KeyDir, natsCertSerial)
	last, err := readSerial(a.appFs, serialFile)
	if err != nil {
		return "", fmt.Errorf("the serial of the last NATS certificate record does not read: "+
			"the agent keeps the certificate that it trusts: %w", err)
	}
	if rec.Serial < last {
		return "", fmt.Errorf("the NATS certificate record has the serial %d, older than %d, "+
			"the last one that this agent took: the agent keeps the certificate that it trusts",
			rec.Serial, last)
	}
	next := ""
	if rec.Rotating() {
		next = pki.CertFingerprint(rec.Next)
	}
	if ca == serverCert {
		return next, a.keepSerial(ctx, serialFile, last, rec.Serial)
	}
	want := append([]byte{}, rec.Current...)
	if rec.Rotating() {
		want = append(want, rec.Next...)
	}
	// A file that does not read holds no certificate that the agent trusts:
	// that is the error below, and the agent keeps what it has.
	//nolint:errcheck // see above
	have, _ := avfs.ReadFile(a.appFs, file)
	if !holds(have, rec.Current) && !holds(have, rec.Next) {
		return "", fmt.Errorf("the NATS certificate record names %s and %q, and the agent "+
			"trusts neither: the agent keeps the certificate that it trusts",
			pki.CertFingerprint(rec.Current), next)
	}
	if !samePEM(have, want) {
		if err := atomicfile.Write(ctx, a.appFs, file, want, 0o640); err != nil {
			return "", fmt.Errorf("keep the NATS server's certificates: %w", err)
		}
		a.pkiLogger.Info(
			"the NATS server rotates its certificate: trusting its certificates",
			slog.String("current", pki.CertFingerprint(rec.Current)),
			slog.String("next", pki.CertFingerprint(rec.Next)),
		)
	}

	return next, a.keepSerial(ctx, serialFile, last, rec.Serial)
}

// errCertNotSigned is a record that no controller key of the agent signed.
var errCertNotSigned = errors.New("the NATS certificate record is not signed by a controller " +
	"key that this agent has: the agent keeps the certificate that it trusts")

// readSerial is the serial in file, or 0 when there is no file. A file that
// does not read or parse is an error: a serial of 0 would let an earlier
// record in.
func readSerial(
	vfs avfs.VFS,
	file string,
) (uint64, error) {
	data, err := avfs.ReadFile(vfs, file)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}

	return strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
}

// keepSerial writes serial in file when it is above last. After a write that
// fails, the next run writes it again.
func (a *Agent) keepSerial(
	ctx context.Context,
	file string,
	last uint64,
	serial uint64,
) error {
	if serial <= last {
		return nil
	}
	if err := atomicfile.Write(ctx, a.appFs, file,
		[]byte(strconv.FormatUint(serial, 10)), 0o600); err != nil {
		return fmt.Errorf("keep the serial of the NATS certificate record: %w", err)
	}

	return nil
}

// holds reports whether the PEM data has the first certificate of cert.
func holds(
	data []byte,
	cert []byte,
) bool {
	want, _ := pem.Decode(cert)
	if want == nil {
		return false
	}
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		if bytes.Equal(block.Bytes, want.Bytes) {
			return true
		}
	}

	return false
}

// samePEM reports whether a and b hold the same certificates, in order.
func samePEM(
	a []byte,
	b []byte,
) bool {
	var ab, bb []*pem.Block
	for block, rest := pem.Decode(a); block != nil; block, rest = pem.Decode(rest) {
		ab = append(ab, block)
	}
	for block, rest := pem.Decode(b); block != nil; block, rest = pem.Decode(rest) {
		bb = append(bb, block)
	}
	if len(ab) != len(bb) {
		return false
	}
	for i := range ab {
		if !bytes.Equal(ab[i].Bytes, bb[i].Bytes) {
			return false
		}
	}

	return true
}

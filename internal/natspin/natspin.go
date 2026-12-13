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

// Package natspin keeps the pin of the certificate of osapi's NATS server
// in the CA file of a client of NATS, as a signed record of the certificate
// names it. The agent of a join and a controller on a host with no NATS
// follow the same rule. specs: components/osapi/agent-join.md.
package natspin

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"io/fs"
	"log/slog"
	"strconv"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/pki"
)

// Pin is the CA file of a client of NATS, and what the client follows the
// record of the certificate of NATS with.
type Pin struct {
	// FS holds the files.
	FS avfs.VFS
	// File is the CA file of the client.
	File string
	// Own is a File that is the server's own nats.crt on its host: the
	// switch renames the new certificate into place, so the client keeps
	// only the serial.
	Own bool
	// Serial is the file of the serial of the last record that the client
	// took.
	Serial string
	// Verify checks the signature of a record with a controller key that
	// the client trusts.
	Verify func(data []byte, signature []byte) bool
	// Log gets each warning, and the change of the file.
	Log *slog.Logger
}

// Take takes rec, the record of the certificate of NATS, and gives the
// fingerprint of the next certificate during a rotation, or "". The client
// pins the certificate in File, so the file holds what a record that a
// trusted controller key signed names: during a rotation the current
// certificate and the next one, and after the switch the new one alone.
// The connection reads the file again at each handshake, so it trusts the
// new certificate when the server switches, with no restart. Take takes a
// record only when its serial is not lower than the serial of the last one
// that the client took and, for File, only when the record names a
// certificate that the file holds now.
func (p Pin) Take(
	ctx context.Context,
	rec pki.CertRecord,
) string {
	if !rec.SignedWith(p.Verify) {
		p.Log.Warn("the NATS certificate record is not signed by a controller key " +
			"that this client has: the client keeps the certificate that it trusts")

		return ""
	}
	last, err := readSerial(p.FS, p.Serial)
	if err != nil {
		p.Log.Warn("the serial of the last NATS certificate record does not read: "+
			"the client keeps the certificate that it trusts",
			slog.String("error", err.Error()))

		return ""
	}
	if rec.Serial < last {
		p.Log.Warn("the NATS certificate record is older than the last one that "+
			"this client took: the client keeps the certificate that it trusts",
			slog.Uint64("serial", rec.Serial), slog.Uint64("last", last))

		return ""
	}
	if !p.Own && !p.pin(ctx, rec) {
		return ""
	}
	p.keepSerial(ctx, last, rec.Serial)
	if rec.Rotating() {
		return pki.CertFingerprint(rec.Next)
	}

	return ""
}

// pin writes File as rec names it, and reports whether the file holds it.
func (p Pin) pin(
	ctx context.Context,
	rec pki.CertRecord,
) bool {
	want := append([]byte{}, rec.Current...)
	if rec.Rotating() {
		want = append(want, rec.Next...)
	}
	have, _ := avfs.ReadFile(p.FS, p.File)
	if !holds(have, rec.Current) && !holds(have, rec.Next) {
		p.Log.Warn("the NATS certificate record names no certificate that this "+
			"client trusts: the client keeps the certificate that it trusts",
			slog.String("current", pki.CertFingerprint(rec.Current)),
			slog.String("next", pki.CertFingerprint(rec.Next)))

		return false
	}
	if samePEM(have, want) {
		return true
	}
	if err := atomicfile.Write(ctx, p.FS, p.File, want, 0o640); err != nil {
		p.Log.Warn("failed to keep the NATS server's certificates",
			slog.String("error", err.Error()))

		return false
	}
	p.Log.Info("the NATS server rotates its certificate: trusting its certificates",
		slog.String("current", pki.CertFingerprint(rec.Current)),
		slog.String("next", pki.CertFingerprint(rec.Next)))

	return true
}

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

// keepSerial writes serial in Serial when it is above last. A write that
// fails is a warning: the next record writes it again.
func (p Pin) keepSerial(
	ctx context.Context,
	last uint64,
	serial uint64,
) {
	if serial <= last {
		return
	}
	if err := atomicfile.Write(ctx, p.FS, p.Serial,
		[]byte(strconv.FormatUint(serial, 10)), 0o600); err != nil {
		p.Log.Warn("failed to keep the serial of the NATS certificate record",
			slog.String("error", err.Error()))
	}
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

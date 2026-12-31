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
	"crypto"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName is the tracer of the server's own work.
const tracerName = "osapi-nats-server"

// newSelfSigned makes the PEMs of a next certificate. Tests swap it.
var newSelfSigned = config.NewSelfSigned

// CertKV is the state bucket as the CertFollower uses it: the record of
// the rotation and the offer.
type CertKV interface {
	KVGet(ctx context.Context, bucket string, key string) (jetstream.KeyValueEntry, error)
	KVPut(ctx context.Context, bucket string, key string, value []byte) (uint64, error)
}

// CertFollower follows the record of the rotation of the server's
// certificate in the state bucket. For a request, it makes the next
// certificate and offers it; for a switch, it serves the next certificate.
// The key of the certificate never leaves the NATS process. It takes only a
// record that a controller key that it trusts signed, and only one that its
// own files agree with: each agent can write the state bucket, so a
// signature alone does not stop a record of an earlier rotation.
type CertFollower struct {
	Log *slog.Logger
	// KV and Bucket are the state bucket.
	KV     CertKV
	Bucket string
	// Verify checks the signature of a controller key that the server
	// trusts.
	Verify func(data []byte, signature []byte) bool
	// TLS is the TLS of the server, and Dir the directory of its
	// self-signed certificate.
	TLS config.ServerTLS
	Dir string
	// URL is nats.server.url, whose host the next certificate names, as the
	// first one does.
	URL string
	// Pending keeps the audit entry of each change of a file before it,
	// and Audit is the audit log, or nil.
	Pending audit.Pending
	Audit   audit.Writer
	// Event writes an event of the timeline of the server, or is nil.
	Event func(ctx context.Context, event string, message string)
}

// errCertNotSigned is a record that no controller key that NATS trusts
// signed.
var errCertNotSigned = errors.New("the record of the rotation of the NATS certificate is not " +
	"signed by a controller key that NATS trusts: NATS changes nothing")

// Follow takes the record one time. A record that is not a request or a
// switch, or that no trusted controller key signed, changes nothing. An error
// is for the status of nats-follow, which tries again.
func (f CertFollower) Follow(
	ctx context.Context,
) error {
	rec, ok, err := f.record(ctx)
	if err != nil {
		return err
	}
	if !ok || (!rec.Requested() && rec.Switch == "") {
		return nil
	}
	if !rec.SignedWith(f.Verify) {
		return errCertNotSigned
	}
	take := f.serve
	if rec.Requested() {
		take = f.offer
	}
	if err := take(ctx, rec); err != nil {
		return fmt.Errorf("follow the rotation of the NATS certificate: %w", err)
	}

	return nil
}

// record is the record in the state bucket, and false when it has none.
func (f CertFollower) record(
	ctx context.Context,
) (pki.CertRecord, bool, error) {
	var rec pki.CertRecord
	entry, err := f.KV.KVGet(ctx, f.Bucket, pki.NATSCertStateKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return rec, false, nil
	}
	if err == nil {
		err = json.Unmarshal(entry.Value(), &rec)
	}
	if err != nil {
		return rec, false,
			fmt.Errorf("read the record of the rotation of the NATS certificate: %w", err)
	}

	return rec, true, nil
}

// offer answers the request rec. NATS makes a next certificate only when
// Current of the request is the certificate that it serves, and offers the
// one that it has again when it has one. A cert_file of the operator is
// refused.
func (f CertFollower) offer(
	ctx context.Context,
	rec pki.CertRecord,
) error {
	if f.TLS.CertFile != "" {
		return f.offerAgain(ctx, pki.CertOffer{
			Serial:  rec.Serial,
			Refused: "NATS serves the cert_file of the operator: rotate it where it comes from",
		}, f.TLS.CertFile, f.TLS.KeyFile)
	}
	certFile, keyFile := config.SelfSignedFiles(f.Dir, "nats")
	served, err := avfs.ReadFile(hostFS, certFile)
	if err != nil {
		return fmt.Errorf("read the certificate that NATS serves: %w", err)
	}
	if pki.CertFingerprint(served) != pki.CertFingerprint(rec.Current) {
		f.Log.Warn("the request of a rotation names a certificate that NATS does not serve, "+
			"such as the request of an earlier rotation: NATS makes nothing",
			slog.String("current", pki.CertFingerprint(rec.Current)),
			slog.String("served", pki.CertFingerprint(served)))

		return nil
	}
	nextCert, nextKey := config.SelfSignedFiles(f.Dir, "nats.next")
	next, err := avfs.ReadFile(hostFS, nextCert)
	if err == nil {
		return f.offerAgain(ctx, pki.CertOffer{Serial: rec.Serial, Next: next}, certFile, keyFile)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read the next certificate: %w", err)
	}
	cert, key, err := newSelfSigned(f.URL)
	if err != nil {
		return fmt.Errorf("make the next certificate: %w", err)
	}
	if err := f.Pending.Rewrite(ctx, "nats.tls_cert.next", nextCert, audit.Fingerprint(cert),
		"cert.create", "nats", "file="+nextCert+" next="+pki.CertFingerprint(cert),
		func(ctx context.Context) error {
			for _, w := range []struct {
				file string
				data []byte
				mode fs.FileMode
			}{{nextKey, key, config.NATSKeyMode}, {nextCert, cert, 0o644}} {
				if err := config.SelfSignedWrite(w.file, w.data, w.mode); err != nil {
					return fmt.Errorf("write %s: %w", w.file, err)
				}
			}

			return f.put(ctx, pki.CertOffer{Serial: rec.Serial, Next: cert}, certFile, keyFile)
		},
	); err != nil {
		return err
	}
	f.Pending.Send(ctx, f.Audit)

	return nil
}

// offerAgain writes the offer o, as put does, in a root span of its own,
// unless the bucket has it already: an offer of a next certificate that
// NATS has, or a refusal.
func (f CertFollower) offerAgain(
	ctx context.Context,
	o pki.CertOffer,
	certFile string,
	keyFile string,
) error {
	if entry, err := f.KV.KVGet(ctx, f.Bucket, pki.NATSCertOfferKey); err == nil {
		var had pki.CertOffer
		if json.Unmarshal(entry.Value(), &had) == nil && had.Serial == o.Serial &&
			had.Refused == o.Refused &&
			pki.CertFingerprint(had.Next) == pki.CertFingerprint(o.Next) {
			return nil
		}
	}
	ctx, span := otel.Tracer(tracerName).Start(ctx, "nats.tls_cert.next")
	defer span.End()

	return opspan.Status(span, f.put(ctx, o, certFile, keyFile))
}

// put writes the offer o, signed with the key of certFile, the certificate
// that NATS serves.
func (f CertFollower) put(
	ctx context.Context,
	o pki.CertOffer,
	certFile string,
	keyFile string,
) error {
	certPEM, err := avfs.ReadFile(hostFS, certFile)
	if err != nil {
		return fmt.Errorf("read the certificate that NATS serves: %w", err)
	}
	keyPEM, err := avfs.ReadFile(hostFS, keyFile)
	if err != nil {
		return fmt.Errorf("read the key of the certificate that NATS serves: %w", err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return fmt.Errorf("load the certificate that NATS serves: %w", err)
	}
	if err := o.Sign(pair.PrivateKey.(crypto.Signer)); err != nil {
		return fmt.Errorf("sign the offer: %w", err)
	}
	// An offer of byte slices, a number and strings always marshals.
	data, _ := json.Marshal(o)
	if _, err := f.KV.KVPut(ctx, f.Bucket, pki.NATSCertOfferKey, data); err != nil {
		return fmt.Errorf("write the offer: %w", err)
	}

	return nil
}

// serve switches the server to Next of the switch rec. NATS renames only
// when Next is the fingerprint of its nats.next.crt; a switch to the
// certificate that it serves is done.
func (f CertFollower) serve(
	ctx context.Context,
	rec pki.CertRecord,
) error {
	certFile, keyFile := config.SelfSignedFiles(f.Dir, "nats")
	nextCert, nextKey := config.SelfSignedFiles(f.Dir, "nats.next")
	served, err := avfs.ReadFile(hostFS, certFile)
	if err != nil {
		return fmt.Errorf("read the certificate that NATS serves: %w", err)
	}
	want := pki.CertFingerprint(rec.Next)
	if pki.CertFingerprint(served) == want {
		return nil
	}
	next, err := avfs.ReadFile(hostFS, nextCert)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read the next certificate: %w", err)
	}
	if err != nil || pki.CertFingerprint(next) != want {
		f.Log.Warn("the switch names a certificate that NATS did not make, such as the "+
			"switch of an earlier rotation: NATS keeps its files",
			slog.String("next", want))

		return nil
	}
	if err := f.Pending.Rewrite(ctx, "nats.tls_cert.switch", certFile, audit.Fingerprint(next),
		"cert.switch", "nats",
		"previous="+pki.CertFingerprint(served)+" current="+want+" reason="+rec.Switch,
		func(context.Context) error {
			return promote(next, nextCert, nextKey, certFile, keyFile)
		},
	); err != nil {
		return err
	}
	f.Pending.Send(ctx, f.Audit)
	if f.Event != nil {
		f.Event(ctx, "cert_rotated", "previous="+pki.CertFingerprint(served)+" current="+want)
	}

	return nil
}

// promote renames the next files into place: the key first, so that a
// handshake between the two renames finds a pair that does not load, and
// the server keeps the last one. A switch that stopped between them finds
// the next key in place, and renames only the certificate.
func promote(
	next []byte,
	nextCert string,
	nextKey string,
	certFile string,
	keyFile string,
) error {
	for _, r := range [][2]string{{nextKey, keyFile}, {nextCert, certFile}} {
		err := hostFS.Rename(r[0], r[1])
		if err == nil || r[0] == nextKey && errors.Is(err, fs.ErrNotExist) && pairs(next, keyFile) {
			continue
		}

		return fmt.Errorf("switch to the next certificate: %w", err)
	}

	return nil
}

// finishSwitch finishes a switch that stopped between its two renames, in
// the directory dir of the certificate: the next key is in place as
// nats.key, and nats.next.crt is its pair. Then it renames the certificate
// into place, as the switch would have.
func finishSwitch(
	dir string,
) error {
	certFile, keyFile := config.SelfSignedFiles(dir, "nats")
	nextCert, _ := config.SelfSignedFiles(dir, "nats.next")
	next, err := avfs.ReadFile(hostFS, nextCert)
	if err != nil || !pairs(next, keyFile) {
		return nil
	}
	if err := hostFS.Rename(nextCert, certFile); err != nil {
		return fmt.Errorf("finish the switch to the next certificate: %w", err)
	}

	return nil
}

// pairs is whether the PEM certificate cert and the key in keyFile are a
// pair.
func pairs(
	cert []byte,
	keyFile string,
) bool {
	key, err := avfs.ReadFile(hostFS, keyFile)
	if err != nil {
		return false
	}
	_, err = tls.X509KeyPair(cert, key)

	return err == nil
}

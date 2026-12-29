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

package pki

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"strconv"
	"strings"
)

// NATSCertStateKey is the key of the CertRecord of the NATS server's
// certificate in the state bucket, which each agent follows.
const NATSCertStateKey = "pki.cert.nats"

// NATSCertOfferKey is the key of the CertOffer of the NATS server in the
// state bucket, which NATS writes for a request.
const NATSCertOfferKey = "pki.cert.nats.offer"

// certRecordDomain separates the signed bytes of a CertRecord from each
// other message that the controller's key signs.
const certRecordDomain = "osapi-cert-v1"

// certOfferDomain separates the signed bytes of a CertOffer from each other
// message that the key of a certificate signs.
const certOfferDomain = "osapi-cert-offer-v1"

// The reasons of a switch: each agent that the switch waits for trusts the
// next certificate, or the grace period ended.
const (
	SwitchTrusted = "trusted"
	SwitchGrace   = "grace"
)

// CertRecord is the state of the rotation of a server's certificate that the
// agents trust: the NATS server's self-signed one, which each agent pins.
// The controller's key signs it, so an agent and NATS take only a record
// that a controller key they trust signed. A record with RequestedAt and no
// Next is a request: NATS makes the next certificate and offers it. A
// record with a Next is a rotation in progress: each agent adds Next to the
// certificates that it trusts, and its registration reports it. A record
// with a Switch asks NATS to serve Next. After the switch, Current is the
// new certificate, which the server serves, and it has no Next.
type CertRecord struct {
	// Serial grows by one with each record that the controller writes.
	Serial uint64 `json:"serial"`
	// Name is the certificate's, as list shows it, such as nats.
	Name string `json:"name"`
	// Current is the PEM certificate that the server serves.
	Current []byte `json:"current"`
	// Next is the PEM certificate that the server switches to, during a
	// rotation.
	Next []byte `json:"next,omitempty"`
	// StartedAt is when the rotation in progress started.
	StartedAt string `json:"started_at,omitempty"`
	// RequestedAt is when a person or a token asked for the rotation.
	RequestedAt string `json:"requested_at,omitempty"`
	// Switch is the reason of the switch to Next: SwitchTrusted or
	// SwitchGrace.
	Switch string `json:"switch,omitempty"`
	// Refused is why NATS refused the last request, such as a cert_file of
	// the operator.
	Refused string `json:"refused,omitempty"`
	// Signature is the controller key's Ed25519 signature of the record.
	Signature []byte `json:"signature"`
}

// signed is the bytes that Signature signs: each field but the signature,
// in a fixed order, after a domain string.
func (r CertRecord) signed() []byte {
	var b strings.Builder
	b.WriteString(certRecordDomain)
	for _, f := range [][2]string{
		{"serial", strconv.FormatUint(r.Serial, 10)},
		{"name", r.Name},
		{"current", CertFingerprint(r.Current)},
		{"next", CertFingerprint(r.Next)},
		{"started_at", r.StartedAt},
		{"requested_at", r.RequestedAt},
		{"switch", r.Switch},
		{"refused", r.Refused},
	} {
		b.WriteString("\n" + f[0] + "=" + f[1])
	}

	return []byte(b.String())
}

// Sign signs the record with priv, the controller's private key.
func (r *CertRecord) Sign(
	priv PrivateKey,
) {
	r.Signature = Sign(priv, r.signed())
}

// SignWith signs the record with the private key of keys, through the
// Holder of keys when a different process keeps the key.
func (r *CertRecord) SignWith(
	ctx context.Context,
	keys *Manager,
) error {
	sig, err := keys.SignContext(ctx, r.signed())
	if err != nil {
		return err
	}
	r.Signature = sig

	return nil
}

// SignedWith reports whether verify, such as the VerifyWithGrace of an
// agent's keys, accepts the signature, and the signature covers all of
// Current and Next.
func (r CertRecord) SignedWith(
	verify func(data []byte, signature []byte) bool,
) bool {
	return CheckSignature(r.Signature) == nil &&
		oneCert(r.Current) && oneCert(r.Next) &&
		verify(r.signed(), r.Signature)
}

// Requested reports whether the record is a request: it has RequestedAt and
// no next certificate yet.
func (r CertRecord) Requested() bool {
	return r.RequestedAt != "" && len(r.Next) == 0
}

// Rotating reports whether a rotation is in progress: the record has a next
// certificate that is not its current one.
func (r CertRecord) Rotating() bool {
	return len(r.Next) > 0 && !bytes.Equal(r.Next, r.Current)
}

// CertFingerprint is the SHA-256 of the first certificate in pemData, as
// SHA256:<hex>, or empty when it has none.
func CertFingerprint(
	pemData []byte,
) string {
	block, _ := pem.Decode(pemData)
	if block == nil || block.Type != "CERTIFICATE" {
		return ""
	}
	sum := sha256.Sum256(block.Bytes)

	return "SHA256:" + hex.EncodeToString(sum[:])
}

// oneCert reports whether pemData is empty, or one PEM certificate with no
// other data. A signature covers the CertFingerprint of a certificate, and
// thus only its first block, but an agent trusts each certificate of the
// data.
func oneCert(
	pemData []byte,
) bool {
	block, _ := pem.Decode(pemData)
	if block == nil {
		return len(pemData) == 0
	}

	return bytes.Equal(pemData,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: block.Bytes}))
}

// CertOffer is the answer of NATS to a request: the next certificate that it
// made, or why it refused. The key of the certificate that NATS serves signs
// it, which only the NATS process has, so the controller takes an offer
// only when the key of Current of the record signed it.
type CertOffer struct {
	// Serial is the serial of the request that the offer answers.
	Serial uint64 `json:"serial"`
	// Next is the PEM certificate that NATS made, or nil.
	Next []byte `json:"next,omitempty"`
	// Refused is why NATS refused the request, or empty.
	Refused string `json:"refused,omitempty"`
	// Signature is the signature of the offer by the key of the certificate
	// that NATS serves.
	Signature []byte `json:"signature"`
}

// signed is the bytes that Signature signs: each field but the signature,
// in a fixed order, after a domain string.
func (o CertOffer) signed() []byte {
	return []byte(certOfferDomain +
		"\nserial=" + strconv.FormatUint(o.Serial, 10) +
		"\nnext=" + CertFingerprint(o.Next) +
		"\nrefused=" + o.Refused)
}

// Sign signs the offer with key, the key of the certificate that NATS
// serves: ECDSA or RSA, over the SHA-256 of the signed bytes.
func (o *CertOffer) Sign(
	key crypto.Signer,
) error {
	digest := sha256.Sum256(o.signed())
	sig, err := key.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		return err
	}
	o.Signature = sig

	return nil
}

// SignedBy reports whether the key of the PEM certificate cert signed the
// offer, and the signature covers all of Next.
func (o CertOffer) SignedBy(
	cert []byte,
) bool {
	block, _ := pem.Decode(cert)
	if block == nil || !oneCert(o.Next) {
		return false
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false
	}
	digest := sha256.Sum256(o.signed())
	switch pub := c.PublicKey.(type) {
	case *ecdsa.PublicKey:
		return ecdsa.VerifyASN1(pub, digest[:], o.Signature)
	case *rsa.PublicKey:
		return rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], o.Signature) == nil
	}

	return false
}

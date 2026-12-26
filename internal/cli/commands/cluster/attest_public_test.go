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

package cluster_test

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
	"github.com/sigstore/sigstore-go/pkg/tlog"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"golang.org/x/crypto/cryptobyte"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
)

// releaseWorkflow and actionsIssuer are the name and the issuer of the
// certificate that signs the release v1.0.0.
const (
	releaseWorkflow = "https://github.com/osapi-io/osapi/.github/workflows/release.yml@refs/tags/v1.0.0"
	actionsIssuer   = "https://token.actions.githubusercontent.com"
)

// virtualSigstore is the virtual Sigstore of sigstore-go, with a CA of its
// own: the CA of sigstore-go gives a certificate no timestamp of the
// certificate log, which Sigstore does.
type virtualSigstore struct {
	*ca.VirtualSigstore
	authority *root.FulcioCertificateAuthority
	caKey     *ecdsa.PrivateKey
	logKey    *ecdsa.PrivateKey
}

// attestation is one attestation of a test: the name and the issuer of its
// certificate, and the content of each file that it has the SHA-256 of.
type attestation struct {
	name   string
	issuer string
	files  []string
	// noCertLog is a certificate that the certificate log does not have, and
	// noLog an attestation that the transparency log does not have.
	noCertLog bool
	noLog     bool
}

// newVirtualSigstore makes the keys of a virtualSigstore.
func newVirtualSigstore(
	t require.TestingT,
) *virtualSigstore {
	v, err := ca.NewVirtualSigstore()
	require.NoError(t, err)
	rootCert, rootKey, err := ca.GenerateRootCa()
	require.NoError(t, err)
	cert, key, err := ca.GenerateFulcioIntermediate(rootCert, rootKey)
	require.NoError(t, err)
	logKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	return &virtualSigstore{
		VirtualSigstore: v,
		authority: &root.FulcioCertificateAuthority{
			Root: rootCert, Intermediates: []*x509.Certificate{cert},
			ValidityPeriodStart: rootCert.NotBefore, ValidityPeriodEnd: rootCert.NotAfter,
		},
		caKey: key, logKey: logKey,
	}
}

// FulcioCertificateAuthorities is the CA of v.
func (v *virtualSigstore) FulcioCertificateAuthorities() []root.CertificateAuthority {
	return []root.CertificateAuthority{v.authority}
}

// CTLogs is the certificate log of v.
func (v *virtualSigstore) CTLogs() map[string]*root.TransparencyLog {
	id := v.logID()

	return map[string]*root.TransparencyLog{hex.EncodeToString(id): {
		ID: id, PublicKey: v.logKey.Public(), HashFunc: crypto.SHA256,
		SignatureHashFunc: crypto.SHA256,
	}}
}

// logID is the ID of the certificate log: the SHA-256 of its public key.
func (v *virtualSigstore) logID() []byte {
	//nolint:errcheck // a key of P-256 always marshals
	der, _ := x509.MarshalPKIXPublicKey(v.logKey.Public())
	sum := sha256.Sum256(der)

	return sum[:]
}

// timestamp is the extension with the timestamp of the certificate log for
// the certificate whose signed part is tbs, as RFC 6962 has it.
func (v *virtualSigstore) timestamp(
	t require.TestingT,
	tbs []byte,
) pkix.Extension {
	issuer := sha256.Sum256(v.authority.Intermediates[0].RawSubjectPublicKeyInfo)
	//nolint:gosec // the time is after 1970
	now := uint64(time.Now().UnixMilli())
	var in cryptobyte.Builder
	in.AddUint8(0) // version 1
	in.AddUint8(0) // a timestamp of a certificate
	in.AddUint64(now)
	in.AddUint16(1) // a certificate with no timestamp yet
	in.AddBytes(issuer[:])
	in.AddUint24LengthPrefixed(func(b *cryptobyte.Builder) { b.AddBytes(tbs) })
	in.AddUint16(0) // no extensions
	sum := sha256.Sum256(in.BytesOrPanic())
	sig, err := ecdsa.SignASN1(rand.Reader, v.logKey, sum[:])
	require.NoError(t, err)

	var list cryptobyte.Builder
	list.AddUint16LengthPrefixed(func(b *cryptobyte.Builder) {
		b.AddUint16LengthPrefixed(func(b *cryptobyte.Builder) {
			b.AddUint8(0)
			b.AddBytes(v.logID())
			b.AddUint64(now)
			b.AddUint16(0)
			b.AddUint8(4) // SHA-256
			b.AddUint8(3) // ECDSA
			b.AddUint16LengthPrefixed(func(b *cryptobyte.Builder) { b.AddBytes(sig) })
		})
	})
	value, err := asn1.Marshal(list.BytesOrPanic())
	require.NoError(t, err)

	return pkix.Extension{Id: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 11129, 2, 4, 2}, Value: value}
}

// logEntry is the entry of the transparency log for envelope, with its
// promise and its kind, which the entry of sigstore-go does not have.
func (v *virtualSigstore) logEntry(
	t require.TestingT,
	cert *x509.Certificate,
	envelope *dsse.Envelope,
	sig []byte,
) map[string]any {
	now := time.Now().Unix()
	entry, err := v.GenerateTlogEntry(cert, envelope, sig, now, true)
	require.NoError(t, err)
	data, err := protojson.Marshal(entry.TransparencyLogEntry())
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(data, &out))
	id, err := v.RekorLogID()
	require.NoError(t, err)
	promise, err := v.RekorSignPayload(tlog.RekorPayload{
		Body: out["canonicalizedBody"], IntegratedTime: now, LogID: id,
	})
	require.NoError(t, err)
	out["inclusionPromise"] = map[string]any{"signedEntryTimestamp": promise}
	out["kindVersion"] = map[string]string{"kind": "dsse", "version": "0.0.1"}

	return out
}

// attest is a as a line of attestations.jsonl.
func (v *virtualSigstore) attest(
	t require.TestingT,
	a attestation,
) string {
	name, err := url.Parse(a.name)
	require.NoError(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), URIs: []*url.URL{name},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(10 * time.Minute),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
		ExtraExtensions: []pkix.Extension{{
			Id: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 1}, Value: []byte(a.issuer),
		}},
	}
	sign := func() *x509.Certificate {
		der, err := x509.CreateCertificate(rand.Reader, template, v.authority.Intermediates[0],
			key.Public(), v.caKey)
		require.NoError(t, err)
		cert, err := x509.ParseCertificate(der)
		require.NoError(t, err)

		return cert
	}
	cert := sign()
	if !a.noCertLog {
		template.ExtraExtensions = append(template.ExtraExtensions,
			v.timestamp(t, cert.RawTBSCertificate))
		cert = sign()
	}

	subjects := make([]map[string]any, 0, len(a.files))
	for _, f := range a.files {
		subjects = append(subjects, map[string]any{
			"name": "file", "digest": map[string]string{"sha256": sha256Hex(f)},
		})
	}
	body, err := json.Marshal(map[string]any{
		"_type": "https://in-toto.io/Statement/v1", "subject": subjects,
		"predicateType": "https://slsa.dev/provenance/v1", "predicate": map[string]any{},
	})
	require.NoError(t, err)
	const payloadType = "application/vnd.in-toto+json"
	sum := sha256.Sum256(dsse.PAE(payloadType, body))
	sig, err := ecdsa.SignASN1(rand.Reader, key, sum[:])
	require.NoError(t, err)
	envelope := &dsse.Envelope{
		PayloadType: payloadType, Payload: base64.StdEncoding.EncodeToString(body),
		Signatures: []dsse.Signature{{Sig: base64.StdEncoding.EncodeToString(sig)}},
	}
	entries := []map[string]any{}
	if !a.noLog {
		entries = append(entries, v.logEntry(t, cert, envelope, sig))
	}
	line, err := json.Marshal(map[string]any{
		"mediaType": "application/vnd.dev.sigstore.bundle.v0.3+json",
		"verificationMaterial": map[string]any{
			"certificate": map[string]any{"rawBytes": cert.Raw},
			"tlogEntries": entries,
		},
		"dsseEnvelope": map[string]any{
			"payloadType": payloadType, "payload": envelope.Payload,
			"signatures": []map[string]string{{"sig": envelope.Signatures[0].Sig}},
		},
	})
	require.NoError(t, err)

	return string(line) + "\n"
}

type AttestPublicTestSuite struct {
	suite.Suite
}

func TestAttestPublicTestSuite(t *testing.T) {
	suite.Run(t, new(AttestPublicTestSuite))
}

// TestVerify checks the release with the check of apply, as osapi xbuild
// checks checksums.txt of the release of its UI.
func (s *AttestPublicTestSuite) TestVerify() {
	const sums = "the sums of the release"
	sigstore := newVirtualSigstore(s.T())
	signed := sigstore.attest(s.T(), attestation{
		name: releaseWorkflow, issuer: actionsIssuer, files: []string{sums},
	})
	tests := []struct {
		name         string
		attestations string
		data         string
		rootErr      error
		validateFunc func(err error)
	}{
		{
			name:         "when the release workflow attested the file, it passes",
			attestations: signed,
			data:         sums,
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:         "when no attestation has the SHA-256 of the file, it is refused",
			attestations: signed,
			data:         "changed sums",
			validateFunc: func(err error) {
				s.ErrorContains(err,
					"checksums.txt of the release v1.0.0 has no attestation that passes")
			},
		},
		{
			name: "when the release has no attestations.jsonl, it is refused",
			data: sums,
			validateFunc: func(err error) {
				s.ErrorContains(err,
					"download attestations.jsonl of the release v1.0.0: 404 Not Found")
			},
		},
		{
			name:         "when the trusted root does not read, it is refused",
			attestations: signed,
			data:         sums,
			rootErr:      errors.New("no network"),
			validateFunc: func(err error) {
				s.EqualError(err, "read the trusted root of Sigstore: no network")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			get := func(_ context.Context, url string) ([]byte, error) {
				if url == releaseURL+"attestations.jsonl" && tc.attestations != "" {
					return []byte(tc.attestations), nil
				}

				return nil, errors.New("404 Not Found")
			}
			trustedRoot := func(context.Context, string) (root.TrustedMaterial, error) {
				return sigstore, tc.rootErr
			}

			tc.validateFunc(cluster.Verify(context.Background(), get, trustedRoot,
				"1.0.0", "checksums.txt", []byte(tc.data)))
		})
	}
}

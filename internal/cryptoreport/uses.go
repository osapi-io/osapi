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

package cryptoreport

import "github.com/osapi-io/osapi/internal/pki"

// The verdicts of a use of crypto, in words.
const (
	VerdictApproved    = "approved in FIPS mode"
	VerdictNotOnlyMode = "approved in FIPS mode but refused in only mode"
	VerdictNotApproved = "not approved in FIPS mode"
)

// aesGCM is the standard of AES-256-GCM: AES, and its GCM mode.
const aesGCM = "FIPS 197, SP 800-38D"

// The uses of crypto in osapi. OnlyMode is a claim that a check holds: a
// use that works in FIPS 140-3 only mode is in a package that the
// fips140=only CI job tests (go_fips_packages in the justfile), and a use
// that does not has a test in that job that shows the failure, so a fix
// upstream fails the test until the use says so.
var (
	// APITokens sign and verify the API's bearer tokens.
	APITokens = Algorithm{
		Name: "API tokens", Algorithm: "HMAC-SHA256 (HS256)", Standard: "FIPS 198-1, FIPS 180-4",
		Approved: true, OnlyMode: true,
	}.judged()
	// Signatures sign and verify jobs, joins, admissions and registrations,
	// with the signing key of the suite of the process.
	Signatures = Algorithm{
		Name: "job, join and admission signatures", Algorithm: pki.CurrentSuite().SignName(),
		Standard: pki.CurrentSuite().SignStandard(), Approved: true, OnlyMode: true,
	}.judged()
	// Seal seals each secret of a job to the agents that run it, with the
	// encryption key of the suite of the process.
	Seal = Algorithm{
		Name: "secrets sealed to agents", Algorithm: pki.CurrentSuite().SealName,
		Standard: pki.CurrentSuite().SealStandard, Approved: true, OnlyMode: true,
	}.judged()
	// Vault encrypts the values of the controller's vault.
	Vault = Algorithm{
		Name: "controller vault", Algorithm: "AES-256-GCM", Standard: aesGCM,
		Approved: true, OnlyMode: true,
	}.judged()
	// NATSAuth signs and verifies the NATS operator, account and user JWTs.
	NATSAuth = Algorithm{
		Name:      "NATS operator, account and user JWTs",
		Algorithm: pki.CurrentSuite().NATSKey + " (nkeys)",
		Standard:  pki.CurrentSuite().NATSStandard,
		Approved:  true,
		OnlyMode:  true,
	}.judged()
	// Store encrypts the JetStream store of the NATS server.
	Store = Algorithm{
		Name:      "JetStream store",
		Algorithm: "AES-256-GCM (nats-server)",
		Standard:  aesGCM,
		Approved:  true,
		Reason: "nats-server picks its own GCM nonce, which FIPS 140-3 only mode refuses; " +
			"in that mode osapi refuses nats.server.jetstream.key_file",
	}.judged()
)

// judged is a with its verdict.
func (a Algorithm) judged() Algorithm {
	switch {
	case !a.Approved:
		a.Verdict = VerdictNotApproved
	case !a.OnlyMode:
		a.Verdict = VerdictNotOnlyMode
	default:
		a.Verdict = VerdictApproved
	}

	return a
}

// Certificates are the uses of the certificates that a process serves: each
// with its key and signature algorithms, approved when pki approves both,
// and then of the digital signatures of FIPS 186-5.
func Certificates(
	certs []pki.Cert,
) []Algorithm {
	var out []Algorithm
	for _, c := range certs {
		if c.State != pki.CertOK {
			continue
		}
		ok := c.FIPS != nil && *c.FIPS
		a := Algorithm{
			Name:      "certificate " + c.Name,
			Algorithm: c.Key + ", " + c.Signature,
			Approved:  ok, OnlyMode: ok,
		}
		if ok {
			a.Standard = "FIPS 186-5"
		} else {
			a.Reason = "the key or the signature algorithm is not approved"
		}
		out = append(out, a.judged())
	}

	return out
}

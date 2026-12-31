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

package cluster

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// checksumsFile and attestationsFile are the files of a release that a check
// of it reads: the SHA-256 of each file, and the attestations of the files,
// one Sigstore bundle on each line.
const (
	checksumsFile    = "checksums.txt"
	attestationsFile = "attestations.jsonl"
)

// trustedRootURL is where sigstore-go reads the trusted root of Sigstore.
const trustedRootURL = tuf.DefaultMirror

// releaseIssuer and releaseWorkflow are the issuer and, before the tag, the
// name of the certificate that signs the attestations of a release: the
// release workflow of osapi, as GitHub Actions runs it.
const (
	releaseIssuer   = "https://token.actions.githubusercontent.com"
	releaseWorkflow = "https://github.com/osapi-io/osapi/.github/workflows/release.yml@refs/tags/"
)

// Verify passes when attestations.jsonl of the release of version has an
// attestation of data, the file name of the release, that the release
// workflow of osapi signed for its tag. It is the check that apply makes of a
// release, for another command, such as osapi xbuild, which checks
// checksums.txt of a release before it trusts a file in it. get downloads a
// file of the release, and trustedRoot reads the trusted root of Sigstore, as
// Get and TrustedRoot of Deps do.
func Verify(
	ctx context.Context,
	get func(ctx context.Context, url string) ([]byte, error),
	trustedRoot func(ctx context.Context, url string) (root.TrustedMaterial, error),
	version string,
	name string,
	data []byte,
) error {
	s := &store{d: Deps{Get: get, TrustedRoot: trustedRoot, Version: version}}

	return s.verify(ctx, name, data)
}

// verify passes when an attestation of the release has the SHA-256 of data,
// the file name of the release, is in the transparency log of Sigstore, and
// has the certificate of the release workflow for the tag of the release.
// The run reads the attestations and the trusted root at most one time.
func (s *store) verify(
	ctx context.Context,
	name string,
	data []byte,
) (err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.verify",
		trace.WithAttributes(
			attribute.String("osapi.file", name),
			attribute.String("osapi.release", s.tag()),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	if s.attestations == nil {
		if s.attestations, err = s.get(ctx, attestationsFile); err != nil {
			return err
		}
	}
	v, err := s.trusted(ctx)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	policy := verify.NewPolicy(
		verify.WithArtifactDigest("sha256", sum[:]),
		verify.WithCertificateIdentity(verify.CertificateIdentity{
			SubjectAlternativeName: verify.SubjectAlternativeNameMatcher{
				SubjectAlternativeName: releaseWorkflow + s.tag(),
			},
			Issuer: verify.IssuerMatcher{Issuer: releaseIssuer},
		}),
	)
	var reasons []string
	for line := range bytes.Lines(s.attestations) {
		b := new(bundle.Bundle)
		err := b.UnmarshalJSON(line)
		if err == nil {
			_, err = v.Verify(b, policy)
		}
		if err == nil {
			return nil
		}
		reasons = append(reasons, err.Error())
	}
	if len(reasons) == 0 {
		reasons = []string{attestationsFile + " has no line"}
	}

	return fmt.Errorf("%s of the release %s has no attestation that passes: %s",
		name, s.tag(), strings.Join(reasons, "; "))
}

// trusted is the verifier of the run, with the trusted root of Sigstore. An
// attestation needs what gh attestation verify needs: a certificate in the
// certificate log, an entry in the transparency log, and a time that Sigstore
// signed.
func (s *store) trusted(
	ctx context.Context,
) (v *verify.Verifier, err error) {
	if s.verifier != nil {
		return s.verifier, nil
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.trusted_root",
		trace.WithAttributes(
			attribute.String("osapi.url", trustedRootURL),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	m, err := s.d.TrustedRoot(ctx, trustedRootURL)
	if err != nil {
		return nil, fmt.Errorf("read the trusted root of Sigstore: %w", err)
	}
	s.verifier, err = verify.NewVerifier(m,
		verify.WithSignedCertificateTimestamps(1),
		verify.WithTransparencyLog(1),
		verify.WithObserverTimestamps(1))

	return s.verifier, err
}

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

// Package seal keeps the secret values of a job from each reader but its
// target agents. The controller makes a new random 256-bit key for each job,
// encrypts each value with it, and seals the job key to the encryption key of
// each target agent with HPKE. The suite table of package pki selects each
// algorithm, and each is FIPS 140-3 approved, from the Go standard library.
//
// For an agent with the public key R of suite S, hpke.NewSender of R gets
// the info "osapi-seal-v2" and the export-only AEAD, and Export of the job ID
// gives the 32-byte key-encryption key. The sealed key is base64url, with no
// padding, of the ID of S, the encapsulation, and the job key encrypted with
// the AEAD of S under the key-encryption key. A sealed value is Prefix, then
// base64url of the suite ID, and the value encrypted with the job key. The
// additional data of each is the suite ID and the job ID. Thus a value or a
// key that somebody copies to a different job, or gives a different ID, does
// not open.
package seal

import (
	"context"
	"crypto/cipher"
	"crypto/hpke"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret"
)

// Prefix starts each sealed value in the data of a job.
const Prefix = "sealed:"

// info is the HPKE info of each seal of a job key.
const info = "osapi-seal-v2"

// ErrNotSealedToAgent is the error of a job that has sealed values, but no
// job key for this agent, such as an agent that joined after the
// controller queued the job.
var ErrNotSealedToAgent = errors.New("the job was not sealed to this agent")

// encoding is the text form of a sealed value and of a sealed key.
var encoding = base64.RawURLEncoding

// newSender is hpke.NewSender, and sealAEAD is SealAEAD of a suite.
// Overridable in tests via export_test.go.
var (
	newSender = hpke.NewSender
	sealAEAD  = (*pki.Suite).SealAEAD
)

// Sealer seals the values of one job.
type Sealer struct {
	jobID string
	key   []byte
	suite *pki.Suite
	aead  cipher.AEAD
}

// New is a Sealer for the job jobID, with a new random job key, which seals
// each value in the suite of the process.
func New(
	jobID string,
) (*Sealer, error) {
	s := pki.CurrentSuite()
	key := make([]byte, s.SealKeySize())
	_, _ = rand.Read(key)
	aead, err := sealAEAD(s, key)
	if err != nil {
		return nil, fmt.Errorf("make the job key: %w", err)
	}

	return &Sealer{jobID: jobID, key: key, suite: s, aead: aead}, nil
}

// additional is the additional data of a seal of suite id for jobID.
func additional(
	id byte,
	jobID string,
) []byte {
	return append([]byte{id}, jobID...)
}

// Value is v sealed with the job key: Prefix, then the suite ID, the nonce,
// the ciphertext and the tag.
func (s *Sealer) Value(
	v secret.Value,
) string {
	sealed := s.aead.Seal(
		[]byte{s.suite.ID},
		nil,
		[]byte(v.Reveal()),
		additional(s.suite.ID, s.jobID),
	)

	return Prefix + encoding.EncodeToString(sealed)
}

// KeyFor is the job key sealed to recipient, the public encryption key of
// an agent in pki.EncryptionKeyEncoding, in the suite of that key.
func (s *Sealer) KeyFor(
	recipient string,
) (string, error) {
	suite, pub, err := pki.ParseEncryptionKey(recipient)
	if err != nil {
		return "", fmt.Errorf("seal the job key: %w", err)
	}
	enc, sender, err := newSender(pub, suite.KDF, hpke.ExportOnly(), []byte(info))
	if err != nil {
		return "", fmt.Errorf("seal the job key: %w", err)
	}
	//nolint:errcheck // an export of SealKeySize bytes does not fail, and sealAEAD refuses a nil key
	kek, _ := sender.Export(s.jobID, suite.SealKeySize())
	aead, err := sealAEAD(suite, kek)
	if err != nil {
		return "", fmt.Errorf("seal the job key: %w", err)
	}
	sealed := append([]byte{suite.ID}, enc...)
	sealed = aead.Seal(sealed, nil, s.key, additional(suite.ID, s.jobID))

	return encoding.EncodeToString(sealed), nil
}

// Opener opens the sealed values of one job.
type Opener struct {
	jobID string
	key   []byte
}

// Open is the Opener of the job jobID: own, the encryption key of the agent,
// opens sealedKey, the job key that the controller sealed to it. A sealed key
// of a suite that the table does not have, or that is not the suite of own,
// is an error that names its ID.
func Open(
	jobID string,
	sealedKey string,
	own pki.EncryptionKey,
) (*Opener, error) {
	raw, err := encoding.DecodeString(sealedKey)
	if err != nil {
		return nil, fmt.Errorf("open the job key: %w", err)
	}
	if len(raw) == 0 {
		return nil, errors.New("open the job key: it is empty")
	}
	suite, priv, err := own.Open()
	if err != nil {
		return nil, fmt.Errorf("open the job key: %w", err)
	}
	if raw[0] != suite.ID {
		return nil, fmt.Errorf(
			"open the job key: suite ID %d is not suite ID %d of the key of this agent",
			raw[0],
			suite.ID,
		)
	}
	if len(raw) < 1+suite.EncSize {
		return nil, errors.New("open the job key: it is too short")
	}
	r, err := hpke.NewRecipient(
		raw[1:1+suite.EncSize],
		priv,
		suite.KDF,
		hpke.ExportOnly(),
		[]byte(info),
	)
	if err != nil {
		return nil, fmt.Errorf("open the job key: %w", err)
	}
	//nolint:errcheck // an export of SealKeySize bytes does not fail, and sealAEAD refuses a nil key
	kek, _ := r.Export(jobID, suite.SealKeySize())
	aead, err := sealAEAD(suite, kek)
	if err != nil {
		return nil, fmt.Errorf("open the job key: %w", err)
	}
	key, err := aead.Open(nil, nil, raw[1+suite.EncSize:], additional(suite.ID, jobID))
	if err != nil || len(key) != suite.SealKeySize() {
		return nil, errors.New("open the job key: it is not sealed to this agent for this job")
	}

	return &Opener{jobID: jobID, key: key}, nil
}

// Value is the value that v, a sealed value, holds. A value of a suite that
// the table does not have is an error that names its ID.
func (o *Opener) Value(
	v secret.Value,
) (secret.Value, error) {
	text, ok := strings.CutPrefix(v.Reveal(), Prefix)
	if !ok {
		return "", errors.New("a secret of the job is not sealed")
	}
	raw, err := encoding.DecodeString(text)
	if err != nil || len(raw) == 0 {
		return "", errors.New("a sealed secret of the job is not valid")
	}
	suite, err := pki.SuiteByID(raw[0])
	if err != nil {
		return "", fmt.Errorf("a sealed secret of the job: %w", err)
	}
	aead, err := sealAEAD(suite, o.key)
	if err != nil {
		return "", fmt.Errorf("a sealed secret of the job: %w", err)
	}
	plain, err := aead.Open(nil, nil, raw[1:], additional(suite.ID, o.jobID))
	if err != nil {
		return "", errors.New("a sealed secret of the job does not open")
	}

	return secret.Value(plain), nil
}

// openerKey is the context key of the Opener of a job.
type openerKey struct{}

// WithOpener is ctx with o, the Opener of the job that the agent runs.
func WithOpener(
	ctx context.Context,
	o *Opener,
) context.Context {
	return context.WithValue(ctx, openerKey{}, o)
}

// OpenerFrom is the Opener that WithOpener put in ctx, or nil when the job
// has no sealed value.
func OpenerFrom(
	ctx context.Context,
) *Opener {
	o, _ := ctx.Value(openerKey{}).(*Opener)

	return o
}

// One seals the one value v to recipient, the public encryption key of an
// agent in pki.EncryptionKeyEncoding, for id, as a job seals each value: the
// sealed value and the sealed key.
func One(
	id string,
	recipient string,
	v secret.Value,
) (value string, key string, err error) {
	s, err := New(id)
	if err != nil {
		return "", "", err
	}
	if key, err = s.KeyFor(recipient); err != nil {
		return "", "", err
	}

	return s.Value(v), key, nil
}

// OpenOne is the value that One sealed for id, with key, opened with own,
// the encryption key of the agent.
func OpenOne(
	id string,
	value string,
	key string,
	own pki.EncryptionKey,
) (secret.Value, error) {
	o, err := Open(id, key, own)
	if err != nil {
		return "", err
	}

	return o.Value(secret.Value(value))
}

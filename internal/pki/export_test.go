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
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hpke"
	"crypto/x509"
)

// SetGenerateKeyPairFn overrides the generateKeyPairFn function for testing.
func SetGenerateKeyPairFn(
	fn func() (ed25519.PublicKey, ed25519.PrivateKey, error),
) {
	generateKeyPairFn = fn
}

// ResetGenerateKeyPairFn restores the default generateKeyPairFn function.
func ResetGenerateKeyPairFn() {
	generateKeyPairFn = defaultGenerateKeyPair
}

// SetGenerateEncryptionKeyFn overrides how a new encryption key is made.
func SetGenerateEncryptionKeyFn(
	fn func() (*ecdh.PrivateKey, error),
) {
	generateEncryptionKeyFn = fn
}

// SetMarshalEncryptionKeyFn overrides the PKCS #8 encoding of a key.
func SetMarshalEncryptionKeyFn(
	fn func(any) ([]byte, error),
) {
	marshalEncryptionKeyFn = fn
}

// ResetEncryptionKeyFns restores the defaults of the encryption key hooks.
func ResetEncryptionKeyFns() {
	generateEncryptionKeyFn = generateEncryptionKey
	marshalEncryptionKeyFn = x509.MarshalPKCS8PrivateKey
}

// baseSuites is the suite table before a test adds a row.
var baseSuites = suites

// AddSuite adds s to the suite table, so a test reads a record of a suite
// that the table did not have before.
func AddSuite(
	s Suite,
) {
	suites = append(suites, s)
}

// ResetSuites restores the suite table.
func ResetSuites() {
	suites = baseSuites
}

// Hybrid is the row of the hybrid suite.
func Hybrid() Suite {
	return suites[0]
}

// MLDSAOnly is a suite of id that signs with ML-DSA-65 alone and seals with
// ML-KEM-768 alone: a row that a later release can add.
func MLDSAOnly(
	id byte,
) Suite {
	return Suite{
		ID:          id,
		Name:        "mldsa",
		Signs:       []SignPart{mldsa65Part},
		KEM:         hpke.MLKEM768(),
		KDF:         hpke.HKDFSHA256(),
		EncSize:     1088,
		KEMSeedSize: 64,
		SealName:    "HPKE MLKEM768, then AES-256-GCM",
	}
}

// BadSeed is a suite of id with an ML-DSA-65 part of a 16-byte seed, a size
// that ML-DSA-65 refuses: a key of the suite has no public key and does not
// sign.
func BadSeed(
	id byte,
) Suite {
	part := mldsa65Part
	part.SeedSize = 16

	return Suite{ID: id, Name: "bad-seed", Signs: []SignPart{part}}
}

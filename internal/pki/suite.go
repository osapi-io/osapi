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
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hpke"
	"crypto/mldsa"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
)

// The suite table selects each algorithm of the keys that osapi makes. Each
// public key, signature, sealed key and sealed value starts with the one-byte
// ID of its suite, and a reader takes the algorithms of the row of that ID.
// Thus a later algorithm is a new row and a rotation, not a new format.

// DefaultSuite is the name of the suite of crypto.suite when it is not set.
const DefaultSuite = "hybrid"

// algEd25519 is the name of Ed25519.
const algEd25519 = "Ed25519"

// stdEdDSA is the standard of Ed25519: the digital signatures of FIPS
// 186-5.
const stdEdDSA = "FIPS 186-5"

// signContext is the ML-DSA context of each signature of osapi.
const signContext = "osapi-sign-v1"

// Suite is a row of the suite table: the algorithms of each key that a
// process makes in it.
type Suite struct {
	// ID starts each key, signature and sealed value of the suite.
	ID byte
	// Name is the name that crypto.suite takes.
	Name string
	// Signs is each part of a signing key. A signature has a signature of
	// each part over the same bytes, and a verifier needs each.
	Signs []SignPart
	// KEM and KDF seal a job key to an agent with HPKE.
	KEM hpke.KEM
	KDF hpke.KDF
	// EncSize is the size of an encapsulation of KEM.
	EncSize int
	// KEMSeedSize is the size of the private key of KEM in its file.
	KEMSeedSize int
	// SealName and NATSKey name the algorithms for the report, and
	// SealStandard and NATSStandard the standards that they meet. The report
	// reads the algorithms of a certificate from each certificate it serves.
	SealName     string
	NATSKey      string
	SealStandard string
	NATSStandard string
}

// SignPart is one algorithm of a signing key of a suite.
type SignPart struct {
	Name string
	// Standard is the standard that the algorithm meets, for the report.
	Standard      string
	SeedSize      int
	PublicSize    int
	SignatureSize int
	public        func(seed []byte) ([]byte, error)
	sign          func(seed, msg []byte) ([]byte, error)
	verify        func(pub, msg, sig []byte) bool
}

// ed25519Part is Ed25519. A seed, a key and a signature of the sizes of the
// part do not fail.
var ed25519Part = SignPart{
	Name:          algEd25519,
	Standard:      stdEdDSA,
	SeedSize:      ed25519.SeedSize,
	PublicSize:    ed25519.PublicKeySize,
	SignatureSize: ed25519.SignatureSize,
	public: func(seed []byte) ([]byte, error) {
		return []byte(ed25519.NewKeyFromSeed(seed)[ed25519.SeedSize:]), nil
	},
	sign: func(seed, msg []byte) ([]byte, error) {
		return ed25519.Sign(ed25519.NewKeyFromSeed(seed), msg), nil
	},
	verify: func(pub, msg, sig []byte) bool {
		return ed25519.Verify(pub, msg, sig)
	},
}

// mldsa65Part is ML-DSA-65 (FIPS 204), with the context signContext. It
// signs in the deterministic form of FIPS 204, so a signature is the same
// each time, as an Ed25519 signature is: a reader that signs a record again
// finds one that the current key signed.
var mldsa65Part = SignPart{
	Name:          "ML-DSA-65",
	Standard:      "FIPS 204",
	SeedSize:      mldsa.PrivateKeySize,
	PublicSize:    mldsa.MLDSA65PublicKeySize,
	SignatureSize: mldsa.MLDSA65SignatureSize,
	public: func(seed []byte) ([]byte, error) {
		k, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), seed)
		if err != nil {
			return nil, err
		}

		return k.PublicKey().Bytes(), nil
	},
	sign: func(seed, msg []byte) ([]byte, error) {
		k, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), seed)
		if err != nil {
			return nil, err
		}

		return k.SignDeterministic(msg, &mldsa.Options{Context: signContext})
	},
	verify: func(pub, msg, sig []byte) bool {
		k, err := mldsa.NewPublicKey(mldsa.MLDSA65(), pub)

		return err == nil && mldsa.Verify(k, msg, sig, &mldsa.Options{Context: signContext}) == nil
	},
}

// suites is the suite table.
var suites = []Suite{{
	ID:    1,
	Name:  "hybrid",
	Signs: []SignPart{ed25519Part, mldsa65Part},
	KEM:   hpke.MLKEM768P256(),
	KDF:   hpke.HKDFSHA256(),
	// The ML-KEM-768 ciphertext, then the uncompressed P-256 point.
	EncSize:     1088 + 65,
	KEMSeedSize: 32,
	SealName:    "HPKE MLKEM768-P256, then AES-256-GCM",
	NATSKey:     algEd25519,
	// ML-KEM, the P-256 key agreement, HKDF, then AES-GCM.
	SealStandard: "FIPS 203, SP 800-56A, SP 800-56C, SP 800-38D",
	NATSStandard: stdEdDSA,
}}

// current is the suite of each key that the process makes: crypto.suite.
var current atomic.Pointer[Suite]

func init() {
	current.Store(&suites[0])
}

// SuiteByID is the suite of id, or an error that names the ID.
func SuiteByID(
	id byte,
) (*Suite, error) {
	for i := range suites {
		if suites[i].ID == id {
			return &suites[i], nil
		}
	}

	return nil, fmt.Errorf("unknown suite ID %d", id)
}

// SuiteByName is the suite that crypto.suite names.
func SuiteByName(
	name string,
) (*Suite, error) {
	for i := range suites {
		if suites[i].Name == name {
			return &suites[i], nil
		}
	}

	return nil, fmt.Errorf(
		"unknown suite %q, not one of %s",
		name,
		strings.Join(SuiteNames(), ", "),
	)
}

// SuiteNames is the name of each suite of the table.
func SuiteNames() []string {
	names := make([]string, 0, len(suites))
	for _, s := range suites {
		names = append(names, s.Name)
	}

	return names
}

// UseSuite makes the suite that name names the suite of each key that the
// process makes from now on. An empty name is DefaultSuite.
func UseSuite(
	name string,
) error {
	if name == "" {
		name = DefaultSuite
	}
	s, err := SuiteByName(name)
	if err != nil {
		return err
	}
	current.Store(s)

	return nil
}

// CurrentSuite is the suite of each key that the process makes.
func CurrentSuite() *Suite {
	return current.Load()
}

// SignName names the algorithms of a signing key of the suite.
func (s *Suite) SignName() string {
	names := make([]string, 0, len(s.Signs))
	for _, p := range s.Signs {
		names = append(names, p.Name)
	}

	return strings.Join(names, " and ")
}

// SignStandard names the standards of the algorithms of a signing key of
// the suite.
func (s *Suite) SignStandard() string {
	stds := make([]string, 0, len(s.Signs))
	for _, p := range s.Signs {
		stds = append(stds, p.Standard)
	}

	return strings.Join(stds, ", ")
}

// seedSize is the size of the seeds of a private signing key of the suite.
func (s *Suite) seedSize() int {
	n := 0
	for _, p := range s.Signs {
		n += p.SeedSize
	}

	return n
}

// PublicKeySize is the size of a public signing key of the suite, with its
// ID.
func (s *Suite) PublicKeySize() int {
	n := 1
	for _, p := range s.Signs {
		n += p.PublicSize
	}

	return n
}

// SignatureSize is the size of a signature of the suite, with its ID.
func (s *Suite) SignatureSize() int {
	n := 1
	for _, p := range s.Signs {
		n += p.SignatureSize
	}

	return n
}

// PublicKey is a public signing key: the suite ID, then the public key of
// each part of the suite.
type PublicKey []byte

// PrivateKey is a private signing key, as its file has it: the suite ID,
// then the seed of each part of the suite.
type PrivateKey []byte

// GenerateKey makes a signing key in the suite of the process.
func GenerateKey() (PublicKey, PrivateKey, error) {
	return CurrentSuite().GenerateKey()
}

// GenerateKey makes a signing key in s.
func (s *Suite) GenerateKey() (PublicKey, PrivateKey, error) {
	priv := make(PrivateKey, 1+s.seedSize())
	priv[0] = s.ID
	_, _ = rand.Read(priv[1:])
	pub, err := priv.Public()
	if err != nil {
		return nil, nil, err
	}

	return pub, priv, nil
}

// suiteOf is the suite of k, after a check of its size.
func (k PrivateKey) suiteOf() (*Suite, error) {
	if len(k) == 0 {
		return nil, errors.New("private key: empty")
	}
	s, err := SuiteByID(k[0])
	if err != nil {
		return nil, fmt.Errorf("private key: %w", err)
	}
	if len(k) != 1+s.seedSize() {
		return nil, fmt.Errorf(
			"private key: %d bytes, suite %s has %d",
			len(k),
			s.Name,
			1+s.seedSize(),
		)
	}

	return s, nil
}

// Public is the public key of k.
func (k PrivateKey) Public() (PublicKey, error) {
	s, err := k.suiteOf()
	if err != nil {
		return nil, err
	}
	pub := PublicKey{s.ID}
	seeds := k[1:]
	for _, p := range s.Signs {
		part, err := p.public(seeds[:p.SeedSize])
		if err != nil {
			return nil, fmt.Errorf("private key: %s: %w", p.Name, err)
		}
		pub = append(pub, part...)
		seeds = seeds[p.SeedSize:]
	}

	return pub, nil
}

// Sign is the signature of data by priv: the suite ID, then the signature of
// each part over the ID and data. A key that does not sign gives no
// signature, which each verifier refuses.
func Sign(
	priv PrivateKey,
	data []byte,
) []byte {
	sig, err := signWith(priv, data)
	if err != nil {
		return nil
	}

	return sig
}

// signWith is Sign, with the error.
func signWith(
	priv PrivateKey,
	data []byte,
) ([]byte, error) {
	s, err := priv.suiteOf()
	if err != nil {
		return nil, err
	}
	msg := append([]byte{s.ID}, data...)
	sig := []byte{s.ID}
	seeds := priv[1:]
	for _, p := range s.Signs {
		part, err := p.sign(seeds[:p.SeedSize], msg)
		if err != nil {
			return nil, fmt.Errorf("sign: %s: %w", p.Name, err)
		}
		sig = append(sig, part...)
		seeds = seeds[p.SeedSize:]
	}

	return sig, nil
}

// CheckPublicKey is an error when pub is not a public signing key of a suite
// of the table: an unknown ID, or a size that is not the size of its suite.
func CheckPublicKey(
	pub []byte,
) error {
	_, err := suiteOfPublic(pub)

	return err
}

// suiteOfPublic is the suite of pub, after a check of its size.
func suiteOfPublic(
	pub []byte,
) (*Suite, error) {
	if len(pub) == 0 {
		return nil, errors.New("public key: empty")
	}
	s, err := SuiteByID(pub[0])
	if err != nil {
		return nil, fmt.Errorf("public key: %w", err)
	}
	if len(pub) != s.PublicKeySize() {
		return nil, fmt.Errorf(
			"public key: %d bytes, suite %s has %d",
			len(pub),
			s.Name,
			s.PublicKeySize(),
		)
	}

	return s, nil
}

// CheckSignature is an error when sig is not a signature of a suite of the
// table: an unknown ID, or a size that is not the size of its suite.
func CheckSignature(
	sig []byte,
) error {
	if len(sig) == 0 {
		return errors.New("signature: empty")
	}
	s, err := SuiteByID(sig[0])
	if err != nil {
		return fmt.Errorf("signature: %w", err)
	}
	if len(sig) != s.SignatureSize() {
		return fmt.Errorf(
			"signature: %d bytes, suite %s has %d",
			len(sig),
			s.Name,
			s.SignatureSize(),
		)
	}

	return nil
}

// Verify is nil when sig is a signature of data by the private key of pub,
// and an error that says why it is not: the ID of the key or of the
// signature is not in the table, the two IDs differ, or a part does not
// verify. A verifier needs each part.
func Verify(
	pub PublicKey,
	data []byte,
	sig []byte,
) error {
	s, err := suiteOfPublic(pub)
	if err != nil {
		return err
	}
	if err := CheckSignature(sig); err != nil {
		return err
	}
	if sig[0] != s.ID {
		return fmt.Errorf("signature: suite ID %d is not suite ID %d of the key", sig[0], s.ID)
	}
	msg := append([]byte{s.ID}, data...)
	keys, sigs := pub[1:], sig[1:]
	for _, p := range s.Signs {
		if !p.verify(keys[:p.PublicSize], msg, sigs[:p.SignatureSize]) {
			return fmt.Errorf("signature: the %s part does not verify", p.Name)
		}
		keys, sigs = keys[p.PublicSize:], sigs[p.SignatureSize:]
	}

	return nil
}

// Verified reports whether Verify finds sig a signature of data by pub.
func Verified(
	pub PublicKey,
	data []byte,
	sig []byte,
) bool {
	return Verify(pub, data, sig) == nil
}

// SealAEAD is AES-256-GCM with key, which makes a random 12-byte nonce for
// each Seal and puts it in front of the ciphertext: the form of GCM that FIPS
// 140-3 only mode approves for a caller. It encrypts a job key and each
// sealed value.
func (s *Suite) SealAEAD(
	key []byte,
) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	return cipher.NewGCMWithRandomNonce(block)
}

// SealKeySize is the size of a job key and of the key that encrypts it.
func (s *Suite) SealKeySize() int {
	return 32
}

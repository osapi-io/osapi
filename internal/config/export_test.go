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

package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"io"
	"os"
	"reflect"

	"github.com/go-playground/validator/v10"
)

// SetRegisterValidatorsFn overrides the registerValidatorsFn variable for testing.
func SetRegisterValidatorsFn(
	fn func(*validator.Validate) error,
) {
	registerValidatorsFn = fn
}

// ResetRegisterValidatorsFn restores the registerValidatorsFn variable to its default.
func ResetRegisterValidatorsFn() {
	registerValidatorsFn = registerValidators
}

// KeysOf walks t the way Keys walks Config, for testing fields Config does
// not have.
func KeysOf(
	t reflect.Type,
) []Key {
	return walk(t, "", reflect.Value{})
}

// ExportSharedObjectStoreBucket runs the shared-bucket check on infos.
func ExportSharedObjectStoreBucket(
	infos []ObjectStoreBucketInfo,
) error {
	keys, buckets := make([]string, 0, len(infos)), make([]string, 0, len(infos))
	for _, b := range infos {
		keys, buckets = append(keys, b.Key), append(buckets, b.Bucket)
	}

	return sharedName(keys, buckets)
}

// KeyOf exposes keyOf for testing.
var KeyOf = keyOf

// ValueProblems exposes valueProblems for testing.
var ValueProblems = valueProblems

// SetRandRead replaces how the signing key's random bytes are read.
func SetRandRead(
	fn func([]byte) (int, error),
) {
	randRead = fn
}

// SetSystemCertPoolFn overrides the systemCertPoolFn variable for testing.
func SetSystemCertPoolFn(
	fn func() (*x509.CertPool, error),
) {
	systemCertPoolFn = fn
}

// ResetSystemCertPoolFn restores the systemCertPoolFn variable to its default.
func ResetSystemCertPoolFn() {
	systemCertPoolFn = x509.SystemCertPool
}

// SetSigningKeyFSFn replaces the os calls that read and write the signing
// key. A nil func keeps the real call.
func SetSigningKeyFSFn(
	read func(string) ([]byte, error),
	write func(string, []byte, os.FileMode) error,
	ln func(string, string) error,
) {
	if read != nil {
		readFile = read
	}
	if write != nil {
		writeFile = write
	}
	if ln != nil {
		link = ln
	}
}

// ResetSigningKeyFSFn restores the os calls that read and write the signing
// key.
func ResetSigningKeyFSFn() {
	readFile, writeFile, chmod, link = os.ReadFile, os.WriteFile, os.Chmod, os.Link
}

// SetSelfSignedFns replaces how a self-signed certificate and its key are
// made; a nil func keeps the real one.
func SetSelfSignedFns(
	key func(elliptic.Curve, io.Reader) (*ecdsa.PrivateKey, error),
	cert func(io.Reader, *x509.Certificate, *x509.Certificate, any, any) ([]byte, error),
	pkcs8 func(any) ([]byte, error),
) {
	if key != nil {
		generateKey = key
	}
	if cert != nil {
		createCertificate = cert
	}
	if pkcs8 != nil {
		marshalPKCS8 = pkcs8
	}
}

// ResetSelfSignedFns puts back what SetSelfSignedFns replaced.
func ResetSelfSignedFns() {
	generateKey, createCertificate, marshalPKCS8 = origGenerateKey, origCreateCertificate, origMarshalPKCS8
}

// CountKeys counts each call of Keys until ResetKeys.
func CountKeys(
	n *int,
) {
	keysFn = func() []Key {
		*n++

		return Keys()
	}
}

// ResetKeys restores Keys and forgets the defaults that a load read.
func ResetKeys() {
	keysFn = Keys
	defaults.Lock()
	defaults.byKey = nil
	defaults.Unlock()
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origGenerateKey       = generateKey
	origCreateCertificate = createCertificate
	origMarshalPKCS8      = marshalPKCS8
)

// Untyped is k with no Go type, for a test that compares a key with a key
// that it writes out.
func Untyped(
	k Key,
) Key {
	k.goType = nil

	return k
}

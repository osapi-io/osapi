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

package seal

import (
	"crypto/cipher"
	"crypto/hpke"

	"github.com/osapi-io/osapi/internal/pki"
)

// SetNewSender replaces hpke.NewSender.
func SetNewSender(
	fn func(hpke.PublicKey, hpke.KDF, hpke.AEAD, []byte) ([]byte, *hpke.Sender, error),
) {
	newSender = fn
}

// ResetNewSender restores hpke.NewSender.
func ResetNewSender() {
	newSender = hpke.NewSender
}

// SetSealAEAD replaces SealAEAD of a suite.
func SetSealAEAD(
	fn func(*pki.Suite, []byte) (cipher.AEAD, error),
) {
	sealAEAD = fn
}

// ResetSealAEAD restores SealAEAD of a suite.
func ResetSealAEAD() {
	sealAEAD = (*pki.Suite).SealAEAD
}

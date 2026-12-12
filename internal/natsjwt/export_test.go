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

package natsjwt

import "github.com/nats-io/nkeys"

// SetCreateUser swaps how a user nkey is made.
func SetCreateUser(
	fn func() (nkeys.KeyPair, error),
) {
	createUser = fn
}

// ResetCreateUser puts back what SetCreateUser replaced.
func ResetCreateUser() {
	createUser = origCreateUser
}

// BrokenSigner is a signer whose key has no seed, so it cannot sign.
func BrokenSigner(
	account string,
) *Signer {
	//nolint:errcheck // a new account key does not fail
	kp, _ := nkeys.CreateAccount()
	//nolint:errcheck // a new key has its public key
	pub, _ := kp.PublicKey()
	//nolint:errcheck // a valid public key parses
	public, _ := nkeys.FromPublicKey(pub)

	return &Signer{key: public, account: account}
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origCreateUser = createUser
)

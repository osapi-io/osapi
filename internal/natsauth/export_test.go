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

package natsauth

import (
	"time"

	"github.com/nats-io/nkeys"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/natsjwt"
)

// SetFns swaps how a create reads random bytes, makes keys and mints
// credentials; a nil keeps the real one.
func SetFns(
	random func([]byte) (int, error),
	keys func(int) ([]nkeys.KeyPair, error),
	creds func(*natsjwt.Signer, string, bus.Permissions, time.Time) ([]byte, error),
) {
	if random != nil {
		randomRead = random
	}
	if keys != nil {
		newKeys = keys
	}
	if creds != nil {
		newCreds = creds
	}
}

// ResetFns puts back what SetFns replaced.
func ResetFns() {
	randomRead, newKeys, newCreds = origRandomRead, origNewKeys, origNewCreds
}

// SetKeyMakers swaps how the operator key and the account keys are made.
func SetKeyMakers(
	op func() (nkeys.KeyPair, error),
	acct func() (nkeys.KeyPair, error),
) {
	createOperator, createAccount = op, acct
}

// ResetKeyMakers puts back what SetKeyMakers replaced.
func ResetKeyMakers() {
	createOperator, createAccount = origCreateOperator, origCreateAccount
}

// SetCreateUser swaps how the nkey of a user is made.
func SetCreateUser(
	fn func() (nkeys.KeyPair, error),
) {
	createUser = fn
}

// ResetCreateUser puts back what SetCreateUser replaced.
func ResetCreateUser() {
	createUser = origCreateUser
}

// ExportSystemAccount is the system account that a resolver file names.
func ExportSystemAccount(
	resolver string,
) string {
	m := systemAccount.FindStringSubmatch(resolver)
	if m == nil {
		return ""
	}

	return m[1]
}

// RealNewCreds is how a create mints credentials, so a test can fail one
// call and keep the others.
func RealNewCreds() func(*natsjwt.Signer, string, bus.Permissions, time.Time) ([]byte, error) {
	return newCreds
}

// SetPermissionsOf swaps how a create reads the permissions of a role.
func SetPermissionsOf(
	fn func(bus.Role, string, config.NATS) (bus.Permissions, error),
) {
	permissionsOf = fn
}

// ResetPermissionsOf puts back what SetPermissionsOf replaced.
func ResetPermissionsOf() {
	permissionsOf = origPermissionsOf
}

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origRandomRead     = randomRead
	origNewKeys        = newKeys
	origNewCreds       = newCreds
	origCreateOperator = createOperator
	origCreateAccount  = createAccount
	origCreateUser     = createUser
	origPermissionsOf  = permissionsOf
)

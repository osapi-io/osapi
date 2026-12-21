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

package audit

import (
	"encoding/json"
	"os/user"
)

// SetMarshalJSON overrides the marshalJSON variable for testing.
func SetMarshalJSON(
	fn func(interface{}) ([]byte, error),
) {
	marshalJSON = fn
}

// ResetMarshalJSON restores the marshalJSON variable to its default.
func ResetMarshalJSON() {
	marshalJSON = json.Marshal
}

// SetLookupEnv swaps how a variable of the environment is read.
func SetLookupEnv(
	fn func(key string) (string, bool),
) {
	lookupEnv = fn
}

// ResetLookupEnv puts back what SetLookupEnv replaced.
func ResetLookupEnv() {
	lookupEnv = origLookupEnv
}

// SetCurrentUser swaps how the user of the operating system is read.
func SetCurrentUser(
	fn func() (*user.User, error),
) {
	currentUser = fn
}

// ResetCurrentUser puts back what SetCurrentUser replaced.
func ResetCurrentUser() {
	currentUser = origCurrentUser
}

// ReadPage is readPage, for tests that read more than one page.
const ReadPage = readPage

// ReadRetries is readRetries, for tests of a read that got no responders.
const ReadRetries = readRetries

// The values that the setters replace, as the package has them, which
// each reset puts back.
var (
	origCurrentUser = currentUser
	origLookupEnv   = lookupEnv
)

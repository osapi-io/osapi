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

package vault

import "github.com/osapi-io/osapi/internal/dsl"

func init() {
	dsl.Register(dsl.DSL{
		Name:    "vault",
		Command: []string{"dsl", "vault"},
		Skill:   "build-a-vault",
		Page:    "vault.md",
		Without: map[string]string{
			dsl.CommandMethod: "a vault type has no methods of its own; each type has the five " +
				"of the Vault interface",
			dsl.CommandCreate: "osapi extension create --kind vault writes a vault type in a module",
			dsl.CommandOpenAPI: "a vault type serves no route; the secret group serves the keys " +
				"of each vault",
		},
	})
}

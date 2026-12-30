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

package vaultdsl

import "github.com/osapi-io/osapi/internal/secret/vault"

// sampleDoes is what the nats type is.
const sampleDoes = "Each value encrypted with AES-256-GCM under the vault key, in the KV bucket of nats.secrets"

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them.
var (
	sampleList = ListOutput{Items: []Summary{
		{
			Name:   "acme.store",
			Does:   "Each secret as one file of mode 0600 in the directory of its config block.",
			Source: "acme example.com/acme/osapi-store@v0.1.0",
		},
		{Name: "nats", Does: sampleDoes},
	}}

	sampleGet = GetOutput{Name: "nats", Does: sampleDoes, Keys: []Key{}}

	// sampleSpec is the first part of the spec that spec get prints.
	sampleSpec = SpecOutput{Kinds: vault.DSL.Sections()[:1]}

	sampleValidate = ValidateOutput{Types: 1, Valid: true}
)

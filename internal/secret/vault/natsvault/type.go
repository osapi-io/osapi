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

package natsvault

import (
	"context"
	"errors"

	"github.com/osapi-io/osapi/pkg/sdk/extension/vault"
)

// TypeName is the name of the type, as the type of a vault names it.
const TypeName = "nats"

// Type is the nats type of vault, written on the kit of a vault type as the
// type of an extension is.
var Type = vault.Register(vault.Define(
	TypeName,
	"Each value encrypted with AES-256-GCM under the vault key, in the KV bucket of nats.secrets",
	nil,
	open,
))

// open opens a nats vault in the store of osapi, which the kit gives a
// built-in type.
func open(
	ctx context.Context,
	_ Config,
	env vault.Env,
) (vault.Vault, error) {
	if env.Store == nil {
		return nil, errors.New("a nats vault needs the store of osapi")
	}

	return Open(ctx, env.Store.NATS, env.Store.Bucket, env.Name, env.Store.Sealer)
}

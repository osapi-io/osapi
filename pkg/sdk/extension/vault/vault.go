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

// Package vault is the kit of a vault type: a backend that keeps the
// secrets of the fleet, such as HashiCorp Vault, a cloud secrets manager or
// 1Password. The controller resolves a secret://<vault>/<key> reference
// through the vault that it names. A vault of controller.secrets.vaults
// names its type and has the config block of the type. osapi gives each
// vault the limits of use, the audit entries, a span for each operation and
// the health condition: a type only reads and writes its keys.
//
// The built-in type nats is written with this package:
//
//	var Type = vault.Register(vault.Define(
//		"acme.store", "Each secret in the store of Acme.",
//		check, // func(cfg Config) error, or nil
//		open,  // func(ctx context.Context, cfg Config, env vault.Env) (vault.Vault, error)
//	))
//
// Config is the struct of the config block. Each field has a mapstructure
// name, a doc tag and its validate rules, which osapi config validate and
// osapi cluster validate check. The name of a built-in type has no dot. The
// name of the type of an extension is <vendor>.<name>.
package vault

import (
	"context"
	"strings"

	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrNotFound is the error of a key that the vault does not have: Get, Meta
// and Delete of such a key return it.
var ErrNotFound = vault.ErrNotFound

// Meta is what a vault tells about a key, without its value.
type Meta = types.SecretMeta

// Vault is one open vault: a store of secrets, by key. A key is 1 to 128
// letters, digits, - or _, which osapi checks before it calls the vault.
type Vault interface {
	// Get is the value of key and its metadata. A key that is not there is
	// ErrNotFound.
	Get(ctx context.Context, key string) ([]byte, Meta, error)
	// Meta is the metadata of key, without its value. A key that is not
	// there is ErrNotFound. osapi reads a key that is not there to see that
	// the backend answers.
	Meta(ctx context.Context, key string) (Meta, error)
	// Put writes value as the next version of key. Actor(ctx) is who
	// changed it.
	Put(ctx context.Context, key string, value []byte) (Meta, error)
	// Delete deletes key. A key that is not there is ErrNotFound.
	Delete(ctx context.Context, key string) error
	// List is the metadata of each key, sorted by key. It has no value.
	List(ctx context.Context) ([]Meta, error)
}

// Env is what osapi gives a type when it opens a vault.
type Env struct {
	// Name is the name of the vault in controller.secrets.vaults, such as
	// prod.
	Name string
	// Store is the store of osapi on the bus. osapi gives it only to a
	// built-in type, whose name has no dot. A type of an extension gets nil:
	// it keeps each secret in its own backend, and reads only its own config
	// block.
	Store *Store
}

// Store is the store of osapi on the bus, where the built-in type nats
// keeps its values.
type Store struct {
	// NATS is the connection of the controller.
	NATS *natsclient.Client
	// Bucket is the KV bucket of nats.secrets, with the namespace, such as
	// osapi-secrets. Empty when the config names none.
	Bucket string
	// Sealer seals and opens a value under the key of a vault, which the
	// signer of the controller holds.
	Sealer Sealer
}

// Sealer seals and opens the values of a vault under the key of the vault,
// which never leaves the signer.
type Sealer interface {
	// Seal encrypts value under the current key of the vault, with aad as
	// its additional data, and gives the ID of the key.
	Seal(ctx context.Context, vault string, value []byte, aad []byte) (string, []byte, error)
	// Open decrypts data, which the key keyID of the vault encrypted with
	// aad as its additional data.
	Open(
		ctx context.Context,
		vault string,
		keyID string,
		data []byte,
		aad []byte,
	) ([]byte, error)
}

// Actor is who asked for the change of ctx, such as the subject of a
// token, or "" when osapi does not know. A type keeps it as the By of the
// key.
func Actor(
	ctx context.Context,
) string {
	return vault.Actor(ctx)
}

// Type is a defined vault type. Define makes one, and Register adds it to
// osapi.
type Type struct {
	t vault.Type
}

// Name is the name of the type, such as nats.
func (t *Type) Name() string {
	return t.t.Name
}

// Define makes a vault type with its name, a sentence that names its
// backend, check and open. The approval of an extension shows the
// sentence. check, when it is not nil, gives each problem of a config block
// that its struct rules cannot give, joined with errors.Join. open makes
// one vault from its config block. It does not wait for the backend: a
// backend that does not answer is a condition of the controller.
func Define[C any](
	name string,
	does string,
	check func(cfg C) error,
	open func(ctx context.Context, cfg C, env Env) (Vault, error),
) *Type {
	var build func(context.Context, vault.Env, vault.Spec, C) (vault.Vault, error)
	if open != nil {
		build = func(ctx context.Context, in vault.Env, spec vault.Spec, cfg C) (vault.Vault, error) {
			env := Env{Name: spec.Name}
			if !strings.Contains(name, ".") {
				env.Store = &Store{NATS: in.NATS, Bucket: in.Bucket, Sealer: in.Sealer}
			}
			v, err := open(ctx, cfg, env)
			if err != nil {
				return nil, err
			}

			return named{Vault: v, name: spec.Name}, nil
		}
	}

	return &Type{t: vault.Define(name, does, check, build)}
}

// Register adds t to osapi and returns it, so that a package defines and
// registers its type in one statement, in init:
//
//	var Type = vault.Register(vault.Define(...))
//
// A second type with the same name stops the start of osapi with an error
// that names the two packages.
func Register(
	t *Type,
) *Type {
	vault.RegisterBy(t.t, wiring.Caller())

	return t
}

// named is a vault of a type with the name of its vault, which the
// controller knows it by.
type named struct {
	Vault
	name string
}

// Name is the name of the vault.
func (n named) Name() string {
	return n.name
}

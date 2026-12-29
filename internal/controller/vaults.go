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

package controller

import (
	"context"
	"fmt"
	"log/slog"

	natsclient "github.com/osapi-io/nats-client/pkg/client"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/job"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
)

// vaultKeys makes the key of a vault when it has none, and gives the ID of
// its current key and whether it made it: the signer, which holds each key.
type vaultKeys interface {
	VaultKey(ctx context.Context, name string) (string, bool, error)
}

// signerKeys is the signer of the controller: the Sealer of each vault,
// and the maker of each vault key.
type signerKeys interface {
	vault.Sealer
	vaultKeys
}

// openVaults makes each vault of controller.secrets.vaults from its type.
// A vault that does not open, such as one with a type that osapi does not
// know or a key that the signer cannot make, stops the controller, because a
// secret that it cannot resolve would fail each request that uses it.
func openVaults(
	ctx context.Context,
	log *slog.Logger,
	conn *jobclient.Connection,
	cfg config.Config,
	keys signerKeys,
) (*vault.Set, error) {
	if err := makeVaultKeys(ctx, log, keys, cfg.Controller.Secrets.Vaults); err != nil {
		return nil, err
	}
	set, err := OpenVaults(ctx, conn.NATS, cfg, keys)
	if err != nil {
		return nil, err
	}
	for _, name := range set.Names() {
		spec, _ := set.Spec(name)
		log.Info("vault opened",
			slog.String("name", name),
			slog.String("type", spec.Type),
			slog.Any("targets", spec.Targets))
	}

	return set, nil
}

// OpenVaults opens each vault of the config of cfg, on nc, and seals and
// opens its values through sealer. A command that resolves a reference of
// its config opens the vaults as the controller does, with the key files
// in its place of sealer.
func OpenVaults(
	ctx context.Context,
	nc *natsclient.Client,
	cfg config.Config,
	sealer vault.Sealer,
) (*vault.Set, error) {
	var bucket string
	if cfg.NATS.Secrets.Bucket != "" {
		bucket = job.ApplyNamespaceToInfraName(
			cfg.Controller.NATS.Namespace,
			cfg.NATS.Secrets.Bucket,
		)
	}

	return vault.Open(ctx, vault.Env{NATS: nc, Bucket: bucket, Sealer: sealer},
		cfg.Controller.Secrets.Vaults)
}

// makeVaultKeys asks keys for the key of each vault of type nats, which it
// makes when it has none. It never replaces a key, because each value under
// the old key would then not decrypt.
func makeVaultKeys(
	ctx context.Context,
	log *slog.Logger,
	keys vaultKeys,
	specs []vault.Spec,
) error {
	for _, spec := range specs {
		if spec.Type != natsvault.TypeName {
			continue
		}
		id, created, err := keys.VaultKey(ctx, spec.Name)
		if err != nil {
			return fmt.Errorf("vault %q: make its key: %w", spec.Name, err)
		}
		if created {
			log.Info("vault key created",
				slog.String("name", spec.Name),
				slog.String("key_id", id))
		}
	}

	return nil
}

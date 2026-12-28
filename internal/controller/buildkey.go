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
	"time"

	"github.com/avfs/avfs/vfs/osfs"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/endpoints/build"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// buildKeys is the part of the job client that the start of the build key
// uses: the build keys of the fleet.
type buildKeys interface {
	ChangeBuildKeys(
		ctx context.Context,
		change func([]types.BuildKey) ([]types.BuildKey, error),
	) error
}

// startBuildKey loads the build key of the controller from its key
// directory, or makes it at the first start, and enters it in the build keys
// of the fleet. osapi install starts the controller, so the install of a
// controller makes its build key. Each key that it makes, also a later
// rotation, writes the audit entry key.create at once.
func startBuildKey(
	ctx context.Context,
	log *slog.Logger,
	cfg config.Config,
	jobs buildKeys,
	hostname string,
	auditLog audit.Writer,
) (*buildkey.Key, error) {
	p := Pending(cfg, log)
	made := func(
		ctx context.Context,
		name, path, action, target, summary string,
		write func(ctx context.Context) error,
	) error {
		err := p.Make(ctx, name, path, action, target, summary, write)
		p.Send(ctx, auditLog)

		return err
	}
	key, err := buildkey.Load(ctx, osfs.New(), cfg.Controller.PKI.KeyDir, pki.WithMaker(made))
	if err != nil {
		return nil, fmt.Errorf("load or make the build key: %w", err)
	}
	if err := jobs.ChangeBuildKeys(ctx, func(list []types.BuildKey) ([]types.BuildKey, error) {
		list, _ = buildkey.Enter(list, key.PublicKey(), hostname, time.Now())

		return list, nil
	}); err != nil {
		return nil, fmt.Errorf("enter the build key in the fleet: %w", err)
	}
	log.Info("build key loaded", slog.String("fingerprint", pki.FingerprintOf(key.PublicKey())))

	return key, nil
}

// buildDeps is what the build group uses: the build key of this
// controller, the job client, and the controller key, which endorses a
// build key. The host has the name that the controller's heartbeat writes.
func buildDeps(
	d handlerDeps,
) build.Deps {
	host, err := hostnameFn()
	if err != nil {
		host = unknownHost
	}

	return build.Deps{Key: d.buildKey, Jobs: d.jobs, Controller: d.controllerKey, Hostname: host}
}

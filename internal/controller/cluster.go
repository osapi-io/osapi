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
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	jobclient "github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
)

// openCluster makes the bucket of the Cluster spec, and is the store of the
// spec in it, or nil when cfg names no bucket.
func openCluster(
	ctx context.Context,
	conn *jobclient.Connection,
	namespace string,
	cfg config.NATSCluster,
) (*clusterspec.Store, error) {
	if cfg.Bucket == "" {
		return nil, nil
	}
	kv := bus.ClusterKV(namespace, cfg)
	if err := conn.NATS.KVCreateOrUpdate(ctx, kv); err != nil {
		return nil, fmt.Errorf("create the cluster KV bucket: %w", err)
	}

	return clusterspec.New(conn.NATS, kv.Bucket), nil
}

// executableFn is the path of this binary. Tests swap it.
var executableFn = os.Executable

// runningBuild is the binary of this controller, or none, with a warning,
// when it cannot be read.
func runningBuild(
	log *slog.Logger,
) cluster.Build {
	path, pathErr := executableFn()
	build, err := cluster.BuildOf(hostFS, path)
	if err := errors.Join(pathErr, err); err != nil {
		log.Warn(
			"the Cluster reconciler cannot tell whether the spec is older than this controller",
			slog.String("error", err.Error()),
		)
	}

	return build
}

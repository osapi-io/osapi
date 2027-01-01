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

// Package cluster is the Cluster reconciler. It makes each host of the
// Cluster spec run the components, the version and the enabled list that
// the spec gives it, with install update on the agent of the host. It takes
// osapi off a host with remove, with install delete.
package cluster

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The name of the reconciler, and the principal of what it does, which
// Reconciler.Principal gives too: Reconcile cannot read its own definition.
const (
	name      = "cluster"
	principal = "reconciler:" + name
)

// Reconciler is the Cluster reconciler's definition. Its key is the machine
// ID of a host of the spec. The registry is not a source: an agent writes
// it at each heartbeat. A change of the record of the rollout puts in the
// queue each host whose turn it can be.
var Reconciler = reconciler.Register(reconciler.Define(
	name,
	"Makes each host of the Cluster spec run the components, the version and the enabled list "+
		"that the spec gives it, in the batches of its rollout, and removes osapi from a host with remove.",
	Reconcile,
	reconciler.Kind("Cluster"),
	reconciler.Audits(
		"install.update", "install.delete", "install.migrate", "agent.delete",
		"cluster.rollout.start", "cluster.rollout.gate", "cluster.rollout.batch",
		"cluster.rollout.hold", "cluster.rollout.stop", "cluster.rollout.done",
		"cluster.cordon", "cluster.uncordon",
	),
	reconciler.WatchKeys(reconciler.BucketCluster, clusterspec.Key, Hosts),
	reconciler.WatchKeys(reconciler.BucketCluster, clusterspec.RolloutKey, Queue),
	reconciler.WatchKeys(reconciler.BucketEnrollment, admission.AcceptedKVPrefix+">", Accepted),
	reconciler.Resync(time.Hour),
	// A job holds a worker up to the job timeout.
	reconciler.Workers(4),
	reconciler.Allows(install.Behavior.Permission(types.VerbWrite)),
))

// Hosts maps the key of the spec to the machine ID of each host that its
// value names. A delete or a value that is not a spec names none.
func Hosts(
	_ string,
	value []byte,
) []string {
	var s clusterspec.Spec
	if json.Unmarshal(value, &s) != nil {
		return nil
	}
	ids := make([]string, 0, len(s.Hosts))
	for _, h := range s.Hosts {
		ids = append(ids, h.MachineID)
	}

	return ids
}

// Queue maps the key of the record of the rollout to each host whose turn
// it can be, from its value. A delete or a value that is not a record names
// none.
func Queue(
	_ string,
	value []byte,
) []string {
	var p clusterspec.Progress
	if json.Unmarshal(value, &p) != nil {
		return nil
	}

	return p.Queue()
}

// Accepted maps the key of an admission, accepted.<id>, to its machine ID.
func Accepted(
	key string,
	_ []byte,
) []string {
	return []string{strings.TrimPrefix(key, admission.AcceptedKVPrefix)}
}

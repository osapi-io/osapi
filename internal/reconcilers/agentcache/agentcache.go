// Copyright (c) 2027 John Dewey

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

// Package agentcache is the reconciler of the cache of the agent list of each
// controller: the list that the check of a target reads follows the
// registrations in the registry, which each agent writes.
package agentcache

import (
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// name is the name of the reconciler. Its principal in the audit log is
// reconciler:<name>.
const name = "agent-cache"

// registrationPrefix is the start of the key of the registration of an
// agent in the registry, before its machine ID.
const registrationPrefix = "agents."

// Reconciler is the agent-cache reconciler's definition. osapi dsl
// reconciler spec get lists every option. It runs in each controller,
// because each controller keeps its own list of the agents.
var Reconciler = reconciler.Register(reconciler.Define(
	name,
	"Drops the cached list of the agents of each controller when a registration has a hostname that the list does not have for its machine, or goes, so a job to a name that moved does not go to the machine that had the name.",
	Reconcile,
	reconciler.Kind("AgentListCache"),
	reconciler.Audits("agent.list.forget"),
	reconciler.Watch(reconciler.BucketRegistry, registrationPrefix+">"),
	reconciler.Each(),
))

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

package reconciler

import "github.com/osapi-io/osapi/internal/guide"

// The kinds of term in Spec, in the order that a reconciler is written.
const (
	KindDefinition = "definition"
	KindOption     = "option"
	KindHandler    = "handler"
	KindFix        = "fix"
	KindRun        = "run"
	KindCheck      = "check"
)

// Spec is every term of the reconciler DSL. osapi dsl reconciler spec get
// prints it, so an author, or an agent, learns the DSL from the binary. A
// test fails on an exported function of this package without a term.
var Spec = guide.Spec{
	Kinds: []guide.Kind{
		{Kind: KindDefinition, Title: "Definition"},
		{Kind: KindOption, Title: "Options of Define"},
		{Kind: KindHandler, Title: "The handler of one key"},
		{Kind: KindFix, Title: "A fix on a host"},
		{Kind: KindRun, Title: "How the framework runs it"},
		{Kind: KindCheck, Title: "What holds a reconciler to its spec"},
	},
	Terms: []guide.Term{
		{
			Kind: KindDefinition,
			Name: "Register(Define[Deps](name, does, handler, options...))",
			Does: "Declares a reconciler: a loop of the controller that makes the observed state of osapi equal to a desired state. The name is the reconciler's, as `osapi client reconciler` names it. does is one sentence. The handler reconciles one key with the Deps of the reconciler.",
			When: "One time, in <name>.go under internal/reconcilers/<name>: var Reconciler = reconciler.Register(reconciler.Define(...)). Add its import to internal/reconcilers/all.",
		},
		{
			Kind: KindDefinition,
			Name: "Provide[Deps](def, func() Deps)",
			Does: "Gives the reconciler its Deps, such as the job client or a store. The controller calls it before the manager starts, and the manager refuses a reconciler with no Deps. A Deps of the wrong type is ErrDeps.",
			When: "In the controller, in internal/controller/reconcilers.go, for each reconciler.",
		},
		{
			Kind: KindOption,
			Name: "Kind(kind)",
			Does: "Names the thing that the reconciler owns, such as AgentHostname. `osapi client reconciler list` shows it.",
			When: "In each reconciler.",
		},
		{
			Kind: KindOption,
			Name: "Watch(bucket, pattern)",
			Does: "Puts each key of the bucket that matches the pattern in the queue: each one at the start, then each one that changes or goes away. The key in the queue is the key of the bucket. A watch that closes starts again. A key whose TTL ends leaves no delete marker: the reconcile that finds it in no watched bucket forgets it and removes its result, so the resync does not run it again. Buckets() lists the buckets: BucketRegistry, BucketEnrollment, BucketState, BucketJobs and BucketCluster.",
			When: "For a state in a bucket, such as the registration of each agent (agents.>).",
		},
		{
			Kind: KindOption,
			Name: "WatchKeys(bucket, pattern, keys)",
			Does: "Is Watch, but keys maps each key that changes, with its value or nil for a delete, to the keys that go in the queue in its place. A key that a put maps to is one that the resync runs. A delete takes no key from the resync, and the framework does not forget a key that a map gave: the handler returns Result{Forget: true} for a key that the desired state no longer names.",
			When: "For a key that is not the key of the bucket, such as each host that the Cluster spec names (the key spec) or the machine ID of an admission (accepted.<id>).",
		},
		{
			Kind: KindOption,
			Name: "Every(interval)",
			Does: "Puts the key Tick in the queue at the start and at each interval.",
			When: "For a state with no key of its own, such as a list that the reconciler reads in full.",
		},
		{
			Kind: KindOption,
			Name: "Resync(interval)",
			Does: "Puts each key that the sources saw in the queue again at the interval, so that a missed event does not stay missed. The default is ten minutes. Zero is no resync.",
			When: "When a state can change with no event in a bucket, such as a state on a host.",
		},
		{
			Kind: KindOption,
			Name: "Each()",
			Does: "Runs the reconciler in each controller. The default, leader, runs it only in the controller that holds its lease.",
			When: "For a cache that each controller keeps in memory, such as the keys of the agents. Not for a fix on a host: two controllers would run it two times.",
		},
		{
			Kind: KindOption,
			Name: "Workers(n)",
			Does: "Reconciles n keys at the same time. The default is one. A key never runs in two workers.",
			When: "When a reconcile waits for an agent, and the reconciler has many keys.",
		},
		{
			Kind: KindOption,
			Name: "Allows(permissions...)",
			Does: "The permissions of the reconciler's principal, reconciler:<name>. Fix refuses a behavior method whose permission is not here.",
			When: "In a reconciler that calls Fix: the permission of each behavior method that it runs, such as hostname:write.",
		},
		{
			Kind: KindHandler,
			Name: "func(ctx, Deps, Request) (Result, error)",
			Does: "Reconciles one key, Request.Key. It reads the desired state and the observed state again, and fixes the difference. It does not act on the content of an event: it reads the current state each time, so a lost event, a second event or a restart gives the same result.",
			When: "The third argument of Define.",
		},
		{
			Kind: KindHandler,
			Name: "Result{RequeueAfter: d}",
			Does: "Puts the key in the queue again after d. Result{} is done.",
			When: "For a state that changes at a known time, such as a deadline.",
		},
		{
			Kind: KindHandler,
			Name: "Result{Forget: true}",
			Does: "Drops the key: the framework forgets it and removes its result, so the resync does not run it again. A source that puts it in the queue again brings it back.",
			When: "For a key that the desired state no longer names, such as a host that left the Cluster spec, from a WatchKeys source.",
		},
		{
			Kind: KindHandler,
			Name: "Ended(err)",
			Does: "Ends the key: it does not run again with a backoff, and its result shows the error. It runs again when its source changes, or at the resync. Any other error runs the key again after a backoff, from one second to five minutes.",
			When: "For an error that a second run cannot fix, such as a desired state that is wrong.",
		},
		{
			Kind: KindHandler,
			Name: "Tick",
			Does: "The key that an Every source puts in the queue.",
			When: "In the handler of a reconciler with an Every source.",
		},
		{
			Kind: KindFix,
			Name: "Fix(ctx, request, behavior, method, target, input)",
			Does: "Runs a method of a behavior on a host, as the API does for a person. It refuses a method whose permission is not in Allows, validates the input with the behavior's validate tags, runs the job, and writes an audit entry with the principal reconciler:<name>. A refused input, a thing that is not found or not managed, and a host that skips the method are Ended. A failed host, a host that did not answer, and a job that could not be sent are an error, with a backoff. A pending change is ErrPending: the key runs again until the change is confirmed.",
			When: "For each change on a host. A fix must be safe to run two times: a holder of the lease that stalls can run for a short time beside the next holder.",
		},
		{
			Kind: KindRun,
			Name: "lease, status and control",
			Does: "The manager keeps each lease, status, result and control in the reconcile bucket, which only the controller role writes. The holder of a lease renews it each five seconds. Another controller takes it when it does not change for fifteen seconds of its own clock. A pause and a run are keys that each controller watches, so a pause holds after a restart. A reconciler in mode each has a status and results for each controller, under its host. A status that the NATS server stored more than fifteen seconds before the newest status is of a controller that stopped. List and get do not show that status or its results. The times are from the server, so the clocks of the controllers are not important.",
			When: "`osapi client reconciler list`, `get`, `pause`, `resume` and `run` read and change them.",
		},
		{
			Kind: KindCheck,
			Name: "osapi dsl reconciler validate",
			Does: "Checks each registered reconciler against Checks. A test of internal/reconcilers/all runs it, so `just test` fails on a reconciler that breaks a rule.",
			When: "After each change to a reconciler.",
		},
	},
}

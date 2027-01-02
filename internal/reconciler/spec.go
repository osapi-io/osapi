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
		guide.NotYet,
	},
	Terms: []guide.Term{
		{
			Kind: KindDefinition,
			Name: "Register(Define[Deps](name, does, handler, options...))",
			Does: "Declares a reconciler: a loop of osapi that makes the observed state of osapi equal to a desired state. The name is the reconciler's, as `osapi client reconciler` names it. does is one sentence. The handler reconciles one key with the Deps of the reconciler.",
			When: "One time, in <name>.go under internal/reconcilers/<name>: var Reconciler = reconciler.Register(reconciler.Define(...)). Add its import to internal/reconcilers/all.",
		},
		{
			Kind: KindDefinition,
			Name: "Provide[Deps](def, func() Deps)",
			Does: "Gives the reconciler its Deps, such as the job client or a store. The process of the reconciler calls it before the manager starts, and the manager refuses a reconciler with no Deps. A Deps of the wrong type is ErrDeps.",
			When: "For each reconciler, in the package of its process: internal/controller/reconcilers.go, internal/agent/loops.go or internal/bus/server/loops.go.",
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
			Does: "Puts each key of the bucket that matches the pattern in the queue: each one at the start, then each one that changes or goes away. The key in the queue is the key of the bucket. A watch that closes starts again. The result of a key ends with the key: a reconcile that ends with no error and finds the key in no watched bucket, after a delete or after its TTL, forgets it and removes its result, so the resync does not run it again. A read that fails keeps the key. A start also runs the key of each stored result, for a key that went while no process ran the reconciler. Buckets() lists the buckets: BucketRegistry, BucketEnrollment, BucketState, BucketJobs, BucketCluster and BucketReconcile.",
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
			Name: "Once()",
			Does: "Puts the key Tick in the queue one time, at the start. The handler asks for each later run with Result{RequeueAfter: d}.",
			When: "For an interval that can change while the process runs, such as the interval of the facts: Every is fixed in the definition. Use it with Resync(0).",
		},
		{
			Kind: KindOption,
			Name: "Resync(interval)",
			Does: "Puts each key that the sources saw in the queue again at the interval, so that a missed event does not stay missed. Zero is no resync. With no Resync, the interval is the reconcilers.resync key of the process, such as controller.reconcilers.resync.",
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
			Name: "InAgent()",
			Does: "Runs the reconciler in each agent. The default process is the controller. A reconciler of an agent has Each() and no Allows, because an agent holds no lease, runs no Fix and never uses the reconcile bucket. Its status is in the list loops of the registration of the agent.",
			When: "For a loop that keeps a state of an agent, such as its registration or its facts.",
		},
		{
			Kind: KindOption,
			Name: "InNATS()",
			Does: "Runs the reconciler in the NATS server, with the rules of InAgent.",
			When: "For a loop that keeps a state of the NATS server, such as the key of the controller that it trusts.",
		},
		{
			Kind: KindOption,
			Name: "Deadline(limit)",
			Does: "Ends the ctx of the handler after the limit. The run is then an error with the backoff, also when the handler does not return: from the deadline, the status has an error with the start of the run. The default is no deadline.",
			When: "In each reconciler that runs on a clock. A run that does not return stops its loop, because a tick only marks the key to run again. Work that outlives a run does not use the ctx of the handler.",
		},
		{
			Kind: KindOption,
			Name: "NoPause()",
			Does: "Refuses a pause: `osapi client reconciler pause` answers 400.",
			When: "For a loop that the process does not work without, such as a heartbeat or a request handler.",
		},
		{
			Kind: KindOption,
			Name: "Workers(n)",
			Does: "Reconciles n keys at the same time. A key never runs in two workers. With no Workers, n is the reconcilers.workers key of the process, such as controller.reconcilers.workers.",
			When: "When a reconcile waits for an agent, and the reconciler has many keys.",
		},
		{
			Kind: KindOption,
			Name: "Allows(permissions...)",
			Does: "The permissions of the reconciler's principal, reconciler:<name>. Fix refuses a behavior method whose permission is not here.",
			When: "In a reconciler that calls Fix: the permission of each behavior method that it runs, such as hostname:write.",
		},
		{
			Kind: KindOption,
			Name: "Audits(actions...)",
			Does: "Names the actions that the reconciles write to the audit log: each <behavior>.<method> that Fix runs, such as install.update, and each action that the deps write, such as agent.delete. Fix refuses an action that is not here. osapi dsl reconciler get shows them.",
			When: "In each reconciler that changes a state of osapi or of a host: a reconciler with Allows, and a reconciler whose deps write an entry. A reconciler declares Audits or NoAudit.",
		},
		{
			Kind: KindOption,
			Name: "NoAudit(reason)",
			Does: "Says why the reconciles write no audit entry. osapi dsl reconciler get shows the reason.",
			When: "In a reconciler that only reads or reports a state, such as a heartbeat, or that runs in an agent, whose host keeps no audit log.",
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
			Does: "Puts the key in the queue again after d. Result{} is done. With an error, the key runs again after the backoff, or after d when d is shorter.",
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
			Name: "Result{Note: text}",
			Does: "Shows text with the result of the key, in the note of the route, the command and the UI. A key with an error has it too.",
			When: "When the outcome does not tell a person what to do next, such as pending removal for a host that does not answer, and removed for a host whose line can go.",
		},
		{
			Kind: KindHandler,
			Name: "Result{Revision: n}",
			Does: "Shows the revision of the desired state that the handler read with the result of the key, in the route, the command and the UI. A key with an error has it too.",
			When: "When a writer of the desired state waits until each key is done at the revision that it wrote, as osapi cluster apply does.",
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
			Does: "The key that an Every or a Once source puts in the queue. Every puts it there also while the key waits for its backoff, so a failure does not make the next run late.",
			When: "In the handler of a reconciler with an Every or a Once source.",
		},
		{
			Kind: KindHandler,
			Name: "RunStep(ctx, Step, Request)",
			Does: "Is the handler of a reconciler whose Deps is a Step, a func(ctx) error of its process. It runs the step one time.",
			When: "For a loop with the key Tick whose work is in the package of its process, such as the write of a registration, or the Check of a Subscription.",
		},
		{
			Kind: KindHandler,
			Name: "Keep(subscribe, refusal)",
			Does: "Is the Subscription of a request handler. Its Check is a Step: it subscribes when there is no subscription, when it stopped, and when NATS refused its subject, and it gives the reason as an error. NATS refuses a subject after the subscribe returned, so refusal is the Refusal of the nats-client that subscribe uses. A request does not go through the queue: NATS gives it to its handler at once, also while a reconcile runs.",
			When: "For a process that answers requests over NATS: one reconciler for each subject, with Every(10s), Each(), a Deadline of 10 seconds and NoPause(). The subscribe uses the ctx of the process: the ctx of the handler ends at its deadline, and it would end the subscription.",
		},
		{
			Kind: KindFix,
			Name: "Fix(ctx, request, behavior, method, target, input)",
			Does: "Runs a method of a behavior on a host, as the API does for a person. It refuses a method whose permission is not in Allows, and a method whose action <behavior>.<method> is not in Audits, validates the input with the behavior's validate tags, runs the job, and writes an audit entry with the principal reconciler:<name>. A refused input, a thing that is not found or not managed, and a host that skips the method are Ended. A failed host, a host that did not answer, and a job that could not be sent are an error, with a backoff. A pending change is ErrPending: the key runs again until the change is confirmed.",
			When: "For each change on a host. A fix must be safe to run two times: a holder of the lease that stalls can run for a short time beside the next holder.",
		},
		{
			Kind: KindRun,
			Name: "lease, status and control",
			Does: "The manager keeps each lease, status, result, timeline and control in the reconcile bucket, which only the controller role writes. The holder of a lease renews it each five seconds. Another controller takes it when it does not change for fifteen seconds of its own clock. A pause and a run are keys that each controller watches, so a pause holds after a restart. The timeline keeps the last 200 results of each reconciler, in a ring of slots, so it does not grow. A reconciler in mode each has a status, results and a timeline for each controller, under its host. A status that the NATS server stored more than fifteen seconds before the newest status is of a controller that stopped. List and get do not show that status or its results. The times are from the server, so the clocks of the controllers are not important.",
			When: "`osapi client reconciler list`, `get`, `pause`, `resume` and `run` read and change them.",
		},
		{
			Kind: KindRun,
			Name: "Manager.Wake(ctx, name)",
			Does: "Puts the key Tick of a reconciler of the same process in its queue, and returns when a run that started after the call ends, or when ctx ends.",
			When: "For a new value that does not wait for the interval, such as a new hostname that the registration of the agent must show.",
		},
		{
			Kind: KindRun,
			Name: "Manager.Stop(ctx)",
			Does: "Ends the ctx of each reconcile, and waits for the reconciles that run, at most five seconds.",
			When: "First when a process stops: before it deletes its registration, so that no late heartbeat writes it again, and before it closes its connection to NATS.",
		},
		{
			Kind: KindCheck,
			Name: "osapi dsl reconciler validate",
			Does: "Checks each registered reconciler against Checks. A test of internal/reconcilers/all runs it, so `just test` fails on a reconciler that breaks a rule.",
			When: "After each change to a reconciler.",
		},
		{
			Kind: guide.KindNotYet,
			Name: "Deps of an extension",
			Does: "A reconciler of an extension that takes deps, or that runs in an agent or in the NATS server. The controller gives deps only to the built-in reconcilers, and an agent and a NATS server run only their built-in reconcilers. A reconciler of an extension runs in the controller, with a Deps that has no field.",
			When: guide.StopWhen,
		},
	},
}

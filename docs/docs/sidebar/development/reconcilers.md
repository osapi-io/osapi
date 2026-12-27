---
sidebar_position: 7.3
---

# Building a reconciler

A reconciler is a background loop of osapi. It makes the observed state of osapi
equal to a desired state, such as the record of each agent's hostname. It runs
in the controller, in each agent or in the NATS server, not in a request. A
change on a host is a [behavior](behaviors.md), and a reconciler of the
controller calls it with `reconciler.Fix`.

A reconciler is one directory, `internal/reconcilers/<name>/`, and one import in
`internal/reconcilers/all`. A reconciler is written on
`pkg/sdk/extension/reconciler`, the reconciler package of the extension kit,
which forwards to the DSL in `internal/reconciler`. The definition gives its
name, what it owns, its process, its sources, its mode and its handler. The
framework gives the queue, the backoff, the deadline, the lease, the status and
the pause. `internal/reconcilers/hostname` is a complete reconciler.

A reconciler of an extension is a package of its module, on the same kit
([Build in osapi, or in an extension](development.md#build-in-osapi-or-in-an-extension)).
It registers in `init`, as a built-in does, and `osapi dsl reconciler list`,
`get` and `validate` show it in the binary that `osapi xbuild` builds. It runs
in the controller, with a `Deps` that has no field.

## Steps

1. Write the layout: `go run . dsl reconciler create --name <name>`.
2. Read the [Reconciler DSL](dsl/reconciler.md) reference, or
   `go run . dsl reconciler spec get`. It lists each part of the DSL, what it
   does and when to use it.
3. Change the definition, the `Deps` and the handler. When `Deps` has a field,
   give it with `reconciler.Provide` in `internal/controller/reconcilers.go`.
4. Run `go run . dsl reconciler validate`. Each problem ends with its fix, and
   `--help` lists each rule.
5. Run the tests of the reconciler and of `internal/reconcilers/all`.

## The process

The default process is the controller. `InAgent()` runs the reconciler in each
agent, and `InNATS()` in the NATS server. Such a reconciler has `Each()` and no
`Allows`, because only the controller holds a lease and runs a fix. It never
reads or writes the bucket `reconcile`. It keeps its status in memory, and
`Manager.Loops` gives it to the registration of its process.

A reconciler that runs on a clock has a `Deadline`. The ctx of the handler ends
at the deadline, and the run is an error. When the handler ignores its ctx and
does not return, the status has an error with the start of the run. Work that
must outlive a run does not use the ctx of the handler.

A process that stops calls `Manager.Stop` first. It ends the ctx of each
handler, and waits up to 5 seconds for the handlers that run. `Manager.Wake`
runs a reconciler of the same process now, for a new value that does not wait
for the interval.

## The handler

The handler reconciles one key. It reads the desired state and the observed
state, and fixes the difference. Its result tells the framework what to do next:

| The handler returns       | The framework                                      |
| ------------------------- | -------------------------------------------------- |
| `Result{}`, nil           | Forgets the key until it changes or the resync     |
| `Result{RequeueAfter: d}` | Runs the key again after `d`                       |
| `Result{Forget: true}`    | Forgets the key and removes its result             |
| `Result{Note: text}`      | Shows `text` with the result of the key            |
| an error                  | Runs the key again after a backoff of 1 s to 5 min |
| `reconciler.Ended(err)`   | Runs the key again only when the key changes       |

A handler must be safe to run again with the same key. The resync runs each key
again, and a key can change while the handler runs.

The result of a key ends with the key. The handler runs for a key that a delete
or a TTL removed, as for each other key. When the reconcile ends with no error
and the key is in no watched bucket, the framework forgets the key and removes
its result. Thus the resync does not run the key again. A read that fails keeps
the key. A run that the handler asks for after that also reads the key, and
writes no result while the key is gone. The start of a reconciler also runs the
key of each stored result, for a key that went while no process ran it. A person
can run a key that no bucket can hold, such as a key with a space. Its reconcile
can fail, but it has no result and does not run again.

The controller also keeps the timeline of each reconciler that it runs: its last
200 results, of each key, in the reconcile bucket. The timeline is a ring of
slots, `timeline.<name>.<slot>`, so it does not grow, and a result that a key
loses stays in it. A reconciler in mode `each` has a ring in each controller,
`timeline.<name>.<host>.<slot>`. A loop of an agent or of NATS keeps no
timeline: its timeline is the last result on each host.
`osapi client reconciler timeline list` reads it, newest first, a page at a
time, and `--key` and `--outcome` filter it. The pause, the resume and the run
of a person are in the audit log, not in the timeline.

A watch with `WatchKeys` maps each key that changes to other keys, such as the
key `spec` of the Cluster spec to the machine ID of each host that the spec
names. Such a key is not a key of a bucket. Thus the framework never forgets it:
the handler decides, and returns `Result{Forget: true}` for a key that the
desired state no longer names. `internal/reconcilers/cluster` uses it.

The framework runs each reconcile in a root span, `reconciler.reconcile`, with
the name of the reconciler, its process and the key as attributes. An error of
the handler marks the span failed. Thus the ctx of the handler has a span: start
the span of an operation with `opspan.Start`, not `opspan.Root`. When the
handler returns, the span also has the result: `osapi.reconciler.outcome`
(`done`, `requeue`, `error` or `ended`), `osapi.reconciler.revision`, the
revision of the desired state that the handler read, and
`osapi.reconciler.retries`.

`osapi client reconciler list|get|timeline list|pause|resume|run` shows and
changes the reconcilers that a controller runs. The `build-a-reconciler`
[skill](skills.md) gives the same steps to an agent.

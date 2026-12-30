---
name: build-a-reconciler
description: Build or change an osapi reconciler, the typed definition under internal/reconcilers/<name>/ of a loop of the controller, of an agent or of the NATS server that makes the observed state of osapi equal to a desired state, such as the record of each agent's hostname. Use when asked to add a reconciler, to move a background loop to the reconciler framework, to make something converge or heal by itself, or when osapi dsl reconciler validate or the tests of internal/reconcilers fail. Not for a change on a host, which the build-a-behavior skill covers, and not for an API route, which the build-an-endpoint skill covers.
---

# Build a reconciler

A reconciler is a loop of the controller, of an agent or of the NATS server. It
reads a desired state and an observed state for one key, and fixes the
difference. The framework in `internal/reconciler` gives the queue, the dedupe,
the backoff, the deadline, the resync, the lease, the status, and the pause and
the run of `osapi client reconciler`. A reconciler is one directory,
`internal/reconcilers/<name>/`, plus one import in `internal/reconcilers/all`.
It imports `pkg/sdk/extension/reconciler`, the reconciler package of the
extension kit.

This skill gives a procedure and decisions. It is not a catalog. The binary
tells about the DSL:

- `dsl reconciler spec get` tells each part of the DSL and when to use it.
- `dsl reconciler validate --help` tells each rule, with its fix.
- `dsl reconciler list` and `dsl reconciler get` tell what each reconciler has.

Ask these tools. Do not use your memory. If a tool and this skill do not agree,
the tool is correct.

The design is `components/osapi/reconcilers.md` in osapi-io/specs. Read it
first.

## Reconciler, endpoint or behavior

| The work                                                | It is                                   |
| ------------------------------------------------------- | --------------------------------------- |
| Makes a state converge with no request, again and again | A reconciler                            |
| Answers a request on the controller                     | An endpoint: use build-an-endpoint      |
| Changes or reads one host                               | A behavior: use build-a-behavior        |
| Orders several steps over hosts once                    | Neither: an osapi-orchestrator workflow |

## Procedure

1. Run `go run . dsl reconciler create --name <name> --description "<does>"`.
2. Pick the process. The default is the controller. `InAgent()` and `InNATS()`
   are for a state that the agent or the NATS server keeps about itself. Such a
   loop has `Each()` and no `Allows`.
3. Pick the sources. `Watch` a bucket when the state is in one: a change of a
   key puts the key in the queue. `Every` reads the state on a clock, with the
   key `reconciler.Tick`. `Once` is for an interval that the config can change:
   the handler returns `RequeueAfter`. Each reconciler also has a resync, and
   `Resync(0)` turns it off. A loop on a clock has a `Deadline`: 10 seconds when
   it runs each 10 seconds or more often, else one minute.
4. Pick the mode. The default `leader` runs it in one controller, which holds
   its lease. `Each()` runs it in each controller, for state that each
   controller keeps.
5. Write the handler. It must be safe to run again with the same key. Return
   `reconciler.Ended(err)` for an error that a retry cannot fix, so that the key
   waits until it changes.
6. A fix on a host is `reconciler.Fix` with the behavior and the method. The
   reconciler must `Allows` the permission of the method, and name its action,
   `<behavior>.<method>` such as `install.update`, in `Audits`. Fix checks the
   input, writes the audit entry with the principal `reconciler:<name>`, and
   runs the job. Name in `Audits` each action that the deps write too, such as
   `agent.delete`. A reconciler that writes no entry says why with
   `NoAudit(reason)`, such as a heartbeat that only reports a state. Validate
   refuses a reconciler with neither.
7. Give each dep as an interface in `Deps`, with a `mockgen` mock in `mocks/`.
   Give the deps with `reconciler.Provide` in the process that runs it:
   `internal/controller/reconcilers.go`, `internal/agent/loops.go` or
   `internal/bus/server/loops.go`.
8. Run `go run . dsl reconciler validate`, the tests of the package, and the
   tests of `internal/reconcilers/all`.

## Decisions

- **A part of a process that is not a reconciler.** Each background loop is a
  reconciler, also a heartbeat. A part that keeps no state is not a loop, such
  as the consumer of the jobs, the timer of a job that runs, or an HTTP server.
- **A handler of requests over NATS.** NATS gives each request to the handler at
  once, so a request never goes through the queue. The reconciler keeps only the
  subscription: the `Check` of a `reconciler.Keep` with `reconciler.RunStep`,
  each 10 seconds. It subscribes again when the subscription stopped, or when
  NATS refused the subject. Subscribe with the ctx of the process, not of the
  handler. `internal/reconcilers/joinrequests` is an example.
- **A loop that a person cannot stop.** A heartbeat and a loop that the process
  does not work without have `NoPause()`.
- **A part that the DSL does not have.** Stop and say so. A change to the
  framework is a platform change, and a person decides it.

---
name: build-a-reconciler
description: Build or change an osapi reconciler, the typed definition under internal/reconcilers/<name>/ of a loop of the controller that makes the observed state of osapi equal to a desired state, such as the record of each agent's hostname. Use when asked to add a reconciler, to move a loop of the controller to the reconciler framework, to make something converge or heal by itself, or when osapi dsl reconciler validate or the tests of internal/reconcilers fail. Not for a change on a host, which the build-a-behavior skill covers, and not for an API route, which the build-an-endpoint skill covers.
---

# Build a reconciler

A reconciler is a loop of the controller. It reads a desired state and an
observed state for one key, and fixes the difference. The framework in
`internal/reconciler` gives the queue, the dedupe, the backoff, the resync, the
lease, the status, and the pause and the run of `osapi client reconciler`. A
reconciler is one directory, `internal/reconcilers/<name>/`, plus one import in
`internal/reconcilers/all`.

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
2. Pick the sources. `Watch` a bucket when the state is in one: a change of a
   key puts the key in the queue. `Every` reads the state on a clock, with the
   key `reconciler.Tick`. Each reconciler also has a resync.
3. Pick the mode. The default `leader` runs it in one controller, which holds
   its lease. `Each()` runs it in each controller, for state that each
   controller keeps.
4. Write the handler. It must be safe to run again with the same key. Return
   `reconciler.Ended(err)` for an error that a retry cannot fix, so that the key
   waits until it changes.
5. A fix on a host is `reconciler.Fix` with the behavior and the method. The
   reconciler must `Allows` the permission of the method. Fix checks the input,
   writes the audit entry with the principal `reconciler:<name>`, and runs the
   job.
6. Give each dep as an interface in `Deps`, with a `mockgen` mock in `mocks/`.
   Give the deps with `reconciler.Provide` in
   `internal/controller/reconcilers.go`.
7. Run `go run . dsl reconciler validate`, the tests of the package, and the
   tests of `internal/reconcilers/all`.

## Decisions

- **A loop that is not a reconciler.** A loop that answers no desired state,
  such as a heartbeat, stays as it is.
- **A part that the DSL does not have.** Stop and say so. A change to the
  framework is a platform change, and a person decides it.

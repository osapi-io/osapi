---
name: build-a-sink
description: Build or change an osapi sink type of the audit log, the typed definition under internal/sinks/ of a receiver that the controller pushes each audit entry to, such as a webhook, a syslog server or an OTLP log receiver. Use when asked to send the audit log to a new receiver, to add a key to the config block of a sink type, or when osapi dsl sink validate, osapi config validate on controller.audit.sinks or the tests of internal/sinks fail. Not for a sink type in a module outside osapi, which the osapi-extension skill covers, and not for the delivery, the retries or the status of a sink, which the runner in internal/sinks keeps for each type.
---

# Build a sink type

A sink type is a receiver of the audit log. A sink of `controller.audit.sinks`
names its type and has the config block of the type. osapi gives each sink a
durable consumer of the audit stream, the retries, the backlog, a reconciler,
the spans and the metrics. A type only opens a sender and sends a batch. A
built-in type is one file in `internal/sinks/`. It imports
`pkg/sdk/extension/sink`, the sink package of the extension kit, as the type of
an extension does.

This skill gives a procedure and decisions. It is not a catalog. The binary
tells about the DSL:

- `dsl sink spec get` tells each part of the DSL and when to use it.
- `dsl sink validate --help` tells each rule, with its fix.
- `dsl sink list` and `dsl sink get` tell what each type has.

Ask these tools. Do not use your memory. If a tool and this skill do not agree,
the tool is correct.

The design is `components/osapi/audit.md` in osapi-io/specs. Read it first.

## A new type, a Collector or an extension

| The receiver                                         | It is                                        |
| ---------------------------------------------------- | -------------------------------------------- |
| Takes OTLP logs, directly or through a Collector     | No new type: a sink of the type `otlp`       |
| Takes a webhook or syslog in the shape of a built-in | No new type: a sink of `webhook` or `syslog` |
| Has its own protocol, and many teams use it          | A built-in type: this skill                  |
| Has its own protocol, and only one team uses it      | An extension: use the osapi-extension skill  |

## Procedure

1. Write `internal/sinks/<name>.go` with
   `var <Name> = sink.Register(sink.Define(name, does, check, open))`. The name
   of a built-in type has no dot.
2. Write the config struct. Give each field a `mapstructure` name, a `doc` tag
   and its `validate` rules. A field that holds a secret holds its reference,
   `secret://<vault>/<key>`.
3. Write `check` only for a rule that no `validate` tag has, such as a rule
   across two keys. Join each problem with `errors.Join`.
4. Write `open`. It parses the block and returns the `Sender`. It does not
   connect. The `Destination` has no secret, no user and no query.
5. Write `Send`. Read each secret with `Env.Secret` in `Send`, for each batch.
   Return an error when the receiver did not take the batch. Put no secret in an
   error.
6. Write the test of the type: call `Check` with a block, and `Open`, then
   `Send` a batch to a fake receiver, and check what it got.
7. Run `go run . dsl sink validate`, `go run . dsl sink get --name <name>`, and
   the tests of `internal/sinks`.

## Decisions

- **A default for a key.** A sink is an item of a list, and an item has no flag
  that can give a default. Thus a key has no default. A key that the block does
  not set is the zero value of its field.
- **A retry in the type.** Do not retry in `Send`. An error makes the controller
  try the batch again, with a backoff, and the status shows the error.
- **A part that the DSL does not have.** Stop and say so. A type gets only its
  config block and `Env`. A change to the runner is a platform change, and a
  person decides it.

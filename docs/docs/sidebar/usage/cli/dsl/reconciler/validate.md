# Validate

Check every reconciler against the rules of a definition.

It prints each problem with its reconciler, rule and message, then the fix of
each rule, and exits 1 when a rule fails.

The rules:

- `name`: The name is lower case letters, digits and hyphens, and starts with a
  letter. The name of an extension's reconciler is &lt;vendor&gt;.&lt;name&gt;:
  a vendor of lower case letters and digits, a dot, and such a name. The vendor
  is not the name of a built-in reconciler. Fix: Rename the reconciler, such as
  hostname or stale-machine.
- `does`: Define has what the reconciler does, in one sentence. Fix: Give Define
  its second argument.
- `kind`: The reconciler names the thing that it owns with Kind. Fix: Add
  Kind("&lt;Thing&gt;"), such as Kind("AgentHostname").
- `handler`: Define has a handler that reconciles one key. Fix: Give Define its
  third argument, a func(ctx, Deps, Request) (Result, error).
- `source`: The reconciler has at least one source: a Watch, an Every or a Once.
  Fix: Add Watch(bucket, pattern) for a state in a bucket, or Every(interval)
  for a state with no key.
- `bucket`: A Watch names a bucket of Buckets(), and a pattern. Fix: Use a
  Bucket constant, such as BucketRegistry, and a pattern such as agents.&gt;.
- `every`: An Every has an interval of one second or more. Fix: Give Every a
  longer interval, such as time.Minute.
- `process`: The process is controller, agent or nats. A reconciler of an agent
  or of NATS has mode each and no Allows, because only the controller has the
  leases and runs a Fix. Fix: Leave the default, controller, or use InAgent() or
  InNATS() with Each(), and remove Allows.
- `mode`: The mode is leader or each. Fix: Leave the default, leader, or add
  Each().
- `workers`: Workers is one or more, or no Workers for the reconcilers.workers
  key of the process. Fix: Remove Workers for the key, or give it a count above
  zero.
- `resync`: Resync is zero, which is no resync, or one minute or more. Fix:
  Remove Resync for the reconcilers.resync key of the process, or give it one
  minute or more.
- `deadline`: Deadline is zero, which is no deadline, or one second or more.
  Fix: Remove Deadline for no deadline, or give it one second or more, such as
  10\*time.Second.
- `allows`: Each permission of Allows is resource:verb, with a verb of osapi.
  Fix: Use the permission of the behavior method that Fix runs, such as
  hostname:write.
- `audit`: The reconciler declares the actions that its reconciles write to the
  audit log with Audits, or why they write none with NoAudit, and not both. An
  action is not empty. A reconciler with Allows runs Fix, which writes an entry
  of each fix, so it declares Audits. Fix: Add
  Audits("&lt;behavior&gt;.&lt;method&gt;", ...) with each action of a Fix and
  of the deps, such as Audits("install.update"), or NoAudit("&lt;why&gt;"), such
  as NoAudit("only reports a state").

```bash
osapi dsl reconciler validate
```

## Examples

```bash
osapi dsl reconciler validate
osapi dsl reconciler validate --json
```

## Result

The command prints:

```ansi
$ osapi dsl reconciler validate
[1;38;2;0;213;255mValidation:[0m
  [38;2;10;143;176mReconcilers:[0m  1
  [38;2;10;143;176mValid:[0m        yes
```

With `--json`, the command prints:

```json
{
  "reconcilers": 1,
  "valid": true
}
```

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

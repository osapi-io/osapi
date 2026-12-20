# Get

Print the reconciler DSL: each option, the handler, a fix and the checks.

Print each part of the reconciler DSL, what it makes osapi do and when to use
it. The list comes from this binary. Thus it agrees with the build that you run.
Read it before you write a reconciler, then check the result with
`osapi dsl reconciler validate`.

```bash
osapi dsl reconciler spec get
```

## Examples

```bash
osapi dsl reconciler spec get
osapi dsl reconciler spec get --json
```

## Result

The command prints:

```ansi
$ osapi dsl reconciler spec get
[1;38;2;0;213;255mDefinition:[0m
  [1mRegister(Define[Deps](name, does, handler, options...))[0m
    Declares a reconciler: a loop of osapi that makes the observed state of
    osapi equal to a desired state. The name is the reconciler's, as `osapi
    client reconciler` names it. does is one sentence. The handler
    reconciles one key with the Deps of the reconciler.
    [38;2;138;138;138mUse: One time, in <name>.go under internal/reconcilers/<name>: var[0m
    [38;2;138;138;138mReconciler = reconciler.Register(reconciler.Define(...)). Add its import[0m
    [38;2;138;138;138mto internal/reconcilers/all.[0m

  [1mProvide[Deps](def, func() Deps)[0m
    Gives the reconciler its Deps, such as the job client or a store. The
    process of the reconciler calls it before the manager starts, and the
    manager refuses a reconciler with no Deps. A Deps of the wrong type is
    ErrDeps.
    [38;2;138;138;138mUse: For each reconciler, in the package of its process:[0m
    [38;2;138;138;138minternal/controller/reconcilers.go, internal/agent/loops.go or[0m
    [38;2;138;138;138minternal/bus/server/loops.go.[0m
```

With `--json`, the command prints:

```json
{
  "kinds": [
    {
      "kind": "definition",
      "title": "Definition",
      "terms": [
        {
          "kind": "definition",
          "name": "Register(Define[Deps](name, does, handler, options...))",
          "does": "Declares a reconciler: a loop of osapi that makes the observed state of osapi equal to a desired state. The name is the reconciler's, as `osapi client reconciler` names it. does is one sentence. The handler reconciles one key with the Deps of the reconciler.",
          "when": "One time, in \u003cname\u003e.go under internal/reconcilers/\u003cname\u003e: var Reconciler = reconciler.Register(reconciler.Define(...)). Add its import to internal/reconcilers/all."
        },
        {
          "kind": "definition",
          "name": "Provide[Deps](def, func() Deps)",
          "does": "Gives the reconciler its Deps, such as the job client or a store. The process of the reconciler calls it before the manager starts, and the manager refuses a reconciler with no Deps. A Deps of the wrong type is ErrDeps.",
          "when": "For each reconciler, in the package of its process: internal/controller/reconcilers.go, internal/agent/loops.go or internal/bus/server/loops.go."
        }
      ]
    }
  ]
}
```

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

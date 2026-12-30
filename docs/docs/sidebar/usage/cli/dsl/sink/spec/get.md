# Get

Print the sink DSL: Define, the config block, open, Env and Send.

Print each part of the sink DSL, what it makes osapi do and when to use it. The
list comes from this binary. Thus it agrees with the build that you run. Read it
before you write a sink type, then check the result with
`osapi dsl sink validate`.

```bash
osapi dsl sink spec get
```

## Examples

```bash
osapi dsl sink spec get
osapi dsl sink spec get --json
```

## Result

The command prints:

```ansi
$ osapi dsl sink spec get
[1;38;2;0;213;255mDefinition:[0m
  [1mRegister(Define[Config](name, does, check, open))[0m
    Declares a sink type of the audit log: a receiver that the controller
    pushes each audit entry to. The name is what the type of a sink names.
    does is one sentence. Config is the struct of the config block, check
    gives each problem of a block, and open makes the sender of one sink.
    Two types with one name stop the start of osapi, with the two packages.
    [38;2;138;138;138mUse: One time, in the package of the type: var Sink =[0m
    [38;2;138;138;138msink.Register(sink.Define(...)) of pkg/sdk/extension/sink. A built-in[0m
    [38;2;138;138;138mtype has a name with no dot. The type of an extension is[0m
    [38;2;138;138;138m<vendor>.<name>, and osapi extension create --kind sink writes its[0m
    [38;2;138;138;138mmodule.[0m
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
          "name": "Register(Define[Config](name, does, check, open))",
          "does": "Declares a sink type of the audit log: a receiver that the controller pushes each audit entry to. The name is what the type of a sink names. does is one sentence. Config is the struct of the config block, check gives each problem of a block, and open makes the sender of one sink. Two types with one name stop the start of osapi, with the two packages.",
          "when": "One time, in the package of the type: var Sink = sink.Register(sink.Define(...)) of pkg/sdk/extension/sink. A built-in type has a name with no dot. The type of an extension is \u003cvendor\u003e.\u003cname\u003e, and osapi extension create --kind sink writes its module."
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

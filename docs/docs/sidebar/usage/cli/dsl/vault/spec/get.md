# Get

Print the vault DSL: Define, the config block, open, Env and the Vault.

Print each part of the vault DSL, what it makes osapi do and when to use it. The
list comes from this binary. Thus it agrees with the build that you run. Read it
before you write a vault type, then check the result with
`osapi dsl vault validate`.

```bash
osapi dsl vault spec get
```

## Examples

```bash
osapi dsl vault spec get
osapi dsl vault spec get --json
```

## Result

The command prints:

```ansi
$ osapi dsl vault spec get
[1;38;2;0;213;255mDefinition:[0m
  [1mRegister(Define[Config](name, does, check, open))[0m
    Declares a vault type: a backend that keeps the secrets of the fleet,
    which the controller resolves a secret://<vault>/<key> reference from.
    The name is what the type of a vault names. does is one sentence that
    names the backend: the approval of an extension shows it. Config is the
    struct of the config block, check gives each problem of a block, and
    open makes one vault. Two types with one name stop the start of osapi,
    with the two packages.
    [38;2;138;138;138mUse: One time, in the package of the type: var Type =[0m
    [38;2;138;138;138mvault.Register(vault.Define(...)) of pkg/sdk/extension/vault. A built-in[0m
    [38;2;138;138;138mtype has a name with no dot, such as nats. The type of an extension is[0m
    [38;2;138;138;138m<vendor>.<name>, and osapi extension create --kind vault writes its[0m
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
          "does": "Declares a vault type: a backend that keeps the secrets of the fleet, which the controller resolves a secret://\u003cvault\u003e/\u003ckey\u003e reference from. The name is what the type of a vault names. does is one sentence that names the backend: the approval of an extension shows it. Config is the struct of the config block, check gives each problem of a block, and open makes one vault. Two types with one name stop the start of osapi, with the two packages.",
          "when": "One time, in the package of the type: var Type = vault.Register(vault.Define(...)) of pkg/sdk/extension/vault. A built-in type has a name with no dot, such as nats. The type of an extension is \u003cvendor\u003e.\u003cname\u003e, and osapi extension create --kind vault writes its module."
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

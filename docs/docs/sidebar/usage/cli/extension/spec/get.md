# Get

Print each part of an extension, what it does and when to use it.

Each part, by kind: the parts that an extension can have, its name, the steps
from a new module to a build, and the checks. The last kind is what osapi does
not support yet: stop there, and tell the person. --json has the kinds, each
with its terms.

```bash
osapi extension spec get
```

## Examples

```bash
osapi extension spec get
osapi extension spec get --json
```

## Result

The command prints:

```ansi
$ osapi extension spec get
[1;38;2;0;213;255mParts:[0m
  [1mbehavior[0m
    One thing that osapi manages on a host, written on
    pkg/sdk/extension/behavior as a built-in is. Its definition gives its
    routes, its commands, its permissions, its part of the API spec and its
    audit entries. osapi dsl behavior spec get has each part of the DSL.
    [38;2;138;138;138mUse: To read or change a thing on a host that no built-in behavior has.[0m

  [1mendpoint[0m
    A group of endpoints of the controller, written on
    pkg/sdk/extension/endpoint as a built-in is. osapi dsl endpoint spec get
    has each part of the DSL.
    [38;2;138;138;138mUse: For a request that the controller answers itself, with no job on a[0m
    [38;2;138;138;138mhost.[0m

  [1mreconciler[0m
    A loop of the controller that makes an observed state equal to a desired
    state, written on pkg/sdk/extension/reconciler as a built-in is. osapi
    dsl reconciler spec get has each part of the DSL.
    [38;2;138;138;138mUse: For work that runs again and again, such as a check each minute.[0m

  [1msink[0m
    A sink type of the audit log: a receiver that the controller pushes each
    audit entry to, written on pkg/sdk/extension/sink as the built-in
    webhook, syslog and otlp are. Its definition has a name, the struct of
    its config block, a check of the block and the function that opens a
    sink. A sink of controller.audit.sinks names the type, and osapi config
    validate checks its block. osapi dsl sink spec get has each part of the
    DSL.
    [38;2;138;138;138mUse: To push the audit log to a receiver that no built-in type reaches,[0m
    [38;2;138;138;138msuch as the intake of a log store.[0m

  [1mvault[0m
    A vault type: a backend that keeps the secrets of the fleet, which the
    controller resolves a secret://<vault>/<key> reference from, written on
    pkg/sdk/extension/vault as the built-in nats is. Its definition has a
    name, a sentence that names its backend, the struct of its config block,
    a check of the block and the function that opens a vault. A vault of
    controller.secrets.vaults names the type, and osapi config validate
    checks its block. osapi gives each vault its spans, its audit entries
    and its health condition. osapi dsl vault spec get has each part of the
    DSL.
    [38;2;138;138;138mUse: To keep the secrets of the fleet in a backend that no built-in type[0m
    [38;2;138;138;138mreaches, such as HashiCorp Vault, a cloud secrets manager or 1Password.[0m

  [1mmigration[0m
    A migration of a state of the module on a host, written on
    pkg/sdk/extension/migration as a migration of osapi is: its number, its
    name, its release, a sentence, its plan and its apply, the units that it
    stops and the files that it reads and writes. osapi install runs each
    pending one one time, as root, in a transient unit of its own SELinux
    domain and AppArmor profile, which write only what it declares. osapi
    dsl migration spec get has each part of the DSL.
    [38;2;138;138;138mUse: When a new release of the module keeps a state of a host in a new[0m
    [38;2;138;138;138mplace, such as a file that moves to its own directory.[0m

  [1mcollector[0m
    A gohai extension: a collector whose fact the agent keeps next to its
    built-in facts. Its module pins gohai, and go tool gohai extension spec
    get has each part of it.
    [38;2;138;138;138mUse: To read a fact of a host that no collector of gohai has.[0m
```

With `--json`, the command prints:

```json
{
  "kinds": [
    {
      "kind": "part",
      "title": "Parts",
      "terms": [
        {
          "kind": "part",
          "name": "behavior",
          "does": "One thing that osapi manages on a host, written on pkg/sdk/extension/behavior as a built-in is. Its definition gives its routes, its commands, its permissions, its part of the API spec and its audit entries. osapi dsl behavior spec get has each part of the DSL.",
          "when": "To read or change a thing on a host that no built-in behavior has."
        },
        {
          "kind": "part",
          "name": "endpoint",
          "does": "A group of endpoints of the controller, written on pkg/sdk/extension/endpoint as a built-in is. osapi dsl endpoint spec get has each part of the DSL.",
          "when": "For a request that the controller answers itself, with no job on a host."
        },
        {
          "kind": "part",
          "name": "reconciler",
          "does": "A loop of the controller that makes an observed state equal to a desired state, written on pkg/sdk/extension/reconciler as a built-in is. osapi dsl reconciler spec get has each part of the DSL.",
          "when": "For work that runs again and again, such as a check each minute."
        },
        {
          "kind": "part",
          "name": "sink",
          "does": "A sink type of the audit log: a receiver that the controller pushes each audit entry to, written on pkg/sdk/extension/sink as the built-in webhook, syslog and otlp are. Its definition has a name, the struct of its config block, a check of the block and the function that opens a sink. A sink of controller.audit.sinks names the type, and osapi config validate checks its block. osapi dsl sink spec get has each part of the DSL.",
          "when": "To push the audit log to a receiver that no built-in type reaches, such as the intake of a log store."
        },
        {
          "kind": "part",
          "name": "vault",
          "does": "A vault type: a backend that keeps the secrets of the fleet, which the controller resolves a secret://\u003cvault\u003e/\u003ckey\u003e reference from, written on pkg/sdk/extension/vault as the built-in nats is. Its definition has a name, a sentence that names its backend, the struct of its config block, a check of the block and the function that opens a vault. A vault of controller.secrets.vaults names the type, and osapi config validate checks its block. osapi gives each vault its spans, its audit entries and its health condition. osapi dsl vault spec get has each part of the DSL.",
          "when": "To keep the secrets of the fleet in a backend that no built-in type reaches, such as HashiCorp Vault, a cloud secrets manager or 1Password."
        },
        {
          "kind": "part",
          "name": "migration",
          "does": "A migration of a state of the module on a host, written on pkg/sdk/extension/migration as a migration of osapi is: its number, its name, its release, a sentence, its plan and its apply, the units that it stops and the files that it reads and writes. osapi install runs each pending one one time, as root, in a transient unit of its own SELinux domain and AppArmor profile, which write only what it declares. osapi dsl migration spec get has each part of the DSL.",
          "when": "When a new release of the module keeps a state of a host in a new place, such as a file that moves to its own directory."
        },
        {
          "kind": "part",
          "name": "collector",
          "does": "A gohai extension: a collector whose fact the agent keeps next to its built-in facts. Its module pins gohai, and go tool gohai extension spec get has each part of it.",
          "when": "To read a fact of a host that no collector of gohai has."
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

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

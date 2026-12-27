# Get

Print how to build a chain, and the behaviors that others require.

Print what a chain is, how a behavior builds on others and calls them, what
happens when a step fails, and each behavior of this binary that others require.
Read it before a behavior requires another, then check the result with
`osapi dsl chain validate`.

```bash
osapi dsl chain spec get
```

## Examples

```bash
osapi dsl chain spec get
osapi dsl chain spec get --json
```

## Result

The command prints:

```ansi
$ osapi dsl chain spec get
[1;38;2;0;213;255mWhat a chain is:[0m
  [1mA chain[0m
    The behaviors that a behavior calls, and the ones that they call: dns
    calls netconfig, and netconfig calls managedfile. The chain has the name
    of the behavior at its top. It is not declared on its own: Requires on
    each behavior makes it.
    [38;2;138;138;138mUse: osapi dsl chain list shows each chain; osapi dsl chain get --name[0m
    [38;2;138;138;138m<behavior> shows its tree.[0m
```

With `--json`, the command prints:

```json
{
  "kinds": [
    {
      "kind": "chain",
      "title": "What a chain is",
      "terms": [
        {
          "kind": "chain",
          "name": "A chain",
          "does": "The behaviors that a behavior calls, and the ones that they call: dns calls netconfig, and netconfig calls managedfile. The chain has the name of the behavior at its top. It is not declared on its own: Requires on each behavior makes it.",
          "when": "osapi dsl chain list shows each chain; osapi dsl chain get --name \u003cbehavior\u003e shows its tree."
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

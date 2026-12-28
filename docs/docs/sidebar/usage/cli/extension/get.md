# Get

Show an extension: its kind, its module, whether it needs root, and its fact.

Privileged is whether the extension needs the privileges of root: a behavior
that reaches root, or a collector with a read that only root can do. A collector
has the fields of its fact and what it reads on each platform. More are the
commands that show the rest of a part of osapi.

```bash
osapi extension get [flags]
```

## Examples

```bash
osapi extension get --name acme.hello
osapi extension get --name acme.raid --json
```

## Result

The command prints:

```ansi
$ osapi extension get --name acme.hello
[1;38;2;0;213;255mExtension:[0m
  [38;2;10;143;176mName:[0m            acme.hello
  [38;2;10;143;176mKind:[0m            behavior
  [38;2;10;143;176mModule:[0m          github.com/acme/osapi-hello
  [38;2;10;143;176mModule version:[0m  v0.4.0
  [38;2;10;143;176mSum:[0m             h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=
  [38;2;10;143;176mSum status:[0m      verified
  [38;2;10;143;176mPrivileged:[0m      yes

[1;38;2;255;0;255mMore (2):[0m
  [38;2;176;48;176mSTEP[0m
  osapi dsl behavior get --name acme.hello
  osapi dsl behavior privileges get --name acme.hello
```

With `--json`, the command prints:

```json
{
  "name": "acme.hello",
  "kind": "behavior",
  "module": "github.com/acme/osapi-hello",
  "module_version": "v0.4.0",
  "sum": "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
  "sum_status": "verified",
  "privileged": true,
  "more": [
    {
      "step": "osapi dsl behavior get --name acme.hello"
    },
    {
      "step": "osapi dsl behavior privileges get --name acme.hello"
    }
  ]
}
```

## Flags

| Flag     | Description                                                                      | Default |
| -------- | -------------------------------------------------------------------------------- | ------- |
| `--name` | The extension, &lt;vendor&gt;.&lt;name&gt;, from osapi extension list (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.

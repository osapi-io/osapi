# Enable

Enable an extension in the fleet again.

Takes the entry of the extension off the deny list: --version names the entry of
one module version, as disable wrote it. The routes, the jobs and the
reconcilers of the extension run again, and the agents run its behaviors and its
gohai collector at their next read of the list.

```bash
osapi client extension enable [flags]
```

## Examples

```bash
osapi client extension enable --name acme.backup
osapi client extension enable --name acme.backup --version v0.4.0
```

## Result

The command prints:

```ansi
$ osapi client extension enable --name acme.backup
[38;2;103;234;147m✓[0m acme.backup enabled

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "name": "acme.backup", "result": "enabled" }
```

The command prints:

```ansi
$ osapi client extension enable --name acme.backup --version v0.4.0
[38;2;103;234;147m✓[0m acme.backup enabled

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "name": "acme.backup", "result": "enabled" }
```

## Permission

It needs the `extension:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag        | Description                                                                                       | Default |
| ----------- | ------------------------------------------------------------------------------------------------- | ------- |
| `--name`    | The extension, &lt;vendor&gt;.&lt;name&gt;, as osapi client extension list names it (required)    |         |
| `--version` | The module version of the entry to remove, as it was disabled. Empty is the entry of each version |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

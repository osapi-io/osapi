# Disable

Disable an extension in the fleet.

The kill switch of an extension. The controller keeps the deny list. It refuses
the routes and the jobs of the extension and stops its reconcilers, and the
agents do not run its behaviors and skip its gohai collector. --version disables
only one module version. agent get, extension list and health status show who
disabled it, when and why. The code of the extension is still in each binary,
and its init runs at the start, so the switch is not a defence against a
malicious extension: build a binary without it.

```bash
osapi client extension disable [flags]
```

## Examples

```bash
osapi client extension disable --name acme.backup --reason "it deletes the wrong backups"
osapi client extension disable --name acme.backup --version v0.4.0 --reason "it deletes the wrong backups"
```

## Result

The command prints:

```ansi
$ osapi client extension disable --name acme.backup --reason "it deletes the wrong backups"
[38;2;103;234;147m✓[0m acme.backup disabled

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "name": "acme.backup", "result": "disabled" }
```

The command prints:

```ansi
$ osapi client extension disable --name acme.backup --version v0.4.0 --reason "it deletes the wrong backups"
[38;2;103;234;147m✓[0m acme.backup disabled

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "name": "acme.backup", "result": "disabled" }
```

## Permission

It needs the `extension:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag        | Description                                                                                                   | Default |
| ----------- | ------------------------------------------------------------------------------------------------------------- | ------- |
| `--name`    | The extension, &lt;vendor&gt;.&lt;name&gt;, as osapi client extension list names it (required)                |         |
| `--reason`  | Why the extension is disabled, which osapi client agent get, extension list and health status show (required) |         |
| `--version` | Only this module version, such as v0.4.0. Empty disables each version                                         |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

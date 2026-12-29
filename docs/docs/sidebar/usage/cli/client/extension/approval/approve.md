# Approve

Approve a module of an extension.

Read the powers of the entry with osapi client extension approval get first. The
controller then signs a build with the module at its version with its hash. Run
osapi xbuild --sign or osapi cluster apply again to sign the build.

With controller.extensions.separate_approver on, the command refuses an approval
by the person who asked for the signature of the build: another admin approves
it.

```bash
osapi client extension approval approve [flags]
```

## Examples

```bash
osapi client extension approval approve --id 3f2a9c1d0b7e4a56
```

## Result

The command prints:

```ansi
$ osapi client extension approval approve --id 3f2a9c1d0b7e4a56
[38;2;103;234;147m✓[0m 3f2a9c1d0b7e4a56 approved

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the command prints:

```json
{ "id": "3f2a9c1d0b7e4a56", "result": "approved" }
```

## Permission

It needs the `extension:approve` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag   | Description                                                                                                   | Default |
| ------ | ------------------------------------------------------------------------------------------------------------- | ------- |
| `--id` | The ID of the entry, as osapi client extension approval list and the answer of a signature give it (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

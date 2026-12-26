# Generate

Write the CLI, DSL and reference pages of the docs site.

It writes each generated page of the docs site from this binary, and removes
each generated page that no command, DSL or group has now:

- a page for each command, under `docs/docs/sidebar/usage/cli`;
- a page for each DSL, under `docs/docs/sidebar/development/dsl`, from the spec
  that the `spec get` command of the DSL prints;
- a page for each behavior, chain, endpoint group and local group, under
  `docs/docs/sidebar/reference`, from the output of its `list` or `get` command,
  such as `osapi dsl behavior get --name dns`.

A DSL page that a person wrote stays. `just cli-docs-generate` runs it, and
`just test` checks that the pages match the binary.

```bash
osapi dsl docs generate [flags]
```

## Examples

```bash
osapi dsl docs generate
osapi dsl docs generate --path ~/src/osapi
```

## Result

The command prints:

```ansi
$ osapi dsl docs generate
[1;38;2;0;213;255mDocs:[0m
  [38;2;10;143;176mCLI pages:[0m        244
  [38;2;10;143;176mDSL pages:[0m        4
  [38;2;10;143;176mReference pages:[0m  93

[1;38;2;255;0;255mNext (2):[0m
  [38;2;176;48;176mSTEP[0m
  format the pages with prettier, as just cli-docs-generate does
  commit the pages that changed: just cli-docs-gen-check fails on a stale page
```

With `--json`, the command prints:

```json
{
  "cli": 244,
  "dsl": 4,
  "reference": 93,
  "next": [
    {
      "step": "format the pages with prettier, as just cli-docs-generate does"
    },
    {
      "step": "commit the pages that changed: just cli-docs-gen-check fails on a stale page"
    }
  ]
}
```

## Flags

| Flag     | Description                      | Default |
| -------- | -------------------------------- | ------- |
| `--path` | The osapi checkout to write into | `.`     |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

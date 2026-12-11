# Create

Write a new reconciler that builds and passes its tests.

It writes `internal/reconcilers/<name>/` in the osapi checkout in the current
directory, and adds its import to `internal/reconcilers/all`. The reconciler has
an Every source, an empty `Deps` and the test of its handler. Then run the steps
that it prints. While its `Deps` is empty, the controller needs no wiring.
`osapi dsl reconciler spec get` lists each part of the DSL.

The current directory must be an osapi checkout: a directory with a `go.mod`
whose first line is `module github.com/osapi-io/osapi`.

```bash
osapi dsl reconciler create [flags]
```

## Examples

```bash
osapi dsl reconciler create --name stale --description "Deletes each machine that is offline for too long."
```

## Result

The command prints:

```ansi
$ osapi dsl reconciler create --name stale --description "Deletes each machine that is offline for too long."
[1;38;2;0;213;255mReconciler:[0m
  [38;2;10;143;176mName:[0m  stale

[1;38;2;255;0;255mFiles (5):[0m
  [38;2;176;48;176mPATH[0m
  internal/reconcilers/stale/stale.go
  internal/reconcilers/stale/types.go
  internal/reconcilers/stale/reconcile.go
  internal/reconcilers/stale/reconcile_public_test.go
  internal/reconcilers/all/all.go

[1;38;2;255;209;0mNext (2):[0m
  [38;2;176;143;0mCOMMAND[0m
  go test ./internal/reconcilers/stale/... ./internal/reconcilers/all/
  go run . dsl reconciler validate
```

With `--json`, the command prints:

```json
{
  "name": "stale",
  "files": [
    {
      "path": "internal/reconcilers/stale/stale.go"
    },
    {
      "path": "internal/reconcilers/stale/types.go"
    },
    {
      "path": "internal/reconcilers/stale/reconcile.go"
    },
    {
      "path": "internal/reconcilers/stale/reconcile_public_test.go"
    },
    {
      "path": "internal/reconcilers/all/all.go"
    }
  ],
  "next": [
    {
      "command": "go test ./internal/reconcilers/stale/... ./internal/reconcilers/all/"
    },
    {
      "command": "go run . dsl reconciler validate"
    }
  ]
}
```

## Flags

| Flag            | Description                                                                           | Default |
| --------------- | ------------------------------------------------------------------------------------- | ------- |
| `--description` | What the reconciler does, in one sentence (required)                                  |         |
| `--name`        | The reconciler's name: its package and its name in osapi client reconciler (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

# List

List the timeline of a reconciler.

Each controller keeps the last 200 results of each reconciler that it runs, in
each key. --key and --outcome show only the results of one key or of one
outcome. The command reads each page, and prints each page as it reads it. The
pause, the resume and the run of a person are in the audit log.

```bash
osapi client reconciler timeline list [flags]
```

## Examples

```bash
osapi client reconciler timeline list --name hostname
osapi client reconciler timeline list --name hostname --outcome error --json
osapi client reconciler timeline list --name cluster --key 6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46
```

## Result

The command prints:

```ansi
$ osapi client reconciler timeline list --name hostname
[1;38;2;0;213;255mResults (2):[0m
  [38;2;10;143;176mKEY            [0m[38;2;10;143;176mHOST           [0m[38;2;10;143;176mOUTCOME  [0m[38;2;10;143;176mNOTE  [0m[38;2;10;143;176mREVISION  [0m[38;2;10;143;176mERROR                        [0m[38;2;10;143;176mRETRIES  [0m[38;2;10;143;176mTIME[0m
  agents.web-01  controller-01  [38;2;103;234;147mdone[0m     none  none      none                         0        30s
  agents.web-01  controller-01  [38;2;239;68;68merror[0m    none  none      send the job: nats: timeout  1        1m

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "key": "agents.web-01",
      "host": "controller-01",
      "outcome": "done",
      "retries": 0,
      "time": "2026-01-15T09:59:30Z"
    },
    {
      "key": "agents.web-01",
      "host": "controller-01",
      "outcome": "error",
      "error": "send the job: nats: timeout",
      "retries": 1,
      "time": "2026-01-15T09:58:30Z"
    }
  ]
}
```

## Permission

It needs the `reconciler:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag        | Description                                                                                     | Default |
| ----------- | ----------------------------------------------------------------------------------------------- | ------- |
| `--after`   | The next of the page before: the page has the results older than it. Empty for the first page   |         |
| `--key`     | Only the results of this key, such as agents.web-01                                             |         |
| `--limit`   | The most results of the page                                                                    | `100`   |
| `--name`    | The reconciler, from osapi client reconciler list (required)                                    |         |
| `--outcome` | Only the results with this outcome: done, requeue, error or ended (done, requeue, error, ended) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

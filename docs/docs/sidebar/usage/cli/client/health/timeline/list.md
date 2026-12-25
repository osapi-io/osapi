# List

List the timeline of the controllers and the NATS servers.

Each controller and each NATS server writes the events of its process: started,
stopped, health_changed with the old and the new status of a part, lease_taken
and lease_lost with the reconciler, and cert_rotated. The command reads each
page, and prints each page as it reads it. The timeline of an agent is in osapi
client agent get.

```bash
osapi client health timeline list [flags]
```

## Examples

```bash
osapi client health timeline list
osapi client health timeline list --component nats --host osapi-01 --json
```

## Result

The command prints:

```ansi
$ osapi client health timeline list
[1;38;2;0;213;255mEvents (3):[0m
  [38;2;10;143;176mTIME  [0m[38;2;10;143;176mCOMPONENT   [0m[38;2;10;143;176mHOST      [0m[38;2;10;143;176mEVENT           [0m[38;2;10;143;176mMESSAGE[0m
  30s   controller  osapi-01  health_changed  controller.pki: ok → error: authcallout: no account
  1m    controller  osapi-01  lease_taken     hostname
  1m    controller  osapi-01  started         Started version v1.4.0

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "time": "2026-01-15T09:59:30Z",
      "component": "controller",
      "host": "osapi-01",
      "event": "health_changed",
      "message": "controller.pki: ok → error: authcallout: no account"
    },
    {
      "time": "2026-01-15T09:58:30Z",
      "component": "controller",
      "host": "osapi-01",
      "event": "lease_taken",
      "message": "hostname"
    },
    {
      "time": "2026-01-15T09:58:30Z",
      "component": "controller",
      "host": "osapi-01",
      "event": "started",
      "message": "Started version v1.4.0"
    }
  ]
}
```

## Permission

It needs the `health:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag          | Description                                                                                                                                                                 | Default |
| ------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--after`     | The next of the page before: the page has the events older than it. Empty for the first page                                                                                |         |
| `--component` | Only the events of this type of component: controller or nats. An agent writes its timeline to its own record, which osapi client agent get shows (controller, nats, agent) |         |
| `--host`      | Only the events of the component on this host                                                                                                                               |         |
| `--limit`     | The most events of the page                                                                                                                                                 | `100`   |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

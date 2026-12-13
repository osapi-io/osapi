# Delete

Remove osapi from the host.

Stops and removes the units of each component, the agent first, and the range of
ping of the agent. With purge it also removes the config files and the state
directories, and when it removes each component, all of /var/lib/osapi, so the
host is new to osapi. It keeps the users and the groups: a file that a user owns
can stay on the host, and a new user with its ID would get it.

```bash
osapi client node install delete [flags]
```

## Examples

```bash
# Remove an agent that the host does not have
osapi client node install delete --target web-01 --components agent --purge
```

## Result

Remove an agent that the host does not have, on one host:

```ansi
$ osapi client node install delete --target web-01 --components agent --purge
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSTEPS                                                                            [0m[38;2;10;143;176mRESTARTED[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      service, service, service, service, service, service, sysctl, file, file, dire…

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node install delete --target _all --components agent --purge
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSTEPS                                                                            [0m[38;2;10;143;176mRESTARTED[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      service, service, service, service, service, service, sysctl, file, file, dire…
  [1mweb-02[0m    [38;2;103;234;147mok[0m      service, service, service, service, service, service, sysctl, file, file, dire…

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": false,
      "hostname": "web-01",
      "status": "ok",
      "steps": [
        {
          "behavior": "service",
          "changed": false,
          "item": "agent",
          "method": "delete"
        },
        {
          "behavior": "service",
          "changed": false,
          "item": "netplan-check@",
          "method": "delete"
        },
        {
          "behavior": "service",
          "changed": false,
          "item": "rescue@",
          "method": "delete"
        },
        {
          "behavior": "service",
          "changed": false,
          "item": "rescue-boot",
          "method": "delete"
        },
        {
          "behavior": "service",
          "changed": false,
          "item": "privileged@",
          "method": "delete"
        },
        {
          "behavior": "service",
          "changed": false,
          "item": "privileged.socket",
          "method": "delete"
        },
        {
          "behavior": "sysctl",
          "changed": false,
          "item": "net.ipv4.ping_group_range",
          "method": "delete"
        },
        {
          "behavior": "file",
          "changed": false,
          "item": "/etc/osapi/osapi.yaml",
          "method": "delete"
        },
        {
          "behavior": "file",
          "changed": false,
          "item": "/etc/osapi/privileged/enabled",
          "method": "delete"
        },
        {
          "behavior": "directory",
          "changed": false,
          "item": "/var/lib/osapi/agent",
          "method": "delete"
        },
        {
          "behavior": "directory",
          "changed": false,
          "item": "/var/lib/osapi/privileged",
          "method": "delete"
        },
        {
          "behavior": "directory",
          "changed": false,
          "item": "/etc/osapi/privileged",
          "method": "delete"
        }
      ]
    }
  ]
}
```

The command fails in these cases:

| Call                        | Flags              | Fails with |
| --------------------------- | ------------------ | ---------- |
| No component                |                    | components |
| An empty list of components |                    | min        |
| A component that is not one | `--components web` | enum       |

## Permission

It needs the `install:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                               | Default |
| -------------- | ----------------------------------------------------------------------------------------- | ------- |
| `--components` | The components to remove: nats, controller and agent (nats, controller, agent) (required) |         |
| `--purge`      | Also remove the config files and the state directories                                    |         |
| `-T, --target` | Target: _all, _any, hostname, or label (group:web.dev) (required)                         |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

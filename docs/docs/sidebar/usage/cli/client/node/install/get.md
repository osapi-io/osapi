# Get

Show what the install would change.

Reads each item that update makes for the components: the groups, the users, the
directories, the files with their owners and modes, the copy of the credentials
of NATS, the enabled list of the broker, the units and the state of each
service, the range of ping of the agent, and the restart of each service that
update starts again, with the binary that runs. Each step says whether update
would change it. It does not read the labels, so it shows a config of the agent
that the host has as it is. It changes nothing: osapi install --dry-run prints
it.

```bash
osapi client node install get [flags]
```

## Examples

```bash
# What the install of the agent would change on a new host
osapi client node install get --target web-01 --components agent
```

## Result

What the install of the agent would change on a new host, on one host:

```ansi
$ osapi client node install get --target web-01 --components agent
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSTEPS                                                                            [0m[38;2;10;143;176mRESTARTED  [0m[38;2;10;143;176mLIMITS  [0m[38;2;10;143;176mREPLACED  [0m[38;2;10;143;176mMIGRATIONS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      group, user, group, directory, directory, directory, directory, directory, fil…

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node install get --target _all --components agent
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSTEPS                                                                            [0m[38;2;10;143;176mRESTARTED  [0m[38;2;10;143;176mLIMITS  [0m[38;2;10;143;176mREPLACED  [0m[38;2;10;143;176mMIGRATIONS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      group, user, group, directory, directory, directory, directory, directory, fil…
  [1mweb-02[0m    [38;2;103;234;147mok[0m      group, user, group, directory, directory, directory, directory, directory, fil…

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
      "changed": true,
      "hostname": "web-01",
      "status": "ok",
      "steps": [
        {
          "behavior": "group",
          "changed": false,
          "item": "osapi",
          "method": "create"
        },
        {
          "behavior": "user",
          "changed": true,
          "item": "osapi",
          "method": "create"
        },
        {
          "behavior": "group",
          "changed": true,
          "item": "osapi-admin",
          "method": "create"
        },
        {
          "behavior": "directory",
          "changed": true,
          "item": "/var/lib/osapi",
          "method": "update"
        },
        {
          "behavior": "directory",
          "changed": true,
          "item": "/var/lib/osapi/agent",
          "method": "update"
        },
        {
          "behavior": "directory",
          "changed": true,
          "item": "/var/lib/osapi/agent/pki",
          "method": "update"
        },
        {
          "behavior": "directory",
          "changed": true,
          "item": "/var/lib/osapi/privileged",
          "method": "update"
        },
        {
          "behavior": "directory",
          "changed": true,
          "item": "/etc/osapi/privileged",
          "method": "update"
        },
        {
          "behavior": "file",
          "changed": true,
          "item": "/etc/osapi/privileged/enabled",
          "method": "update"
        },
        {
          "behavior": "sysctl",
          "changed": false,
          "item": "net.ipv4.ping_group_range",
          "method": "create"
        },
        {
          "behavior": "file",
          "changed": true,
          "item": "/etc/osapi/osapi.yaml",
          "method": "update"
        },
        {
          "behavior": "file",
          "changed": true,
          "item": "/etc/systemd/system/osapi.slice",
          "method": "update"
        },
        {
          "behavior": "file",
          "changed": true,
          "item": "/etc/systemd/system/osapi-work.slice",
          "method": "update"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "privileged.socket",
          "method": "create"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "privileged@",
          "method": "create"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "rescue-boot",
          "method": "create"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "rescue@",
          "method": "create"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "netplan-check@",
          "method": "create"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "agent",
          "method": "create"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "rescue-boot",
          "method": "enable"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "privileged.socket",
          "method": "enable"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "privileged.socket",
          "method": "start"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "agent",
          "method": "enable"
        },
        {
          "behavior": "service",
          "changed": true,
          "item": "agent",
          "method": "start"
        },
        {
          "behavior": "file",
          "changed": true,
          "item": "/var/lib/osapi/osapi.sha256",
          "method": "update"
        }
      ]
    }
  ]
}
```

The command fails in these cases:

| Call                               | Flags                                                                                               | Fails with |
| ---------------------------------- | --------------------------------------------------------------------------------------------------- | ---------- |
| No component                       |                                                                                                     | components |
| An empty list of components        |                                                                                                     | min        |
| A component that is not one        | `--components web`                                                                                  | enum       |
| A URL that is not one of HTTP      | `--components controller --url ops.example.com`                                                     | http_url   |
| A behavior name over 64 characters | `--components agent --privileged aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa` | max        |
| An empty behavior name             | `--components agent --privileged '""'`                                                              | min        |

## Permission

It needs the `install:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--components` | The components to read: nats, controller and agent (nats, controller, agent) (required)                                      |         |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `--privileged` | The behaviors of the enabled list of the root broker; the list stays as it is when empty                                     |         |
| `--restart`    | Restart each component, also when nothing of it changed                                                                      |         |
| `-T, --target` | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                            |         |
| `--url`        | Where a person reaches the API and the UI of the controller, in the new config of the controller                             |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

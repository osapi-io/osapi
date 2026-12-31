# Delete

Remove osapi from the host.

Stops and removes the units of each component, the agent first, and the range of
ping of the agent. With purge it also removes the config files and the state
directories, and when it removes each component, all of /var/lib/osapi, so the
host is new to osapi. It keeps the users and the groups: a file that a user owns
can stay on the host, and a new user with its ID would get it. When the agent of
the host runs the delete and the components name agent, the delete stops the
agent and the root broker that run it. Thus the step starts a timer of systemd,
and its result has one step, the delete of the service agent. Five seconds later
the timer removes each component that the request names. The log of the unit
osapi-uninstall has each step: journalctl -u osapi-uninstall. The controller
refuses to remove nats or a controller that runs on a host of the target,
because the request needs them: run sudo osapi uninstall on that host.

```bash
osapi client node install delete [flags]
```

## Examples

```bash
# Remove a NATS server that the host does not have
osapi client node install delete --target web-01 --components nats --purge
```

## Result

Remove a NATS server that the host does not have, on one host:

```ansi
$ osapi client node install delete --target web-01 --components nats --purge
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSTEPS                           [0m[38;2;10;143;176mRESTARTED  [0m[38;2;10;143;176mLIMITS  [0m[38;2;10;143;176mREPLACED  [0m[38;2;10;143;176mMIGRATIONS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      service, file, directory, file

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node install delete --target _all --components nats --purge
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mSTEPS                           [0m[38;2;10;143;176mRESTARTED  [0m[38;2;10;143;176mLIMITS  [0m[38;2;10;143;176mREPLACED  [0m[38;2;10;143;176mMIGRATIONS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      service, file, directory, file
  [1mweb-02[0m    [38;2;103;234;147mok[0m      service, file, directory, file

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
          "item": "nats",
          "method": "delete"
        },
        {
          "behavior": "file",
          "changed": false,
          "item": "/etc/osapi/nats.yaml",
          "method": "delete"
        },
        {
          "behavior": "directory",
          "changed": false,
          "item": "/var/lib/osapi/nats",
          "method": "delete"
        },
        {
          "behavior": "file",
          "changed": false,
          "item": "/etc/systemd/system/osapi.slice",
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

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--components` | The components to remove: nats, controller and agent (nats, controller, agent) (required)                                    |         |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `--purge`      | Also remove the config files and the state directories                                                                       |         |
| `-T, --target` | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                            |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

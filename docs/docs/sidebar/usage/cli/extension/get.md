# Get

Show an extension: its kind, its module, whether it needs root, its powers and
its fact.

Privileged is whether the extension needs the privileges of root: a behavior
that reaches root, or a collector with a read that only root can do. A collector
has the fields of its fact and what it reads on each platform. Powers are what
the definition declares: the files that it reads and writes, the programs that
it runs as the agent and as root, the capabilities, the settings of the sandbox
that it turns off, the groups that the agent joins for it, the privileged steps,
the calls and the steps that are root-equivalent, and the route and the
permission of each method. The steps, the calls and the groups include those
that a behavior gets from the behaviors that it requires. Such a step has the
name of its owner, such as managedfile/write. The settings include those that a
required behavior turns off for the steps and the calls that it grants. osapi
xbuild reads the powers, and the request for the approval of the module shows
them to an admin. More are the commands that show the rest of a part of osapi.

```bash
osapi extension get [flags]
```

## Examples

```bash
osapi extension get --name acme.hello
osapi extension get --name acme.raid --json
```

## Result

The command prints:

```ansi
$ osapi extension get --name acme.hello
[1;38;2;0;213;255mExtension:[0m
  [38;2;176;48;176mName:[0m            acme.hello
  [38;2;176;48;176mKind:[0m            behavior
  [38;2;176;48;176mModule:[0m          github.com/acme/osapi-hello
  [38;2;176;48;176mModule version:[0m  v0.4.0
  [38;2;176;48;176mSum:[0m             h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=
  [38;2;176;48;176mSum status:[0m      verified
  [38;2;176;48;176mPrivileged:[0m      yes

[1;38;2;255;0;255mPowers:[0m
  [38;2;176;48;176mReads files:[0m   /etc/hello.conf
  [38;2;176;48;176mRuns as root:[0m  systemctl
  [38;2;176;48;176mGroups:[0m        systemd-journal
  [38;2;176;48;176mConfined:[0m      systemctl: osapi_call_acme_hello_systemctl_t, osapi-call-acme.hello-systemctl
  [38;2;176;48;176mRoutes:[0m        GET /api/node/{hostname}/acme.hello
  [38;2;176;48;176mPermissions:[0m   acme.hello:read

[1;38;2;255;209;0mMore (2):[0m
  [38;2;176;143;0mSTEP[0m
  osapi dsl behavior get --name acme.hello
  osapi dsl behavior privileges get --name acme.hello
```

With `--json`, the command prints:

```json
{
  "name": "acme.hello",
  "kind": "behavior",
  "module": "github.com/acme/osapi-hello",
  "module_version": "v0.4.0",
  "sum": "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
  "sum_status": "verified",
  "privileged": true,
  "powers": {
    "reads_files": ["/etc/hello.conf"],
    "runs_as_root": ["systemctl"],
    "groups": ["systemd-journal"],
    "confined": [
      "systemctl: osapi_call_acme_hello_systemctl_t, osapi-call-acme.hello-systemctl"
    ],
    "routes": ["GET /api/node/{hostname}/acme.hello"],
    "permissions": ["acme.hello:read"]
  },
  "more": [
    {
      "step": "osapi dsl behavior get --name acme.hello"
    },
    {
      "step": "osapi dsl behavior privileges get --name acme.hello"
    }
  ]
}
```

## Flags

| Flag     | Description                                                                      | Default |
| -------- | -------------------------------------------------------------------------------- | ------- |
| `--name` | The extension, &lt;vendor&gt;.&lt;name&gt;, from osapi extension list (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.

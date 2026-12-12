# Get

Show what a behavior can do as root: its calls, steps, groups and sandbox.

It shows what enabling the behavior grants: each program that the root broker
runs for it and the shape of its arguments, each privileged step with what root
checks, writes, runs and refuses in it, and the properties of the transient unit
that each runs in. It also shows the groups that the agent joins for it and the
settings of the sandbox that it turns off. Enabling a behavior also enables each
behavior that it uses, so their calls and steps are here too. It renders for the
platform of this host. --platform names a different one.
[Least privilege](../../../../../operate/secure/least-privilege.md) tells how to
enable a behavior.

```bash
osapi dsl behavior privileges get [flags]
```

## Examples

```bash
osapi dsl behavior privileges get --name sysctl
osapi dsl behavior privileges get --name sysctl --platform debian --json
```

## Result

The command prints:

```ansi
$ osapi dsl behavior privileges get --name sysctl
[1;38;2;0;213;255mPrivileges:[0m
  [38;2;10;143;176mName:[0m             sysctl
  [38;2;10;143;176mPlatform:[0m         debian
  [38;2;10;143;176mRoot equivalent:[0m  yes
  [38;2;10;143;176mGroups:[0m           none
  [38;2;10;143;176mRelaxes:[0m          ProtectKernelTunables=no

[1;38;2;255;0;255mCalls (0):[0m
  [38;2;138;138;138mNone.[0m

[1;38;2;255;209;0mSteps (1):[0m
  [38;2;176;143;0mNAME          [0m[38;2;176;143;0mDESCRIPTION                              [0m[38;2;176;143;0mARGS                                                      [0m[38;2;176;143;0mWRITES           [0m[38;2;176;143;0mRUNS    [0m[38;2;176;143;0mNEEDS  [0m[38;2;176;143;0mREFUSES                               [0m[38;2;176;143;0mUNIT                                                                             [0m[38;2;176;143;0mREAD  [0m[38;2;176;143;0mROOT EQUIVALENT  [0m[38;2;176;143;0mDECLARE[0m
  [1msysctl apply[0m  Set one kernel parameter with sysctl -w  key: [a-z0-9_.-]{1,255}, value: data, at most 4096 bytes  /etc/sysctl.d/*  sysctl  -      kernel.core_pattern, kernel.modprobe  ProtectSystem=strict, ReadWritePaths=-/etc/sysctl.d, CapabilityBoundingSet=, N…  no    yes              -
```

With `--json`, the command prints:

```json
{
  "name": "sysctl",
  "platform": "debian",
  "root_equivalent": true,
  "calls": [],
  "steps": [
    {
      "name": "sysctl apply",
      "doc": "Set one kernel parameter with sysctl -w",
      "args": ["key: [a-z0-9_.-]{1,255}", "value: data, at most 4096 bytes"],
      "writes": ["/etc/sysctl.d/*"],
      "runs": ["sysctl"],
      "needs": [],
      "refuses": ["kernel.core_pattern", "kernel.modprobe"],
      "unit": [
        "ProtectSystem=strict",
        "ReadWritePaths=-/etc/sysctl.d",
        "CapabilityBoundingSet=",
        "NoNewPrivileges=yes",
        "PrivateTmp=yes",
        "ProtectHome=yes",
        "PrivateDevices=yes",
        "ProtectKernelTunables=no",
        "ProtectKernelModules=yes",
        "ProtectControlGroups=yes",
        "RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6",
        "SystemCallFilter=~@clock",
        "SystemCallErrorNumber=EPERM"
      ],
      "read": false,
      "root_equivalent": true,
      "declare": ""
    }
  ],
  "groups": [],
  "relaxes": ["ProtectKernelTunables=no"]
}
```

## Flags

| Flag         | Description                                                                                 | Default |
| ------------ | ------------------------------------------------------------------------------------------- | ------- |
| `--name`     | The behavior, from osapi dsl behavior list (required)                                       |         |
| `--platform` | The platform, such as debian or suse. Empty is the platform of this host, or linux on a Mac |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

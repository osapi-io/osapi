# Status

Tell whether SELinux enforces on this host and whether the module is loaded.

Run this as root on the host: only root reads the store of the policy.

```bash
osapi agent policy status
```

## Examples

```bash
osapi agent policy status
osapi agent policy status --json
```

## Result

The command prints:

```ansi
$ osapi agent policy status
[1;38;2;0;213;255mPolicy:[0m
  [38;2;10;143;176mSelinux:[0m         enforcing
  [38;2;10;143;176mModule:[0m          osapi
  [38;2;10;143;176mLoaded:[0m          yes
  [38;2;10;143;176mApparmor:[0m        absent
  [38;2;10;143;176mProfile:[0m         osapi-agent
  [38;2;10;143;176mProfile loaded:[0m  no
```

With `--json`, the command prints:

```json
{
  "selinux": "enforcing",
  "module": "osapi",
  "loaded": true,
  "apparmor": "absent",
  "profile": "osapi-agent",
  "profile_loaded": false
}
```

## Global flags

| Flag               | Description                                                                                                             | Default                 |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                                                            |                         |
| `-j, --json`       | Enable JSON output                                                                                                      |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults                                        | `/etc/osapi/osapi.yaml` |
| `--sysctl-dir`     | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir) | `/etc/sysctl.d`         |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

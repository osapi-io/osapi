# Get

Print the SELinux module that osapi install loads.

It prints the module in CIL, as install writes it. semodule -i loads it with no
compiler.

```bash
osapi agent policy get
```

## Examples

```bash
osapi agent policy get
```

## Result

The command prints:

```ansi
$ osapi agent policy get
;; The SELinux module of osapi, written by osapi from its behaviors.
;; Print it with: osapi agent policy get

;; systemd makes the mount point of each path that a unit of the root
;; broker binds into its empty /etc, and mounts on it.
(optional osapi_mount_net_conf_t_file (allow init_t net_conf_t (file (create getattr setattr open read mounton))))
```

With `--json`, the command prints:

```json
{
  "module": "osapi",
  "policy": ";; The SELinux module of osapi, written by osapi from its behaviors.\n;; Print it with: osapi agent policy get\n\n;; systemd makes the mount point of each path that a unit of the root\n;; broker binds into its empty /etc, and mounts on it.\n(optional osapi_mount_net_conf_t_file (allow init_t net_conf_t (file (create getattr setattr open read mounton))))\n"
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

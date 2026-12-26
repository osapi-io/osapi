# List

List the collectors: category, whether it runs by default, dependencies.

Each collector of the binary: its category, whether it runs with no --collector
flag, and the collectors that run before it. osapi agent collector get --name
&lt;name&gt; shows one in full.

```bash
osapi agent collector list
```

## Examples

```bash
osapi agent collector list
osapi agent collector list --json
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

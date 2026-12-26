# List

List the extensions: kind, module and module version.

Each extension that the binary has, such as one that gohai xbuild built in: its
name, its kind, and the module and the version of the module that it comes from,
from the build information of the binary. A module of a directory, such as a
--with &lt;package&gt;=&lt;dir&gt; of gohai xbuild, has the version (devel).
gohai version lists the same extensions.

```bash
osapi agent extension list
```

## Examples

```bash
osapi agent extension list
osapi agent extension list --json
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

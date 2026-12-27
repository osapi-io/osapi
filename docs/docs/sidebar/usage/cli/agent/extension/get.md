# Get

Show an extension: its fact type, its fields, and what it reads on each
platform.

Each field of the fact has its JSON name, its Go type and its doc, from the doc
tag of the field.

The reads are what the extension reads on an empty host of each platform: the
files that it opens or looks at, and the commands that it runs. With them are
the reads that collector.ContentReads gives for a host with content. A fake host
of its test gives each one. The network is what collector.Network says that the
extension reads over the network.

```bash
osapi agent extension get [flags]
```

## Examples

```bash
osapi agent extension get --name acme.raid
osapi agent extension get --name acme.raid --json
```

## Flags

| Flag     | Description                                               | Default |
| -------- | --------------------------------------------------------- | ------- |
| `--name` | The extension, from osapi agent extension list (required) |         |

## Global flags

| Flag               | Description                                                                                                             | Default                 |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                                                            |                         |
| `-j, --json`       | Enable JSON output                                                                                                      |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults                                        | `/etc/osapi/osapi.yaml` |
| `--sysctl-dir`     | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir) | `/etc/sysctl.d`         |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

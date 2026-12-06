# Install

Install the agent as a service, with a join string, and start it.

Run this as root on the host. It makes the osapi user and the osapi-admin group
when they are not there (_osapi and _osapi-admin on macOS). It writes the config
file with the join string and agent.pki.key_dir, the key directory, the unit
(Linux) or the launch daemon (macOS) that runs this binary as osapi agent start
as the osapi user, and the socket and the service of the root broker. Then it
starts them, and waits up to a minute for the join. After the join, the host
keeps its keys and its NATS user in agent.pki.key_dir, and each start at boot
reads them: the join string is used one time. --privileged writes the enabled
list of the broker, as osapi agent privileged enable does. On Linux, when
net.ipv4.ping_group_range does not hold the group of osapi, it writes
/etc/sysctl.d/60-osapi-ping.conf with the smallest range that holds the range
and the group, and applies it: the agent pings on an ICMP datagram socket, with
no root. It never makes the range smaller.

```bash
osapi agent service install [flags]
```

## Examples

```bash
osapi agent service install --join 'tls://nats.example.com:4222?creds=...&fp=SHA256%3A...&ns=osapi&token=osapi_jt_...'
osapi agent service install --join 'tls://nats.example.com:4222?creds=...' --privileged sysctl,hostname
```

## Result

The command prints:

```ansi
$ osapi agent service install --join 'tls://nats.example.com:4222?creds=...' --privileged sysctl,hostname
[1;38;2;0;213;255mService:[0m
  [38;2;10;143;176mService:[0m  /etc/systemd/system/osapi-agent.service
  [38;2;10;143;176mConfig:[0m   /etc/osapi/osapi.yaml
  [38;2;10;143;176mEnabled:[0m  none
  [38;2;10;143;176mJoined:[0m   yes
  [38;2;10;143;176mNext:[0m     osapi client admission list, on a host with the CLI
```

With `--json`, the command prints:

```json
{
  "service": "/etc/systemd/system/osapi-agent.service",
  "config_file": "/etc/osapi/osapi.yaml",
  "enabled": null,
  "joined": true,
  "next": "osapi client admission list, on a host with the CLI"
}
```

## Flags

| Flag           | Description                                                                                                           | Default |
| -------------- | --------------------------------------------------------------------------------------------------------------------- | ------- |
| `--force`      | Replace a config file that exists                                                                                     |         |
| `--join`       | The join string that osapi controller join token create printed (required)                                            |         |
| `--labels`     | Labels of the host, as key=value, beside the labels of the join token                                                 |         |
| `--privileged` | The behaviors that the root broker runs work for, as osapi agent privileged enable does. Empty keeps the enabled list |         |

## Global flags

| Flag               | Description                                                                                                             | Default                 |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                                                            |                         |
| `-j, --json`       | Enable JSON output                                                                                                      |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults                                        | `/etc/osapi/osapi.yaml` |
| `--sysctl-dir`     | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir) | `/etc/sysctl.d`         |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

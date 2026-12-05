---
sidebar_label: Agent Hardening
---

# Agent hardening

osapi can run the agent as a user without privileges. Then a configuration
setting gives privilege escalation for write operations. Reads run as the user
of the agent. Writes use `sudo` when you configure it. Linux capabilities give
access to files without a full sudo setup. When you enable one of these options,
the agent verifies the configuration automatically when it starts, before it
accepts jobs.

When you enable none of these options, the agent runs commands as its current
user, root or a different user.

## Configuration

<!-- osapi:config agent.privilege_escalation -->

| Key                                  | Type | Default | Environment                                | Description                                                                     |
| ------------------------------------ | ---- | ------- | ------------------------------------------ | ------------------------------------------------------------------------------- |
| `agent.privilege_escalation.enabled` | bool | `false` | `OSAPI_AGENT_PRIVILEGE_ESCALATION_ENABLED` | Least-privilege mode: sudo for write commands and capability checks at startup. |

<!-- /osapi:config -->

## How it works

The exec manager has two ways to run a command:

- **`RunCmd`** runs the command as the current user of the agent. All read
  operations use it, for example to list services, read kernel parameters or get
  the package state.
- **`RunPrivilegedCmd`** runs the command with `sudo` in front of it when
  `privilege_escalation.enabled: true`. When the setting is disabled, it is the
  same as `RunCmd`.

Providers call `RunCmd` for reads and `RunPrivilegedCmd` for writes. The
providers do not know if `sudo` is enabled. The exec manager controls it.

```go
// Read — always unprivileged
output, _ := d.execManager.RunCmd("systemctl", []string{"is-active", name})

// Write — elevated when configured
_, err := d.execManager.RunPrivilegedCmd(
    "systemctl", []string{"start", name})
```

## Sudoers drop-in

Make `/etc/sudoers.d/osapi-agent` with this content. Then the `osapi` system
user can run write commands without a password:

```sudoers
# Service management
osapi ALL=(root) NOPASSWD: /usr/bin/systemctl start *
osapi ALL=(root) NOPASSWD: /usr/bin/systemctl stop *
osapi ALL=(root) NOPASSWD: /usr/bin/systemctl restart *
osapi ALL=(root) NOPASSWD: /usr/bin/systemctl enable *
osapi ALL=(root) NOPASSWD: /usr/bin/systemctl disable *
osapi ALL=(root) NOPASSWD: /usr/bin/systemctl daemon-reload

# Kernel parameters
osapi ALL=(root) NOPASSWD: /usr/sbin/sysctl -p *
osapi ALL=(root) NOPASSWD: /usr/sbin/sysctl --system

# Timezone
osapi ALL=(root) NOPASSWD: /usr/bin/timedatectl set-timezone *

# Hostname
osapi ALL=(root) NOPASSWD: /usr/bin/hostnamectl set-hostname *

# NTP
osapi ALL=(root) NOPASSWD: /usr/bin/chronyc reload sources

# User and group management
osapi ALL=(root) NOPASSWD: /usr/sbin/useradd *
osapi ALL=(root) NOPASSWD: /usr/sbin/usermod *
osapi ALL=(root) NOPASSWD: /usr/sbin/userdel *
osapi ALL=(root) NOPASSWD: /usr/sbin/groupadd *
osapi ALL=(root) NOPASSWD: /usr/sbin/groupdel *
osapi ALL=(root) NOPASSWD: /usr/bin/gpasswd *
osapi ALL=(root) NOPASSWD: /usr/bin/chown *
osapi ALL=(root) NOPASSWD: /bin/sh -c echo *

# Package management
osapi ALL=(root) NOPASSWD: /usr/bin/apt-get install *
osapi ALL=(root) NOPASSWD: /usr/bin/apt-get remove *
osapi ALL=(root) NOPASSWD: /usr/bin/apt-get update

# Certificate trust store
osapi ALL=(root) NOPASSWD: /usr/sbin/update-ca-certificates

# Power management
osapi ALL=(root) NOPASSWD: /sbin/shutdown *

# Containers and images
osapi ALL=(root) NOPASSWD: /usr/bin/docker *

# The rescue of a pending change and the check of a new config: one unit for
# each job, from the templates that osapi agent service install writes. These
# three lines are all that they need. The generic start and stop rules above
# already allow them, so leave them out of a host that does not manage
# services. Each line has no wildcard: the unit is the lowercase UUID of the
# job, in bracket classes.
osapi ALL=(root) NOPASSWD: /usr/bin/systemctl start osapi-rescue@[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f].service
osapi ALL=(root) NOPASSWD: /usr/bin/systemctl stop osapi-rescue@[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f].service
osapi ALL=(root) NOPASSWD: /usr/bin/systemctl start osapi-netplan-check@[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f].service

# netplan: the exact arguments that the netplan behavior runs, with no wildcard.
# The check of a new config runs in the unit above, as root, in a tree that root
# makes, and needs no other rule.
osapi ALL=(root) NOPASSWD: /usr/sbin/netplan generate
osapi ALL=(root) NOPASSWD: /usr/sbin/netplan apply
```

The rescue of a pending change runs as root from the unit
`osapi-rescue@<job>.service`. `osapi agent service install` writes the template
`/etc/systemd/system/osapi-rescue@.service`, which holds the command
`osapi agent rescue --wait --job %i`. The template is owned by root, and the
sudo rules name only the units. The capability set of the agent, which can
include `CAP_DAC_OVERRIDE`, is a separate question: it is handled in
https://github.com/osapi-io/osapi/issues/1907. A job ID is a lowercase UUID, and
the agent starts and stops exactly `osapi-rescue@<uuid>.service`. The rules have
no `*` or `?`, because sudoers matches the arguments as one string and those
characters match a space: a rule with one would also allow `systemctl stop` of
another unit that follows a short ID. A bracket class does not match a space.
The netplan behavior declares `systemctl` with `behavior.Sudo`, so the preflight
check warns when no rule runs it. On a host where `osapi agent service install`
did not run, the templates do not exist, and a netplan change fails before it
changes anything.

The rescue unit is `Type=notify`: it tells systemd that it is ready after it
loaded the job, so `systemctl start` returns only for a rescue that waits, and a
unit that ends at once fails the start and the change does not run. The template
has `Restart=on-failure`, so a rescue that ends with an error runs again. A
rescue that was killed half way is finished by the next run of the unit, and by
the boot unit.

The agent owns the snapshot that the rescue reads, so the rescue does not trust
it. It opens each file of the snapshot without following a link and checks the
open file. It writes or removes only a regular file that is directly in the
config directory of the behavior, `/etc/netplan` for netplan, and it refuses any
other path, a path with `..`, a link, and a behavior that has no rescue. It
writes its own files, which are the copy of the tried config and its outcome, in
`/var/lib/osapi-rescue/<job>`, a directory of root that the agent can read and
cannot write.

The check of a new config also runs as root, in the unit
`osapi-netplan-check@<job>.service` (`Type=oneshot`,
`osapi agent rescue --check --job %i`). The agent writes the request in its own
directory. The unit reads it without following a link, confines the path as the
rescue does, builds a tree under `/run/osapi-rescue-check`, copies the config
files into it, and runs `netplan generate --root-dir` on the tree. A link among
the config files fails the check: a check that skips a link would check another
config than the one that netplan reads. The start of the unit returns the exit
status of the check. When the check fails, the unit writes the output of the
command, cut to 64 KiB, in `/run/osapi-rescue-check/<job>.output`. That
directory is owned by root, so the agent can read the file and cannot write it.
The agent gives the output in the error of the job. Root removes the output at
the next check, after the agent removed its request.

Validate the file with `sudo visudo -c -f /etc/sudoers.d/osapi-agent` before you
reload.

## Linux capabilities

To give access to files without `sudo`, give the agent binary specific Linux
capabilities:

```bash
sudo setcap \
  'cap_dac_read_search+ep cap_dac_override+ep cap_chown+ep cap_fowner+ep cap_kill+ep cap_net_admin+ep' \
  /usr/local/bin/osapi
```

When `privilege_escalation.enabled: true`, the agent reads `/proc/self/status`
when it starts, and checks the `CapEff` bitmask for the required bits:

| Capability            | Bit | Purpose                                           |
| --------------------- | --- | ------------------------------------------------- |
| `CAP_DAC_READ_SEARCH` | 2   | Read restricted files (`/etc/shadow`, proc)       |
| `CAP_DAC_OVERRIDE`    | 1   | Write files of all owners (netplan, sysctl)       |
| `CAP_CHOWN`           | 0   | Set file ownership to root:root (netplan configs) |
| `CAP_FOWNER`          | 3   | Skip permission checks on owned files             |
| `CAP_KILL`            | 5   | Signal any process                                |
| `CAP_NET_ADMIN`       | 12  | Network configuration (interface, routes, DNS)    |

If a required capability is missing, the agent writes a warning to the log. Only
the operations that need the capability fail.

## Kernel settings

Some operations need a kernel setting, not a capability or a sudo rule:

| Setting                     | Value                              | Needed for |
| --------------------------- | ---------------------------------- | ---------- |
| `net.ipv4.ping_group_range` | a range that has the agent's group | ping       |

On Linux, the agent sends a ping on an ICMP datagram socket, also when it runs
as root. The kernel permits that socket only for the groups in
`net.ipv4.ping_group_range`. On Debian, Ubuntu and Fedora, systemd sets the
range to each group, in `/usr/lib/sysctl.d/50-default.conf`. The default of the
kernel is `1 0`, which permits no group. Thus on a host without that file, each
ping fails at once with `socket: permission denied`. The agent checks the
setting at each start, also without privilege escalation, and logs a warning
when no group of the agent is in the range:

```
WRN a ping from this agent fails error="no group of the agent [0] is in net.ipv4.ping_group_range (1 0); each ping fails"
```

To permit each group:

```bash
echo 'net.ipv4.ping_group_range = 0 2147483647' | sudo tee /etc/sysctl.d/90-osapi-ping.conf
sudo sysctl -p /etc/sysctl.d/90-osapi-ping.conf
```

## Systemd unit file

Use this unit file to run the agent as a user without privileges. The unit keeps
the capabilities when the agent restarts:

```ini
[Unit]
Description=OSAPI Agent
After=network.target

[Service]
Type=simple
User=osapi
Group=osapi
ExecStart=/usr/local/bin/osapi agent start
Restart=always
RestartSec=5
AmbientCapabilities=CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE CAP_CHOWN CAP_FOWNER CAP_KILL CAP_NET_ADMIN
CapabilityBoundingSet=CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE CAP_CHOWN CAP_FOWNER CAP_KILL CAP_NET_ADMIN
SecureBits=keep-caps
NoNewPrivileges=no
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

`AmbientCapabilities` gives the capabilities to the process. Then the binary
does not need `setcap`. If you also use `sudo`, set `NoNewPrivileges=no`, so
that `sudo` can increase the privileges.

## Preflight checks

When `enabled` is true, the agent runs a check during `agent start`, before it
subscribes to NATS.

The agent lists its sudo rules once with `sudo -n -l`. The `-n` flag makes sudo
fail at once if it needs a password. If that fails, sudo is not usable, and the
agent logs the error and exits.

Then the agent finds a rule for each program it runs with sudo, by the program's
name. It skips a program that is not installed. It does not check the rule's
arguments, so a narrow rule such as
`/usr/sbin/sysctl -p /etc/sysctl.d/osapi-*.conf` counts as a rule for `sysctl`.
A program with no rule is a warning, not an error: the agent starts, and only
the operations that run that program fail.

The agent also checks each capability above. A missing capability is a warning
too.

The agent checks each program that a behavior declares with `behavior.Sudo` on
the platform of the host. It does not check a program that no behavior declares.
The page of a behavior under
[Behaviors](../../reference/behaviors/behaviors.mdx) names the programs that it
runs with sudo. `osapi dsl behavior get --name <name>` also lists them. Thus you
find the sudoers entry of a new behavior there.

Example log, with no rule for `useradd`:

```
WRN preflight check failed check=sudo:useradd error="no sudo rule runs useradd; operations that need it fail"
INF preflight checks done
```

## Command reference

### Write operations (use `RunPrivilegedCmd`)

| Command                    | Domain      |
| -------------------------- | ----------- |
| `systemctl start/stop/…`   | Service     |
| `systemctl daemon-reload`  | Service     |
| `sysctl -p`, `--system`    | Sysctl      |
| `timedatectl set-timezone` | Timezone    |
| `hostnamectl set-hostname` | Hostname    |
| `chronyc reload sources`   | NTP         |
| `useradd`, `usermod`       | User        |
| `userdel -r`               | User        |
| `groupadd`, `groupdel`     | Group       |
| `gpasswd -M`               | Group       |
| `chown -R`                 | SSH Key     |
| `apt-get install/remove`   | Package     |
| `apt-get update`           | Package     |
| `update-ca-certificates`   | Certificate |
| `shutdown -r/-h`           | Power       |
| `sh -c "echo … chpasswd"`  | User        |
| `docker create/start/…`    | Docker      |
| `docker pull/rmi`          | Image       |

### Read operations (use `RunCmd`)

| Command                     | Domain   |
| --------------------------- | -------- |
| `systemctl list-units`      | Service  |
| `systemctl list-unit-files` | Service  |
| `systemctl show`            | Service  |
| `systemctl is-active`       | Service  |
| `systemctl is-enabled`      | Service  |
| `sysctl -n`                 | Sysctl   |
| `timedatectl show`          | Timezone |
| `hostnamectl hostname`      | Hostname |
| `journalctl`                | Log      |
| `chronyc tracking`          | NTP      |
| `chronyc -c sources`        | NTP      |
| `id -Gn`                    | User     |
| `passwd -S`                 | User     |
| `dpkg-query`                | Package  |
| `apt list --upgradable`     | Package  |
| `date +%:z`                 | Timezone |

## What does not change

- **Controller and NATS server.** They already run without privileges. They need
  no change.
- **`command exec` and `command shell`.** These endpoints run commands that the
  user gives, with all the privileges of the agent. `exec` needs the
  `command:execute` RBAC permission. `shell` needs `command:shell`. Only the
  admin role gets each of them.
- **Docker reads.** The docker and image behaviors read through gohai, which
  runs `docker version`, `docker ps`, `docker inspect` and `docker images` as
  the agent's user. Thus the `osapi` user must be able to use the Docker socket,
  usually as a member of the `docker` group. Otherwise, each read reports
  `skipped`.

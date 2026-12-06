---
sidebar_label: Agent Hardening
---

# Agent hardening

The agent runs as the `osapi` user (`_osapi` on macOS). It has no capability and
no sudo rule, and it cannot get root. A behavior that needs root sends one
request to the root broker. The broker runs only a call or a step that the
behavior declares, and only for a behavior that the admin enabled on the host.

## What the agent runs as root

Each behavior declares what root runs for it. There are two kinds:

- **A declared call** is one program and the exact shape of its arguments, such
  as `/usr/sbin/netplan apply`. The broker runs the call only when the shape
  matches each argument. It never joins the arguments and never expands a glob.
- **A privileged step** is a small function in osapi, such as the write of one
  file in `/etc/sysctl.d`. The broker runs it as
  `osapi agent privileged run <behavior> <step>`, with its input on standard
  input. Root checks the input again and writes only the paths that the step
  declares. A step builds the argument vector of a program from its typed input
  when no shape can hold the arguments, such as `docker create`.

A call or a step that root can use to get each privilege of the host is _root
equivalent_. A package manager, a user tool and docker are root equivalent: no
shape of arguments makes them safe. The page of each behavior under
[Behaviors](../../reference/behaviors/behaviors.mdx) shows its calls and steps,
and whether it is root equivalent.

Some behaviors give much when you enable them, also when they are not root
equivalent in each step. `certificate` is root equivalent: a CA in the trust
store is trusted by each program of the host. `process` can stop each process
that the `osapi` user does not own, such as `sshd`, `journald` or `dbus`. Enable
them only on a host where the callers can have that power.

Each write of a behavior that can get root is admin only.
`osapi controller role get` shows the privileged grants of a role. The
controller writes an audit entry for each custom role that has one.

To see what a behavior gets on a platform:

```bash
osapi dsl behavior privileges get --name sysctl --platform debian
```

The output shows each call and each step of the behavior, and of each behavior
that it uses: the paths that it reads and writes, the programs that it runs, the
capabilities that it needs, the values that it refuses, and the properties of
its transient unit. It also shows the groups of the behavior and the sandbox
settings that it turns off. The command reads no config.

## The root broker

The broker is `osapi agent privileged serve`, from the same binary as the agent.
systemd starts one broker for each connection on a socket:

| Unit                        | What it is                                                                         |
| --------------------------- | ---------------------------------------------------------------------------------- |
| `osapi-privileged.socket`   | `/run/osapi/privileged.sock`, owner `root`, group `osapi`, mode 0660, `Accept=yes` |
| `osapi-privileged@.service` | the broker, as root, with the connection on its standard input and output          |

The socket accepts at most 64 connections at a time. systemd refuses a
connection after that, and the call of the agent fails with that error. The
trigger limit is 200 connections in a second, so a burst does not stop the
socket.

For each request, the broker:

1. Reads the user of the peer from the socket, and refuses each user that is not
   the agent's user.
1. Reads one line of JSON in at most 5 seconds and 64 KiB, and refuses a field
   that it does not know.
1. Compares the hash of the declarations of the agent with its own. When they
   differ, the agent did not restart after an upgrade, and the broker refuses
   the request.
1. Refuses a behavior that is not in the enabled list.
1. Finds the call or the step in the declarations of its own binary. The request
   names a behavior and a call or a step, and holds the arguments or the input.
   It never holds a program, a path or a sandbox setting.
1. Runs the call or the step in a transient unit of its own, named
   `osapi-privileged-<behavior>-<pid>-<n>`, with an empty environment. The unit
   stops after the runtime that the call or the step declares, 5 minutes when it
   declares none. The broker also stops the unit when the agent closes the
   connection.
1. Gives back at most 1 MiB of output. When the output is longer, the broker
   drops the rest and marks the response.
1. Writes one record to the journal: the behavior, the call or the step, the
   input and the result. A secret field shows its length, not its value. The
   agent cannot remove the record.

```bash
journalctl SYSLOG_IDENTIFIER=osapi-privileged
```

### The sandbox of a call

The broker starts each call and each step with `systemd-run`. Its unit gets only
what the call or the step declares:

| Property                                                             | Value                                                             |
| -------------------------------------------------------------------- | ----------------------------------------------------------------- |
| `RuntimeMaxSec=`                                                     | the runtime of the call or the step, 5 minutes by default         |
| `ProtectSystem=`                                                     | `strict`, or `no` when the behavior turns it off                  |
| `ReadWritePaths=-<dir>`                                              | the directory of each path that the call or the step writes       |
| `CapabilityBoundingSet=`                                             | only the capabilities that the call or the step needs, else empty |
| `NoNewPrivileges=yes`                                                | always                                                            |
| `PrivateTmp=yes`                                                     | always                                                            |
| `ProtectHome=`, `ProtectKernel*`, `ProtectClock=`, `PrivateDevices=` | `yes`, unless the behavior turns it off                           |
| `ProtectControlGroups=yes`                                           | always                                                            |
| `RestrictAddressFamilies=`                                           | `AF_UNIX AF_NETLINK AF_INET AF_INET6`                             |

For example, `sysctl` turns off `ProtectKernelTunables`, because it writes
`/proc/sys`. `package` turns off `ProtectSystem`, because `apt-get` and the
scripts of a package write each file of the host. A setting that a behavior
turns off applies only to the unit of one of its calls or steps, for that run.

A step writes through a guard. The guard refuses each path that the step does
not declare. It opens each path from `/`, one part at a time, and follows no
link. On macOS, `/etc`, `/var` and `/tmp` are links to `/private`: the guard
checks that root owns each of them and that it names its fixed target, and then
walks the path under `/private`. It sets the owner and the mode on the open
file, not on the path. It refuses a mode with the set-user-ID, set-group-ID or
sticky bit, and a file with more than one link.

On macOS, launchd starts the broker, as the launch daemon `io.osapi.privileged`
on `/var/run/osapi/privileged.sock`. launchd has no sandbox. Thus the broker
runs each call and each step itself, as root, with the same checks.

## Enable a behavior

The broker runs the work of a behavior only when the behavior is in the enabled
list, `/etc/osapi-privileged/enabled`. Root owns the list. The broker refuses
the list when a group or other users can write it. Change it as root:

```bash
sudo osapi agent privileged enable --name sysctl,hostname
sudo osapi agent privileged disable --name hostname
sudo osapi agent privileged list
```

`osapi agent service install --privileged sysctl,hostname` writes the list when
it installs the agent. Enabling a behavior also enables each behavior that it
uses. For example, enabling `dns` enables `netplan`. The broker reads the list
at each request, so a change has an effect at once. When a behavior reads
through a group, enabling it adds the group to the agent's unit, and the command
restarts the agent.

The agent cannot change the list. The admin decides which behaviors can reach
root on the host.

## The agent's unit

`osapi agent service install` makes the `osapi` user, writes this unit, and
writes the units of the broker. These are the lines of the `[Service]` section
of `/etc/systemd/system/osapi-agent.service`:

```ini
User=osapi
Group=osapi
NoNewPrivileges=yes
CapabilityBoundingSet=
AmbientCapabilities=
RestrictSUIDSGID=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectClock=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6
StateDirectory=osapi
StateDirectoryMode=0711
ConfigurationDirectory=osapi
UMask=0077
```

- `NoNewPrivileges=yes` stops each set-user-ID program, sudo too.
- The empty bounding set stops each capability. A program that the agent starts
  has none either.
- `ProtectSystem=strict` keeps the host read-only for the agent. It writes only
  under `/var/lib/osapi`, its key directory `/var/lib/osapi/pki` included.

The unit is the same for each host. When an enabled behavior reads through a
group, such as `systemd-journal` for the logs, the unit gets
`SupplementaryGroups=` with that group. A behavior cannot declare a group that
gives root, such as `docker`, `disk`, `shadow`, `sudo`, `wheel` or `admin`.

## Reads

A read runs as `osapi`. A file that only root can read gives no data to a read.
When a read needs such a file, the behavior declares a read step. A read step
writes nothing, and its output has only fixed fields that hold no secret. For
example, `osapi client node user sshkey list` reads the keys of each user in
`/home` through a read step, and gets only the key lines.

## Pending changes and the rescue

The rescue of a pending change runs as root from the unit
`osapi-rescue@<job>.service`. `osapi agent service install` writes the template
`/etc/systemd/system/osapi-rescue@.service`, which holds the command
`osapi agent rescue --wait --job %i`, and the boot unit `osapi-rescue-boot`,
which rolls back each pending change at boot. Root owns the templates. The agent
starts and stops a rescue, and starts a check, only through the broker. The
netplan behavior declares the three calls:

```text
systemctl start osapi-rescue@<job>.service
systemctl stop osapi-rescue@<job>.service
systemctl start osapi-netplan-check@<job>.service
```

A job ID is a lowercase UUID, and the broker matches it exactly, so a call names
one unit of the two templates and no other unit. dns, interface and route name
the three calls with `UsesCalls`. On a host where `osapi agent service install`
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

## Preflight

The agent checks, when it starts, that the broker is its only path to root. The
agent does not check sudo: its unit has `NoNewPrivileges=yes`, so sudo cannot
give it root. These checks stop the agent:

- The agent is in a group that gives root.
- On Linux, the agent has a capability, or its bounding set is not empty, or
  `NoNewPrivs` in `/proc/self/status` is 0. Thus the agent runs in its unit.

These checks give a warning, and the agent starts:

- The broker does not answer, or it has different declarations. Each write that
  needs root fails until it answers. Restart the agent after an upgrade.
- The agent is in a group that no enabled behavior declares.

When the process does not run as the agent's user, as in `osapi start` on a
workstation, each check gives only a warning.

## Ping

On Linux, `ping` needs a raw socket. The agent's unit has `NoNewPrivileges=yes`,
so the file capability or the set-user-ID bit of `ping` does not apply to the
agent. Thus `connectivity` runs `ping` as root through the broker, with only
`CAP_NET_RAW`. The broker runs only `ping -n -c 3 -W 2 <address>`, where the
address holds only hexadecimal digits, `.` and `:`. Enable `connectivity` for
the broker to ping from a Linux host. osapi does not change
`net.ipv4.ping_group_range`.

On macOS, `ping` sends on an ICMP datagram socket, which macOS gives to each
user. Thus the agent runs it as its own user.

## What this page does not cover

- **The controller and the NATS server.** They run without privileges, and need
  no broker.
- **`command exec`, `command shell` and `docker exec`.** `command exec` and
  `command shell` run a command that the caller gives, as `osapi`, without root.
  `docker exec` runs through a privileged step of `docker`, which is root
  equivalent. `agent.command.enabled` turns them on, and only the admin role has
  their permissions.
- **The rule for a new behavior.** `osapi dsl behavior spec get` gives the rule
  that a behavior obeys to declare its calls and steps.

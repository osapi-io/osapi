---
sidebar_label: Least Privilege
---

# Least privilege

The agent runs as the `osapi` user. It has no capability and no sudo rule, and
it cannot get root. A behavior that needs root sends one request to the root
broker. The broker runs only a call or a step that the behavior declares, and
only for a behavior that the admin enabled on the host.

```mermaid
flowchart LR
  agent["agent<br/>user osapi<br/>no capability"]
  socket["/run/osapi/privileged.sock<br/>root:osapi 0660"]
  broker["broker<br/>osapi agent privileged serve<br/>root"]
  unit["transient unit<br/>osapi-privileged-&lt;behavior&gt;-&lt;pid&gt;-&lt;n&gt;<br/>declared paths and capabilities"]
  agent -- "one request" --> socket
  socket -- "one connection" --> broker
  broker -- "1. peer user is osapi<br/>2. same declarations<br/>3. requester is enabled<br/>4. exact shape or step" --> unit
```

## What runs as root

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
shape of arguments makes them safe. osapi generates the page of each behavior
under [Behaviors](../../reference/behaviors/behaviors.mdx) from its
declarations. The page shows the calls and the steps of the behavior, and
whether it is root equivalent.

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
1. Refuses a requester that the enabled list does not name. The requester is the
   behavior whose method runs.
1. Finds the call or the step in the declarations of its own binary, among the
   calls and the steps that the requester declares or names from a behavior that
   it uses. The request names the requester, the behavior that declares the call
   or the step, and the call or the step. It holds the arguments or the input.
   It never holds a program, a path or a sandbox setting.
1. Runs the call or the step in a transient unit of its own, named
   `osapi-privileged-<behavior>-<pid>-<n>`, with an empty environment. The unit
   stops after the runtime that the call or the step declares, or
   `agent.broker.runtime` when it declares none. The broker reads no config, so
   the install gives it the key with `--runtime` in the unit of the broker. The
   broker also stops the unit when the agent closes the connection.
1. Gives back at most 1 MiB of output. When the output is longer, the broker
   drops the rest and marks the response.
1. Writes one record to the journal: the behavior, the call or the step, the
   input and the result. A secret field shows its length, not its value. The
   agent cannot remove the record.

```bash
journalctl SYSLOG_IDENTIFIER=osapi-privileged
```

The record has these fields:

| Field                | Value                                                              |
| -------------------- | ------------------------------------------------------------------ |
| `OSAPI_BEHAVIOR`     | the behavior whose method runs                                     |
| `OSAPI_RUN`          | the program and its arguments, or the step                         |
| `OSAPI_INPUT`        | the input of a step, or the length of the standard input of a call |
| `OSAPI_RESULT`       | `ok`, the exit status or the error                                 |
| `OSAPI_JOB_ID`       | the job that sent the request                                      |
| `OSAPI_REQUESTED_BY` | the user of the API token that made the job                        |
| `OSAPI_TRACE_ID`     | the trace of the request                                           |
| `OSAPI_PEER_UID`     | the user ID of the peer, from the kernel                           |
| `OSAPI_UNIT`         | the transient unit that ran                                        |
| `OSAPI_DURATION_MS`  | the time of the request in the broker                              |

The agent states the job, the user and the trace, and the broker cannot check
them. The broker knows the peer, the unit and the time itself.

### Follow a change to the host

Each change has three records with the same job ID and trace ID: the audit entry
on the controller, the job with its chain, and the journal record on the host.
Find the job ID and the trace ID in the audit entry of the request:

```bash
osapi client audit get --id <audit-id>
```

Then read the record of each root action of the job, as root, on the host:

```bash
journalctl SYSLOG_IDENTIFIER=osapi-privileged OSAPI_JOB_ID=<job-id>
journalctl SYSLOG_IDENTIFIER=osapi-privileged OSAPI_TRACE_ID=<trace-id>
```

The trace shows the same requests. Under each `privileged.call` or
`privileged.step` span of the agent, `privileged.serve` is the time in the
broker, and `privileged.unit` is the run of the transient unit.

### Who can reach the broker

Only the agent's user can reach the broker. The socket is owned by `root` with
the group `osapi` and mode 0660, so only root and the `osapi` group can connect.
Then the broker reads the user of the peer from the kernel, with `SO_PEERCRED`,
and refuses each user that is not the agent's user.

The broker uses no token. The kernel gives the user of the peer with each
connection, and a process cannot change it. A token is a secret that the agent
keeps in a file, and a process that reads the file can send it. Thus a token
adds no check to the user of the peer.

A process that runs as `osapi` can send requests. It gets only the calls and the
steps of the behaviors that the admin enabled, with the shapes that they
declare.

### The sandbox of a call

The broker starts each call and each step in a transient unit. It asks systemd
for the unit on the D-Bus API of systemd, on the private socket
`/run/systemd/private`. When the agent cancels a call, the broker stops the
unit. A cancel before systemd has the unit stops the unit too. The unit reads
its input from a file and writes its output to files, in the runtime directory
of the broker, `/run/osapi/privileged/<instance>`, with mode 0700. systemd opens
each file itself. The broker does not pass its own streams: on Fedora and
openSUSE, systemd refuses them.

The broker needs systemd 239 or later, as on RHEL 8. systemd 239 has no
`truncate:`, so the broker makes the output files empty, and systemd opens them
with `file:`. systemd 239 also has no `ProtectClock=`. Thus the unit gets what
`ProtectClock=yes` does, in a form that 239 takes. It has no `CAP_SYS_TIME` and
no `CAP_WAKE_ALARM`. A filter fails each system call that sets a clock, with
`EPERM`. The unit gets only what the call or the step declares:

| Property                                                  | Value                                                                                                                                                             |
| --------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `RuntimeMaxSec=`                                          | the runtime of the call or the step, 5 minutes by default                                                                                                         |
| `ProtectSystem=`                                          | `strict`, or `no` when the behavior turns it off                                                                                                                  |
| `ReadWritePaths=-<dir>`                                   | the directory of each path that the call or the step writes                                                                                                       |
| `CapabilityBoundingSet=`                                  | only the capabilities that the call or the step needs, else empty. It has no `CAP_SYS_TIME` and no `CAP_WAKE_ALARM`, unless the behavior turns off `ProtectClock` |
| `NoNewPrivileges=`                                        | `yes`, unless a root-equivalent behavior turns it off                                                                                                             |
| `PrivateTmp=yes`                                          | always                                                                                                                                                            |
| `Environment=HOME=/tmp`                                   | always: the home of root is closed, so a program such as `docker` reads its config in the private `/tmp`                                                          |
| `ProtectHome=`, `ProtectKernel*`, `PrivateDevices=`       | `yes`, unless the behavior or the step turns it off                                                                                                               |
| `ProtectControlGroups=yes`                                | always                                                                                                                                                            |
| `RestrictAddressFamilies=`                                | `AF_UNIX AF_NETLINK AF_INET AF_INET6`                                                                                                                             |
| `SystemCallFilter=~@clock`, `SystemCallErrorNumber=EPERM` | always, unless the behavior or the step turns off `ProtectClock`                                                                                                  |

For a call that is not root-equivalent, the unit also gets these properties:

- `TemporaryFileSystem=/etc:ro`. `/etc` in the unit is empty and read-only.
- `BindReadOnlyPaths=`. The unit binds into `/etc` the files that each program
  reads, such as `/etc/passwd`, `/etc/hosts`, `/etc/ld.so.cache` and the
  certificates of the CAs, the config files of the program of the call, such as
  `/etc/iproute2` for `ip`, and each path under `/etc` that the call declares in
  `Reads`.
- `BindPaths=`. The unit binds the directory of each path under `/etc` that the
  call declares in `Writes`, with write access.
- `InaccessiblePaths=-/root`. The home of root is hidden, unless the call
  declares it.

The unit of a call runs as root, with no capability that it does not declare.
Thus it could read each file that root owns. The empty `/etc` holds back the
secrets of the host from a call that is not root-equivalent. The password
hashes, the host keys of SSH, the TLS keys in `/etc/ssl/private`, the keys of
WireGuard and the connections of NetworkManager are not in the unit, unless the
call declares them. A call that reads `/etc` itself, or that writes a file
directly in `/etc`, such as `/etc/passwd`, sees each file of `/etc`. A step runs
the code of osapi, not a program, so the broker does not limit the `/etc` of a
step. Some read steps must read a secret, such as the read of a locked user.

On Fedora and openSUSE, the SELinux module of osapi lets systemd make the files
of the empty `/etc`. Without the module, the unit does not start.

A call can run as a user of the host, not as root. `chronyc reload sources` runs
as `_chrony`, the user of chrony, with no capability. chronyc makes its client
socket in `/run/chrony`, which has mode 0700 and belongs to chrony, and chronyd
takes commands on that socket from root and from its own user. Without the
socket, chronyc uses UDP, and chronyd refuses the command with "501 Not
authorised". `CAP_DAC_OVERRIDE` would also let root make the socket, but it lets
the unit read each file of root that is in the unit.

For example, `sysctl` turns off `ProtectKernelTunables`, because it writes
`/proc/sys`. Its `reload` step also turns off `PrivateDevices`: that setting
removes `CAP_SYS_RAWIO` from the unit, and `sysctl --system` needs it to set
`vm.mmap_min_addr`. The other steps of `sysctl` keep a private `/dev`. `package`
turns off `ProtectSystem`, because `apt-get` and the scripts of a package write
each file of the host. `docker` turns off `NoNewPrivileges`: on Fedora and
openSUSE, the `docker` command changes its SELinux domain to reach the socket of
the daemon, and `NoNewPrivileges=yes` stops that. Only a root-equivalent call or
step can turn off `ProtectSystem` or `NoNewPrivileges`. A setting that a
behavior turns off applies only to the unit of one of its calls or steps, for
that run.

A step writes through a guard. The guard refuses each path that the step does
not declare. It opens each path from `/`, one part at a time, and follows no
link. It sets the owner and the mode on the open file, not on the path. It
refuses a mode with the set-user-ID, set-group-ID or sticky bit, and a file with
more than one link.

### The SELinux module of osapi

The unit of a call sees only some files of `/etc`. systemd makes an empty `/etc`
in the unit, and binds each file that the call can read into it. Thus systemd
must make a file or a directory in the empty `/etc` for each bind. The default
policy of Fedora and openSUSE does not let systemd make a file of each type,
such as `net_conf_t` for `/etc/hosts` and `ld_so_cache_t` for
`/etc/ld.so.cache`. The policy does not log these refusals. The unit does not
start, and the journal has `Failed to create destination mount point node`.

`osapi install` loads the SELinux module of osapi with the agent, on a host
where SELinux is enabled. It writes the module to
`/var/lib/osapi/privileged/osapi.cil` and loads it with `semodule -i`. It loads
the module when that file differs from the module of the binary, or when the
store of the policy does not have it. It writes the file only after `semodule`
loaded the module, so the next install tries a failed load again.
`osapi uninstall` removes it with `semodule -r osapi`. The default policy of the
host stays on. The module has these sets of rules: the three below,
[the domain of the agent](#the-policy-of-the-agent), and
[the domain of each call and step](#the-policy-of-a-call-and-of-a-step).

- **The mount points.** systemd, in `init_t`, can make and mount on the files
  and the directories of `/etc` that a unit binds, for each type of each path.
- **The domain transitions.** A program that has its own domain, such as `dnf`
  or `docker`, changes to it when it starts. `NoNewPrivileges=yes` stops that
  change unless the policy allows it with `nnp_transition`. The module allows it
  from `init_t` for a call of such a program, and from the domain of each step
  that runs one. A program that the agent runs stays in the domain of the agent,
  so it needs no transition.
- **The files of the trust.** The keys of the agent are `osapi_agent_key_t`. The
  keys of the signer, of the controller and of NATS, the credentials of NATS of
  the controller, and the store of NATS, which holds the audit log, are
  `osapi_secret_t`. The config of the broker in `/etc/osapi/privileged` and the
  files of the policy of osapi are `osapi_config_t`. Each install on a host with
  the module labels each one with `restorecon`, also an install with no agent.
  Only the agent writes its own keys, and only the trust domain writes the other
  files.

osapi writes the module from the behaviors. A behavior that reads a new path of
`/etc` changes the module in the same release. A path that has no type in osapi
stops the build. After you upgrade osapi, run `osapi install` again to load the
new module.

`osapi agent policy get` prints the module that install loads.
`osapi agent policy status` tells whether SELinux enforces on the host and
whether the module is loaded. To read a refusal, run
`ausearch -m AVC -ts recent` as root. A refusal that the policy does not log
shows only in the journal of the unit.

### The policy of the agent

The agent has its own SELinux domain, `osapi_agent_t`, and its own AppArmor
profile, `osapi-agent`. Thus the kernel also limits what the agent reads and
runs, under the sandbox of [its unit](#the-agents-unit). A host uses the policy
of its family: SELinux on Fedora, RHEL and openSUSE, and AppArmor on Debian and
Ubuntu.

osapi writes the two policies from one list of rules. Each rule is a read or a
write of a path, a read with a lock of each file, a program that the agent runs,
a connection to a socket, a socket of the network, a call on D-Bus, the size of
each filesystem, a watch of a directory, or a change to the process of the
agent. The list comes from what the code declares:

| Declaration                                                                          | Rules                   |
| ------------------------------------------------------------------------------------ | ----------------------- |
| The files and the commands that gohai reads, also each gohai extension of the binary | read, run               |
| The programs that each behavior runs                                                 | run                     |
| What each of those programs needs, such as rpm its database                          | each kind               |
| The files that each behavior writes, which it reads again                            | read                    |
| What the code of a behavior reads, such as `/etc/sysctl.conf`                        | read                    |
| The config and the state of the agent                                                | read, write             |
| The enabled list, the rescues and the output of a check                              | read                    |
| The name service and the certificates that TLS trusts                                | read                    |
| The socket of the broker                                                             | connect                 |
| The NATS server, the interfaces of the host and ping                                 | tcp, udp, netlink, icmp |
| The metrics server of the agent                                                      | listen                  |
| The CPU limit of its unit, which the Go runtime reads                                | read                    |
| The process group of each program that the agent runs                                | process                 |

The reads of a gohai extension are what `osapi extension get` shows: the reads
of the extension on an empty host of each platform, and the reads that it
declares for a host with content with `collector.ContentReads`. A read of a path
in a home, such as `~/.config/acme`, is a read in the home of each user, below a
directory that the policy labels: `.ssh` or `.config`. On SELinux it is a read
of each file of that directory of each user, such as each `~/.config`, and only
the modes of the files keep them closed. These stop the policy: a read of a path
that the tables of the policy do not label, such as `/mnt/raid`, and a program
that only the extension runs and that has no SELinux type in osapi.
`osapi dsl behavior validate` shows each, with the extension and the path, as a
problem of the rule `policy`.

The needs of a program are in `programNeeds` of `internal/securitypolicy`. The
code of a behavior declares what it reads with `ReadsFiles`. For example, `df`
reads the size of each filesystem, `systemctl` calls systemd on D-Bus, and
`lsblk` reads `/sys/devices` and the database of udev. `rpm` and `zypper` lock
the database of rpm to read it. Without the lock the read fails. A read of a
path is a read of each path below it, also when a path below it has a different
SELinux type. Thus a read of `/proc` is a read of the `/proc` of each process.

An SELinux type can cover files that the agent does not read. The agent reads
the public keys of the host in `/etc/ssh`, and their type, `sshd_key_t`, is also
the type of the private keys of the host. Thus on SELinux only the mode of a
private key keeps it closed to the agent. The AppArmor profile names each public
key.

The openSUSE image ships `/var/tmp/zypp.tmp`, the directory that libzypp
downloads into, with no SELinux label. A move keeps the label. Thus each file
that `zypper` as root moves from it into `/var/cache/zypp` has the type
`unlabeled_t`. No rule of the policy may allow that type, so SELinux denies
`zypper` as the agent each read of the file. The agent gives a warning at its
start when it finds such a file in the cache. To fix it, remove the directory
and clean the cache, as root:

```bash
rm -rf /var/tmp/zypp.tmp
zypper clean --all
zypper refresh
```

A test makes the list from the behaviors and the collectors of the binary. It
fails when a policy does not have a rule for each item of the list. Thus the two
policies let the agent do the same things. The calls of the broker do not run in
the agent, so the list does not have them.
[The policy of a call and of a step](#the-policy-of-a-call-and-of-a-step) has
their rules.

The two policies are in enforce mode: the kernel refuses each access that the
policy does not allow. It records most refusals. SELinux does not record some
refusals, such as a refusal of the lock of the database of rpm. The module gives
the domain the `domain` and `daemon` attributes, so that systemd can stop the
agent and the journal can read its `/proc`. The profile has
`attach_disconnected`. The unit gives the agent its own mount namespace, and in
it the path of a file of the host, such as the socket of the root broker, is
disconnected. Without the flag, AppArmor refuses such a path. The unit of the
agent names the policy with `SELinuxContext=-system_u:system_r:osapi_agent_t:s0`
and `AppArmorProfile=-osapi-agent`. The `-` lets the agent start on a host that
does not have the policy.

`osapi install` writes the profile to `/etc/apparmor.d/osapi-agent` and loads it
with `apparmor_parser -r`, on a host where AppArmor is enabled. It loads the
profile when that file differs from the profile of the binary, or when the
kernel does not have it. `osapi uninstall` unloads it with `apparmor_parser -R`
and removes the file.

`osapi agent policy get --kind apparmor` prints the profile.
`osapi agent policy status` also tells whether AppArmor is enabled and whether
the kernel has the profile. To read a record of the profile, run
`journalctl -k | grep osapi-agent` as root. To read a record of the domain, run
`ausearch -m AVC -c osapi` as root. Each record is an access that the kernel
refused, because a declaration does not have it. Add it to the declaration, not
to the policy, so that the two policies get it.

### The policy of a call and of a step

The policy also has a domain and a profile for the unit of each declared call
and of each privileged step. The broker starts the unit in them, with
`SELinuxContext=` and `AppArmorProfile=-`. For a transient unit, systemd takes
the SELinux context with no `-`: a host with no SELinux does not use it, and the
install loads the domain on a host with SELinux. Thus the kernel limits each
call and each step a second time, under the
[sandbox of its unit](#the-sandbox-of-a-call). Each name has the behavior, so a
refusal names it:

| Unit                          | SELinux domain                 | AppArmor profile             |
| ----------------------------- | ------------------------------ | ---------------------------- |
| `systemctl` of ntp            | `osapi_call_ntp_systemctl_t`   | `osapi-call-ntp-systemctl`   |
| the step `write` of sysctl    | `osapi_step_sysctl_write_t`    | `osapi-step-sysctl-write`    |
| the step `install` of install | `osapi_step_install_install_t` | `osapi-step-install-install` |

The calls of one behavior that run one program share a domain and a profile. A
call of a program that has its own SELinux domain, such as `dnf` or `docker`,
keeps that domain: the unit has no SELinux context, and the program changes to
its domain when systemd starts it. Its unit still has the profile of osapi.

The domain and the profile of a unit are of one of three kinds:

| Kind   | Unit                                                                                                        | What it can do                                                                                             |
| ------ | ----------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| narrow | a call or a step that is not equal to root                                                                  | only what it declares                                                                                      |
| broad  | a call or a step that is `RootEquivalent()`, that writes `*`, that relaxes `ProtectSystem` or that runs `*` | each thing but a read of a secret of the trust, a write of a file of the trust, and a change of the policy |
| trust  | the steps `install` and `uninstall` of install                                                              | each thing: it puts the files of the trust on the host, loads the policy, and removes them                 |

osapi writes a narrow domain and a narrow profile from what the call or the step
declares:

| Declaration                                 | Rules of the policy                                                                                                            |
| ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `.Writes(...)`                              | a write of each path, and of each path below it                                                                                |
| `.WritesNothing()`                          | no write                                                                                                                       |
| `.Needs(...)`                               | each capability, as the bounding set of the unit has it. `CAP_KILL` is also a signal of each process                           |
| The program of a call, `.Runs(...)` of step | a run of the program, and what it needs as root, such as the private socket of systemd for `systemctl` and the bus for `nmcli` |
| `.Bus(...)` of a step                       | a call of each service of D-Bus, such as `org.freedesktop.NetworkManager` for the step `checkpoint-destroy` of netconfig       |
| `Relaxes(...)`                              | a write of the trees that the setting opens, such as `/proc/sys` and `/sys` for `ProtectKernelTunables`                        |

A step runs the `osapi` binary, so its domain also runs `osapi`. Each unit also
reads each file that its sandbox shows it, but a secret of the trust. It writes
its private `/tmp` and the files of its standard input, output and error, and
has Unix and netlink sockets. The domain does not limit a read of another file:
a call declares only the files that it reads as input, and its program reads
more, such as its libraries. The allowlist of `/etc` keeps the secrets of `/etc`
out of the unit of a call.

On SELinux, a write is a write of a type, such as `etc_t` for `/etc/netplan/*`.
Thus the domain can write each file of that type that the unit shows it. The
unit keeps each other path read-only.

A broad domain is in the attribute `osapi_broad_domain`. It can read, write and
run each file of each type but the types of the trust, and it reads each file of
the trust that is not a secret. It has each capability, each socket, a signal of
each process and each service of systemd and of D-Bus. It has no permission of
the class `security`, so it cannot load a policy or change the mode of SELinux.
A broad profile reads and runs each file. It writes the directories that the
sandbox of its unit opens, or each path for a unit that writes each file. It
denies the files of the trust and `/sys/kernel/security`, where a program loads
a profile of AppArmor. The sandbox of the unit and the checks of the broker
still limit a broad unit.

The step `plan` of install runs each program, so its unit is broad, and it reads
no file of the trust. Before the plan, `install get` runs the step `compare`. It
is a narrow unit that reads the files of the trust that the plan needs. It runs
no program, writes nothing and connects to no other host. It gives only the
state of each file: `same`, `differs` or `absent`, with no content and no
digest. Its domain also reads `osapi_secret_file`, and its profile denies only a
write of the files of the trust. The plan uses these states, so `install get`
shows each step that the install takes.

`file` and `directory` write only the paths of their write allowlist,
`behaviors.file.writes` and `behaviors.directory.writes`. The default of each is
the flag `--file-writes` or `--directory-writes`:

```text
/etc/** /opt/** /srv/** /usr/local/etc/** /usr/local/share/** /var/lib/** /var/www/**
```

A pattern that ends in `/**` is a directory and each path below it. The steps of
the two behaviors declare the default as their writes. Thus the guard of each
step, the `ReadWritePaths=` of its unit and its AppArmor profile hold it. On
SELinux, a type is the unit of a write, so the broad domain of a step writes
each type but the types of the trust. The agent and the controller refuse a
request with a path outside the list of the config, with the rule `file_writes`
or `directory_writes`. A config can make the list shorter, not longer. The
install writes the paths of osapi through the same behaviors in its own process,
so the rule does not hold it.

A program with its own SELinux domain is not under the deny list. `rpm_t`, a
scriptlet in `rpm_script_t`, or a container with a bind mount of `/` can write
the files of the trust. A broad unit can also start a unit of systemd, which
runs in the domain of its program. Thus the deny list is not a limit of
`package`, `container/docker` or `service`. On AppArmor, `apt`, `dpkg` and
`docker` have no profile of their own, so they stay in the profile of the unit.

The trust domain is in `osapi_broad_domain` and in `osapi_trust_domain`. With
the second attribute, the domain writes each file of the trust and has
`load_policy`, so `semodule` in the domain loads the module. The trust profile
has the rules of a broad profile and no deny list, so `apparmor_parser` loads
the profiles. The limits of the two steps are the enabled list of the broker and
`AdminOnly` on `update` and `delete` of install. The two steps write and remove
only the paths that they declare. These are the files of the trust, the state
and the configs of each component, and the binary `/usr/local/bin/osapi`. They
are also the units of osapi and the conf files of osapi in `/etc/sysctl.d`. The
guard of the step refuses each other path. The transient unit `osapi-uninstall`,
which runs the step `uninstall` after the agent removes itself, also runs in the
trust domain. The uninstall removes the module last, because the kernel refuses
each access of a process whose domain the policy no longer has.

`osapi dsl behavior validate` reports each rule of a call or a step that a
policy cannot have, such as a write of a path with no SELinux label. It also
reports each call or step that the module has no domain for, or the file of the
profiles no profile for. A test runs the check over each behavior of the binary.
To read a record of the policy of a call or a step, run
`journalctl -k | grep -E 'osapi-(call|step)-'` or
`ausearch -m AVC | grep -E 'osapi_(call|step)_'` as root.

## Enable a behavior

The broker runs the work of a behavior only when the behavior is in the enabled
list, `/etc/osapi/privileged/enabled`. Root owns the list. The broker refuses
the list when a group or other users can write it. Change it as root:

```bash
sudo osapi agent privileged enable --name sysctl,hostname
sudo osapi agent privileged disable --name hostname
sudo osapi agent privileged list
```

`osapi install --privileged sysctl,hostname` writes the list when it installs
the agent. Enable each behavior that a caller uses, not the internal behaviors
that it uses. A behavior gets the read steps of each behavior that it uses, and
the calls and the write steps that it names from it. For example, `dns` gets the
`apply` and `generate` calls of `netconfig`, so enabling `dns` is enough.
`osapi agent privileged list` shows a row for each behavior that the list
enables, and for each behavior that an enabled behavior uses. The `GRANTED`
column tells if the broker runs the work of the behavior. A name in the list
that is not a behavior of this binary is not granted. The broker reads the list
at each request, so a change has an effect at once. When a behavior reads
through a group, enabling it adds the group to the agent's unit, and the command
restarts the agent.

The agent cannot change the list. The admin decides which behaviors can reach
root on the host.

`osapi cluster apply` enables `install` on each host of its cluster file, at
each run. The Cluster reconciler upgrades and fixes a host through its agent
with `install update`. The broker runs that work only when the list names
`install`. `install` is root equivalent. It writes the units, the configs and
the binaries of the services that root starts. It also loads the SELinux module
and the AppArmor profile. Thus each host of a cluster has one root-equivalent
behavior enabled, also when the cluster file gives it no `privileged` list. The
`privileged` list of a host names what its agent can do as root beyond that.

When `enable` or `disable` changes the list, it writes the audit entry
`agent.privileged.enable` or `agent.privileged.disable`, as `agent rescue` does,
on a host that reaches the audit log. It also writes a journal entry with the
identifier `osapi-privileged`, as the broker does for each request, which an
agent host with no connection to the audit log keeps. In the journal entry,
`OSAPI_RUN` is `enable` or `disable`, `OSAPI_BEHAVIOR` is the behaviors that the
command adds or removes, and `OSAPI_REQUESTED_BY` is the user of `sudo`. The
entry also has the result and the trace. Each command makes the root span
`agent.privileged.enable` or `agent.privileged.disable`, with the behaviors in
`osapi.privileged.behaviors`:

```bash
journalctl SYSLOG_IDENTIFIER=osapi-privileged OSAPI_RUN=enable
```

Some behaviors are equal to root when they are enabled. `file` writes the path
that its caller names, as root, so it can write each file of the host. `package`
runs the scripts of a package as root. `docker` and `image` control the Docker
daemon, and a container can mount the host or run privileged. osapi does not try
to limit these behaviors with a sandbox. Their limits are the enabled list, and
the permissions of the API: each of their writes is admin only. Enable them only
on a host where an admin must deploy files, packages or containers.

`file get` is a read that an operator can call. It reads a file as root only at
a path that `file` deployed, from its own record. For each other path, such as
`/etc/shadow`, it says `unmanaged` and reads nothing.

## The agent's unit

`osapi install` makes the `osapi` user, writes this unit, and writes the units
of the broker. These are the lines of the `[Service]` section of
`/etc/systemd/system/osapi-agent.service`:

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
SystemCallFilter=~@clock syslog
SystemCallErrorNumber=EPERM
InaccessiblePaths=-/proc/kmsg -/dev/kmsg
ProtectControlGroups=yes
RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6
StateDirectory=osapi/agent
StateDirectoryMode=0711
ConfigurationDirectory=osapi
UMask=0077
Environment=HOME=/var/lib/osapi/agent
SELinuxContext=-system_u:system_r:osapi_agent_t:s0
AppArmorProfile=-osapi-agent
Slice=osapi.slice
```

- `NoNewPrivileges=yes` stops each set-user-ID program, sudo too.
- The empty bounding set stops each capability. A program that the agent starts
  has none either.
- `SystemCallFilter=`, `SystemCallErrorNumber=` and `InaccessiblePaths=` do what
  `ProtectClock=yes` and `ProtectKernelLogs=yes` do, in a form that systemd 239
  takes. Those two settings need systemd 245 and 244. A system call that sets a
  clock or reads the kernel log fails with `EPERM`, and the unit hides
  `/proc/kmsg` and `/dev/kmsg`.
- `RestrictSUIDSGID=yes` refuses a set-user-ID or set-group-ID file that the
  agent makes. systemd before 242 ignores it, so on such a host the agent can
  make one in the directories that it writes. The systemd 239 of RHEL 8 has the
  setting.
- `ProtectSystem=strict` keeps the host read-only for the agent. It writes only
  under `/var/lib/osapi/agent`, its key directory `/var/lib/osapi/agent/pki`
  included. Root owns `/var/lib/osapi` with mode 0755, so the agent cannot
  rename a directory of root beside its own.
- `Environment=HOME=` gives each program that the agent runs a home that it can
  write: the state directory of the agent. dnf5 on Fedora writes its state under
  `$HOME/.local/state`. The `osapi` user has no home, and `ProtectHome=yes`
  hides `/home`.

`Slice=osapi.slice` and the lines of `agent.resources.systemd` are last
([Limit the resources](../limits.md)).

The unit is the same for each host. When an enabled behavior reads through a
group, such as `systemd-journal` for the logs, the unit gets
`SupplementaryGroups=` with that group. A behavior cannot declare a group that
gives root, such as `docker`, `disk`, `shadow`, `sudo`, `wheel` or `admin`.

## The units of NATS and the controller

The NATS server, the controller and its signer need no root. Each runs as its
own system user, with the same sandbox as the agent, and writes only its own
state. Thus a bug in one of them cannot read the keys of the others.

| Component  | User               | Config                       | State                       |
| ---------- | ------------------ | ---------------------------- | --------------------------- |
| NATS       | `osapi-nats`       | `/etc/osapi/nats.yaml`       | `/var/lib/osapi/nats`       |
| Controller | `osapi-controller` | `/etc/osapi/controller.yaml` | `/var/lib/osapi/controller` |
| Signer     | `osapi-signer`     | `/etc/osapi/signer.yaml`     | `/var/lib/osapi/signer`     |

The controller runs the code of each extension of the build in its process. Thus
the signer, and not the controller, keeps the controller key, the build key and
the vault keys. The controller asks it for each use, on its socket in
`/run/osapi-signer`, which only the group `osapi-signer` reaches. The controller
has the group, and the signer answers only the user `osapi-controller`. The unit
of the signer has `PrivateNetwork=yes`. Its config is optional: with no file,
the signer runs on the defaults ([The signer](../controller.md#the-signer)).

`osapi install` installs NATS first, then the signer and the controller. For
each component it makes the user and its group, and the group `osapi-admin`. It
writes the config, which the user owns with mode 0600, only when the host does
not have it. With `--tls-credentials`, it also sets the TLS keys of the
credentials in a config that the host has. The unit loads the certificate and
the key with `LoadCredential=`, and systemd gives the copies in
`/run/credentials/<unit>` to the user of the unit only. The install makes the
state directory through descriptors. It refuses a link in the place of a
directory. The unit has each line of the agent's unit, with its own user. The
unit of NATS has `StateDirectory=osapi/nats`. The unit of the controller has
`ReadWritePaths=/var/lib/osapi/controller` and no `StateDirectory=`: at each
start, systemd gives a state directory the mode of the unit. When the group of
the directory is not the group of the unit, systemd also gives each file in it
the group of the unit. This would remove the group `osapi-admin` from the keys
of the controller.

| Path                                  | Owner              | Mode | What it holds                                                  |
| ------------------------------------- | ------------------ | ---- | -------------------------------------------------------------- |
| `/var/lib/osapi/nats`                 | `osapi-nats`       | 0711 | the JetStream store, in `jetstream`                            |
| `/var/lib/osapi/nats/pki`             | `osapi-nats`       | 0711 | `nats.server.key_dir`                                          |
| `/var/lib/osapi/nats/pki/nats-auth`   | `osapi-nats`       | 0700 | the operator, the account and the credentials of each role     |
| `/var/lib/osapi/nats/pki/tls`         | `osapi-nats`       | 0711 | `nats.crt`, mode 0644, and `nats.key`, mode 0600               |
| `/var/lib/osapi/nats/pki/jetstream`   | `osapi-nats`       | 2750 | the key of the JetStream store, with the group `osapi-admin`   |
| `/var/lib/osapi/controller`           | `osapi-controller` | 2711 | the state of the controller; the admin passes through it       |
| `/var/lib/osapi/controller/pki`       | `osapi-controller` | 2750 | `controller.pki.key_dir`, with the group `osapi-admin`         |
| `/var/lib/osapi/controller/nats-auth` | `osapi-controller` | 2750 | the copy of the NATS credentials and signing keys that it uses |
| `/var/lib/osapi/signer`               | `osapi-signer`     | 2750 | the controller key, the build key and each vault key           |

The set-group-ID bit of `controller`, `pki` and `nats-auth` of the controller,
of `signer`, and of `jetstream` of NATS, gives each new file the group
`osapi-admin`. Each key in them has mode 0640, the private keys too, so an admin
runs `osapi pki key get --name controller`,
`osapi pki key get --name vault:default`, `osapi pki key get --name jetstream`,
`osapi controller token generate` and `osapi controller join token create` with
no root. No admin command reads the keys in the `nats-auth` of NATS, so they
stay with NATS.

The controller cannot read the directory of NATS. A client on the host passes
through it to `nats.crt`, its `ca_file`. Only the credentials cross the two
users. In operator mode, NATS makes the credentials of each role at its first
start. `osapi install` waits for them, then, as root, copies the files that the
controller uses into `/var/lib/osapi/controller/nats-auth`, with mode 0640 and
the group `osapi-admin`, and the config of the controller names them. The keys
of the operator and of the account, and `setup.creds`, stay with NATS. Run the
install again after the operator changes.

NATS makes, keeps and switches its own certificate
([2. NATS](../nats.md#osapis-nats)). The controller only signs the record of the
rotation. Thus the unit of the controller has no group of NATS, and writes no
file of NATS. The key of NATS has mode 0600, and never leaves the NATS process.

These are the defaults of the config. Thus a command of the admin on the host,
as root, finds each file with no config.

## Reads

A read runs as `osapi`. A file that only root can read gives no data to a read.
When a read needs such a file, the behavior declares a read step. A read step
writes nothing, and its output has only fixed fields that hold no secret. For
example, `osapi client node user sshkey list` reads the keys of each user in
`/home` through a read step, and gets only the key lines.

## Pending changes and the rescue

The rescue of a pending change runs as root from the unit
`osapi-rescue@<job>.service`. `osapi install` writes the template
`/etc/systemd/system/osapi-rescue@.service`, which holds the command
`osapi agent rescue --wait --job %i`, and the boot unit `osapi-rescue-boot`,
which rolls back each pending change at boot. Root owns the templates. The agent
starts and stops a rescue, and starts a check, only through the broker. The
netconfig behavior declares the three calls:

```text
systemctl start osapi-rescue@<job>.service
systemctl stop osapi-rescue@<job>.service
systemctl start osapi-netplan-check@<job>.service
```

A job ID is a lowercase UUID, and the broker matches it exactly, so a call names
one unit of the two templates and no other unit. dns, interface and route name
the three calls with `UsesCalls`. The sysctl behavior declares the start and the
stop for its own pending changes. The agent sends each call as a call of the
behavior that made the change: netconfig for a change of the network config, and
sysctl for a change of a kernel parameter. On a host where `osapi install` did
not run, the templates do not exist, and a pending change fails before it
changes anything.

The rescue unit is `Type=notify`: it tells systemd that it is ready after it
loaded the job, so `systemctl start` returns only for a rescue that waits, and a
unit that ends at once fails the start and the change does not run. The template
has `Restart=on-failure`, so a rescue that ends with an error runs again. A
rescue that was killed half way is finished by the next run of the unit, and by
the boot unit.

The rescue does not take the old content of a file from the agent. When the
rescue unit starts, before it tells systemd that it is ready, root copies each
file of the behavior, such as `/etc/netplan/osapi-*.yaml`, to
`/var/lib/osapi/privileged/rescue/<job>/before`, a directory that root owns with
mode 0700. The agent changes the files only after that. The rescue puts back
each file from that copy, with mode 0600, or removes a file that the copy does
not have. A conf file of sysctl keeps mode 0644, because the agent reads it. The
agent tells the rescue only which files the change touched, because two pending
jobs can change different files. The rescue accepts only names that match
`osapi-*.yaml` in `/etc/netplan`, or `osapi-*.nmconnection` in
`/etc/NetworkManager/system-connections` on NetworkManager, the files that the
netconfig behavior declares, or `osapi-*.conf` in the directory that
`behaviors.sysctl.dir` names, `/etc/sysctl.d` by default, the files that the
sysctl behavior declares. The rescue reads that setting from the config of the
agent, not from the snapshot. It refuses a link and a file that is not a regular
file. A conf file that the rescue removes does not change the kernel. Thus, for
sysctl, root also reads the value that the kernel has of each key of the change,
and keeps it in the same copy. After it puts the files back, the rescue sets
each key to that value with `sysctl -e -w`. A key that the kernel did not give
gets only its file back. The rescue writes its own files, which are the copy of
the tried config and its outcome, in `/var/lib/osapi/privileged/rescue/<job>`.
Root owns `/var/lib/osapi/privileged` with mode 0711, so the agent can read the
outcome and cannot list or change the directory. The rescue refuses to write
when a directory on the path is a link, is not owned by root, or a group or
other users can write it.

The check of a new config also runs as root, in the unit
`osapi-netplan-check@<job>.service` (`Type=oneshot`,
`osapi agent rescue --check --job %i`). The agent writes the request in its own
directory. The unit reads it without following a link, confines the path as the
rescue does, builds a tree under `/run/osapi/rescue-check`, copies the config
files into it, and runs `netplan generate --root-dir` on the tree. A link among
the config files fails the check: a check that skips a link would check another
config than the one that netplan reads. The start of the unit returns the exit
status of the check. When the check fails, the unit writes the output of the
command in `/run/osapi/rescue-check/<job>.output`: only the lines that name an
`osapi-*.yaml` file, at most 64 KiB, or a fixed summary when no line names one.
That directory is owned by root, so the agent can read the file and cannot write
it. The agent gives the output in the error of the job. Root removes the output
at the next check, after the agent removed its request.

## Root steps in a job

Each call and each step that the broker runs for a job is a step of its own in
the chain of the job. It is a leaf step under the behavior that asked, and its
name starts with `root:`:

```text
managedfile update → root: write /etc/netplan/60-osapi.yaml (changed)
```

A root step shows the requester, the call or the step, its target, whether it
changed the host, its error and its duration. The target is the path that a step
writes, or the program and the arguments of a call. A secret value shows as
`<redacted>`. When the broker refuses a request, the root step fails, and its
error gives the reason.

The root steps show where each other step shows:

- `osapi client job get` shows them in the chain of each host, and with `--json`
  in `responses[].steps`.
- `osapi client job list` counts them in its `CHAIN` column.
- The job view of the UI shows them in the chain of each host.
- The audit entry of the job holds the same chain.

The broker also writes each request to the journal of the host, as
[The root broker](#the-root-broker) says.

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

When the process does not run as the agent's user, as in `osapi agent start` in
a test, each check gives only a warning.

## Ping

`connectivity` does not use the broker. The agent sends the ICMP echo requests
itself, on an ICMP datagram socket, as `osapi`. It runs no `ping` program. Thus
`connectivity` needs no root, no capability and no entry in the enabled list.

Linux gives an ICMP datagram socket only to a group in
`net.ipv4.ping_group_range`. The `50-default.conf` file of systemd sets it to
`0 2147483647`, which is each group, on Debian, Fedora and openSUSE. Ubuntu
keeps the kernel default, `1 0`, which is no group. Thus `osapi install` checks
the range. When the range does not hold the group of `osapi`, it calls
`sysctl create`, which writes
`/etc/sysctl.d/osapi-net.ipv4.ping_group_range.conf` with the smallest range
that holds the range and the group, and applies it. It never makes a range
smaller. `osapi uninstall` calls `sysctl delete`, which removes the file and
runs `sysctl --system`. Thus the range becomes the value of the other files of
sysctl, not a value that the host set only at run time. When the kernel refuses
the socket, the ping fails, and its error names `net.ipv4.ping_group_range`.
osapi does not use root for a ping.

## What this page does not cover

- **A broker for the controller and the NATS server.** They need no root, so
  they have no broker.
- **`command exec`, `command shell` and `docker exec`.** Each runs a command
  that the caller gives, as root, through a privileged step that is root
  equivalent: `run` of `command` and `exec` of `docker`. A command never runs as
  `osapi`. Only a host whose enabled list names `command` runs them, and only
  the admin role has their permissions.
- **The rule for a new behavior.** `osapi dsl behavior spec get` gives the rule
  that a behavior obeys to declare its calls and steps.

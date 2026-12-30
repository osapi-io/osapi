---
sidebar_position: 5.5
title: Limit the resources
---

# Limit the resources of osapi

systemd limits the resources of each component of osapi through cgroups. A
component that has no limit can take all the memory of a small host. Then the
kernel stops it, and the host has no management.

## The slices

| Unit                              | Slice              | Its map                          |
| --------------------------------- | ------------------ | -------------------------------- |
| `osapi-agent.service`             | `osapi.slice`      | `agent.resources.systemd`        |
| `osapi-controller.service`        | `osapi.slice`      | `controller.resources.systemd`   |
| `osapi-nats.service`              | `osapi.slice`      | `nats.resources.systemd`         |
| `osapi-signer.service`            | `osapi.slice`      | none                             |
| `osapi-privileged@.service`       | `osapi-work.slice` | `agent.broker.resources.systemd` |
| the transient units of the broker | `osapi-work.slice` | `agent.broker.resources.systemd` |

`osapi install` writes the two slices. The broker reads no config. Thus its map
is a key of the agent, and the install writes it on `osapi-work.slice`. The
limits of that slice apply to the broker and to each call and step that it runs,
together. systemd makes `osapi-work.slice` a child of `osapi.slice`, because of
the dash in its name.

A workload that a behavior deploys, such as a service or a container, does not
run in these slices. It has its own limits.

## Set a limit

Each map has the resource directives of systemd and their values. Set it in the
config of the component, or for a cluster in the cluster file:

```yaml
nats:
  resources:
    systemd:
      MemoryHigh: 1G
      CPUWeight: 100
    gomemlimit_percent: 90
```

```yaml
config:
  nats:
    nats.resources.systemd: { MemoryHigh: 1G, CPUWeight: 100 }
```

Then run `sudo osapi install`, or `osapi cluster apply`. Each map is empty by
default, and sets no limit.

| Directive                                                            | Value                                                                    |
| -------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `MemoryMin`, `MemoryLow`, `MemoryHigh`, `MemoryMax`, `MemorySwapMax` | bytes, with `K`, `M`, `G` or `T`, a percent of the memory, or `infinity` |
| `CPUWeight`, `StartupCPUWeight`, `IOWeight`, `StartupIOWeight`       | a weight from 1 to 10000                                                 |
| `TasksMax`                                                           | a count, or `infinity`                                                   |
| `LogRateLimitBurst`                                                  | a count                                                                  |
| `LogRateLimitIntervalSec`                                            | seconds, or a number with `us`, `ms`, `s`, `min` or `h`                  |

The map refuses each other directive, such as `ExecStart` or `User`, because it
changes what the unit runs or its sandbox. It also refuses a value that is not
of the type of its directive, and a value with a line break.
`osapi config validate`, `osapi cluster validate` and the install show each
refusal.

When a map sets `MemoryHigh`, the install sets `GOMEMLIMIT` of the component to
`<component>.resources.gomemlimit_percent` of it, 90 by default. Thus the
garbage collector of Go frees memory before the kernel slows the process. A
percent of the memory is a percent of `memory.total` of gohai. `0` sets no
`GOMEMLIMIT`.

## Check a limit

The install runs `systemd-analyze verify` on each unit and each slice, before it
writes them. A unit that systemd refuses stops the install, and the host keeps
its units.

After the restart, the install reads each directive back with `systemctl show`.
`osapi install --json` has the result in `limits`, and the audit log has the
entry `install.limits`:

```json
{
  "limits": [
    {
      "unit": "osapi-nats.service",
      "directive": "MemoryHigh",
      "set": "1G",
      "read": "1073741824"
    },
    {
      "unit": "osapi-work.slice",
      "directive": "IOWeight",
      "set": "200",
      "read": "200",
      "differs": "the host has no io controller"
    }
  ]
}
```

A directive that systemd does not apply as set has `differs`: systemd reads
another value back, the systemd of the host does not have the directive, or the
host has no cgroup controller for it. The heartbeat of each component then
reports the condition `LimitsDiffer`, with each such directive in its reason.
`osapi client health status` and the agent page show it.

The registration of each component has its limits. Its metrics have the gauge
`osapi_resource_limit`, with the labels `unit` and `directive`: the value that
the install read back.

## See the limits of a host

[`osapi client agent get`](../usage/cli/client/agent/get.md) shows the limits of
the host, and the page of the agent in the UI has them in its Limits section.
The API computes each value, so the CLI and the UI show the same rows. `--json`
has them in `limits`:

```bash
osapi client agent get --hostname web-01 --json
```

- `directives` has each directive of each component on the host: the agent,
  `osapi-work.slice` as the component `broker`, and each controller and NATS
  server on the host. Each row has `set`, `read`, `differs` and `no_effect`.
- `no_effect` tells why the kernel does nothing with a directive that systemd
  takes:

  | Directives                                              | No effect when                       |
  | ------------------------------------------------------- | ------------------------------------ |
  | `MemoryMin`, `MemoryLow`, `MemoryHigh`, `MemorySwapMax` | the host has cgroup v1 or hybrid     |
  | `IOWeight`, `StartupIOWeight`                           | a disk has no `bfq` and no `io.cost` |

  On cgroup v1, systemd applies `MemoryMax`, `CPUWeight` and `IOWeight` as
  `MemoryLimit`, `CPUShares` and `BlockIOWeight`. A disk has `io.cost` when
  `/sys/fs/cgroup/io.cost.qos` has `enable=1` for it.

- `slice` is the use of `osapi.slice`: the memory now and at its peak, its
  tasks, the CPU time, and the bytes that it read and wrote. It counts each
  component.
- `pressure` is the pressure stall information (PSI) of the host.
- A host with no cgroups, such as macOS, has `applies` false and `reason`.
- A systemd host whose agent reports no cgroup facts, because
  `agent.facts.disabled` has `cgroup` or the read failed, has `applies` true,
  its directives and `reason`. It has no `no_effect`, `slice` or `pressure`.

The agent reads these facts with its other facts, each `agent.facts.interval`.
Each host of `osapi client agent list --json` has `limit_conditions`: each
`LimitsDiffer` and `LimitsNear` that holds on the host, of its agent and of each
controller and NATS server on it, with the component. The Agents page has a
Limits chip, which lists the hosts with one. Thus a host whose NATS nears a cap
is in the list, also when its agent has no such condition.

## A component near a cap

The condition `LimitsNear` holds while a component is near a cap of its unit:

| Check                                                                                   | Key, and its default                      |
| --------------------------------------------------------------------------------------- | ----------------------------------------- |
| the RSS of the process is at the percent or more of `MemoryHigh` or `MemoryMax`         | `<component>.resources.near_percent`: 90  |
| for the agent, the PSI `some` of the last 60 seconds of a resource of the host is at it | `agent.conditions.pressure_threshold`: 20 |

A value of 0 turns the check off. The check uses the RSS, not `memory.current`,
because `memory.current` counts the page cache, which the kernel takes back
first. `osapi client health status` and the agent page show the condition.

The metrics of the agent have the use of each slice under the root of the
cgroups and the PSI of the host:
[Metrics](observe/metrics.md#application-metrics-reference).

## The memory and the disk of NATS

The settings of JetStream do not cap the Go heap of NATS. `max_memory_store`
caps only the streams with memory storage, and the streams of osapi use file
storage. Thus the cap of the memory of NATS is `MemoryHigh` of
`nats.resources.systemd`, with `GOMEMLIMIT`. Two keys of NATS cap the rest:

| Key                                    | Default | What it caps                                                                             |
| -------------------------------------- | ------- | ---------------------------------------------------------------------------------------- |
| `nats.server.max_pending`              | 64 MiB  | the memory that NATS keeps for each connection that reads too slowly                     |
| `nats.server.jetstream.max_file_store` | 0       | the bytes of the store in `store_dir`; 0 is 75 percent of the free disk, as NATS sets it |

Each is a flag of `osapi nats start`, such as `--nats-server-max-pending`.
JetStream refuses a stream or a bucket whose `max_bytes` the store has no room
for.

## The journal

On systemd 245 or later, the units of the agent, the controller, the signer and
NATS have `LogNamespace=osapi`. journald keeps the logs of the namespace apart,
with caps of their own, so the logs of osapi do not take the place of the other
logs of the host. Read them with the namespace:

```bash
journalctl --namespace osapi -u osapi-agent
osapi client node log list --unit osapi-agent.service
```

The log behavior reads the namespace for a unit of osapi. The rescue and the
broker log into the default journal. systemd 239, as RHEL 8 has it, has no
namespace, and each unit logs into the default journal there.

`LogRateLimitIntervalSec` and `LogRateLimitBurst` of a map cap the rate of the
logs of a component.

## A host with no systemd

macOS has launchd, which has no cgroups. A map on a host with no systemd sets no
limit, and the condition `LimitsDiffer` names its key.

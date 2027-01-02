# Agent lifecycle

osapi agents report **node conditions** that compare values with limits. You can
also **drain and cordon** an agent cleanly for maintenance. The two features
come from the node management of Kubernetes.

## Node conditions

A condition is a boolean that compares a value with a limit. The agent
calculates the conditions at each heartbeat (10 seconds). They show if something
is wrong. The operator does not need to read the raw metrics.

| Condition              | Default Threshold                          | Data Source      |
| ---------------------- | ------------------------------------------ | ---------------- |
| `MemoryPressure`       | Memory used > 90%                          | Heartbeat memory |
| `HighLoad`             | Load1 > 2x CPU count                       | Heartbeat load   |
| `DiskPressure`         | Any disk > 90% used                        | Heartbeat disk   |
| `DrainStuck`           | A drain waits for its consumers > 1m       | Drain            |
| `ConsumersUnavailable` | A job consumer cannot be made or bound     | Job consumers    |
| `KeyMismatch`          | The agent's keys are not the admitted keys | The controller   |
| `FactsIncomplete`      | A gohai extension has no full fact         | Facts            |
| `LimitsDiffer`         | systemd does not apply a limit as set      | The install      |
| `LimitsNear`           | RSS >= 90% of a cap, or PSI some60 >= 20%  | Process, facts   |

The agent evaluates each condition at each heartbeat, and keeps:

- **Reason**: an explanation for a person, for example "memory 94% used,
  15.1/16.0 GB"
- **LastTransitionTime**: the last time that the condition started or stopped

`DrainStuck` holds while a drain waits for the consumers of the agent to stop
for more than one minute. While it holds, the agent stays `Draining` and does
not change to `Cordoned`. The agent logs a warning and continues to wait.

`ConsumersUnavailable` holds while a JetStream consumer of the agent does not
run, for example when the stream has its maximum number of consumers. The reason
gives the number of consumers and the error of one of them. The agent logs the
error and tries again each 10 seconds. While the condition holds, the agent can
miss jobs, and a broadcast can show a `timeout` row for it.

`FactsIncomplete` holds while the last facts of the agent do not have the full
fact of a gohai extension: the extension failed, its fact is partial, or its
fact is larger than 64 KiB. The reason names each such extension with its status
(`failed`, `partial` or `too large`) and its error. An extension that needs root
for a read can give a partial or a failed fact, because the agent runs gohai as
the user `osapi`.
[Facts of gohai extensions](../features/node/system-facts.md#facts-of-gohai-extensions)
tells which facts the agent keeps.

`LimitsDiffer` holds while a resource limit of the unit of the agent, or of
`osapi-work.slice`, is not as its map sets it. After the restart, the install
reads each limit back with `systemctl show`. A limit differs when systemd reads
another value back, when the systemd of the host does not have the directive, or
when the host has no cgroup controller for it. The condition also holds while a
map sets a directive on a host with no systemd. The reason names each one. The
controller and NATS report the same condition for their own units
([Limit the resources](../operate/limits.md)).

`LimitsNear` holds while the RSS of the process of the agent is
`agent.resources.near_percent` (90) or more of `MemoryHigh` or `MemoryMax` of
its unit, as systemd read it back. It also holds while the PSI `some` of the
last 60 seconds of the CPU, the memory or the IO of the host is
`agent.conditions.pressure_threshold` (20) or more. The reason names each cap
and each pressure, with the numbers. The controller and NATS report the RSS part
for their own units, with their own `near_percent`
([A component near a cap](../operate/limits.md#a-component-near-a-cap)).

`KeyMismatch` is the one condition that the controller sets, not the agent. It
holds while the fingerprint of the keys that the agent reports is not the
fingerprint that the controller admitted for its machine, for example after the
agent made new keys in a different key directory. The controller refuses each
result that the agent signs, so each job to the agent fails. The agent then
shows `Refused`, not `Ready`. The reason gives both fingerprints. The first
result that a controller refuses from a machine is a `refused` event on the
timeline of the agent. It is also an `agent.refuse` entry in the audit log. The
controllers write them one time for each admitted key of the machine, also when
there are two or more controllers. A `--target` with the hostname of the agent
says why no work goes to it, not that the agent is not found. Remove the
machine's admission and let it join again, or give the agent back its admitted
keys.

The API and the CLI show only the conditions that hold now. A condition that
does not hold is not in the answer. The notifier uses the full list of the
agent, so it also sees when a condition stops.

### CLI display

`agent list` shows the conditions that hold in the CONDITIONS column:

```
HOSTNAME  MACHINE ID  STATE  CONDITIONS                LABELS  AGE    LOAD            OS            VERSION
web-01    m-1         Ready  HighLoad, MemoryPressure          3d 4h  4.12 3.90 3.71  Ubuntu 24.04  v1.4.0
web-02    m-2         Ready  -                                 12h    0.31 0.28 0.25  Ubuntu 24.04  v1.4.0
db-01     m-3         Ready  DiskPressure                      5d     1.22 1.10 1.05  Ubuntu 24.04  v1.3.2
```

The VERSION column is the build of each agent. During an upgrade, it shows which
agents run the new build. The STATE column is the scheduling state: `Ready`,
`Draining`, `Cordoned` or `Pending`.

`agent get` shows each condition that holds, with its reason:

```
Conditions (2):
  TYPE            REASON                                SINCE
  MemoryPressure  memory 94% used (15.1/16.0 GB)        2m
  HighLoad        load 4.12, threshold 4.00 for 2 CPUs  5m
```

### Configuration

Set the limits in `osapi.yaml`:

<!-- osapi:config agent.conditions -->

| Key                                          | Type  | Default | Environment                                        | Description                                                                                                                                                                |
| -------------------------------------------- | ----- | ------- | -------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `agent.conditions.memory_pressure_threshold` | int   | `90`    | `OSAPI_AGENT_CONDITIONS_MEMORY_PRESSURE_THRESHOLD` | Memory pressure threshold (percent used).                                                                                                                                  |
| `agent.conditions.high_load_multiplier`      | float | `2`     | `OSAPI_AGENT_CONDITIONS_HIGH_LOAD_MULTIPLIER`      | High load multiplier (load1 / cpu_count).                                                                                                                                  |
| `agent.conditions.disk_pressure_threshold`   | int   | `90`    | `OSAPI_AGENT_CONDITIONS_DISK_PRESSURE_THRESHOLD`   | Disk pressure threshold (percent used).                                                                                                                                    |
| `agent.conditions.pressure_threshold`        | int   | `20`    | `OSAPI_AGENT_CONDITIONS_PRESSURE_THRESHOLD`        | The percent of the last 60 seconds in which a task of the host stalled on the CPU, the memory or the IO (PSI some avg60) at which the agent sets the condition LimitsNear. |

<!-- /osapi:config -->

## Agent drain

A drain removes an agent cleanly from the agents that get jobs, for maintenance.
The process continues to run. If an agent stops without a drain, it goes from
the registry, and that looks the same as a crash.

### State machine

Agents have an explicit scheduling state with three values:

```mermaid
flowchart LR
    R[Ready] -->|drain| D[Draining]
    D -->|running jobs done| C[Cordoned]
    C -->|undrain| R
    D -->|undrain| R
```

| State      | Meaning                                         |
| ---------- | ----------------------------------------------- |
| `Ready`    | Accepts and processes jobs (default)            |
| `Draining` | Completes its running jobs, accepts no new jobs |
| `Cordoned` | Fully drained and idle, accepts no jobs         |

### How it works

1. The operator runs `osapi client agent drain --hostname web-01`.
1. The API writes a `drain.<machine ID>` key to the reconcile bucket, which only
   the controller writes.
1. The agent finds the drain flag in 10 seconds.
1. The agent changes to `Draining` and **stops its NATS JetStream
   subscriptions**. Thus it gets no new jobs.
1. The running jobs continue until they are complete.
1. When all running jobs are complete, the state changes to `Cordoned`.
1. The operator runs `osapi client agent undrain --hostname web-01`.
1. The API deletes the drain key. The agent subscribes again and changes to
   `Ready`.

```mermaid
sequenceDiagram
    participant O as Operator
    participant C as Controller
    participant N as NATS
    participant A as Agent

    O->>C: osapi client agent drain --hostname web-01
    C->>N: write drain.<machine ID> in reconcile, and a drain event
    A->>N: read the drain flag, each 10 seconds
    A->>A: stop taking jobs, finish the running ones
    A->>N: timeline event cordoned
    O->>C: osapi client agent undrain --hostname web-01
    C->>N: delete drain.<machine ID>, and an undrain event
    A->>N: read no flag, take jobs again
```

### Cordon of an upgrade

The Cluster reconciler cordons a host before it replaces the binary of its
agent. It writes the drain flag with the value `upgrade`. A cordon is not a
drain: the agent keeps its subscriptions, and takes only the jobs of the system,
which no API token made, such as the `install update`.

1. The agent finds the flag in 10 seconds, and changes to `Draining`.
1. It skips each job that a person sends to it, with the error
   `the host is cordoned for its upgrade`. It gives back each job of `_any`, so
   that a different agent runs it.
1. When the jobs that ran before the cordon are complete, the state changes to
   `Cordoned`. The reconciler then sends the `install update`.
1. When the jobs are not complete in `controller.cluster.quiet_timeout`, the
   reconciler also sends the `install update`. The stop of the old agent waits
   for the jobs, and the reconciler waits for the new agent while the old one
   runs a job.
1. When the new agent runs, the reconciler deletes the flag, and waits until the
   agent is `Ready`. The agent then takes each job again.

The timeline has the events `cordon`, `cordoned` and `uncordon`. A drain of a
person stays after the upgrade. A drain of a person while the agent is cordoned
stops its subscriptions, as each drain does. A flag `upgrade` that a stop of the
controller or a failed uncordon left is a cordon too: the next update of the
host deletes it, and the next upgrade takes it as its own.

### Stop

A stop of the agent, such as `systemctl stop osapi-agent` or the restart of an
upgrade, does these steps:

1. The agent writes the timeline event `stopped`, and takes no new job.
1. It waits for the jobs that run, up to `agent.shutdown_timeout`, 35 minutes by
   default. The default is longer than the longest privileged step, the 30
   minutes of a package write. A job that ends sends its answer.
1. A job that still runs at the end is cut. The agent writes the marker
   `cut.<job>.<machine ID>` in the jobs bucket. The controller writes the audit
   entry `job.cut`, with the actor `agent`, and counts the job in
   `osapi_jobs_cut_total`. NATS gives the message of the job to the next start
   of the agent.
1. The agent stops its loops and deletes its registration.

The install gives the unit of the agent a `TimeoutStopSec` that is one minute
longer than `agent.shutdown_timeout`, so systemd does not kill the agent before
it cuts its jobs.

### Timeline

The agent records each change of state as an event in the state KV bucket
(`agent-state`, no TTL), under its machine ID. It only adds events, and does not
change them. A rename keeps the timeline, and each event keeps the hostname that
the agent had then. Each event names its actor, who made it, and its message
says only what happened. `agent get` shows all the changes:

```
Timeline:
  TIMESTAMP              EVENT                 BY                     HOSTNAME  MESSAGE
  2026-03-05 09:58:10    enrollment_requested  agent d530664e...      web-01    asked to be admitted, fingerprint SHA256:9f86d0...
  2026-03-05 09:58:10    admitted              join-token 1a2b3c4d    web-01    admitted
  2026-03-05 09:58:11    started               agent d530664e...      web-01    started, version v1.4.0
  2026-03-05 10:00:00    drain                 user ops@example.com   web-01    drain requested
  2026-03-05 10:05:23    cordoned              agent d530664e...      web-01    All jobs completed
  2026-03-05 12:00:00    undrain               user ops@example.com   web-01    undrain requested
```

The kind of an actor is one of these, with its name:

| Kind         | Name                                                                        |
| ------------ | --------------------------------------------------------------------------- |
| `user`       | the subject of the token of the request through the API                     |
| `join-token` | the ID of the join token that admitted the machine, which is not its secret |
| `system`     | what in osapi acted: `auto_admit`, `delete_after` or `controller`           |
| `reconciler` | the principal of the reconciler, such as `reconciler:cluster`               |
| `agent`      | the machine ID of the agent that reported the change                        |

The timeline also has the lifecycle of the machine. The controller writes each
decision of admission, and the agent writes its own start and stop:

| Event                  | Written by | Message                                                                                        |
| ---------------------- | ---------- | ---------------------------------------------------------------------------------------------- |
| `enrollment_requested` | controller | the fingerprint of the request: the first request, or one with a new key                       |
| `admitted`             | controller | `admitted`                                                                                     |
| `rejected`             | controller | the reason                                                                                     |
| `revoked`, `deleted`   | controller | for `deleted` by `delete_after`, when the controller last saw the agent                        |
| `refused`              | controller | why the controller refused a result of the agent                                               |
| `hostname_changed`     | controller | the old and the new hostname                                                                   |
| `drain`, `undrain`     | both       | `drain requested` or `undrain requested` from the API, then the agent's own event when it acts |
| `started`, `stopped`   | agent      | its version, at a start                                                                        |
| `config_applied`       | agent      | the version of its config and its labels, when the labels changed                              |
| `labels_changed`       | agent      | the old and the new labels, from `agent.labels` at a start                                     |
| `os_changed`           | agent      | the old and the new OS and version, such as after an upgrade                                   |
| `address_changed`      | agent      | the old and the new IPv4 address of the interface of the default route                         |
| `condition_started`    | agent      | the condition and its reason, such as `MemoryPressure: 92% used`                               |
| `condition_cleared`    | agent      | the condition                                                                                  |
| `oom_killed`           | agent      | the workload that the kernel stopped for memory, such as `container web`                       |

The agent compares each heartbeat and each facts report with the one before.
After a start, the one before is the registration and the facts that the buckets
still hold, so a change while the agent was down, such as an OS upgrade, is an
event. An agent with no report before has no change events: its first heartbeat
is where the comparison starts. A change of the labels that the controller's
config makes is in `config_applied`, so it has no `labels_changed` of its own.

At each facts report, the agent also reads the units of systemd through gohai,
and the containers of docker as root, through the read step `containers` of the
docker behavior. The agent is in no group that reaches the socket of docker. A
container with `oom_killed: true`, or a unit whose last run ended with the
result `oom-kill`, such as `unit osapi-app.service`, is an `oom_killed` event
when the read before did not have it. The first read after a start is where the
comparison starts. A read that failed in full or in part, such as a
`docker inspect` that fails, is no comparison. The agent compares each runtime
on its own, so a failed read of docker keeps the units, and a failed read of the
units keeps the containers. A workload that starts again before the next facts
report has no event, because docker and systemd clear the kill when it starts.

The state of the agent comes from the latest drain event (`drain`, `cordoned`,
`undrain`). A lifecycle event after a drain does not end the drain.

### CLI commands

```bash
osapi client agent drain --hostname web-01     # start draining
osapi client agent undrain --hostname web-01   # resume accepting jobs
```

The two commands return the current state and a confirmation message.

## Permissions

The [agent](../reference/endpoints/fleet/agent.md) and
[admission](../reference/endpoints/fleet/admission.md) reference pages give the
permission of each method.

## Related

- [Agent CLI Reference](../usage/cli/client/agent/agent.mdx): agent fleet
  commands
- [Node Management](../features/node/node-management.md): node queries via the
  job system
- [Job System](../features/platform/job-system.md): how async job processing
  works
- [Configuration](../operate/plan.md#the-config-file): full configuration
  reference

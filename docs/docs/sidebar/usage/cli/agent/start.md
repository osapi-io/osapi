# Start

Start the node agent.

The agent connects to NATS and subscribes to the job streams. It processes each
job when the job arrives. It uses a provider for its platform to run each
operation, for example node status, DNS queries and ping.

```bash
osapi agent start [flags]
```

## Examples

```bash
osapi agent start
osapi agent start --agent-max-jobs 20
```

## Result

The command prints:

```ansi
$ osapi agent start
[2m10:00AM[0m [92mINF[0m starting node agent [2mcomponent=[0magent [2msubsystem=[0magent
[2m10:00AM[0m [92mINF[0m agent configuration [2mcomponent=[0magent [2msubsystem=[0magent [2mmachine_id=[0meccbc87e4b5ce2fe28308fd9f2a7baf3 [2mhostname=[0mweb-03 [2mmax_jobs=[0m10 [2mlabels=[0mmap[group:web.dev.us-east]
[2m10:00AM[0m [92mINF[0m registered in agent registry [2mcomponent=[0magent [2msubsystem=[0magent.heartbeat [2mmachine_id=[0meccbc87e4b5ce2fe28308fd9f2a7baf3 [2mhostname=[0mweb-03 [2mkey=[0magents.eccbc87e4b5ce2fe28308fd9f2a7baf3
[2m10:00AM[0m [92mINF[0m node agent started successfully [2mcomponent=[0magent [2msubsystem=[0magent
[2m10:00AM[0m [92mINF[0m metrics server started [2mcomponent=[0magent [2msubsystem=[0mmetrics [2maddr=[0m0.0.0.0:9091
[2m10:00AM[0m [92mINF[0m http(s) server started [2mcomponent=[0magent [2msubsystem=[0mmetrics [2maddress=[0m[::]:9091
```

With `--json`, the command prints:

```json
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"starting node agent","component":"agent","subsystem":"agent"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"agent configuration","component":"agent","subsystem":"agent","machine_id":"eccbc87e4b5ce2fe28308fd9f2a7baf3","hostname":"web-03","max_jobs":10,"labels":{"group":"web.dev.us-east"}}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"registered in agent registry","component":"agent","subsystem":"agent.heartbeat","machine_id":"eccbc87e4b5ce2fe28308fd9f2a7baf3","hostname":"web-03","key":"agents.eccbc87e4b5ce2fe28308fd9f2a7baf3"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"node agent started successfully","component":"agent","subsystem":"agent"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"metrics server started","component":"agent","subsystem":"metrics","addr":"0.0.0.0:9091"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"http(s) server started","component":"agent","subsystem":"metrics","address":"[::]:9091"}
```

## Flags

| Flag                                  | Description                                                                                                                                                                                                                                                                                                                        | Default                  |
| ------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ |
| `--agent-consumer-ack-wait`           | Time to wait for an ACK before redelivering (agent.consumer.ack_wait)                                                                                                                                                                                                                                                              | `2m`                     |
| `--agent-consumer-back-off`           | Backoff durations between redelivery attempts (agent.consumer.back_off)                                                                                                                                                                                                                                                            | `[30s,2m,5m,15m,30m]`    |
| `--agent-consumer-inactive-threshold` | How long a job consumer can be idle before NATS removes it (Go duration). Empty keeps it (agent.consumer.inactive_threshold)                                                                                                                                                                                                       | `24h`                    |
| `--agent-consumer-max-ack-pending`    | Maximum outstanding unacknowledged messages (agent.consumer.max_ack_pending)                                                                                                                                                                                                                                                       | `1000`                   |
| `--agent-consumer-max-deliver`        | Maximum redelivery attempts before sending to DLQ (agent.consumer.max_deliver)                                                                                                                                                                                                                                                     | `5`                      |
| `--agent-consumer-max-waiting`        | Most pull requests that wait at one time on the consumer that each agent shares for the jobs to any agent: one for each agent. NATS refuses a pull request past it. The consumer keeps the highest value of the agents: a higher value makes the consumer again, and a lower value does not change it (agent.consumer.max_waiting) | `10000`                  |
| `--agent-consumer-replay-policy`      | Replay policy: 'instant' or 'original' (agent.consumer.replay_policy)                                                                                                                                                                                                                                                              | `instant`                |
| `--agent-hostname`                    | Agent hostname for direct routing. Defaults to the system hostname when empty (agent.hostname)                                                                                                                                                                                                                                     |                          |
| `--agent-max-jobs`                    | The most jobs of each kind, reads or changes, that the agent runs at the same time. Its own job consumer and the consumer of _any that each agent shares take their jobs of a kind from one limit (agent.max_jobs)                                                                                                                 | `10`                     |
| `--agent-nats-client-name`            | Client name sent to NATS for identification (agent.nats.client_name)                                                                                                                                                                                                                                                               | `osapi-agent`            |
| `--agent-nats-urls`                   | The NATS servers to connect to, each nats://host:port or tls://host:port: one, or each server of a cluster. Each has the same scheme, tls:// goes with tls.enabled, and none has a user or a password: the credentials are in auth (agent.nats.urls)                                                                               | `[tls://localhost:4222]` |

## Global flags

| Flag                        | Description                                                                                                                                                                                                                                                                                                                                                                     | Default                                                                                   |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `-d, --debug`               | Enable or disable debug mode                                                                                                                                                                                                                                                                                                                                                    |                                                                                           |
| `--directory-writes`        | The write allowlist of directory: the trees, as path.Match patterns that end in /\*\*, of each path that a request writes or removes. The steps of directory, the sandbox of their unit and their AppArmor profile hold the default, so a list here can only be shorter (behaviors.directory.writes)                                                                            | `[/etc/**,/opt/**,/srv/**,/usr/local/etc/**,/usr/local/share/**,/var/lib/**,/var/www/**]` |
| `--file-writes`             | The write allowlist of file: the trees, as path.Match patterns that end in /\*\*, of each path that a request writes or removes. The steps of file, the sandbox of their unit and their AppArmor profile hold the default, so a list here can only be shorter (behaviors.file.writes)                                                                                           | `[/etc/**,/opt/**,/srv/**,/usr/local/etc/**,/usr/local/share/**,/var/lib/**,/var/www/**]` |
| `-j, --json`                | Enable JSON output                                                                                                                                                                                                                                                                                                                                                              |                                                                                           |
| `--managedfile-free-disk`   | The free disk, in bytes, that the agent keeps when it stages a file, and that the copy step keeps when it copies one: the agent gives it to the step (behaviors.managedfile.free_disk)                                                                                                                                                                                          |                                                                                           |
| `--managedfile-max-size`    | The largest file that the agent writes, in bytes (behaviors.managedfile.max_size)                                                                                                                                                                                                                                                                                               |                                                                                           |
| `--managedfile-max-staged`  | The most staged files at one time. A write that needs one more fails (behaviors.managedfile.max_staged)                                                                                                                                                                                                                                                                         | `4`                                                                                       |
| `--managedfile-staging`     | The directory in /var/lib/osapi/agent where the agent puts a file that is larger than 48 KiB, for the copy step to copy as root. Mount a larger disk there to stage larger files. The install writes it into the unit of the root broker, which names it to the copy step, and the agent does not start when the broker names another directory (behaviors.managedfile.staging) | `/var/lib/osapi/agent/staging`                                                            |
| `--managedfile-stale-after` | The age (Go duration) after which the agent removes a staged file: when it starts, and before it stages a file (behaviors.managedfile.stale_after)                                                                                                                                                                                                                              | `1h`                                                                                      |
| `-f, --osapi-file`          | Path to config file; without one at the default path, osapi runs on the defaults                                                                                                                                                                                                                                                                                                | `/etc/osapi/osapi.yaml`                                                                   |
| `--service-journal-lines`   | How many of the newest lines of the journal of the unit the error of a service that did not stay up has (behaviors.service.journal_lines)                                                                                                                                                                                                                                       | `10`                                                                                      |
| `--service-settle`          | How long a start or a restart of a service watches it after systemctl returns (Go duration). A service that fails in that time fails the action, with its state and the newest lines of its journal. 0s turns the watch off (behaviors.service.settle)                                                                                                                          | `2s`                                                                                      |
| `--sysctl-dir`              | Directory the agent writes osapi's kernel parameter files to, one osapi-&lt;key&gt;.conf per key (behaviors.sysctl.dir)                                                                                                                                                                                                                                                         | `/etc/sysctl.d`                                                                           |

[Output](../output.md) tells how the result is printed, and what `--json` gives.

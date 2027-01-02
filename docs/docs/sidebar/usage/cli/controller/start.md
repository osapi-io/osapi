# Start

Start the controller.

The controller serves the REST API, writes its heartbeat, and watches conditions
to send notifications.

```bash
osapi controller start [flags]
```

## Examples

```bash
osapi controller start
osapi controller start --controller-api-port 9000
```

## Result

The command prints:

```ansi
$ osapi controller start
[2m10:00AM[0m [92mINF[0m CORS not configured, cross-origin browser requests will be refused [2mcomponent=[0mcontroller [2msubsystem=[0mcontroller.api [2mconfigure=[0mcontroller.api.security.cors.allow_origins
[2m10:00AM[0m [92mINF[0m embedded UI enabled [2mcomponent=[0mcontroller [2mpath=[0m/
[2m10:00AM[0m [92mINF[0m took the lease of a reconciler [2mcomponent=[0mcontroller [2msubsystem=[0mcontroller.reconciler [2mname=[0mconditions
[2m10:00AM[0m [92mINF[0m metrics server started [2mcomponent=[0mcontroller [2msubsystem=[0mmetrics [2maddr=[0mlocalhost:9090
[2m10:00AM[0m [92mINF[0m http(s) server started [2mcomponent=[0mcontroller [2msubsystem=[0mmetrics [2maddress=[0m127.0.0.1:9090
[2m10:00AM[0m [92mINF[0m starting server [2mcomponent=[0mcontroller [2msubsystem=[0mcontroller.api
[2m10:00AM[0m [92mINF[0m http(s) server started [2mcomponent=[0mcontroller [2msubsystem=[0mcontroller.api [2maddress=[0m[::]:8080
[2m10:00AM[0m [92mINF[0m registered in component registry [2mcomponent=[0mcontroller [2msubsystem=[0mcontroller.heartbeat [2mhostname=[0mweb-03 [2mtype=[0mcontroller [2mkey=[0mcontroller.web-03
```

With `--json`, the command prints:

```json
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"CORS not configured, cross-origin browser requests will be refused","component":"controller","subsystem":"controller.api","configure":"controller.api.security.cors.allow_origins"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"embedded UI enabled","component":"controller","path":"/"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"took the lease of a reconciler","component":"controller","subsystem":"controller.reconciler","name":"conditions"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"metrics server started","component":"controller","subsystem":"metrics","addr":"localhost:9090"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"http(s) server started","component":"controller","subsystem":"metrics","address":"127.0.0.1:9090"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"starting server","component":"controller","subsystem":"controller.api"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"http(s) server started","component":"controller","subsystem":"controller.api","address":"[::]:8080"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"registered in component registry","component":"controller","subsystem":"controller.heartbeat","hostname":"web-03","type":"controller","key":"controller.web-03"}
```

## Flags

| Flag                                        | Description                                                                                                                                                                                                                                                                                                                                                                                   | Default |
| ------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--controller-api-port`                     | Port the REST API server listens on (controller.api.port)                                                                                                                                                                                                                                                                                                                                     | `8080`  |
| `--controller-audit-batch`                  | The most audit entries in one delivery to a sink (controller.audit.batch)                                                                                                                                                                                                                                                                                                                     | `100`   |
| `--controller-audit-behind`                 | The backlog of a sink, in entries, at which the controller sets the condition AuditSinkBehind (controller.audit.behind)                                                                                                                                                                                                                                                                       | `1000`  |
| `--controller-audit-retry-max`              | The longest wait after a delivery to a sink that failed (Go duration) (controller.audit.retry_max)                                                                                                                                                                                                                                                                                            | `5m`    |
| `--controller-audit-retry-min`              | The wait after the first delivery to a sink that failed (Go duration). It doubles after each failure (controller.audit.retry_min)                                                                                                                                                                                                                                                             | `1s`    |
| `--controller-audit-store-timeout`          | The longest wait for the audit log to store one entry (Go duration). A request that changes something gets its answer after the log stores its entry. When the log does not store it in this time, the controller keeps the entry, tries it again after each store_timeout, and refuses each request that changes something with 503 until the log stores it (controller.audit.store_timeout) | `5s`    |
| `--controller-audit-timeout`                | The longest time of one delivery to a sink (Go duration). When a controller stops, a different controller continues the delivery after three times this (controller.audit.timeout)                                                                                                                                                                                                            | `10s`   |
| `--controller-audit-wait`                   | How long one read of the audit stream for a sink waits for a new entry (Go duration) (controller.audit.wait)                                                                                                                                                                                                                                                                                  | `1s`    |
| `--controller-cluster-quiet-timeout`        | How long the Cluster reconciler waits, as a Go duration, for the jobs that run on a host that it drained for its upgrade, before it sends the install update. The stop of the agent then waits for each job that still runs, up to agent.shutdown_timeout (controller.cluster.quiet_timeout)                                                                                                  | `5m`    |
| `--controller-extensions-separate-approver` | Refuse an approval of an extension by the subject that asked for the signature of the build, so that a second admin approves it. Off by default, because a fleet with one admin cannot then sign a build with an extension (controller.extensions.separate_approver)                                                                                                                          |         |
| `--controller-pki-name-grace-period`        | How old the record of a name that no admitted machine has must be before the stale-machine reconciler frees it, as a Go duration. A join, an admit or a rename writes its admitted record in this time after it claims the name (controller.pki.name_grace_period)                                                                                                                            | `5m`    |
| `--controller-secrets-timeout`              | The longest that the controller waits for a vault to answer the read of its health at each heartbeat, as a Go duration. A vault that does not answer in this time sets the condition VaultUnreachable of the controller (controller.secrets.timeout)                                                                                                                                          | `3s`    |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.

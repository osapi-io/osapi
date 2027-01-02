# Metrics

Each osapi component has a `/metrics` endpoint for Prometheus, on its own port.
osapi collects metrics with OpenTelemetry. Each component has its own Prometheus
registry. Thus each endpoint shows only the data of its component.

## Endpoints

Each component's metrics server exposes three endpoints:

| Endpoint        | Description                                      |
| --------------- | ------------------------------------------------ |
| `/metrics`      | Prometheus metrics in text exposition format     |
| `/health`       | Liveness probe. Always returns `{"status":"ok"}` |
| `/health/ready` | Readiness probe. 200 when ready, 503 when not    |

The health probes need no authentication. They are always available when the
metrics server is enabled.

<!-- osapi:config controller.metrics.port agent.metrics.port nats.server.metrics.port -->

| Key                        | Type | Default | Environment                      | Description                         |
| -------------------------- | ---- | ------- | -------------------------------- | ----------------------------------- |
| `controller.metrics.port`  | int  | `9090`  | `OSAPI_CONTROLLER_METRICS_PORT`  | Port the metrics server listens on. |
| `agent.metrics.port`       | int  | `9091`  | `OSAPI_AGENT_METRICS_PORT`       | Port the metrics server listens on. |
| `nats.server.metrics.port` | int  | `9092`  | `OSAPI_NATS_SERVER_METRICS_PORT` | Port the metrics server listens on. |

<!-- /osapi:config -->

## Application metrics reference

osapi records all application metrics through OpenTelemetry, and exports them
through the OTEL Prometheus exporter with the `osapi` namespace. The exporter
adds the `osapi_` prefix automatically. The output has the OTEL scope labels,
for example `otel_scope_name`, so that you can find the source of a metric.

Each component also has the Go runtime metrics (goroutines, memory, GC) and the
process metrics (CPU, memory, file descriptors).

<!-- osapi:metrics -->

| Metric                                             | Type      | Labels                                                                                  | Component  | Description                                                                                                                                                                                                                                                                                                                            |
| -------------------------------------------------- | --------- | --------------------------------------------------------------------------------------- | ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `osapi_component_up`                               | gauge     |                                                                                         | all        | Whether the component is ready (1) or not (0).                                                                                                                                                                                                                                                                                         |
| `osapi_subsystem_up`                               | gauge     | subsystem                                                                               | all        | Whether the config turns a subsystem on (1) or off (0).                                                                                                                                                                                                                                                                                |
| `osapi_heartbeat_age_seconds`                      | gauge     |                                                                                         | agent      | Seconds since last successful heartbeat write.                                                                                                                                                                                                                                                                                         |
| `osapi_resource_limit`                             | gauge     | unit, directive                                                                         | all        | Each resource limit of a unit of osapi as the install read it back after the restart: bytes, a weight, a count, or seconds for a time; +Inf is infinity.                                                                                                                                                                               |
| `osapi_slice_memory_bytes`                         | gauge     | slice, kind                                                                             | agent      | The memory of each systemd slice under the root of the cgroups: kind current now, and peak since the slice started.                                                                                                                                                                                                                    |
| `osapi_slice_tasks`                                | gauge     | slice                                                                                   | agent      | The tasks of each systemd slice under the root of the cgroups now.                                                                                                                                                                                                                                                                     |
| `osapi_slice_cpu_seconds`                          | gauge     | slice                                                                                   | agent      | The CPU time of each systemd slice under the root of the cgroups since it started.                                                                                                                                                                                                                                                     |
| `osapi_slice_io_bytes`                             | gauge     | slice, direction                                                                        | agent      | The bytes that each systemd slice under the root of the cgroups read or wrote, on all disks.                                                                                                                                                                                                                                           |
| `osapi_host_pressure_ratio`                        | gauge     | resource, kind, window                                                                  | agent      | The pressure stall information (PSI) of the host: the part of the window in which a task (some) or each task (full) stalled on the resource.                                                                                                                                                                                           |
| `osapi_job_store_bytes`                            | gauge     |                                                                                         | controller | Bytes that the jobs bucket holds.                                                                                                                                                                                                                                                                                                      |
| `osapi_job_store_max_bytes`                        | gauge     |                                                                                         | controller | The max_bytes of the jobs bucket: at this size the controller removes the oldest finished jobs.                                                                                                                                                                                                                                        |
| `osapi_audit_writes_total`                         | counter   | osapi_audit_result                                                                      | controller | Writes of an entry to the audit log, by result: stored or failed.                                                                                                                                                                                                                                                                      |
| `osapi_audit_write_seconds`                        | histogram |                                                                                         | controller | The time of each write of an entry to the audit log, in seconds.                                                                                                                                                                                                                                                                       |
| `osapi_audit_dropped_total`                        | counter   |                                                                                         | controller | Entries of requests that changed nothing, which a full queue of the audit log dropped.                                                                                                                                                                                                                                                 |
| `osapi_audit_refused_total`                        | counter   |                                                                                         | controller | Requests that change something, which the controller refused with 503 while an entry waited for the audit log.                                                                                                                                                                                                                         |
| `osapi_audit_waiting`                              | gauge     |                                                                                         | controller | Entries of requests that changed something, which wait for the audit log.                                                                                                                                                                                                                                                              |
| `osapi_audit_sink_backlog`                         | gauge     | osapi_audit_sink, osapi_audit_sink_type                                                 | controller | Audit entries that a sink did not get yet, by sink.                                                                                                                                                                                                                                                                                    |
| `osapi_audit_sink_failures_total`                  | counter   | osapi_audit_sink, osapi_audit_sink_type                                                 | controller | Deliveries to a sink that failed, by sink. The controller tries the batch again after a wait.                                                                                                                                                                                                                                          |
| `osapi_audit_sink_entries_total`                   | counter   | osapi_audit_sink, osapi_audit_sink_type                                                 | controller | Audit entries that a sink took, by sink.                                                                                                                                                                                                                                                                                               |
| `osapi_audit_sink_bytes_total`                     | counter   | osapi_audit_sink, osapi_audit_sink_type                                                 | controller | Bytes of the audit entries that a sink took, as JSON, by sink. The count is the same for each type of sink.                                                                                                                                                                                                                            |
| `osapi_audit_sink_batches_total`                   | counter   | osapi_audit_sink, osapi_audit_sink_type                                                 | controller | Batches of audit entries that a sink took, by sink.                                                                                                                                                                                                                                                                                    |
| `osapi_audit_sink_retries_total`                   | counter   | osapi_audit_sink, osapi_audit_sink_type                                                 | controller | Tries of a batch after its first try, by sink.                                                                                                                                                                                                                                                                                         |
| `osapi_audit_sink_delivery_seconds`                | histogram | osapi_audit_sink, osapi_audit_sink_type                                                 | controller | The time of each try of a delivery to a sink, in seconds, by sink.                                                                                                                                                                                                                                                                     |
| `osapi_audit_sink_last_delivery_timestamp_seconds` | gauge     | osapi_audit_sink, osapi_audit_sink_type                                                 | controller | The time of the last delivery that a sink took, in Unix seconds, by sink. Absent before its first.                                                                                                                                                                                                                                     |
| `osapi_cluster_rollout_hosts`                      | gauge     | state                                                                                   | controller | The hosts of the rollout of the Cluster spec, by state: waiting, running, done, failed or held.                                                                                                                                                                                                                                        |
| `osapi_cluster_rollout_revision`                   | gauge     |                                                                                         | controller | The revision of the Cluster spec whose rollout the record has. Absent with no rollout.                                                                                                                                                                                                                                                 |
| `osapi_cluster_rollout_batch`                      | gauge     |                                                                                         | controller | The number of the batch of the rollout that runs or waits, from 1: the first that is not done, or the last when each is done. Absent with no rollout.                                                                                                                                                                                  |
| `osapi_cluster_rollout_gate_wait_seconds`          | gauge     |                                                                                         | controller | How long the gate of the rollout that is pending has waited for an admin, in seconds. 0 when no gate waits.                                                                                                                                                                                                                            |
| `osapi_cluster_upgrades_total`                     | counter   | result, from, to, reason                                                                | controller | Upgrades of the binary of a host by the Cluster reconciler, by result: done, failed or held. from and to are the versions of osapi; from is unknown for a held host. reason is where a failed upgrade stopped: quiet, install, restart, uncordon, ready or version, and agent for a held host.                                         |
| `osapi_cluster_upgrade_host_seconds`               | histogram | result                                                                                  | controller | The time of the upgrade of one host, in seconds: from the cordon, or the install update with no cordon, to the new agent Ready, by result: done or failed.                                                                                                                                                                             |
| `osapi_cluster_rollout_batch_seconds`              | histogram |                                                                                         | controller | The time of a batch of the rollout, in seconds: from its start to the end of its last host.                                                                                                                                                                                                                                            |
| `osapi_jobs_created_total`                         | counter   |                                                                                         | controller | Total jobs submitted via API.                                                                                                                                                                                                                                                                                                          |
| `osapi_jobs_cut_total`                             | counter   | operation                                                                               | controller | Jobs that an agent cut at its stop, by operation: the job still ran at the end of agent.shutdown_timeout. The controller counts each one when it writes its audit entry job.cut.                                                                                                                                                       |
| `osapi_records_ignored_total`                      | counter   | kind, reason                                                                            | controller | Records of the agents that the controller did not take, by kind and reason: a registration, facts, a time last seen or an event of a timeline with no signature, a bad signature, the wrong place, a replay, too old, of a machine that is not admitted, or that the key store could not check. Each different record counts one time. |
| `osapi_jobs_processed_total`                       | counter   | status                                                                                  | agent      | Total jobs processed, by the status of the response: completed, failed, skipped, not_found or pending.                                                                                                                                                                                                                                 |
| `osapi_jobs_redelivered_total`                     | counter   |                                                                                         | agent      | Job messages that NATS gave the agent again: a job that an earlier agent took and did not ack, such as one that a stop cut. A job that has its answer does not run again.                                                                                                                                                              |
| `osapi_jobs_active`                                | gauge     |                                                                                         | agent      | Currently executing jobs.                                                                                                                                                                                                                                                                                                              |
| `osapi_job_duration_seconds`                       | histogram |                                                                                         | agent      | Job execution duration in seconds.                                                                                                                                                                                                                                                                                                     |
| `osapi_behavior_calls_total`                       | counter   | osapi_behavior_name, osapi_behavior_method, osapi_behavior_verb, osapi_behavior_outcome | agent      | Behavior method calls, by behavior, method and outcome: ok, error, or not_found for a read that finds no item.                                                                                                                                                                                                                         |
| `osapi_behavior_duration_seconds`                  | histogram | osapi_behavior_name, osapi_behavior_method, osapi_behavior_verb                         | agent      | Behavior method duration in seconds.                                                                                                                                                                                                                                                                                                   |
| `osapi_behavior_changes_total`                     | counter   | osapi_behavior_name, osapi_behavior_method, osapi_behavior_verb                         | agent      | Behavior writes that changed the host.                                                                                                                                                                                                                                                                                                 |

<!-- /osapi:metrics -->

The `osapi_subsystem_up` gauge has a `subsystem` label that names its internal
service, for example `api`, `heartbeat`, `metrics`, `notifier`, `tracing` or
`facts`. The process sets the value at start, from its config. A value of 1
means that the config turns the subsystem on. A value of 0 means that the config
turns it off. The gauge does not change when a subsystem fails while the process
runs. For the health of the process, use `osapi_component_up` and the health
probes. For the heartbeat of an agent, use `osapi_heartbeat_age_seconds`.

The controller also has HTTP request metrics from the OTEL middleware, with the
standard `http.server.*` names, for example `http.server.request.duration` and
`http.server.active_requests`.

Each component records `osapi_nats_client_operation_duration_seconds` for each
call that it makes to NATS. `db_operation_name` is the call, for example
`kv.get`, `kv.put` or `nats.publish`. `db_namespace` is the bucket or the
stream. A failed call also has `error_type`. A key, an object name and a subject
are never labels, because they have no limit. A key that is not there is the
answer of a read, not a failure, so it has no `error_type`.

The NATS component also has `osapi_component_up` and `osapi_subsystem_up`. NATS
has its own monitoring.

## Health probes

Each metrics server also serves lightweight health probes on the same port.
These are always unauthenticated.

### Liveness (`/health`)

Always returns `200 OK` with `{"status":"ok"}` when the metrics server is
running. Use this to detect hung or crashed processes.

### Readiness (`/health/ready`)

Returns `200 OK` when the component is ready, or `503 Service Unavailable` when
it is not. Use this to gate traffic until the component has fully started.

### Kubernetes example

```yaml
livenessProbe:
  httpGet:
    path: /health
    port: 9090
  initialDelaySeconds: 5
  periodSeconds: 10

readinessProbe:
  httpGet:
    path: /health/ready
    port: 9090
  initialDelaySeconds: 5
  periodSeconds: 10
```

Adjust the port to match the component (`9090` for controller, `9091` for agent,
`9092` for NATS).

## Integration

Point your Prometheus instance at each component:

```yaml
# prometheus.yml
scrape_configs:
  - job_name: 'osapi-controller'
    static_configs:
      - targets: ['localhost:9090']
  - job_name: 'osapi-agent'
    static_configs:
      - targets: ['localhost:9091']
  - job_name: 'osapi-nats'
    static_configs:
      - targets: ['localhost:9092']
```

## Configuration

You can enable or disable the metrics server of each component separately:

<!-- osapi:config controller.metrics agent.metrics nats.server.metrics -->

| Key                                 | Type   | Default                                                                                                       | Environment                               | Description                                                                                                                                                                                                                                                                                                                     |
| ----------------------------------- | ------ | ------------------------------------------------------------------------------------------------------------- | ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `controller.metrics.enabled`        | bool   | `true`                                                                                                        | `OSAPI_CONTROLLER_METRICS_ENABLED`        | Enable the metrics endpoint.                                                                                                                                                                                                                                                                                                    |
| `controller.metrics.host`           | string | `0.0.0.0`                                                                                                     | `OSAPI_CONTROLLER_METRICS_HOST`           | Host the metrics server binds to.                                                                                                                                                                                                                                                                                               |
| `controller.metrics.port`           | int    | `9090`                                                                                                        | `OSAPI_CONTROLLER_METRICS_PORT`           | Port the metrics server listens on.                                                                                                                                                                                                                                                                                             |
| `controller.metrics.url`            | string | none: where a person reaches it; empty shows the bind address                                                 | `OSAPI_CONTROLLER_METRICS_URL`            | Where a person opens the metrics endpoint, shown by health beside the bind address.                                                                                                                                                                                                                                             |
| `controller.metrics.tls.enabled`    | bool   | `true`                                                                                                        | `OSAPI_CONTROLLER_METRICS_TLS_ENABLED`    | Serve TLS on the port (HTTPS for the API and metrics), in place of plain text. Without cert_file and key_file, the server makes a self-signed certificate in the key directory of its component: controller.pki.key_dir, agent.pki.key_dir or nats.server.key_dir. That directory must be one that the server's user can write. |
| `controller.metrics.tls.cert_file`  | string | none: a certificate of the operator; empty is a self-signed certificate in the key directory of the component | `OSAPI_CONTROLLER_METRICS_TLS_CERT_FILE`  | The PEM certificate to serve, with its chain, such as one from tailscale cert or certbot. Set it with key_file, or neither for the self-signed certificate.                                                                                                                                                                     |
| `controller.metrics.tls.key_file`   | string | none: a certificate of the operator; empty is a self-signed certificate in the key directory of the component | `OSAPI_CONTROLLER_METRICS_TLS_KEY_FILE`   | The PEM private key of cert_file.                                                                                                                                                                                                                                                                                               |
| `agent.metrics.enabled`             | bool   | `true`                                                                                                        | `OSAPI_AGENT_METRICS_ENABLED`             | Enable the metrics endpoint.                                                                                                                                                                                                                                                                                                    |
| `agent.metrics.host`                | string | `0.0.0.0`                                                                                                     | `OSAPI_AGENT_METRICS_HOST`                | Host the metrics server binds to.                                                                                                                                                                                                                                                                                               |
| `agent.metrics.port`                | int    | `9091`                                                                                                        | `OSAPI_AGENT_METRICS_PORT`                | Port the metrics server listens on.                                                                                                                                                                                                                                                                                             |
| `agent.metrics.url`                 | string | none: where a person reaches it; empty shows the bind address                                                 | `OSAPI_AGENT_METRICS_URL`                 | Where a person opens the metrics endpoint, shown by health beside the bind address.                                                                                                                                                                                                                                             |
| `agent.metrics.tls.enabled`         | bool   | `true`                                                                                                        | `OSAPI_AGENT_METRICS_TLS_ENABLED`         | Serve TLS on the port (HTTPS for the API and metrics), in place of plain text. Without cert_file and key_file, the server makes a self-signed certificate in the key directory of its component: controller.pki.key_dir, agent.pki.key_dir or nats.server.key_dir. That directory must be one that the server's user can write. |
| `agent.metrics.tls.cert_file`       | string | none: a certificate of the operator; empty is a self-signed certificate in the key directory of the component | `OSAPI_AGENT_METRICS_TLS_CERT_FILE`       | The PEM certificate to serve, with its chain, such as one from tailscale cert or certbot. Set it with key_file, or neither for the self-signed certificate.                                                                                                                                                                     |
| `agent.metrics.tls.key_file`        | string | none: a certificate of the operator; empty is a self-signed certificate in the key directory of the component | `OSAPI_AGENT_METRICS_TLS_KEY_FILE`        | The PEM private key of cert_file.                                                                                                                                                                                                                                                                                               |
| `nats.server.metrics.enabled`       | bool   | `true`                                                                                                        | `OSAPI_NATS_SERVER_METRICS_ENABLED`       | Enable the metrics endpoint.                                                                                                                                                                                                                                                                                                    |
| `nats.server.metrics.host`          | string | `0.0.0.0`                                                                                                     | `OSAPI_NATS_SERVER_METRICS_HOST`          | Host the metrics server binds to.                                                                                                                                                                                                                                                                                               |
| `nats.server.metrics.port`          | int    | `9092`                                                                                                        | `OSAPI_NATS_SERVER_METRICS_PORT`          | Port the metrics server listens on.                                                                                                                                                                                                                                                                                             |
| `nats.server.metrics.url`           | string | none: where a person reaches it; empty shows the bind address                                                 | `OSAPI_NATS_SERVER_METRICS_URL`           | Where a person opens the metrics endpoint, shown by health beside the bind address.                                                                                                                                                                                                                                             |
| `nats.server.metrics.tls.enabled`   | bool   | `true`                                                                                                        | `OSAPI_NATS_SERVER_METRICS_TLS_ENABLED`   | Serve TLS on the port (HTTPS for the API and metrics), in place of plain text. Without cert_file and key_file, the server makes a self-signed certificate in the key directory of its component: controller.pki.key_dir, agent.pki.key_dir or nats.server.key_dir. That directory must be one that the server's user can write. |
| `nats.server.metrics.tls.cert_file` | string | none: a certificate of the operator; empty is a self-signed certificate in the key directory of the component | `OSAPI_NATS_SERVER_METRICS_TLS_CERT_FILE` | The PEM certificate to serve, with its chain, such as one from tailscale cert or certbot. Set it with key_file, or neither for the self-signed certificate.                                                                                                                                                                     |
| `nats.server.metrics.tls.key_file`  | string | none: a certificate of the operator; empty is a self-signed certificate in the key directory of the component | `OSAPI_NATS_SERVER_METRICS_TLS_KEY_FILE`  | The PEM private key of cert_file.                                                                                                                                                                                                                                                                                               |

<!-- /osapi:config -->

Set `enabled: false` to disable the metrics endpoint for a component. See the
[Configuration](../plan.md#the-config-file) reference for the full list of
settings and environment variable overrides.

## Profiles of the NATS process

`nats.server.pprof.enabled`, or `osapi nats start --nats-server-pprof-enabled`,
serves the Go profiles of the NATS process at `/debug/pprof/`, on `127.0.0.1`
only. Each user of the host can read them. Read the heap on the host, and show
what holds it:

```bash
curl -s http://127.0.0.1:6060/debug/pprof/heap > heap.pb.gz
go tool pprof -top heap.pb.gz
```

<!-- osapi:config nats.server.pprof -->

| Key                         | Type | Default | Environment                       | Description                                                                                                                          |
| --------------------------- | ---- | ------- | --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `nats.server.pprof.enabled` | bool | `false` | `OSAPI_NATS_SERVER_PPROF_ENABLED` | Serve the Go profiles of the NATS process, such as /debug/pprof/heap, on 127.0.0.1 at the port. Each user of the host can read them. |
| `nats.server.pprof.port`    | int  | `6060`  | `OSAPI_NATS_SERVER_PPROF_PORT`    | Port of the pprof listener on 127.0.0.1.                                                                                             |

<!-- /osapi:config -->

## Related

- [Health Checks](health-checks.md): liveness, readiness, and status probes
- [Distributed Tracing](distributed-tracing.md): OpenTelemetry tracing
- [Configuration](../plan.md#the-config-file): full configuration reference

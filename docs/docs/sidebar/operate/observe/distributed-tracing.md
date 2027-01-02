# Distributed tracing

osapi uses [OpenTelemetry](https://opentelemetry.io/) to send one trace ID
through each component of a request. When tracing is enabled, you can follow a
request from the CLI to the API server to the agent. Filter the logs on
`trace_id`.

## How it works

```mermaid
sequenceDiagram
    participant CLI
    participant API as API Server
    participant Agent

    CLI->>API: HTTP request
    API->>API: start the trace (otelecho)
    API->>Agent: job.publish: NATS message + traceparent header
    Agent->>Agent: job.process, as a child of job.publish
    API->>API: job.collect: wait for the answers
    API->>CLI: response + traceresponse header
    CLI->>CLI: print the trace ID
```

1. The **API server** starts the trace in the `otelecho` middleware. It opens
   `job.publish` when it stores and publishes the job. The nats-client adds the
   trace context to the headers of the NATS message.
1. The **agent** gets the message in a `nats.process` span, which continues the
   trace from the headers. It opens `job.process` under it.
1. The **API server** opens `job.collect` while it waits for the answers of the
   agents. It sends the trace back in the `traceresponse` header of the
   response.
1. The **CLI** prints the trace ID at the end of the summary line, after the job
   ID:

   ```text
   3 hosts: 2 ok, 1 skipped   job 8adc7e9f-040c-4d5b-8cb1-2e834158f746   trace 26e448c9dbe1c4a8d216a98c675079c9
   ```

The CLI needs no tracing configuration for this, and no access to the tracing
backend. Only the controller, the agents and the NATS server send spans. The Go
SDK gives the same ID: `resp.TraceID()`.

A person who develops osapi can also let the CLI send its own span. Give the CLI
`telemetry.tracing` with an `exporter`. Then the trace starts at the command,
for example `osapi client node package list`, and the controller continues it.
The trace ID is the same in each component. Without an exporter, the CLI sends
no trace context, so that a trace has no parent that never arrives.

## The span tree

A request to one host, or a broadcast such as `--target _all`, makes this tree.
A broadcast has one `job.process` for each agent:

```text
osapi-controller  GET /api/node/:hostname/package
├─ job.publish
│  ├─ kv.put                        (the job)
│  └─ nats.publish
│     ├─ osapi-agent  nats.process  (web-01)
│     │  └─ job.process
│     │     ├─ kv.get               (the job)
│     │     ├─ exec dpkg-query
│     │     └─ kv.put               (the answer)
│     └─ osapi-agent  nats.process  (web-02)
│        └─ job.process
│           └─ ...
├─ job.collect
│  └─ kv.watch                      (the answers)
├─ response.encode                  (the answer as JSON)
└─ response.write                   (the answer to the client, and its size)
```

A behavior adds `behavior.<name>.<method>` under `job.process`, and its commands
and file changes are under that span. A behavior that it requires is a span of
its own under it, for example `behavior.managedfile.update` under
`behavior.sysctl.create`. `osapi dsl behavior get --name <name>` lists the spans
that a behavior can make. The tree above leaves out the `kv.put` of each status
event.

| Span                                                                                                                | Service                           | Attributes that tell you the most                                                                                                                                                                                                                                                                                                                                                    |
| ------------------------------------------------------------------------------------------------------------------- | --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| the command                                                                                                         | `osapi-cli`                       | The name is the command                                                                                                                                                                                                                                                                                                                                                              |
| `GET /api/...`                                                                                                      | `osapi-controller`                | `http.route`, `http.response.status_code`, `osapi.target`, `osapi.no_wait`, and who made it: `enduser.id`, the subject of the token, and `osapi.auth.roles`                                                                                                                                                                                                                          |
| `job.publish`                                                                                                       | `osapi-controller`                | `job.id`, `job.type`, `osapi.target`, `messaging.destination.name`                                                                                                                                                                                                                                                                                                                   |
| `job.collect`                                                                                                       | `osapi-controller`                | `job.expected`, `job.answered`, `job.timed_out`; a `job.timeout` event names each silent agent. A request with `no_wait` has none                                                                                                                                                                                                                                                    |
| `response.encode`                                                                                                   | `osapi-controller`                | `osapi.response.items`, the items of a list or one object, and `http.response.header.content-type`. The time to encode the answer as JSON                                                                                                                                                                                                                                            |
| `response.write`                                                                                                    | `osapi-controller`                | `http.response.body.size`. The time to write the answer; a slow network or client makes it long                                                                                                                                                                                                                                                                                      |
| `validate.target`, `target.resolve`                                                                                 | `osapi-controller`                | `osapi.target`. A refresh of the agent cache that checks or resolves a target                                                                                                                                                                                                                                                                                                        |
| `validate.hostname`                                                                                                 | `osapi-controller`                | `osapi.target`. A read of the names of the admitted machines, for a new hostname                                                                                                                                                                                                                                                                                                     |
| `validate.one_host`                                                                                                 | `osapi-controller`                | `osapi.target`. A count of the hosts of a target, for an address that one host can have, or for `no_wait`                                                                                                                                                                                                                                                                            |
| `validate.install_object`                                                                                           | `osapi-controller`                | `osapi.target`. A check of the binary of an install, and of the CPU of each host of the target                                                                                                                                                                                                                                                                                       |
| `validate.idle_components`                                                                                          | `osapi-controller`                | `osapi.target`. A check that no component of an install delete runs on a host of the target                                                                                                                                                                                                                                                                                          |
| `validate.schedule_command`                                                                                         | `osapi-controller`                | `osapi.target`. A check that the object of a schedule is one command                                                                                                                                                                                                                                                                                                                 |
| `validate.retry_job`                                                                                                | `osapi-controller`                | A read of the job of a retry, with `job.get` under it, and a check of its stored input for the target                                                                                                                                                                                                                                                                                |
| `validate.cluster_spec`                                                                                             | `osapi-controller`                | A check of the file of a Cluster spec, with `validate.cluster_servers` under it                                                                                                                                                                                                                                                                                                      |
| `validate.cluster_servers`                                                                                          | `osapi-controller`                | A read of the machines of NATS and of the controller, and of the stored spec, for the hosts of a Cluster spec                                                                                                                                                                                                                                                                        |
| `validate.jetstream_new_key`                                                                                        | `osapi-cli`                       | The check of the new key, the store and the unit of NATS before `osapi pki key rotate --name jetstream` stops NATS                                                                                                                                                                                                                                                                   |
| `job.list`, `job.get`, `job.summary`, `job.retry`, `job.delete`                                                     | `osapi-controller`                | `job.count` or `job.id`. A read or change of the job bucket, with its NATS calls under it                                                                                                                                                                                                                                                                                            |
| `agent.list`, `agent.get`, `agent.timeline`, `agent.seen`, `agent.config.get`                                       | `osapi-controller`                | `osapi.agent.count` or `osapi.target`, and `osapi.agent.machine_id` and `osapi.agent.hostname` for one agent. `osapi.record.verified` and `osapi.record.ignored`, the counts of the signed records that the read took and ignored, and `osapi.record.reason`, each reason of a record that it ignored. A read of the agent registry, the facts, the time last seen and the timelines |
| `record.sweep`                                                                                                      | `osapi-controller`                | `osapi.record.deleted`. The delete, at the start of the controller, of each record of an agent with no signature under `timeline.` and `seen.` of the state bucket                                                                                                                                                                                                                   |
| `reconciler.list`, `reconciler.results`, `reconciler.timeline`, `loop.list`, `component.list`, `component.timeline` | `osapi-controller`                | `osapi.reconciler.count`, `osapi.reconciler.results`, `osapi.loop.count` or `osapi.component.count`, or `osapi.reconciler.name`, or `osapi.component.type` and `osapi.component.hostname`. A read of the reconciler status or results, of the registry or of a timeline                                                                                                              |
| `component.event`                                                                                                   | `osapi-controller`, `osapi-nats`  | `osapi.component.type`, `osapi.component.event`. The write of one event of the timeline of the controller or of NATS, with its `kv.put` under it                                                                                                                                                                                                                                     |
| `admission.list`, `.get`, `.admit`, `.reject`, `.revoke`, `.delete`                                                 | `osapi-controller`                | `osapi.agent.count`, or `osapi.agent.machine_id` and `osapi.agent.hostname`                                                                                                                                                                                                                                                                                                          |
| `audit.get`, `audit.scan`                                                                                           | `osapi-controller`                | `osapi.audit.count` or `osapi.audit.id`. The list puts its filters on the span of the request: `osapi.audit.writes`, `osapi.audit.user`, `osapi.audit.operation`, `osapi.audit.status` and `osapi.audit.target`                                                                                                                                                                      |
| `traces.read`                                                                                                       | `osapi-controller`                | `osapi.trace.id`, `osapi.trace.spans`. The read of a trace from Jaeger                                                                                                                                                                                                                                                                                                               |
| `job.process`                                                                                                       | `osapi-agent`                     | `osapi.agent.hostname`, `osapi.agent.machine_id`, `host.arch`, `job.status`, `job.changed`                                                                                                                                                                                                                                                                                           |
| `behavior.<name>.<method>`                                                                                          | `osapi-agent`                     | `osapi.behavior.name`, `osapi.behavior.method`, `osapi.behavior.outcome`                                                                                                                                                                                                                                                                                                             |
| `exec <program>`                                                                                                    | `osapi-agent`                     | `process.executable.name`, `process.exit.code`. The arguments are not recorded                                                                                                                                                                                                                                                                                                       |
| `file.write`, `file.remove`, `file.chmod`, `file.chown`                                                             | `osapi-agent`                     | `file.path`, and `file.mode`, `file.size`, `file.uid` and `file.gid` where they apply. The content is not recorded                                                                                                                                                                                                                                                                   |
| `kv.<op>`, `objectstore.<op>`, `stream.<op>`                                                                        | both                              | `db.operation.name`, `db.namespace` (the bucket or the stream), `nats.kv.key` or `nats.object.name`                                                                                                                                                                                                                                                                                  |
| `nats.publish`, `nats.process`                                                                                      | both                              | `messaging.destination.name`, the subject                                                                                                                                                                                                                                                                                                                                            |
| `nats.operator.create`, `nats.operator.update`                                                                      | `osapi-nats`                      | `osapi.path`. The credentials that NATS makes at its first start, or the revocation files that it adds                                                                                                                                                                                                                                                                               |
| `nats.tls_cert.create`, `nats.jetstream_key.create`                                                                 | `osapi-nats`                      | `osapi.path`. The certificate or the JetStream key that NATS makes at its first start                                                                                                                                                                                                                                                                                                |
| `nats.jetstream_key.rotate`                                                                                         | `osapi-cli`                       | `osapi.path`, the key file. The rotation of the JetStream key by `osapi pki key rotate`                                                                                                                                                                                                                                                                                              |
| `nats.stream.copy`                                                                                                  | `osapi-cli`                       | `osapi.stream`, `osapi.messages`, `osapi.consumers`. The copy of one stream to the new key                                                                                                                                                                                                                                                                                           |
| `controller.api_cert.create`                                                                                        | `osapi-controller`                | `osapi.path`. The self-signed certificate of the API, which the controller makes at its first start                                                                                                                                                                                                                                                                                  |
| `pki.key.create`                                                                                                    | `osapi-controller`, `osapi-agent` | `osapi.path`. The signing key or the encryption key that the process makes at its first start                                                                                                                                                                                                                                                                                        |
| `metrics.cert.create`                                                                                               | each process                      | `osapi.path`. The certificate of a metrics server, at its first start, or for a new hostname                                                                                                                                                                                                                                                                                         |
| `audit.pending`                                                                                                     | `osapi-controller`                | `osapi.audit.count`. The audit entries of the first-start writes, which it sends when the audit stream exists                                                                                                                                                                                                                                                                        |
| `audit.pending`                                                                                                     | `osapi-nats`                      | `osapi.audit.count`. The audit entries of the first-start writes, which it sends when the audit stream exists                                                                                                                                                                                                                                                                        |

Each span has `service.version`, the version of the binary that made it.

The NATS spans come from [nats-client](https://github.com/osapi-io/nats-client),
which makes one for each call to NATS inside a trace. A call outside a trace,
such as a heartbeat, makes no span, but the call is in the
`osapi_nats_client_operation_duration_seconds` metric. A file is written only
when its content changed, so a `file.write` span is a change; the behavior span
has `osapi.behavior.changed`.

A span has the error status when its work failed: a failed job, a command that
failed, or a `job.collect` with no answer. A host that skips a job is not an
error. Its `job.process` has `job.status` `skipped` and a `job.skipped` event
with the reason.

A read that finds no item is not an error either. The job tells that the item is
not on the host:

- `job.process` has `job.status` `not_found` and a `job.not_found` event with
  the message. `osapi_jobs_processed_total` counts it with `status="not_found"`.
- The `behavior.<name>.<method>` span has `osapi.behavior.outcome` `not_found`
  and a `behavior.not_found` event with the message in `osapi.behavior.error`.
  `osapi_behavior_calls_total` counts it with
  `osapi_behavior_outcome="not_found"`.

A write or an action on an item that is not there is an error, because the
change did not happen. Its `job.process` span and its behavior span have the
error status, and `job.status` is `failed`.

The health endpoints and the files of the UI have no spans. A probe and the UI
call them each few seconds, and their traces would hide the traces of the jobs.
`GET /api/health/timeline` is the exception: a person asks for it, and its
`component.timeline` span and the NATS reads under it are in the trace of the
request.

## Read a trace from the CLI or the UI

You can read a trace without access to the tracing backend. The controller reads
it for you:

```bash
osapi client telemetry trace get --id 26e448c9dbe1c4a8d216a98c675079c9
```

```text
Trace:
  ID:                   26e448c9dbe1c4a8d216a98c675079c9
  Started:              2026-11-15 15:18:49
  Duration:             20ms
  Services:             osapi-controller, osapi-agent
  NATS calls left out:  11
  NATS call time:       20ms

Spans (1):
  SPAN                                     ON          DURATION  STATUS     DETAIL
  POST /api/node/:hostname/sysctl          controller  20ms      ok         status=200
  ├─ job.publish                           controller  2ms       ok         op=behavior.sysctl.create target=debian-1
  │  └─ job.process                        agent       11ms      completed  host=debian-1
  │     └─ behavior.sysctl.create          agent       5ms       changed    key=vm.swappiness
  │        ├─ behavior.managedfile.update  agent       1ms       changed
  │        │  └─ file.write                agent       147µs     ok         path=/etc/sysctl.d/osapi-vm.swappiness.conf
  │        └─ exec sysctl                  agent       3ms       ok
  └─ job.collect                           controller  12ms      ok
```

- **ON** is what ran the span, the role of the service that made it:
  `controller`, `agent` or `cli`.
- **STATUS** is the job status on a `job.process`, and `changed` or `unchanged`
  on a behavior write. On an HTTP request it comes from the code of the answer:
  `ok` below 400, the code and its words for a 4xx, such as `404 not found`, in
  the color of a warning, and `error` for a 5xx. A request that answered 404 is
  `404 not found` also when only a span under it has the error. The other spans
  are `ok` or `error`.
- **DETAIL** is what the span acted on, as `key=value` pairs, so each value says
  what it is: `host=` on a `job.process`, the inputs that a behavior records,
  `path=` of a file, `op=` and `target=` of a job, `size=` of the answer. A
  failed span leads with `error=`. A value with a space is quoted, as in logfmt.
  `--json` gives each span's whole `attributes` map instead.

The NATS calls are the bookkeeping of the job queue: the agent reads the job,
writes its status as it goes, and writes its answer. The controller leaves them
out of the tree and counts them. `--all`, the `all` query parameter of the API,
shows them, and says what each key is for, for example `status: started`,
`response` or `file record`, instead of the key.

The controller makes the tree, so the CLI, the UI and the SDK show the same one.
The answer has the summary of the trace, then each root span with its children.
Each span has its ON, STATUS and DETAIL, and the span as the backend has it,
with its attributes. `Spans (1)` counts the root spans.

The **Traces** page of the UI, in the Diagnostics group, shows the same tree
with a timing bar for each span, and a check box that shows the NATS calls.
`/traces/<id>` opens one trace.

The controller reads the trace from the query API of Jaeger at
`telemetry.tracing.url`, the address where a person opens Jaeger. For a cluster
file, it is `url` of `tracing`. Without that setting, the command answers that
no tracing backend is configured. The backend gets the spans a few seconds after
the request, so a trace that ran a moment ago can be not found. Run the command
again after a few seconds. The command needs `trace:read`, which each built-in
role has. A token with a target scope gets a trace only when each target that
the trace records is in its scope. Refer to
[Target scope](../secure/authentication.md#target-scope).

## Read a trace in Jaeger

1. Copy the trace ID from the summary line of the command.
1. Put it in the search box at the top of Jaeger. Jaeger opens the trace.
1. Each `job.process` shows its host in `osapi.agent.hostname`. A red span
   failed. Open it, and read the error in its status.
1. Compare `job.expected` and `job.answered` on `job.collect`. When they are
   different, the `job.timeout` events name the agents that did not answer.

To find traces without an ID, open **Search**. Set **Service** to
`osapi-controller`, and set **Tags** to one of these:

- `job.id=<the job ID>`, for one job
- `osapi.agent.hostname=web-01`, for the work of one host

An audit entry has `trace_id`. Put it in the search box of Jaeger to open the
trace of that request.

## Debugging with traces

To trace a request end-to-end:

1. Run all three processes with `--debug` (or `telemetry.tracing.enabled: true`)
2. Execute a command: `osapi client node hostname`
3. Find the `trace_id` in any component's log output
4. Filter all logs: `grep trace_id=<hex>` across API server and agent output

This log output shows the same trace ID in each component:

```
# API Server
INF publishing job request  job_id=abc123 trace_id=e0fd287f... span_id=1a2b3c...
INF received job response   job_id=abc123 trace_id=e0fd287f... span_id=1a2b3c...

# Agent
INF processing job          job_id=abc123 trace_id=e0fd287f... span_id=4d5e6f...
INF job processing completed job_id=abc123 trace_id=e0fd287f... span_id=4d5e6f...
```

## Configuration

Tracing is off by default. The `exporter` field sets where osapi sends the
spans:

| `exporter` | Behavior                                                                                                                                          |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| _(unset)_  | Log correlation only. `trace_id` is in the structured logs, but osapi exports no spans                                                            |
| `stdout`   | Raw OpenTelemetry span JSON, printed directly to stdout without the structured logger. Useful to find a problem one time, but the output is large |
| `otlp`     | Spans sent via gRPC to a tracing backend (Jaeger, Tempo, etc.)                                                                                    |

The `--debug` flag auto-enables tracing with **no exporter** (log correlation
only). It does not enable the `stdout` exporter.

### Log correlation (recommended default)

Enable tracing so that `trace_id` and `span_id` are in the structured log lines.
osapi exports no spans. To follow a request, search the logs with grep.

```yaml
telemetry:
  tracing:
    enabled: true
```

### OTLP export (production)

Send spans to a tracing backend that you run, for example
[Jaeger](https://www.jaegertracing.io/) or
[Grafana Tempo](https://grafana.com/oss/tempo/). The `otlp_endpoint` is the gRPC
address of that backend.

```yaml
telemetry:
  tracing:
    enabled: true
    exporter: otlp
    otlp_endpoint: localhost:4317
    # Where a person opens Jaeger. The controller also reads traces from it
    # for osapi client telemetry trace get and the Traces page.
    url: http://jaeger:16686
```

:::note Today, the OTLP exporter uses a gRPC connection without TLS and without
authentication. This works for local and internal backends. It does not work for
cloud services that need TLS and API keys, for example Grafana Cloud, Honeycomb
and Datadog. Authenticated OTLP is planned. :::

Refer to [Configuration](../plan.md#the-config-file) for the full reference.

## Related

- [Configuration](../plan.md#the-config-file): full configuration reference
- [Architecture](../../architecture/architecture.md): system design overview
- [Job System](../../features/platform/job-system.md): how async job processing
  works

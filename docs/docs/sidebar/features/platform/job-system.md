# Job system

The job system is the base of osapi. Each operation that reads or changes state
runs as an asynchronous job. Thus the API server needs no privileges, and the
agents run the operations on the target hosts.

## How it works

OSAPI uses a **KV-first, stream-notification** architecture built on NATS
JetStream:

1. The API server writes a job definition to a NATS KV bucket.
1. The API server publishes a notification to a NATS stream.
1. An agent receives the notification, reads the job from KV and runs the
   operation.
1. The agent writes the result to a response KV bucket.
1. The client asks the API server for the result. The API server reads it from
   KV.

```mermaid
sequenceDiagram
    participant CLI
    participant API as API Server
    participant NATS
    participant Agent

    CLI->>API: domain endpoint (e.g. GET /node/{host}/hostname)
    API->>NATS: store job in KV
    API->>NATS: publish notification
    API-->>CLI: 200 (result + job_id)
    NATS->>Agent: deliver notification
    Agent->>NATS: read job from KV
    Agent->>Agent: execute operation
    Agent->>NATS: write result to KV
```

## Job routing

Use these routing modes to send jobs to specific agents:

| Target        | Behavior                                     |
| ------------- | -------------------------------------------- |
| `_any`        | Sent to one agent, the first that can run it |
| `_all`        | Broadcast to every agent                     |
| `hostname`    | Sent to a specific host                      |
| `group:label` | Sent to all agents matching a label          |

Agents register with their hostname and optional key-value labels. The labels
that select an agent come from its join token and from the controller's config
of the agent. Labels have levels with dots between them. A label target matches
its prefix: for example, `group:web.dev` matches agents with
`group: web.dev.us-east`.

## Job lifecycle

Jobs progress through a defined set of states:

```mermaid
stateDiagram-v2
    [*] --> Pending
    Pending --> Running: agent picks up
    Running --> Completed: success
    Running --> Failed: error
    Running --> Retryable: transient error
    Retryable --> Pending: retry
```

When you call a domain endpoint, osapi makes a job automatically. After that,
you can list, examine, delete and retry the job through the job API and the CLI.
Refer to [CLI Reference](../../usage/cli/client/job/job.mdx) for usage and
examples, or the [API Reference](/gen/api/job-management-api-job-operations) for
the REST endpoints.

## A request that does not wait

The controller waits for the answer of each host, and the response has the
result. Thus a slow host holds the request until `controller.api.job_timeout`. A
request of a behavior can ask the controller to not wait:

- The API: add `no_wait=true` to the query. The API answers 202 with the job ID
  and no rows. The `Location` header names the job, such as
  `/api/job/550e8400-e29b-41d4-a716-446655440000`.
- The CLI: add `--no-wait`. The command prints the job ID.
- The SDK: set `NoWait: true` in the params of the method, such as
  `client.HostnameGetParams{NoWait: true}`. `c.Job.Wait(ctx, id)` reads the job
  until it is final.

Read the result with `osapi client job get --id <id>`. The job stays `submitted`
or `processing` until the host answers. No host gets a `timeout` row.

The target is one host: `_any`, a hostname, or `_all` or a label of one host.
The API refuses `no_wait` with a 400 when the target is more hosts, because the
job does not keep the hosts that a broadcast expects.

## When the job store is full

`nats.kv.max_bytes` limits the job bucket, 512 MiB by default. When a new job
does not fit, the `job-evict` reconciler removes the oldest finished jobs, a
third of the jobs in the bucket. Only the controller that holds its lease runs
it. Then the controller stores the new job. One removal serves each write that
found the bucket full at the same time, also on different controllers. A removal
is the audit entry `job.evict`. The reconciler never removes a job that is
submitted or processing. It also keeps a finished job that has a status event
from within the job timeout of the controller. The status of a job counts only
the hosts that answered. Thus a host of a broadcast that did not answer yet can
still read the job. When the bucket has no finished job to remove, the API
answers 503 with the reason `job_store_full`. It also answers 503 when no
controller removes jobs within the job timeout.

`osapi client health status` shows the limit of each bucket. Its `job_store`
check is an error, and the status is `degraded`, at 80% of the limit. The
metrics `osapi_job_store_bytes` and `osapi_job_store_max_bytes` give the size
and the limit, for an alert. A fleet that makes more jobs than the bucket holds
for one `nats.kv.ttl` sets a larger `nats.kv.max_bytes` or a shorter TTL.

## Configuration

<!-- osapi:config nats.kv agent.max_jobs agent.hostname agent.labels -->

| Key                 | Type   | Default                                                | Environment               | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| ------------------- | ------ | ------------------------------------------------------ | ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `agent.hostname`    | string | none: empty is the host's own hostname                 | `OSAPI_AGENT_HOSTNAME`    | Agent hostname for direct routing. Defaults to the system hostname when empty.                                                                                                                                                                                                                                                                                                                                                                                                |
| `agent.max_jobs`    | int    | `10`                                                   | `OSAPI_AGENT_MAX_JOBS`    | The most jobs of each kind, reads or changes, that the agent runs at the same time. Its own job consumer and the consumer of _any that each agent shares take their jobs of a kind from one limit.                                                                                                                                                                                                                                                                            |
| `agent.labels`      | map    | none: the labels of the host, which the operator picks | `OSAPI_AGENT_LABELS`      | Key-value labels for label-based routing (max 5). Values can be hierarchical with dot separators. Each prefix of each label is a filter subject of the job consumer of the agent. A label of the join token wins for each key that it sets, and the controller's config of the agent wins over both. The controller counts only the labels of the join token and of its config of the agent, and shows each other label as reported. See Job System Architecture for details. |
| `nats.kv.bucket`    | string | `job-queue`                                            | `OSAPI_NATS_KV_BUCKET`    | KV bucket for job definitions, status events and each agent's result.                                                                                                                                                                                                                                                                                                                                                                                                         |
| `nats.kv.ttl`       | string | `1h`                                                   | `OSAPI_NATS_KV_TTL`       | How long a job stays (Go duration), as nats setup sets it: its definition, status events and results in the bucket, and its message in the jobs stream, so that no agent gets a message whose job is gone. Empty keeps them until max_bytes and nats.stream.max_msgs.                                                                                                                                                                                                         |
| `nats.kv.max_bytes` | int    | `536870912`                                            | `OSAPI_NATS_KV_MAX_BYTES` | Maximum total size of the bucket in bytes.                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `nats.kv.storage`   | string | `file`                                                 | `OSAPI_NATS_KV_STORAGE`   | Storage backend: 'file' or 'memory'.                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `nats.kv.replicas`  | int    | none: empty is nats.replicas                           | `OSAPI_NATS_KV_REPLICAS`  | Number of KV replicas.                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

<!-- /osapi:config -->

Refer to [Configuration](../../operate/plan.md#the-config-file) for all the
settings, with the NATS stream, consumer and DLQ settings.

## Permissions

The [job](../../reference/endpoints/fleet/job.md) reference page gives the
permission of each method.

## Related

- [CLI Reference](../../usage/cli/client/job/job.mdx): job commands
- [API Reference](/gen/api/job-management-api-job-operations): REST API
  documentation
- [Running Jobs](../../architecture/request-flow.md): targeting, statuses,
  polling, and what to monitor
- [Architecture](../../architecture/architecture.md): system design overview

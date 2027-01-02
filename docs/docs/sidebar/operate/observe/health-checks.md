# Health checks

osapi has health endpoints for load balancers, monitoring systems and operations
tools. These endpoints report if the controller runs, if it is ready for
traffic, and the status of its dependencies. The three components (controller,
agent, NATS server) write to one shared registry. Thus an operator can see the
health of all of the deployment from one endpoint.

## Endpoints

| Endpoint               | Auth Required | Description                                   |
| ---------------------- | ------------- | --------------------------------------------- |
| `/api/health`          | No            | Liveness probe: does the process run?         |
| `/api/health/ready`    | No            | Readiness probe: is it ready for traffic?     |
| `/api/health/status`   | Yes           | Detailed status with component health metrics |
| `/api/health/timeline` | Yes           | The events of each controller and NATS server |

### Liveness (`/api/health`)

Always returns `200 OK` if the process runs. Use it in container orchestrators,
for example in a Kubernetes liveness probe, to find processes that do not
respond.

### Readiness (`/api/health/ready`)

Checks connectivity to NATS and KV stores. Returns `200 OK` when the controller
can process requests, or `503 Service Unavailable` when dependencies are down.
The probe needs no token, so a 503 does not give the cause, such as the URL of
NATS. The controller log has the cause, as the warning
`the controller is not ready`. Use this for load balancer health checks to avoid
routing traffic to an unready instance.

### Status (`/api/health/status`)

Returns the health of each component, with system metrics (uptime, goroutine
count, memory use). It needs authentication with the `health:read` permission.
Use it for dashboards and monitoring. It answers 200 when a component is not
healthy, with the overall status `degraded`: the request worked. Use
`/api/health/ready` to route traffic.

## Component registry

The three components write a heartbeat to a shared registry KV bucket at a
regular interval. Each heartbeat writes a JSON record. The key is the component
type and the hostname, for example `agents.web-01`, `controller.api-server` or
`nats.nats-server`. The records have process metrics from the time of the
heartbeat:

| Metric      | Description                              |
| ----------- | ---------------------------------------- |
| CPU percent | Process CPU utilisation at sample time   |
| RSS bytes   | Resident set size (physical memory used) |
| Goroutines  | Number of active goroutines              |

The `/api/health/status` response has a `components` table that puts these
heartbeat records together. If the registry key of a component expired (the TTL
ended without a new heartbeat), osapi reports the component as unreachable.

Each row has the build version of the component's binary, so a mixed fleet shows
which hosts run an older build. Example registry output:

```
Components (3):
  TYPE          HOSTNAME     STATUS  CONDITIONS  AGE    CPU %  MEM       VERSION  ADDRESS
  controller    api-server   Ready   -           7h 6m  2.10   128.0 MB  v0.2.1
  ├─ api                     ok      -                                          http://0.0.0.0:8080
  └─ heartbeat               ok      -
  nats          nats-server  Ready   -           7h 6m  0.30   64.0 MB   v0.2.1
  └─ server                  ok      -                                          nats://localhost:4222
  agent         web-01       Ready   -           7h 6m  1.20   96.0 MB   v0.2.1
  └─ heartbeat               ok      -
```

## Sub-Component health

Each component publishes the status of its internal services with its heartbeat.
The `/api/health/status` endpoint puts these parts together from the registry.
Thus an operator can see the health of each internal service on all hosts, also
in a deployment with many nodes.

Each component reports only its own sub-components. The answer lists them under
the component's registry entry, as `components`, sorted by name. The tables name
each one with its type, as the heartbeat does:

| Component  | Sub-Components                                                                                              |
| ---------- | ----------------------------------------------------------------------------------------------------------- |
| controller | `controller.api`, `controller.heartbeat`, `controller.metrics`, `controller.notifier`, `controller.tracing` |
| agent      | `agent.heartbeat`, `agent.metrics`                                                                          |
| nats       | `nats.server`, `nats.heartbeat`, `nats.metrics`                                                             |

Sub-components report a status (`ok`, `disabled`, or `error`) and an optional
network address and URL. One with the status `error` also reports why, such as
the loop that failed. `osapi client health status` prints each one under its
component, as a tree. The controller also checks its connection to NATS and to
KV, and the space of the job store, for each answer. These are in `checks`, each
with its name (`nats`, `kv` or `job_store`), its status and, when it failed, its
error.

The check `reconcilers` is one check for all the reconcilers, with the loops of
the agents and of NATS. It is up to 15 seconds old:

| Status   | Meaning                                               | Overall status |
| -------- | ----------------------------------------------------- | -------------- |
| `ok`     | No reconciler has an error, and none is paused        | No change      |
| `paused` | A person paused a reconciler, and none has an error   | No change      |
| `error`  | A reconciler has an error, or the list cannot be read | `degraded`     |

Its `error` has the counts and the names, such as
`2 have an error: cluster, hostname; 1 paused: nats-cert`. It does not have the
error of a reconciler. `osapi client reconciler get --name cluster` shows that,
with the result of each key. The readiness probe does not read this check, so a
reconciler with an error does not stop the traffic to the controller.

The check `rollout` is the state of the rollout of the Cluster spec, which
[`osapi client cluster rollout get`](../../usage/cli/client/cluster/rollout/get.md)
prints. A controller with no bucket for the spec has no such check:

| Status    | Meaning                                                       | Overall status |
| --------- | ------------------------------------------------------------- | -------------- |
| `ok`      | The spec has no plan, or its rollout runs or is done          | No change      |
| `waiting` | A gate of the next batch waits for an admin                   | No change      |
| `error`   | The rollout stopped, or the spec or its record cannot be read | `degraded`     |

Its `error` has the revision, and the ID of the gate or the count of the
failures, such as `revision 7 waits for the approval of gate 7-2`. It does not
have the reason of a denial.

## The timeline of a component

Each controller and each NATS server writes the events of its own process to the
state bucket, as an agent writes its timeline. `/api/health/timeline` and
`osapi client health timeline list` read them, newest first, a page at a time.
They need the `health:read` permission. `--component` and `--host` show the
events of one type or of one host. A token with a target scope gets only the
events of its hosts.

| Event            | When                                               | Message                                     |
| ---------------- | -------------------------------------------------- | ------------------------------------------- |
| `started`        | The first registration of the process              | The version                                 |
| `stopped`        | The process stops                                  |                                             |
| `health_changed` | A sub-component has a new status                   | The part, the old and new status, the error |
| `lease_taken`    | The controller takes the lease of a reconciler     | The reconciler                              |
| `lease_lost`     | Another controller takes the lease of a reconciler | The reconciler                              |
| `cert_rotated`   | NATS serves its next certificate                   | The previous and current fingerprints       |

The key of an event is `component.<type>.<host>.<event>.<unix nanoseconds>`. The
bucket has no TTL, and nothing deletes an event. The controller and NATS read
their config at the start, so a new config is a `stopped` and a `started`. The
Cluster reconciler applies the config of each host, and
`osapi client reconciler timeline list --name cluster` shows each apply. A write
that fails is in the log of the process: the process runs on.

## Metrics server health probes

In addition to the controller's REST health endpoints, each component's metrics
server also exposes lightweight probes on its own port. These are separate from
the REST API health checks and require no authentication.

| Endpoint        | Port (default)     | Description                             |
| --------------- | ------------------ | --------------------------------------- |
| `/health`       | 9090 / 9091 / 9092 | Liveness. Always returns 200            |
| `/health/ready` | 9090 / 9091 / 9092 | Readiness. 200 when ready, 503 when not |

Use these probes to monitor each component without the controller API. Each
metrics server listens on `localhost` by default. Thus a Kubernetes pod spec or
an external load balancer can probe the metrics server of the agent or of NATS
only after you set `<component>.metrics.host` to an address of the host. Refer
to [Endpoints](metrics.md#endpoints) for the setting.

Refer to [Metrics](metrics.md) for probe details and a Kubernetes example.

## Condition notifications

When conditions fire, the notification system dispatches alerts. Refer to
[Notifications](notifications.md) for the notification backends, configuration,
and re-notification settings.

## Configuration

The health check endpoints (`/api/health` and `/api/health/ready`) need no
authentication. They must work before clients have tokens. The
`/api/health/status` endpoint needs a valid JWT with the `health:read`
permission.

Health checks need only the standard server and authentication settings. Refer
to [Configuration](../plan.md#the-config-file) for the full reference,
[CLI Reference](../../usage/cli/client/health/health.mdx) for usage and
examples, or the [API Reference](/gen/api/health-check-api-health) for the REST
endpoints.

## Permissions

The [health](../../reference/endpoints/fleet/health.md) reference page gives the
permission of each method.

## Related

- [CLI Reference](../../usage/cli/client/health/health.mdx): health commands
- [API Reference](/gen/api/health-check-api-health): REST API documentation
- [Architecture](../../architecture/architecture.md): system design overview

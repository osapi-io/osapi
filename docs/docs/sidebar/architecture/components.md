---
sidebar_position: 2
---

# Components

osapi is one binary that runs three processes. The processes can be on one host
or on many hosts. `osapi nats start`, `osapi controller start` and
`osapi agent start` run each process. On a real host, each process is a service
with its own user, which `osapi install` makes. `osapi install` installs the
three on one Linux host, and `osapi install --agent` installs only the agent.

## NATS server

The NATS server connects all the other parts. It carries each job from the
controller to the agents, and each result back. It also keeps the state of osapi
in JetStream: the jobs, their results, the agent registry, the uploaded files
and the audit log. [State and storage](state.md) lists each one.

osapi has an embedded NATS server with JetStream, so you do not need to install
NATS. The server listens on port 4222 by default (`nats.server.port`). It keeps
the JetStream files in `nats.server.store_dir`. With
`nats.server.jetstream.key_file`, it encrypts them.
[Encryption at rest](../operate/nats.md#osapis-nats) tells how.

Use an external NATS cluster if the hosts are in more than one site, or if NATS
must continue to operate when a host stops. Set `controller.nats` and
`agent.nats` to the address of the cluster. Do not start the embedded server.

The server authenticates its clients in one of these modes (`nats.server.auth`):

- no authentication
- a user name and a password
- an NKey
- operator mode, with a credentials file for each user

Each client sets its own mode in its `nats.auth` section.
[Running osapi on your NATS](nats.md) tells a NATS administrator what to
provision for each mode.

## Controller

The controller is the control plane. It does not run a command on a host, and it
needs no privileges on a host. It runs these parts:

- **The REST API** on port 8080 (`controller.api.port`). The API checks the
  token of each request and validates the input. Then it makes a job from the
  request and waits for the result. It waits up to `controller.api.job_timeout`
  (30 seconds). The routes are under `/api/`. `/api/node/{hostname}/...` is for
  work on hosts. `/api/job`, `/api/agent`, `/api/audit`, `/api/file` and
  `/api/health` are for the resources of the controller.
  [How a request runs](request-flow.md) follows one request.
- **The management UI.** It is in the binary, and the same HTTP server sends it
  when `controller.ui.enabled` is set. Refer to [UI](ui.md).
- **The audit log.** The controller records each authenticated request in its
  own stream. Refer to [Security](security.md#audit).
- **Enrollment.** The controller keeps the agents that wait for acceptance, and
  it signs each job that it puts on the queue. Refer to
  [Security](security.md#which-agent-can-answer).
- **A heartbeat** in the registry. With it, `osapi client health status` shows
  the controller and each of its parts.
- **The reconcilers.** The `conditions` reconciler sends a notification when the
  conditions of a component change. Refer to
  [Reconcilers](../development/reconcilers.md) and
  [Observability](observability.md).
- **A metrics server** on its own port, `localhost:9090` by default
  (`controller.metrics.host` and `controller.metrics.port`), with `/metrics`,
  `/health` and `/health/ready`.

## Agent

The agent runs on each managed host and does the work. When it starts, it does
these steps:

1. It reads its **machine ID** through gohai, such as `/etc/machine-id`. If it
   has no machine ID, it does not start. The machine ID is the identity of the
   agent. The hostname is only a display name, and it can change.
1. It makes or loads its key pair and **enrolls** with the controller. It waits
   until an administrator accepts it.
1. It runs a **preflight**. A group that gives root, or a capability, stops the
   agent. A root broker that does not answer gives a warning.
1. It makes the **provider** for each behavior and domain on its platform. It
   writes to the log the behaviors that its platform does not support.
1. It subscribes to the job subjects for its machine ID, for `_any`, for `_all`
   and for each of its labels.

While the agent runs, it does these tasks:

- It writes a heartbeat to the registry every 10 seconds.
- It collects **facts** about the host every 60 seconds
  (`agent.facts.interval`), for example the interfaces, the routes and the
  memory.
- It examines its conditions, for example disk pressure and memory pressure.
- It runs up to `agent.max_jobs` reads and up to `agent.max_jobs` changes at the
  same time.

The agent runs as the `osapi` user, without privileges, and never as root. An
operation that needs root goes to the **root broker**,
`osapi agent privileged serve`, on a Unix socket. The broker runs only the calls
and the steps that a behavior declares, for a behavior that the admin enabled on
the host. An operation of a behavior that is not enabled fails, and does not do
something that you do not expect.
[Least privilege](../operate/secure/least-privilege.md) tells how to enable a
behavior.

## The background loops

Each background loop of the three processes is a
[reconciler](../development/reconcilers.md), such as the heartbeat of an agent
or the answer to the joins. Each loop has its own queue, so a slow read of NATS
in one loop does not hold a different one. A run has a deadline, and a run that
fails starts again.

[`osapi client reconciler list`](../usage/cli/client/reconciler/list.md) shows
each loop with its process and its first error. Use it first when a part of
osapi does not do its work. The controller reads the loops of an agent from its
registration, when the key of the agent signed it.
[`osapi client health status`](../usage/cli/client/health/status.md) shows
`controller.pki` and `controller.heartbeat` as `error` while one of their loops
has an error.

## What each process needs

| Process     | Listens on                            | Needs on the host                                  | Keeps state in                 |
| ----------- | ------------------------------------- | -------------------------------------------------- | ------------------------------ |
| NATS server | 4222, and a metrics port              | A directory for JetStream                          | JetStream                      |
| Controller  | 8080 for the API and UI, 9090 metrics | No privileges                                      | NATS                           |
| Agent       | A metrics port, when it is enabled    | The root broker, for the behaviors that you enable | NATS, and the files it manages |

## Built on

| Dependency                    | Purpose                                             |
| ----------------------------- | --------------------------------------------------- |
| [Echo][]                      | The HTTP framework of the REST API                  |
| [Cobra][] / [Viper][]         | The CLI framework and the configuration             |
| [NATS][] / JetStream          | Messages, the KV store and streams                  |
| [oapi-codegen][]              | Code generation for the OpenAPI strict server       |
| [OpenTelemetry][]             | Distributed traces and Prometheus metrics           |
| [gohai][]                     | Every read of the host: facts, metrics, processes   |
| [golang-jwt][]                | JWT creation and validation                         |
| `nats-client` / `nats-server` | Related repositories, pinned by version in `go.mod` |

## Design details

- [The job system](https://github.com/osapi-io/specs/blob/main/components/osapi/job-system.md)
  and
  [transport](https://github.com/osapi-io/specs/blob/main/components/osapi/transport.md)
  tell how the processes communicate.
- [Providers](https://github.com/osapi-io/specs/blob/main/components/osapi/providers.md)
  and
  [running commands](https://github.com/osapi-io/specs/blob/main/components/osapi/exec.md)
  tell what the agent does on a host.

[Cobra]: https://github.com/spf13/cobra
[Echo]: https://echo.labstack.com
[Viper]: https://github.com/spf13/viper
[NATS]: https://nats.io
[oapi-codegen]: https://github.com/oapi-codegen/oapi-codegen
[gohai]: https://github.com/osapi-io/gohai
[golang-jwt]: https://github.com/golang-jwt/jwt
[OpenTelemetry]: https://opentelemetry.io

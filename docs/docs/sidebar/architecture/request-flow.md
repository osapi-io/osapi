---
sidebar_position: 3
---

# How a request runs

Each change and each read of a host is a job. A client does not send a request
to an agent. It sends the request to the controller. The controller puts a job
on the queue for the agents that the request targets, and waits for their
results.

```mermaid
sequenceDiagram
    participant CLI
    participant C as Controller
    participant N as NATS
    participant A as Agent

    CLI->>C: PUT /api/node/web-01/sysctl/vm.swappiness
    C->>C: check the token, the permission and the input
    C->>N: write the job to the job-queue bucket
    C->>N: publish a notification on jobs.modify.host.<machine ID>
    N->>A: deliver the notification
    A->>N: read the job, record status events
    A->>A: run the method with the provider
    A->>N: write the result to the job-queue bucket, under responses
    C->>N: read the result
    C-->>CLI: 200 {job_id, results}
```

## Before a job is queued

The controller refuses a request before it makes a job in these cases:

- The token is missing or not valid (401).
- The token does not give the permission of the operation (403). Each operation
  needs one permission, for example `sysctl:write`. [Security](security.md)
  tells how a token gets permissions.
- The target is not a known agent, a label, `_any` or `_all` (400).
- The input breaks a rule, for example a missing field or a key that is not the
  name of a kernel parameter (400).

A refused request makes no job. If it had a valid token, it makes an audit
entry.

## Targeting

`--target` on the CLI, or `{hostname}` in the route, selects the agents that
receive the job:

| Target          | Sends the job to                                              |
| --------------- | ------------------------------------------------------------- |
| `web-01`        | That agent, by hostname or machine ID                         |
| `_any`          | One agent that can run the job. The agents share one consumer |
| `_all`          | All agents                                                    |
| `group:web.dev` | Each agent whose `group` label is `web.dev` or starts with it |

A job to `_any` goes to one agent. Each agent takes the jobs of `_any` from one
consumer that all of the agents share, so NATS gives each job to one of them.
Before the job goes out, the controller reads the registry. When no ready agent
runs the method on its platform, the request is a 400 on the target, which names
the reasons, such as `1 agent is cordoned`. A ready agent is not drained, not
cordoned and not pending. An agent that is drained after the check, or whose
build does not have the operation, gives the job back at once. NATS then gives
it to the next agent, up to `agent.consumer.max_deliver` times. A job that no
agent takes is a dead letter, and its row is `timeout`. The shared consumer
holds one pull request of each agent, and NATS refuses a pull request past
`agent.consumer.max_waiting`, 10000 by default. Set it above the number of
agents.

The controller changes a hostname to the machine ID of the agent before it
publishes. Thus an agent continues to receive its work when its hostname
changes.

A label has parts with dots between them. An agent takes the work of each prefix
of each label. For example, an agent with `group: web.dev.us-east` receives work
for `group:web`, `group:web.dev` and `group:web.dev.us-east`. An agent can have
up to five labels.

For reads and for changes, each agent uses two JetStream consumers: the consumer
of `_any`, which all of the agents share, and its own. Its own consumer filters
on `_all`, on its machine ID and on each prefix of each label. When its labels
change, the agent changes the filters of the consumer. Thus a fleet of 1000
agents has 2002 consumers on the stream, whatever their labels.

`agent.max_jobs` is the limit of each kind: the agent runs at most that number
of reads and that number of changes at the same time. The two consumers of a
kind share its limit, and the agent takes a job only when it has a free place of
the kind. Thus a busy agent does not take a job of `_any`, and a different agent
gets it. A read does not wait for a change. A consumer that waits for a job
holds one place for at most 5 seconds. Thus with `agent.max_jobs` 1, a job can
wait up to 5 seconds for its place.

The consumer of an agent is durable, and its name has the machine ID of the
agent. NATS removes a consumer that has no fetch for
`agent.consumer.inactive_threshold`, 24 hours by default. Thus a host that gets
a new machine ID, such as a rebuilt VM, does not keep its old consumer in the
stream. An agent that starts again in that time continues with the same
consumer. The agent sets the threshold each time it starts, so a consumer that
had no threshold gets it.

A new consumer gets only the jobs that come after NATS makes it. Thus a new host
does not run the jobs that the stream kept from before. An agent that starts
again with the same consumer gets the jobs that came while it was gone. Keep the
threshold at or above `nats.kv.ttl`. Then the consumer of an agent that was gone
stays while the stream keeps a job for it.

A change of the filters keeps the position of the consumer. Thus a label that an
agent gets while it runs takes only the jobs that come after the change. The
agent reads the labels of the controller's config of the agent before it starts
its consumers, so the first filters have them. A label that changed while the
agent was gone takes the jobs of that label that came after the last fetch of
the agent.

NATS does not change the deliver policy or the max waiting of a consumer that
exists. When the agent finds a consumer with a different deliver policy, such as
one that an earlier version made, or with a lower max waiting, it removes the
consumer, makes it again and logs a warning. Thus an upgraded agent gets its
consumers with no operator action. The agents share the consumers of `_any`, so
a consumer keeps the highest max waiting of the agents. An agent with a lower
value updates the consumer with its own config, but keeps the max waiting of the
consumer. Thus agents with different values do not remove the consumer of each
other. To lower the value, set it on each agent, then delete the consumer.

If the agent cannot make or bind a consumer, for example when the stream has its
maximum number of consumers, it reports the `ConsumersUnavailable` condition and
tries again each 10 seconds. Refer to
[Agent lifecycle](agent-lifecycle.md#node-conditions).

## The job

The controller writes the job to a KV bucket, and the job stays there. The
stream carries only a notification that points to the job. Reads and changes go
on different subjects, `jobs.query.*` and `jobs.modify.*`. Thus an agent can
process them differently. The controller signs the job. The agent checks the
signature before it runs the job.

The job and its notification go together, at `nats.kv.ttl`, one hour by default.
That one setting is the TTL of the job in the KV bucket and the maximum age of
its notification in the stream. An agent that gets a notification whose job is
gone, such as a job that a person deleted, ends the notification at once. It
does not come again, and it does not become a dead letter.

The agent records each step as a status event on the job. Then it runs the
operation and writes its result to the response bucket. osapi does not store the
status of a job. It calculates the status from the events and the responses when
you read the job:

| Status         | Meaning                                                                   |
| -------------- | ------------------------------------------------------------------------- |
| `submitted`    | The controller put the job on the queue                                   |
| `acknowledged` | An agent received the job                                                 |
| `started`      | The agent runs the job                                                    |
| `completed`    | The job ran and succeeded                                                 |
| `failed`       | The job ran and did not succeed                                           |
| `skipped`      | The host cannot do the job, for example a Debian operation on Rocky Linux |
| `not_found`    | A read found no item: the host does not have it. It is not a failure      |
| `timeout`      | No answer in `controller.api.job_timeout`                                 |
| `refused`      | The controller refused the result: the admitted key did not sign it       |

`refused` is the controller's event, not the agent's. It outranks what the agent
reported, and the job counts it as failed. The agent then shows `Refused` with
the `KeyMismatch` condition in `osapi client agent list`.

`timeout` is not `failed`. It does not tell if the operation ran. The agent can
be gone, or it can still do the work and answer soon.

A job sent to many agents reports `processing` while some agents still run it,
and `partial_failure` when some agents failed.

A read that found no item on each host that answered is `not_found`. If some
hosts found the item, the job is `completed`. A write or an action on an item
that is not there is `failed`, because the change did not happen.

If an agent receives a job and does not acknowledge it, the agent receives the
job again, up to `agent.consumer.max_deliver` times. After that, the delivery
advisory of the job goes to the dead-letter stream, `JOBS-DLQ`.
`osapi client job deadletter list` shows the newest, each with the operation,
the target and the error of its job, and the UI shows them on the Jobs page.
`osapi client job retry --id` sends the job back to the queue as a new job. A
dead letter stays in the stream until `nats.dlq.max_age`, seven days by default.

The job goes at `nats.kv.ttl`, before its dead letter. Thus the `dead-letters`
reconciler of each controller keeps a record of the job of each new dead letter,
while the job is in the store: its ID, its target, the type of its operation and
its error. The record has no data of the operation, so it has no secret.
`osapi client job deadletter get --seq` and the page of the dead letter in the
UI show it, also when the job is gone. `job_status` is set while the store has
the job.

## The result

The controller waits for the result. It returns the result, with the ID of the
job, on the same request:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "hostname": "web-01",
      "status": "ok",
      "key": "vm.swappiness",
      "changed": true
    }
  ]
}
```

Each result is a list with one row for each host, for one host or for one
hundred. Each row has the name of the host and its status: `ok`, `failed`,
`skipped`, `not_found`, `timeout` or `pending`. Each status but `ok` has
`error`. A read on one host that finds no item answers 404.

A change reports `changed`. It is false when the host already had the requested
state. Thus the same request, when you run it a second time, changes nothing.

A broadcast waits for each agent that it expects. If an agent does not answer in
`controller.api.job_timeout`, the result gets a `timeout` row for it. A request
to one host gets the same row, after the controller reads the store of the
answers one time: the watch of the answers can be late under load, and an answer
that the store has is the result. If the controller cannot read the store, the
request fails with the error of the store. When nobody answers and the
controller expects no agent, the result has one `timeout` row with the target as
its host name. Thus the response always tells what happened on each host that
the request targeted.

The response of a timeout also has the `job_id`, because the job can still run.
Do not send the request again. Follow the job with its ID.

## Jobs after the request

The job and its results stay in NATS after the request returns, for
`nats.kv.ttl`:

```bash
osapi client job list --status failed
osapi client job get --id <job_id>
osapi client job retry --id <job_id>
osapi client job delete --id <job_id>
```

No command makes a job directly. The endpoint and the command of each operation
make its job, and they check the input for that operation.

## Design details

- [The job system](https://github.com/osapi-io/specs/blob/main/components/osapi/job-system.md):
  the subjects, the KV-first design, the statuses, the retries and broadcast.
- [Permissions](https://github.com/osapi-io/specs/blob/main/components/osapi/permissions.md):
  how osapi selects the permission of an operation.

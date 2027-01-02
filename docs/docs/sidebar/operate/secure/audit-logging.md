# Audit logging

OSAPI records a structured audit trail of each change. Audit entries capture who
made the change, what they did, and how long it took. This provides
accountability and supports compliance requirements.

## How it works

A middleware in the API server records audit entries automatically. Each
authenticated write makes an audit entry. osapi stores it in its own NATS
JetStream stream. No application code needs to log audit events. The middleware
does it.

```mermaid
sequenceDiagram
    participant Client
    participant Middleware as Audit Middleware
    participant Handler
    participant Stream as NATS Stream

    Client->>Middleware: API write
    Middleware->>Handler: forward request
    Handler-->>Middleware: response
    Middleware->>Stream: write audit entry
    Middleware-->>Client: response
```

A write is a request with a method that is not `GET` or `HEAD`, also a call of
an MCP tool that changes something. The client of a write gets its answer after
the stream stored its entry. The wait is at most
`controller.audit.store_timeout`, 5s by default. When the stream does not store
the entry in that time, the controller keeps the entry and tries it again after
each `store_timeout`. While an entry waits, the controller refuses each write
with `503 Service Unavailable` and the error
`the audit log is not available: the controller makes no change until it stores the entries that wait`.
The handler of a refused write does not run, so the controller makes no change
that has no entry. The stream can refuse an entry for good, such as an entry
that is larger than a NATS message. The controller does not keep such an entry,
because each retry gets the same answer. It logs the entry with
`audit entry of a write not stored`, counts it in `osapi_audit_dropped_total`,
and does not refuse the writes that follow.

A read, `GET` or `HEAD`, changes nothing, so it writes no entry. The span of its
request has the user, `enduser.id`, and the HTTP metrics of the server count it
by route. Thus the polls of the UI, of a script or of an MCP client do not fill
the stream, and the stream keeps the changes for `max_age`.

The controller sets the condition `AuditBehind` while an entry of a write waits,
while the last write to the stream failed, or while the stream is at `max_bytes`
and removes entries younger than `max_age`. `osapi client health status` and the
Health page show it. The metrics `osapi_audit_writes_total`,
`osapi_audit_write_seconds`, `osapi_audit_dropped_total`,
`osapi_audit_refused_total` and `osapi_audit_waiting` count the writes, their
time, the drops, the refusals and the entries that wait
([Metrics](../observe/metrics.md)).

Each audit entry contains:

| Field             | Description                                                |
| ----------------- | ---------------------------------------------------------- |
| `id`              | Unique entry identifier (UUID)                             |
| `timestamp`       | When the request was made                                  |
| `user`            | Identity from the JWT `sub` claim                          |
| `what`            | What it did, in words, such as `Paused reconciler cluster` |
| `roles`           | Roles from the JWT token                                   |
| `method`          | HTTP method (`POST`, `PUT`, etc.)                          |
| `path`            | Request path (e.g., `/node/hostname`)                      |
| `operation_id`    | OpenAPI operation ID (if available)                        |
| `source_ip`       | Client IP address                                          |
| `response_code`   | HTTP response status code                                  |
| `duration_ms`     | Request processing time in milliseconds                    |
| `trace_id`        | OpenTelemetry trace ID (when tracing is enabled)           |
| `job_id`          | The job the request created, when it created one           |
| `request_summary` | What the request asked for, redacted (see below)           |
| `steps`           | The step tree of the job, for at most 20 hosts             |
| `hosts`           | The count of the hosts of the job, by result               |
| `chain`           | The steps of each host on one line                         |

### What the request asked for

The client that called `command/shell` on a host, without the command, does not
tell what happened. Thus, for each method that changes something (`POST`, `PUT`,
`PATCH`, `DELETE`), the entry records `request_summary`. It is the request body
as JSON. osapi replaces the values of sensitive fields with `[redacted]`.

- **Redacted fields.** osapi finds them by name, at all levels, and upper case
  or lower case does not matter. Thus it also redacts a password in a list of
  users: `password`, `password_hash`, `secret`, `token`, `bearer_token`,
  `private_key`, `key_data`, `stdin`, `content`, `authorization`, `nats_keys`,
  `controller_keys`, `agent_keys`. It also redacts each input field of type
  `secret.Value`, by its name, and each secret key of the config, such as
  `controller.client.security.bearer_token` in the config of a Cluster spec. A
  reference, `secret://<vault>/<key>`, stays, so the entry shows which secret a
  request used.
- **The list is a deny list, not an allow list.** osapi records new fields by
  default. A summary with only the fields that somebody remembered does not help
  after an incident. A field with a secret has the type `secret.Value`, and a
  test fails a `string` input field with a name on the list.
- **A summary has a limit** of 2 KB. When osapi cuts it, it adds `…[truncated]`.
  osapi does not read a body of more than 64 KB. The entry says so. It does not
  keep the upload.
- **A body that is not JSON.** osapi records its content type and size. It does
  not store the body.

`job_id` connects an entry to the status timeline of its job. Thus "who asked
for this" and "what the agents did" are one trail, not two. A request that makes
no job has no `job_id`.

### The chain of the job

`steps` and `chain` record the
[behavior chain](../../features/platform/behavior-chains.md) of the job: the
calls of other behaviors that the method made on each host. `steps` is the tree
of each host. `chain` is the same tree on one line for each host, as
`osapi client job get` prints it:

```text
Chain:      web-01: managedfile update (changed)
```

The job client gives the steps to the entry when it collects the response of a
host. The entry records the steps also when a step failed, and the job failed on
the host. A broadcast records the steps of each host that answered before the
request returned. An entry keeps the steps of 20 hosts at most: the hosts that
failed first, then by hostname. `hosts` counts each host that answered with
steps, by result: `changed`, `unchanged` or `failed`. Thus the entry of a
broadcast to many hosts stays in one NATS message, and the job has the steps of
each host. A host that answers after the request returned, such as after a
timeout, is not in the entry. Its steps are in the job. A method that calls no
other behavior has no `steps`, no `chain` and no `hosts`.

A request with no job that writes a key that a host applies has one step: the
write, with the version that it gave the key. `osapi client agent config update`
records the write of the config of the agent:

```text
Chain:      web-01: agent config.set version 7 (changed)
```

The entry keeps the steps for the time that it keeps the entry. Thus the chain
of an entry stays after the job expires from the job bucket.

### Changes that do not go through the API

Some changes do not go through the API, and the log has them too. Such an entry
has an `actor`, the kind of who made the change, an `action` and a `target`. Its
`user` is the name of the actor:

| Actor        | User                                                   | Action                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | Target                                                                                                                                                          |
| ------------ | ------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `system`     | `auto_admit`                                           | `agent.admit`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | the machine ID                                                                                                                                                  |
| `system`     | `delete_after`                                         | `agent.delete` (200, or 500 when the delete fails)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | the machine ID                                                                                                                                                  |
| `system`     | `controller`                                           | `agent.refuse` (403): the first result of a machine whose signature is not its admitted key, one for each admitted key, also with more than one controller                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | the machine ID                                                                                                                                                  |
| `system`     | `controller`                                           | `key.rotate`: the switch to the next key of the controller, with the fingerprints of the previous key and the new key                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | `controller`                                                                                                                                                    |
| `system`     | `controller`                                           | `cert.rotate`: a step of the rotation of the certificate of NATS that the controller wrote in its record: `phase=start` with the next certificate, `refused` with the reason of NATS, `switch` with the reason `trusted` or `grace`, and `done` when NATS serves the next certificate, with the serial and the fingerprints                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | `nats`                                                                                                                                                          |
| `system`     | `controller`                                           | `agent.config.sign`: the controller signed the stored config of an agent again with its current key, after a switch or a start. The summary has the fingerprint of the key, and the config keeps its version and its values                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | the machine ID                                                                                                                                                  |
| `system`     | `agent_ttl`                                            | `nats.revocation.remove`: a revocation of a NATS user that is older than `controller.join.agent_ttl`. Two controllers can each write one for the same removal                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | the public key of the NATS user                                                                                                                                 |
| `system`     | `nats`                                                 | `natsauth.create` and `natsauth.update` of the credentials, `cert.create` of its certificates, `key.create` of the JetStream key, at its first start; `natsauth.update` again at a later start, when the templates of the scoped signing keys in `account.jwt` are not the ones of its version; `controller_key.next.keep`, `controller_key.next.endorse`, `controller_key.next.drop` and `controller_key.switch` of the files of the controller's key, which it follows in `nats.server.key_dir`, `controller_key.trust` of a key that it takes from `controller.pub` there, with the fingerprint, and `controller_key.take` of the key that a controller on another host sends with its credential for one use, with the machine of the controller; in a rotation of its certificate, `cert.create` of `nats.next.crt` and `cert.switch` to it, with the fingerprints and, for a switch, the reason `trusted` or `grace` | the directory of the credentials, the certificate or `jetstream`, or `controller-key`, or `nats` for a rotation                                                 |
| `system`     | `controller`                                           | `cert.create` of its certificates: at its first start, or a metrics certificate that names an old hostname. `key.create` of its signing key at its first start, with the algorithm of the key                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | `api` or `controller-metrics`                                                                                                                                   |
| `reconciler` | `reconciler:keycache`                                  | `agent.key.forget`: a controller removed the key of a machine from its cache, because the record of the machine changed in the enrollment bucket. Each controller that had the key writes one                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | the machine ID                                                                                                                                                  |
| `reconciler` | `reconciler:stale-machine`                             | `agent.name.free`: the leader freed the record of a name that no admitted machine has. An example is the claim of a join whose controller stopped before it wrote the admitted record. The record was older than `controller.pki.name_grace_period`. The summary has the name                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | the machine ID that the record gave                                                                                                                             |
| `reconciler` | `reconciler:agent-cache`                               | `agent.list.forget` (200): a controller dropped its cached list of the agents, because a registration in the registry has a hostname that the list does not have, or went. Each controller that had the list writes one                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | the machine ID                                                                                                                                                  |
| `reconciler` | `reconciler:job-evict`                                 | `job.evict` (200, or 500 when a purge fails after the removal of some jobs): the controller that holds the lease removed the oldest finished jobs of a full job store, with the count                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | the job bucket                                                                                                                                                  |
| `reconciler` | `reconciler:cluster`                                   | `agent.delete` (200, or 500 when a delete fails): the Cluster reconciler removed osapi from a host with `remove` in the Cluster spec                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | the machine ID                                                                                                                                                  |
| `reconciler` | `reconciler:cluster`                                   | `cluster.rollout.start` (200): a rollout of the Cluster spec starts, with the count of its batches and its hosts                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | the revision                                                                                                                                                    |
| `reconciler` | `reconciler:cluster`                                   | `cluster.rollout.gate` (200): a batch waits for its gate                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | the gate ID: the revision and the number of the batch, such as `7-2`                                                                                            |
| `reconciler` | `reconciler:cluster`                                   | `cluster.rollout.batch` (200): a batch starts, with the count of its hosts                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | the gate ID                                                                                                                                                     |
| `reconciler` | `reconciler:cluster`                                   | `cluster.rollout.hold` (200): a host of a batch is held, such as an offline host                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | the machine ID                                                                                                                                                  |
| `reconciler` | `reconciler:cluster`                                   | `cluster.rollout.stop` (200): the failed hosts pass `max_failures`, and the rollout stops                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | the revision                                                                                                                                                    |
| `reconciler` | `reconciler:cluster`                                   | `cluster.rollout.done` (200): the last batch ends, with the count of the failed hosts                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | the revision                                                                                                                                                    |
| `reconciler` | `reconciler:cluster`                                   | `cluster.cordon` (200): the cordon of a host for the upgrade of its binary, with its machine ID                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `reconciler` | `reconciler:cluster`                                   | `cluster.uncordon` (200): the end of the cordon of the upgrade, when the new agent is `Ready` or the upgrade fails, or at the next update of a host that an upgrade left cordoned                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `join-token` | the token's ID                                         | `agent.join` (200, or 403 when refused)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | the machine ID                                                                                                                                                  |
| `agent`      | the machine ID                                         | `agent.enroll.request` (202), the first request of a machine or one with a new key                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | the machine ID                                                                                                                                                  |
| `agent`      | the machine ID                                         | `agent.nats.renew` (200, or 400, 403, 500 when refused)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | the machine ID                                                                                                                                                  |
| `agent`      | the machine ID                                         | `job.cut` (200): a job that still ran at the end of `agent.shutdown_timeout`, with the job as the target; the controller writes it from the marker of the agent                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `agent`      | the machine ID                                         | `agent.rename`: a hostname that the agent reported, such as after a rename by hand                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | the machine ID                                                                                                                                                  |
| `local`      | the user of the operating system of a command          | `jointoken.create`, `jointoken.revoke`, `token.generate`, `key.create`, `key.rotate`, `cert.rotate`, `agent.privileged.enable`, `agent.privileged.disable`, `pending.rescue`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | the token's ID, the token's subject, the name of the key or the certificate, the behaviors that the command adds or removes, or the job ID of a rescue or `all` |
| `local`      | the user of the operating system of a command          | `natsauth.create`, `natsauth.update`, `natsauth.copy`, `nats.setup`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | the directory, the key file, or the server                                                                                                                      |
| `local`      | the user of the operating system of a command          | `osapi.uninstall`, before the uninstall stops a unit, with `purge`, and again with 500 and the error when the removal fails                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | the hostname                                                                                                                                                    |
| `local`      | the subject of the token of the run of `osapi cluster` | `cluster.apply` (200, or 500 when the run failed) and `cluster.reset` (200 before it removes a host, and 500 when the reset of a host fails), with the machine, the version, the hosts and the error                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | the URL of the cluster                                                                                                                                          |
| `local`      | the user of the operating system of a command          | `install.migrate` (200, or 500 with the error): a migration that `osapi install` or `osapi cluster apply` ran, with its name as the target                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `local`      | the user of the operating system of a command          | `install.limits` (200): the resource limits that `osapi install` wrote in the units and read back after the restart. The summary has each unit and directive, with its value as set and its value as read. A directive that systemd does not apply as set also has `differs`, with the reason. A run that writes no limit writes no entry                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | the units, with a comma between them                                                                                                                            |
| `user`       | the subject of the token of the request                | `install.migrate`: a migration in the answer of `install update` through the controller, with the host                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `reconciler` | `reconciler:cluster`                                   | `install.migrate`: a migration in the answer of the `install update` of a rollout                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |

`osapi cluster apply` and `osapi cluster reset` run on the computer of a person,
not on a host of the cluster, so the run keeps its entry in
`osapi-cluster.audit`, beside the cluster file, with the mode 0600. An apply
gives the entry to the controller at its end, with `POST /api/audit/local` and
the admin token of the run. A reset gives it before it removes a host, and gives
a second entry, with 500 and the error, when the reset of a host fails. When the
controller does not answer, the entry stays in the file, and the next run that
reaches the controller gives it. The controller sets who and when: the `user` of
the entry is the subject of the token, its `timestamp` is the time of the write,
and its `id` comes from the ID of the run and the subject. Thus a second send of
an entry writes nothing, and a token cannot write an entry in the name of a
different user. The user of the operating system and the time of the run are
`run_user` and `occurred_at`. The log then also has the entry of the request,
with the subject of the token. `osapi uninstall` writes its entry before it
stops the controller and NATS, and a second entry, with 500 and the error, when
the removal fails. A host with no controller has no audit log, and the command
logs a warning.

The target of `cert.create` is the name of the certificate, as
`osapi pki cert list` shows it, such as `nats-metrics`. The summary of
`cert.create` and `key.create` names the file. NATS and the controller keep the
entry of each write in `audit.pending`, in `nats.server.store_dir` or
`controller.pki.key_dir`, before the write. After the write, they mark the entry
written, or drop it when the write failed and no earlier write marked it. They
send each marked entry when the audit stream exists, also an entry of an earlier
write of a file that a later write changed, such as a certificate that rotates.
A start that fails after the write sends the entry at the next start. An entry
that a stop left between its write and its mark is sent when its file holds the
content of the write, and is dropped when the file does not. A pending file that
does not parse goes to `audit.pending.bad`, with a warning in the log. The
metrics certificate of an agent has its span and no entry, because an agent host
keeps no audit log.

A local command connects to NATS as the controller does, and writes its entry to
the audit stream. Under sudo, its actor is the user that sudo names in
`SUDO_USER`, not root. An entry never has the token or a secret: only its ID. An
entry of a request through the API has no `actor`.

A pending agent asks again each 10 seconds. Only its first request, or one with
a new key, is an entry, so the log does not fill with repeats. A rename through
the API has the entry of its request, so `agent.rename` is only a rename that no
request made.

`osapi nats auth ... create` and `pki key create` often run before NATS starts.
Then the change is made, and the command warns that the audit log does not have
it: `the change is not in the audit log`, with the error.

An agent host keeps no local audit log. Its config file sets only `agent`, so it
has no `controller.nats` to connect with. A local command there, such as
`pki key rotate --name agent`, writes no entry and says so once:
`an agent host keeps no local audit log`. The controller audits what reaches it:
a rotation is `agent.key.rotate`.

## Viewing audit logs

Query audit entries through the API or CLI. You can list recent entries
(paginated), get a specific entry by ID, or export all entries, a page at a
time. Refer to [CLI Reference](../../usage/cli/client/audit/audit.mdx) for usage
and examples, or the [API Reference](/gen/api/audit-log-api-audit) for the REST
endpoints.

To see the changes to one thing, filter the list by its target. The `target`
filter is an exact match on the `target` of an entry, and it reads the whole
log. For example, `osapi client audit list --target nats-metrics` lists each
entry of that certificate.

## Export

Export gets each audit entry, newest first, one page at a time. Use it to keep
entries for a long time. The audit entries in the NATS stream have a `max_age`
that you can set (30 days by default). An export keeps them before they expire.

The API gives a page of at most `limit` entries (1000 by default). The `next`
field of a page is the `after` of the page that follows. On the last page,
`next` is empty. The command reads each page until the last, and prints each
page when it reads it. Thus an export of a large log does not keep all of the
log in memory.

Without `--json`, the command shows each page as a table. With `--json`, each
page is one JSON document. To keep them, send the JSON to a file:

```bash
osapi client audit export --json > audit.json

# Count the entries
jq -s 'map(.items | length) | add' audit.json

# Find the entries of a user
jq '.items[] | select(.user == "ops@example.com")' audit.json

# Write one entry on each line (JSONL)
jq -c '.items[]' audit.json > audit.jsonl
```

## Sinks

A sink gets each audit entry from the controller, with no request. The type of a
sink sends the entries to a receiver, such as the collector of a SIEM. osapi has
the types `webhook`, `syslog` and `otlp`, and an extension can add a type
([A sink type of an extension](#a-sink-type-of-an-extension)). Give the sinks in
`controller.audit.sinks`. Each sink has a name, a type, where it starts, an
optional filter, and the `config` block of its type:

```yaml
controller:
  audit:
    sinks:
      - name: siem
        type: webhook
        start: new
        config:
          url: https://siem.example.com/osapi
          secret: secret://default/audit-webhook
      - name: logs
        type: syslog
        start: all
        actions: [agent., jointoken., PutNode]
        config:
          address: syslog.example.com:6514
          tls:
            enabled: true
            ca_file: /etc/osapi/syslog-ca.pem
      - name: otel
        type: otlp
        start: new
        config:
          url: https://otel.example.com:4318/v1/logs
          protocol: http
          headers:
            authorization: secret://default/otlp-token
```

- A webhook posts to an `https://` URL. Its `secret` is a reference to a key in
  a vault, never the key itself. Put the key in a vault first:
  `osapi client secret create --vault default --key audit-webhook`.
- A syslog sink sends to `address`, the host and the port of its server, over
  TCP. With `tls.enabled`, it uses TLS.
- An OTLP sink sends to `url` over TLS, with the `protocol` `http` or `grpc`.
  For `http`, the URL has the path of the logs, such as `/v1/logs`. For `grpc`,
  it has no path. Each value of `headers` is a reference to a vault, such as the
  token of the intake of a log store.
- `tls` takes the settings of each TLS client of osapi: `ca_file`,
  `fingerprint`, `cert_file` and `key_file`, and `server_name`.
- `start` is where a new sink starts: `new` gets the entries after the
  controller makes its consumer, and `all` gets each entry that the audit stream
  still keeps. It has no default, because a sink is an item of a list. The
  consumer keeps its start, so a change of `start` changes only a new sink. To
  start a sink again, rename it.
- `actions` is a list of prefixes. A sink with a list gets only an entry whose
  action starts with one of them. The action of an entry is its `action`, such
  as `agent.admit`, or for a request through the API its `operation_id`, such as
  `PutNodeHostname`. A sink with no list gets each entry.

`osapi config validate` refuses a sink with no audit stream, two sinks with one
name, a name that is not lower case letters, digits and hyphens, and a type that
the build does not have. It refuses a `start` that is not `new` or `all`, and a
prefix of `actions` that is not letters, digits, `.`, `_` and `-`, or that is
there twice. It refuses a key of a `config` block that its type does not have, a
value that breaks the rule of its key, and each problem that the check of the
type finds. For a webhook, these are a URL that is not `https://` or that has a
user, and a secret that is not a reference. It refuses a reference that names a
vault that the config does not have. It also refuses a `wait`, `timeout` or
`retry_min` of 0, and a `retry_max` below `retry_min`. `osapi cluster validate`
does the same checks.

<!-- osapi:config controller.audit -->

| Key                                                        | Type   | Default                                                                            | Environment                            | Description                                                                                                                                                                                                                                                                                                                                                   |
| ---------------------------------------------------------- | ------ | ---------------------------------------------------------------------------------- | -------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `controller.audit.store_timeout`                           | string | `5s`                                                                               | `OSAPI_CONTROLLER_AUDIT_STORE_TIMEOUT` | The longest wait for the audit log to store one entry (Go duration). A request that changes something gets its answer after the log stores its entry. When the log does not store it in this time, the controller keeps the entry, tries it again after each store_timeout, and refuses each request that changes something with 503 until the log stores it. |
| `controller.audit.sinks`                                   | list   | none: each sink that the controller pushes the log to; empty pushes none           | `OSAPI_CONTROLLER_AUDIT_SINKS`         | The sinks that the controller pushes each audit entry to, each with name, type and the config block of its type.                                                                                                                                                                                                                                              |
| `controller.audit.batch`                                   | int    | `100`                                                                              | `OSAPI_CONTROLLER_AUDIT_BATCH`         | The most audit entries in one delivery to a sink.                                                                                                                                                                                                                                                                                                             |
| `controller.audit.wait`                                    | string | `1s`                                                                               | `OSAPI_CONTROLLER_AUDIT_WAIT`          | How long one read of the audit stream for a sink waits for a new entry (Go duration).                                                                                                                                                                                                                                                                         |
| `controller.audit.timeout`                                 | string | `10s`                                                                              | `OSAPI_CONTROLLER_AUDIT_TIMEOUT`       | The longest time of one delivery to a sink (Go duration). When a controller stops, a different controller continues the delivery after three times this.                                                                                                                                                                                                      |
| `controller.audit.retry_min`                               | string | `1s`                                                                               | `OSAPI_CONTROLLER_AUDIT_RETRY_MIN`     | The wait after the first delivery to a sink that failed (Go duration). It doubles after each failure.                                                                                                                                                                                                                                                         |
| `controller.audit.retry_max`                               | string | `5m`                                                                               | `OSAPI_CONTROLLER_AUDIT_RETRY_MAX`     | The longest wait after a delivery to a sink that failed (Go duration).                                                                                                                                                                                                                                                                                        |
| `controller.audit.behind`                                  | int    | `1000`                                                                             | `OSAPI_CONTROLLER_AUDIT_BEHIND`        | The backlog of a sink, in entries, at which the controller sets the condition AuditSinkBehind.                                                                                                                                                                                                                                                                |
| `controller.audit.sinks[].name`                            | string | none                                                                               | none                                   | The name of the sink: lower case letters, digits and hyphens, at most 53. It also names its consumer of the audit stream, sink-<name>, and its reconciler, audit-sink-<name>.                                                                                                                                                                                 |
| `controller.audit.sinks[].type`                            | string | none                                                                               | none                                   | The type of the sink: webhook, syslog or otlp, or the type of an extension, such as acme.relay. osapi dsl sink list names each type of this build.                                                                                                                                                                                                            |
| `controller.audit.sinks[].start`                           | string | none: no default: a sink is an item of a list                                      | none                                   | Where a new sink starts: new, the entries after the controller makes its consumer, or all, each entry that the audit stream still keeps. The consumer keeps its start, so a change of start changes only a new sink.                                                                                                                                          |
| `controller.audit.sinks[].actions`                         | list   | none: empty gets each entry                                                        | none                                   | The prefixes of the actions that the sink gets, such as agent. or PutNode. The action of an entry is its action, or the operation ID of a request through the API.                                                                                                                                                                                            |
| `controller.audit.sinks[].config`                          | map    | none                                                                               | none                                   | The settings of the type. The struct of the type gives its keys.                                                                                                                                                                                                                                                                                              |
| `controller.audit.sinks[].config.url`                      | string | none                                                                               | none                                   | Type otlp: The https:// URL of the OTLP receiver: with the path of the logs, such as https://otel.example.com:4318/v1/logs, for http, and with no path, such as https://otel.example.com:4317, for grpc.                                                                                                                                                      |
| `controller.audit.sinks[].config.protocol`                 | string | none                                                                               | none                                   | Type otlp: The protocol of OTLP: http, protobuf in a POST, or grpc, the Export call of the logs service.                                                                                                                                                                                                                                                      |
| `controller.audit.sinks[].config.headers`                  | map    | none                                                                               | none                                   | Type otlp: The headers of each request, such as authorization. Each value is a reference, secret://<vault>/<key>, so that the config file has no token.                                                                                                                                                                                                       |
| `controller.audit.sinks[].config.tls.enabled`              | bool   | `false`                                                                            | none                                   | Type otlp: Connect with TLS. A URL that starts with https:// uses TLS without it.                                                                                                                                                                                                                                                                             |
| `controller.audit.sinks[].config.tls.ca_file`              | string | none: a certificate of the operator; empty trusts the system roots                 | none                                   | Type otlp: A PEM certificate to trust besides the system's roots, such as a private CA or the self-signed api.crt in the controller.pki.key_dir of a controller.                                                                                                                                                                                              |
| `controller.audit.sinks[].config.tls.fingerprint`          | string | none: the certificate of the server; empty checks it against the roots and ca_file | none                                   | Type otlp: The SHA-256 of the one certificate to trust, SHA256:<hex>, as osapi pki cert get gives it, in place of the roots, ca_file and the check of the name.                                                                                                                                                                                               |
| `controller.audit.sinks[].config.tls.cert_file`            | string | none: a certificate of the operator; empty sends none                              | none                                   | Type otlp: The PEM client certificate, for a server that asks for one (mutual TLS). Set it with key_file.                                                                                                                                                                                                                                                     |
| `controller.audit.sinks[].config.tls.key_file`             | string | none: a certificate of the operator; empty sends none                              | none                                   | Type otlp: The PEM private key of cert_file.                                                                                                                                                                                                                                                                                                                  |
| `controller.audit.sinks[].config.tls.server_name`          | string | none: empty checks the host of the address                                         | none                                   | Type otlp: The name to check the server's certificate against, when it is not the host of the address.                                                                                                                                                                                                                                                        |
| `controller.audit.sinks[].config.tls.insecure_skip_verify` | bool   | `false`                                                                            | none                                   | Type otlp: Accept any certificate of the server, so anyone in the path can read and change the traffic. For a test only: osapi logs a warning at each start that has it on.                                                                                                                                                                                   |
| `controller.audit.sinks[].config.address`                  | string | none                                                                               | none                                   | Type syslog: The host and the port of the syslog server, such as syslog.example.com:6514.                                                                                                                                                                                                                                                                     |
| `controller.audit.sinks[].config.tls.enabled`              | bool   | `false`                                                                            | none                                   | Type syslog: Connect with TLS. A URL that starts with https:// uses TLS without it.                                                                                                                                                                                                                                                                           |
| `controller.audit.sinks[].config.tls.ca_file`              | string | none: a certificate of the operator; empty trusts the system roots                 | none                                   | Type syslog: A PEM certificate to trust besides the system's roots, such as a private CA or the self-signed api.crt in the controller.pki.key_dir of a controller.                                                                                                                                                                                            |
| `controller.audit.sinks[].config.tls.fingerprint`          | string | none: the certificate of the server; empty checks it against the roots and ca_file | none                                   | Type syslog: The SHA-256 of the one certificate to trust, SHA256:<hex>, as osapi pki cert get gives it, in place of the roots, ca_file and the check of the name.                                                                                                                                                                                             |
| `controller.audit.sinks[].config.tls.cert_file`            | string | none: a certificate of the operator; empty sends none                              | none                                   | Type syslog: The PEM client certificate, for a server that asks for one (mutual TLS). Set it with key_file.                                                                                                                                                                                                                                                   |
| `controller.audit.sinks[].config.tls.key_file`             | string | none: a certificate of the operator; empty sends none                              | none                                   | Type syslog: The PEM private key of cert_file.                                                                                                                                                                                                                                                                                                                |
| `controller.audit.sinks[].config.tls.server_name`          | string | none: empty checks the host of the address                                         | none                                   | Type syslog: The name to check the server's certificate against, when it is not the host of the address.                                                                                                                                                                                                                                                      |
| `controller.audit.sinks[].config.tls.insecure_skip_verify` | bool   | `false`                                                                            | none                                   | Type syslog: Accept any certificate of the server, so anyone in the path can read and change the traffic. For a test only: osapi logs a warning at each start that has it on.                                                                                                                                                                                 |
| `controller.audit.sinks[].config.url`                      | string | none                                                                               | none                                   | Type webhook: The HTTPS URL that the webhook posts each batch to.                                                                                                                                                                                                                                                                                             |
| `controller.audit.sinks[].config.secret`                   | string | none                                                                               | none                                   | Type webhook: The reference, secret://<vault>/<key>, of the key of the HMAC-SHA256 signature of each batch, which the header X-Osapi-Signature carries.                                                                                                                                                                                                       |
| `controller.audit.sinks[].config.tls.enabled`              | bool   | `false`                                                                            | none                                   | Type webhook: Connect with TLS. A URL that starts with https:// uses TLS without it.                                                                                                                                                                                                                                                                          |
| `controller.audit.sinks[].config.tls.ca_file`              | string | none: a certificate of the operator; empty trusts the system roots                 | none                                   | Type webhook: A PEM certificate to trust besides the system's roots, such as a private CA or the self-signed api.crt in the controller.pki.key_dir of a controller.                                                                                                                                                                                           |
| `controller.audit.sinks[].config.tls.fingerprint`          | string | none: the certificate of the server; empty checks it against the roots and ca_file | none                                   | Type webhook: The SHA-256 of the one certificate to trust, SHA256:<hex>, as osapi pki cert get gives it, in place of the roots, ca_file and the check of the name.                                                                                                                                                                                            |
| `controller.audit.sinks[].config.tls.cert_file`            | string | none: a certificate of the operator; empty sends none                              | none                                   | Type webhook: The PEM client certificate, for a server that asks for one (mutual TLS). Set it with key_file.                                                                                                                                                                                                                                                  |
| `controller.audit.sinks[].config.tls.key_file`             | string | none: a certificate of the operator; empty sends none                              | none                                   | Type webhook: The PEM private key of cert_file.                                                                                                                                                                                                                                                                                                               |
| `controller.audit.sinks[].config.tls.server_name`          | string | none: empty checks the host of the address                                         | none                                   | Type webhook: The name to check the server's certificate against, when it is not the host of the address.                                                                                                                                                                                                                                                     |
| `controller.audit.sinks[].config.tls.insecure_skip_verify` | bool   | `false`                                                                            | none                                   | Type webhook: Accept any certificate of the server, so anyone in the path can read and change the traffic. For a test only: osapi logs a warning at each start that has it on.                                                                                                                                                                                |

<!-- /osapi:config -->

### How a sink gets the log

Each sink has its own durable consumer of the audit stream, `sink-<name>`. The
consumer keeps the position of the sink. The controller sends each batch of at
most `controller.audit.batch` entries, oldest first, and sends the next batch
only after the sink took the one before it. Thus a sink gets each entry at least
once, in the order of the log. A new sink starts at the oldest entry that the
stream keeps.

With more than one controller, each one reads the same consumer. NATS gives the
entries to one controller at a time, and keeps them with that controller while
it pulls. A controller that has a batch pulls at each try and during each wait,
and adds the new entries to the batch. When that controller stops, another one
continues after three times `controller.audit.timeout`. It gets the batch that
was on its way first, then the entries after it. Thus each entry goes to a sink
once, except after a failure. A receiver drops an entry that it got again by its
`id`.

The log never waits for a sink. A sink that is down or slow only falls behind.
Its backlog grows to the limits of the stream at most, `nats.audit.max_age` and
`nats.audit.max_bytes`: an entry that the stream removes is lost for each sink
that did not get it. A delivery that fails is tried again after
`controller.audit.retry_min`, then after twice as long each time, up to
`controller.audit.retry_max`.

A batch that the receiver refuses for good is a dead letter: an answer of 4xx
other than 408 and 429, such as 400 or 413, because each retry gets the same
answer. The controller logs it, writes `audit_sink.dead_letter` with the first
and the last `seq` of the batch and the error, and sends the next batch. The
stream keeps the entries, so an export gives them again. A batch of only dead
letters writes no entry, so a sink that refuses each batch does not fill the
log.

The controller sets the condition `AuditSinkBehind` while a sink has
`controller.audit.behind` entries or more to send. Its reason names each such
sink.

A webhook posts each batch as one JSON document. Each entry is the entry that
the stream keeps, with `seq`, its sequence in the stream. A gap in `seq` is an
entry that the stream removed before the sink got it:

```json
{
  "entries": [
    {
      "id": "0b6f4a54-3c1d-4b7e-9d8a-2f1e6c5b4a39",
      "timestamp": "2026-12-29T10:00:00Z",
      "user": "ops@example.com",
      "method": "POST",
      "path": "/api/node/hostname",
      "response_code": 200,
      "seq": 1287
    }
  ]
}
```

The header `X-Osapi-Signature` has `sha256=`, then the HMAC-SHA256 of the body
with the secret, in hex. Check it before you trust the body. An answer of 2xx
takes the batch. A 4xx other than 408 and 429 refuses it for good. Any other
answer, also a redirect, fails the try. The controller reads the secret from its
vault for each batch, so a new value of the secret takes effect at the next
batch.

A syslog sink sends each entry as one RFC 5424 message, with its length before
it (octet counting, RFC 6587). The facility is `log audit` and the severity is
`informational`, so the priority is 110. The time is the time of the entry, the
host is the host of the controller, the app is `osapi` and the message ID is
`audit`. The message is the entry as JSON, the same as an entry of a webhook:

```text
<110>1 2026-12-29T10:00:00.000000Z controller-01 osapi - audit - {"id":"0b6f4a54-3c1d-4b7e-9d8a-2f1e6c5b4a39",...,"seq":1287}
```

Syslog has no answer. Thus a batch that the TCP connection takes is delivered.

An OTLP sink sends each batch as one `ExportLogsServiceRequest`, so ELK, Loki,
Splunk or Datadog take the audit log at their OTLP intake, or through an
OpenTelemetry Collector. Each entry is one log record. Its body is the entry as
JSON, its time is the time of the entry, and its severity is `INFO`. Its
attributes are `osapi.audit.seq` and `osapi.audit.action`. The resource has
`service.name` `osapi-controller` and `host.name`, the host of the controller.
An answer of 2xx, or a gRPC `OK`, takes the batch. The controller reads each
header from its vault for each batch.

### A sink type of an extension

A sink type is a part of an extension, as a behavior is. Make a module with a
sink type, and build osapi with it:

```bash
osapi extension create --name acme.relay --kind sink --module example.com/acme/osapi-relay --json
cd acme-relay && go test ./...
go tool osapi xbuild --with example.com/acme/osapi-relay=. -o bin/osapi --json
bin/osapi extension get --name acme.relay --json
```

The type has a name, the struct of its `config` block, a check of the block, and
the function that opens a sink of it. The `osapi-extension` skill has the steps.
A sink with `type: acme.relay` then uses it. osapi gives the sink its consumer,
its retries, its status, its spans and its metrics, as for a built-in type.
`osapi dsl sink spec get --json` gives each part of a sink type. Refer to
[Sink DSL](../../development/dsl/sink.md) for the list.

### Each sink is a reconciler

Each sink is a reconciler of the controller, `audit-sink-<name>`, in each
controller. Each 10 seconds, it makes the consumer of the sink again when it is
gone, and reports the error of the last try of a delivery. Thus the Reconcilers
page and `osapi client reconciler get --name audit-sink-siem` show each sink
with its last run, its last error and its retries. The reconciler has no pause,
because the delivery would continue.

### The status of each sink

`osapi client audit sink list` shows each sink: where it sends, its reconciler,
its position (the `seq` of the last entry that it took), its backlog, and its
last delivery and its last error. The audit page links the reconciler of each
sink to its page. The audit page of the UI shows the same fields under the
table. Each controller answers the same status, because the position and the
backlog come from the consumer, and the controller that delivers writes the rest
to the state bucket.

```bash
osapi client audit sink list --json
```

Refer to [sink list](../../usage/cli/client/audit/sink/list.md) for the output.

### What a sink sends

The metrics of the controller measure what each sink sends, each with the labels
`osapi_audit_sink` and `osapi_audit_sink_type`:

| Metric                                             | Is                                                                |
| -------------------------------------------------- | ----------------------------------------------------------------- |
| `osapi_audit_sink_entries_total`                   | the entries that the sink took                                    |
| `osapi_audit_sink_bytes_total`                     | the bytes of those entries, as JSON                               |
| `osapi_audit_sink_batches_total`                   | the batches that the sink took                                    |
| `osapi_audit_sink_failures_total`                  | each try of a delivery that failed                                |
| `osapi_audit_sink_retries_total`                   | each try of a batch after its first try                           |
| `osapi_audit_sink_delivery_seconds`                | the time of each try, as a histogram                              |
| `osapi_audit_sink_backlog`                         | the entries that the sink did not take yet                        |
| `osapi_audit_sink_last_delivery_timestamp_seconds` | the time of the last delivery that the sink took, in Unix seconds |

The bytes are of the entries as JSON, so the count is the same for each type of
sink. An alert on `time() - osapi_audit_sink_last_delivery_timestamp_seconds`
finds a sink that stopped.

### Audit and spans

Each try of a delivery is a span, `audit.sink.deliver`, with the sink, its type,
the number of entries, the first and the last `seq`, the attempt, and
`osapi.audit.sink.result`, `delivered`, `failed` or `refused`. A batch that the
filter leaves empty sends nothing and has no span. No span attribute and no
metric label has a secret, the query of a URL or the content of an entry, and a
test checks it. A delivery writes no audit entry: it changes no state of osapi,
and each entry of a delivery would be a new entry to deliver. The make and the
delete of the consumer of a sink write `audit_sink.create` and
`audit_sink.delete`, and a dead letter writes `audit_sink.dead_letter`.

## Retention

osapi stores audit entries in a NATS JetStream stream, with retention settings
that you can set. When entries are older than `max_age`, or when the stream is
at its size limit, NATS removes the oldest entries automatically. If you must
keep entries for a long time, export them before they expire, or add a sink.

`max_age` is the limit of the log. When the stream is at `max_bytes` and its
oldest entry is younger than `max_age`, the size limit removes entries before
their time. The controller then sets `AuditBehind`, with the size, the age of
the oldest entry and the fix: raise `nats.audit.max_bytes`, or add a sink.

## Configuration

```yaml
nats:
  audit:
    stream: 'AUDIT' # JetStream stream name
    subject: 'audit' # Base subject prefix
    max_age: '720h' # 30-day retention (default)
    max_bytes: 52428800 # 50 MiB max stream size
    storage: 'file' # "file" or "memory"
    replicas: 1 # Number of stream replicas
```

osapi always keeps an audit log. An empty `stream` is an error: the controller
does not start, and a local command warns that its change is not in the audit
log, with an error that names `nats.audit.stream`.

When distributed tracing is enabled, each audit entry has a `trace_id` field.
Use it to find the OpenTelemetry trace of the entry.

Refer to [Configuration](../plan.md#the-config-file) for the full reference.

## Permissions

The [audit](../../reference/endpoints/audit/audit.md) reference page gives the
permission of each method.

## Related

- [CLI Reference](../../usage/cli/client/audit/audit.mdx): audit commands (list,
  get, export, sink list)
- [API Reference](/gen/api/audit-log-api-audit): REST API documentation
- [Configuration](../plan.md#the-config-file): full configuration reference

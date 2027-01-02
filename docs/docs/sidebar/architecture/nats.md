---
sidebar_position: 8.5
title: NATS subjects and roles
---

# NATS subjects and roles

osapi uses NATS for each message between its processes, and keeps its state in
JetStream. This page tells which subjects each process can use, and why.
[2. NATS](../operate/nats.md) tells how to set up a server.

## The roles

Each osapi process connects as a NATS user with the role of the process. The
server lets the user use the subjects of its role, and nothing else. An agent
has no JetStream admin, cannot read the secrets, the enrollment records, the
`reconcile` bucket of the reconcilers or the `cluster` bucket of the Cluster
spec, and cannot send a job. `osapi nats permissions get --role <role>` prints
each set.

An agent and a join user each read only their own inbox, `_INBOX_<role>_<id>`.
The ID is the username, the public key of the nkey or of the JWT, or the ID of
the join token. Each client of osapi starts its inbox with it. The controller
answers a request of an agent or of a join user only in an inbox of that role.

```mermaid
flowchart LR
    J[join user] -->|publish| JR(osapi.join.request)
    A[agent] -->|publish| ER(osapi.enroll.request)
    A -->|read and write| AB[(job-queue, registry, facts, state, file-state)]
    A -->|consume| JS[(JOBS stream)]
    A -->|read| OB[(file-objects)]
    C[controller] -->|publish| JP(osapi.jobs.*)
    C -->|publish| AU(osapi.audit.*)
    C -->|subscribe, answer once| JR
    C -->|subscribe| ER
    C -->|read and write| CB[(each bucket, with secrets, enrollment, reconcile and cluster)]
    S[setup] -->|create and update| ST[(each stream and bucket)]
```

| Role         | Who connects as it                                 | It cannot                                            |
| ------------ | -------------------------------------------------- | ---------------------------------------------------- |
| `controller` | the controller, and the local controller commands  | make or delete the job stream                        |
| `agent`      | each agent                                         | make a stream or a bucket, send a job, read a secret |
| `setup`      | `osapi nats setup`, and the embedded server itself | write a job, a secret or a record                    |
| `join`       | an agent with a join string, before its join       | anything but the join request                        |

## Why the join has its own user

A host that joins knows only its join string. Its bootstrap user can send the
join request, and nothing else. Thus a join string that leaks cannot read a job
or a secret. The controller admits the host by its token, and gives it its own
NATS user:

- **osapi's server and static users:** the agent user, which the agents share.
- **Operator mode:** a JWT for the agent's own key, signed with a scoped signing
  key. The template of the key holds the subjects of the agent role. Thus the
  controller cannot give an agent more than that role, also when the controller
  is not trusted.

- **Auth callout:** no user. The server asks the controller about each
  connection. The controller admits the agent's own NATS user key, which the
  agent sent at its join, and only while the machine is admitted.

A shared user does not let one agent answer for another. The controller admits
each agent by its own key, and checks the signature of each answer
([Agent identity](agent-identity.md)).

## What an agent can write

Each key that an agent writes has its machine ID, `<M>`:

| Bucket     | Keys                                                                                            |
| ---------- | ----------------------------------------------------------------------------------------------- |
| jobs       | `status.<job>.<event>.<M>.<t>`, `responses.<job>.<M>.<t>`, `pending.<job>.<M>`, `cut.<job>.<M>` |
| registry   | `agents.<M>`                                                                                    |
| facts      | `facts.<M>`                                                                                     |
| state      | `seen.<M>`, `timeline.<M>.<event>.<t>`                                                          |
| file state | `<M>.<hash of the path>`                                                                        |

Its own job consumers are `jobs-agent_query_<M>` and `jobs-agent_modify_<M>`.
The agent role names these keys and consumers with `{{name()}}`. The role also
names the shared consumers of `_any`. Thus in operator mode and with auth
callout, an agent cannot write the keys of another host, delete its jobs or use
its consumer. Each KV bucket that an agent writes takes no rollup, so a rollup
on a key of the agent cannot remove the keys of other hosts. The controller
refuses to give a NATS user to a machine ID with a character that is not a
letter, a digit, a dash or an underscore.

The drain flag of a host is `drain.<M>` in the reconcile bucket, which only the
controller writes. The agent reads its own.

A user that the agents share, such as a static user or a password, can write the
keys of each machine: the server cannot tell one agent from another.

## How a revocation cuts an agent from NATS

In operator mode, the NATS server checks the JWT of an agent, not its admission.
Thus the controller tells the server when it removes a machine. A revocation, a
rejection or a delete of an admitted machine adds the agent's NATS user to the
revocations of osapi's account. The controller signs the account again with an
operator signing key, and sends it to the server as a user of the system
account. The server closes each connection of that user at once, and refuses
each JWT of the user from before the revocation.

The server keeps the account that it gets in memory only. Thus the controller
records each revocation in the enrollment bucket. Its `revocation`
[reconciler](../development/reconcilers.md) sends the account again each minute
while a revocation is left. It runs in each controller, not only in the leader,
because only a controller with the account JWT file can send the account. Before
the controller signs a JWT of a user, it records the expiry of the JWT in the
enrollment bucket, and keeps the latest one. A revocation has that expiry, and
the controller removes the revocation after it, because each JWT that it refuses
has expired. A revocation with no recorded expiry stays. A user that the
controller renews with no record can have an older JWT with no expiry. The audit
log has a `nats.revocation.remove` entry for each removal. The account JWT holds
each revocation, and NATS takes 1 MiB at most. Thus the controller sets the
condition `RevocationsNear` while the account is 80 percent or more of it. A
machine that joins again gets a new NATS user, so the old revocation does not
stop it. A machine has one NATS user: when an admitted machine joins again, the
controller revokes the user that it had.

A setup with no `controller.join.revocation.account_jwt_file` file cuts a
revoked host only when its JWT expires. The controller renews a JWT only for a
host that is admitted, and only for the NATS user that the host joined with.
Thus `controller.join.agent_ttl` is then the longest time that a revoked host
stays on NATS. In each setup, osapi refuses each answer and each registration
that the revoked host signs.

## Design

[Agent join](https://github.com/osapi-io/specs/blob/main/components/osapi/agent-join.md)
in the specs has the design.

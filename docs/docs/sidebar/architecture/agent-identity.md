---
sidebar_label: Agent Identity & PKI
---

# Agent identity and PKI

An osapi agent identifies itself with a permanent machine ID. As an option, PKI
enrollment gives cryptographic trust between the agents and the controller.

## Machine identity

Each agent has two identity values:

- **Machine ID.** A permanent identifier, which the agent reads through gohai's
  `machine_id` collector. On Linux it is the first of these files that has an
  ID, in lowercase: `/etc/machine-id`, `/var/lib/dbus/machine-id` and
  `/sys/class/dmi/id/product_uuid`. It is the registry key. It does not change
  when the hostname changes.
- **Hostname.** A display name from the OS or from the `agent.hostname` config.
  It can change. Use it to target hosts and to read the output.

The agent reads its machine ID one time, when it starts, and waits at most 10
seconds for it. If it cannot read the machine ID, or the host has none, it does
not start. NATS subjects use the machine ID (`jobs.query.host.<machineID>`).
Thus the consumers do not subscribe again when the hostname changes. The agent
reads the hostname again at each heartbeat (10s) and updates it in the registry.

### CLI targeting

A hostname and a machine ID both work as targets. The controller changes a
hostname to the machine ID for the NATS subject automatically. A target that is
the machine ID of an agent is that agent, before any agent with that hostname:

```bash
# Target by hostname
osapi client node hostname --target web-01

# Target by machine ID
osapi client node hostname --target a1b2c3d4e5f6

# Broadcast to all agents
osapi client node hostname --target _all

# Target by label
osapi client node hostname --target group:web.dev
```

The output of `node list` and `node get` has the machine ID. Thus an operator
can identify an agent when its hostname changes. The management dashboard shows
the machine ID and the fingerprint on the agent cards. Use the Admission page,
under Fleet, to admit or reject a pending agent.

## PKI enrollment

PKI is always on. osapi uses the key pairs of its suite table. The `hybrid`
suite, the default of `crypto.suite`, signs with Ed25519 and ML-DSA-65, and
seals with HPKE MLKEM768-P256. The keys give each agent a cryptographic
identity, and they sign the jobs. An agent takes no job until the controller
admits it.

### Enrollment flow

Enrollment uses an accept and reject model, like Salt:

```mermaid
sequenceDiagram
    participant A as Agent
    participant N as NATS
    participant C as Controller
    participant O as Administrator

    A->>A: make agent.skey and agent.kkey in key_dir
    A->>N: publish osapi.enroll.request (machine ID, hostname, public keys)
    N->>C: deliver the request
    C->>N: record the machine as pending in the enrollment bucket
    Note over A: Pending: the agent takes no job
    A->>N: ask again each 10 seconds while pending
    O->>C: osapi client admission admit --machine-id ...
    C->>N: record the admitted key, publish osapi.enroll.response.<machine ID>
    N->>A: deliver the controller's public key
    A->>A: save enrolled-controller.pub
    Note over A: Ready: the agent takes jobs, and signs each answer
```

With `controller.pki.auto_admit`, the controller admits each request at once,
with no administrator. A join token also admits at once
([Join with a token](#join-with-a-token)).

1. **The agent makes its keys.** When the agent starts for the first time, it
   makes two keys in `agent.pki.key_dir` (`/var/lib/osapi/agent/pki` by
   default):

   | File         | Mode | Key                                                                   |
   | ------------ | ---- | --------------------------------------------------------------------- |
   | `agent.skey` | 0600 | Signing key: the suite ID, then the seed of Ed25519 and of ML-DSA-65. |
   | `agent.pub`  | 0640 | The public half of the signing key, with its suite ID.                |
   | `agent.kkey` | 0600 | Encryption key: the suite ID, then the seed of the MLKEM768-P256 key. |
   | `agent.epub` | 0640 | The public part of the encryption key, as text.                       |

   The agent writes `agent.epub` at each start. `osapi pki key list` reads the
   fingerprint of the agent from `agent.pub` and `agent.epub`. Thus a person who
   cannot read the private keys sees the fingerprint that the admission shows.

   One key does not do both jobs. The signing key signs. The encryption key
   opens the secrets that the controller seals for this agent
   ([Secrets](../operate/secure/secrets.md#sealed-values)). The agent makes each
   key only when its file does not exist.

   The user that runs the agent must own the directory. The agent does not
   replace a key that it cannot read, or half of a key pair, or a key of a suite
   that its table does not have. It writes the error to the log and stops. A new
   key is not the key that the controller accepted. Thus a host with a replaced
   key gets no work until you enroll it again. If you change the user of the
   agent, also change the owner of the directory
   (`chown -R osapi /var/lib/osapi/agent/pki`).

1. **The agent sends an enrollment request.** It publishes a request to the
   controller through NATS. The request has its machine ID, hostname, the two
   public keys and the fingerprint. The public encryption key is base64url, with
   no padding, of the suite ID and the key. The fingerprint is the SHA-256 of
   the public signing key, then the public encryption key, each with its suite
   ID. Thus the administrator who admits the fingerprint admits the two keys and
   their suite. The controller does not keep a request without a valid
   encryption key.

1. **The agent waits.** The controller stores the request in a JetStream KV
   bucket. The agent goes into the pending state and waits. **It publishes its
   request again each 10 seconds** until the controller accepts it.

   The first request goes over core NATS, which does not guarantee delivery. If
   the controller was down or a publish failed, the controller did not know the
   agent, and the agent stayed pending. A pending agent does not take jobs. Thus
   that state stayed until somebody restarted the process. The repeated request
   also fixes a controller that lost its pending entries. It is safe, because
   the controller keys acceptance by machine ID. The controller writes over the
   pending entry. It does not add one entry for each attempt.

1. **An administrator accepts the agent.** An administrator examines the pending
   agents, and accepts or rejects them with the CLI. When the controller accepts
   an agent, it sends back its own public key.

1. **The agent is ready.** The agent saves the public key of the controller as
   `enrolled-controller.pub`, and starts to verify job signatures. At the next
   restarts, the agent loads the controller key from disk and does not enroll
   again.

### An agent admitted with an X25519 key

Before osapi-io/osapi#1382, the encryption key of an agent was an X25519 key in
`agent.xkey`. Before osapi-io/osapi#2171, the agent had an Ed25519 key in
`agent.key` and a P-256 key in `agent.ekey`, and the controller had an Ed25519
key in `controller.key`. Each key, signature and sealed value now starts with
the ID of its suite, and a reader refuses a record with no suite ID. Thus the
upgrade is one switch:

1. Let the job queue empty. A job from before does not verify, and its sealed
   values do not open.
1. Upgrade the controller and the agents. Each process makes its new keys in
   `{prefix}.skey` and `agent.kkey`, and removes its old key files. NATS takes
   the new `controller.pub` as it takes the first key.
1. Admit each agent again, as below. The agent gets the new key of the
   controller with its admission.

The fingerprint of an upgraded agent changes. Its admitted record holds the old
key, and the controller cannot seal a secret to that key. Thus a job with a
secret for that agent fails at the controller with `seal the job key`. Admit the
agent again with its new key:

1. On the machine, delete `enrolled-controller.pub` in `agent.pki.key_dir`, and
   restart the agent. It sends a new enrollment request with the two keys. An
   agent that joined with a join string does this too: after its first join it
   reads its NATS user from `agent.pki.key_dir`, not the join string.
1. On the machine, run `osapi pki key get --name agent`.
1. Admit the machine with that fingerprint. The pending record shows the old
   fingerprint as `previous_fingerprint`.

### Join with a token

An agent can join with a join token in place of a request that waits for an
administrator. The administrator makes the token on the controller, and gives
the agent the join string that the command prints. The agent then needs the join
string and nothing else: no NATS settings and no credentials.

```bash
osapi controller join token create --expires 1h --uses 1
```

```yaml
agent:
  join: tls://nats.example.com:4222?fp=SHA256%3A...&ns=osapi&pass=...&token=osapi_jt_...&user=join
```

At its first start, an agent with a join string for NATS does these steps:

1. It makes its signing key and its encryption key in `agent.pki.key_dir`.
1. It connects to NATS as the bootstrap user of the string. That user can send
   the join request and nothing else. For a `tls://` server, the agent refuses a
   certificate whose fingerprint is not the one in the string.
1. It sends the join request: the token, its machine ID, its hostname and its
   two public keys, signed with its signing key.
1. A token that has not expired, has uses left and was not revoked admits the
   machine at once. The admission record names the token, as `join_token` in
   `osapi client admission get`.
1. The controller replies with its key and the agent's own NATS user. The agent
   saves the key as `enrolled-controller.pub`, and the user and the server's
   certificate in `nats-join.json` (mode 0600), connects with its own user, and
   starts to take jobs. Each later start with the same join string reads
   `nats-join.json`, and does not join again. A different string is a new join.

A join does not replace the keys of an admitted machine. When the controller
admitted the machine ID with different keys, it refuses the join with a 409 and
takes no use of the token. Delete the admission with
`osapi client admission delete`, then join again. A join with the name of a
different machine is also a 409 that takes no use
([A name is for one machine](#a-name-is-for-one-machine)). A join of a machine
that is revoked or rejected is permitted, because the token is the decision of
the operator. An enrollment request with different keys for an admitted machine
is pending, and `auto_admit` does not admit it: a request has no proof that it
comes from the machine. Compare its fingerprint with the host, then admit it.

```mermaid
sequenceDiagram
    participant A as Agent
    participant N as NATS
    participant C as Controller

    A->>A: make its keys and its NATS user key in key_dir
    A->>N: connect as the bootstrap user of the join string (pin fp)
    A->>N: request osapi.join.request (token, machine ID, keys, signed)
    N->>C: deliver to one controller of the queue group
    C->>C: check the signature, then take a use of the token
    C->>N: record the machine as admitted, naming the token
    C->>C: write the audit entry agent.join
    C-->>A: reply: controller key and the agent's NATS user
    A->>A: save enrolled-controller.pub and nats-join.json (or nats.creds)
    A->>N: connect again as its own user
    Note over A: Ready: the agent takes jobs
```

The bootstrap user can send the join request, and nothing else. A join that
fails, such as with an expired token, stops the agent with the reason. The join
string sets the addresses of NATS: `controller.join.urls`, or else
`nats.server.url`. A list names each server of a cluster, and the string has the
hosts in its address, with a comma between them, such as
`tls://nats-1.example.com:4222,nats-2.example.com:4222?token=...`. The users
default to the users of `nats.server.auth.users` with the roles `join` and
`agent`, or set `controller.join.user` and `controller.join.agent` for a server
that osapi does not run. In the reply, the controller seals the password of the
agent's user to the encryption key of the request. Only the agent that sent the
request can open it.

With `--transport https`, the agent joins over the controller's API in place of
NATS. The string is
`osapi://controller.example.com:8080?fp=SHA256%3A...&token=osapi_jt_...`, the
agent sends `POST /api/agent/join`, and it needs its NATS settings in its
config. A join over HTTPS that fails makes the agent ask to be admitted over
NATS, as above. The controller needs `controller.api.tls.enabled` for it,
because the join string pins the API's certificate.

### Auto-admit mode

For development and tests, set `controller.pki.auto_admit: true`. Then the
controller admits each machine that asks to join, without an administrator. Do
not use this in production.

### Commands

[4. Join hosts](../operate/join.md) has the commands that admit, reject, revoke
and delete a host, and that make a join token.

## Job signing

The controller signs each job payload with its private signing key before it
stores the job in the KV bucket. The payload is in a `SignedEnvelope`:

```json
{
  "payload": "<raw job JSON>",
  "signature": "<the suite ID, the Ed25519 signature, the ML-DSA-65 signature>",
  "fingerprint": "sha256:a1b2c3..."
}
```

Agents also sign their job responses with their own key pair before they write
them to the KV bucket. They use the same envelope.

### Verification and failures

The agent verifies the envelope of each job before it runs the operation.
Verification fails closed: the agent rejects the job and does not run it unless
the job passes all checks. The agent writes one of five reasons to the log,
records it as the termination reason of the job, and ends the `job.process` span
with it. Thus an operator can tell them apart:

- **Not enrolled.** The agent has no controller public key yet, because
  enrollment is pending or did not complete. osapi reports this separately from
  a bad signature, because it means "not trusted yet", not "somebody changed
  this job".
- **Missing or malformed signature.** The job data is not in a signed envelope,
  or the envelope has no value in a required field.
- **Invalid signature.** The signature of the envelope does not verify with the
  controller key of the agent, with the next key during a rotation of the
  controller's key, or with the previous key after it. Refer to
  [Key rotation](#key-rotation).
- **Different job.** The signed `id` is not the job ID in the notification.
- **Different subject.** The signed `subject` is not the subject of the
  notification. The subject names the target of the job: a machine ID, a label,
  `_any` or `_all`.

The controller also verifies the signature on the job response of an agent
before it uses it as a result. A response that fails verification is a failed or
missing result, never a successful result.

The agent signs the ID of the job in its response. The controller uses a
response only for the job that it names. For a job to one host, it uses only the
response that the machine of that host signed. It skips a response of a
different machine, and a verified response of a different job, and continues to
wait for the response of the target. The same rule selects the result of a
pending change, so the confirm goes to the target of the job. A job to `_any`,
`_all` or a label has no one target, so the controller uses the response of each
admitted machine. It shows each response with the hostname that it recorded for
the machine that signed it.

The controller also checks its own signature on a stored job before it shows the
job or sends it again, and checks that the signed ID is the ID of that job.

## Record signing

An agent writes the records of its machine to the KV buckets. Each other client
that can write a bucket can write these keys too, such as a different agent on
the same NATS user. Thus the agent signs each record with its own key pair, and
each reader verifies it:

| Record                   | Key                           | Bucket   |
| ------------------------ | ----------------------------- | -------- |
| The registration         | `agents.<M>`                  | registry |
| The facts                | `facts.<M>`                   | facts    |
| The time last seen       | `seen.<M>`                    | state    |
| An event of the timeline | `timeline.<M>.<event>.<time>` | state    |

`<M>` is the machine ID in lower case, with each character that is not a letter,
a digit or `_` as `_`. The agent reports its machine ID in this form, so the
admitted record, the signed machine ID and the key are the same string.
`/etc/machine-id` is in this form already. A machine whose ID has upper case or
`-` reports a different ID after the upgrade, and gets admission again.

At each heartbeat, the agent writes its registration again. Targeting reads it.
It reads the hostname that a job names, and the scheduling state, which decides
if the agent can get work. The labels that a label target selects do not come
from the registration. They are the labels of the join token of the agent, then
the labels of the controller's config of the agent over them, and only for a
registration that the admitted key of the agent signed.

Each record is in an envelope:

```json
{
  "bucket": "agent-registry",
  "key": "agents.a1b2c3d4e5f6",
  "machine_id": "a1b2c3d4e5f6",
  "sequence": 1798761600000000001,
  "time": "2027-01-01T00:00:00Z",
  "value": "<the record, in base64>",
  "signature": "<the suite ID, the Ed25519 signature, the ML-DSA-65 signature>"
}
```

The signature covers `osapi-record-v1`, the bucket, the key, the machine ID, the
sequence, the time and the value. Each field has its size before it. Thus a
record that somebody copies to a different key, bucket or machine does not
verify. The bucket is the name with its namespace, as the agent and the
controller both use it.

The sequence goes up by one at each write of the agent. At the first write, the
agent reads its registration, its facts and its time last seen. It starts above
the highest sequence of the records that its own key verifies, and above the
time of the write in nanoseconds. Thus a clock that goes back, or a restored VM,
does not give a lower sequence, and a record that a different key signed does
not move the sequence.

### What a reader takes

A reader takes a record when each of these is true:

- The bucket, the key and the machine ID of the record are the ones of the read.
- The admitted key of the machine signed it, or the key that a rotation
  replaced, in its grace period. The controller writes events of the timeline of
  a machine too, such as `admitted`, `drain` and `hostname_changed`, and signs
  them with its own key. A reader takes an event of a timeline that a controller
  key signed.
- The sequence is higher than the sequence of the last record that the reader
  took at the key. This applies to the registration, the facts and the time last
  seen, which the agent writes again. A second read of the same record is not a
  replay. Each reader keeps the sequences in memory.
- A registration or facts is not older than the TTL of its bucket and 5 minutes.
  The time last seen has no age, because it can be days old. An event of a
  timeline has its time in its key, which the signature covers.

Each record that the reader does not take has one of these reasons:

| Reason                  | Cause                                                                             |
| ----------------------- | --------------------------------------------------------------------------------- |
| `no signature`          | The value is not a signed record, such as a record of a release before signatures |
| `bad signature`         | No key of the machine verifies the signature, and no controller key for an event  |
| `wrong place`           | The record is of a different bucket, key or machine                               |
| `replay`                | The sequence is not higher than the sequence of the last record at the key        |
| `too old`               | A registration or facts is older than its bucket keeps it                         |
| `not admitted`          | The machine has no admitted key                                                   |
| `key store unavailable` | The controller cannot read the admitted keys, so it does not trust the record     |

The reader ignores such a record. A registration that the admitted key did not
sign is not in `agent list`, and gets no work. A registration of a machine that
is not admitted, or that the key store cannot check, is in the list as not
verified. Thus `admission list` shows a machine that waits for admission as
online. A broadcast expects a row only from a verified registration. An event of
a timeline that a key signed before a rotation of the key of the agent does not
verify after the grace period, and the timeline does not show it.

The controller counts each different record that it ignored. The metric
`records_ignored_total` counts them by kind and reason. For an admitted machine,
`osapi client health status` has a line with the host, the kind of the record,
the count and the reason:

```text
web-01: the controller ignored 2 registration records: bad signature
```

A record of a machine that is not admitted is only in the metric: the list of
the admissions shows such a machine. The count is of each controller, since its
start. The span of each read has `osapi.record.verified`, and
`osapi.record.reason` for a record that it ignored. A read of one record has the
result as a bool. A read of many records, such as `agent.list`, has the counts
`osapi.record.verified` and `osapi.record.ignored`, and each reason. A span
never has the value, the signature or a key.

At its start, after its key store is ready, the controller deletes each key
under `timeline.` and `seen.` of the state bucket whose value is not a signed
record. These are the records from before the signature, of each machine part.
The delete leaves each other key of the bucket, such as `component.`, `pki.` and
`drain.`. It writes the audit entry `record.sweep` with the count, and the span
`record.sweep`. The registry and the facts have a TTL, and the agent writes each
of them again.

### A hostname that changes

The machine ID and the key are the identity, and the hostname follows the
machine. A rename through osapi, by hand, or by a rebuild that keeps the machine
ID keeps the machine admitted, and the host keeps its timeline.

The controller watches the registry. When the key of a machine signed a
registration with a new hostname, the controller moves the record of the machine
to that hostname. A read of the agents does not change a record. Until the
record moves, the registration is not verified.

```mermaid
sequenceDiagram
    participant O as Operator
    participant C as Controller
    participant N as NATS
    participant A as Agent

    O->>C: osapi client node hostname update --target web-01 --name web-02
    C->>N: send the job to web-01
    N->>A: deliver the job
    A->>A: rename the host
    A->>N: register as web-02, signed
    A->>N: answer the job
    N->>C: the registration and the answer
    C->>C: no other admitted machine is web-02, so the record moves to web-02
    C->>N: timeline event hostname_changed
    O->>C: a request to --target web-02 finds the host
```

The answer of a hostname update moves the record at once only when the
registration already has the new name. An agent whose config sets
`agent.hostname` registers that name after a rename of the host. Thus its record
keeps that name, and a target of that name still finds the host.

### A name is for one machine

A job and its sealed secrets go to a name. Thus the hostname of an admitted
machine, and its machine ID, are not the name of a different machine. The
machine holds its name online and offline. The controller checks the name at
each event that gives one:

| Event                         | When a different machine holds the name                          |
| ----------------------------- | ---------------------------------------------------------------- |
| `client node hostname update` | 400 on `name`, and no job is made. The error names the machine   |
| A retry of such a job         | The same 400                                                     |
| A join with a token           | 409, and the token keeps its use                                 |
| `client admission admit`      | 409, and the request stays pending                               |
| `controller.pki.auto_admit`   | The request stays pending, and the log of the controller has why |
| A rename by hand on the host  | The record keeps the old hostname                                |

The check of an update is a rule of its `name` field, `free_hostname`, with the
other rules of the field. The API, the CLI, the SDK, the UI and `/mcp` all send
the request through it. A retry checks the stored input of its job with the same
rules. A join and an admit have no form, so the store of the admitted machines
checks them. Each of them reads the names in the same way.

A machine that asks for its own name passes, as after a rebuild that keeps the
machine ID. One name is also not for more than one host: an update with the
target `_all`, or a label, that is two or more hosts is a 400. A drained host is
one of these hosts, because it gets the job after its undrain. With `_any`, the
name must be free for each host that can take the job.

After a rename by hand to a held name, the host is still admitted, and its key
still signs its registration. The target of its machine ID works, so osapi can
rename it again:

```bash
osapi client node hostname update --target a1b2c3d4e5f6 --name web-03
```

A target of the held hostname goes only to the machine that holds it. When that
machine is offline, the error says which machine holds the name, and which
machine reports it too. The same rule selects the agent of
`osapi client agent get`, `drain`, `undrain` and `config`: a drain of the held
hostname never drains the renamed host. Use its machine ID there too.

A controller keeps its list of agents for 5 seconds. Thus for up to 5 seconds
after a name moves to a different machine, a job to that name can go to the
machine that had it before. A target of the machine ID does not have this limit.

To give the name to a different machine, rename the machine that holds it, or
delete its admission.

### What the controller checks

When the controller has a key for the agent, it verifies each registration
before it uses the registration for a decision:

1. The machine ID selects the stored record. The controller checks a
   registration that names a different agent with the key of **that** agent. It
   fails unless that agent signed it.
1. The signature must verify with the key that the controller recorded when it
   accepted the enrollment of the agent.
1. The hostname must be the hostname of the stored record. An accepted agent
   cannot answer for a host that it did not enroll as.

When a registration fails a check, the controller does not return an error to
the agent. The agent continues its heartbeats and stays in the list, but its
registration does not decide anything. Target resolution, label matching and
machine-ID targets do not see it. Work for that hostname continues to go to the
agent that enrolled with it. A registration that fails only the last check has
the signature of its machine, so the target of its machine ID reaches it. A job
to `_all`, `_any` or a label can still reach the agent of a registration that
fails a check, because each agent reads the jobs of those targets itself. The
controller seals the job key of a secret to an agent by a label only when the
admitted key of the agent signed its registration.

When more than one agent claims a target, the result is always the same. A
verified registration wins, then a machine ID before a hostname, then an agent
that is not pending, then the lowest machine ID. The order of the registry list
does not decide. Each check of a target uses this rule, so a check that accepts
a target and the resolution that sends the work agree on the agent. The
`osapi client agent` commands select the agent of a hostname in the same order.

### Check the state of a fleet

`osapi client agent list` and `GET /agent` report two separate fields for each
agent:

| Field        | Meaning                                                           |
| ------------ | ----------------------------------------------------------------- |
| `key_stored` | The controller has the key of this agent, from acceptance         |
| `verified`   | That key signed the last registration, and it claims its own host |

They answer different questions. `key_stored: false` means that the agent did
not enroll after the key store started. This is normal during a rollout. To fix
it, enroll the agent again. `key_stored: true` with `verified: false` means that
the controller can check this agent, and the data that arrived did not pass the
check. Examine it. Do not wait.

## Key rotation

### The agent's keys

`osapi pki key rotate --name agent` replaces the two keys of an admitted agent,
with no new admission. It makes the new keys beside the old keys, in
`agent.next.*`, and sends a `pki.RotateRequest` to the controller on the NATS
subject `join.rotate`, as the agent connects. The request has the machine ID,
the new public keys and the time. The old signing key and the new signing key
both sign it. The second signature shows that the agent has the new key.

The controller checks the time, as for a renewal, and that the machine is
admitted. It checks the old signature against the admission. Then it writes the
new keys and their fingerprint into the admission. The old signing key stays
valid until `superseded_until`, `controller.pki.rotation_grace_period` from
then. The command then moves the new keys in place of the old keys. The running
agent reads them in 10 seconds, and before it opens a sealed job. It keeps the
old encryption key to open a job that the controller sealed before the rotation.

A request that the controller already took gets the same answer again: the
admission then holds the new keys, and the new key's signature is the proof.
Thus a rotation whose reply did not arrive completes when you run it again. A
replay of an old request cannot move the admission back, because the old key no
longer matches the admission.

### The controller's key

The controller's signing key signs each job, and each admitted agent verifies
the job with it. The controller rotates this key with no new admission of the
agents. The state bucket holds a record of the rotation at the key
`pki.controller`. The `agent-follow` loop of each agent reads the record each 10
seconds.

1. `osapi client pki key rotate` (`POST /api/pki/key`) starts the rotation. The
   signer of the controller holds the key, so `osapi pki key rotate` on the host
   refuses it. The controller asks the signer for the next key,
   `controller.next.skey` and `controller.next.pub` in `signer.key_dir`. It then
   writes a record with the current key and the next key, which the signer signs
   with the current key.
1. In 10 seconds, each agent reads the record. When the controller key that the
   agent has signed it, the agent keeps the next key in
   `enrolled-controller.next.pub`. From then on, it also accepts a job that the
   next key signs. Its signed registration reports the fingerprint of the next
   key, as `controller_key_next`.
1. The controller switches when each admitted agent that reported within
   `controller.pki.rotation_grace_period` (`24h`) has the next key, or when that
   period ends. Its `controller-key` [reconciler](../development/reconcilers.md)
   examines the rotation each 10 seconds, in each controller, because the key
   files are on the host of the controller. The controller keeps its public key
   as `controller.replaced.pub`, moves the next key in place of its key and
   signs with it. It then writes a record with the new key as the current key
   and the old key as the previous key, removes `controller.replaced.pub`, and
   writes an audit entry, `key.rotate`, with the fingerprints of the two keys. A
   controller that stopped before it wrote the record writes it at its next
   start or step, but only when the current key of the record of the rotation is
   the key in `controller.replaced.pub`. A controller that stopped before it
   removed the file removes it at its next start or step. The record also keeps
   each key that an earlier switch replaced, as a retired key, with the time of
   the switch that made it the previous key. The new key signs this record. The
   controller verifies a job that it stored with its current key, its previous
   key or a retired key, so a job from before a rotation still shows in
   `job list` and `job get`. A retired key verifies no message from an agent. It
   verifies a stored job only for `controller.pki.retired_key_lifetime` (`168h`)
   after it stopped signing. After that, `job list` shows a job that it signed
   as unreadable, and the next record drops the key. Thus a leaked old key
   cannot sign a job in the queue that the controller accepts. Set the lifetime
   to the `ttl` of the jobs bucket, or longer, to keep each job readable until
   NATS deletes it.
1. In 10 seconds, each agent reads the record. The key that signed it is the
   next key that the agent has, which a rotation record that the current key
   signed named. Thus the agent makes the next key its controller key, in
   `enrolled-controller.pub`, and keeps the old key as the previous key. The
   previous key still verifies the jobs that the old key signed before the
   switch.
1. After the switch, and at its first step after a start, the controller signs
   again each stored agent config that its current key did not sign. The version
   and the values of the config do not change. An agent has only the current key
   and the previous key of the controller, so without this it refuses its config
   after two rotations. Each config that the controller signs again has an audit
   entry, `agent.config.sign`, with the machine ID. The controller does not sign
   a config that none of its keys signed, and logs a warning with the machine
   ID. Set such a config again with `osapi client agent config update`.

The NATS server follows the same record, with the same rules. It reads the
record when the record changes, and every 10 seconds. The controller does not
wait for NATS before the switch. Thus a server that reads the record only every
10 seconds can see only the switch record, and a server does not trust a key
that no rotation record named. It keeps the controller's key as `controller.pub`
and the next key as `controller.next.pub` in `nats.server.key_dir`, with
mode 0644. It reads `controller.pub`, a copy of `controller.pub` of
`signer.key_dir`, again at each pass, also when it has a key. It takes a new key
with no restart, so a server that missed a rotation gets the key again from
`osapi cluster apply`. It writes the audit entry `controller_key.trust` with the
fingerprint of the key, one time for each key: `controller.pub.trusted` has the
last one. Each change of one of its key files has a span and an audit entry of
the actor `system` and the user `nats`, with the file and no key.

A controller on a different host from NATS sends its key to NATS one time, as a
request on `<namespace>.controller.key`, with a credential for one use that
expires after 10 minutes. The controller mints the credential with
`controller.join.controller_key_signing_key_file`. The credential can only send
that request, and read the reply in its own inbox, `_INBOX_ck_<user>`. NATS
takes the key only in operator mode, and only when these are true:

- The JWT of the credential is of an account of NATS. The account's scoped
  signing key of a controller key signed it, or a key of the account signed it
  with those permissions and no other.
- The JWT expires, and has not expired.
- The user nkey of the credential signed the request.
- The credential has not sent a key before. NATS keeps the ID of each used
  credential in `controller-key.used` in `nats.server.key_dir` until it expires.
  It keeps the ID before it takes the key, and refuses when it cannot keep it.

NATS then keeps the key as the next key, `controller.next.pub`, in place of a
next key that it had, and keeps `controller.pub`. The controller moves to the
key through the rotation of the controller's key: its current key signs the
record of the rotation to the key, and NATS and each agent follow it. The key
can come before the record. NATS keeps it while no signed record names a
rotation, for at most one hour, then drops it. A record that names a different
next key replaces it. A taken key becomes the current key only after a rotation
record that the current key signs names it. The audit entry
`controller_key.take` has the fingerprint of the key and the machine of the
controller. NATS refuses each other sender, and its reply says why. It answers
only on the inbox of the user of the credential, and answers nothing to a
request with no credential.

`osapi client pki key get` (`GET /api/pki/key`) shows the rotation: the current
key, the next key, when the controller switches at the latest, and each agent
that the switch waits for, with `has_next`. `agent get` shows the
`controller_key` and the `controller_key_next` of each agent.

An agent that is away for the whole grace period does not get the next key. It
does not trust the record of the switch, and the log of the agent says so. Admit
the machine again. A join after the switch gives the new key.

The controller takes a record only when its own key signed it, because an agent
can write the state bucket. A record from an agent cannot start a rotation or
cause a switch. But an agent can remove the record, and that stops the rotation
until the next `rotate`. The controller does a rotation only in the controller
that has the key files. Two controllers that share a store must not rotate
together.

## Upgrade a fleet

PKI is always on, and the settings `controller.pki.enabled` and
`agent.pki.enabled` do not exist. Remove them from `osapi.yaml`: the config
check refuses a key that it does not know. Do these steps in this order, with no
wait between them: refer to
[Upgrade the fleet](../operate/fleet.md#upgrade-the-fleet).

1. Upgrade the controller. At its first start, its signer makes the key pair of
   the controller in `signer.key_dir`, and signs each job from then on.
1. Upgrade each agent. At its first start, the agent makes its keys in
   `agent.pki.key_dir` (`/var/lib/osapi/agent/pki` by default), and asks to
   join. It takes no job until the controller admits it.
1. Admit each agent: read `osapi client admission list --state pending`, and
   admit each machine with the fingerprint that `osapi pki key get --name agent`
   prints on it. Set `controller.pki.auto_admit` only on a test fleet.

The agent and the signer of the controller have different key directories by
default, `/var/lib/osapi/agent/pki` and `/var/lib/osapi/signer`. An operator can
set one directory for both. The signer keeps the key pair of the controller as
`controller.skey` and `controller.pub`. The agent keeps the key that the
controller sent it as `enrolled-controller.pub`. Thus an agent that shares the
directory of the controller does not take the controller's own `controller.pub`
as proof that it was admitted. Before osapi-io/osapi#1398 the agent used
`controller.pub`, so it skipped enrollment on that host and no job ran.

## Configuration

### Agent PKI

<!-- osapi:config agent.pki -->

| Key                      | Type   | Default                    | Environment                    | Description                                                                                                                                      |
| ------------------------ | ------ | -------------------------- | ------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| `agent.pki.key_dir`      | string | `/var/lib/osapi/agent/pki` | `OSAPI_AGENT_PKI_KEY_DIR`      | Directory of the agent's key pair.                                                                                                               |
| `agent.pki.join_timeout` | string | `1m`                       | `OSAPI_AGENT_PKI_JOIN_TIMEOUT` | The longest that the join of the agent over HTTPS waits for the controller, as a Go duration. After it, the agent asks to be admitted over NATS. |

<!-- /osapi:config -->

### Controller PKI

<!-- osapi:config controller.pki -->

| Key                                    | Type   | Default                                          | Environment                                  | Description                                                                                                                                                                                                                      |
| -------------------------------------- | ------ | ------------------------------------------------ | -------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `controller.pki.key_dir`               | string | `/var/lib/osapi/controller/pki`                  | `OSAPI_CONTROLLER_PKI_KEY_DIR`               | Directory of the files that the controller makes: its self-signed certificates, its token signing key and its pending audit entries. The signer keeps the controller key.                                                        |
| `controller.pki.auto_admit`            | bool   | `false`                                          | `OSAPI_CONTROLLER_PKI_AUTO_ADMIT`            | Admit each machine that asks to join, with no operator (dev/test only).                                                                                                                                                          |
| `controller.pki.rotation_grace_period` | string | `24h`                                            | `OSAPI_CONTROLLER_PKI_ROTATION_GRACE_PERIOD` | Grace period during key rotation where both old and new keys are accepted. Go duration format.                                                                                                                                   |
| `controller.pki.retired_key_lifetime`  | string | `168h`                                           | `OSAPI_CONTROLLER_PKI_RETIRED_KEY_LIFETIME`  | How long after a rotation of the controller's key replaced it a retired key still verifies the jobs that it signed, such as 168h. After it, job list and job get show such a job as unreadable. Go duration format.              |
| `controller.pki.delete_after`          | string | none: empty keeps a machine that stops reporting | `OSAPI_CONTROLLER_PKI_DELETE_AFTER`          | Delete an admitted machine that has not reported for this long, such as 720h. Empty is never. Go duration format.                                                                                                                |
| `controller.pki.name_grace_period`     | string | `5m`                                             | `OSAPI_CONTROLLER_PKI_NAME_GRACE_PERIOD`     | How old the record of a name that no admitted machine has must be before the stale-machine reconciler frees it, as a Go duration. A join, an admit or a rename writes its admitted record in this time after it claims the name. |

<!-- /osapi:config -->

## What does not change

- **JWT authentication.** The HMAC-SHA256 JWT tokens for API authentication do
  not change. PKI is an additional trust layer between the controller and the
  agents. It does not replace JWT.
- **NATS transport.** NATS connections still use their own authentication
  (`none`, `user_pass`, `nkey` or `creds`). PKI operates on the job payloads,
  not on the transport.

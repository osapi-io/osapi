---
sidebar_position: 5
title: Run the fleet
---

# Run the fleet

This page tells how to see the fleet, and how to change it after the setup.

## See the fleet

```bash
osapi client agent list                    # each agent: state, conditions, labels, version
osapi client agent get --hostname web-01   # one agent, with its timeline
osapi client admission list                # each admitted host, online or not
osapi client health status                 # the controller, NATS, each stream and each agent
```

`agent list` has two fields for the trust of each agent:

| Field        | It means                                                           |
| ------------ | ------------------------------------------------------------------ |
| `key_stored` | The controller has the key that it admitted for this agent.        |
| `verified`   | That key signed the last registration, and it claims its own host. |

`key_stored: true` with `verified: false` means that data arrived that did not
pass the check. Examine it.

An agent reports **conditions** at each heartbeat, such as `MemoryPressure`,
`DiskPressure` and `DrainStuck`. A condition shows only while it holds.
[Agent lifecycle](../architecture/agent-lifecycle.md#node-conditions) lists each
one with its limit.

The timeline of an agent records what occurred to it: `admitted`, `started`,
`stopped`, `drain`, `undrain`, `hostname_changed`, `revoked`. The dashboard of
the UI shows each agent as a card.

## Change the labels and the settings of an agent

The controller holds a config for each agent, by its machine ID. Thus you change
the labels and the settings of an agent with no edit on the host:

```bash
osapi client agent config update --hostname web-01 --labels group=db --max-jobs 4 \
  --log-level debug --facts-interval 5m
osapi client agent config get --hostname web-01
```

The agent reads its config each 10 seconds. Thus the change applies in 10
seconds. The labels of the config replace the labels of `agent.labels` with the
same keys. The agent then consumes jobs on the subjects of its new labels, and
writes `config_applied` to its timeline. Max jobs, from 1 to 1000, replaces
`agent.max_jobs`: the agent then runs at most that number of reads and that
number of changes at the same time. The log level, debug, info, warn or error,
replaces the level of `--debug` or `debug`: the agent logs at it at once, with
no restart. The facts interval, a Go duration such as `5m`, replaces
`agent.facts.interval`: the agent collects its facts at it from then on. A
setting that an update does not give takes the value of the agent's config file
again. Each update sets all of the config, so give the labels again when you
change only a setting. Each update increments the version of the config.
`agent list` shows the version that each agent applied, as `config_version`.

The controller counts only the labels of the join token of the agent, and the
labels of this config over them. These labels select the hosts of a label
target, the agents that open the secrets of a job, and the hosts of the scope of
a token or a vault. The controller decides them, because they decide who gets a
secret. A label that only the agent reports, such as a label of `agent.labels`
with a key that neither sets, is a reported label. The controller does not count
it. `osapi client agent get` shows the labels that count as `Labels`, and the
other labels as `Reported labels`, `reported_labels` in its JSON. A registration
that the admitted key of the agent did not sign has no labels that count.

On a host of the Cluster spec, the cluster file owns the labels that it sets for
the host. `osapi cluster apply` changes them, and an update keeps them. An
update refuses such a key with a 400 that names the key and the cluster file.
Change the key in the cluster file, then run `osapi cluster apply`. Each other
key is yours: an update sets it, and an update without it removes it. This
includes a key of the join token of the host: the config removes a key of the
join token that neither the cluster file nor the update has. Thus when the
cluster file stops setting a key that the host joined with,
`osapi cluster apply` removes it. `osapi cluster apply` keeps each key of a
person. `osapi client agent get` shows the owner of each label as
`Label owners`: `file` or `hand`, `label_owners` in its JSON. The UI shows the
owner in the chip of each label.

The config stays with the machine ID. Thus an agent that starts again, or that
gets a new hostname, keeps it. An update needs the admin role.

The controller keeps each config in the `reconcile` bucket, which only the
controller writes when NATS has users or an operator. The controller signs the
config, with the machine ID in it. Each version is one higher than the highest
version that the controller wrote for the agent. An agent applies a config only
when a key of the controller signed it and it names the agent. It refuses a
version that is lower than the last one that it took. It keeps that version in
`config.version` in `agent.pki.key_dir`, so the version that it applies only
goes up, also after a restart. A refusal changes nothing, and the log of the
agent has a warning. The write of a config is a step of the audit entry of the
request, with its version: `agent config.set version 7 (changed)`.

## Drain a host

A drained agent takes no new job, and finishes the jobs that it has:

```bash
osapi client agent drain --hostname web-01
osapi client agent undrain --hostname web-01
```

The state goes from `Draining` to `Cordoned` when the jobs stop.

## Rename a host

```bash
osapi client node hostname update --target web-01 --name web-02
```

The machine ID and the key are the identity of the host, and the hostname
follows them. The host stays admitted and keeps its timeline. A name is for one
host. The controller refuses a name that is the hostname or the machine ID of a
different admitted host, online or offline, and a target that is more than one
host. The error names the host that holds the name.

When a person renamed a host by hand to a name that a different host holds, use
its machine ID as the target, and rename it again:

```bash
osapi client agent list
osapi client node hostname update --target a1b2c3d4e5f6 --name web-03
```

## Upgrade the fleet

1. Upgrade the controller and each agent together, to the same version. A job to
   an agent that is not upgraded yet runs on the host, but the controller does
   not use a response that does not name its job. Thus the row of the host is
   `timeout`.
1. Make sure that each agent has the version of the controller before you send a
   job. `agent list` shows the version of each agent, and BUILD beside it: who
   built its binary, such as `release v1.4.0` or `built by this fleet, key 2`.
   The UI shows the version on a card only when it is not the controller's.
1. In operator mode, sign the NATS credentials again when the notes of the
   release say that a role has a new subject: `osapi nats auth operator update`.

### The migrations of a release

A release can move a state of a host, such as a file of a component, to a new
place. A migration of the release does the move. `osapi install` runs each
pending migration one time, as root, before it starts the services: the
migrations of osapi first, then those of each extension, by the name of its
module, each module by number. A migration goes forward only.

```bash
osapi dsl migration list                               # the migrations of this build
osapi dsl migration get --name move-audit-log          # its units and its files
sudo osapi install --url https://ops.example.com --dry-run   # the state of each one here
osapi client cluster migration list                    # the state on each host
osapi client cluster migration get --name move-audit-log     # its plan where it is pending
osapi cluster apply --file osapi-cluster.yaml --dry-run      # what the upgrade changes
```

Each command has `--json`. A migration is `ran`, `pending` or `failed`. A
`failed` one has the error in `why`, and each migration after it waits for it.

- The ledger `/var/lib/osapi/migrations.json` has a row of each run: the name,
  the number, the module, the time, the build and the result. A migration is
  pending when the ledger has no row of it with the result `ok`. The agent sends
  the rows with its registration:
  `osapi client agent get --hostname web-01 --json` has them in `migrations`.
- `osapi client cluster migration list` gives the state of each migration of the
  build of the controller on each host, from those rows. It needs no cluster
  file and no SSH. It has each host that stays in the Cluster spec, then each
  other agent, which needs `agent:read` too. A host with no agent has
  `agent: false`. An agent that sends no row has a `note`.
- `osapi client cluster migration get --name move-audit-log` sends `install get`
  to the agent of each host where the migration is pending. It gives what the
  migration changes there, in `changes`, and needs `install:read` and
  `cluster:read`. As in the list, an agent that the spec does not name shows
  only to a token with `agent:read`. Only a migration of the build of the
  controller has a plan: a different name is a 404. The agent plans with its own
  build. A host whose build does not have the migration has a `note`, such as in
  a rollout before the upgrade of the host. To preview a build that the fleet
  does not run yet, use `osapi cluster apply --dry-run`, which plans it over
  SSH. One request reads at most 16 hosts at a time, for at most 5 minutes. A
  host that it did not read in time has a `note`, and a token with a scope reads
  fewer hosts. The Migrations tab of the rollout page of the UI shows the same
  two reads.
- `osapi cluster migration status` and `osapi cluster migration get` are the
  deprecated forms of the two commands, and v0.6.0 removes them. Each warns,
  then reads the same route and prints the answer in the shape that it had. They
  need no cluster file and no SSH, and ignore `--file` and `--allow-unsigned`.
- Before a migration moves a state, the install stops each active unit that the
  migration names. A unit does not start while a migration that names it is
  pending: the component exits with an error that names the migration.
- When a migration fails, the install stops, and the next run of the install
  continues from that migration. The install does not go back to the old build.
- Through the controller, the broker of the old build reads the staged binary
  one time, writes a copy that only root can write, and runs its
  `install --dry-run`. When a pending migration stops the agent, the broker or
  NATS, it refuses the upgrade and keeps the old binary. Run
  `sudo osapi install` with the new binary on the host. Else it puts the same
  bytes in place, and the broker of the new build runs the install.
- Each migration has the span `install.migrate` and one audit entry
  `install.migrate`, with its name as the target. On the host of the controller,
  the install writes the entry. When the audit log does not take it, the install
  keeps it in `/var/lib/osapi/install.audit`, and the next install sends it. The
  host of an agent or of NATS keeps no audit log, so its install only logs the
  action. `osapi cluster apply` gives the entry of each migration of such a host
  to the controller, with the URL of the cluster first in its summary. After an
  install of such a host that failed, it gives the entry of each row that the
  install added to the ledger of the host. Through the controller, the
  controller writes the entry from the answer of the host, as the actor of the
  job: the user of the request, or `reconciler:cluster` for a rollout. A failed
  migration has the code 500, and its summary has the host, the number and the
  error. Through the controller, a failed install answers no result, so the
  migrations that ran before it in the same run have no entry. A request with
  `--no-wait`, and an answer after the timeout, have no entry.
- `osapi client cluster rollout get --json` gives each host that upgrades the
  migrations of its upgrade in `migrations`: each migration of the build of the
  controller that did not run on the host before its upgrade started.
  `osapi cluster apply` and `osapi cluster status --watch` show them, and the
  rollout page of the UI. With no `rollout` block, they show `build_migrations`
  of each agent of `osapi client agent list --json`: each migration of the build
  of the controller that did not run on the host, and each one that this build
  ran.

[Migration DSL](../development/dsl/migration.md) tells how to write a migration.

### Roll out a change in batches

With no `rollout` block, `osapi cluster apply` changes each host at the same
time. Give the cluster file a `rollout` block to change the hosts with only the
role `agent` in batches: a canary first, then the rest, with an approval between
them.

```yaml
rollout:
  max_failures: 1
  batches:
    - size: 1
      gates: [{ kind: approval }]
    - size: 25%
      gates: [{ kind: approval }]
    - size: 100%
```

1. Check the file with `osapi cluster validate --file osapi-cluster.yaml`.
1. Run `osapi cluster apply --file osapi-cluster.yaml`. While it runs, it shows
   each phase, the count of the hosts in each state, the batch, its time and its
   gate. Each host that upgrades shows its versions, its step and its time: the
   drain that waits for its jobs, with their count, the install update, and the
   wait for the new agent. Each migration of a host that runs or needs attention
   shows its state, and why it did not run. After an install over SSH that
   failed, apply reads the ledger of the host, and shows the migration that
   failed and each one that waits. The install of the hosts of NATS and of the
   controller shows that it restarts them at once. The hosts of the plan are
   `planned`, and the run ends when the rollout waits at its first gate. `next`
   of the output is the command that the rollout waits for.
1. Read the rollout with `osapi client cluster rollout get`, or open Fleet >
   Rollout in the UI.
1. In a second terminal, run `osapi cluster status --watch`. It shows the same
   view again, and a gate that waits for an admin does not end it.
1. Approve the gate with `osapi client cluster rollout approve --id <id>`. The
   canary gets the change. When it is done, the next batch waits at its gate.
   Read the canary, then approve the next gate, or deny it with
   `osapi client cluster rollout deny --id <id> --reason "<why>"`.
1. When the failed hosts are more than `max_failures`, the rollout stops, and no
   other host starts. Fix the cause that the `error` of each failed host names.
   Then run `osapi client cluster rollout resume --revision <revision>`.

An upgrade quiets each host first. When the update replaces the binary of the
agent, the Cluster reconciler cordons the host: the agent skips each job that a
person sends to it, and gives each job of `_any` to a different agent. The
reconciler waits for the jobs that run, up to
`controller.cluster.quiet_timeout`, 5 minutes by default. Then it sends the
`install update`, which the agent takes as a job of the system. When the new
agent is `Ready`, the reconciler takes the cordon back. A host that a person
drained stays drained after its upgrade. The stop of the old agent waits for
each job that still runs, up to `agent.shutdown_timeout`, and the reconciler
waits for the new agent while the old one runs a job. A cordon that an upgrade
did not take back, after a stop of the controller or an uncordon that failed,
goes at the next update of the host: its resync, or the resume of a failed host.

A host whose agent is not in the registry one minute after its batch starts is
held, not failed. Start its agent, and resume. The hosts of NATS and of the
controller, and each new host, get the build over SSH before the batches, as
with no rollout. A host that joins later waits for the next apply.

## Renew and revoke the NATS user of an agent

In operator mode, the controller gives each agent its own NATS user, a JWT. The
JWT expires after `controller.join.agent_ttl`, 720h by default. The agent renews
it over NATS when a third of its life is left, and renews a JWT that never
expires at once. The controller renews only a host that is admitted, for a
request that its key signed, and only the NATS user of its last join. For a
different NATS user, the host must join again.

`osapi client admission revoke`, `reject` and `delete` cut the host's NATS user
from the server at once. The controller adds the user to the revocations of
osapi's account, with the files that `osapi nats auth operator create` writes
and `controller.join.revocation` names. The agent logs
`nats: authentication revoked`. To join again, the host needs a new token or a
new admission, and it gets a new NATS user.

A setup from before these files has no `account.jwt`. osapi's own NATS server
adds the files at its next start. For another server, run
`osapi nats auth operator update`, and merge its `osapi-nats.yaml`. Until then,
the controller logs a warning, and a revoked host stays on NATS until its JWT
expires.

Select the TTL by how long a host can be off: a host that is off for longer than
the TTL cannot renew, and must join again. A revocation stays until the last JWT
that it refuses expires. When the controller has no record of that expiry, the
revocation stays. NATS takes an account of 1 MiB at most, about 11,000
revocations. The controller sets the condition `RevocationsNear` at 80 percent
of it. A shorter TTL removes revocations sooner, but only after the JWTs of the
longer TTL expire.

## Rotate an agent's keys

The agent sends the rotation on the NATS subject `join.rotate`. In operator
mode, a setup that an older osapi made does not have that subject: run
[`osapi nats auth operator update`](nats.md#check-it) first.

Run this on the agent's host, as the agent's user, with the agent's config. The
agent's user owns the config and the key directory, and must own the new keys:

```bash
sudo -u osapi osapi pki key rotate --name agent
```

1. The command makes two new keys in `agent.pki.key_dir`, beside the old keys,
   as `agent.next.key`, `agent.next.pub` and `agent.next.ekey`.
1. It sends the new public keys to the controller over NATS, as the agent
   connects. The old signing key signs the request, and the new key signs it
   too.
1. The controller checks the old signature against the admission, and that the
   machine is admitted. Then it puts the new keys in the admission. No new
   admission is necessary.
1. The command moves the new keys in place of the old keys. The agent reads them
   in 10 seconds.
1. During `controller.pki.rotation_grace_period` (`24h`), the controller also
   accepts the old signing key, for a result that the agent signed before it
   read the new keys. The agent also opens a job that the controller sealed to
   its old encryption key.

The controller refuses a revoked machine, and keys that it did not admit. Then
the command removes the new keys, and the agent keeps its keys. When the
controller does not answer, the new keys stay. Run the command again: it sends
the same keys. The audit log records each rotation as `agent.key.rotate`.

## Rotate the controller's key

The controller's key rotates with no restart and no new admission of the agents:

```bash
osapi client pki key rotate
```

1. The controller makes the next key, and gives it to the agents in a record
   that its current key signs.
1. Each agent takes the next key in 10 seconds.
1. The controller switches to the next key when each admitted agent has it, or
   when `controller.pki.rotation_grace_period` (`24h`) ends. Normally that takes
   less than 20 seconds.
1. Each agent then takes the new key in 10 seconds. The old key still verifies
   the jobs that it signed before the switch.

Watch the progress:

```bash
osapi client pki key get
```

It shows the next key, and each agent that the switch waits for, with whether it
has the next key. The signer of the controller holds the key, so
`osapi pki key rotate --name controller` on the host refuses it. A rotation in
progress is not started again. An agent that is away for the whole grace period
needs a new admission. Refer to
[Key rotation](../architecture/agent-identity.md#the-controllers-key).

To change the key that signs the API tokens, see
[3. Controller](controller.md#1-make-a-signing-key).

## Remove a host

[4. Join hosts](join.md#remove-a-host) tells the difference between `revoke` and
`delete`.

# Health

```sh
osapi client health status --json      # every component, with its sub-components, and the controller's checks
osapi client health ready --json       # is the controller ready to serve
osapi client agent list --json         # agents that have checked in, with conditions
osapi client agent get --hostname <h> --json
osapi client health status --component nats --json        # the NATS server, with its sub-components
osapi client health timeline list --component nats --json # what each NATS server did, newest first
osapi client job get --id <job> --json # one job, and each host's result
```

`.agents` of `health status --json` has `ready`, `total` and `admitted`.
`admitted` counts the machines that admission admitted, also a machine that
stopped reporting. Thus `ready` less than `admitted` is a host that is down or
drained.

`.attention` of `health status --json` has each thing that needs a person, the
worst first: a check that is not ok, a component that is not Ready or has a
condition, a sub-component that is not ok, an admitted machine whose records the
controller ignored, and a certificate that expires in 30 days or less or that
expired. The certificate lines have `kind` `cert`, and only a token with
`pki:read` gets them. Each line has `tone` (`err` or `warn`), `kind`,
`hostname`, `name` and `text`. Each component of `.registry` has `health`, the
worst tone of its status, its conditions and its sub-components, and `parts`,
such as `2/3` of its sub-components ok.

A line of ignored records has `kind` `agent` and the kind of the record in
`name`: `registration`, `facts`, `seen` or `timeline`. `text` has the count and
the reason: `no signature`, `bad signature`, `wrong place`, `replay` or
`too old`. The admitted key of the machine did not write such a record, as an
agent on the same NATS user can. A record of a machine that is not admitted is
only in the metric `records_ignored_total`.

Each component of `.registry`, and each agent of `agent list` and `agent get`,
has `fips` in words, such as `off · 1 TLS listener not approved`, with
`fips_mode` (`off`, `on` or `only`) and `fips_approved`: true when the mode is
on or only and each TLS listener and each algorithm is approved. `fips_approved`
is absent for a process that reports no crypto.

A controller of `.registry` has `extensions`: each extension of its binary, as
`osapi extension list --json` gives it, with `sum_status`. Its row of
`health status` names them. It also has `binary_sha256`, the SHA-256 of its
binary, and `build`, who built it, from the signature of the fleet, as
`agent get --json` has it for an agent: `release v1.4.0`,
`built by this fleet, key 2`, `signed by key 1, which is revoked`,
`signed by key 3, which the fleet does not have`, or `not signed`. The BUILD
column of `health status` is beside VERSION.

A token with `--targets` gets only the components and the agents of its hosts,
and `health status` has no count of the agents for it.

`health timeline list` has the events of each controller and NATS server:
`started`, `stopped`, `health_changed` with the old and the new status of a part
and its error, `lease_taken` and `lease_lost` with the reconciler, and
`cert_rotated`. Use it to see when a part started to fail, or which controller
holds the reconcilers since when. With `--json`, each page is one JSON document.
The timeline of an agent is `.timeline` of `agent get --json`.

Any other host missing from `agent list` has not sent a heartbeat within
`nats.registry.ttl`: its agent is down, cannot reach NATS, or uses a different
`namespace`. Compare that agent's `config list` with the server's. A
registration that the controller ignored is missing too. A broadcast has no
`timeout` row for a host with no verified registration.

An agent reports the conditions high load, memory pressure and disk pressure,
with the numbers that tripped them. The thresholds are under `agent.conditions`.
`FactsIncomplete` names each gohai extension whose fact failed, is partial or is
over 64 KiB, with its status and its error. The controller reports
`AuditSinkBehind` while a sink of the audit log has `controller.audit.behind`
entries or more to send: `audit sink list --json` gives the backlog and the last
error of each sink. `LimitsDiffer` names each resource limit of a unit of osapi
that systemd does not apply as set, and each map of resources on a host with no
systemd. `LimitsNear` names each cap of a unit that a component nears, and each
pressure of the host over its threshold ([components.md](components.md)). Each
host of `agent list --json` has `.limit_conditions`: the two of each component
on the host, with `.component`. The Agents page of the UI lists those hosts.
`AuditBehind` is an entry of a write that waits for the audit log: each change
gets 503 until NATS stores it.

Each process reports the NATS server that it is on, in its heartbeat: `.nats` of
`agent get --json`, `.registry[].nats` of `health status --json` for each
component, and `.nats` of `health status --json` for the controller that
answered. `server_name` is the name of the server, `addr` the address that its
URL resolved to, `configured` the URLs that the process was given, and `known`
the other members of a cluster. After a move of NATS, they show the server that
each agent reconnected to.

A drained agent takes no new jobs: `client agent undrain` returns it.

A row with the status `timeout` is a host that did not answer in
`controller.api.job_timeout`, 30 seconds by default. The answer still has its
`job_id`, for one host and for many. The agent can still run the job, so do not
send it again. Follow it until its `status` is final, such as `completed` or
`failed`:

```sh
osapi client job get --id <job_id> --json
```

When no agent takes the job, check `agent list` and the target.

`health status` counts the dead letters: jobs whose delivery to an agent used up
its retries. List them, newest first, and send one back to the queue:

```sh
osapi client job deadletter list --json                       # each with its job, target and error
osapi client job deadletter list --limit 5 --offset 5 --json  # the next page; total_items counts them all
osapi client job deadletter get --seq <seq> --json            # one dead letter, also when its job is gone
osapi client job retry --id <job> --json                      # a new job with the same operation
```

The controller keeps a record of the job of each dead letter while the job is in
the store, so a dead letter has its job ID, operation, target and error after
the job is gone. `job_status` is set only while the store has the job: then
`job retry` can send it again.

`dead_letter` of `osapi client job get --id <job> --json` is true when a dead
letter carries the job.

A dead letter stays in the stream until its max age (`nats.dlq.max_age`); retry
makes a new job and leaves the dead letter as it was. A retry needs `job:write`
and also the permission of the operation of the job, or it is `forbidden`.

Start any component with `--debug` for its log, and read that log before you
change the config.

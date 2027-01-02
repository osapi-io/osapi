# Running the fleet

## The agents

```sh
osapi client agent list --json                  # each agent: state, labels, conditions, config_behind
osapi client agent get --hostname web-01 --json # one agent, with its timeline
osapi client agent drain --hostname web-01      # it takes no new job; undrain to resume
osapi client agent config update --hostname web-01 --labels group=db --json
osapi client agent facts list --json            # each fact key, its type, whether a reference takes it, its fields
osapi agent collector list --json               # what the agent collects, by category
osapi agent collector get --name <name> --json
osapi agent collector spec get --json           # the parts of a collector
```

`labels` of `agent list --json` and `agent get --json` are the labels that
count: the labels of the join token of the agent, then the labels of
`agent config update` over them. They select the hosts of a label target, the
agents that open the secrets of a job, and the hosts of the scope of a token or
a vault. `reported_labels` are the labels that the agent reports and that the
controller does not count, such as a label of its `agent.labels` with a key that
neither sets.

`label_owners` gives the owner of each label of `labels`: `file`, a key that the
stored Cluster spec declares for the host, or `hand`, a key that a person set.
On a host of the Cluster spec, `agent config update --labels` sets only the
labels of a person. The labels that the cluster file sets for the host stay, and
a key of them is a 400 that names the key and the cluster file: change it in the
cluster file, then run `osapi cluster apply`. An update without a key of a
person removes it, and `osapi cluster apply` keeps it. This includes a key of
the join token: the config removes a key of the join token that neither the
cluster file nor the update has. Thus a key that the host joined with goes away
when the cluster file stops setting it.

`agent get --json` has `gohai_version` and `extensions`: each extension of the
binary of the agent, as `osapi extension list --json` gives it, with
`sum_status`. The API compares the list with the list of the controller that
answers, because the controller sends the jobs of an extension. `differs` of a
row says how it differs: `only on this agent`, `the controller has v0.5.0`, or
`only on the controller` for an extension that the agent does not have, which
has no version. `extensions_differ` is true when a row differs.
`extension_count` is the count of the extensions of the agent, then `differs`,
such as `3 differs`: the EXTENSIONS column of `agent list`.

`agent get --json` and `agent list --json` also have `binary_sha256`, the
SHA-256 of the binary of the agent, and `build`, who built it, from the
signature of the fleet: `release v1.4.0`, `built by this fleet, key 2`,
`signed by key 1, which is revoked`,
`signed by key 3, which the fleet does not have`, or `not signed`. The BUILD
column of `agent list` is beside VERSION. `osapi client build key list --json`
has the keys.

## The extensions of the fleet

```sh
osapi client extension list --json   # each extension of the fleet, an item for each version, with its hosts
osapi client extension disable --name acme.backup --reason "it deletes the wrong backups" --json
osapi client extension disable --name acme.backup --version v0.4.0 --reason "a bug" --json
osapi client extension enable --name acme.backup --json   # --version for the entry of one version
```

An item has `name`, `kind`, `vendor`, `module`, `module_version`, `sum` and
`sum_status`, then `hosts`, the agents that have the extension at the version,
and `controllers`. Two versions of one extension are two items. A token with
`--targets` gets only the agents of its hosts, and no controller. The command
needs `extension:read`.
[`osapi client extension list`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/extension/list)
has the table and the JSON.

`disable` is the kill switch of an extension in the fleet. The controller keeps
the deny list, the denied side of the approval list. It refuses the routes of
the extension with a 409, refuses its jobs, and stops its reconcilers. The
agents do not run its behaviors and skip its gohai collector at their next read
of the list, within 10 seconds. An agent also reads the list at its start, and
runs no extension until it reads it. `--version` disables only one module
version. `disabled` of an item of `extension list`, of a row of `agent get` and
of an extension of the controller in `health status` has `by`, `at` and
`reason`. `enable` takes the entry off the list: `--version` names the entry of
one version, and an entry that the list does not have is a 404. The two need
`extension:write`, which only the admin role has. The code of a disabled
extension is still in the binary and its `init` runs at the start: the switch is
not a defence against a malicious extension. Build a binary without it.
[`osapi client extension disable`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/extension/disable)
and
[`osapi client extension enable`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/extension/enable)
have the flags.

## The approval of an extension

```sh
osapi client extension approval list --state pending --json   # each module that waits
osapi client extension approval get --id 3f2a9c1d0b7e4a56 --json   # the declared powers of each extension
osapi client extension approval approve --id 3f2a9c1d0b7e4a56 --json
osapi client extension approval deny --id 3f2a9c1d0b7e4a56 --reason "it reads the keys of the agent" --json
```

The controller signs a build only when an admin approved each of its modules at
its version with its `go.sum` hash. `osapi xbuild --sign` and
`osapi cluster apply` send the module of each extension, with the powers that
each extension declares, which `xbuild` keeps in the build information of the
binary. A module with no entry gets a pending entry, and the signature is a 409
that names the ID of the request. After the approval, run `xbuild --sign` or
`cluster apply` again. A module of a directory has no hash, and no approval
covers it: install such a build with `--allow-unsigned`. With
`controller.extensions.separate_approver: true`, `approve` by the subject in
`requested_by` is a 400 that names it and the setting: another admin approves
the entry. It is off by default, for a fleet with one admin.

`list` gives `total_items`, `state_counts` of each state of the whole list, and
`items`: pending first, then approved, then denied. An entry has `id`, `state`,
`module`, `module_version`, `sum`, `parts`, `requested_by` and `requested_at`,
and `decided_by`, `decided_at` and `reason` after a decision. Each part has
`name`, `kind`, `module` and `powers`: `reads_files`, `writes`, `runs`,
`runs_as_root`, `capabilities`, `relaxes`, `groups`, `privileged_steps`,
`root_equivalent`, `routes`, `permissions` and `sends_audit_log`. `relaxes` are
the settings of the sandbox that the part turns off, and `root_equivalent` are
its calls and steps that can do all that root can do. `sends_audit_log` names
each sink type of the part: a sink of the type sends each entry of the audit log
off the controller. The steps, the calls and the groups include those that the
part gets from the behaviors that it requires. Such a step has the name of its
owner, such as `managedfile/write`. `relaxes` include the settings that a
required behavior turns off for the steps and the calls that it grants. Read the
powers with `get` before an approval. The list and `get` need `extension:read`.

An approval covers the module at the version with the hash, and the powers that
it declares. It does not cover the code: the policy of the agent and the root
broker hold the code of a part to its declarations on each host. A relaxed
setting or a root-equivalent call or step lets the code do more than its files
and programs. An endpoint or a reconciler runs in the controller, where no
policy of the agent holds it. `approve` and `deny` decide on a pending entry
only, and an entry that is not pending is a 404. They need `extension:approve`,
which only the admin role has. A denial is on the deny list of the kill switch:
the fleet disables the extensions of the module at the version, and the
controller refuses a build with it. `osapi client extension enable` takes the
denial off, and the next signature asks again. An entry that `disable` wrote is
denied, with no module.
[`osapi client extension approval list`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/extension/approval/list),
[`get`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/extension/approval/get),
[`approve`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/extension/approval/approve)
and
[`deny`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/extension/approval/deny)
have the flags.

## The migrations of a release

A migration moves a state of a host to the place of a new build. `osapi install`
runs each pending one, as root, before it starts the services. Read the state
before an upgrade:

```sh
osapi dsl migration list --json                 # the migrations of this build, in order
osapi dsl migration get --name move-audit-log --json  # its units, the files it reads and writes
osapi dsl migration validate --json             # the rules of each migration
sudo osapi install --url https://ops.example.com --dry-run --json  # migrations: ran, pending, failed
osapi client cluster migration list --json      # the state of each migration on each host
osapi client agent get --hostname web-01 --json # migrations: the ledger; build_migrations: this build
osapi client cluster migration get --name move-audit-log --json  # what it changes where it did not run
osapi client cluster rollout get --json         # migrations: the ones of each upgrade of a host
osapi cluster apply --dry-run --json            # what the upgrade changes on each host
```

A `failed` migration has the error in `why`, and each one after it waits for it.
The next `osapi install` continues from it. `get` needs `install:read` and
`cluster:read`. Each shows an agent that the spec does not name only with
`agent:read`.
[`osapi cluster migration status`](https://osapi-io.github.io/osapi/sidebar/usage/cli/cluster/migration/status)
and
[`get`](https://osapi-io.github.io/osapi/sidebar/usage/cli/cluster/migration/get)
are deprecated forms of them, which v0.6.0 removes. A host whose build does not
have the migration has a `note`: `osapi cluster apply --dry-run` plans the new
build. A unit does not start while a migration that names it is pending. Through
the controller, the old broker refuses an upgrade whose pending migration stops
the agent, the broker or NATS: run `sudo osapi install` with the new binary on
the host.
[The migrations of a release](https://osapi-io.github.io/osapi/sidebar/operate/fleet#the-migrations-of-a-release)
has the details. The pages of
[`osapi dsl migration list`](https://osapi-io.github.io/osapi/sidebar/usage/cli/dsl/migration/list),
[`osapi dsl migration get`](https://osapi-io.github.io/osapi/sidebar/usage/cli/dsl/migration/get),
[`osapi dsl migration validate`](https://osapi-io.github.io/osapi/sidebar/usage/cli/dsl/migration/validate),
[`osapi client cluster migration list`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/cluster/migration/list)
and
[`osapi client cluster migration get`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/cluster/migration/get)
have the flags.

## The audit log

Each change is an entry with an actor: `user` for a request of the API, named by
the subject of its token in `user`, or the kind of a change that did not go
through it (`system`, `join-token`, `agent`, `local`, `reconciler`). An entry
that names a machine by its machine ID has its `hostname`: of `user` for an
agent, else of `target`. A job and a dead letter whose target is a machine ID
have `target_host`, and a result of a reconciler whose key ends in one has
`key_name`, such as `agents.web-01`. A read, `GET` or `HEAD`, writes no entry:
its span and the HTTP metrics record it.

Each entry has `what`: what it did, in words, such as
`Paused reconciler cluster`, `Admitted machine <id>` or `Wrote a secret`. Each
job has `operation.words`, such as `pending · list` for `behavior.pending.list`.
`audit list` and `job list` print them. The entry of a job has the steps of 20
hosts at most, the failed first, and `hosts`, the count of each host by result:
`changed`, `unchanged` or `failed`. `job get` has the steps of each host.

`cluster apply` and `cluster reset` write `cluster.apply` and `cluster.reset`,
of the actor `local`, with the machine. The controller sets `user` to the
subject of the token of the run and `timestamp` to the time of the write:
`run_user` and `occurred_at` are the user and the time of the run. Each
migration that the install of a host with no controller ran writes
`install.migrate`, with its name as the target. The install of the host of the
controller writes the entry of its own migrations. An entry waits in
`osapi-cluster.audit` until the controller answers. `uninstall` writes
`osapi.uninstall` first. A reset or an uninstall that fails writes a second
entry, with 500 and the error.

```sh
osapi client audit list --writes --json         # changes only; --user, --status, --operation filter
osapi client audit list --target <name> --json  # the entries of one thing: its exact target
osapi client job list --json                    # each job, with operation.words
osapi client audit get --id <id> --json
osapi client audit export --json                # each entry, with no pages
osapi client audit sink list --json             # each sink: position, backlog, last error
osapi dsl sink list --json                      # each sink type of this build
osapi dsl sink get --name webhook --json        # each key of the config block of a type
```

The controller pushes each entry to the sinks of `controller.audit.sinks`: a
webhook, a syslog server, an OTLP log receiver, or a sink type of an extension.
`dsl sink list` gives each sink type of the binary, and `dsl sink get` gives
each key of the config block of a type: its name, its type, whether it is
required, its default and its doc. These read the binary, with no controller.
`audit sink list` gives the position, the backlog, the last error and the
reconciler of each sink. `reconciler get --name audit-sink-<name> --json` gives
the loop of a sink, with its last error and its retries. A sink with
`controller.audit.behind` entries or more to send sets the condition
`AuditSinkBehind` of the controller. A batch that a sink refuses for good, a 4xx
other than 408 and 429, is a dead letter: `audit_sink.dead_letter` names its
first and last `seq`, and the sink gets the next batch.

## The timeline

`timeline list` is what happened on the fleet, newest first. It reads four
records that osapi keeps: `agent`, the timeline of each agent, such as a drain
or a join; `job`, the failed jobs; `reconciler`, the keys whose last outcome is
`error` or `ended`; and `audit`, the changes of the audit log that no request
made. `--agent`, `--machine`, `--job`, `--reconciler`, `--certificate`,
`--component` or `--secret` makes it the timeline of one thing: the events of
its agent, its job or its reconciler, and each change of it in the audit log,
also by a request. `--component` is `controller` or `nats`: the changes of its
keys and its certificates. `--secret` is a key of a vault, as `<vault>/<key>`.
Each event has `actor`, who made it: its `kind` (`user`, `system`, `join-token`,
`local`, `agent` or `reconciler`) and its `name`. Each kind needs the read
permission of its record (`agent:read`, `job:read`, `reconciler:read`,
`audit:read`), and the list leaves out a kind that the token cannot read. Each
event stays as long as its record keeps it: a failed job leaves after the TTL of
the job store.

```sh
osapi client timeline list --json                         # each page is one JSON document: items and next
osapi client timeline list --kind agent --host web-01 --json
osapi client timeline list --reconciler cluster --json    # its results, and each change of it
osapi client timeline list --job <id> --json              # its status events, and the request that made it
osapi client timeline list --component controller --json  # the changes of its keys and its certificates
osapi client timeline list --secret default/registry-token --json
```

[`osapi client timeline list`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/timeline/list)
has each flag.

## The jobs

`job list` shows the jobs, newest first. The poll of the UI is a read on each
host, so the reads fill the list. `--writes` lists only the jobs that change a
host. `hosts_done` of `hosts_expected` is how far a job got, such as 2 of 3. A
host that timed out is not done.

```sh
osapi client job list --writes --json           # the changes only; the columns DONE and EXPECTED
osapi client job list --status failed --json
```

[`osapi client job list`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/job/list)
has each flag.

## The reconcilers

A reconciler is a background loop of osapi that makes the observed state equal
to a desired state, such as the record of each agent's hostname, or the
heartbeat of each agent. Its `process` is `controller`, `agent` or `nats`. When
a part of osapi does not do its work, such as a join that has no answer or an
agent that keeps an old config, `osapi client reconciler list` is the first
command: each loop has one row, and its `last_error` starts with the host that
failed.

`osapi client health status --json` has the check `reconcilers`: `ok`, `paused`
or `error`, with the names of the reconcilers and not their errors. For an
`error`, run `osapi client reconciler get --name <name> --json` with each name.

A key whose outcome is `ended` runs again only when the key changes. A
reconciler in mode `each` runs in each controller, in each agent or in each NATS
server. `reconciler get` shows the status of each one in `hosts`, and each
result names its `host`. A host whose agent does not answer reports no loop.
`runs_on` says where a reconciler runs, in words: the controller that holds its
lease, or each controller, agent or NATS server, with the first three hosts.
`reconciler get` has only the last result of each key.
`reconciler timeline list` has the last 200 results of a reconciler of the
controller, newest first, a page at a time, with `--key` and `--outcome`. Use it
to see when a key started to fail. With `--json`, each page is one JSON
document.

A pause stops each fix until a resume, in each controller. `pause`, `resume` and
`run` operate only on a reconciler of the controller. The API answers 400 for a
loop of an agent or of NATS, and for a pause of a reconciler with `no_pause`,
such as a heartbeat.

```sh
osapi client reconciler list --json               # each loop: process, mode, status, leader, runs_on, paused, queue, ready of keys, last_error; status_counts
osapi client reconciler get --name hostname --json # the result of each key
osapi client reconciler get --name revocation --json # mode each: hosts, and the host of each result
osapi client reconciler get --name nats-follow --json # a loop of NATS, from its registration
osapi client reconciler timeline list --name hostname --outcome error --json # the last 200 results, newest first
osapi client reconciler pause --name hostname     # admin only; resume to continue
osapi client reconciler run --name hostname --key agents.web-01
osapi dsl reconciler list --json                  # the reconcilers this binary defines
```

`status` of a reconciler is `paused` when a person paused it, else `error` when
`last_error` is set, else `healthy`. `status_counts` of the list counts each.

## Files and secrets

```sh
osapi client file upload --name nginx.conf --file ./nginx.conf --content-type template --json
osapi client file update --name nginx.conf --file ./nginx.conf --json   # replace; each streams the file
osapi client file list --json
osapi client file stale list --json             # deployments whose file changed since
osapi client secret vault list --json
osapi client secret create --vault default --key registry-token --value - --json   # the value on standard input
osapi client secret update --vault default --key registry-token --value - --json   # a new value for a key that exists
osapi client secret list --vault default --json # names and metadata, never a value
osapi dsl vault list --json                     # each vault type of this build
osapi dsl vault get --name nats --json          # each key of the config block of a type
```

`osapi client secret reveal` prints a value: it needs `secret:reveal`, which
only admin has. Never print a secret in an answer.

A vault names its type: `nats`, or the vault type of an extension. A vault that
does not answer sets the condition `VaultUnreachable` of the controller.

## Traces and the catalog

```sh
osapi client telemetry trace get --id <trace id> --json   # the span tree of a request; a command prints its trace ID
osapi client catalog get --json                            # what this controller can do
```

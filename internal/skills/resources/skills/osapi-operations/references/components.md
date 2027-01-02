# Components

| Component   | Start one                       | Listens on, by default                                 |
| ----------- | ------------------------------- | ------------------------------------------------------ |
| NATS server | `osapi nats start`              | 4222 (`nats.server.port`)                              |
| Controller  | `osapi controller start`        | 8080 (`controller.api.port`)                           |
| Signer      | `osapi controller signer start` | `/run/osapi-signer/signer.sock` (`signer.socket`) only |
| Agent       | `osapi agent start`             | no API port                                            |

The signer holds the keys of the controller, and answers only the controller
([keys.md](keys.md)). The controller starts after it, and a restart of the
controller restarts it too.

On a real host each component is a service with its own system user and its own
config. One command installs them as root, and the agent of the host joins its
controller with a join token of one use:

```sh
sudo osapi install --json              # osapi-nats, osapi-signer, osapi-controller and osapi-agent
sudo osapi install --dry-run --json    # each step that it would change
sudo osapi uninstall --purge --json    # also the configs and the state
```

The install writes the config of NATS and of the controller only when the host
does not have it, so a second run keeps an edit. `--tls-credentials api,nats` is
the exception: the unit of each component loads the certificate and the key of
those servers as credentials, from a systemd drop-in that the host has, and the
install sets their TLS keys in each config, also in one that the host has. The
controller then connects to NATS at the host of `--url`, which the certificate
names. In the config of the agent that the host has, it sets the labels of
`--labels`, removes each other label, and keeps each other key. It restarts a
component only when its unit, its config or the binary changed; `--restart`
restarts each one. When NATS makes no certificate in a minute, the install
fails: read its log (`journalctl --namespace osapi -u osapi-nats`). The install
copies the NATS credentials that the controller uses from
`/var/lib/osapi/nats/pki/nats-auth` into `/var/lib/osapi/controller/nats-auth`
at each run. It then copies `controller.pub`, the key of the controller, into
the key directory of NATS. Install each other agent with a join string
([join.md](join.md)).

Each component runs in `osapi.slice`. The root broker and each call and step
that it runs run in `osapi-work.slice`. The map `<component>.resources.systemd`
of the agent, the controller and NATS, and `agent.broker.resources.systemd` for
`osapi-work.slice`, has the resource directives of systemd that the install
writes, such as `MemoryHigh: 1G` or `CPUWeight: 100`. Each map is empty by
default. `osapi config list --json` lists the keys, and `osapi config validate`
refuses a directive that is not a resource directive. With `MemoryHigh`, the
install sets `GOMEMLIMIT` to `<component>.resources.gomemlimit_percent` of it.
The install runs `systemd-analyze verify` on each unit before it writes it, and
reads each directive back with `systemctl show` after the restart: `.limits` of
`install --json`, each with `set`, `read` and `differs`. A directive with
`differs` sets the condition `LimitsDiffer` of the component
(`health status --json`), and each limit is a point of the gauge
`osapi_resource_limit`.

[`osapi client agent get --hostname <host> --json`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/agent/get)
has `.limits` of the host: each directive of each component on it, with `set`,
`read`, `differs` and `no_effect`, the use of `osapi.slice` with its tasks, and
the pressure of the host. `no_effect` says why the kernel does nothing with a
directive, such as `MemoryHigh` on cgroup v1 or `IOWeight` on a disk with no BFQ
and no `io.cost`. A host with no cgroups, such as macOS, has `.limits.applies`
false and `.limits.reason`. The condition `LimitsNear` is set while the RSS of a
component is `<component>.resources.near_percent` (90) or more of its
`MemoryHigh` or `MemoryMax`, or while a PSI of the host is
`agent.conditions.pressure_threshold` (20) or more. The fact keys
`@fact.cgroup.version` and `@fact.systemd.version` give the cgroup version and
the version of systemd of a host.

On systemd 245 or later, the agent, the controller, the signer and NATS log into
the journal namespace `osapi`: read their logs with
`journalctl --namespace osapi -u <unit>`, or with
[`osapi client node log list --unit <unit> --json`](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/node/log/list),
which reads the namespace for a unit of osapi. On systemd 239 they log into the
default journal. The map takes `LogRateLimitIntervalSec` and
`LogRateLimitBurst`. `nats.server.max_pending` caps the memory of NATS for each
slow connection, and `nats.server.jetstream.max_file_store` caps its store on
the disk.

NATS and the controller can run on two hosts. `osapi cluster apply` then runs
these two commands. Each host must reach port 4222 of NATS:

```sh
sudo osapi install --nats --nats-url tls://192.0.2.10:4222 --json
sudo osapi install --controller --url https://ops.example.com \
  --nats-url tls://192.0.2.10:4222 --nats-auth - --json < nats-files.json
```

`--nats-auth -` reads one JSON object from standard input, with the content of
each file that the controller takes from the host of NATS, by its name. The
names are those of the files in `/var/lib/osapi/controller/nats-auth` of a host
with both, and `nats.crt`, the certificate of NATS. Leave `nats.crt` out when
NATS has a certificate that the system of the controller trusts. The audit log
gets `natsauth.copy`, with the fingerprint of each file that changed, and no
content.

`osapi cluster apply` installs each host of a cluster file from your computer,
over SSH. The key of each host must be in `~/.ssh/known_hosts`, and the user of
the file needs sudo with no password. It runs `osapi install --url` on the host
of NATS and the controller, and `osapi install --agent` with a join token of one
use on each other host. The join token has the labels of the host. On a host
with the config of an agent, it runs the install again with no join token. Thus
a second run gives each host the build of this run and the labels of the file,
and restarts each component whose binary or config changed. `state` of such a
host is `updated`, or `unchanged` when the run changed nothing on it: its build,
its configs, its units, its drop-ins and its labels. A spec that the controller
has already gets no new revision. Thus a run of the same file and build changes
nothing, and a caller can run apply each time. It then reads the config that the
controller keeps for the agent of each such host, and sets the labels of the
file there when they differ: the agent applies them at once, with no restart.
Each host names its agent with `hostname`. Two hosts with one name stop the run,
and so does an agent that has neither the name nor an address of its host. For
an https URL, it trusts only the certificate whose fingerprint the host of the
controller reports (`osapi pki cert get --name api`), so a self-signed
certificate works. Then it enables `install` on each host, uploads the binary of
each platform to the object store, and writes the Cluster spec with the machine
ID of each agent. At the end it writes the config of the CLI. It prints the URL,
an admin token, the revision of the spec and the path of that config:

```yaml
url: https://ops.example.com
ssh: { user: ubuntu, key: ~/.ssh/id_ed25519 }
hosts:
  - { address: 192.0.2.10, roles: [nats, controller, agent] }
  - { address: 192.0.2.11, roles: [agent], labels: { group: web } }
```

```sh
osapi cluster apply --file osapi-cluster.yaml --json
osapi cluster reset --file osapi-cluster.yaml --json   # osapi uninstall --purge on each host
```

While apply runs, it shows its phases: `check`, `connect`, `install`, `spec`,
`wait`, and `ready` with `--wait`. With `--json` it prints one JSON object on
its own line for each event, then its result on the last line. An event has
`event` (`phase`, `host`, `rollout` or `migration`), `time`, `phase` and
`state`, and `host`, `error`, `hosts`, `batch`, `batches` and `gate` when they
apply. An event of a host that upgrades also has `from`, `to`, `step`, `jobs`,
`started` and `ended`. An event of a migration of a host has `migration`, its
name, and `number`, and `error` tells why it did not run. Read the result with
`tail -n 1`. The result has `state_counts`, the count of the hosts in each
state, `hosts`, each host, and `attention`, each host with an `error`.

At its end, apply waits until the Cluster reconciler is done on each host that
stays, at the revision of the spec that it wrote. `revision` of the result of a
host in `osapi client reconciler get --name cluster --json` is the one that the
reconcile read. Apply exits 1 when no other host is done in 5 minutes, when each
late host is `ended`, or when the reconciler is paused. It prints its output all
the same, and wrote the config of the CLI before the wait. `error` of a host
tells what to do:

- `the registry has no admitted agent for it`: start `osapi-agent` on the host,
  or run apply again.
- `the cluster reconciler is paused`: run
  `osapi client reconciler resume --name cluster`.
- The error of the reconcile: fix its cause. The reconciler tries an `error`
  again by itself. After an `ended`, run
  `osapi client reconciler run --name cluster`, which tries each host now.

With `--wait`, apply then reads `osapi client agent list` until the agent of
each host that stays is `Ready`. The Cluster reconciler is done with a host
whose agent its update restarts only when the new process of the agent runs, so
the old process does not end the wait. Thus a caller needs no wait of its own,
and compares no `started_at`. After `--wait-timeout`, 5m by default, it exits 1,
and `error` of each late host has the state of its agent, or says that the list
has no agent with its machine ID:

```sh
osapi cluster apply --file osapi-cluster.yaml --wait --wait-timeout 10m --json
```

`osapi cluster reset` removes osapi from each host of the file, the agents
first, then the host of the controller, and that of NATS last. It needs no
controller, and skips a host with no osapi. A host with `remove: true` that does
not answer is `unreachable`, and the run continues.

Apply refuses a host with a key file of an osapi from before the hybrid keys,
such as `controller.key`, before it changes a host. This build does not read
such a key. The cluster then needs a new install: run `osapi cluster reset` with
the file, then `osapi cluster apply`.

With no `--file`, apply reads `osapi-cluster.yaml` in the directory of the osapi
config file, which `-f` or `OSAPI_OSAPIFILE` names: `/etc/osapi` by default. A
new cluster has no config file yet: apply then runs on the defaults. Reset
always needs `--file`, as it purges each host of the file.

NATS and the controller can be on two hosts from the first apply:

```yaml
hosts:
  - { address: nats.example.com, roles: [nats, agent] }
  - { address: 192.0.2.11, roles: [controller, agent] }
  - { address: 192.0.2.12, roles: [agent] }
```

Apply installs NATS first. Then it copies the credentials and the certificate
that NATS made to the host of the controller over SSH, and the public key of the
controller to the host of NATS. No file on your computer has them. A run that
stopped continues when you run apply again.

- Each host reaches NATS at `tls://<address>:4222`, with the address of the
  file. Open port 4222 of the host of NATS to each other host.
- The address of the host of NATS is in the config of each host, so it cannot
  change. When it can change, give the host a DNS name in the file.
- NATS and the controller do not move to a different host, also when one host
  has the two. Apply refuses such a file before it changes a host, and names the
  host that has the role. A different host needs a new cluster:
  `osapi cluster reset` with the old file, then `osapi cluster apply`. When a
  host of the old file is gone, first put the new host in its place in that
  file.
- NATS with static users, or with a `resolver_file`, has no credentials that
  apply can copy. Then give `nats` and `controller` to one host.

`url` is where a person reaches the controller. A file with no `url` gets
`https://<address>:8080`, with the address of the host of the controller. Give
`url` when a person reaches it at a different name, such as a load balancer.

Apply writes `osapi.yaml` in the directory of the cluster file, mode 0600, with
the keys that the CLI needs to reach the controller. They are
`controller.client.url`, `controller.client.tls.fingerprint` for an https URL
([certificates.md](certificates.md)), and
`controller.client.security.bearer_token`, the admin token. It keeps each other
key and comment of a file that is there. A second run also keeps the token, when
it is an admin token for the URL of the cluster file that lives for 30 days more
and the controller accepts it. Else it makes a new one. Give the file to osapi:

```sh
osapi -f osapi.yaml client agent list --json
```

A run that cannot write the file stops before it connects to a host, so no run
loses its token. On a computer with an agent, `/etc/osapi/osapi.yaml` is the
config of that agent: give `--file` a cluster file in another directory. When
the first run installs the agent of this computer, the config of that agent
stays, and `config` of the output is empty. Then only `token` of the output has
the token, so keep it.

`privileged` of a host names the behaviors that the root broker of its agent
runs work for, as `osapi install --privileged` does, such as
`privileged: [sysctl, hostname]`. Each host also gets `install`: `apply` enables
it at each run, so that the Cluster reconciler can upgrade the host. `install`
is root equivalent. It writes the units and the binaries that root starts, and
loads the policy of the agent. Thus `privileged` names what the agent can do as
root beyond `install`.

`tracing` of the file is where NATS, the controller and each agent send their
traces: in a new config of NATS and of the controller, and in the config of each
agent, also one that the host has. It has the keys of `telemetry.tracing` of the
config of a component: `otlp_endpoint`, `url`, and `tls` with `enabled`,
`server_name` and `ca_file`, a PEM certificate on each host to trust besides the
roots of the system. `url` is where a person opens the traces, such as Jaeger.
Only the controller gets it, at the first reconcile, and
`osapi client telemetry trace get` needs it:

```yaml
tracing:
  otlp_endpoint: collector.example.com:4317
  url: https://traces.example.com
  tls: { enabled: true, server_name: collector.example.com }
```

Apply writes the same keys in `config` of the Cluster spec, for each component,
so the Cluster reconciler keeps the tracing.

`tls` of the file names a certificate and its key that a host already has: `api`
on the host of the controller, and `nats` on the host of NATS. Give both files
or neither, each as an absolute path. `api` needs an `https` url. Apply writes
the drop-in `osapi-cluster.conf` of the unit of NATS and of the controller,
which loads the files as credentials, so a file that only root reads works. The
install gets `--tls-credentials`, and names them in the TLS of each config, also
of one that the host has, in place of a self-signed certificate. With `nats` on
the host of the controller, the controller connects to NATS at the host of the
url, which the certificate names. A unit that runs starts again when a file
differs from the copy that the unit loaded, such as a renewed certificate:

```yaml
tls:
  api: { cert_file: /etc/tls/ops.crt, key_file: /etc/tls/ops.key }
  nats: { cert_file: /etc/tls/ops.crt, key_file: /etc/tls/ops.key }
```

`osapi cluster reset` removes the drop-ins.

`config` of the file has other keys of `osapi config list` for `nats`, for
`controller` and for `agent`, each with its value as the type of its key: a
bool, a number, a text, a list or a map. Each component takes `crypto.suite` and
`debug`, and the agent takes the keys of `behaviors`. A host can have its own
`config`, and a key of the host replaces the same key of the file for that host:

```yaml
config:
  nats:
    nats.server.metrics.enabled: false
  controller:
    controller.pki.delete_after: 24h
  agent:
    agent.max_jobs: 8
    agent.facts.disabled: [docker]
hosts:
  - address: 192.0.2.11
    roles: [agent]
    config:
      agent:
        agent.max_jobs: 16
```

Check the file before you apply it. `osapi cluster validate` builds the config
of each component of each host: the defaults, then `config` of the file, then
`config` of the host. It checks each key, then runs the rules of
`osapi config validate` on the config, and changes nothing. Each problem has its
host, its component, its rule, its key, its message and its fix:

```bash
osapi cluster validate --file osapi-cluster.yaml --json   # exit 1 on a problem
```

Apply runs the same check before it connects to a host, and stops on a problem.
Then it puts the keys in `config` of the Cluster spec. The install does not set
them: the Cluster reconciler writes them at the first reconcile of each host.
Thus a key that NATS or the controller needs at its first start goes in
`/etc/osapi/nats.yaml` or `/etc/osapi/controller.yaml` of its host before the
first apply, and in `config` too. The install adds no key to a file that is
there, other than the keys of `tls`, so give the file each other key that
`osapi install` writes.

`config` refuses a key that can cut a host from the cluster: its name, its port,
its key directory, its NATS connection, and the names of the stream and the
buckets. Such a key goes only in the file of the host, and the reconciler keeps
it there.

A certificate of your own for NATS is such a key. The controller and the agents
trust the certificate of the first start, and refuse the next one. Before the
first apply:

- Put `nats.server.tls.cert_file` and `nats.server.tls.key_file` in
  `/etc/osapi/nats.yaml`. NATS reads the key as the system user `osapi-nats`,
  which the install makes: make that user first.
- Put `controller.nats.urls` in `/etc/osapi/controller.yaml`, with a host that
  the certificate names. For a CA that the system does not trust, put
  `controller.nats.tls.ca_file` there too.

A file with `tracing` cannot have a `telemetry.tracing` key in `config`. Each
apply writes the spec from the file, so a key that only
`osapi client cluster update` set goes: put it in the file.

The connection to each host offers `ssh.key`, and then the keys of the SSH agent
at `SSH_AUTH_SOCK`. With no `key` in the file, it offers only the keys of the
SSH agent. A key with a passphrase works only through the SSH agent: add it with
`ssh-add`. An SSH agent that gives no keys, such as a locked one or the socket
of a shell that ended, is logged, and the key of the file connects.

When this computer cannot reach the hosts, `ssh.jump` names a jump host that the
command goes through to each host, as `ProxyJump` of OpenSSH does:
`jump: { address: hub.example.com, user: ops, key: ~/.ssh/id_hub }`. The user
and the key of the jump host are those of `ssh` when the file gives none. The
key of the jump host must also be in `~/.ssh/known_hosts`.

A new build restarts NATS, which signs the permissions of its roles again with
the same keys, so a new subject or bucket of the build is not refused. NATS
listens on each interface of that host on port 4222, so that the agents of the
other hosts join it: open the port to them. The command copies osapi of this
build to a host whose binary does not have its SHA-256, also a different build
of the same version: this binary, or for a host of another OS or CPU the path
that `binaries` of the file gives, such as
`binaries: { linux/arm64: ./osapi_linux_arm64 }`. With no path, it downloads the
binary of the release of this build. A host whose binary has the SHA-256 of
`checksums.txt` needs no download of the binary, and a run downloads the binary
of each platform once.

Apply verifies a release before it copies a binary to a host. `checksums.txt`
and each binary that it downloads need an attestation in `attestations.jsonl` of
the release, which the release workflow of osapi signed for the tag of this
build. The binary must also have the SHA-256 of its name in `checksums.txt`. No
flag turns the check off. A run that downloads needs two hosts: GitHub, for the
files of the release, and `tuf-repo-cdn.sigstore.dev`, for the public keys of
Sigstore. When a file does not pass, or a host does not answer, the run stops.
The error has the file and the reason. Then give the binary in `binaries` of the
file. v0.3.0 and the releases before it have no attestations.

After it uploads the binary of a platform to the object store, apply asks the
controller to sign it with the build key of the fleet: a binary of a release
with its version, and a build of `osapi xbuild` with the module of each
extension. The admin token of the run has `build:sign`. The agents check the
signature before they install the binary. When the controller of the config of
the CLI answers at the start of a run, apply asks it for the signature before it
copies a binary, and copies the signature beside the binary as
`/usr/local/bin/osapi.sig`, also on a host that has the binary. `osapi install`
on a host that has osapi takes a different binary only with that file, which a
controller key of the host endorsed, or when the binary is a release whose
attestation verifies. When that controller does not answer, apply refuses a
build for a host that has osapi, before the copy: start the controller, or give
`--allow-unsigned`. The first run has no controller: the first install trusts
the binary.

```sh
osapi cluster apply --file osapi-cluster.yaml --allow-unsigned --json  # a development build
sudo osapi install --url https://ops.example.com --allow-unsigned --json
```

`--allow-unsigned` installs a development build: apply signs nothing, each
install gets `--allow-unsigned`, and the spec has `allow_unsigned`, so the
agents install the binary with no signature.

`binaries` of the output has a row for each platform: `source`, `verified: true`
for a binary of a release, and `key`, the number of the build key that signed
it. For a path of `binaries` and for the binary that runs apply there is no
`verified`, and the text says `not a verified release`. Verify such a binary
yourself:
https://osapi-io.github.io/osapi/sidebar/operate/secure/verify-a-release has the
steps.

Before its uploads, apply removes from the object store each binary of the name
`osapi-<version>-<os>-<arch>` that the Cluster spec on the controller does not
name and that the run does not upload. No host moves to such a binary. `removed`
of the output lists each one. A file with another name stays, also one that a
person uploaded. Thus each upgrade keeps at most the binaries of two builds.

An upload to a full object store fails with 507 and the reason
`insufficient_storage`, and apply stops at once. List the files, and delete each
that no deploy needs:

```sh
osapi client file list --json
osapi client file delete --name app.conf --json
```

The controller keeps the Cluster spec: the desired cluster, with each host by
its machine ID, its roles, the binary of each platform and the config of each
component. The spec has a revision. An update gives the revision that it read,
or 0 when there is no spec. When the spec changed after that read, the update is
a 409: get the spec again. Only an admin can update it.

```sh
osapi client cluster get --json                                     # the spec and its revision
osapi client cluster update --file cluster.yaml --revision 3 --json # the new revision
osapi client cluster delete --revision 4 --json                     # no spec
osapi client reconciler get --name cluster --json                   # the result of each host
```

A delete removes nothing from a host: each host keeps osapi and its config, and
the Cluster reconciler no longer changes it. The result of each host goes in an
hour or less. The next `osapi cluster apply` writes a new spec, and the next
update gives revision 0. Only an admin can delete the spec, and a different
revision is a 409. To take osapi off a host, use `remove: true` instead.

The Cluster reconciler runs `install update` on the agent of each host of the
spec: its roles, its labels, its enabled list, and the binary of its platform.
The agent downloads and installs that binary only when the SHA-256 of the binary
on its host differs, also for a different build of the same version, and only
when a build key of the fleet that is not revoked signed it, or the spec allows
a development build: `osapi cluster apply --allow-unsigned` writes
`allow_unsigned` in the spec. An agent that ran a newer install of the spec
refuses an older install or delete that comes late. A controller that was
installed after the spec was written, with a binary that the spec does not name,
sends no binary: `osapi cluster apply` installs the controller first and writes
the spec at its end. Until then, the note of a host is
`no upgrade: the controller is newer than the spec`. A host runs the install
only after `sudo osapi agent privileged enable --name install`. A host whose
agent is not admitted waits one minute and runs again. The reconciler writes the
config of each component of such a host from the keys of `config` in the spec.
The NATS settings that the join wrote stay, and so does each key that `config`
refuses. Another edit of the file goes at the next reconcile, so put the key in
the spec.

An update that replaces the binary is an upgrade. First the reconciler cordons
the host: it writes the drain flag `upgrade`, with the audit entry
`cluster.cordon`. The agent then runs only the jobs of the system. It skips each
job that an API token sent, with the status `skipped`, and gives each job of
`_any` back to a different host. The reconciler waits for the jobs that run, up
to `controller.cluster.quiet_timeout` (`--controller-cluster-quiet-timeout`,
default `5m`), then sends the install update. The stop of the old agent waits
for each job that still runs, up to `agent.shutdown_timeout`
(`--agent-shutdown-timeout`, default `35m`), and the reconciler waits for the
new process while the old one has a job. The stop cuts a job that runs longer:
the controller audits it as `job.cut`, and NATS gives its message to the next
start of the agent. When the new agent runs, the reconciler takes back the
cordon, with the entry `cluster.uncordon`, and waits until the agent is `Ready`.
A drain of a person stays. A cordon that an upgrade did not take back, after a
stop of the controller or an uncordon that failed, goes at the next update of
the host: its resync, or the resume of a failed host.

A `rollout` block of the cluster file changes the hosts with only the role
`agent` in batches, and not each host at the same time:

```yaml
rollout:
  max_failures: 1
  batches:
    - size: 1 # the canary, after an approval of the plan
      gates: [{ kind: approval }]
    - size: 25% # after an approval of the canary
      gates: [{ kind: approval }]
    - size: 100% # the rest
```

`size` is a count of hosts or a percent of the hosts of the plan, rounded up.
The last item repeats until each host has a batch. `max_failures` is the count
of failed hosts that the rollout allows: give it, also as 0. Apply fixes the
plan in the spec, in the order of the file. It gives a host of the plan that has
an agent no build and no install over SSH: the host is `planned` in the output,
and the Cluster reconciler updates it in its batch. A new host, and the hosts of
NATS and of the controller, get the install over SSH first, as with no rollout.
A host that joins later waits for the next apply.

A batch starts when each host of the batch before it is `done`, `failed` or
`held`, and each of its gates is open. A host is `held` when the registry has no
admitted agent for it one minute after its batch starts: that is not a failure.
More failed hosts than `max_failures`, or a denied gate, stop the rollout, and
no other host starts:

```sh
osapi client cluster rollout get --json                   # each batch, gate and host
osapi client cluster rollout approve --id 7-2 --json      # open the pending gate
osapi client cluster rollout deny --id 7-2 --reason "the canary logs errors" --json
osapi client cluster rollout resume --revision 7 --json   # retry the failed and held hosts
osapi cluster status --json                               # the state of each host, once
osapi cluster status --watch --json                       # the events, until it ends
```

`state` of the rollout is `none`, `running`, `waiting` (a gate is pending, and
`gate` has its ID), `stopped` or `done`. A gate is `waiting`, `pending`,
`approved` or `denied`. Read the `error` of each failed host before an approval.
Only an admin decides on a gate, and the API audits each decision. `resumable`
is true when a host is `failed` or `held`, or a gate is denied: fix the cause,
start the agent of a held host, then resume. A resume puts those hosts back in
their batch and a denied gate back to `pending`. Apply waits while the rollout
runs, and ends when it is `waiting`, `stopped` or `done`: `rollout` of its
output has the state and `next`, the command that the rollout waits for. A
rollout that stopped exits 1. The health check `rollout` is `waiting` or `error`
then, and `osapi_cluster_rollout_hosts` counts the hosts in each state.

A host has `from`, the version of its agent, `to`, the version of the spec, and
`started`, when its upgrade started. While it upgrades, `step` is `quiet` (it
waits for its jobs, and `jobs` has their count), `sent` or `restart` (it waits
for the new agent).

`osapi cluster status` reads the stored spec from the controller of the config
of the CLI. It gives `state_counts`, `attention`, `hosts` and `rollout`, as
apply does. With `--watch` it shows the live view of apply again, and a gate
that waits does not end it. It ends when each host is `done`, or the rollout is
`done` or `stopped`, and exits 1 for `stopped`, or for a late host that the
reconciler cannot get done.

To take a host out of the cluster, give its line `remove: true`, and run
`osapi cluster apply`:

```yaml
hosts:
  - { address: 192.0.2.10, roles: [nats, controller, agent] }
  - { address: 192.0.2.11, roles: [agent], remove: true }
```

Apply opens no connection to that host: its state in the output is `leaving`.
The reconciler runs `install delete` on its agent with each component and
`purge`, and then deletes its admission record. `note` of the result of the host
in `osapi client reconciler get --name cluster --json` is `pending removal`
until the host answers, and then `removed`. Delete the line after `removed`. Two
cases need more:

- Apply finds the machine ID of the host in the Cluster spec, or from the agent
  with its name or address. When it has neither, it stops. Give the line the
  `machine_id` that `osapi client admission list --json` has.
- A host that never answers again stays at `pending removal`. Delete its access
  with `osapi client admission delete --machine-id <id>`, and the note is then
  `removed`.

To add the host again, delete `remove` and `machine_id` from its line, and run
apply. The hosts of the controller and of NATS cannot leave. `machine_id` is
only for a line with `remove`.

A line that goes with no `remove` changes nothing on the host. Apply lists each
such host that the controller still admits in `dropped`, with the `line` that
removes it.

One host of the Cluster spec has `nats` and one has `controller`, the same host
or two hosts. Neither role moves. The update is a 400 on the field `hosts` when
the host with `nats` does not have the machine ID of the host on which NATS
runs, or the host with `controller` that of the controller that answers. With
two hosts, a new address of the host with `nats` is a 400 too. The update is a
503 until NATS is in the registry. The reconciler sends no binary to two such
hosts: when the version differs, their result has an error that says to run
`osapi cluster apply`.

The state of each component is in `/var/lib/osapi/<component>`: the JetStream
store in `/var/lib/osapi/nats/jetstream`, the keys of NATS in
`/var/lib/osapi/nats/pki`, and the keys of the controller and the vault key in
`/var/lib/osapi/controller`. A command of the admin on this host, as root, finds
each of them with no config. The controller and each agent connect to NATS
through `controller.nats.*` and `agent.nats.*`, which must point at the server
and use the same `namespace` as `nats.server.namespace`.

An agent's name is `agent.hostname`, or the host's own name when that is empty.
Its `agent.labels`, at most five, are the labels that it consumes jobs on. A
`group:web` style target matches only the labels that the controller counts: the
labels of the join token of the agent, then the labels of
`osapi client agent config update` over them (`references/fleet.md`).

The agent reads the facts of its host through the gohai collectors of its
binary. A gohai extension is a collector of a module outside gohai, such as
`acme.raid`, that a build of `osapi xbuild` has (`references/binary.md`). These
commands show and check the extensions of the binary that runs them, the gohai
extensions with the parts of osapi:

```sh
osapi extension list --json                   # each extension: kind, module, version
osapi extension get --name acme.raid --json   # its fields, and what it reads
osapi extension validate --json               # each problem, with its fix
osapi extension create --name acme.raid --kind collector  # a new module
osapi dsl behavior validate --json            # the rule policy: each read has a rule
```

What an extension reads has the reads that it declares for a host with content,
with `collector.ContentReads`. The policy of the agent has a rule for each read.
A read that the policy cannot have, such as a path with no SELinux label, is a
problem of the rule `policy` of `osapi dsl behavior validate`, with the
extension and the path.

The agent collects the fact of each gohai extension of its binary. `facts` of
`osapi client agent get --json` has the fact under the name of the extension.
The text of `osapi client agent get` has one line for each dotted key of a fact,
such as `acme.raid.disks: 2`, so no value hides. The page of the agent in the UI
shows each field with its type, from `collectors` of
`osapi client catalog get --json`. Each fact has a key: `acme.raid` for the
whole fact, and `acme.raid.<field>` for a field, with the JSON name of the
field. `osapi client agent facts list --json` lists these keys with the built-in
keys, each with its Go type.

An `@fact.<key>` reference in a string input takes only a scalar key, one value:
a string, a number or a bool, such as `@fact.interface.primary` or
`@fact.acme.raid.level`. A field with a fact validator (`ip_or_fact`,
`interface_name`, `alphanum_or_fact` or `fact_refs`, which the arguments of
`command exec` and the command line of `command shell` have) refuses a list or
an object key, such as `@fact.interfaces` or `@fact.acme.raid.disks`, before the
API queues the job. In another string field, such as the `cwd` or the `command`
of `command exec`, the job fails on the agent. A template reads any key with its
type, also a list or an object:
`{{ range .Fact "acme.raid.disks" }}{{ . }}{{ end }}`. It reads a field of an
object by its Go name, such as
`{{ range .Fact "interfaces" }}{{ .IPv4 }}{{ end }}`. In
`osapi client agent facts list --json`, `reference` of each key says whether a
reference takes it, and `fields` gives the name that a template reads beside the
JSON name, such as `"ipv4": ".IPv4"`. The agent leaves out the fact of an
extension that failed, or a fact over 64 KiB, and logs a warning with its name.
`agent.facts.disabled` in the config of the agent lists the collectors that it
does not run, such as `acme.raid`.
[Add a gohai extension to osapi](https://osapi-io.github.io/osapi/sidebar/operate/add-a-gohai-extension)
tells how to build osapi with an extension and put the build on the hosts.

Each component also has a metrics port, `*.metrics.port`, which serves
`/metrics`, `/health` and `/health/ready` without a token, for a process
supervisor or a load balancer. It listens on localhost by default. For a load
balancer or a Prometheus on another host, set `*.metrics.host` to an address of
the host.

`nats.server.pprof.enabled`, or `osapi nats start --nats-server-pprof-enabled`,
serves the Go profiles of the NATS process at `/debug/pprof/`, on `127.0.0.1` at
`nats.server.pprof.port` (6060). Each user of the host can read them. A heap
profile shows what holds the memory of NATS.
[Metrics](https://osapi-io.github.io/osapi/sidebar/operate/observe/metrics)
tells how to read it.

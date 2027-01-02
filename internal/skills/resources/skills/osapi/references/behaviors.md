# Behaviors

A behavior is an area of a host osapi manages, such as `sysctl`. Each has
methods, and each method has a typed input and output.

```sh
osapi dsl behavior list --json                                      # every behavior and its methods
osapi dsl behavior get --name sysctl --json                         # surfaces, methods, chains, telemetry
osapi dsl behavior method get --name sysctl --method update --json  # one method's input and output schema
```

`dsl behavior get --json` gives, for the behavior:

- `api` and `cli`: whether it is served over REST and has commands.
- `platforms`: where it runs. On any other platform its methods report
  `skipped`, which is not a failure. A read that finds no item on a host reports
  `not_found` for that host, which is not a failure either. A write or an action
  on an item that is not there reports `failed`.
- `root`: the programs it runs as root on the host, through the root broker.
- `uses` and `used_by`: the behaviors it is built on, and those built on it.
  Calling one that uses others runs those too.
- `telemetry`: the span and metric names its calls record, and which inputs are
  recorded on the span.

And per method, in `methods`:

- `command`: the CLI command to run, such as `osapi client node sysctl update`.
  Empty when the behavior has no CLI; use `route` and the API instead.
- `route` and `http_method`: where the API serves it. Empty when it has no API.
- `permission`: what your token needs, such as `sysctl:write`.

`dsl behavior method get --json` gives one method in full: the fields above, and

- `input`: JSON Schema. Each property is a flag of the same name; `required`
  lists the ones you must pass. `pattern`, `enum`, `minLength` and the rest are
  checked before the job is queued, so a value that breaks them fails with
  `invalid_request` and nothing runs.
- `input_type` and `output_type`: the Go types the schemas come from.
- `output`: JSON Schema for one result row. Every row also carries `hostname`,
  `status` and, when it failed, `error`. A write's row carries `changed`, which
  is `false` when the host was already in that state.
- `examples`: sample inputs with the output one host returns for each.

Each `list` takes `--match` and `--limit`. Each host keeps the items whose name
matches the pattern of `--match`, such as `nginx*`, then the first `--limit` of
them: 100 when you do not give it, and 1000 at most. sysctl matches the key,
such as `net.ipv4.*`. A list whose items have no name, such as the entries of
the journal, takes only `--limit`. When a host has more items than it sends,
each of its rows has `truncated: true`. Then give a `--match`, or a larger
`--limit`.

A read (`verb: read`) changes nothing. You can safely do a write again. A create
of something that exists succeeds with `changed: false`. A delete of something
that is not there also succeeds with `changed: false`. Updating something absent
fails.

A command waits for the host by default. With `--no-wait`, it does not wait: it
prints the job ID, and the API answers 202. Read the result with `job get`. The
target is one host: `_any`, a hostname, or `_all` or a label of one host.

```sh
osapi client node sysctl update --target web-01 --key vm.swappiness --value 10 --no-wait --json
osapi client job get --id <job_id> --json
```

[Job system](https://osapi-io.github.io/osapi/sidebar/features/platform/job-system#a-request-that-does-not-wait)
tells how a job that does not wait runs.

`install` puts the components of osapi on a host that has an agent, through the
controller: it adds a role, `nats` or `controller`, or upgrades the components
that the host has. It is root equivalent: each method runs the chain of
`osapi install` as root, in a privileged step of the root broker. A host runs it
only after its admin runs `sudo osapi agent privileged enable --name install`.
Its writes are admin only:

```sh
osapi client node install get --target web-01 --components agent --json
osapi client node install update --target web-01 --components nats,controller --binary /usr/local/bin/osapi --url https://ops.example.com --json
osapi client node install delete --target web-01 --components controller --json
```

To upgrade osapi on a host, upload the new binary and give the object and its
SHA-256. The step checks the SHA-256 as root and copies the binary to
`--binary`. Then it restarts each component, and the agent five seconds after
the result of the job:

```sh
osapi client file upload --name osapi-1.1.0 --file ./osapi --json
osapi client node install update --target web-01 --components agent --binary /usr/local/bin/osapi --object osapi-1.1.0 --sha256 "$(sha256sum ./osapi | cut -d' ' -f1)" --json
osapi client node install update --target web-01 --components agent --binary /usr/local/bin/osapi --object osapi-dev --sha256 "$(sha256sum ./osapi | cut -d' ' -f1)" --allow-unsigned --json
```

The agent installs the object only when a build key of the fleet that is not
revoked signed its SHA-256 and its extensions: `osapi xbuild --sign` and
`osapi cluster apply` ask the controller for the signature. Root checks it again
with the build key of `/usr/local/bin/osapi.sig`. `osapi cluster apply` writes
that file on each host that it reaches, after the controller signs the binary.
Else the job fails with the reason. `--allow-unsigned` installs a development
build with no signature, only on a host where root wrote
`/etc/osapi/privileged/allow-unsigned`. `sudo osapi install --allow-unsigned`
and `osapi cluster apply --allow-unsigned` write that file.

It cannot put the first agent on a host: a host with no agent gets one from
`sudo osapi install --agent`, or from `osapi cluster apply` over SSH.

Most operations on a host are not behaviors yet. Their commands are under
`osapi client node`, such as `osapi client node service list` and
`osapi client node package get`. `osapi help client node --json` lists them, and
`osapi help client node <domain> <command> --json` gives the flags of one. They
take the same `--target` and return one result for each host, in the same way.
When a domain moves to a behavior, `dsl behavior list` shows it.

A schedule and a container take `limits`, one flag for each field, such as
`--limits-memory 512M --limits-cpus 1.5`. Their reads show the limits, and
[docker get](https://osapi-io.github.io/osapi/sidebar/usage/cli/client/node/docker/get)
shows `oom_killed`. Each OOM kill of a workload is an `oom_killed` event in the
timeline of its host:

```sh
osapi client node docker get --target web-01 --name app --json
```

A workload runs outside the slices of osapi. `service` refuses a unit file whose
`Slice=` names one, or has a specifier such as `%p` (rule `no_osapi_slice`).

The operations of osapi itself, such as the agents and the jobs, are not on a
host. [endpoints.md](endpoints.md) tells about them.

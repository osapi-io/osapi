# System facts

Agents collect **system facts** automatically. A fact is a typed property of the
host that the agent runs on. The agent publishes the facts to a NATS KV bucket.
Facts are used in two features: the `agent get` output, and **fact references**
(`@fact.*`), which put live system values in job parameters.

## What the agent collects

The agent collects the facts with [gohai](https://github.com/osapi-io/gohai)
every 60 seconds: its kernel, hostname, cpu, init, package_mgr, network,
virtualization, cgroup and block_device collectors. `agent.facts.interval` sets
this. The agent stores the facts in the `agent-facts` KV bucket, with a 5-minute
TTL.

`agent.facts.disabled` lists the collectors that the agent does not run, such as
a gohai extension that is slow on a host. A disabled built-in collector leaves
its facts empty. The agent does not start when the list names a collector that
is not a built-in fact collector or a gohai extension of its binary.

| Fact              | Description                                        | Example value        |
| ----------------- | -------------------------------------------------- | -------------------- |
| Architecture      | CPU architecture, as `uname -m` prints it          | `x86_64`, `arm64`    |
| Kernel Version    | OS kernel version string                           | `6.8.0-51-generic`   |
| FQDN              | Fully qualified domain name                        | `web-01.example.com` |
| CPU Count         | Number of logical CPUs                             | `8`                  |
| Service Manager   | Init system                                        | `systemd`            |
| Package Manager   | System package manager                             | `apt`, `zypper`      |
| Interfaces        | Network interfaces with IPv4, IPv6, MAC and family | Refer to below       |
| Primary Interface | Interface name of the default route                | `eth0`, `ens3`       |
| Routes            | IP routing table entries                           | Refer to below       |
| Cgroup Version    | The cgroup version of the host                     | `v1`, `v2`, `hybrid` |
| Systemd Version   | The version of systemd of the host                 | `239`, `255`         |

A host with no cgroups, such as macOS, has no cgroup version and no version of
systemd. The cgroup and block_device collectors also give the controllers, the
IO scheduler of each disk, the use of each slice and the pressure of the host.
These are not fact keys. `agent get` shows them in its limits
([Limit the resources](../../operate/limits.md#see-the-limits-of-a-host)).

### Network interfaces

Each interface entry has:

- **Name**: the interface name, for example `eth0` or `ens3`
- **IPv4**: the IPv4 address, if it has one
- **IPv6**: the IPv6 address, if it has one
- **MAC**: the hardware address
- **Family**: `inet`, `inet6` or `dual`

The list has only interfaces that are up and that are not loopback interfaces.

### Routes

Each route entry has:

- **Destination**: the target network. The default route is `0.0.0.0`
- **Gateway**: the next-hop address
- **Interface**: the name of the outgoing interface
- **Mask**: the CIDR mask, for example `/24`. The default route is `/0`
- **Metric**: the route metric (Linux only)

The list has only IPv4 routes.

### Facts of gohai extensions

A gohai extension is a collector of a module outside gohai, such as `acme.raid`.
A build of `osapi xbuild` can have gohai extensions. The agent collects the fact
of each gohai extension of its binary with the built-in facts. It also collects
an extension that is opt-in, because the build selected it.
`osapi extension list` shows the extensions of a binary, the gohai extensions
with the parts of osapi.
[Add a gohai extension to osapi](../../operate/add-a-gohai-extension.md) tells
how to build osapi with one.

The agent puts the fact of each extension under its name in `facts`:

```json
{
  "architecture": "x86_64",
  "facts": { "acme.raid": { "disks": ["sda", "sdb"] } }
}
```

The agent leaves out the fact of an extension that failed, and a fact that is
larger than 64 KiB. Then it logs a warning with the name of the extension and
the error. The `FactsIncomplete` condition of the agent names each such
extension, and each extension whose fact is partial, with its status. One entry
of the KV bucket has all the facts of a host, and a large fact can make the
entry larger than the NATS payload limit of 1 MiB. The agent does not start when
gohai refuses an extension of its binary, for example two extensions with one
name, or an extension with the name of a built-in fact key.

The agent runs gohai as the user `osapi`. Thus an extension that needs root for
a read gives the fact of a read that is not root.

## Fact references (`@fact.*`)

Fact references put live system values in job parameters. When an agent
processes a job, it replaces each `@fact.*` token in the request data with the
value from its cached facts. The CLI and the API send the `@fact.*` string as it
is. The agent resolves it before it runs the operation.

### Available references

A reference takes a scalar key: a fact of one value, a string, a number or a
boolean. It resolves to the text of the value.

| Reference                       | Resolves to                                    | Example value        |
| ------------------------------- | ---------------------------------------------- | -------------------- |
| `@fact.hostname`                | The hostname of the agent                      | `web-01`             |
| `@fact.arch`                    | CPU architecture                               | `x86_64`             |
| `@fact.kernel`                  | Kernel version                                 | `6.8.0-51-generic`   |
| `@fact.fqdn`                    | Fully qualified hostname                       | `web-01.example.com` |
| `@fact.interface.primary`       | The default route interface                    | `eth0`               |
| `@fact.containerized`           | The agent runs in a container                  | `true`               |
| `@fact.cpu.count`               | The number of logical CPUs                     | `8`                  |
| `@fact.service.manager`         | The service manager                            | `systemd`            |
| `@fact.package.manager`         | The package manager                            | `apt`                |
| `@fact.cgroup.version`          | The cgroup version: v1, v2 or hybrid           | `v2`                 |
| `@fact.systemd.version`         | The version of systemd                         | `255`                |
| `@fact.<vendor>.<name>.<field>` | A field of one value of a fact of an extension | `raid10`             |

A built-in key names its fact in lowercase words with no underscore: a noun,
such as `arch`, and a qualifier of the noun after a dot, such as
`interface.primary` or `cpu.count`. The key of a field of a gohai extension has
the JSON name of the field, such as `@fact.acme.raid.level`.

A list or an object, such as `interfaces`, `routes` or the whole fact of a gohai
extension, is not one value. A template reads it with `.Fact`
([Templates](#templates)). A reference to it is refused, with an error that
names the key and its type.

`osapi client agent facts list` lists each key with its type and its
description: the built-in keys, then the keys of each gohai extension of the
binary. Its `reference` column says whether a reference can take the key. The
fact picker of the UI offers only those keys, and shows a list or an object with
the reason. These fields refuse a key that is not in the list, and a list or an
object, before the API queues the job:

- a field that takes an address or a fact, such as `--address` of
  `node connectivity ping` (`ip_or_fact`)
- a field that takes an interface, such as `--interface-name` (`interface_name`)
- the arguments and the command line of `node command exec` and
  `node command shell` (`fact_refs`)

In a different field, the job fails on the agent with an error that names the
reference.

### Usage examples

Get the DNS configuration of the primary network interface:

```bash
osapi client node dns get --target web-01 \
  --interface-name @fact.interface.primary
```

Print the hostname on the remote host:

```bash
osapi client node command exec --target web-01 \
  --command echo --args "@fact.hostname"
```

Use more than one reference in one command:

```bash
osapi client node command exec --target web-01 \
  --command echo \
  --args "@fact.interface.primary on @fact.hostname"
```

Print the RAID level that the gohai extension `acme.raid` found:

```bash
osapi client node command exec --target web-01 \
  --command echo --args "@fact.acme.raid.level"
```

Use fact references with a broadcast target:

```bash
osapi client node command exec \
  --command ip --args "addr,show,dev,@fact.interface.primary" \
  --target _all
```

### How it works

1. The CLI sends the `@fact.*` string in the job request data.
1. The API server publishes the job to NATS without a change.
1. The agent receives the job and looks for `@fact.*` tokens in the request
   data.
1. The agent resolves each token from its local cached facts.
1. The agent gives the resolved data to the provider, which runs the operation.

The agent resolves the references. Thus fact references work with broadcast
(`_all`) and with label targets: each agent puts in its own values. For example,
`@fact.interface.primary` is `eth0` on one host and `en0` on a different host.

If a fact is not available, the job fails with an error that names the reference
that the agent could not resolve. For example, the agent did not collect facts
yet, or the fact key does not exist.

### Supported contexts

Fact references work in **all string values** of an API request that goes to an
agent. The agent resolves all `@fact.*` tokens before it gives the data to the
provider. No endpoint needs special code. If a field accepts a string, it
accepts a reference to a scalar key.

This includes:

- **Single strings**: `--interface @fact.interface.primary`
- **Arrays**: `--servers "1.1.1.1,@fact.acme.dns.backup"` resolves the fact and
  keeps the IP address as it is
- **Nested maps**: the agent resolves references in JSON objects at all levels
- **All domains**: commands, DNS, sysctl, services, packages and the other
  domains

```bash
# Fact reference in an array field
osapi client node dns update --target _all \
  --servers 1.1.1.1 --servers @fact.acme.dns.backup \
  --interface-name @fact.interface.primary

# Each agent resolves its own facts, so broadcast works:
# web-01 might resolve @fact.interface.primary to "eth0"
# web-02 might resolve it to "ens3"
```

The agent does not change values that are not strings, for example numbers and
booleans.

### Templates

A template reads a fact with the same key as a reference, such as
`{{ .Fact "interface.primary" }}` or `{{ .Fact "cpu.count" }}`. Each fact has a
key, and a template reads a fact only with `.Fact`.
[Read a fact by its key](../config/file-management.md#read-a-fact-by-its-key)
tells how a template reads a list or an object fact.

## See the facts

Use `agent get` to see all the facts of one agent:

```bash
osapi client agent get --hostname web-01
```

The output has the architecture, kernel, FQDN, CPUs, service manager, package
manager, network interfaces and routes. Use `--json` to get all the structured
data. `facts` has the fact of each gohai extension, as JSON. The API and the SDK
give the same `facts`.

## Configuration

<!-- osapi:config agent.facts nats.facts -->

| Key                    | Type   | Default                                      | Environment                  | Description                                                                                                                                      |
| ---------------------- | ------ | -------------------------------------------- | ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| `agent.facts.interval` | string | `60s`                                        | `OSAPI_AGENT_FACTS_INTERVAL` | How often the agent collects and publishes facts.                                                                                                |
| `agent.facts.disabled` | list   | none: empty runs each collector of the facts | `OSAPI_AGENT_FACTS_DISABLED` | The gohai collectors that the agent does not run for its facts, such as acme.raid: a built-in fact collector or a gohai extension of the binary. |
| `nats.facts.bucket`    | string | `agent-facts`                                | `OSAPI_NATS_FACTS_BUCKET`    | KV bucket for agent facts entries.                                                                                                               |
| `nats.facts.ttl`       | string | `5m`                                         | `OSAPI_NATS_FACTS_TTL`       | TTL for facts entries (Go duration).                                                                                                             |
| `nats.facts.storage`   | string | `file`                                       | `OSAPI_NATS_FACTS_STORAGE`   | Storage backend: 'file' or 'memory'.                                                                                                             |
| `nats.facts.replicas`  | int    | none: empty is nats.replicas                 | `OSAPI_NATS_FACTS_REPLICAS`  | Number of KV replicas.                                                                                                                           |

<!-- /osapi:config -->

Refer to [Configuration](../../operate/plan.md#the-config-file) for all the
settings.

## Platform support

gohai collects the facts, with one call to these collectors, on each Linux
family: Fedora, RHEL and Arch get the same facts as Debian. A feature that is
not supported on a family still reports `skipped`.

| Fact              | gohai collector  | Linux reads                         |
| ----------------- | ---------------- | ----------------------------------- |
| Architecture      | `kernel`         | `uname -m`                          |
| Kernel Version    | `kernel`         | `uname -r`                          |
| FQDN              | `hostname`       | `hostname -s`, then DNS             |
| CPU Count         | `cpu`            | `/proc/cpuinfo`                     |
| Service Manager   | `init`           | the init process                    |
| Package Manager   | `package_mgr`    | the manager of the family on `PATH` |
| Interfaces        | `network`        | `/sys/class/net`, `ip addr`         |
| Primary Interface | `network`        | `ip route`                          |
| Routes            | `network`        | `ip route`                          |
| Containerized     | `virtualization` | Ohai's container cascade            |

A collector error does not stop the agent. A collector with nothing to read on
the host is not an error, and the agent publishes the facts that it collected.
When a built-in collector fails, the agent keeps the facts of the last
collection, in its cache and in the bucket. When a gohai extension fails, the
agent publishes the built-in facts without the fact of that extension.

## Related

- [Agent CLI Reference](../../usage/cli/client/agent/agent.mdx): see the facts
  of an agent
- [Command Execution](../command/command-execution.md): use `@fact.*` in
  commands
- [Network Management](../networking/network-management.md): use `@fact.*` in
  DNS queries
- [Add a gohai extension to osapi](../../operate/add-a-gohai-extension.md):
  build osapi with the fact of a gohai extension
- [Node Management](node-management.md): an overview of agent and node commands
- [Configuration](../../operate/plan.md#the-config-file): the facts interval and
  the KV settings

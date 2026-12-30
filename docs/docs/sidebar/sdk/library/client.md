---
sidebar_position: 1
---

# Client Library

The `osapi` package provides a typed Go client for the OSAPI REST API. Create a
client with `New()` and use domain-specific services to interact with the API.

## Quick Start

```go
import "github.com/osapi-io/osapi/pkg/sdk/client"

c := client.New("https://localhost:8080", "your-jwt-token")

resp, err := c.Hostname.Get(ctx, "_any")
```

## How the services are made

`internal/sdk/gen` writes the services and their types from the spec of the API,
in `just sdk-generate`. Each group of the API is a service, and each operation
is a method:

- The service has the words of the group's path, such as `NetworkDNS` for
  `/api/node/{hostname}/network/dns`.
- The method has the name of the method in the group's definition, such as
  `Get`. The CLI command has the same name.
- A type of an answer has the name of its schema, such as `NetworkDnsEntry`. A
  `{job_id, results}` answer is a `Collection` of its item.
- A method with a body takes the target, then one input struct, such as
  `NetworkDNSUpdateInput`: the keys of the path and the fields of the body.
- A method with no body takes the parameters of the path, then a struct of the
  parameters of the query that a request can leave out.
- Each answer outside 2xx is one of the error types of the SDK.

The methods that upload a file, `File.Upload` and `File.Update`, and
`File.GetChanged` are written by hand.

The same run writes a program for each service,
`examples/sdk/client/<service>.go`. It calls each method with the input of each
example of the method's definition, and prints the answer. `just examples-check`
compiles each program, so an example cannot go stale.

## Services

Each service has a page, which `internal/sdk/gen` writes from the same model:
its methods with their signatures, doc comments and permissions, the code of
each example of the method's definition, and its types. The services of a node
act on the hosts of a target. The services of the controller act on the
controller itself.

The pages are in a folder for each area, such as Networking or Fleet. The UI's
Behaviors page has the same areas, in the same order. Each behavior and each
endpoint group declares its area in Go, and `internal/area` gives the label and
the order of each area. The spec carries them, and the generator reads them from
the spec.

<!-- osapi:sdk-services -->

### Services

| Service                           | Description                       |
| --------------------------------- | --------------------------------- |
| [Service](../services/service.md) | The systemd services of the host. |

### Software

| Service                                          | Description                                     |
| ------------------------------------------------ | ----------------------------------------------- |
| [Install](../software/install.md)                | The install of osapi on a host.                 |
| [Package](../software/package.md)                | The packages installed on the host.             |
| [PackageUpdates](../software/package_updates.md) | The updates the package index has for the host. |

### Config

| Service                             | Description                                               |
| ----------------------------------- | --------------------------------------------------------- |
| [Directory](../config/directory.md) | Directories, with their owner, group and mode.            |
| [Hostname](../config/hostname.md)   | Get or set the hostname of target hosts.                  |
| [NTP](../config/ntp.md)             | The NTP servers of chrony, and its sync status.           |
| [NodeFile](../config/node_file.md)  | Files of the object store, deployed to the host.          |
| [Schedule](../config/schedule.md)   | The commands that osapi runs at the times of a calendar.  |
| [Sysctl](../config/sysctl.md)       | Kernel parameters, written to sysctl.d files and applied. |
| [Timezone](../config/timezone.md)   | The timezone of the host.                                 |

### Node

| Service                       | Description                                         |
| ----------------------------- | --------------------------------------------------- |
| [Load](../node/load.md)       | Get the load averages of target hosts.              |
| [OS](../node/os.md)           | Get the operating system of target hosts.           |
| [Pending](../node/pending.md) | The changes that wait for the controller's confirm. |
| [Power](../node/power.md)     | Reboot or shut down the host.                       |
| [Process](../node/process.md) | The processes of the host.                          |
| [Status](../node/status.md)   | The status summary of a node.                       |
| [Uptime](../node/uptime.md)   | Get the uptime of target hosts.                     |

### Logs

| Service                            | Description                                    |
| ---------------------------------- | ---------------------------------------------- |
| [Log](../logs/log.md)              | The entries of the systemd journal.            |
| [LogSource](../logs/log_source.md) | The sources that write to the systemd journal. |

### Networking

| Service                                            | Description                                        |
| -------------------------------------------------- | -------------------------------------------------- |
| [Connectivity](../networking/connectivity.md)      | Whether the host reaches an address, by ICMP ping. |
| [DNS](../networking/dns.md)                        | The DNS resolvers of each interface of the host.   |
| [Interface](../networking/interface.md)            | The network interfaces of the host.                |
| [InterfaceRoute](../networking/interface_route.md) | The routes of an interface.                        |

### Security

| Service                                      | Description                                       |
| -------------------------------------------- | ------------------------------------------------- |
| [Certificate](../security/certificate.md)    | The certificate authorities that the host trusts. |
| [Group](../security/group.md)                | The groups of the host.                           |
| [User](../security/user.md)                  | The users of the host.                            |
| [UserPassword](../security/user_password.md) | The password of a user.                           |
| [UserSSHKey](../security/user_ssh_key.md)    | The authorized SSH keys of a user.                |

### Containers

| Service                           | Description                        |
| --------------------------------- | ---------------------------------- |
| [Docker](../containers/docker.md) | The Docker containers of the host. |
| [Image](../containers/image.md)   | The Docker images of the host.     |

### Object Store

| Service                        | Description                              |
| ------------------------------ | ---------------------------------------- |
| [File](../objectstore/file.md) | Object Store file management operations. |

### Secrets

| Service                        | Description                                                                              |
| ------------------------------ | ---------------------------------------------------------------------------------------- |
| [Secret](../secrets/secret.md) | The vaults of the controller and the metadata of their keys. No operation gives a value. |

### Command

| Service                          | Description                    |
| -------------------------------- | ------------------------------ |
| [Command](../command/command.md) | Run a command on target hosts. |

### Hardware

| Service                         | Description                           |
| ------------------------------- | ------------------------------------- |
| [Disk](../hardware/disk.md)     | Get the disk usage of target hosts.   |
| [Memory](../hardware/memory.md) | Get the memory usage of target hosts. |

### Audit

| Service                    | Description                                   |
| -------------------------- | --------------------------------------------- |
| [Audit](../audit/audit.md) | Audit log endpoints for viewing API activity. |

### Fleet

| Service                              | Description                                                                                                                            |
| ------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------- |
| [Admission](../fleet/admission.md)   | Admit, reject and revoke the nodes that ask to join.                                                                                   |
| [Agent](../fleet/agent.md)           | Operations related to agent discovery and details.                                                                                     |
| [Build](../fleet/build.md)           | The build keys of the fleet, and the signature of each build that a build key signed.                                                  |
| [Catalog](../fleet/catalog.md)       | The behaviors, the permissions and the roles that the controller serves, for the UI.                                                   |
| [Cluster](../fleet/cluster.md)       | Read and write the Cluster spec, which the Cluster reconciler makes true on each host.                                                 |
| [Extension](../fleet/extension.md)   | The extensions of the fleet: each extension of each agent and of each controller, with its source and each version that the fleet has. |
| [Health](../fleet/health.md)         | Health check endpoints for liveness, readiness, and detailed status.                                                                   |
| [Job](../fleet/job.md)               | Operations related to the job queue.                                                                                                   |
| [Pki](../fleet/pki.md)               | The certificates of the fleet, and the rotation of the controller's key and of the NATS server's certificate.                          |
| [Reconciler](../fleet/reconciler.md) | Show the background loops of osapi, and pause, resume and run those of the controller.                                                 |
| [Telemetry](../fleet/telemetry.md)   | Telemetry through the controller, such as the spans of a trace.                                                                        |
| [Timeline](../fleet/timeline.md)     | What happened on the fleet, or to one thing, from the records that osapi already keeps.                                                |

<!-- /osapi:sdk-services -->

## Client Options

| Option                         | Description                                 |
| ------------------------------ | ------------------------------------------- |
| `WithLogger(logger)`           | Set custom `slog.Logger`                    |
| `WithHTTPTransport(transport)` | Set custom `http.RoundTripper`              |
| `WithTimeout(timeout)`         | Set the longest wait for one whole response |

`WithLogger` defaults to `slog.Default()`. `WithHTTPTransport` sets the base
transport for HTTP requests. A client with no `WithTimeout` has no limit, and
only the context of the call stops a call. Give the client a timeout, such as 10
minutes. This is more than the longest call of the API, a command that runs for
its limit of 300 seconds. Thus the timeout stops only a call to a controller
that does not answer. The CLI gives its client `controller.client.timeout`.

## Targeting

Most operations accept a `target` parameter:

| Target      | Behavior                                          |
| ----------- | ------------------------------------------------- |
| `_any`      | Send to one agent: the first that can run the job |
| `_all`      | Broadcast to every agent                          |
| `hostname`  | Send to a specific host                           |
| `key:value` | Send to agents matching a label                   |

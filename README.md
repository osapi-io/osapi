<p align="center">
  <picture>
    <source srcset="asset/logo-dark.svg" media="(prefers-color-scheme: dark)">
    <source srcset="asset/logo-light.svg" media="(prefers-color-scheme: light)">
    <img src="asset/logo-dark.svg" alt="osapi" width="236">
  </picture>
</p>

<p align="center">Typed, repeatable operations for Linux hosts.</p>

<p align="center">
  <a href="https://github.com/osapi-io/osapi/releases/latest"><img alt="release" src="https://img.shields.io/github/v/release/osapi-io/osapi?style=for-the-badge"></a>
  <a href="https://codecov.io/gh/osapi-io/osapi"><img alt="codecov" src="https://img.shields.io/codecov/c/github/osapi-io/osapi?token=NF0T86B1EP&style=for-the-badge"></a>
  <a href="LICENSE"><img alt="license" src="https://img.shields.io/badge/license-MIT-brightgreen.svg?style=for-the-badge"></a>
  <a href="https://github.com/osapi-io/osapi/actions/workflows/go.yml"><img alt="build" src="https://img.shields.io/github/actions/workflow/status/osapi-io/osapi/go.yml?style=for-the-badge"></a>
  <a href="https://github.com/osapi-io/osapi/pkgs/container/osapi"><img alt="docker" src="https://img.shields.io/badge/ghcr.io-osapi-blue?style=for-the-badge&logo=docker&logoColor=white"></a>
  <a href="https://osapi-io.github.io/osapi/#docker"><img alt="cosign" src="https://img.shields.io/badge/signed-cosign-blueviolet?style=for-the-badge&logo=sigstore&logoColor=white"></a>
  <a href="https://github.com/osapi-io/osapi/actions/workflows/docker-publish.yml"><img alt="sbom" src="https://img.shields.io/badge/SBOM-attached-green?style=for-the-badge"></a>
  <a href="https://github.com/goreleaser"><img alt="powered by" src="https://img.shields.io/badge/powered%20by-goreleaser-green.svg?style=for-the-badge"></a>
  <a href="https://conventionalcommits.org"><img alt="conventional commits" src="https://img.shields.io/badge/Conventional%20Commits-1.0.0-yellow.svg?style=for-the-badge"></a>
  <img alt="openapi initiative" src="https://img.shields.io/badge/openapiinitiative-%23000000.svg?style=for-the-badge&logo=openapiinitiative&logoColor=white">
  <img alt="Linux" src="https://img.shields.io/badge/Linux-FCC624?style=for-the-badge&logo=linux&logoColor=black">
  <img alt="gitHub commit activity" src="https://img.shields.io/github/commit-activity/m/osapi-io/osapi?style=for-the-badge">
  <a href="https://pkg.go.dev/github.com/osapi-io/osapi"><img alt="go reference" src="https://img.shields.io/badge/go-reference-00ADD8?style=for-the-badge&logo=go&logoColor=white"></a>
</p>

# A control plane for a Linux fleet

You declare the state of your hosts, and osapi keeps them there. A cluster file
names each host, its roles, its labels and its config. `osapi cluster apply`
installs osapi on the hosts, and reconcilers keep each host at the state of the
file.

Each change that a request makes to a host is a typed operation that osapi
checks, confines and audits. A local command that installs, maintains or removes
osapi itself, such as `osapi install` or `osapi cluster apply`, is the
exception. Its work runs as root, outside the root broker, on the host or over
SSH. A person, a script or an AI agent uses the same API. No model runs in
osapi, and the same input always does the same thing.

## ✨ Features

- 📋 The desired state is a file. `osapi cluster apply` installs osapi on each
  host of the cluster file, and writes the Cluster spec to the controller. A
  second run of the same file and build changes nothing.
- 🔄 Reconcilers keep it there. A reconciler compares the desired state with each
  host, and fixes each difference. `osapi client reconciler list` shows each
  reconciler, the process where it runs, and its last error.
- 🚦 A release reaches the fleet in batches. A `rollout` block changes the hosts
  in batches, such as a canary first, with an approval gate between them.
  `osapi install` runs the migrations of a release one time on each host.
- 🛠️ Each operation is typed. A behavior is one thing on a host, with a fixed
  input and output. osapi checks each request before it queues it. A write
  reports `changed: true` one time, then `changed: false`.
- 🌐 One host or the fleet. Target a hostname, any host, each host, or a label
  such as `group:web`. A request becomes a job, and the agent on each host runs
  it. A slow host does not stop the others.
- 🔐 The agent is confined. It runs as the `osapi` user with no capability, in
  its own SELinux domain or AppArmor profile. A root broker runs only what each
  behavior declares, for the behaviors that the admin enabled.
- 🔍 osapi audits each change that a request makes. An audit sink sends each
  entry of the audit log to syslog or OTLP. Each operation has OpenTelemetry
  spans. A secret never goes to a log or a trace.
- 🛡️ FIPS 140-3 and signed builds. Each release binary starts in FIPS 140-3
  mode. A host accepts an update only when it is a release whose attestation
  verifies, or a binary that the controller signed.
- 🔌 Extensible. Your own behaviors, endpoints, reconcilers, audit sinks, vaults,
  migrations and gohai collectors compile into one binary with `osapi xbuild`.
  `osapi extension create` writes the module of each one.
- 🤖 An AI agent learns osapi from the binary. `osapi help --json`,
  `osapi dsl behavior get` and `osapi sdk` describe each command, input, output
  and permission. `osapi skill install` gives the agent its skills. The
  controller also serves MCP at `/mcp`.
- 🖥️ One binary runs NATS, the controller and the agent, and is the CLI. The
  controller serves the API and the UI. The Go SDK calls the same API.

osapi manages the hostname, DNS, network interfaces and routes, NTP, the
timezone, packages, services, users, files, kernel parameters, schedules,
certificates, containers, processes, logs and power. [Core concepts][concepts]
tells how the parts fit together.

## 💬 What you can ask

Install the skills with `osapi skill install`, then ask your agent:

- _"Set vm.swappiness to 10 on each host in group:web, and tell me which hosts
  changed."_
- _"Which hosts have package updates?"_
- _"Apply the cluster file, and tell me each host that needs attention."_
- _"Which reconciler has an error, and what did it do last?"_
- _"Write an audit sink that sends each entry to our SIEM."_

The agent finds the command, runs it with `--json`, and reads the result of each
host. You can run the same commands from the CLI. In a checkout of osapi, ask
_"Add a behavior that manages the message of the day"_. The `build-a-behavior`
skill writes it.

## 🧭 Where osapi goes next

Today `osapi cluster apply` installs one controller and one NATS server. The
plan of [high availability][ha] comes next, in the order of its build
([osapi#2298][ha-issue]):

- Agent identity for each NATS auth type. osapi knows which agent wrote each
  record, and can remove each agent.
- A NATS that you run. `osapi cluster apply` joins the NATS server or cluster of
  an admin, from the `nats` block of the cluster file.
- Several controllers on a NATS cluster. Each controller answers the API and
  does a share of the reconcile work. The work continues after the loss of one
  controller or one NATS server.

osapi also plans these parts:

- Host pools that join with no SSH ([osapi#2518][pools-issue]). A pool of the
  cluster file selects hosts by label. A host joins at its first boot, and the
  reconcilers give it the spec of its pool.
- Workflows. A workflow is a file of named, ordered behavior calls across hosts.
  osapi checks the file before it runs. The [design][workflows] has the plan,
  and [osapi-orchestrator#151][orchestrator-151] decides where the runner lives.

The [design pages][specs] in osapi-io/specs have the plans.

## ⚖️ Alternatives

[Ansible], [Salt] and [Puppet] give desired state over SSH or with their own
agents. Container orchestrators manage containers, not the OS of the host.
[Cockpit] and [webmin] give a person a web console for one server. osapi is
different in these ways:

- No SSH for operations. `osapi cluster apply` uses SSH to install and update
  osapi on the hosts. Each operation is a job on NATS, and a slow host does not
  block the others.
- osapi checks each typed operation before it runs. The binary gives each input,
  output and permission as JSON, to a person or to an AI agent.
- The agent is confined. It has no root, and a root broker runs only what each
  behavior declares.
- Your own behaviors and reconcilers compile into the one binary, with
  `osapi xbuild`.

[Why osapi][why] has the full comparison, and when to use the others.

## 🚀 Getting started

The [docs][getting started] give these steps:

1. Start osapi.
2. Give your agent its skills with `osapi skill install`.
3. Ask for what you want.
4. Run the same operations from the CLI.

The docs also tell how to build a behavior, by hand or with an agent.

## 📚 Documentation

- [Getting Started]
- [Core concepts][concepts]
- [Working with an agent]
- [Behaviors]
- [API]
- [Usage]
- [SDK]

## 🧩 Sister projects

| Project              | Description                                                          |
| -------------------- | -------------------------------------------------------------------- |
| [gohai]              | A Go-based system fact collector inspired by Chef Ohai               |
| [nats-client]        | A Go package for connecting to and interacting with a NATS server    |
| [nats-server]        | A Go package for running an embedded NATS server                     |
| [osapi-justfiles]    | Shared justfiles this repository fetches its recipes from            |
| [osapi-lab]          | A fleet of real machines that runs a checkout of osapi               |
| [osapi-mcp]          | An MCP server with typed tools that drive the osapi lab, for agents  |
| [osapi-orchestrator] | A Go package for orchestrating operations across OSAPI-managed hosts |
| [specs]              | The design record for this repository, under `components/osapi/`     |

## 🤝 Contributing

Refer to the [Contributing](CONTRIBUTING.md) guide for the prerequisites, the
setup, the conventions and the PR workflow.

## 📄 License

The [MIT] License.

[ansible]: https://www.ansible.com/
[api]: https://osapi-io.github.io/osapi/category/api
[behaviors]: https://osapi-io.github.io/osapi/sidebar/reference/behaviors
[cockpit]: https://cockpit-project.org/
[concepts]: https://osapi-io.github.io/osapi/sidebar/concepts
[getting started]: https://osapi-io.github.io/osapi/
[gohai]: https://github.com/osapi-io/gohai
[ha]: https://github.com/osapi-io/specs/blob/main/components/osapi/high-availability.md
[ha-issue]: https://github.com/osapi-io/osapi/issues/2298
[mit]: LICENSE
[nats-client]: https://github.com/osapi-io/nats-client
[nats-server]: https://github.com/osapi-io/nats-server
[orchestrator-151]: https://github.com/osapi-io/osapi-orchestrator/issues/151
[osapi-justfiles]: https://github.com/osapi-io/osapi-justfiles
[osapi-lab]: https://github.com/osapi-io/osapi-lab
[osapi-mcp]: https://github.com/osapi-io/osapi-mcp
[osapi-orchestrator]: https://github.com/osapi-io/osapi-orchestrator
[pools-issue]: https://github.com/osapi-io/osapi/issues/2518
[puppet]: https://www.puppet.com/
[salt]: https://saltproject.io/
[sdk]: https://osapi-io.github.io/osapi/sidebar/sdk
[specs]: https://github.com/osapi-io/specs
[usage]: https://osapi-io.github.io/osapi/sidebar/usage
[webmin]: https://webmin.com/
[why]: https://osapi-io.github.io/osapi/#why-osapi
[workflows]: https://github.com/osapi-io/specs/blob/main/components/osapi/workflows.md
[working with an agent]: https://osapi-io.github.io/osapi/sidebar/agents

---
slug: /
sidebar_position: 1
title: Home
---

<div style={{textAlign: 'center', marginBottom: '2rem'}}>
  <img className="logo-light" src="img/logo-light.svg" alt="osapi" width="236" />
  <img className="logo-dark" src="img/logo-dark.svg" alt="osapi" width="236" />
</div>

# A control plane for a Linux fleet

You declare the state of your hosts, and osapi keeps them there. A cluster file
names each host, its roles, its labels and its config.
[`osapi cluster apply`](usage/cli/cluster/apply.md) installs osapi on the hosts,
and reconcilers keep each host at the state of the file.

Each change that a request makes to a host is a **behavior**: one typed
operation, defined one time, with a fixed input and output. osapi checks each
change before it puts the change on the queue. A second run changes nothing. The
agent runs confined, and the audit log records each change.

A local command that installs, maintains or removes osapi itself, such as
`osapi install` or `osapi cluster apply`, is the exception. Its work runs as
root, outside the root broker, on the host or over SSH.

Most behaviors run on each Linux family. Some run only on one family, such as
the netplan writes on Debian. The
[reference page](reference/behaviors/behaviors.mdx) of each behavior gives its
platforms.

A person, a script or an AI agent uses the same API. An AI agent uses osapi
through the skills that `osapi skill install` installs. The agent does not guess
commands. It asks osapi which behaviors exist, and what each one accepts.

[Core concepts](concepts.md) tells what each part is, and what comes next.

## Install

```bash
GOFIPS140=v1.26.0 go install github.com/osapi-io/osapi@latest
```

Or download a prebuilt binary from the [releases][] page. Each binary starts in
[FIPS 140-3 mode](operate/secure/fips.md#the-binary). `GOFIPS140` gives
`go install` the same build.

## Get started

### 1. Start osapi

On a Linux host with systemd, `osapi install` installs the queue, the controller
and an agent as services, and starts them. The agent joins the controller with a
join token of one use. `--url` is where a person reaches the controller: its API
and its UI. At the end, the install prints the URL of the UI and the command
that makes the first admin token:

```bash
sudo osapi install --url https://ops.example.com

sudo osapi controller token generate -f /etc/osapi/controller.yaml \
  --subject admin --roles admin
export OSAPI_CONTROLLER_CLIENT_SECURITY_BEARER_TOKEN=<token from above>
```

`sudo osapi install --url <url> --dry-run` shows each step that the install
would change, and changes nothing. `sudo osapi uninstall` removes each service.

`osapi config list` shows every setting and where its value came from, and
[Configuration](operate/plan.md#the-config-file) is the full reference.

### 2. Give your agent osapi

In the repository you work from:

```bash
osapi skill install                  # Claude Code, the default
osapi skill install --tool codex     # Codex
```

It installs four skills: `osapi`, which operates hosts, `osapi-operations`,
which runs osapi itself, `osapi-sdk`, which writes a Go program that uses osapi,
and `osapi-extension`, which writes an extension. Run it again after you upgrade
osapi. [Working with an agent](agents.md) tells what each skill does.

### 3. Ask for what you want

- _"Set vm.swappiness to 10 on every host in group:web and tell me which ones
  changed"_
- _"Which hosts have package updates waiting?"_
- _"Find every host under disk or memory pressure"_

The agent looks up the operation, runs it with `--json`, and reads every host's
result. Nothing logs in to a host, and the agent can only do what osapi has an
operation for.

### 4. Or run it yourself

The agent runs the same commands that you can run. Each operation is a
[behavior](reference/behaviors/behaviors.mdx): a typed definition. osapi
generates its API route, command, permission, docs and tests from the
definition. No model runs at run time. The same input always does the same
thing.

```bash
$ osapi client node sysctl get --key vm.swappiness --target _all

Results:
  HOSTNAME  STATUS  KEY            VALUE  MANAGED
  debian-1  ok      vm.swappiness  60     false
  ubuntu-1  ok      vm.swappiness  60     false
```

A write reports if it changed the host. When you run it again, it reports
`changed: false`. sysctl is the first behavior.

### 5. See what exists

```bash
osapi dsl behavior list                        # every behavior and its methods
osapi dsl behavior get --name sysctl           # routes, inputs, platforms, permissions
```

The agent reads the same thing as JSON before it runs anything, which is how it
knows what each field accepts.

### 6. Build a new behavior

Ask an agent in a checkout of osapi: _"Add a behavior that manages the message
of the day"_. Its `build-a-behavior` skill writes the behavior. It asks about
what it must decide, writes the definition and the provider, and runs the
checks. Or start a behavior yourself with `osapi dsl behavior create`. In both
cases, the result is one directory, and osapi generates its API, command, docs
and tests.
[Building a behavior with an agent](development/building-with-an-agent.md) gives
the prompts and what to expect.
[Your first behavior](development/your-first-behavior.md) builds one by hand.

### 7. Build on what is there

A behavior can use another behavior. sysctl requires `managedfile`, an internal
behavior that writes files and keeps a record of each file. Thus sysctl finds
drift without its own code for it. An internal behavior has no route or command
of its own. Only other behaviors call it, on the same host and in the same job.

### 8. Safe by default

Each method has a permission. Each request is in the audit log. A secret input
never goes to a log or a trace. The agent never runs as root. A root broker runs
only what each behavior declares, for the behaviors that the admin enabled.

### 9. One host or the fleet

`--target` takes a hostname, `_any`, `_all`, or a label such as `group:web`.
Every host answers for itself: `ok`, `failed`, or `skipped` where the behavior
does not run on its platform.

## Run a fleet

The steps above run osapi on one host. For more hosts, read
[Operate](operate/operate.mdx). It has the setup in order: NATS, its auth and
TLS, the controller, and how each host joins and starts at boot. Then it tells
how to see the fleet, change it, and find a problem.

## Explore the Docs

- [Core concepts](concepts.md): behaviors, chains, jobs, targets, skills, and
  what comes next
- [Behaviors](reference/behaviors/behaviors.mdx): every behavior, generated from
  its definition
- [Working with an agent](agents.md): `osapi skill install`, the skills, and the
  prompts
- [Features](features/features.mdx): what OSAPI can manage and how each feature
  works
- [Operate](operate/operate.mdx): set up NATS, the controller and the hosts, and
  run the fleet
- [Architecture](architecture/architecture.md): how the three processes (NATS,
  API server, agent) work together
- [API](/category/api): OpenAPI documentation for all endpoints
- [CLI](usage/usage.mdx): each command, with examples

## Alternatives

- [Ansible][], [Salt][] and [Puppet][] give desired state over SSH or with their
  own agents.
- Container orchestrators manage containers, not the OS of the host.
- [Cockpit][] and [webmin][] give a person a web console for one server.

### Why osapi

- **Desired state for the fleet.** A cluster file declares the hosts, their
  roles, their labels and the config of osapi. Reconcilers keep each host at
  that state. A `rollout` block changes the hosts in batches, with an approval
  gate between them.
- **No SSH for operations.** `osapi cluster apply` uses SSH to install and
  update osapi on the hosts. An agent on each host connects out to the message
  bus. A request becomes a job. A slow host does not block the others.
- **Typed and checked.** Each behavior has a fixed input and output. osapi
  checks each request before it queues it. Each answer is typed JSON, with a
  result for each host.
- **Safe to run again.** Each write reports `changed`. A second run reports
  `changed: false`. Each host reports `ok`, `failed` or `skipped`.
- **Confined.** The agent runs as the `osapi` user, with no capability, in its
  own SELinux domain or AppArmor profile. A root broker runs only what each
  behavior declares.
- **A record of each change.** osapi keeps each job, an audit log and
  OpenTelemetry traces. An audit sink sends each entry to syslog or OTLP. A
  secret input never goes to the log or a trace.
- **Extensible.** Your own behaviors, endpoints, reconcilers, audit sinks,
  vaults and migrations compile into one binary with `osapi xbuild`.
- **Built for an AI agent too.** The agent asks osapi which behaviors exist and
  what each one accepts. It does not read a web page or guess a module. In a
  checkout of osapi, the `build-a-behavior` skill writes a new behavior.
- **Each behavior is shared.** When a behavior merges, each osapi user gets it:
  in the API, the CLI and the docs. The agent finds it with
  `osapi dsl behavior get`.
- **One host or many, through one API.** A web console manages one server. osapi
  gives the same API, CLI, SDK and dashboard for one host or the fleet.

### When to use the others

osapi has fewer behaviors than Ansible has modules. If you need a module that
osapi does not have yet, use Ansible for that task, or build the behavior. Use a
container orchestrator to run containers across the hosts. Use Cockpit or webmin
when one person manages one server through a browser.

<!-- prettier-ignore-start -->
[Ansible]: https://www.ansible.com/
[Cockpit]: https://cockpit-project.org/
[Puppet]: https://www.puppet.com/
[Salt]: https://saltproject.io/
[webmin]: https://webmin.com/
[releases]: https://github.com/osapi-io/osapi/releases
<!-- prettier-ignore-end -->

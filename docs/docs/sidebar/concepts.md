---
sidebar_position: 2
title: Core concepts
---

# Core concepts

These are the parts of osapi. Each section tells what the part is and where to
read more. The last sections tell what is not built yet.

## Behavior

A behavior is one thing that osapi manages on a host, for example kernel
parameters. Somebody defines it one time, as typed Go. osapi makes these parts
from the definition:

- the API route
- the CLI command
- the permission
- the docs page
- the tests

The examples of a behavior are also its tests. Thus the docs page shows what
really runs.

```bash
osapi dsl behavior list                  # each behavior in this build
osapi dsl behavior get --name sysctl     # its methods, inputs, platforms and permissions
```

Refer to [Behaviors](reference/behaviors/behaviors.mdx).

## Method

A behavior has methods. A method is a read or a write:

- A **read** changes nothing.
- A **write** reports `changed: true` when it changed the host. When you run it
  again with the same input, it reports `changed: false`.

A method has a typed input and a typed output. The agent reads them with
`osapi dsl behavior get --json` before it makes a request.

## Chain

A behavior can require other behaviors. It calls them on the same host and in
the same job. The behaviors that it calls, and the behaviors that they call, are
its chain. A behavior that only other behaviors require is internal. It has no
route and no command.

For example, sysctl requires `managedfile`. `managedfile` writes files and keeps
a record of each file. Thus sysctl finds drift, and has no code of its own for
it.

## Job

osapi does not call a host. It puts a job on a queue. The agent on each target
host takes the job, runs it and writes the result. Thus a slow host does not
block the others. osapi keeps each job, and the audit log records each request.

Refer to [Job system](features/platform/job-system.md).

## Target

`--target` tells which hosts get a job:

| Target      | Means                     |
| ----------- | ------------------------- |
| a hostname  | that host                 |
| `_any`      | one host, any host        |
| `_all`      | each host                 |
| `group:web` | each host with that label |

Each host answers for itself: `ok`, `failed`, `skipped` or `not_found`. A host
gives `skipped` when the behavior does not run on its platform. A host gives
`not_found` when a read finds no item there. Neither is a failure.

## Controller and agent

The controller serves the API and puts jobs on the queue. An agent runs on each
host and does the work. `osapi install` installs the queue, the controller and
an agent on one Linux host, each as a service with its own user.

Each agent has an identity. The controller signs each job, and an agent signs
each answer. Refer to [Agent identity](architecture/agent-identity.md).

## Cluster file and Cluster spec

A cluster file names each host of the fleet, its roles, its labels and its
config. `osapi cluster apply` runs on your computer. It installs osapi on each
host over SSH, then writes the Cluster spec to the controller. The Cluster spec
is the desired state that the controller keeps. A second run of the same file
and build changes nothing.

```bash
osapi cluster validate --file osapi-cluster.yaml   # check the file
osapi cluster apply --file osapi-cluster.yaml      # install, write the spec, wait
osapi cluster status                               # each host of the spec, and its rollout
```

Refer to [`osapi cluster apply`](usage/cli/cluster/apply.md) for the keys of the
file, and to [Run the fleet](operate/fleet.md) for rollouts and upgrades.

## Reconciler

A reconciler is a loop that compares a desired state with the observed state,
and fixes each difference. The `cluster` reconciler makes each host of the
Cluster spec run the components, the version and the enabled list that the spec
gives it. It checks each host again each hour. Other reconcilers write the
heartbeat of each process. They also keep the keys of the agents, the key of the
controller and the certificate of the NATS server.

A reconciler runs in the controller, in each agent or in the NATS server. A
reconciler of the controller changes a host with a behavior job, through
`reconciler.Fix`. The `cluster` reconciler uses the behavior `install`.

```bash
osapi dsl reconciler list        # each reconciler in this build
osapi client reconciler list     # where each one runs, and its last error
```

Refer to [`osapi client reconciler list`](usage/cli/client/reconciler/list.md)
and [the Reconcilers page](architecture/ui.md#reconcilers-reconcilers) of the
UI. [Building a reconciler](development/reconcilers.md) tells how to write one.

## Skill

A skill tells an agent how to use osapi. `osapi skill install` installs four
skills:

- `osapi`, which reads and changes hosts
- `osapi-operations`, which runs osapi itself
- `osapi-sdk`, which writes a Go program that uses osapi
- `osapi-extension`, which writes an extension and builds osapi with it

The skills give the command of each common task. For each other task, they tell
the agent to ask the binary what exists. They do not keep a copy of the docs.
Refer to [Working with an agent](agents.md).

## Least privilege

The agent never runs as root. It runs as the `osapi` user, with no capability,
in its own SELinux domain or AppArmor profile. Each behavior declares the calls
and the steps that need root. A root broker on the host runs them, and only for
the behaviors that an admin enabled there. The agent cannot change that list on
its own.

A local command that installs, maintains or removes osapi itself, such as
`osapi install` or `osapi cluster apply`, is the exception. Its work runs as
root, outside the root broker, on the host or over SSH. Refer to
[Least privilege](operate/secure/least-privilege.md).

## Not built yet: workflows

A workflow is a named, ordered set of behavior calls across hosts, in a file.
osapi checks the file before it runs: each step names a real method, and each
input passes the checks of that method. A step can run only where an earlier
step changed something. A second run of the same file reports `changed: false`.

For example: set a kernel parameter on the web hosts, then restart the service
that reads it, but only on the hosts where the parameter changed.

Refer to
[the workflows design](https://github.com/osapi-io/specs/blob/main/components/osapi/workflows.md).
[osapi-orchestrator#151](https://github.com/osapi-io/osapi-orchestrator/issues/151)
decides where the runner lives.

## Not built yet: behaviors on one system

Now each behavior runs on a managed host. A behavior can also run on one system,
for example the controller. Such a behavior can call a remote API, for example
the AWS SDK. A workflow can then use its output: get the instances from AWS,
then configure each one.

## Not built yet: scheduled workflows

A workflow file can declare a schedule, for example a cron expression. osapi
then runs the workflow at those times.

## Not built yet: several controllers

Today `osapi cluster apply` installs one controller and one NATS server. The
plan of high availability adds a NATS that you run, then several controllers on
a NATS cluster. Each controller then answers the API and does a share of the
reconcile work. Refer to
[the high availability design](https://github.com/osapi-io/specs/blob/main/components/osapi/high-availability.md)
and [osapi#2298](https://github.com/osapi-io/osapi/issues/2298).

## Not built yet: host pools

A pool of the cluster file selects hosts by label. A host of a pool joins at its
first boot with no SSH, and the reconcilers give it the spec of its pool. Refer
to [osapi#2518](https://github.com/osapi-io/osapi/issues/2518).

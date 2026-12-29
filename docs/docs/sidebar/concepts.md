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

The agent never runs as root. Each behavior declares the calls and the steps
that need root. A root broker on the host runs them, and only for the behaviors
that an admin enabled there. The agent cannot change that list.

Parts of this are built. Command exec and docker exec run as root, through the
broker, only on a host whose enabled list names `command`. The other parts are
in
[the plan](https://github.com/osapi-io/specs/blob/main/components/osapi/least-privilege.md).

## Not built yet: workflows

A workflow is a named, ordered set of behavior calls across hosts, in a file.
osapi checks the file before it runs: each step names a real method, and each
input passes the checks of that method. A step can run only where an earlier
step changed something. A second run of the same file reports `changed: false`.

For example: set a kernel parameter on the web hosts, then restart the service
that reads it, but only on the hosts where the parameter changed.

Refer to
[the workflows design](https://github.com/osapi-io/specs/blob/main/components/osapi/workflows.md).

## Not built yet: behaviors on one system

Now each behavior runs on a managed host. A behavior can also run on one system,
for example the controller. Such a behavior can call a remote API, for example
the AWS SDK. A workflow can then use its output: get the instances from AWS,
then configure each one.

## Not built yet: scheduled workflows

A workflow file can declare a schedule, for example a cron expression. osapi
then runs the workflow at those times.

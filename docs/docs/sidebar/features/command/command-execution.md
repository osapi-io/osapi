# Command execution

osapi can run any command on managed hosts. The
[command behavior](../../reference/behaviors/command/command/command.md)
supplies the command execution operations. Command execution goes through the
[job system](../platform/job-system.md). Thus the API server does not run
commands. The agents run them.

## What it does

| Operation | Description                                            |
| --------- | ------------------------------------------------------ |
| Exec      | Run a command directly without a shell interpreter     |
| Shell     | Run a command through `/bin/sh -c` with shell features |

**Exec** runs the command binary directly, with an argument list. No shell reads
the command. Thus characters like `|`, `>` and `*` go to the command as they
are. This is the safer option for automation.

**Shell** gives the command string to `/bin/sh -c`. Then you can use pipes,
redirects, variable expansion and other shell features. Use it to find problems
quickly, or when you need shell syntax.

The two operations take a working directory and a timeout (30 seconds by
default, 300 seconds at most). The results have stdout, stderr, the exit code
and the duration. A command that exits with a code that is not zero is a result,
not an error. The API refuses a command that starts with `-`.

## How it works

Command execution uses the same request flow as all osapi operations:

1. The CLI or an API client sends a request to the API server.
1. The API server makes a job and publishes it to NATS.
1. An agent receives the job, executes the command, and writes the result back
   to NATS KV.
1. The API server collects the result and returns it to the client.

You can target one host, broadcast to all hosts with `_all`, or target a label.
Refer to [CLI Reference](../../usage/cli/client/node/command/command.mdx) for
usage and examples, or the
[API Reference](/gen/api/command-api-command-operations) for the REST endpoints.

## Fact references

Command arguments and the command line of a shell accept `@fact.*` references to
a scalar key, a fact of one value. The API refuses a list or an object, such as
`@fact.interfaces`. The agent that runs the command changes each reference to
its live system value. This is useful with broadcast targets, where each agent
puts in its own values:

```bash
$ osapi client node command exec \
    --command ip --args "addr,show,dev,@fact.interface.primary" \
    --target _all
```

Refer to [System Facts](../node/system-facts.md) for the full list of available
references.

## Use cases

- **Find problems quickly.** Check a process table, examine a log file, or
  verify a configuration on a remote host without SSH.
- **Fill a gap in automation.** Run a command that has no osapi endpoint yet.
- **Checks on all of the fleet.** Broadcast a command to all hosts to verify a
  package version, check the disk space, or make sure that a service runs.

## Security model

**Command execution is off by default.** A command runs only on a host where an
admin enabled the `command` behavior of the root broker. The agent reads the
enabled list at each job, so an enable has an effect at the next job. The root
broker reads the list again. Thus a job that gets to the agent without the API
is refused too.

A command runs as root, in a transient unit of the root broker, never as the
user of the agent. The unit keeps each capability, and turns off each setting of
the sandbox that a behavior can turn off. Turn it on only on hosts where a root
command is acceptable. A command in its unit:

- sees its own `/tmp`, not the `/tmp` of the host
- cannot write a cgroup, and cannot open a packet socket, so `tcpdump` fails
- runs in `/` when you give no directory
- has `HOME=/tmp` and the `PATH` that systemd gives a service, not the
  environment of the agent
- runs for at most 300 seconds
- ends with each process that it starts, also a process in the background. To
  keep a process, start it in a unit of its own, such as with `systemd-run`

The audit entry of the request keeps only the length and the SHA-256 of the
command line of `shell`, and of the JSON of the arguments of `exec`, such as
`["-la","/tmp"]`. The arguments have one SHA-256 for all of them. The answers of
`osapi client job get` and `job list`, and the journal entry of the root broker,
do the same. To prove which command ran, compare its SHA-256 with the hash in a
record.

The API refuses a request with 400 when the JSON of the arguments of `exec`, or
of the command line of `shell`, is over 55 KiB. It also refuses a program or a
directory whose JSON is over 4 KiB. Each `<`, `>` and `&` is 6 bytes of JSON.

Command execution has two permissions. Thus a role can run commands without
shell access:

- `command:execute` guards the `exec` endpoint (no shell interpretation).
- `command:shell` guards the `shell` endpoint (`/bin/sh -c`, with pipes,
  redirects, and expansion).

Only the built-in `admin` role includes either permission by default. No other
built-in role does. `exec` is an admin-only action. `shell` has the `shell`
verb, and only the admin role gets a permission with that verb.

> **Upgrade note.** A custom role or token that has only `command:execute`
> cannot use the `shell` endpoint now. It also needs `command:shell`. Add
> `command:shell` to each custom role or token that must keep shell access.

To grant command execution to a custom role:

```yaml
controller:
  api:
    security:
      roles:
        ops:
          permissions:
            - command:execute
            - command:shell
            - status:read
            - health:read
```

Or grant it directly on a token:

```bash
osapi controller token generate -r read -u user@example.com \
  -p command:execute -p command:shell
```

## Configuration

Turn command execution on, as root, on each host that must run commands:

```bash
sudo osapi agent privileged enable --name command
```

`osapi install --agent --privileged command` does the same at the install. When
the enabled list does not name `command`, each `exec` and `shell` job fails with
an error that names `osapi agent privileged enable --name command`. Refer to
[Configuration](../../operate/plan.md#the-config-file) for NATS, agent and
authentication settings.

## Permissions

The [command](../../reference/behaviors/command/command/command.md) reference
page gives the permission of each method.

## Related

- [CLI Reference](../../usage/cli/client/node/command/command.mdx): command
  execution commands (exec, shell)
- [System Facts](../node/system-facts.md): available `@fact.*` references
- [API Reference](/gen/api/command-api-command-operations): REST API
  documentation
- [Job System](../platform/job-system.md): how async job processing works
- [Authentication & RBAC](../../operate/secure/authentication.md): permissions
  and roles
- [Architecture](../../architecture/architecture.md): system design overview

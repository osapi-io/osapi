---
name: osapi
description: >-
  Operate Linux hosts through osapi: read and change kernel parameters,
  packages, services, users, files, DNS, NTP and the rest on one host, a group,
  or the whole fleet. Use when asked to inspect or configure a host osapi
  manages, to run an osapi command, or to find out what osapi can do. Do not use
  to change the code of osapi.
---

# osapi

osapi manages Linux hosts through typed operations. Each change is a job a
host's agent runs, checked against a schema before it is queued, safe to run
twice, and recorded. Work through the `osapi` CLI, never by logging in to a
host.

## Common tasks

For a task in this table, run its command with the host and the values of the
request. Do not run `dsl behavior list`, `dsl behavior get` or `help` before it.
The binary that wrote this skill has these flags.

| Task                      | Command                                                                                 |
| ------------------------- | --------------------------------------------------------------------------------------- |
| Read a kernel parameter   | `osapi client node sysctl get --target web-01 --key vm.swappiness --json`               |
| Change a kernel parameter | `osapi client node sysctl update --target web-01 --key vm.swappiness --value 10 --json` |
| Read a service            | `osapi client node service get --target web-01 --name nginx --json`                     |
| Restart a service         | `osapi client node service restart --target web-01 --name nginx --json`                 |
| Read a package            | `osapi client node package get --target web-01 --name curl --json`                      |
| Read the status of a host | `osapi client node status get --target web-01 --json`                                   |

Before an update or a delete, read the item first (rule 3). For each other task,
ask the binary first (rule 1).

## Rules

1. **Ask the binary, not memory, for a task that is not in the table.** Before
   running a command, run `osapi help <command...> --json` for its exact flags.
   Before building a request, run
   `osapi dsl behavior method get --name <behavior> --method <method> --json`
   for its input and output schema. For an operation on osapi itself, such as
   the agents or the jobs, run `osapi dsl endpoint get --name <group> --json`.
   Flags and fields change between releases.
2. **Always pass `--json`.** Output is the API's response body. On failure,
   stderr is one document, `{"error", "reason"}`. Match on `reason`, never on
   the message. Exit 2 means that the call was incorrect. Fix the call. Do not
   try it again unchanged.
3. **Read before you change.** Before an update or a delete, run the matching
   `get` or `list` on the same target. Make sure that the host is in the state
   that you expect.
4. **Check every host's result.** A command against many hosts returns one
   result per host, each with its own `status`: `ok`, `failed`, `skipped`,
   `not_found`, `timeout` or `pending`. A `skipped` host does not support the
   operation. A `not_found` host is a read that found no item: the host does not
   have it. Neither is an error, and neither is a success.
5. **Give a secret as a reference.** A secret field, such as a password or the
   `--env` of a container, takes `secret://<vault>/<key>`. Put the value in a
   vault first, from standard input:
   `osapi client secret create --vault default --key registry-token --value - < token.txt`.
   `osapi client secret update` changes a key that exists. Then give
   `secret://default/registry-token`.
   `osapi client secret list --vault default --json` gives the keys. Never put a
   value in a flag, a plan or a file: the shell history and the disk keep it.
6. **Call a tool when the client has the tools of osapi.** When the client is
   connected to the `/mcp` of the controller, call the tool of the operation,
   such as `PostNodeSysctl`, in place of the command. The tool has the input
   schema, and its result is the body of the API response. The other rules stay:
   read before a write, check the `status` of each host, and give a secret as a
   reference. The `osapi-operations` skill tells how to connect a client, in
   `references/mcp.md`.

## Route

| Need                                                        | Read                                                                                             |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| What osapi can do, and the shape of a request               | [references/behaviors.md](references/behaviors.md)                                               |
| The agents, the jobs, the audit log: osapi's own operations | [references/endpoints.md](references/endpoints.md)                                               |
| Choosing hosts: one, any, all, or a label                   | [references/targets.md](references/targets.md)                                                   |
| A command failed                                            | [references/errors.md](references/errors.md)                                                     |
| What a host's facts are read with: gohai's collectors       | `osapi agent collector list --json`, then `get --name <c>`                                       |
| A fact that no collector has: a build with an extension     | `osapi xbuild --with <module> --json`, then the `osapi-operations` skill, `references/binary.md` |
| The extensions of this binary                               | `osapi extension list --json`, then the `osapi-operations` skill, `references/binary.md`         |
| The extensions of the fleet, one to stop, or one to approve | `osapi client extension list --json`, then the `osapi-operations` skill, `references/fleet.md`   |
| A new extension: a behavior, a route or a reconciler        | the `osapi-extension` skill, and `osapi extension spec get --json`                               |
| Calling osapi from a Go program, not the CLI                | the `osapi-sdk` skill, and `osapi sdk spec get --json`                                           |
| The flags, the examples and the JSON of a command           | [references/pages.md](references/pages.md)                                                       |

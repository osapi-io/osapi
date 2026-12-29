---
sidebar_position: 2.1
---

# Working with an agent

An AI coding agent can operate osapi. The agent never logs in to a host. It runs
the osapi CLI. The CLI changes each request into a typed operation, and the
controller checks it before a host sees it.

## Set it up

1. Run osapi and make a token, as [Get started](intro.md#get-started) shows.
2. In the repository the agent works in, run
   [`osapi skill install`](usage/cli/skill/install.md). It installs the skills,
   and writes the osapi section of `AGENTS.md`, which names them.
3. Start the agent in that repository, with the token in its environment as
   `OSAPI_API_CLIENT_SECURITY_BEARER_TOKEN`.

| Skill              | The agent uses it to                                                                                 |
| ------------------ | ---------------------------------------------------------------------------------------------------- |
| `osapi`            | Read and change hosts: kernel parameters, packages, services, users, files, DNS, NTP and the rest    |
| `osapi-operations` | Run osapi itself: start it, check its configuration, make and check tokens, find why it is unhealthy |
| `osapi-sdk`        | Write a Go program that calls osapi through its SDK, from the catalog of the binary                  |
| `osapi-extension`  | Write an extension in a module outside osapi, build osapi with it, and put the build on the hosts    |

`--tool` selects the agent tool. Repeat it for more than one tool:

| `--tool`           | Skills go to            | Instructions file                      |
| ------------------ | ----------------------- | -------------------------------------- |
| `claude` (default) | `.claude/skills/osapi/` | `AGENTS.md`, which `CLAUDE.md` imports |
| `codex`            | `.agents/skills/osapi/` | `AGENTS.md`                            |

For claude, `osapi skill install` writes a section in `CLAUDE.md` with the line
`@AGENTS.md`, unless `CLAUDE.md` already has that line.

Run `osapi skill install` again after you upgrade osapi, so that the skills
agree with the binary. With `--check`, it changes no file. It lists each file
that is not current, and exits 1 when there is one. Run it in CI after each
upgrade of osapi.

## Connect an MCP client

The controller serves the Model Context Protocol (MCP) at `/mcp`, on the
listener and with the TLS of the API. Each method of a behavior is one tool,
named by its operation ID, such as `PostNodeSysctl`. The client gets the input
schema of each tool, so the agent does not compose a command. A call of a tool
is one API request. It has the token, the permission, the target scope and the
[audit](usage/cli/client/audit/audit.mdx) entry of that request.

Give the client the URL and the token. The `.mcp.json` of Claude Code reads the
token from the environment, so no file holds it:

```json
{
  "mcpServers": {
    "osapi": {
      "type": "http",
      "url": "https://<controller>:8080/mcp",
      "headers": {
        "Authorization": "Bearer ${OSAPI_API_CLIENT_SECURITY_BEARER_TOKEN}"
      }
    }
  }
}
```

The list of tools has only the tools whose permission the token has. Give the
token the role of the work:

| Work                          | `osapi controller token generate` flags               |
| ----------------------------- | ----------------------------------------------------- |
| Look at hosts, change nothing | `-r read`                                             |
| Change hosts                  | `-r automation`                                       |
| One area, on some hosts       | `-r read -p sysctl:read -p sysctl:write -t group:web` |

A field that holds a secret takes only a reference, `secret://<vault>/<key>`.
The server refuses a value, because the arguments of a call stay in the
transcript of the client. Put the value in a vault first, with
`osapi client secret create --vault <vault> --key <key> --value -`.

The agents, the jobs and the audit log are resources, so the agent can follow a
change. A read of a resource is the `GET` of its route, with its permission. A
call that makes a job links to its resource, `osapi://job/<id>`:

| URI                                                                | Route                       | Permission   |
| ------------------------------------------------------------------ | --------------------------- | ------------ |
| `osapi://agent`                                                    | `GET /api/agent`            | `agent:read` |
| `osapi://agent/{hostname}`                                         | `GET /api/agent/{hostname}` | `agent:read` |
| `osapi://job{?status,limit,offset}`                                | `GET /api/job`              | `job:read`   |
| `osapi://job/{id}`                                                 | `GET /api/job/{id}`         | `job:read`   |
| `osapi://audit{?limit,offset,writes,user,operation,status,target}` | `GET /api/audit`            | `audit:read` |
| `osapi://audit/{id}`                                               | `GET /api/audit/{id}`       | `audit:read` |

A request with no token, or with a token that is not valid, gets 401. A `GET` of
`/mcp` gets 405: the server keeps no session.

## What to ask

Ask for the outcome, not the commands:

- _"Set vm.swappiness to 10 on every host in group:web and tell me which ones
  changed."_
- _"Which hosts have package updates waiting?"_
- _"Point eth0 on web-01 at 1.1.1.1 for DNS and show me before and after."_
- _"Find every host under disk or memory pressure."_
- _"Why does the agent on db-02 not get jobs?"_

## How the agent knows what to run

It does not guess. For a common task, such as a read of a kernel parameter, the
skill gives the command with the flags of the build, and the agent runs it. For
each other task, it reads the contract of the operation from the binary first:

```bash
osapi dsl behavior list --json                                      # every behavior and its methods
osapi dsl behavior method get --name sysctl --method update --json  # one method's input and output schema
osapi help --json                                               # every command, flag and error shape
```

Then it runs the command with `--json` and reads the result of each host. The
result is `ok`, with `changed` to tell if the host changed. It is `failed`, with
the error. Or it is `skipped`, where the operation does not run on that
platform. A write that runs again reports `changed: false`. Thus the agent can
tell a change from no change.

## What it can do is what the token allows

The agent can do exactly what its token's roles and permissions allow, and the
controller checks every request. Give it the least it needs:

```bash
osapi controller token generate -r read -u agent@example.com                        # look, never change
osapi controller token generate -p sysctl:read -p sysctl:write -u agent@example.com # one area only
```

`command:execute` and `command:shell` let a token run commands it supplies,
through the `command` domain. Leave them out of an agent's token to keep it to
typed operations. Every request, the agent's included, is in the
[audit log](usage/cli/client/audit/audit.mdx).

## What it will not do

There is no shell behind the skills. When osapi has no operation for something,
the agent says so rather than working around it. Adding one is a behavior to
build:
[Building a behavior with an agent](development/building-with-an-agent.md).

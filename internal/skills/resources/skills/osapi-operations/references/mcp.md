# MCP

The controller serves the Model Context Protocol at `/mcp`, on the listener and
with the TLS of the API. No other process, port or setting serves it. Each
method of a behavior is one tool, named by its operation ID, such as
`PostNodeSysctl`. A call of a tool is one API request, with the token, the
permission, the target scope and the audit entry of that request.

Connect a client with the URL and a token. The `.mcp.json` of Claude Code reads
the token from the environment, so no file holds it:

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

Make the token with the role of the work, as `references/tokens.md` tells.
`tools/list` gives only the tools whose permission the token has:

```sh
osapi controller token generate --roles read --subject agent@example.com --json
osapi controller token generate --roles read --subject agent@example.com \
  --permissions sysctl:read --permissions sysctl:write --targets group:web --json
```

- A request with no token, or with a token that is not valid, gets 401 with the
  error body of the API. A `GET` or a `DELETE` of `/mcp` gets 405: the server
  keeps no session, and a restart of the controller does not stop a client.
- The input of a tool has each path parameter, each query parameter and each
  field of the body in one object. `hostname` is the target: a host, `_any`,
  `_all` or a label.
- The result is the body of the API response, as JSON text. A status of 400 or
  more is a result with `isError`, and its body has the `reason`. A result with
  a `job_id` has a link to `osapi://job/<job_id>`.
- The server refuses a call of a tool that the token does not have. It also
  refuses arguments that are not an object, and a value in a secret field. A
  secret field takes only a reference, `secret://<vault>/<key>`. A refused call
  writes no audit entry. The controller logs it with the tool and the subject.
- The agents, the jobs and the audit log are resources: `osapi://agent`,
  `osapi://agent/{hostname}`, `osapi://job{?status,limit,offset}`,
  `osapi://job/{id}`,
  `osapi://audit{?limit,offset,writes,user,operation,status,target}` and
  `osapi://audit/{id}`. A read is the `GET` of the route under `/api`, with its
  permission: `agent:read`, `job:read` or `audit:read`, which only `admin` and
  `auditor` have. The lists give only the resources of the permissions of the
  token. A read of an item that the route does not find is "Resource not found".
  The span of a read is `resources/read`, with `mcp.resource.uri`.
- Each call that changes something has one audit entry, from its API request.
  `osapi client audit list` shows it as the same request from the CLI. A read
  writes no entry: its span records it. The span of a call, `tools/call <tool>`,
  is the parent of the span of its API request.

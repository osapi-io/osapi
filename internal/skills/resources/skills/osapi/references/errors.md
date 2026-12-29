# Errors

Under `--json`, a failure writes one document to stderr:

```json
{"error": "insufficient permissions", "reason": "forbidden", "status": 403}
```

| `reason`               | What to do                                                                                                 |
| ---------------------- | ---------------------------------------------------------------------------------------------------------- |
| `usage_error` (exit 2) | the command, a flag or a required flag is wrong; run `osapi help <command> --json`                         |
| `invalid_request`      | an input breaks its schema; run `osapi dsl behavior method get --name <behavior> --method <method> --json` |
| `unauthorized`         | the token is missing or invalid                                                                            |
| `forbidden`            | the token lacks the method's `permission`                                                                  |
| `not_found`            | the resource or host does not exist                                                                        |
| `conflict`             | a state refuses it, such as an extension that a person disabled: the error says who, when and why          |
| `server_error`         | the controller failed; try again                                                                           |
| `fatal`                | the CLI could not start, usually its config file; `details` says which                                     |

A host that failed inside a successful command is not here: it is a result row
with `status: failed` and its own `error`. A row of `command exec`,
`command shell` or `docker exec` with
`command execution is not enabled on this host` is a host whose enabled list
does not name `command`. An admin fixes it on the host, as root:
`sudo osapi agent privileged enable --name command`.

# Management dashboard

osapi has an embedded React management dashboard. The controller binary serves
it. You need no different web server, container image or static file host. When
you deploy the `osapi` binary, the UI is ready.

## Overview

The dashboard provides a visual interface for fleet management:

- **Dashboard**: whether something is wrong, and where. **Needs you** has the
  counts that wait for a person: Pending admission, Failed jobs and Dead
  letters. **Health** has one row for each part of the system, and **Needs
  attention** has one line for each problem. Then come the Controller and NATS
  cards and a card for each agent. A role sees only the data that it can read.
  **Show details** shows the storage and the full versions.
- **Agents** (`/agents`): the agents as a table or as cards. The page of an
  agent has the tabs Overview, Timeline, Conditions and Raw, and Drain or
  Undrain. Drain asks you to confirm. Undrain does not ask, because it undoes a
  drain.
- **Admission**: the hosts that ask to join. The page of a machine has Admit,
  Reject, Revoke and Delete.
- **Jobs**: the job queue and the dead letters. The page of a job has Retry and
  Delete.
- **Plans**: steps that run in order. Each step is a method of a behavior with
  its target and its input. A plan exports as YAML.
- **Reconcilers**: the background loops, with Run, Pause and Resume on the page
  of each loop
- **Behaviors**: what osapi manages on a host, by area. The page of each
  behavior shows its methods, their permissions, platforms and chains, and their
  examples.
- **Security**: the audit log, the roles, Crypto (FIPS 140-3 mode of each
  process) and the secrets
- **Diagnostics**: the traces

The side bar has the pages in these groups. The page of each thing has a
**Timeline** tab: the events of that thing, newest first.

`:` or the Search button opens the command palette. It finds each page that your
role can open, each host and each behavior.

## Enabling the UI

The dashboard is enabled by default. To disable it, set:

```yaml
controller:
  ui:
    enabled: false
```

When disabled, the controller serves only the REST API.

## Authentication

The UI uses the same JWT-based authentication as the CLI and API. Generate a
token with `osapi controller token generate` and paste it on the sign-in page.
The token's `roles` claim determines what the user can see and do. The UI shows
and hides each control by the permissions of the token's roles.
[Roles and permissions](../../operate/secure/authentication.md#roles-and-permissions)
lists the built-in roles.

## Architecture

The controller serves the dashboard at `/`. For a path that it does not know, it
sends `index.html`, so that the UI can route the page. Thus each API endpoint
starts with `/api/`, to keep the two apart.

Refer to [UI Architecture](../../architecture/ui.md) for the configuration, the
roles and what each page shows. The
[specifications repository](https://github.com/osapi-io/specs/blob/main/components/osapi/ui.md)
tells how the UI is embedded, structured and generated.

## Development

Refer to [UI Development](../../development/ui-development.md) for the index of
the rules a contributor works under, and where the commands live.

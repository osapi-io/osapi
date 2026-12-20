---
sidebar_position: 9
---

# UI architecture

osapi has an embedded management dashboard. It is a React single-page
application. The same host and port as the REST API serve it. It shows the fleet
health, the agents and the jobs. It shows the behaviors that osapi manages, and
it runs plans: steps that are methods of those behaviors. You do not need to
deploy a different frontend.

This page tells what an operator controls: the setting that disables the UI, the
roles that control what it shows, and the pages. The
[specifications repository](https://github.com/osapi-io/specs/blob/main/components/osapi/ui.md)
tells how the UI is built, embedded, structured and generated.

## Configuration

To disable the UI, set `controller.ui.enabled: false` in `osapi.yaml`. Then the
controller does not register the SPA handler, and it serves only the REST API.

```yaml
controller:
  ui:
    enabled: true # default: true
```

The UI uses the same host and port as the REST API (`controller.api.port`). Thus
you need no more network configuration.

## Authentication and authorization

The UI uses the same JWT authentication as the rest of osapi.
`osapi controller token generate` makes the tokens. A token has a `roles` claim
with a list of role names, such as `admin`, `operator` or `read`.

### RBAC model

The UI shows and hides each control by the permissions of the token's roles.
[Roles and permissions](../operate/secure/authentication.md#roles-and-permissions)
lists the built-in roles and the rule that gives each role its permissions.

The Traces page in the Admin menu shows the span tree of a trace by its ID. It
needs `trace:read`.

A permission has the form `resource:verb`, as in the Go model of osapi, for
example `agent:read`, `file:write`, `command:execute` and `docker:execute`.
After sign-in, the UI loads the catalog once from `GET /api/catalog`
(`osapi client catalog get`), through the generated client, and shows a spinner
until it has it. The catalog has the behaviors with the permission of each
method, the permissions, the built-in roles with the permissions of each, the
permission of each operation, the tones of the statuses and the counts, and the
host families. The controller builds it from its registries, so no file of the
UI holds a copy. Each built-in role has `catalog:read`. A custom role needs it
to use the UI. The UI shows a method that your role cannot run as faint, with a
lock icon, and you cannot add it to a plan. The controller makes the same check
on each request.

A page and its link in the Admin menu check the operation that the page calls,
with `canCall` of `useAuth`, such as `canCall("GetAdmissions")`. The permission
comes from the operations of the catalog. The type of the operation ID is the
`OperationID` enum of the spec, so a name that the API does not have fails the
type check. Thus the link and the page cannot disagree. Do not type a permission
into a page: `lib/can-call.test.ts` fails on `can("...")`. Roles calls no API,
so each role sees it.

## Pages

The routes are in `ui/src/App.tsx`. The navbar has Dashboard, Behaviors and
Plans. The Admin menu has Audit Log, Admission, Jobs, Secrets, Reconcilers,
Roles and Traces. A page that needs a permission that the session does not have
shows that the permission is missing.

### Dashboard (`/`)

An overview of the fleet health:

- cards with summary numbers. The card Failed jobs counts only the failed jobs.
  Its detail counts the `not_found` jobs apart, because a read that found no
  item is an answer, and that count links to `/admin/jobs?status=not_found`.
- the health of the controller and the NATS server, with hostnames and resource
  use. The controller card and each agent card have a NATS line: the name and
  the address of the NATS server that the process is on. Its tooltip has the
  configured URLs, the ID of the server, the other servers that it announced and
  the time of the last reconnect. The controller card has one row for all the
  reconcilers. When one has an error or is paused, the row names it, in red or
  in amber, and links to the Reconcilers page.
- the counts of JetStream streams and consumers
- the use of the KV stores and the object store
- agent cards with the status, conditions and labels, and drain and undrain
  actions

### Behaviors (`/behaviors`)

The catalog of what osapi manages on a host, by area:

- a section for each area, such as Networking or Security, in the order of the
  SDK and the docs site
- a row for each behavior: its title, its name, what it manages, the behaviors
  that it calls, and a mark for each method: `R` for a read, `W` for a write and
  `A` for an action
- a faint mark for a method that your role cannot run, and a lock on a behavior
  whose methods your role cannot run
- a filter, which takes the name of a behavior or a method, such as `dns update`
- the internal behaviors last. Only other behaviors call them, so a plan cannot
  run them.

### A behavior (`/behaviors/<name>`)

One behavior, as `osapi dsl behavior get` and `osapi dsl chain get` print it:
its area, its platforms, and the behaviors that it calls and that call it. Each
method has:

- its input and output types, with each required field marked `*`, and its route
- its permission, and whether your role has it
- the platforms that it runs on
- its chain: the calls that it makes to other behaviors, such as `dns.update`,
  then `netplan.update`, then `managedfile.update`
- its examples, with their input and output
- **Add to plan**, which adds the method to the plan as a step

A link such as `/behaviors/dns#update` opens the page at the method.

### Plans (`/plans/new`)

A plan is a list of steps that run in order. Each step is a method of a
behavior, with its target and its input. This is the shape of a step of a
workflow file: `run`, `target` and `with`.

- The list at the left has each area, then each behavior, then the methods of
  the behavior. Click a method to add it as a step. The filter opens each
  behavior that matches.
- A step card has the title of its behavior and its method, such as
  `DNS · Update`, the input and output types, and the behaviors that it calls.
- A read starts with the target `_all`. A write or an action starts with no
  target. It is pending, and Run does not run it, until you pick its hosts.
- The form shows the doc of each field. A field with fixed values is a select,
  and a list is a field of tags. A secret field takes a reference,
  `secret://<vault>/<key>`, from the key button beside it, which lists the keys
  of each vault. A value that you type there is a password field.
- Above the steps, a preflight shows each permission that the plan needs and
  whether your role has it. It also shows each host where a method does not run,
  such as a Debian-only write on a Rocky Linux host, and the steps that wait for
  input or a target.
- **Run** runs each step that can run, in order, and continues after a step
  fails. Each result shows its job and its trace, the rows that the method
  returned, and the chain of calls on each host. The bar under the plan counts
  each host of each step by its outcome, as the summary of the CLI does, such as
  `1 ran: 1 host: 1 failed`. A host whose change is pending waits for the
  confirm of the controller. Its row is pending, not failed, and follows its job
  to the final state: ok when the controller confirms the change, or failed when
  the rescue rolls it back. After a run, **Run again** clears the results and
  runs the plan again, and **Clear** removes the steps.
- **Export YAML** shows the plan as a workflow file. It keeps the reference of a
  secret, and writes `<secret>` for a value. The UI does not save a plan. Copy
  the YAML to keep it.
- The steps of the Object Store area, such as an upload, run on the controller
  and take no target.

The plan stays while you move between pages. Thus you can add methods from the
page of each behavior, then open Plans.

### Audit Log (`/admin/audit`)

The history of the API requests: who sent each request, the operation, the
status and the duration. Filters select by user, operation or path, and status,
and the reads show only when you ask for them. An entry opens in full, with the
chain of calls that its job made on each host, and links to its job and its
trace. The page needs `audit:read`, which only the admin role has.

### Admission (`/admin/admission`)

The machines that ask to join the fleet, in four sections: Pending, Admitted,
Rejected and Revoked. You admit or reject a pending machine, and revoke an
admitted machine.

### Jobs (`/admin/jobs`)

The job queue and its history, with a status filter. You can retry or delete a
job. `/admin/jobs/:id` shows the detail of one job above the list, such as the
job of a step's result on the Plans page. The detail shows the target of the
job, such as `_all` or a label, and each host that answered.

### Secrets (`/admin/secrets`)

The keys of the vaults of the controller. The page writes a value, and it never
shows a value, because it calls no method that answers a value. Only
[`osapi client secret reveal`](../usage/cli/client/secret/reveal.md)
(`GET /api/secret/{vault}/{key}/value`) gives a value. It needs `secret:reveal`,
which only the admin role has.

- A picker selects a vault. Each option shows the type of the vault and whether
  it answers. Under the picker, the page shows the targets of the vault, or
  "each host" for a vault with no targets.
- A table lists the keys of the vault with the columns of
  `osapi client secret list`: the key, the version, when it changed and who
  changed it.
- A form writes a value to a new key, or writes a new version of a key in the
  table. Its value field is a password field, and it is empty again after each
  write.
- The delete button of a row deletes the key after you confirm it. A request
  that uses the reference of the key then fails.

The page needs `secret:read`. The form and the delete button need
`secret:write`. [Secrets](../operate/secure/secrets.md) tells how osapi keeps a
secret, and [Configuration](../operate/controller.md#secrets-vault) tells how to
add a vault.

### Reconcilers (`/admin/reconcilers`)

The background loops of osapi: of the controller, of the agents and of NATS. The
page has the columns of
[`osapi client reconciler list`](../usage/cli/client/reconciler/list.md), and
reads the list again every 10 seconds. It has no list of names, so a reconciler
that a release adds shows with no change to the UI.

- A click on a row opens its detail under the row, as
  [`osapi client reconciler get`](../usage/cli/client/reconciler/get.md) prints
  it: the result of each key, with the host that ran it, the outcome, the error,
  the retries and the time. A reconciler in mode `each` also has a table of its
  hosts.
- Pause or Resume, and Run, are on each row. Run on a row puts each key in the
  queue. Run on a result puts that key in the queue. A run shows `queued` until
  the next read. A paused reconciler keeps the keys in its queue until you
  resume it. A loop of an agent or of NATS has no button, and a loop that the
  process does not work without, such as a heartbeat, has no Pause.

The page needs `reconciler:read`. Pause, Resume and Run need `reconciler:write`,
which only the admin role has. A role without it sees the page with no button.
[Reconcilers](../development/reconcilers.md) tells what a reconciler is.

### Roles (`/admin/roles`)

An RBAC reference: the current session with a role badge, a table of the role
definitions, the full permission matrix and the permission of each step of a
plan.

### Traces (`/admin/traces`)

The span tree of a trace, read through the controller. Type the trace ID that a
command prints after its job ID, or open `/admin/traces/:id`. The page needs
`trace:read`.

### Sign in

JWT authentication: a field to paste a token, with validation. The page reads
the roles from the JWT claims, and shows a CLI hint for
`osapi controller token generate`. The page shows when the session has no token,
on each route.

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

Each answer of the controller has the header
`Content-Security-Policy: default-src 'self'; frame-ancestors 'none'` and the
header `X-Content-Type-Options: nosniff`. This includes the answers of the UI
and of the API. Thus the UI loads its scripts, its styles and its calls only
from the controller. A page of a different origin cannot show the UI in a frame.
A browser reads each answer only as its `Content-Type`. A proxy in front of the
controller must keep the two headers.

## Authentication and authorization

The UI uses the same JWT authentication as the rest of osapi.
`osapi controller token generate` makes the tokens. A token has a `roles` claim
with a list of role names, such as `admin`, `operator` or `read`.

When the API refuses the token of the session with a 401, for example because
the token expired, the UI removes the token and shows the sign-in page. The page
says "Your session expired. Sign in again."

### RBAC model

The UI shows and hides each control by the permissions of the token's roles.
[Roles and permissions](../operate/secure/authentication.md#roles-and-permissions)
lists the built-in roles and the rule that gives each role its permissions.

The Traces page in the Diagnostics group shows the span tree of a trace by its
ID. It needs `trace:read`.

A permission has the form `resource:verb`, as in the Go model of osapi, for
example `agent:read`, `file:write`, `command:execute` and `docker:execute`.
After sign-in, the UI loads the catalog once from `GET /api/catalog`
(`osapi client catalog get`), through the generated client. Until it has the
catalog, it shows the navigation bar and the shape of a page. The catalog has
the behaviors with the permission of each method, the permissions, the built-in
roles with the permissions of each, the permission of each operation, the tones
of the statuses and the counts, and the host families. The controller builds it
from its registries, so no file of the UI holds a copy. Each built-in role has
`catalog:read`. A custom role needs it to use the UI. The UI shows a method that
your role cannot run as faint, with a lock icon, and you cannot add it to a
plan. The controller makes the same check on each request.

A page and its link in the side bar check the operation that the page calls,
with `canCall` of `useAuth`, such as `canCall("GetAdmissions")`. The permission
comes from the operations of the catalog. The type of the operation ID is the
`OperationID` enum of the spec, so a name that the API does not have fails the
type check. Thus the link and the page cannot disagree. Do not type a permission
into a page: `lib/can-call.test.ts` fails on `can("...")`. Roles calls no API,
so each role sees it.

## Design

### Type scale

The `@theme` block of `ui/src/index.css` gives each size of text one time. Each
page and each shared component uses these names.

| Class             | Size | Use                                            |
| ----------------- | ---- | ---------------------------------------------- |
| `text-title`      | 28px | the title of a page, semibold                  |
| `text-section`    | 18px | a section heading, semibold                    |
| `text-card-title` | 16px | the title of a card, semibold                  |
| `text-body`       | 14px | body text and the cells of a table             |
| `text-code`       | 13px | monospace code and JSON                        |
| `text-small`      | 12px | labels, table headers, badges and small values |

The Behaviors pages keep the Tailwind sizes that they had before the redesign.
Some shared components keep them too. They are the method card, the behavior
list, its navigation, the step tree, the call tree, the pending changes and the
TLS section. This command lists each size class that is not a token:

```sh
rg -nP '\btext-(xs|sm|base|lg|xl|[2-9]xl)\b(?!-)|\btext-\[\d+px\]' -g '*.tsx' ui/src
```

A class sets the size and the line height. `cn` in `ui/src/lib/cn.ts` knows the
names. Thus a size and a color in one list of classes do not replace each other.

### Color

A section heading (`SectionLabel`) is in the ink color, as the body text is.
Color shows only a status.

### When a read fails

A page that reads again at an interval keeps the data that it has when a read
fails. It shows the error in a line above the data, with a Retry button that
reads again at once.

### Shared components

The components in `ui/src/components/ui/` obey these rules, so that a person can
see what a control does before they point at it:

- A `StatCard` with `to` is one link to a page. It has a border, "View" and an
  arrow at its top right, and a focus ring. On hover, its border and its
  background become lighter. Its detail is text. A card that is not a link does
  not change on hover.
- A row of a `DataTable` that opens has a chevron at its start. The chevron
  turns down when the row is open. The row has a hover color and a focus ring,
  and Enter or Space opens it. Each row has the same height, and a wide table
  scrolls in its card.
- `Tabs` puts a bar under the active tab, and a count after each label. The
  arrow keys, Home and End move between the tabs.
- An `IconButton` has a label: a screen reader reads it, and it shows as a
  tooltip.
- The page of one thing, such as a job, an agent, a secret or a reconciler, has
  its actions as `ActionButtons`: one labeled button for each action. A red
  button cannot be undone. An action with `confirm` opens a `ConfirmModal`
  first.
- A row or a card with actions has an `ActionMenu`, behind a "more" button. A
  red item cannot be undone. An item with `confirm` opens a `ConfirmModal`
  first. A disabled item has half opacity and a tooltip that tells why.
- A `Modal` is a dialog with a title. Focus stays in it, and Esc or its close
  button closes it.
- A `HealthDot` has the words of its status beside it, as the color must not be
  the only sign.
- A `Chip` that only shows a value has an outline. A `Chip` that you can click
  is a filter: it is filled, and it shows whether it is on.
- `RawView` shows the JSON that the API returned for a resource, with a Copy
  button.
- `Time` shows how long ago a time was, such as "4m ago". Its tooltip has the
  time and the time zone of the browser.

## Pages

The routes are in `ui/src/App.tsx`. The side bar has the pages in groups:

| Group       | Pages                                  |
| ----------- | -------------------------------------- |
| Overview    | Dashboard                              |
| Fleet       | Agents, Extensions, Admission, Rollout |
| Work        | Jobs, Plans, Reconcilers               |
| Catalog     | Behaviors, each extension group        |
| Security    | Audit Log, Roles, Crypto, Secrets      |
| Diagnostics | Traces                                 |

The Catalog group has a link for each endpoint group of an extension, from
`endpoints` of the catalog, with the title of the group. Thus a group that an
extension adds has a link with no change to the UI.

A link shows only when the role can call the operation of its page, and a group
with no link does not show. Admission, Jobs and Reconcilers show a count when
something waits for a person: the pending hosts, the failed jobs, and the
reconcilers with an error or a pause. The side bar folds to icons when you ask,
and always when the window is narrower than 1024px. The user menu at the top
right has the role of the session and Sign out. A page that needs a permission
that the session does not have shows that the permission is missing.

Each list is a `ListPage`: the title and one line, a chip for each status with
its count, then a table whose first column is the status and whose second column
is the name. A row opens the page of its thing. Each page of one thing is a
`DetailPage`: the list as a link above the title, the status and the actions
beside the title, then the tabs, Overview first and Raw last. The page of an
agent, a job, a reconciler, a certificate, a machine of admission, a key, the
controller and a NATS server has a **Timeline** tab: the events of that thing,
newest first. **Problems only** shows only the events with an error, and
**Details** on an event shows the fields of its record.

`:` or the Search button of the navbar opens the command palette. The palette
finds each page that the role can open, each host and each behavior. A host
opens the page of its agent. The palette reads the hosts only when it opens.

The UI calls a computer a host. A machine ID shows as the hostname of its host,
with the machine ID in its tooltip and a copy button. The API gives the hostname
next to each machine ID: `hostname` of an audit entry, `target_host` of a job
and of a dead letter, and `key_name` of a result of a reconciler. An event of
the timeline has the hostname in place of the machine ID, in its host and in the
key of a reconciler. An event of a reconciler whose key names an agent has its
`agent`, and links to the page of that agent. A machine ID that osapi does not
know shows as the ID.

Each filter of a list is a parameter of the URL, such as `/jobs?status=failed`.
Thus Back, a reload and a shared link keep the filter and the page of the list.

### Dashboard (`/`)

The Dashboard tells whether something is wrong, and where:

- **Needs you** has the counts that wait for a person: Pending admission,
  Pending approval, Failed jobs and Dead letters. It shows only when a count is
  above 0. Each count opens its list, such as `/jobs?status=failed`. Pending
  approval is the `pending` of `state_counts` of `GET /api/extension/approval`,
  and opens the approvals, `/extensions?view=approvals`.
- **Health** has one row for each part of the system: the controller, NATS, the
  agents, the reconcilers, the certificates and FIPS. A row that is not healthy
  is first. Each row opens its page. The row of the agents shows the ready
  agents of the admitted machines, such as `5/6 Ready`. A machine that stopped
  reporting stays in the admitted count of `GET /api/health/status`. The color
  of the rows of the agents, the certificates and FIPS is the `tone` of
  `agents`, `certificates` and `fips` of that answer. The row of FIPS shows the
  counts of `fips`: the processes that `fips_approved` says are approved in FIPS
  mode, as the Crypto page and the FIPS badge show. The row of the certificates
  shows the `soonest` certificate of `GET /api/pki/cert`.
- **Needs attention** has the `attention` lines of `GET /api/health/status`, the
  worst first: a check of the controller that is not ok, a component that is not
  Ready or has a condition, a part of a component that is not ok, and a
  certificate that expires in 30 days or less. Each line opens the page of its
  thing. The color of the Controller and Reconcilers rows is the color of the
  worst line of their things, and the Controller and NATS rows show the `parts`
  of the component, such as `2/3 parts`. The Controller row has the `build` of
  its entry after its version, such as `release v1.4.0`, and the names of its
  extensions last.
- the health of the controller and the NATS server, with hostnames and resource
  use. The controller card and each agent card have a NATS line: the name and
  the address of the NATS server that the process is on. Its tooltip has the
  configured URLs, the ID of the server, the other servers that it announced and
  the time of the last reconnect. The controller card has one row for all the
  reconcilers. When one has an error or is paused, the row names it, in red or
  in amber, and links to the Reconcilers page. The Controller and NATS rows of
  Health, and the name of each card, link to the page of the process.
- the counts of JetStream streams and consumers
- the use of the KV stores and the object store
- agent cards with the status, conditions and labels. A card opens the page of
  its agent.

### Agents (`/agents`)

The agents of the fleet, as `osapi client agent list` prints them: a table, or a
card for each agent. The page keeps the choice in the browser. A chip for each
state, with its count, sets `?status=`, and a label sets `?label=`. A row opens
`/agents/<hostname>`, the page of the agent: **Overview** (the fields, the TLS
listeners, the network and the facts), **Timeline**, **Conditions** and **Raw**.
The fields are the ones that `osapi client agent get` prints, with the OS
family, the time the agent was last seen, the controller key and the next one,
and the next NATS certificate. The version has `build` beside it, and the gohai
version follows it. Labels has the labels that count, `labels` of the API.
Reported labels has the chips of `reported_labels`, with a dashed border. They
are the labels that the agent reports and that the controller does not count.
Drain and Undrain are in the header of the page.

The table has a Version column: the short version, then `build` of the API, such
as `v1.4.0 · built by this fleet, key 2`. Its Extensions column is
`extension_count` of the API, such as `3 differs`, in amber when
`extensions_differ` is true. Thus the UI flags a host whose extensions are not
the extensions of the controller, and it calculates no difference itself.

The Overview of an agent has two tables of its extensions:

- **Extensions** has the gohai collectors and the osapi parts of the binary. A
  row has the name, the kind, the module, the module version and the sum status.
  It also has `differs` of the API in amber, and the entry on the deny list. The
  heading has `extension_count`.
- **Facts** has the fact of each gohai extension, from `facts` of the agent.
  When `collectors` of the catalog has the fields of the extension, each field
  is one row with its Go type, and a nested value has one row for each dotted
  key in it. A key that the fields do not name, and a fact with no fields in the
  catalog, show each value as its text, with one row for each dotted key. The
  page shows each fact, also a fact that it cannot type. The text of
  `osapi client agent get` has the same lines.

### Extensions (`/extensions`)

The extensions of the fleet, from `GET /api/extension`, as
[`osapi client extension list`](../usage/cli/client/extension/list.md) prints
them. The page has one row for each version of each extension:

| Column      | Value                                                               |
| ----------- | ------------------------------------------------------------------- |
| Status      | `disabled` when the row has an entry on the deny list, or `enabled` |
| Name        | `name`, then `kind`                                                 |
| Source      | `vendor` and `module`                                               |
| Version     | `module_version`                                                    |
| Sum         | `sum_status`, with `sum` as its tooltip                             |
| Hosts       | each agent at the version, a link to its page                       |
| Controllers | each controller at the version, a link to its page                  |
| Disabled    | the version of the entry, or each version, who, when and why        |

A row opens the part in the catalog: the page of its behavior, of its endpoint
group or of its reconciler. A behavior or a group that the catalog does not have
has no page. A gohai collector has no page, so its row does not look clickable.

The page needs `extension:read`. For a role with `extension:write`, the menu of
a row has `Disable <version>` and `Disable each version`, or `Enable` when the
row is disabled. Disable asks for the reason, as
[`osapi client extension disable`](../usage/cli/client/extension/disable.md)
takes it, and is off until the reason has text. Enable asks nothing, because it
undoes a disable.

Above the table, **Waiting for approval** has a card for each pending entry of
`GET /api/extension/approval`, as
[`osapi client extension approval list`](../usage/cli/client/extension/approval/list.md)
gives them. A card has the module at its version, who asked and when, the ID of
the request, and each extension of the module with the powers that it declares,
in the words of
[`osapi client extension approval get`](../usage/cli/client/extension/approval/get.md).
A card is not a link. For a role with `extension:approve`, it has Approve and
Deny. Deny asks for the reason in the card, and is off until the reason has
text. The section shows only when an entry waits, and only for a role that can
list the approvals.

For a role that can list the approvals, the page has two tabs: Extensions and
Approvals. Approvals, `?view=approvals`, is the whole approval list of
`GET /api/extension/approval`, as `osapi client extension approval list` prints
it, with the cards of the pending entries above it. A chip for each state, with
the count of `state_counts`, sets `?status=`. The page has one row for each
entry:

| Column       | Value                                        |
| ------------ | -------------------------------------------- |
| Status       | `state`, with `reason` as its tooltip        |
| Module       | `module`, with `sum` as its tooltip          |
| Version      | `module_version`                             |
| Extensions   | the `name` of each of `parts`                |
| Requested by | `requested_by`                               |
| Requested    | `requested_at`                               |
| Decided by   | `decided_by`                                 |
| Decided      | `decided_at`                                 |
| Reason       | `reason`, why an admin denied or disabled it |

A row is not a link.

### Certificates (`/certificates`)

Each certificate of the fleet, from `GET /api/pki/cert`, the first to expire
first, in the order of the API. The status of a certificate is its `expiry` from
the API: `ok`, `soon` at 30 days or less, `expired`, or `unknown`. A chip for
each expiry, with its count from `expiry_counts`, sets `?status=`. A row opens
`/certificates/<host>/<name>`, which reads
`GET /api/pki/cert/<name>?hostname=<host>`, as `osapi client pki cert get` does:
**Overview**, **Timeline** and **Raw**. Timeline has the changes of the
certificate in the audit log, from `GET /api/timeline?certificate=<name>`. For
`nats`, it also has the rotations that people asked (`POST /api/pki/nats`). An
agent host keeps no audit log, so the certificate of an agent has no event.

### Crypto (`/crypto`)

Whether each process of osapi uses approved algorithms in FIPS 140-3 mode, and
why not. The line under the title counts the processes that `fips_approved` says
use approved algorithms in FIPS mode, and names the Go Cryptographic Module. The
table has each process in groups by kind, with its `fips_mode`, its module, its
Go version and the reasons why it is not in FIPS mode. The chips select the
processes that `fips_approved` says are approved in FIPS mode, or not. Thus a
process in mode `on` with a listener that is not approved is not approved.
**Uses** has each use of crypto, with the `verdict` of the API in the tone that
`status_tones` of the catalog gives it, what it protects, its algorithm, the
`standard` that it meets and where it runs. **Show details** tells in four parts
what FIPS 140-3 means for osapi, with the `module` that the processes report.
The page reads the sections of `GET /api/pki/tls`, which
`osapi client pki tls list` prints, and needs its permission. A process that
reports no crypto has no `fips_mode`, and no row.

### The controller and a NATS server (`/controller/<host>`, `/nats/<host>`)

The page of one process, from `GET /api/health/status`. The header has the host,
the status, the age of the process, and the version: short, with the full
version in the tooltip.

- **Overview** has the card of the Dashboard in full: the status and the
  conditions, the age, the version, FIPS, CPU, memory, the NATS line, the TLS
  summary, and each component with its dot, its address, its URL and its error.
  It also has the rotation, from `GET /api/pki/key` for the controller and
  `GET /api/pki/nats` for NATS: the current and the next fingerprint, the times,
  and each agent that the switch waits for, with whether it has the next one.
- **Timeline** has two lists. Events has the events that the process wrote, from
  `GET /api/health/timeline` for the process and its host, for a role with
  `health:read`: a start, a stop, a change of health, a lease and a rotation of
  a certificate. Changes has the changes of the audit log, from
  `GET /api/timeline?component=<controller or nats>`, for a role with
  `audit:read`. For the controller, it has the certificates and the keys that
  osapi made or rotated, and the key rotations of people (`POST /api/pki/key`).
  For NATS, it has the certificates that osapi made, switched or rotated, and
  the rotations of people (`POST /api/pki/nats`).
- **Raw** shows the entry of the registry that the API returned.

### Behaviors (`/behaviors`)

The catalog of what osapi manages on a host, by area:

- a section for each area, such as Networking or Security, in the order of the
  SDK and the docs site
- a row for each behavior: its title, its name, the tag of its source for a
  behavior of an extension, what it manages, the behaviors that it calls, and a
  mark for each method: `R` for a read, `W` for a write and `A` for an action. A
  legend at the top tells the three, and the tooltip of a mark tells what the
  method does to a host.
- a faint mark for a method that your role cannot run, and a lock on a behavior
  whose methods your role cannot run
- a filter, which takes the name of a behavior or a method, such as `dns update`
- the internal behaviors last. Only other behaviors call them, so a plan cannot
  run them.

### A behavior (`/behaviors/<name>`)

One behavior, as `osapi dsl behavior get` and `osapi dsl chain get` print it:
the tag of its source, its area, its platforms, and the behaviors that it calls
and that call it. Each method has:

- its input and output types, with each required field marked `*`, and its
  route. These show only when you select **Developer details**.
- its permission, and whether your role has it
- the platforms that it runs on
- its chain: the calls that it makes to other behaviors, such as `dns.update`,
  then `netplan.update`, then `managedfile.update`
- its examples, with their input and output
- **Add to plan**, which adds the method to the plan as a step

A link such as `/behaviors/dns#update` opens the page at the method.

The tag of a source is the vendor, then the `module@version` in monospace, such
as `acme github.com/acme/osapi-backup@v0.4.0`. A built-in has no tag.

### An endpoint group (`/endpoints/<name>`)

The one page of each endpoint group of an extension. It reads only `endpoints`
of the catalog. It shows the title, the doc, the name, the area and the tag of
the source. **Methods** has a card for each method: the HTTP method and the
path, the doc, the operationId, and the permission with whether the role of the
viewer has it. A card also has the fields of the input, with the place, the kind
and the options of each, and the fields of the output. **Raw** has the spec.

### Plans (`/plans`)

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
page of each behavior, then open Plans. The header of the page has the legend of
`R`, `W` and `A`. **Developer details** shows the input and output types of the
method of each step.

### Audit Log (`/audit`)

The history of the API requests: who sent each request, what it did, the status
and the duration. What it did is the `what` of the entry, the words that
`osapi client audit list` prints. Filters select by user, operation or path, and
status, and the reads show only when you ask for them. The time of an entry has
its age and the time zone in its tooltip. A badge tells the kind of who made the
entry: `person` for a token whose subject is an email address, `token` for
another token, or the actor of a change that did not go through the API, such as
`agent` or `reconciler`. Each row links to the job, the trace and the agent of
the entry, when it has them. An entry opens in full, with the chain of calls
that its job made on each host. `/audit/<id>` is the page of one entry, and each
event of a timeline that comes from the audit log links to it. The page needs
`audit:read`, which only the admin role has.

### Admission (`/admission`)

The hosts that ask to join the fleet, in one table: the status, the hostname,
the age of the last report and the start of the fingerprint. The pending hosts
are first, then the admitted, the rejected and the revoked hosts. Under the
title, a chip for each state has its count from `state_counts` of
`GET /api/admission`, as `osapi client admission list` prints it. The Pending
admission count of the Dashboard and the count of the side bar are the same
pending count. A click on a chip shows only the hosts in that state.

A row opens `/admission/<machine id>`, the page of the machine. The list has no
action. The header of the page has the hostname, the status, the machine ID, the
start of the fingerprint, and a link to the agent when the host is online. The
menu of the page has Revoke for an admitted host, and Delete. Each asks first,
and a Delete goes back to the list.

- **Overview** has the record. You admit or reject a pending host here.
- **Timeline** has the timeline of the machine, newest first, from
  `GET /api/timeline?machine=<machine id>`: the events of its agent, such as
  `enrollment_requested`, `admitted`, `rejected`, `revoked`, `deleted` and
  `refused`. With `audit:read`, it also has each admit, reject, revoke and
  delete that a person did, from the audit log. **Problems only** shows only the
  events with an error. **Details** on an event shows the fields of its record.
- **Raw** shows the JSON that the API returned.

### Jobs (`/jobs`)

The job queue and its history. The tabs Jobs, Writes and Dead letters each have
their count. **Writes** (`?view=writes`) shows only the jobs that change a host,
as `osapi client job list --writes` does. Under the title, a chip for each
status has its count. A click on a chip shows only the jobs with that status.
The operation of a job shows in the words of the API, such as `sysctl · create`,
with its type in the tooltip. **Done** shows the hosts that finished the job of
the hosts that it expects, such as `2/3`, from `hosts_done` and
`hosts_expected`. A row opens `/jobs/<id>`, the page of the job, as
`osapi client job get` prints it: **Overview**, with the target of the job, such
as `_all` or a label, Done, and each host that answered; **Timeline**, from
`GET /api/timeline?job=<id>`: the events of the job, the request that made it,
and its changes in the audit log; and **Raw**. The result of a step on the Plans
page links to it. The header of the page has Retry, for a job that failed or a
dead letter, and Delete, for a job that failed. Each asks first.

A row of **Dead letters** (`?view=deadletters`) opens `/deadletters/<seq>`, the
page of the dead letter, as `osapi client job deadletter get` prints it, also
when its job is gone. **Overview** has the operation, the target, the error, the
job, the status of the job, the deliveries, the consumer and the time. The job
links to its page while the job store has it.

### Secrets (`/secrets`)

The keys of the vaults of the controller. The page writes a value, and it never
shows a value, because it calls no method that answers a value. Only
[`osapi client secret reveal`](../usage/cli/client/secret/reveal.md)
(`GET /api/secret/{vault}/{key}/value`) gives a value. It needs `secret:reveal`,
which only the admin role has.

- A table lists the keys of each vault, in groups by vault, with the columns of
  `osapi client secret list`: the key and its version, when it changed and who
  changed it. The status of a key is `ready`, or `unknown` when its vault does
  not answer. When no vault has a key, the page tells how to write the first
  key. When the controller has no vault, the page tells what a vault is and
  where to add one.
- A form under the table writes a value. Its picker selects the vault, and each
  option shows the type of the vault and whether it answers. A key that is in
  the vault gets a new version, and a different key is created. The value field
  is a password field, and it is empty again after each write.
- A row opens `/secrets/<vault>/<key>`, the page of the key. **Overview** has
  the key, the vault and its type, the targets of the vault or "each host", the
  version, when it changed and who changed it. With `audit:read`, **Timeline**
  has the creation, the writes and the deletes of the key, from
  `GET /api/timeline?secret=<vault>/<key>`. **Raw** shows the JSON that the API
  returned. The header of the page has Delete, which asks first. A request that
  uses the reference of the key then fails.

The page needs `secret:read`. The form and Delete need `secret:write`.
[Secrets](../operate/secure/secrets.md) tells how osapi keeps a secret, and
[Configuration](../operate/controller.md#secrets-vault) tells how to add a
vault.

### Reconcilers (`/reconcilers`)

The background loops of osapi: of the controller, of the agents and of NATS. The
page has the columns of
[`osapi client reconciler list`](../usage/cli/client/reconciler/list.md), and
reads the list again every 10 seconds. It has no list of names, so a reconciler
that a release adds shows with no change to the UI.

- The rows are in groups by the process that runs them. The status of a row is
  the `status` of the API: `paused`, `error` when a key failed, or `healthy`. A
  reconciler of an extension has the tag of its `source` after its name. The
  chips count them from `status_counts`, and **Runs on** is `runs_on`.
- A click on a row opens `/reconcilers/<name>`, the page of the reconciler.
  Under the name, the page tells what the reconciler does, and has the tag of
  the source of a reconciler of an extension. A summary line tells where it
  runs, its ready keys of its keys, such as `Ready 6/6`, its queue, its last
  sync and its errors. The list has the same Ready column. In mode `each`, the
  summary also tells how many of its hosts have no error.
- **Timeline** has the timeline of the reconciler, newest first, from
  `GET /api/timeline?reconciler=<name>`: each reconcile of a key, with the host
  that ran it, the outcome, the key and the error. With `audit:read`, the
  timeline also has each pause, resume and run that a person did, from the audit
  log. **Problems only** shows only the events with an error. **Details** on an
  event shows the fields of its record.
- **Hosts**, only in mode `each`, has the status on each host. **Keys** has the
  result of each key, as
  [`osapi client reconciler get`](../usage/cli/client/reconciler/get.md) prints
  it. **Raw** shows the JSON that the API returned.
- The header of the page has the buttons Run now, and Pause or Resume. Run now
  puts each key in the queue. Run now in the menu of a result puts that key in
  the queue. Run now and Pause ask first. A run shows `queued` until the next
  read. A paused reconciler keeps the keys in its queue until you resume it. A
  loop of an agent or of NATS has no Run, and a loop that the process does not
  work without, such as a heartbeat, has no Pause.

The page needs `reconciler:read`. Pause, Resume and Run need `reconciler:write`,
which only the admin role has. A role without it sees the page with no button.
[Reconcilers](../development/reconcilers.md) tells what a reconciler is.

### Rollout (`/rollout`)

The rollout of the Cluster spec, as
[`osapi client cluster rollout get`](../usage/cli/client/cluster/rollout/get.md)
prints it, read again every 10 seconds. The `rollout` block of the cluster file
of `osapi cluster apply` makes it.

- The status beside the title is the state of the rollout: `none`, `running`,
  `waiting`, `stopped` or `done`. The line under it has the revision, the failed
  hosts of `max_failures`, and the count of the hosts in each state.
- **Batches** has a section for each batch, with its state, its start, its end,
  its gates and a table of its hosts: the state, the host with a link to its
  agent, the versions of its upgrade, its step with the count of the jobs that
  the drain waits for, the start of its upgrade, the error of a failed or a held
  host, when the host ended, and each migration of its upgrade with its state
  and why it did not run. **Raw** shows the JSON that the API returned.
- Above the batches, a card has the gate that waits for an admin, with Approve
  and Deny. Deny asks for a reason. Approve starts the batch, and Deny stops the
  rollout.
- The header has Resume when a host is failed or held, or a gate is denied.
  Resume asks first. It retries those hosts, and puts a denied gate back to
  pending.

The page needs `cluster:read`. Approve, Deny and Resume need `cluster:write`,
which only the admin role has. The page of the `cluster` reconciler has a link
to the page, and the page of an agent of the plan has a row Rollout with its
batch and its state.

### Roles (`/roles`)

The roles of osapi, from the catalog. The page calls no API of its own. Above
the table, the page tells the role of the session, how many permissions it has,
and the roles and the targets of the token. The table has the role, what it is
for and how many permissions it has. The status of a role is `active` for a role
of the session, or `available`.

A row opens `/roles/<name>`, the page of the role. **Permissions** has each
permission of the role, in groups by resource, with the steps of a plan that
need it. **Raw** shows the role.

### Traces (`/traces`)

The span tree of a trace, read through the controller. Type the trace ID that a
command prints after its job ID, or open `/traces/:id`. With no trace ID, the
page tells what a trace shows and where to find its ID. The page needs
`trace:read`.

### Sign in

JWT authentication: a field to paste a token, with validation. The page reads
the roles from the JWT claims, and shows a CLI hint for
`osapi controller token generate`. The page shows when the session has no token,
on each route.

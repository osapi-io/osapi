# Schedule management

osapi runs a command on target hosts at the times of a calendar, with a systemd
timer. Each schedule is two units that osapi writes:

- `/etc/systemd/system/osapi-{name}.service` runs the command one time, as its
  user.
- `/etc/systemd/system/osapi-{name}.timer` starts the service at the times of
  the calendar.

A schedule refers by name to a command in the NATS Object Store. First, upload
the command with the file management commands. Then make a schedule that points
to it. Thus the command and the calendar are separate, and you can update the
command as a new version.

The `schedule` behavior supplies the API, the CLI commands, the SDK service and
the UI blocks. The
[behavior reference](../../reference/behaviors/config/schedule/schedule.md) has
each method, its fields and its examples.

## How it works

### The units

The object in the Object Store is the command, on one line:

```
/usr/local/bin/backup.sh --full
```

For a schedule `backup` at `*-*-* 02:00:00` as root, the agent writes these
units through the `service` behavior:

```ini
# /etc/systemd/system/osapi-backup.service
[Unit]
Description=osapi schedule backup

[Service]
Type=oneshot
User=root
ExecStart=/usr/local/bin/backup.sh --full

# /etc/systemd/system/osapi-backup.timer
[Unit]
Description=osapi schedule backup

[Timer]
OnCalendar=*-*-* 02:00:00
Persistent=true

[Install]
WantedBy=timers.target
```

Then it enables and starts the timer. `Persistent=true` runs a time that the
host missed when the host starts again. The user is `root` when you give none.

### The calendar

`--schedule` is a calendar in the format of systemd `OnCalendar=`:

| Calendar         | When it runs              |
| ---------------- | ------------------------- |
| `daily`          | each day at midnight      |
| `*-*-* 02:00:00` | each day at 02:00         |
| `Mon..Fri 08:00` | each weekday at 08:00     |
| `*:0/15`         | each 15 minutes           |
| `hourly`         | at the start of each hour |
| `weekly`         | each Monday at midnight   |

The API refuses a line break, a character that a calendar does not have, and a
first `-`. Then the agent runs `systemd-analyze calendar -- <calendar>` and
refuses a calendar that systemd refuses.

### The command

systemd runs the command with no shell:

- The first word is an absolute path. A command that needs a shell starts with
  `/bin/sh -c`, such as `/bin/sh -c 'tar czf /srv/b.tgz /etc'`.
- The agent writes each `%` as `%%` and each `$` as `$$`. Thus systemd runs the
  characters, not a specifier or a variable.
- A word that is only `;`, a `\`, and a quote with no end are refused.
- An object of more than one line is refused. To run a script, deploy it with
  `osapi client node file deploy`, and schedule its path.

### Resource limits

A schedule runs its command outside the slices of osapi, so the limits of osapi
do not cover it. Give the command limits of its own with the `--limits-*` flags:
`--limits-memory`, `--limits-memory-reservation`, `--limits-cpus`,
`--limits-cpu-weight`, `--limits-tasks` and `--limits-io-weight`. The agent
writes them at the end of the `[Service]` section of the service unit:

```ini
[Service]
Type=oneshot
User=root
ExecStart=/usr/local/bin/backup.sh --full
MemoryMax=512M
CPUQuota=150%
TasksMax=64
```

`--limits-cpus 1.5` is `CPUQuota=150%`. A size takes K, M, G or T, and the
reservation is at most the memory. The result, `list` and `get` show the limits.
An update with limits replaces all of the limits of the schedule. An update with
no limits keeps them.

### Units of service and of schedule

The records of the two units have `behavior: schedule`. The `service` behavior
does not write or act on them, and `schedule` does not write or act on a unit
that `service` deployed. `osapi client node service get --name backup.timer`
shows the timer with `behavior: schedule` and `managed: false`.

### Idempotent writes

`create` and `update` write a unit only when its content is different, so a
second `create` reports `changed: false`. An `update` writes the units again
with the fields that it gives and the schedule's own for the rest. It restarts
the timer when a unit changed, so the timer uses the new calendar. A unit at the
path that osapi did not deploy is refused.

`delete` stops and disables the timer and removes its unit. Then it stops the
service, which can run the command now, removes its unit, and reloads systemd.

### Template support

If the object has `content_type: template`, the agent renders it as a Go
`text/template` before it writes the unit. To render an object of a different
content type, give `--content-type template`. Give the variables with `--vars`,
as `key=value` pairs. A var with a line break is refused:

```bash
osapi client file upload --name backup-cmd.tmpl \
  --content-type template --file ./backup-cmd.tmpl

osapi client node schedule create --target web-01 \
  --name backup --schedule "*-*-* 02:00:00" \
  --object backup-cmd.tmpl \
  --vars retention_days=30
```

The template reads the variables as `.Vars`, a fact that the agent collected
last by its `@fact.` key as `.Fact "<key>"`, and the hostname as `.Hostname`.
Refer to [File Management](file-management.md) for the full template context.

## Operations

| Operation | Description                                          |
| --------- | ---------------------------------------------------- |
| List      | List each schedule that osapi deployed               |
| Get       | Get one schedule by name                             |
| Create    | Write the units, then enable and start the timer     |
| Update    | Write the units again, and restart a changed timer   |
| Delete    | Stop the timer and the service, and remove the units |

## CLI usage

```bash
# Upload the command to the Object Store first
osapi client file upload --name backup-cmd --file ./backup-cmd

# Create a schedule
osapi client node schedule create --target web-01 \
  --name backup --schedule "*-*-* 02:00:00" \
  --object backup-cmd --user root

# List the schedules that osapi deployed
osapi client node schedule list --target web-01

# Get a schedule
osapi client node schedule get --target web-01 --name backup

# Update the calendar
osapi client node schedule update --target web-01 \
  --name backup --schedule "Mon..Fri 03:00"

# Delete a schedule
osapi client node schedule delete --target web-01 --name backup
```

All commands accept `--json` to give the raw JSON output.

## Supported platforms

| OS family | List, Get | Create, Update, Delete |
| --------- | --------- | ---------------------- |
| Debian    | Full      | Full                   |
| Fedora    | Full      | Full                   |
| RHEL      | Full      | Full                   |
| SUSE      | Full      | Full                   |

Each family has systemd. An agent in a container has no schedule, and its
methods return `status: skipped`. Refer to
[Platform Detection](../../sdk/library/platform-detection.md) for how osapi
finds the OS family.

## Permissions

The [schedule](../../reference/behaviors/config/schedule/schedule.md) reference
page gives the permission of each method. The writes are admin only, because a
schedule runs a command as each user that it names, root too. An admin enables
`schedule` on the agent. An enabled `service` does not give it.

## Naming rules

A schedule name can have only letters, digits, hyphens and underscores (pattern:
`^[a-zA-Z0-9_-]+$`), and it does not start with `-`. For example, `backup-daily`
and `log_rotate` are valid.

## Related

- [File Management](file-management.md): upload commands and render templates
- [CLI Reference](../../usage/cli/client/node/schedule/schedule.mdx): the
  schedule commands
- [Platform Detection](../../sdk/library/platform-detection.md): how osapi finds
  the OS family

# Create

Deploy a schedule.

Gets the object from the object store: one command line. Checks the calendar
with systemd-analyze calendar. Writes /etc/systemd/system/osapi-backup.service
for backup, a oneshot unit that runs the command as the user (root when none is
given), and osapi-backup.timer, which starts it at the times of the calendar,
and at the next boot for a time that the host missed. Then it enables and starts
the timer. The first word of the command is an absolute path, and systemd runs
the command with no shell: a command that needs one starts with /bin/sh -c. Each
% and $ is written twice, so systemd runs the characters. A ; word, a \ and a
quote with no end are refused, by the controller for a raw object and by the
host for a template. An object of content type template, or content_type
template, is rendered with the agent's facts and the vars. A unit that has the
content does not change. A unit that osapi did not deploy, or that the service
behavior deployed, is refused. A schedule runs as its user, root included, so
only admin can deploy one.

```bash
osapi client node schedule create [flags]
```

## Examples

```bash
# A schedule
osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00'

# A schedule with a user
osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --user nobody

# A calendar with a time zone
osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule 'Mon..Fri 08:00 America/Los_Angeles'

# A command with % and $, which systemd runs as they are
osapi client node schedule create --target web-01 --name osapitest --object osapitest.date --schedule '*-*-* 02:00:00'

# A template, rendered with its vars
osapi client node schedule create --target web-01 --name osapitest --object osapitest.tmpl --schedule '*-*-* 02:00:00' --content-type template --vars target=/srv

# A schedule with resource limits, which its service unit has
osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-memory 512M --limits-memory-reservation 256M --limits-cpus 1.5 --limits-cpu-weight 200 --limits-tasks 64 --limits-io-weight 50

# A schedule that has the content
osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00'
```

## Result

A schedule, on one host:

```ansi
$ osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule create --target _all --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  3 hosts: [38;2;103;234;147m2 changed[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": true,
      "hostname": "web-01",
      "limits": {},
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

A schedule with a user, on one host:

```ansi
$ osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --user nobody
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule create --target _all --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --user nobody
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  3 hosts: [38;2;103;234;147m2 changed[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": true,
      "hostname": "web-01",
      "limits": {},
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

A calendar with a time zone, on one host:

```ansi
$ osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule 'Mon..Fri 08:00 America/Los_Angeles'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule create --target _all --name osapitest --object osapitest.cmd --schedule 'Mon..Fri 08:00 America/Los_Angeles'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  3 hosts: [38;2;103;234;147m2 changed[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": true,
      "hostname": "web-01",
      "limits": {},
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

A command with % and $, which systemd runs as they are, on one host:

```ansi
$ osapi client node schedule create --target web-01 --name osapitest --object osapitest.date --schedule '*-*-* 02:00:00'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule create --target _all --name osapitest --object osapitest.date --schedule '*-*-* 02:00:00'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  3 hosts: [38;2;103;234;147m2 changed[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": true,
      "hostname": "web-01",
      "limits": {},
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

A template, rendered with its vars, on one host:

```ansi
$ osapi client node schedule create --target web-01 --name osapitest --object osapitest.tmpl --schedule '*-*-* 02:00:00' --content-type template --vars target=/srv
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule create --target _all --name osapitest --object osapitest.tmpl --schedule '*-*-* 02:00:00' --content-type template --vars target=/srv
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  3 hosts: [38;2;103;234;147m2 changed[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": true,
      "hostname": "web-01",
      "limits": {},
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

A schedule with resource limits, which its service unit has, on one host:

```ansi
$ osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-memory 512M --limits-memory-reservation 256M --limits-cpus 1.5 --limits-cpu-weight 200 --limits-tasks 64 --limits-io-weight 50
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m  memory=512M memory_reservation=256M cpus=1.5 cpu_weight=200 tasks=64 io_weight…

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule create --target _all --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-memory 512M --limits-memory-reservation 256M --limits-cpus 1.5 --limits-cpu-weight 200 --limits-tasks 64 --limits-io-weight 50
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m  memory=512M memory_reservation=256M cpus=1.5 cpu_weight=200 tasks=64 io_weight…
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m  memory=512M memory_reservation=256M cpus=1.5 cpu_weight=200 tasks=64 io_weight…

  3 hosts: [38;2;103;234;147m2 changed[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": true,
      "hostname": "web-01",
      "limits": {
        "cpu_weight": 200,
        "cpus": "1.5",
        "io_weight": 50,
        "memory": "512M",
        "memory_reservation": "256M",
        "tasks": 64
      },
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

A schedule that has the content, on one host:

```ansi
$ osapi client node schedule create --target web-01 --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapitest[0m

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule create --target _all --name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME       [0m[38;2;10;143;176mLIMITS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapitest[0m
  [1mweb-02[0m    [38;2;103;234;147mok[0m      [1mosapitest[0m

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": false,
      "hostname": "web-01",
      "limits": {},
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example                                                     | On the host                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| ----------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A schedule                                                  | writes `/etc/systemd/system/osapi-osapitest.service`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Service]\nType=oneshot\nUser=root\nExecStart=/usr/local/bin/backup`; writes `/etc/systemd/system/osapi-osapitest.timer`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Timer]\nOnCalendar=*-*-* 02:00:00\nPersistent=true\n\n[Install]\nWantedBy=timers.target`; runs `systemctl daemon-reload`; runs `systemctl enable osapi-osapitest.timer`; runs `systemctl start osapi-osapitest.timer` |
| A schedule with a user                                      | writes `/etc/systemd/system/osapi-osapitest.service`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Service]\nType=oneshot\nUser=nobody\nExecStart=/usr/local/bin/backup`                                                                                                                                                                                                                                                                                                                            |
| A calendar with a time zone                                 | writes `/etc/systemd/system/osapi-osapitest.timer`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Timer]\nOnCalendar=Mon..Fri 08:00 America/Los_Angeles\nPersistent=true\n\n[Install]\nWantedBy=timers.target`                                                                                                                                                                                                                                                                                       |
| A command with % and $, which systemd runs as they are      | writes `/etc/systemd/system/osapi-osapitest.service`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Service]\nType=oneshot\nUser=root\nExecStart=/bin/sh -c 'date +%%F > $$HOME/day'`                                                                                                                                                                                                                                                                                                                |
| A template, rendered with its vars                          | writes `/etc/systemd/system/osapi-osapitest.service`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Service]\nType=oneshot\nUser=root\nExecStart=/usr/local/bin/backup /srv`                                                                                                                                                                                                                                                                                                                         |
| A schedule with resource limits, which its service unit has | writes `/etc/systemd/system/osapi-osapitest.service`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Service]\nType=oneshot\nUser=root\nExecStart=/usr/local/bin/backup\nMemoryMax=512M\nMemoryLow=256M\nCPUQuota=150%\nCPUWeight=200\nTasksMax=64\nIOWeight=50`; writes `/etc/systemd/system/osapi-osapitest.timer`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Timer]\nOnCalendar=*-*-* 02:00:00\nPersistent=true\n\n[Install]\nWantedBy=timers.target`                                      |

The command fails in these cases:

| Call                                                             | Flags                                                                                                                                                                                                                                                                                                                    | Fails with               |
| ---------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------ |
| A memory that is not a size                                      | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-memory 512MB`                                                                                                                                                                                                                              | limit_size               |
| A memory reservation over the memory                             | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-memory 256M --limits-memory-reservation 1G`                                                                                                                                                                                                | limit_reserve            |
| CPUs with three decimals                                         | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-cpus 1.125`                                                                                                                                                                                                                                | limit_cpus               |
| No CPUs                                                          | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-cpus 0.00`                                                                                                                                                                                                                                 | limit_cpus               |
| A CPU weight over 10000                                          | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-cpu-weight 10001`                                                                                                                                                                                                                          | max                      |
| A CPU weight under 1                                             | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-cpu-weight -1`                                                                                                                                                                                                                             | min                      |
| Tasks under 1                                                    | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-tasks -1`                                                                                                                                                                                                                                  | min                      |
| An IO weight over 10000                                          | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --limits-io-weight 10001`                                                                                                                                                                                                                           | max                      |
| An object the store does not have                                | `--name osapitest --object nosuch --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                           | not found                |
| A template that reads a var the request does not give            | `--name osapitest --object osapitest.tmpl --schedule '*-*-* 02:00:00' --content-type template`                                                                                                                                                                                                                           | render template          |
| A unit that osapi did not deploy                                 | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                    | osapi did not deploy it  |
| A calendar that systemd does not take                            | `--name osapitest --object osapitest.cmd --schedule '*-*-* 25:00'`                                                                                                                                                                                                                                                       | systemd does not take it |
| An object of more than one line                                  | `--name osapitest --object osapitest.two --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                    | one command line         |
| A command that is not an absolute path                           | `--name osapitest --object osapitest.rel --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                    | absolute path            |
| A command with a ; word                                          | `--name osapitest --object osapitest.semi --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                   | no ; word                |
| A command with a \                                               | `--name osapitest --object osapitest.bs --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                     | has no \                 |
| A command with a quote with no end                               | `--name osapitest --object osapitest.quote --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                  | end to each quote        |
| No object                                                        | `--name osapitest --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                                           | object                   |
| No calendar                                                      | `--name osapitest --object osapitest.cmd`                                                                                                                                                                                                                                                                                | schedule                 |
| A calendar that starts with a dash                               | `--name osapitest --object osapitest.cmd --schedule --help`                                                                                                                                                                                                                                                              | schedule                 |
| A calendar with a line break                                     | `--name osapitest --object osapitest.cmd --schedule $'daily\nExecStart=/bin/x'`                                                                                                                                                                                                                                          | schedule                 |
| A name with a slash                                              | `--name a/b --object osapitest.cmd --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                          | name                     |
| A name that is an option                                         | `--name --now --object osapitest.cmd --schedule '*-*-* 02:00:00'`                                                                                                                                                                                                                                                        | no_option                |
| A name over 64 characters                                        | `--name aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --object osapitest.cmd --schedule '*-*-* 02:00:00'`                                                                                                                                                                                            | name                     |
| An object name over 255 characters                               | `--name osapitest --object aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --schedule '*-*-* 02:00:00'` | object                   |
| A user that is not an account name                               | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --user 'a b'`                                                                                                                                                                                                                                       | user                     |
| A content type that is not one                                   | `--name osapitest --object osapitest.cmd --schedule '*-*-* 02:00:00' --content-type zip`                                                                                                                                                                                                                                 | content_type             |
| A var with a line break, which would add a line to the unit      | `--name osapitest --object osapitest.tmpl --schedule '*-*-* 02:00:00' --content-type template --vars $'target=/srv\nExecStartPost=/tmp/x'`                                                                                                                                                                               | line breaks              |
| A var name with a line break, which would add a line to the unit | `--name osapitest --object osapitest.tmpl --schedule '*-*-* 02:00:00' --content-type template --vars $'target\nExecStartPost=/tmp/x=/srv'`                                                                                                                                                                               | line breaks              |

## Permission

It needs the `schedule:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag                          | Description                                                                                                                          | Default |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ | ------- |
| `--content-type`              | The content type: raw, or template to render the object with the agent's facts and vars; the object's own when empty (raw, template) |         |
| `--limits-cpu-weight`         | The share of the CPU against the other workloads, from 1 to 10000; the kernel gives each workload 100                                |         |
| `--limits-cpus`               | The most CPUs, such as 1.5, with at most two decimals                                                                                |         |
| `--limits-io-weight`          | The share of the disks against the other workloads, from 1 to 10000; the kernel gives each workload 100                              |         |
| `--limits-memory`             | The most memory, such as 512M, with K, M, G or T; the kernel stops the workload above it                                             |         |
| `--limits-memory-reservation` | The memory that the kernel keeps for the workload when the host is short of memory, such as 256M                                     |         |
| `--limits-tasks`              | The most processes and threads                                                                                                       |         |
| `--name`                      | The schedule, and the name of its units, such as backup for osapi-backup.timer (required)                                            |         |
| `--no-wait`                   | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host         |         |
| `--object`                    | The object that holds the command, from osapi client file upload (required)                                                          |         |
| `--schedule`                  | A calendar of systemd OnCalendar=, such as \*-\*-\* 02:00:00, Mon..Fri 08:00 or daily (required)                                     |         |
| `-T, --target`                | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                                    |         |
| `--user`                      | The user the command runs as; root when empty                                                                                        |         |
| `--vars`                      | The vars of a template, as key=value; a key or a value has no line breaks                                                            |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

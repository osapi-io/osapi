# Update

Deploy a schedule that osapi deployed again.

Writes the units of the schedule again, with the fields that the request gives
and the schedule's own for the rest, and restarts the timer when a unit changed,
so the timer uses the new calendar. A unit that has the content does not change.
A schedule that osapi did not deploy is not found.

```bash
osapi client node schedule update [flags]
```

## Examples

```bash
# A new object
osapi client node schedule update --target web-01 --name osapitest --object osapitest-v2.cmd

# A new calendar, with the same object
osapi client node schedule update --target web-01 --name osapitest --schedule 'Mon..Fri 08:00'

# A new user
osapi client node schedule update --target web-01 --name osapitest --user nobody

# A schedule that has the content
osapi client node schedule update --target web-01 --name osapitest --object osapitest.cmd
```

## Result

A new object, on one host:

```ansi
$ osapi client node schedule update --target web-01 --name osapitest --object osapitest-v2.cmd
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule update --target _all --name osapitest --object osapitest-v2.cmd
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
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
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

A new calendar, with the same object, on one host:

```ansi
$ osapi client node schedule update --target web-01 --name osapitest --schedule 'Mon..Fri 08:00'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule update --target _all --name osapitest --schedule 'Mon..Fri 08:00'
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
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
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

A new user, on one host:

```ansi
$ osapi client node schedule update --target web-01 --name osapitest --user nobody
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  [1mosapitest[0m

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule update --target _all --name osapitest --user nobody
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mNAME[0m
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
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

A schedule that has the content, on one host:

```ansi
$ osapi client node schedule update --target web-01 --name osapitest --object osapitest.cmd
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      [1mosapitest[0m

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node schedule update --target _all --name osapitest --object osapitest.cmd
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mNAME[0m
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
      "name": "osapitest",
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example                              | On the host                                                                                                                                                                                                                                    |
| ------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A new object                         | writes `/etc/systemd/system/osapi-osapitest.service`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Service]\nType=oneshot\nUser=root\nExecStart=/usr/local/bin/backup --full`; runs `systemctl restart osapi-osapitest.timer`             |
| A new calendar, with the same object | writes `/etc/systemd/system/osapi-osapitest.timer`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Timer]\nOnCalendar=Mon..Fri 08:00\nPersistent=true\n\n[Install]\nWantedBy=timers.target`; runs `systemctl restart osapi-osapitest.timer` |
| A new user                           | writes `/etc/systemd/system/osapi-osapitest.service`: `[Unit]\nDescription=osapi schedule osapitest\n\n[Service]\nType=oneshot\nUser=nobody\nExecStart=/usr/local/bin/backup`                                                                  |

The command fails in these cases:

| Call                                                             | Flags                                                                                                                                                                                                                                                                                        | Fails with   |
| ---------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------ |
| A schedule that osapi did not deploy                             | `--name osapitest --object osapitest.cmd`                                                                                                                                                                                                                                                    | not found    |
| A calendar that starts with a dash                               | `--name osapitest --schedule -1`                                                                                                                                                                                                                                                             | schedule     |
| A name with a space                                              | `--name 'a b'`                                                                                                                                                                                                                                                                               | name         |
| A name that is an option                                         | `--name --now`                                                                                                                                                                                                                                                                               | no_option    |
| A name over 64 characters                                        | `--name aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa`                                                                                                                                                                                                                   | name         |
| An object name over 255 characters                               | `--name osapitest --object aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa` | object       |
| A user that is not an account name                               | `--name osapitest --user 'a b'`                                                                                                                                                                                                                                                              | user         |
| A content type that is not one                                   | `--name osapitest --content-type zip`                                                                                                                                                                                                                                                        | content_type |
| A var with a line break, which would add a line to the unit      | `--name osapitest --vars $'target=/srv\nExecStartPost=/tmp/x'`                                                                                                                                                                                                                               | line breaks  |
| A var name with a line break, which would add a line to the unit | `--name osapitest --vars $'target\nExecStartPost=/tmp/x=/srv'`                                                                                                                                                                                                                               | line breaks  |

## Permission

It needs the `schedule:write` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag             | Description                                                                                                                  | Default |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--content-type` | The content type, raw or template; the object's own when empty (raw, template)                                               |         |
| `--name`         | The schedule, such as backup (required)                                                                                      |         |
| `--no-wait`      | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `--object`       | The object of the command; the schedule's own when empty                                                                     |         |
| `--schedule`     | A new calendar; the schedule's own when empty                                                                                |         |
| `-T, --target`   | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                            |         |
| `--user`         | The user the command runs as; the schedule's own when empty                                                                  |         |
| `--vars`         | The vars of a template, as key=value; a key or a value has no line breaks                                                    |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

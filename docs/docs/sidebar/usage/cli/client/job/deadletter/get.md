# Get

Get a dead letter.

Shows one dead letter, by the sequence that osapi client job deadletter list
gives it, with the operation, the target and the error of its job, also when the
job is gone. While the job is in the store, job_status has its status, and osapi
client job get --id shows it.

```bash
osapi client job deadletter get [flags]
```

## Examples

```bash
osapi client job deadletter get --seq 654
```

## Result

The command prints:

```ansi
$ osapi client job deadletter get --seq 654
[1;38;2;0;213;255mDead letter:[0m
  [38;2;176;48;176mSeq:[0m         654
  [38;2;176;48;176mTime:[0m        2026-11-26 10:00:00
  [38;2;176;48;176mJob ID:[0m      550e8400-e29b-41d4-a716-446655440000
  [38;2;176;48;176mJob status:[0m  submitted
  [38;2;176;48;176mTarget:[0m      _all
  [38;2;176;48;176mError:[0m       agent did not answer
  [38;2;176;48;176mDeliveries:[0m  5
  [38;2;176;48;176mConsumer:[0m    jobs-agent

[1;38;2;255;0;255mOperation:[0m
  [38;2;176;48;176mType:[0m   behavior.hostname.get
  [38;2;176;48;176mWords:[0m  hostname · get

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "seq": 654,
  "time": "2026-11-26T10:00:00Z",
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "job_status": "submitted",
  "operation": {
    "type": "behavior.hostname.get",
    "words": "hostname · get"
  },
  "target": "_all",
  "error": "agent did not answer",
  "deliveries": 5,
  "consumer": "jobs-agent"
}
```

## Permission

It needs the `job:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag    | Description                                                                                            | Default |
| ------- | ------------------------------------------------------------------------------------------------------ | ------- |
| `--seq` | The sequence of the dead letter in the dead letter stream, as the dead letter list gives it (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.

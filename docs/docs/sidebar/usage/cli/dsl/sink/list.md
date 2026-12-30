# List

List the sink types this binary has, with what each does.

```bash
osapi dsl sink list
```

## Examples

```bash
osapi dsl sink list
osapi dsl sink list --json
```

## Result

The command prints:

```ansi
$ osapi dsl sink list
[1;38;2;0;213;255mSink types (3):[0m
  [38;2;10;143;176mNAME     [0m[38;2;10;143;176mDOES                                                                             [0m[38;2;10;143;176mSOURCE[0m
  [1motlp[0m     Sends each entry as one OTLP log record, over HTTP or gRPC, to an OTLP log rec…  built-in
  [1msyslog[0m   Sends each entry as one RFC 5424 message to a syslog server, over TCP or TLS.    built-in
  [1mwebhook[0m  Posts each batch as one JSON document to an HTTPS URL, signed with HMAC-SHA256.  built-in
```

With `--json`, the command prints:

```json
{
  "items": [
    {
      "name": "otlp",
      "does": "Sends each entry as one OTLP log record, over HTTP or gRPC, to an OTLP log receiver or an OpenTelemetry Collector."
    },
    {
      "name": "syslog",
      "does": "Sends each entry as one RFC 5424 message to a syslog server, over TCP or TLS."
    },
    {
      "name": "webhook",
      "does": "Posts each batch as one JSON document to an HTTPS URL, signed with HMAC-SHA256."
    }
  ]
}
```

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

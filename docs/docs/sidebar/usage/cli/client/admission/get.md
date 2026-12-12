# Get

Get a machine's admission record.

Returns one machine's admission record by machine ID.

```bash
osapi client admission get [flags]
```

## Examples

```bash
osapi client admission get --machine-id eccbc87e4b5ce2fe28308fd9f2a7baf3
```

## Result

The command prints:

```ansi
$ osapi client admission get --machine-id eccbc87e4b5ce2fe28308fd9f2a7baf3
[1;38;2;0;213;255mAdmission:[0m
  [38;2;10;143;176mMachine ID:[0m      eccbc87e4b5ce2fe28308fd9f2a7baf3
  [38;2;10;143;176mHostname:[0m        web-03
  [38;2;10;143;176mState:[0m           pending
  [38;2;10;143;176mOnline:[0m          yes
  [38;2;10;143;176mLast seen:[0m       8s
  [38;2;10;143;176mFingerprint:[0m     SHA256:1f53dea6dba17ae38388b931df5c6370076c8236018d6e8a2adecc8474ae93ef
  [38;2;10;143;176mEncryption key:[0m  BH0Fq2u2_BBIGuYw6KRZYg4I1pT5DACIZUCrhDK5Y7Phpl1MRex_y4Y60InurvbYIiZDQ2MHIcmOXF8SfLlA5fs
  [38;2;10;143;176mRequested at:[0m    20m

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "machine_id": "eccbc87e4b5ce2fe28308fd9f2a7baf3",
  "hostname": "web-03",
  "state": "pending",
  "online": true,
  "last_seen": "2026-01-15T09:59:52Z",
  "fingerprint": "SHA256:1f53dea6dba17ae38388b931df5c6370076c8236018d6e8a2adecc8474ae93ef",
  "encryption_key": "BH0Fq2u2_BBIGuYw6KRZYg4I1pT5DACIZUCrhDK5Y7Phpl1MRex_y4Y60InurvbYIiZDQ2MHIcmOXF8SfLlA5fs",
  "requested_at": "2026-01-15T09:40:00Z"
}
```

## Permission

It needs the `admission:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                           | Default |
| -------------- | ------------------------------------- | ------- |
| `--machine-id` | The machine ID of the node (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

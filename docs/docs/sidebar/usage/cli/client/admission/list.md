# List

List admission records.

Each node that asked to join, each node osapi admitted, and each decision
against a node. An admitted node that is not running is Offline, with when it
was last seen.

```bash
osapi client admission list [flags]
```

## Examples

```bash
osapi client admission list
osapi client admission list --state pending
```

## Result

The command prints:

```ansi
$ osapi client admission list
[1;38;2;0;213;255mAdmissions (2):[0m
  [38;2;10;143;176mMACHINE ID                        [0m[38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATE     [0m[38;2;10;143;176mONLINE  [0m[38;2;10;143;176mLAST SEEN  [0m[38;2;10;143;176mFINGERPRINT[0m
  [38;2;138;138;138meccbc87e4b5ce2fe28308fd9f2a7baf3[0m  [1mweb-03[0m    pending   yes     8s         SHA256:1f53dea6dba17...
  [38;2;138;138;138md530664edc1c431eb5ef1e9dfd6617a5[0m  [1mweb-01[0m    admitted  yes     8s         SHA256:4b2a7c6d5e8f9...

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "total_items": 2,
  "items": [
    {
      "machine_id": "eccbc87e4b5ce2fe28308fd9f2a7baf3",
      "hostname": "web-03",
      "state": "pending",
      "online": true,
      "last_seen": "2026-01-15T09:59:52Z",
      "fingerprint": "SHA256:1f53dea6dba17ae38388b931df5c6370076c8236018d6e8a2adecc8474ae93ef",
      "encryption_key": "BH0Fq2u2_BBIGuYw6KRZYg4I1pT5DACIZUCrhDK5Y7Phpl1MRex_y4Y60InurvbYIiZDQ2MHIcmOXF8SfLlA5fs",
      "requested_at": "2026-01-15T09:40:00Z"
    },
    {
      "machine_id": "d530664edc1c431eb5ef1e9dfd6617a5",
      "hostname": "web-01",
      "state": "admitted",
      "online": true,
      "last_seen": "2026-01-15T09:59:52Z",
      "fingerprint": "SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
      "encryption_key": "BMZNeoFQM2Jn2FyzAJvsHXrFT1T8vNHfsPS1c09_uxIyhom9_kn_vJIRmuDL3MYmZjkWWwSbXSjzJEZOKzQrots",
      "admitted_at": "2026-01-15T09:40:00Z"
    }
  ]
}
```

## Permission

It needs the `admission:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag      | Description                                                                                                   | Default |
| --------- | ------------------------------------------------------------------------------------------------------------- | ------- |
| `--state` | Only the records in this state: pending, admitted, rejected or revoked (pending, admitted, rejected, revoked) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

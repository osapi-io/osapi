# Verify

Run a behavior's reads and write examples on this host, and report what failed.

It runs each read of the behavior, and each write example with the calls before
it, its second run and its reads back, on the agent of this host. It runs the
commands of this binary through the controller that the config names, as a
person runs them. Then it removes what each example made, and puts back what
each example changed. Each command is a request of the API, with its audit
entry.

It reads the records of the agent's policy on this host as root, with sudo when
you are not root. It reports each example that failed or that the policy
recorded, with its rule and the declaration that its evidence points to, and
exits 1 when one did. `osapi dsl behavior privileges get` shows what the
behavior declares.

`go test` runs the same examples on a fake host. Only a real host shows the
sandbox of the agent's unit, the units of the broker and the security module.
The integration suite of osapi gives the same report with
`OSAPI_INTEGRATION_BEHAVIOR`.

```bash
osapi dsl behavior verify [flags]
```

## Examples

```bash
osapi dsl behavior verify --name sysctl
osapi dsl behavior verify --name sysctl --json
```

## Result

The command prints:

```ansi
$ osapi dsl behavior verify --name sysctl
[1;38;2;0;213;255mVerification:[0m
  [38;2;10;143;176mBehavior:[0m  sysctl
  [38;2;10;143;176mTarget:[0m    web-01
  [38;2;10;143;176mRecords:[0m   on this host with sudo
  [38;2;10;143;176mExamples:[0m  9
  [38;2;10;143;176mValid:[0m     no

[1;38;2;255;0;255mProblems (1):[0m
  [38;2;176;48;176mEXAMPLE                            [0m[38;2;176;48;176mRULE      [0m[38;2;176;48;176mMESSAGE                                                                          [0m[38;2;176;48;176mFIX[0m
  sysctl update A managed parameter  recorded  audit: type=1400 : apparmor="ALLOWED" operation="open" profile="osapi-agent" n…  Declare the collector read, the program or the label of the record.

[1;38;2;255;209;0mFixes:[0m
  [38;2;176;143;0mrecorded:[0m  Declare the collector read, the program or the label of the record.
```

With `--json`, the command prints:

```json
{
  "behavior": "sysctl",
  "target": "web-01",
  "records": "on this host with sudo",
  "examples": 9,
  "valid": false,
  "problems": [
    {
      "example": "sysctl update A managed parameter",
      "rule": "recorded",
      "message": "audit: type=1400 : apparmor=\"ALLOWED\" operation=\"open\" profile=\"osapi-agent\" name=\"/etc/sysctl.d/osapi-net.ipv4.ip_forward.conf\"",
      "fix": "Declare the collector read, the program or the label of the record."
    }
  ],
  "fixes": {
    "recorded": "Declare the collector read, the program or the label of the record."
  }
}
```

## Flags

| Flag     | Description                                           | Default |
| -------- | ----------------------------------------------------- | ------- |
| `--name` | The behavior, from osapi dsl behavior list (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.

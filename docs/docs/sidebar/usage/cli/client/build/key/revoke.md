# Revoke

Revoke a build key of the fleet.

A signature of a revoked key is not valid, and an agent does not install
its build. Sign each build again with a key that signs, or make one with
osapi client build key create. Root reads no revocation: the step install
of a host takes a build of the key until osapi cluster apply writes
/usr/local/bin/osapi.sig on it again.

```bash
osapi client build key revoke [flags]
```

## Examples

```bash
osapi client build key revoke --number 1
```

## Result

The command prints:

```ansi
$ osapi client build key revoke --number 1
[1;38;2;0;213;255mBuild:[0m
  [38;2;10;143;176mNumber:[0m       1
  [38;2;10;143;176mFingerprint:[0m  a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90
  [38;2;10;143;176mController:[0m   ops-01
  [38;2;10;143;176mSigns:[0m        no
  [38;2;10;143;176mCreated:[0m      2026-01-02 09:00:00
  [38;2;10;143;176mRevoked:[0m      2026-01-15 08:00:00
  [38;2;10;143;176mRevoked by:[0m   alice

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "number": 1,
  "fingerprint": "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90",
  "controller": "ops-01",
  "signs": false,
  "created_at": "2026-01-02T09:00:00Z",
  "revoked_at": "2026-01-15T08:00:00Z",
  "revoked_by": "alice",
  "public_key": null
}
```

## Permission

It needs the `build:write` permission. `osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag | Description | Default |
| --- | --- | --- |
| `--number` | The number of the build key, as osapi client build key list gives it (required) |  |

## Global flags

| Flag | Description | Default |
| --- | --- | --- |
| `-d, --debug` | Enable or disable debug mode |  |
| `-j, --json` | Enable JSON output |  |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |
| `--url` | Base URL the CLI client connects to (controller.client.url) | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json` gives.
